package activity

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/log/level"
	"github.com/photoprism/photoprism/pkg/log/status"
)

func TestNewClientEntry(t *testing.T) {
	data := map[string]any{"name": "Phone"}
	e := NewClientEntry(Actor{Source: SourceCLI}, ActionDelete, "uqxetse3cy5eo9z2", data, "", "gsxetse3cy5eo9z2")

	assert.Equal(t, Entry{
		Actor: Actor{Source: SourceCLI}, OwnerUID: "uqxetse3cy5eo9z2", Channel: ChannelAccount, Action: ActionClient, Outcome: status.Succeeded,
		Data: map[string]any{"op": "delete", "name": "Phone"}, Targets: []Target{{UID: "uqxetse3cy5eo9z2"}, {UID: "gsxetse3cy5eo9z2"}},
	}, e)
	assert.Equal(t, map[string]any{"name": "Phone"}, data)
	assert.Empty(t, NewClientEntry(Actor{}, ActionCreate, "", nil).Targets)
}

func TestUndetermined(t *testing.T) {
	e := Undetermined(Entry{Path: "a", Outcome: status.Succeeded})

	assert.Equal(t, Entry{Path: "a", Outcome: status.Failed, Severity: level.Warning, Message: "changes could not be determined"}, e)
}

// TestLists fails if a constant is missing in the list that searches are checked against.
func TestLists(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "entry.go", nil, 0)
	require.NoError(t, err)

	var channels, sources []string

	ast.Inspect(file, func(n ast.Node) bool {
		if spec, ok := n.(*ast.ValueSpec); ok && len(spec.Names) == 1 && len(spec.Values) == 1 {
			if lit, isLit := spec.Values[0].(*ast.BasicLit); !isLit {
				return true
			} else if value, unquoteErr := strconv.Unquote(lit.Value); assert.NoError(t, unquoteErr) {
				switch name := spec.Names[0].Name; {
				case strings.HasPrefix(name, "Channel"):
					channels = append(channels, value)
				case strings.HasPrefix(name, "Source"):
					sources = append(sources, value)
				}
			}
		}

		return true
	})

	names := make([]string, len(Channels))

	for i := range Channels {
		names[i] = string(Channels[i])
	}

	require.NotEmpty(t, channels)
	require.NotEmpty(t, sources)
	assert.ElementsMatch(t, channels, names)
	assert.ElementsMatch(t, sources, Sources)
}
