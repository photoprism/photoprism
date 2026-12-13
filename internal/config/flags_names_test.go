package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/urfave/cli/v2"
)

// TestFlagsWithInvalidNames checks that no CE flag name or alias contains a comma or whitespace, and that one is found.
func TestFlagsWithInvalidNames(t *testing.T) {
	t.Run("Flags", func(t *testing.T) {
		assert.Empty(t, FlagsWithInvalidNames(Flags))
	})
	t.Run("Invalid", func(t *testing.T) {
		flags := CliFlags{
			{Flag: &cli.StringFlag{Name: "http-csp, csp"}},
			{Flag: &cli.BoolFlag{Name: "valid", Aliases: []string{"v", "a b"}}},
			{Flag: &cli.IntFlag{Name: "tab\tname"}},
			{Flag: &cli.StringFlag{Name: "fine", Aliases: []string{"f"}}},
		}

		assert.Equal(t, []string{"http-csp, csp", "a b", "tab\tname"}, FlagsWithInvalidNames(flags))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Empty(t, FlagsWithInvalidNames(nil))
	})
}
