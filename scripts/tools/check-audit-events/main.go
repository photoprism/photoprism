/*
Command check-audit-events reports event calls that build their message from a value instead of
passing it as an argument.

The segment list of event.Audit* and event.System* is joined into the format string those calls
render, so a value among the segments is interpreted rather than printed. The convention is that
segments are structure and values are arguments. go vet cannot check it, because the format string
is assembled inside event.Format rather than passed at the call site. It also reports an
event.RateLimitExceeded or event.CrossSiteRefused call whose endpoint name is not written out, since
each name keeps a throttle, and an event.SessionEvent without a constant Action, or with a Method or
Source that is not written out.

A local variable holding a constant reads the same here as one that does not, so the remaining call
sites are a worklist rather than a verdict. They are held in baseline.txt as a count per file,
helper and segment, and the check fails when a group holds more calls than it records, so a new
call in a file that already has some still shows up. The baseline carries no line numbers, which
keeps it from churning as code moves, so read the group a change touches rather than the count
alone. The rule set is ours, so unlike a third-party linter the
count moves only when this repository does. Run with -update after fixing sites to record the lower
numbers, and -list to print every finding. An update keeps the entries of directories it did not
scan, such as edition repositories missing from a clone.

Copyright (c) 2018 - 2026 PhotoPrism UG. All rights reserved.
*/
package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	iofs "io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/photoprism/photoprism/pkg/fs"
)

// defaultRoots are searched when none are named. The edition directories are separate
// repositories that a clone may not have, so a missing one is skipped rather than reported.
var defaultRoots = []string{"internal", "pkg", "plus/internal", "pro/internal", "portal/internal"}

// allowedPrefixes are the segment expressions that cannot carry a format verb or a field
// separator: the status, authn, acl and i18n exports are constants, except status.Error, which is
// safe for a different reason - clean.Error maps both. A future export of these packages that is
// neither would be waved through, so keep that property when adding one.
var allowedPrefixes = []string{"status.", "authn.", "acl.", "string(acl.", "i18n."}

// allowedExact are the client-address helpers, which resolve through clean.IP.
var allowedExact = []string{"clientIp", "clientIP", "ClientIP(c)", "api.ClientIP(c)", "header.ClientIP(c)", "baseapi.ClientIP(c)"}

// allowedCalls are the error renderers, which belong in the segment list rather than the argument
// list: they map the format verb and the field separator, which the value helpers do not. Matched
// after one wrapping call is removed, so strings.ToLower(clean.Error(err)) passes and a
// concatenation that merely contains one does not.
var allowedCalls = []string{"clean.Error", "clean.ErrorFull", "status.Error"}

func main() {
	update, list := false, false
	roots := make([]string, 0, len(os.Args))

	for _, arg := range os.Args[1:] {
		switch arg {
		case "-update":
			update = true
		case "-list":
			list = true
		default:
			roots = append(roots, arg)
		}
	}

	if len(roots) == 0 {
		roots = defaultRoots
	}

	findings, scanned, err := check(roots)

	if err != nil {
		fmt.Fprintf(os.Stderr, "check-audit-events: %s\n", err)
		os.Exit(2)
	}

	if list {
		for _, f := range findings {
			fmt.Println(f.String())
		}
	}

	keys := keysOf(findings)

	if update {
		baseline, readErr := readBaseline()

		if readErr != nil {
			fmt.Fprintf(os.Stderr, "check-audit-events: %s\n", readErr)
			os.Exit(2)
		}

		if err = writeBaseline(mergeUnscanned(keys, baseline, scanned)); err != nil {
			fmt.Fprintf(os.Stderr, "check-audit-events: %s\n", err)
			os.Exit(2)
		}

		fmt.Printf("Recorded %d audit event call(s) to review in %s.\n", len(findings), baselineFile)

		return
	}

	baseline, err := readBaseline()

	if err != nil {
		fmt.Fprintf(os.Stderr, "check-audit-events: %s\n", err)
		os.Exit(2)
	}

	if added := exceeded(keys, baseline); len(added) > 0 {
		extra := 0

		// The baseline counts calls per file, helper and segment, and carries no
		// line, so every call in a group that grew is listed: the reader is being
		// told which group to look at and how many of its calls are new, not which
		// line is the new one.
		for key := range added {
			extra += keys[key] - baseline[key]
		}

		for _, f := range findings {
			if !added[f.key()] {
				continue
			}

			if f.first(findings) {
				fmt.Printf("%s: %s carries %s in its segment list, recorded %d, found %d\n",
					f.File, f.Call, f.Segment, baseline[f.key()], keys[f.key()])
			}

			fmt.Printf("\t%s\n", f.Position)
		}

		fmt.Fprintf(os.Stderr, "\ncheck-audit-events: %d call(s) more than %s records, in %d group(s).\n"+
			"Pass the value as an argument behind a \"%%s\" segment, or run with -update if it is meant to stay.\n",
			extra, baselineFile, len(added))
		os.Exit(1)
	}

	fmt.Printf("Audit event calls checked, %d to review (no increase over %s).\n", len(findings), baselineFile)
}

