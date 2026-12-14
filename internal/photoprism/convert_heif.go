package photoprism

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/photoprism/photoprism/pkg/fs"
)

// runHeifDecode runs a heif-dec command with its output in a new folder in tempDir, and moves the file of the
// primary image to the output name: heif-dec writes one file per top-level image if a file has several, numbered
// -1, -2 and so on in item order. The other files are removed with the folder.
func runHeifDecode(c *ConvertCmd, budget *ConvertBudget, stderr func() string, tempDir string) error {
	args := c.Cmd.Args

	if len(args) == 0 || args[len(args)-1] != c.HeifOutput {
		return fmt.Errorf("convert: unexpected heif-dec output argument")
	}

	dir, err := os.MkdirTemp(tempDir, "heif-")

	if err != nil {
		return err
	}

	defer func() { _ = os.RemoveAll(dir) }()

	ext := filepath.Ext(c.HeifOutput)
	stagedName := filepath.Join(dir, "output"+ext)
	args[len(args)-1] = stagedName

	if err = budget.Run(c.Cmd, stderr); err != nil {
		return err
	}

	// The files are used only if heif-dec wrote as many as the header lists images, so that the primary image
	// is not taken from another position.
	entries, err := os.ReadDir(dir)

	switch {
	case err != nil:
		return err
	case len(entries) != max(c.HeifOutputs, 1):
		return fmt.Errorf("convert: heif-dec wrote %d %s files for %d images", len(entries), strings.TrimPrefix(ext, "."), c.HeifOutputs)
	case len(entries) > 1:
		stagedName = filepath.Join(dir, "output-"+strconv.Itoa(c.HeifIndex)+ext)
	}

	if !fs.FileExists(stagedName) {
		return fmt.Errorf("convert: heif-dec wrote no %s file for the primary image", strings.TrimPrefix(ext, "."))
	}

	return fs.Move(stagedName, c.HeifOutput, false)
}
