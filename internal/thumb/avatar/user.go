package avatar

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"

	"github.com/gabriel-vasile/mimetype"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// ResolutionLimit is the maximum resolution of avatar images in megapixels.
const ResolutionLimit = 64

// ErrUnsupportedImage is returned for an avatar image whose header cannot be read.
var ErrUnsupportedImage = errors.New("unsupported avatar image")

// downloadImage downloads an avatar image, overridden only in tests.
var downloadImage = SafeDownload

// SetUserImageURL sets a new user avatar URL.
func SetUserImageURL(m *entity.User, imageUrl, imageSrc, thumbPath string) error {
	if imageUrl == "" {
		return nil
	}

	u, err := url.Parse(imageUrl)
	if err != nil {
		return fmt.Errorf("invalid avatar URL (%w)", err)
	}

	var imageName string

	tmpName := filepath.Join(os.TempDir(), rnd.Base36(64))

	// Remove the downloaded file under the name it has when this returns.
	current := tmpName
	defer func() {
		if current != "" {
			_ = os.Remove(current)
		}
	}()

	// Hardened remote fetch with SSRF and size limits.
	if err = downloadImage(tmpName, u.String(), nil); err != nil {
		return fmt.Errorf("failed to download avatar image (%w)", err)
	}

	if mimeType, mimeErr := mimetype.DetectFile(tmpName); mimeErr != nil {
		return fmt.Errorf("failed to detect avatar type (%w)", mimeErr)
	} else {
		switch {
		case mimeType.Is(header.ContentTypePng), mimeType.Is(header.ContentTypeAPng):
			imageName = tmpName + fs.ExtPng
		case mimeType.Is(header.ContentTypeJpeg):
			imageName = tmpName + fs.ExtJpeg
		default:
			return fmt.Errorf("invalid avatar image type %s", mimeType)
		}
	}

	if err = fs.Move(tmpName, imageName, true); err != nil {
		return fmt.Errorf("failed to rename avatar image (%w)", err)
	}

	current = imageName

	if err = SetUserImage(m, imageName, imageSrc, thumbPath); err != nil {
		return fmt.Errorf("failed to set avatar image (%w)", err)
	}

	current = ""

	if err = os.Remove(imageName); err != nil {
		return fmt.Errorf("failed to remove temporary file (%w)", err)
	}

	return nil
}

// SetUserImage sets a new user avatar image that checkImage accepts.
func SetUserImage(m *entity.User, imageName, imageSrc, thumbPath string) error {
	var conf *config.Config

	if conf = get.Config(); conf == nil {
		return fmt.Errorf("config required")
	}

	if thumbPath == "" {
		thumbPath = conf.ThumbCachePath()
	}

	if mediaFile, mediaErr := photoprism.NewMediaFile(imageName); mediaErr != nil {
		return mediaErr
	} else if checkErr := checkImage(mediaFile, conf.ResolutionLimit()); checkErr != nil {
		return checkErr
	} else if err := mediaFile.GenerateAvatarThumbnails(thumbPath, false); err != nil {
		return err
	} else {
		return m.SetAvatar(mediaFile.Hash(), imageSrc)
	}
}

// checkImage returns ErrUnsupportedImage for an avatar image whose header cannot be read, fs.ErrImageTooLarge
// for one above the given limit, at most ResolutionLimit, and fs.ErrImageTooComplex for a JPEG with more
// than fs.MaxJpegScans scans.
func checkImage(m *photoprism.MediaFile, limit int) error {
	if limit <= 0 || limit > ResolutionLimit {
		limit = ResolutionLimit
	}

	cfg, err := m.DecodeConfig()

	if err != nil {
		return fmt.Errorf("%w (%w)", ErrUnsupportedImage, err)
	}

	if resolution := int(math.Round(float64(cfg.Width) * float64(cfg.Height) / 1000000)); resolution > limit {
		return fmt.Errorf("%w (%d / %d MP)", fs.ErrImageTooLarge, resolution, limit)
	}

	return fs.CheckJpegScansFile(m.FileName())
}
