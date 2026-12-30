package commands

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// TestImportCommands_Activity checks that the commands which add files to the library record them.
func TestImportCommands_Activity(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	reopenConnection()
	log := activitytest.Start(t)

	for name, cmd := range map[string]*cli.Command{"cp": CopyCommand, "import": ImportCommand} {
		t.Run(name, func(t *testing.T) {
			// A file whose content does not match its type is placed, but not indexed, so that no preview is created.
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "activity-"+name+".jpg"), []byte(rnd.Base36(20)), fs.ModeFile))

			_, err := RunWithTestContext(cmd, []string{name, dir})
			require.NoError(t, err)
			reopenConnection()

			e := log.One(activity.ChannelUpload, activity.ActionImport)
			assert.Equal(t, []any{"cli", "", "succeeded", 1.0, 20.0, 0.0, name == "import", dir},
				[]any{e.Source, e.UserUID, e.Outcome, e.Values["count"], e.Values["size"], e.Values["pictures"], e.Values["move"], e.Values["source"]})
			assert.Empty(t, e.Targets)
			assert.Contains(t, e.Path, "/")
			files, _ := e.Values["files"].([]any)
			assert.Equal(t, []any{map[string]any{"name": "/" + e.Path, "original": "activity-" + name + ".jpg"}}, files)
		})
	}
}
