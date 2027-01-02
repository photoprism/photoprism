package encode

import (
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/media/video"
	"github.com/photoprism/photoprism/pkg/proc"
)

const (
	// decodersTimeout limits how long FFmpeg may take to list its decoders.
	decodersTimeout = 15 * time.Second
	// decodersRetry is the time to wait before the decoders are requested again after a failure.
	decodersRetry = time.Minute
	// decodersLimit is the maximum size of the decoder list in bytes.
	decodersLimit = 4 << 20
)

// decoder is an FFmpeg decoder and the codec it reads.
type decoder struct {
	name, codec string
}

// inputCodecs holds the "-codec_whitelist" value and what it is created from.
var inputCodecs struct {
	sync.Mutex
	bin      string
	exclude  video.Formats
	decoders []decoder
	list     string
	warned   bool
	retryAt  time.Time
}

var (
	// codecListRegexp matches the list of names in FFmpeg arguments and error messages.
	codecListRegexp = regexp.MustCompile(`(-codec_whitelist |not on whitelist ')[^' \r\n]+`)
	// codecListTailRegexp matches the rest of such a list at the start of output that was cut off.
	codecListTailRegexp = regexp.MustCompile(`^(` + regexp.QuoteMeta(proc.TailPrefix) + `)(?:[a-z ]*')?[\w.-]*(?:,[\w.-]+){4,}`)
)

// SetInputBin sets the FFmpeg binary that lists the available decoders. The list is read when it is first needed.
func SetInputBin(bin string) {
	inputCodecs.Lock()
	defer inputCodecs.Unlock()

	if inputCodecs.bin == bin {
		return
	}

	inputCodecs.bin = bin
	inputCodecs.decoders = nil
	inputCodecs.list = ""
	inputCodecs.warned = false
	inputCodecs.retryAt = time.Time{}
}

// setInputCodecExclude sets the codecs FFmpeg must not decode.
func setInputCodecExclude(exclude video.Formats) {
	inputCodecs.Lock()
	defer inputCodecs.Unlock()

	inputCodecs.exclude = exclude
	inputCodecs.list = ""
}

// InputCodecArgs returns the FFmpeg options that limit the decoders for a source file to those of codecs that
// are not excluded. It returns none if no codec is excluded or the decoders are unknown.
func InputCodecArgs() []string {
	if list := InputCodecWhitelist(); list != "" {
		return []string{"-codec_whitelist", list}
	}

	return nil
}

// InputCodecWhitelist returns the names of the decoders that may be used as the value of the FFmpeg
// "-codec_whitelist" option, or an empty string if they are not limited.
func InputCodecWhitelist() string {
	inputCodecs.Lock()
	defer inputCodecs.Unlock()

	if inputCodecs.bin == "" || len(inputCodecs.exclude) == 0 {
		return ""
	} else if inputCodecs.list != "" {
		return inputCodecs.list
	}

	if inputCodecs.decoders == nil {
		if time.Now().Before(inputCodecs.retryAt) {
			return ""
		}

		decoders, err := readDecoders(inputCodecs.bin)

		if err != nil {
			inputCodecs.retryAt = time.Now().Add(decodersRetry)

			if !inputCodecs.warned {
				inputCodecs.warned = true
				log.Warnf("ffmpeg: failed to list the available decoders (%s)", clean.Error(err))
			}

			return ""
		}

		inputCodecs.decoders = decoders
	}

	inputCodecs.list = allowedDecoders(inputCodecs.decoders, inputCodecs.exclude)

	return inputCodecs.list
}

// allowedDecoders returns the comma-separated names of the decoders for codecs that are not excluded.
func allowedDecoders(decoders []decoder, exclude video.Formats) string {
	names := make([]string, 0, len(decoders))

	for _, d := range decoders {
		if !exclude.Contains(d.name, d.codec) {
			names = append(names, d.name)
		}
	}

	// A name that no decoder has excludes all of them.
	if len(names) == 0 {
		return "none"
	}

	return strings.Join(names, ",")
}

// readDecoders returns the decoders of the specified FFmpeg binary.
func readDecoders(bin string) ([]decoder, error) {
	// #nosec G204 -- the binary is configured by the operator.
	cmd := exec.Command(bin, "-hide_banner", "-v", "error", "-decoders")

	stdout := proc.NewHead(decodersLimit)
	cmd.Stdout = stdout

	if err := proc.Run(cmd, decodersTimeout); stdout.Exceeded() {
		return nil, proc.ErrOutputTooLarge
	} else if err != nil {
		return nil, fmt.Errorf("%s: %w", proc.Name(cmd), err)
	}

	if decoders := parseDecoders(stdout.String()); len(decoders) > 0 {
		return decoders, nil
	}

	return nil, errors.New("no decoders found")
}

// parseDecoders returns the decoders in the output of "ffmpeg -decoders". Each line below the separator has
// flags, a name, and a description, which ends with the codec if its name is different.
func parseDecoders(s string) (decoders []decoder) {
	_, s, found := strings.Cut(s, " ------\n")

	if !found {
		return nil
	}

	for line := range strings.Lines(s) {
		fields := strings.Fields(line)

		if len(fields) < 2 {
			continue
		}

		d := decoder{name: fields[1], codec: fields[1]}

		if i := strings.LastIndex(line, "(codec "); i >= 0 {
			d.codec, _, _ = strings.Cut(line[i+len("(codec "):], ")")
		}

		decoders = append(decoders, d)
	}

	return decoders
}

// CleanOutput returns FFmpeg output without the list of decoder or format names in error messages.
func CleanOutput(s string) string {
	return codecListRegexp.ReplaceAllString(codecListTailRegexp.ReplaceAllString(s, "${1}..."), "${1}...")
}

// LogCmd returns an FFmpeg command as string for logging, without the list of decoder names.
func LogCmd(cmd *exec.Cmd) string {
	return CleanOutput(clean.Cmd(cmd))
}