// baselineFile records how many calls each file is known to have, relative to this source.
const baselineFile = "scripts/tools/check-audit-events/baseline.txt"

// finding is one segment that holds a value.
type finding struct {
	File     string
	Position string
	Line     int
	Call     string
	Segment  string
}

// String renders a finding the way a compiler reports one.
func (f finding) String() string {
	return fmt.Sprintf("%s: %s carries %s in its segment list", f.Position, f.Call, f.Segment)
}

// first reports whether f is the earliest listed finding of its key, so a group that grew
// prints one heading above its call sites.
func (f finding) first(findings []finding) bool {
	for _, other := range findings {
		if other.key() == f.key() {
			return other == f
		}
	}

	return false
}

// check walks every root that exists and returns the findings, sorted by location, and the roots it walked.
func check(roots []string) (findings []finding, scanned []string, err error) {
	for _, root := range roots {
		if _, statErr := os.Stat(root); statErr != nil { //nolint:gosec // G703: roots come from the command line or the default list
			continue
		}

		found, checkErr := checkRoot(root)

		if checkErr != nil {
			return nil, nil, checkErr
		}

		findings = append(findings, found...)
		scanned = append(scanned, root)
	}

	// Sorted by file and then numerically by line: comparing the rendered position
	// as a string orders line 101 ahead of line 91.
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].File != findings[j].File {
			return findings[i].File < findings[j].File
		}

		return findings[i].Line < findings[j].Line
	})

	return findings, scanned, nil
}

// mergeUnscanned returns the counts with the baseline entries of files outside the scanned roots
// added, so an update from a clone without the edition repositories does not drop their entries.
func mergeUnscanned(keys, baseline map[string]int, scanned []string) map[string]int {
	merged := make(map[string]int, len(keys)+len(baseline))

	for key, n := range keys {
		merged[key] = n
	}

	for key, n := range baseline {
		file, _, _ := strings.Cut(key, "\t")

		if !underRoot(file, scanned) {
			merged[key] = n
		}
	}

	return merged
}

// underRoot checks if the slash-separated file path is inside one of the roots.
func underRoot(file string, roots []string) bool {
	for _, root := range roots {
		root = strings.TrimSuffix(filepath.ToSlash(filepath.Clean(root)), "/")

		if root == "." || file == root || strings.HasPrefix(file, root+"/") {
			return true
		}
	}

	return false
}

// key identifies a call without its line, so moving code does not churn the baseline while a new
// call in a file that already has some still shows up.
func (f finding) key() string {
	return f.File + "\t" + f.Call + "\t" + f.Segment
}

// keysOf counts the findings by key, since one file may hold the same call more than once.
func keysOf(findings []finding) map[string]int {
	keys := make(map[string]int)

	for _, f := range findings {
		keys[f.key()]++
	}

	return keys
}

// readBaseline returns the recorded count per key, treating an absent file as no entries.
func readBaseline() (map[string]int, error) {
	b, err := os.ReadFile(baselineFile)

	if os.IsNotExist(err) {
		return map[string]int{}, nil
	} else if err != nil {
		return nil, err
	}

	counts := make(map[string]int)

	for _, line := range strings.Split(string(b), "\n") {
		if line = strings.TrimSpace(line); line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		n, key, found := strings.Cut(line, "\t")

		if !found {
			return nil, fmt.Errorf("%s: cannot read %q", baselineFile, line)
		}

		c, convErr := strconv.Atoi(n)

		if convErr != nil {
			return nil, fmt.Errorf("%s: cannot read %q", baselineFile, line)
		}

		counts[key] = c
	}

	return counts, nil
}

// writeBaseline records the current calls, sorted so a diff shows only what moved.
func writeBaseline(keys map[string]int) error {
	sorted := make([]string, 0, len(keys))

	for key := range keys {
		sorted = append(sorted, key)
	}

	sort.Strings(sorted)

	var b strings.Builder

	b.WriteString("# Calls that build an event message from a value: count, file, call, segment.\n")
	b.WriteString("# Regenerate with: go run ./scripts/tools/check-audit-events -update\n")

	for _, key := range sorted {
		fmt.Fprintf(&b, "%d\t%s\n", keys[key], key)
	}

	return os.WriteFile(baselineFile, []byte(b.String()), fs.ModeFile)
}

// exceeded returns the calls that occur more often than the baseline records.
func exceeded(keys, baseline map[string]int) map[string]bool {
	over := make(map[string]bool)

	for key, n := range keys {
		if n > baseline[key] {
			over[key] = true
		}
	}

	return over
}

