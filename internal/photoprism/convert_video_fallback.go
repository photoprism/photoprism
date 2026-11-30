package photoprism

import (
	"slices"
	"strconv"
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

// transcodeDeviceEncoders are the encoders whose commands create no hardware device other than their own, so
// that a device FFmpeg could not create, which it reports without a log context, is theirs. NVENC is not one,
// since its "-hwaccel auto" probe may fail to create other devices and then continue.
var transcodeDeviceEncoders = []encode.Encoder{encode.IntelAvc, encode.VaapiAvc}

var (
	// transcodeFallbacks remembers the hardware encoders that failed since they last succeeded.
	transcodeFallbacks   = make(map[encode.Encoder]struct{})
	transcodeFallbacksMu sync.Mutex

	// transcodeDriverWarnings remembers the hardware encoders reported as missing drivers.
	transcodeDriverWarnings = make(map[encode.Encoder]struct{})
)

// transcodeDriversMissing reports whether FFmpeg's error output shows that a hardware encoder could not be
// initialized, as when its drivers, runtime libraries or device are missing.
func transcodeDriversMissing(encoder encode.Encoder, outputs ...string) bool {
	for _, output := range outputs {
		for line := range strings.Lines(output) {
			if transcodeDeviceFailed(line) && slices.Contains(transcodeDeviceEncoders, encoder) {
				return true
			}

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

// transcodeDeviceFailed reports whether a line of FFmpeg output is its message for a hardware device that could
// not be created, such as "Device creation failed: -542398533." when no GPU device is accessible.
func transcodeDeviceFailed(line string) bool {
	code, found := strings.CutPrefix(strings.TrimRight(line, "\r\n"), "Device creation failed: ")

	if !found {
		return false
	}

	code, found = strings.CutSuffix(code, ".")

	if _, err := strconv.Atoi(code); !found || err != nil {
		return false
	}

	return true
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
