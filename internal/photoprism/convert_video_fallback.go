package photoprism

import (
	"slices"
	"strings"
	"sync"

	"github.com/photoprism/photoprism/internal/ffmpeg/encode"
)

// transcodeDriversDocsUrl links to the setup notes for hardware transcoding.
const transcodeDriversDocsUrl = "https://docs.photoprism.app/getting-started/troubleshooting/docker/#hardware-transcoding"

// transcodeDriverErrors are FFmpeg messages that show a hardware encoder could not be initialized,
// typically because its drivers or runtime libraries are not installed.
var transcodeDriverErrors = []string{
	"Error creating a MFX session",
	"Selected ratecontrol mode is unsupported",
	"Failed to initialise VAAPI connection",
	"No VA display found",
	"Cannot load libcuda",
	"Cannot load libnvidia-encode",
	"minimum required Nvidia driver for nvenc",
	"Driver does not support the required nvenc API version",
}

// transcodeDriverContexts are the FFmpeg log contexts of each encoder and the devices it requires, such as
// the VA-API device Quick Sync runs on; transcodeDriverErrors count only on lines that start with one of
// them. NVENC probes other devices for decoding, which may fail without affecting it, so only its own counts.
var transcodeDriverContexts = map[encode.Encoder][]string{
	encode.IntelAvc:  {"QSV", "VAAPI", "AVHWDeviceContext", "h264_qsv"},
	encode.VaapiAvc:  {"VAAPI", "AVHWDeviceContext", "h264_vaapi"},
	encode.NvidiaAvc: {"h264_nvenc"},
}

var (
	// transcodeFallbacks remembers the hardware encoders that failed since they last succeeded.
	transcodeFallbacks   = make(map[encode.Encoder]struct{})
	transcodeFallbacksMu sync.Mutex

	// transcodeDriverWarnings remembers the hardware encoders reported as missing drivers.
	transcodeDriverWarnings = make(map[encode.Encoder]struct{})
)

// transcodeDriversMissing reports whether FFmpeg's error output shows that a hardware encoder could not be
// initialized, as when its drivers or runtime libraries are missing.
func transcodeDriversMissing(encoder encode.Encoder, outputs ...string) bool {
	for _, output := range outputs {
		for line := range strings.Lines(output) {
			if !transcodeDriverContext(encoder, line) {
				continue
			}

			for _, msg := range transcodeDriverErrors {
				if strings.Contains(line, msg) {
					return true
				}
			}
		}
	}

	return false
}

// transcodeDriverContext reports whether a line of FFmpeg output starts with the log prefix of the encoder
// or its device, such as "[QSV @ 0x5d1c]".
func transcodeDriverContext(encoder encode.Encoder, line string) bool {
	if !strings.HasPrefix(line, "[") {
		return false
	}

	name, _, found := strings.Cut(line[1:], " @ ")

	return found && slices.Contains(transcodeDriverContexts[encoder], name)
}

// firstTranscodeDriverWarning reports whether missing drivers have not yet been reported for the encoder in
// this process, and records them as reported.
func firstTranscodeDriverWarning(encoder encode.Encoder) bool {
	transcodeFallbacksMu.Lock()
	defer transcodeFallbacksMu.Unlock()

	if _, found := transcodeDriverWarnings[encoder]; found {
		return false
	}

	transcodeDriverWarnings[encoder] = struct{}{}

	return true
}

// firstTranscodeFallback records a failed hardware encoder and reports whether it is the first failure since
// the encoder last succeeded. A GPU that cannot be used fails for every file, so later failures are not warnings.
func firstTranscodeFallback(encoder encode.Encoder) bool {
	transcodeFallbacksMu.Lock()
	defer transcodeFallbacksMu.Unlock()

	if _, found := transcodeFallbacks[encoder]; found {
		return false
	}

	transcodeFallbacks[encoder] = struct{}{}

	return true
}

// clearTranscodeFallback forgets the recorded failure of an encoder after it succeeded.
func clearTranscodeFallback(encoder encode.Encoder) {
	transcodeFallbacksMu.Lock()
	defer transcodeFallbacksMu.Unlock()

	delete(transcodeFallbacks, encoder)
}

// resetTranscodeFallbacks forgets the logged fallbacks and driver warnings, so that tests start from the
// state of a new process.
func resetTranscodeFallbacks() {
	transcodeFallbacksMu.Lock()
	defer transcodeFallbacksMu.Unlock()

	clear(transcodeFallbacks)
	clear(transcodeDriverWarnings)
}
