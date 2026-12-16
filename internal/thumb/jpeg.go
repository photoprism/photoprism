package thumb

import (
	"fmt"
	"image"
	"path/filepath"
	"runtime/debug"

	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
)

// Jpeg converts an image to JPEG, saves it, and returns the size of the saved image.
func Jpeg(srcFile, jpgFile string, orientation int) (cfg image.Config, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("jpeg: %s (panic)\nstack: %s", r, debug.Stack())
			log.Error(err)
		}
	}()

	// Resolve symlinks.
	if srcFile, err = fs.Resolve(srcFile); err != nil {
		log.Debugf("jpeg: %s in %s (resolve filename)", err, clean.Log(srcFile))
		return cfg, err
	}

	cfg, err = vipsConvert(srcFile, jpgFile, orientation)
	if err != nil {
		log.Debugf("jpeg: failed to open %s", clean.Log(filepath.Base(srcFile)))
		return cfg, err
	}

	return cfg, nil
}
