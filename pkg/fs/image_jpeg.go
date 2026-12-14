package fs

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"os"
	"slices"
)

const (
	// jpegBlockBytes is the size of one 8x8 block of 32-bit coefficients in Go's image/jpeg decoder.
	jpegBlockBytes = 64 * 4
	// decodeOverhead covers the decoder state, tables and read buffers of a single decode.
	decodeOverhead = MB
)

// MaxJpegScans is the largest number of scans accepted in a JPEG image. Set to 0 to disable the check.
var MaxJpegScans = 256

// ErrImageTooComplex is returned when the structure of an image exceeds a supported limit.
var ErrImageTooComplex = errors.New("image structure exceeds the supported limit")

// jpegComponent is a frame component identifier with its sampling factors and quantization table.
type jpegComponent struct {
	ID, H, V, Tq int
}

// jpegHeader describes the first image of a JPEG stream as declared by its markers.
type jpegHeader struct {
	Marker     byte // Frame header marker code, or 0 if none was read.
	Precision  int
	Width      int
	Height     int
	Components []jpegComponent
	Scans      int
	AdobeRGB   bool // The last Adobe APP14 segment marks the color transform as unknown.
	JFIF       bool // The last APP0 segment is a JFIF header, which makes Go decode three components as YCbCr.
}

// readJpegHeader reads the markers of the first image in a JPEG stream without decoding its scans, and
// stops after the frame header if untilFrame is set. A stream that ends early returns what was read.
func readJpegHeader(reader io.Reader, untilFrame bool) (h jpegHeader, err error) {
	r := bufio.NewReaderSize(reader, 32*1024)

	// The stream starts with an SOI marker; anything else is left to the decoder.
	if soi, peekErr := r.Peek(2); peekErr != nil || soi[0] != 0xFF || soi[1] != 0xD8 {
		return h, errUnsupportedImageFormat
	} else if _, err = r.Discard(2); err != nil {
		return h, err
	}

	for {
		// Bytes between segments and entropy-coded data are skipped up to the next marker, as libjpeg does.
		b, readErr := r.ReadByte()

		if readErr != nil {
			return h, readErr
		} else if b != 0xFF {
			continue
		}

		// Skip fill bytes before the marker code.
		marker := byte(0xFF)
		for marker == 0xFF {
			if marker, err = r.ReadByte(); err != nil {
				return h, err
			}
		}

		switch {
		case marker == 0x00 || marker == 0x01 || marker >= 0xD0 && marker <= 0xD7:
			// Stuffed byte, TEM or restart marker without a length field.
			continue
		case marker == 0xD8 || marker == 0xD9:
			// The image ends at EOI, and decoders stop at a second SOI.
			return h, nil
		case marker == 0xDA:
			if untilFrame {
				return h, errUnsupportedImageFormat
			}

			h.Scans++
		}

		// Every other marker carries a length field that includes its own two bytes.
		var size [2]byte
		if _, err = io.ReadFull(r, size[:]); err != nil {
			return h, err
		}

		n := int(binary.BigEndian.Uint16(size[:])) - 2

		switch {
		case isJpegFrameMarker(marker) && h.Marker == 0:
			// SOF0 to SOF15, except DHT (C4), JPG (C8) and DAC (CC), declare the frame. Only the first
			// valid one is read, and an invalid one ends the walk only when the frame is all that is needed.
			payload := make([]byte, max(n, 0))
			if _, err = io.ReadFull(r, payload); err != nil {
				return h, err
			} else if err = h.parseFrame(marker, payload); untilFrame {
				return h, err
			}
		case marker == 0xE0 && n >= 5:
			// Like the decoder, every APP0 segment decides whether the stream is JFIF.
			var app [5]byte
			if _, err = io.ReadFull(r, app[:]); err != nil {
				return h, err
			} else if _, err = r.Discard(n - 5); err != nil {
				return h, err
			}

			h.JFIF = bytes.Equal(app[:], []byte("JFIF\x00"))
		case marker == 0xEE && n >= 12:
			var app [12]byte
			if _, err = io.ReadFull(r, app[:]); err != nil {
				return h, err
			} else if bytes.Equal(app[:5], []byte("Adobe")) {
				h.AdobeRGB = app[11] == 0
			}

			if _, err = r.Discard(n - 12); err != nil {
				return h, err
			}
		case n <= 0:
			// A shorter length skips nothing, and reading continues after the field.
			continue
		default:
			if _, err = r.Discard(n); err != nil {
				return h, err
			}
		}
	}
}

