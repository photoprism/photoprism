package commands

import (
	"strings"
	"testing"
	"unicode"

	"github.com/stretchr/testify/assert"
	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/config"
)

// TestCommands_Names checks that no command name, alias, or flag name contains a comma or whitespace.
func TestCommands_Names(t *testing.T) {
	invalid := func(s string) bool {
		return strings.ContainsFunc(s, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
	}

	var names []string

	var walk func(cmds []*cli.Command)

	walk = func(cmds []*cli.Command) {
		for _, c := range cmds {
			if c == nil {
				continue
			}

			for _, name := range append([]string{c.Name}, c.Aliases...) {
				if invalid(name) {
					names = append(names, name)
				}
			}

			for _, f := range c.Flags {
				if d, ok := f.(cli.DocGenerationFlag); ok {
					names = append(names, config.FlagsWithInvalidNames(config.CliFlags{{Flag: d}})...)
				}
			}

			walk(c.Subcommands)
		}
	}

	walk(PhotoPrism)

	assert.Empty(t, names)
}