// checkRoot walks one directory and returns a finding for every offending call.
func checkRoot(root string) (findings []finding, err error) {
	fset := token.NewFileSet()

	err = filepath.WalkDir(root, func(path string, d iofs.DirEntry, err error) error { //nolint:gosec // G703: roots come from the command line or the default list
		if err != nil {
			return err
		} else if d.IsDir() {
			// Scratch packages are gitignored, so a working tree must not fail the check.
			if strings.HasPrefix(d.Name(), "zz") {
				return filepath.SkipDir
			}

			return nil
		} else if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		file, parseErr := parser.ParseFile(fset, path, nil, 0)

		if parseErr != nil {
			return fmt.Errorf("%s: %w", path, parseErr)
		}

		ast.Inspect(file, func(n ast.Node) bool {
			// A session event names a constant action and method, so its line keeps its format.
			if lit, ok := n.(*ast.CompositeLit); ok && isSessionEvent(lit) {
				for _, f := range sessionEventFindings(fset, lit) {
					f.File = filepath.ToSlash(path)
					findings = append(findings, f)
				}

				return true
			}

			call, ok := n.(*ast.CallExpr)

			if !ok {
				return true
			}

			// Each endpoint name keeps a throttle, so it must be written out.
			if isRateLimitCall(call) {
				if len(call.Args) > 1 && !isLiteral(call.Args[1]) {
					findings = append(findings, finding{
						File:     filepath.ToSlash(path),
						Position: fset.Position(call.Args[1].Pos()).String(),
						Line:     fset.Position(call.Args[1].Pos()).Line,
						Call:     expr(fset, call.Fun),
						Segment:  expr(fset, call.Args[1]),
					})
				}

				return true
			}

			// The name of a throttled audit entry keeps a throttle too; its segments are checked below.
			if isThrottledAudit(call) && len(call.Args) > 0 && !isLiteral(call.Args[0]) {
				findings = append(findings, finding{
					File:     filepath.ToSlash(path),
					Position: fset.Position(call.Args[0].Pos()).String(),
					Line:     fset.Position(call.Args[0].Pos()).Line,
					Call:     expr(fset, call.Fun),
					Segment:  expr(fset, call.Args[0]),
				})
			}

			if !isEventCall(call) {
				return true
			}

			idx := segmentsArg(call)

			if len(call.Args) < idx+2 {
				return true
			}

			lit, ok := call.Args[idx].(*ast.CompositeLit)

			if !ok {
				return true
			}

			system := isSystemCall(call)

			for i, elt := range lit.Elts {
				// System renders the first segment outside Format, so a value there is not
				// interpreted and a verb there is a defect rather than the remedy.
				if system && i == 0 {
					continue
				}

				if isLiteral(elt) || allowed(fset, elt) {
					continue
				}

				findings = append(findings, finding{
					File:     filepath.ToSlash(path),
					Position: fset.Position(elt.Pos()).String(),
					Line:     fset.Position(elt.Pos()).Line,
					Call:     expr(fset, call.Fun),
					Segment:  expr(fset, elt),
				})
			}

			return true
		})

		return nil
	})

	return findings, err
}

// isLiteral reports whether a segment is written out in the source, including the concatenated
// form a segment too long for one line takes.
func isLiteral(e ast.Expr) bool {
	switch t := e.(type) {
	case *ast.BasicLit:
		return true
	case *ast.BinaryExpr:
		return t.Op == token.ADD && isLiteral(t.X) && isLiteral(t.Y)
	}

	return false
}

// isSystemCall reports whether the call is one of the System helpers, whose first segment is
// rendered as a plain category label rather than through Format.
func isSystemCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)

	return ok && strings.HasPrefix(sel.Sel.Name, "System")
}

// isRateLimitCall reports whether the call is event.RateLimitExceeded or event.CrossSiteRefused, whose endpoint
// name keeps a throttle.
func isRateLimitCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)

	if !ok || sel.Sel.Name != "RateLimitExceeded" && sel.Sel.Name != "CrossSiteRefused" {
		return false
	}

	pkg, ok := sel.X.(*ast.Ident)

	return ok && pkg.Name == "event"
}

// isThrottledAudit reports whether the call is event.AuditThrottled, whose name keeps a throttle.
func isThrottledAudit(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)

	if !ok || sel.Sel.Name != "AuditThrottled" {
		return false
	}

	pkg, ok := sel.X.(*ast.Ident)

	return ok && pkg.Name == "event"
}

// isSessionEvent reports whether the literal is an event.SessionEvent.
func isSessionEvent(lit *ast.CompositeLit) bool {
	sel, ok := lit.Type.(*ast.SelectorExpr)

	if !ok || sel.Sel.Name != "SessionEvent" {
		return false
	}

	pkg, ok := sel.X.(*ast.Ident)

	return ok && pkg.Name == "event"
}

