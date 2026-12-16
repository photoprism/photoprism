package commands

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/urfave/cli/v2"
)

// WarnLateOptions prints a warning if an argument after the first positional argument of the command looks like
// an option, since options after arguments are not parsed. It never stops the command.
func WarnLateOptions(ctx *cli.Context) error {
	if ctx == nil || ctx.App == nil {
		return nil
	}

	if arg := lateOption(ctx.App.Command, ctx.Args().Slice()); arg != "" {
		w := ctx.App.ErrWriter

		if w == nil {
			w = os.Stderr
		}

		// Print the option name only, since an inline value may be a secret.
		name, _, _ := strings.Cut(arg, "=")
		_, _ = fmt.Fprintf(w, "Warning: %q follows an argument and is not read as an option; options must come before arguments\n", name)
	}

	return nil
}

// lateOption returns the first argument after the first positional argument of the command that args select which
// looks like an option, or an empty string. Arguments after a literal "--" are not checked.
func lateOption(command func(name string) *cli.Command, args []string) string {
	if len(args) == 0 {
		return ""
	}

	cmd := command(args[0])

	if cmd == nil || cmd.SkipFlagParsing || cmd.Name == "help" {
		return ""
	}

	// Parse the options as the command does, which stops at the first positional argument.
	set := lateOptionFlagSet(cmd)
	rest := args[1:]

	if set.Parse(rest) != nil {
		return ""
	}

	positional := set.Args()

	if len(positional) == 0 {
		return ""
	} else if n := len(rest) - len(positional); n > 0 && rest[n-1] == "--" {
		return ""
	} else if len(cmd.Subcommands) > 0 && !cmd.HideHelp && !cmd.HideHelpCommand && positional[0] == "help" {
		// The help subcommand of a group is added only when the group runs, after this check.
		return ""
	} else if len(cmd.Subcommands) > 0 && cmd.Command(positional[0]) != nil {
		return lateOption(cmd.Command, positional)
	}

	for _, arg := range positional[1:] {
		if arg == "--" {
			return ""
		} else if looksLikeOption(arg) {
			return arg
		}
	}

	return ""
}

// lateOptionFlagSet returns a flag set with a placeholder for each option of the command, which takes a value
// if the option does, so that parsing it has no effect on the command's own flags.
func lateOptionFlagSet(cmd *cli.Command) *flag.FlagSet {
	set := flag.NewFlagSet(cmd.Name, flag.ContinueOnError)
	set.SetOutput(io.Discard)

	// define adds a placeholder for each name that is not defined yet.
	define := func(names []string, takesValue bool) {
		for _, name := range names {
			if name == "" || set.Lookup(name) != nil {
				continue
			} else if takesValue {
				set.String(name, "", "")
			} else {
				set.Bool(name, false, "")
			}
		}
	}

	for _, f := range cmd.Flags {
		takesValue := false

		if df, ok := f.(cli.DocGenerationFlag); ok {
			takesValue = df.TakesValue()
		}

		define(f.Names(), takesValue)
	}

	if cli.HelpFlag != nil {
		define(cli.HelpFlag.Names(), false)
	}

	return set
}

// looksLikeOption reports whether an argument starts with a dash followed by a character that can begin an option
// name, so that a single dash, a negative number and a negative duration such as -5s are values.
func looksLikeOption(arg string) bool {
	if len(arg) < 2 || !strings.HasPrefix(arg, "-") {
		return false
	}

	c := arg[1]

	return !(c >= '0' && c <= '9' || c == '.')
}
