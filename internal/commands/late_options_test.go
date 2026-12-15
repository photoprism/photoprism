package commands

import (
	"bytes"
	"flag"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v2"
)

// lateOptionTestCommands returns a command tree with value and bool options, aliases, subcommands and a hidden help.
func lateOptionTestCommands() []*cli.Command {
	return []*cli.Command{
		{
			Name:    "backup",
			Aliases: []string{"bk"},
			Flags: []cli.Flag{
				&cli.BoolFlag{Name: "force", Aliases: []string{"f"}},
				&cli.StringFlag{Name: "database", Aliases: []string{"d"}},
			},
		},
		{
			Name: "users",
			Subcommands: []*cli.Command{
				{Name: "add", Flags: []cli.Flag{&cli.StringFlag{Name: "role"}}},
			},
		},
		{
			Name:            "jobs",
			HideHelpCommand: true,
			Subcommands:     []*cli.Command{{Name: "ls"}},
		},
		{Name: "exec", SkipFlagParsing: true},
		{Name: "help"},
	}
}

func TestLateOption(t *testing.T) {
	cmds := lateOptionTestCommands()

	for _, tc := range []struct {
		args string
		want string
	}{
		{"backup file.sql --force", "--force"},
		{"backup file.sql -f", "-f"},
		{"bk file.sql other --force", "--force"},
		{"backup --force file.sql", ""},
		{"backup -d db file.sql", ""},
		{"backup --database=db file.sql", ""},
		{"backup file.sql", ""},
		{"backup", ""},
		{"backup file.sql -5", ""},
		{"backup file.sql -1.5", ""},
		{"backup file.sql -", ""},
		{"backup file.sql -5s", ""},
		{"backup file.sql -00:05", ""},
		{"backup file.sql -.5", ""},
		{"backup --force file.sql --database x", "--database"},
		{"backup -d db -f file.sql", ""},
		{"backup -d -f file.sql --force", "--force"},
		{"backup --help file.sql", ""},
		{"backup -h file.sql --force", "--force"},
		{"users add --role admin jane --x", "--x"},
		{"backup file.sql -- --force", ""},
		{"backup -- -file.sql --force", ""},
		{"backup --unknown file.sql --force", ""},
		{"users add jane --role admin", "--role"},
		{"users add --role admin jane", ""},
		{"users jane --role", "--role"},
		{"users help --role", ""},
		{"backup help --force", "--force"},
		{"jobs help --x", "--x"},
		{"exec run --force", ""},
		{"help backup --force", ""},
		{"unknown file.sql --force", ""},
		{"", ""},
	} {
		t.Run(tc.args, func(t *testing.T) {
			assert.Equal(t, tc.want, lateOption((&cli.App{Commands: cmds}).Command, strings.Fields(tc.args)))
		})
	}
}

func TestWarnLateOptions(t *testing.T) {
	// run calls the hook with the arguments after the global options, as the app does before a command, and
	// returns what it wrote to the error writer; the standard writer must stay empty.
	run := func(args ...string) string {
		var stdout, stderr bytes.Buffer
		app := &cli.App{Commands: lateOptionTestCommands(), Writer: &stdout, ErrWriter: &stderr}
		set := flag.NewFlagSet("test", flag.ContinueOnError)
		require.NoError(t, set.Parse(args))
		require.NoError(t, WarnLateOptions(cli.NewContext(app, set, nil)))
		assert.Empty(t, stdout.String())
		return stderr.String()
	}

	t.Run("Warning", func(t *testing.T) {
		out := run("backup", "file.sql", "--force")
		assert.Contains(t, out, `"--force" follows an argument`)
		assert.Contains(t, out, "options must come before arguments")
	})
	t.Run("InlineValue", func(t *testing.T) {
		out := run("backup", "file.sql", "--database=secret")
		assert.Contains(t, out, `"--database" follows an argument`)
		assert.NotContains(t, out, "secret")
	})
	t.Run("NoWarning", func(t *testing.T) {
		assert.Empty(t, run("backup", "--force", "file.sql"))
	})
	t.Run("NilContext", func(t *testing.T) {
		assert.NoError(t, WarnLateOptions(nil))
	})
}

