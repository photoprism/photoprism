package activitytest

import (
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/urfave/cli/v2"
)

// classification matches the channels and actions that a route or command records, or the reason why it records nothing.
var classification = regexp.MustCompile(`^([a-z]+/[a-z_]+(, [a-z]+/[a-z_]+)*|exempt: \S.+)$`)

// Classify checks that each route or command is in the list, so that a new one fails until it is known whether it must be
// recorded, and that the list has no others. The list has the channels and actions that are recorded, e.g. "album/create",
// or "exempt: " with the reason. It does not check whether they are.
func Classify(t *testing.T, names []string, list map[string]string) {
	t.Helper()

	for _, finding := range findings(names, list) {
		t.Error(finding)
	}
}

// findings returns what is wrong with the list.
func findings(names []string, list map[string]string) (result []string) {
	for _, name := range names {
		if _, found := list[name]; !found {
			result = append(result, name+" is not classified for audit events: record what it changes, or add the reason why not")
		}
	}

	for _, name := range slices.Sorted(maps.Keys(list)) {
		if !classification.MatchString(list[name]) {
			result = append(result, name+" has an invalid classification: "+list[name])
		} else if !slices.Contains(names, name) {
			result = append(result, name+" does not exist anymore, remove it from the list")
		}
	}

	return result
}

// anyMethods are the methods of a route that accepts any, besides OPTIONS, which has no effect.
var anyMethods = []string{"CONNECT", "DELETE", "GET", "HEAD", "PATCH", "POST", "PUT", "TRACE"}

// RouteNames returns the routes with their method and path without the prefix. A path that accepts any method has a single
// entry with the method ANY, including those that are registered in addition, and HEAD is left out if there is a GET.
func RouteNames(routes gin.RoutesInfo, prefix string) (names []string) {
	methods := make(map[string][]string)

	for _, r := range routes {
		methods[r.Path] = append(methods[r.Path], r.Method)
	}

	for _, path := range slices.Sorted(maps.Keys(methods)) {
		list := slices.Sorted(slices.Values(methods[path]))

		if !slices.ContainsFunc(anyMethods, func(method string) bool { return !slices.Contains(list, method) }) {
			list = []string{"ANY"}
		} else if slices.Contains(list, "GET") {
			list = slices.DeleteFunc(list, func(method string) bool { return method == "HEAD" })
		}

		for _, method := range list {
			names = append(names, method+" "+strings.TrimPrefix(path, prefix))
		}
	}

	return names
}

// ReadOnly adds routes or commands to the list that only read. It panics if one is in the list already.
func ReadOnly(list map[string]string, names string) map[string]string {
	for name := range strings.FieldsFuncSeq(names, func(r rune) bool { return r == '\n' }) {
		if name = strings.TrimSpace(name); name == "" {
			continue
		} else if _, found := list[name]; found {
			panic(name + " is listed twice")
		}

		list[name] = "exempt: only reads"
	}

	return list
}

// CommandNames returns the names of the commands that can be run, with the names of their parents, and without those that
// are also in the other list. An edition can replace a command under the same name, which counts as another one.
func CommandNames(commands, other []*cli.Command) (names []string) {
	known := make(map[*cli.Command]bool)

	visitCommands(other, "", func(_ string, cmd *cli.Command) { known[cmd] = true })
	visitCommands(commands, "", func(name string, cmd *cli.Command) {
		if !known[cmd] {
			names = append(names, name)
		}
	})

	return names
}

// visitCommands calls a function for each command that can be run. It leaves out the help, which the cli package adds to
// a command as subcommand, and to a group as action, when it is run for the first time.
func visitCommands(commands []*cli.Command, parent string, visit func(name string, cmd *cli.Command)) {
	for _, cmd := range commands {
		if cmd.Name == "help" {
			continue
		}

		group := slices.ContainsFunc(cmd.Subcommands, func(c *cli.Command) bool { return c.Name != "help" })

		if !group || cmd.Action != nil && !showsHelp(cmd) {
			visit(parent+cmd.Name, cmd)
		}

		visitCommands(cmd.Subcommands, parent+cmd.Name+" ", visit)
	}
}

// showsHelp reports whether the action of a command is the default one of the cli package.
func showsHelp(cmd *cli.Command) bool {
	return reflect.ValueOf(cmd.Action).Pointer() == reflect.ValueOf(cli.NewApp().Action).Pointer()
}