// isJpegFrameMarker reports whether a marker code starts a frame header.
func isJpegFrameMarker(marker byte) bool {
	return marker >= 0xC0 && marker <= 0xCF && marker != 0xC4 && marker != 0xC8 && marker != 0xCC
}

// parseFrame reads a frame header from its segment payload.
func (h *jpegHeader) parseFrame(marker byte, payload []byte) error {
	if len(payload) < 6 {
		return errUnsupportedImageFormat
	} else if count := int(payload[5]); count < 1 || count > 4 || len(payload) != 6+3*count {
		return errUnsupportedImageFormat
	}

	h.Marker = marker
	h.Precision = int(payload[0])
	h.Height = int(binary.BigEndian.Uint16(payload[1:3]))
	h.Width = int(binary.BigEndian.Uint16(payload[3:5]))
	h.Components = make([]jpegComponent, 0, payload[5])

	for c := range slices.Chunk(payload[6:], 3) {
		h.Components = append(h.Components, jpegComponent{ID: int(c[0]), H: int(c[1] >> 4), V: int(c[1] & 0x0F), Tq: int(c[2])})
	}

	return nil
}

// Progressive reports whether the frame is progressive, so that Go keeps the coefficients of all blocks.
func (h jpegHeader) Progressive() bool {
	return h.Marker == 0xC2
}

// Decodable reports whether Go's image/jpeg accepts the frame header, mirroring the checks of its SOF parser.
func (h jpegHeader) Decodable() bool {
	count := len(h.Components)

	if h.Marker < 0xC0 || h.Marker > 0xC2 || h.Precision != 8 || (count != 1 && count != 3 && count != 4) {
		return false
	}

	maxH, maxV := 1, 1

	for i, c := range h.Components {
		if c.H < 1 || c.H > 4 || c.V < 1 || c.V > 4 || c.H == 3 || c.V == 3 || c.Tq > 3 {
			return false
		}

		for _, prev := range h.Components[:i] {
			if prev.ID == c.ID {
				return false
			}
		}

		maxH, maxV = max(maxH, c.H), max(maxV, c.V)
	}

	for i, c := range h.Components {
		switch hv := c.H<<4 | c.V; {
		case count == 3 && (maxH%c.H != 0 || maxV%c.V != 0):
			return false
		case count == 4 && i == 0 && hv != 0x11 && hv != 0x22:
			return false
		case count == 4 && (i == 1 || i == 2) && hv != 0x11:
			return false
		case count == 4 && i == 3 && (c.H != h.Components[0].H || c.V != h.Components[0].V):
			return false
		}
	}

	return true
}

// DecodeBytes estimates the memory Go's image/jpeg decoder allocates for the frame, mirroring its
// output planes, coefficient buffers and color conversion. Frames whose header it rejects return 0.
func (h jpegHeader) DecodeBytes() int64 {
	if !h.Decodable() {
		return 0
	}

	// A single component is never subsampled.
	count := len(h.Components)
	factors := make([][2]int64, count)
	maxH, maxV := int64(1), int64(1)

	for i, c := range h.Components {
		if count > 1 {
			factors[i] = [2]int64{int64(c.H), int64(c.V)}
		} else {
			factors[i] = [2]int64{1, 1}
		}

		maxH, maxV = max(maxH, factors[i][0]), max(maxV, factors[i][1])
	}

	width, height := int64(h.Width), int64(h.Height)
	mxx := (width + 8*maxH - 1) / (8 * maxH)
	myy := (height + 8*maxV - 1) / (8 * maxV)
	planeW, planeH := 8*maxH*mxx, 8*maxV*myy
	total := planeW * planeH

	if count > 1 {
		total += 2 * jpegChromaBytes(factors, planeW, planeH, maxH, maxV)

		// Four components add a black plane and a CMYK image, and RGB adds an RGBA image.
		if count == 4 {
			total += 8*factors[3][0]*mxx*8*factors[3][1]*myy + 4*width*height
		} else if !h.JFIF && (h.AdobeRGB || (h.Components[0].ID == 'R' && h.Components[1].ID == 'G' && h.Components[2].ID == 'B')) {
			total += 4 * width * height
		}
	}

	if h.Progressive() {
		for _, f := range factors {
			total += mxx * myy * f[0] * f[1] * jpegBlockBytes
		}
	}

	return total + decodeOverhead
}

