package vision

import (
	"bytes"

	"github.com/photoprism/photoprism/pkg/http/scheme"
	"github.com/photoprism/photoprism/pkg/media"
)

// remoteImageData fetches and validates a remote image reference and returns its bytes. The reference must be an
// https or data URL, since media.ReadUrlImage rejects local paths, file: URLs, plain http and private targets, and
// its content must be JPEG or PNG (fs.PreviewImageTypes).
func remoteImageData(ref string) ([]byte, error) {
	return media.ReadUrlImage(ref, scheme.HttpsData)
}

// remoteImageDataUrl resolves a remote image reference to an inline data URL.
func remoteImageDataUrl(ref string) (string, error) {
	data, err := remoteImageData(ref)

	if err != nil {
		return "", err
	}

	return media.DataUrl(bytes.NewReader(data)), nil
}

// remoteImageBase64 resolves a remote image reference to raw base64-encoded image data.
func remoteImageBase64(ref string) (string, error) {
	data, err := remoteImageData(ref)

	if err != nil {
		return "", err
	}

	return media.DataBase64(bytes.NewReader(data)), nil
}