// sessionEventFindings reports a session event whose Action is missing or not a constant, or whose Method or Source
// is neither written out nor a named value (see isNamedValue); the Outcome is checked like a segment.
func sessionEventFindings(fset *token.FileSet, lit *ast.CompositeLit) (findings []finding) {
	report := func(e ast.Node, segment string) {
		findings = append(findings, finding{
			Position: fset.Position(e.Pos()).String(),
			Line:     fset.Position(e.Pos()).Line,
			Call:     "event.SessionEvent",
			Segment:  segment,
		})
	}

	hasAction := false

	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)

		if !ok {
			continue
		}

		key, ok := kv.Key.(*ast.Ident)

		if !ok {
			continue
		}

		switch key.Name {
		case "Action":
			hasAction = true

			if sel, ok := kv.Value.(*ast.SelectorExpr); !ok || !strings.HasPrefix(expr(fset, sel), "event.Session") {
				report(kv.Value, "Action: "+expr(fset, kv.Value))
			}
		case "Method", "Source":
			if isNamedValue(kv.Value) {
				continue
			} else if !isLiteral(kv.Value) {
				report(kv.Value, key.Name+": "+expr(fset, kv.Value))
			}
		case "Outcome":
			if !isLiteral(kv.Value) && !allowed(fset, kv.Value) && !isOutcomeValue(kv.Value) {
				report(kv.Value, "Outcome: "+expr(fset, kv.Value))
			}
		}
	}

	if !hasAction {
		report(lit, "Action: missing")
	}

	return findings
}

// isNamedValue reports whether e is a value of the authn package or an event.Session value, matched by name, or a
// method without arguments called on one, such as authn.ProviderLDAP.String(); these hold no request value.
func isNamedValue(e ast.Expr) bool {
	if call, ok := e.(*ast.CallExpr); ok {
		sel, isSel := call.Fun.(*ast.SelectorExpr)
		return isSel && len(call.Args) == 0 && isNamedValue(sel.X)
	}

	sel, ok := e.(*ast.SelectorExpr)

	if !ok {
		return false
	}

	pkg, ok := sel.X.(*ast.Ident)

	return ok && (pkg.Name == "authn" || pkg.Name == "event" && strings.HasPrefix(sel.Sel.Name, "Session"))
}

// isOutcomeValue reports whether a session outcome is a local variable, as the sign-in paths keep a message
// built from a constant; like the segment check, a variable is accepted and left to the reader.
func isOutcomeValue(e ast.Expr) bool {
	_, ok := e.(*ast.Ident)

	return ok
}

// isEventCall reports whether the call is one of the event helpers that render a segment list.
func isEventCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)

	if !ok {
		return false
	}

	pkg, ok := sel.X.(*ast.Ident)

	if !ok || pkg.Name != "event" {
		return false
	}

	return strings.HasPrefix(sel.Sel.Name, "Audit") || strings.HasPrefix(sel.Sel.Name, "System")
}

// segmentsArg returns the position of the segment list among the call's arguments, which follows
// the level of Audit and System, the rate.Sometimes of the *Sometimes helpers and the name of AuditThrottled.
func segmentsArg(call *ast.CallExpr) int {
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
		switch sel.Sel.Name {
		case "Audit", "System", "AuditWarnSometimes", "AuditThrottled", "SystemWarnSometimes", "SystemErrorSometimes":
			return 1
		}
	}

	return 0
}

// allowed reports whether a non-literal segment is one of the accepted constants or helpers.
func allowed(fset *token.FileSet, e ast.Expr) bool {
	s := expr(fset, e)

	for _, p := range allowedPrefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}

	for _, a := range allowedExact {
		if s == a {
			return true
		}
	}

	return isAllowedCall(e) || isAllowedCall(unwrapCall(e))
}

// unwrapCall returns the single argument of a one-argument call, so a renderer wrapped in
// something like strings.ToLower is recognized while a concatenation is not.
func unwrapCall(e ast.Expr) ast.Expr {
	if call, ok := e.(*ast.CallExpr); ok && len(call.Args) == 1 {
		return call.Args[0]
	}

	return nil
}

// isAllowedCall reports whether an expression is a call to one of the error renderers.
func isAllowedCall(e ast.Expr) bool {
	call, ok := e.(*ast.CallExpr)

	if !ok {
		return false
	}

	name := expr(token.NewFileSet(), call.Fun)

	for _, a := range allowedCalls {
		if name == a {
			return true
		}
	}

	return false
}

// expr renders an expression the way it is written in the source.
func expr(fset *token.FileSet, e ast.Expr) string {
	var b bytes.Buffer

	if err := printer.Fprint(&b, fset, e); err != nil {
		return "?"
	}

	return b.String()
}
