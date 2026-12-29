package activity

import (
	"testing"

	"github.com/stretchr/testify/assert"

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