// jpegChromaBytes returns the size of one chroma plane, which is full size unless both chroma components
// share one of the subsampling ratios image.YCbCr supports and the first component has the largest factors.
func jpegChromaBytes(factors [][2]int64, planeW, planeH, maxH, maxV int64) int64 {
	cb, cr := factors[1], factors[2]

	if cb != cr || factors[0] != [2]int64{maxH, maxV} {
		return planeW * planeH
	}

	switch [2]int64{maxH / cb[0], maxV / cb[1]} {
	case [2]int64{1, 1}, [2]int64{1, 2}, [2]int64{2, 1}, [2]int64{2, 2}, [2]int64{4, 1}, [2]int64{4, 2}:
		return planeW / (maxH / cb[0]) * (planeH / (maxV / cb[1]))
	default:
		return planeW * planeH
	}
}

// CheckJpegDecode reads the markers of a JPEG stream and returns ErrImageTooComplex when its first image
// has more than MaxJpegScans scans, or ErrImageTooLarge when the estimated decode memory it also returns
// exceeds MaxDecodeBytes. Without a frame header to estimate from, it returns 0 and leaves the stream
// to the decoder.
func CheckJpegDecode(reader io.Reader) (int64, error) {
	if reader == nil || MaxJpegScans <= 0 && MaxDecodeBytes <= 0 {
		return 0, nil
	}

	h, _ := readJpegHeader(reader, false)

	if MaxJpegScans > 0 && h.Scans > MaxJpegScans {
		return 0, ErrImageTooComplex
	} else if h.Marker == 0 {
		return 0, nil
	}

	encoding := "baseline"

	if h.Progressive() {
		encoding = "progressive"
	}

	estimate := h.DecodeBytes()

	return estimate, ExceedsDecodeBudget(estimate, fmt.Sprintf("%dx%d %s JPEG", h.Width, h.Height, encoding))
}

// CheckJpegScans reads the markers of a JPEG stream and returns ErrImageTooComplex when its first image
// contains more than MaxJpegScans scans. Streams that are not JPEG, or that end early, are ignored.
func CheckJpegScans(reader io.Reader) error {
	if MaxJpegScans <= 0 || reader == nil {
		return nil
	}

	if h, _ := readJpegHeader(reader, false); h.Scans > MaxJpegScans {
		return ErrImageTooComplex
	}

	return nil
}

// CheckJpegScansFile runs CheckJpegScans on the specified file.
func CheckJpegScansFile(fileName string) (err error) {
	file, err := os.Open(fileName) //nolint:gosec // fileName is supplied by the caller and may point to user media
	if err != nil {
		return err
	}

	defer func() {
		if closeErr := file.Close(); closeErr != nil && err == nil {
			err = closeErr
		}
	}()

	return CheckJpegScans(file)
}

// jpegFrameConfig returns the dimensions and color model declared by the first frame header of a JPEG
// stream, so that its size is known even when the Go decoder does not support its encoding.
func jpegFrameConfig(reader io.Reader) (image.Config, error) {
	h, err := readJpegHeader(reader, true)

	if err != nil {
		return image.Config{}, err
	} else if h.Marker == 0 {
		return image.Config{}, errUnsupportedImageFormat
	}

	// A height of 0 is defined later in the stream, which is not supported here.
	if h.Width == 0 || h.Height == 0 {
		return image.Config{}, errUnsupportedImageFormat
	}

	cfg := image.Config{Width: h.Width, Height: h.Height, ColorModel: color.YCbCrModel}

	switch len(h.Components) {
	case 1:
		cfg.ColorModel = color.GrayModel
	case 4:
		cfg.ColorModel = color.CMYKModel
	}

	return cfg, nil
}