// TestLateOption_Commands checks every command of the app, so a flag definition the check cannot apply would show
// up as a missing warning rather than silently disabling it.
func TestLateOption_Commands(t *testing.T) {
	var walk func(path []string, cmds []*cli.Command)
	checked := 0

	walk = func(path []string, cmds []*cli.Command) {
		for _, cmd := range cmds {
			args := append(append([]string{}, path...), cmd.Name)

			// Running a command adds a help subcommand to it, which lateOption skips.
			subcommands := slices.DeleteFunc(slices.Clone(cmd.Subcommands), func(c *cli.Command) bool { return c.Name == "help" })

			if len(subcommands) > 0 {
				walk(args, subcommands)
				continue
			} else if cmd.SkipFlagParsing {
				continue
			}

			checked++
			assert.Equal(t, "--late", lateOption((&cli.App{Commands: PhotoPrism}).Command, append(args, "value", "--late")), strings.Join(args, " "))
		}
	}

	walk(nil, PhotoPrism)
	assert.Greater(t, checked, 50)

	// A bare dash names standard input or output, e.g. for backup and restore.
	for _, args := range []string{"backup - -", "backup -i - -", "restore - -", "restore -i - -"} {
		assert.Empty(t, lateOption((&cli.App{Commands: PhotoPrism}).Command, strings.Fields(args)), args)
	}

	// Other tests may already have run auth here; the synthetic "users help" case covers a group that has not run.
	assert.Empty(t, lateOption((&cli.App{Commands: PhotoPrism}).Command, strings.Fields("auth help --x")))
}

func TestLooksLikeOption(t *testing.T) {
	t.Run("Options", func(t *testing.T) {
		for _, arg := range []string{"--force", "-f", "--database=x", "-x5"} {
			assert.True(t, looksLikeOption(arg), arg)
		}
	})
	t.Run("Values", func(t *testing.T) {
		for _, arg := range []string{"", "-", "file.sql", "-5", "-1.5", "-.5", "-5s", "-00:05", "-1m30s"} {
			assert.False(t, looksLikeOption(arg), arg)
		}
	})
}

func TestLateOptionFlagSet(t *testing.T) {
	cmd := &cli.Command{Name: "test", Flags: []cli.Flag{
		&cli.BoolFlag{Name: "force", Aliases: []string{"f"}},
		&cli.StringFlag{Name: "database", Aliases: []string{"d"}},
		&cli.IntFlag{Name: "count", Aliases: []string{"n"}},
	}}
	set := lateOptionFlagSet(cmd)

	t.Run("Success", func(t *testing.T) {
		// Options that take a value consume the next argument, bool options and help do not.
		require.NoError(t, set.Parse([]string{"-f", "-d", "db", "--count", "5", "--help", "file.sql", "-x"}))
		assert.Equal(t, []string{"file.sql", "-x"}, set.Args())
	})
	t.Run("UnknownOption", func(t *testing.T) {
		assert.Error(t, lateOptionFlagSet(cmd).Parse([]string{"--unknown", "file.sql"}))
	})
}

// TestLateOption_FlagState checks that the check leaves the command's flags as they are, so that the parse the
// command runs afterwards reads defaults, environment values, counts and slices only once.
func TestLateOption_FlagState(t *testing.T) {
	t.Setenv("PHOTOPRISM_TEST_LATE_OPTION_PW", "secret")

	var count int
	pw := &cli.StringFlag{Name: "pw", EnvVars: []string{"PHOTOPRISM_TEST_LATE_OPTION_PW"}}
	verbose := &cli.BoolFlag{Name: "v", Count: &count}
	tags := &cli.StringSliceFlag{Name: "tag", Destination: cli.NewStringSlice()}
	app := &cli.App{Commands: []*cli.Command{{Name: "run", Flags: []cli.Flag{pw, verbose, tags}}}}

	require.Equal(t, "--late", lateOption(app.Command, []string{"run", "-v", "--tag", "a", "x", "--late"}))

	// The command's own parse applies each flag once.
	set := flag.NewFlagSet("run", flag.ContinueOnError)
	for _, f := range []cli.Flag{pw, verbose, tags} {
		require.NoError(t, f.Apply(set))
	}
	require.NoError(t, set.Parse([]string{"-v", "--tag", "a"}))

	assert.Equal(t, "", pw.GetDefaultText())
	assert.Equal(t, 1, count)
	assert.Equal(t, []string{"a"}, tags.Destination.Value())
}
