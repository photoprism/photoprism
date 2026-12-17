package fs

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"

	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"
	"golang.org/x/image/webp"
)

type imageFormat int

const (
	imageFormatUnknown imageFormat = iota
	imageFormatJPEG
	imageFormatPNG
	imageFormatGIF
	imageFormatBMP
	imageFormatTIFF
	imageFormatWEBP
)

var errUnsupportedImageFormat = fmt.Errorf("unsupported image format")

// openImageSection opens a file and returns a bounded reader spanning its current size.
func openImageSection(fileName string) (file *os.File, reader *io.SectionReader, err error) {
	file, err = os.Open(fileName) //nolint:gosec // fileName is supplied by the caller and may point to user media
	if err != nil {
		return nil, nil, err
	}

	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, nil, err
	}

	return file, io.NewSectionReader(file, 0, info.Size()), nil
}

// DecodeImageFile opens and decodes a natively supported image file using direct format decoders.
func DecodeImageFile(fileName string) (_ image.Image, _ string, err error) {
	file, reader, err := openImageSection(fileName)
	if err != nil {
		return nil, "", err
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil && err == nil {
			err = closeErr
		}
	}()

	return decodeImage(reader)
}

// DecodeImageConfigFile opens a natively supported image file and decodes only its config.
func DecodeImageConfigFile(fileName string) (_ image.Config, _ string, err error) {
	file, reader, err := openImageSection(fileName)
	if err != nil {
		return image.Config{}, "", err
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil && err == nil {
			err = closeErr
		}
	}()

	return decodeImageConfig(reader)
}

// DecodeImageData decodes a natively supported image from a bounded in-memory buffer.
func DecodeImageData(data []byte) (image.Image, string, error) {
	reader := bytes.NewReader(data)
	return decodeImage(io.NewSectionReader(reader, 0, int64(len(data))))
}

// DecodeImageConfigData decodes the config for a natively supported in-memory image buffer.
func DecodeImageConfigData(data []byte) (image.Config, string, error) {
	reader := bytes.NewReader(data)
	return decodeImageConfig(io.NewSectionReader(reader, 0, int64(len(data))))
}

// decodeImage decodes a bounded image reader by dispatching to the matching direct decoder.
func decodeImage(reader *io.SectionReader) (image.Image, string, error) {
	format, err := detectImageFormat(reader)
	if err != nil {
		return nil, "", err
	}

	// The geometry is validated before the pixel data is read, so an image is only decoded at
	// a resolution the configured limit allows.
	cfg, name, err := decodeConfig(reader, format)

	if err != nil {
		return nil, name, err
	} else if err = ExceedsPixelBudget(cfg.Width, cfg.Height, 1); err != nil {
		return nil, name, err
	} else if _, err = reader.Seek(0, io.SeekStart); err != nil {
		return nil, name, err
	}

	// The memory the decoder is estimated to need is checked as well, and a large decode waits for
	// memory that other large decodes hold and collects garbage first.
	estimate, allocated, err := checkDecodeMemory(reader, format, cfg)

	if err != nil {
		return nil, name, err
	}

	end, err := BeginDecode(estimate, allocated)

	if err != nil {
		return nil, name, err
	}

	defer end()

	switch format {
	case imageFormatJPEG:
		img, err := jpeg.Decode(reader)
		return img, "jpeg", err
	case imageFormatPNG:
		img, err := png.Decode(reader)
		return img, "png", err
	case imageFormatGIF:
		img, err := gif.Decode(reader)
		return img, "gif", err
	case imageFormatBMP:
		img, err := bmp.Decode(reader)
		return img, "bmp", err
	case imageFormatTIFF:
		img, err := tiff.Decode(reader)
		return img, "tiff", err
	case imageFormatWEBP:
		img, err := webp.Decode(reader)
		return img, "webp", err
	default:
		return nil, "", errUnsupportedImageFormat
	}
}

// checkDecodeMemory returns the memory a decode is estimated to need and to allocate in total, or an
// error when the estimate exceeds MaxDecodeBytes or a JPEG has too many scans, leaving the reader at the start.
func checkDecodeMemory(reader *io.SectionReader, format imageFormat, cfg image.Config) (estimate, allocated int64, err error) {
	if format != imageFormatJPEG {
		var desc string
		estimate, allocated, desc = imageDecodeBytes(reader, format, cfg)
		return estimate, allocated, ExceedsDecodeBudget(estimate, desc)
	}

	estimate, err = CheckJpegDecode(reader)

	if _, seekErr := reader.Seek(0, io.SeekStart); err == nil {
		err = seekErr
	}

	return estimate, estimate, err
}

// decodeImageConfig decodes only the image config from a bounded reader.
func decodeImageConfig(reader *io.SectionReader) (image.Config, string, error) {
	format, err := detectImageFormat(reader)
	if err != nil {
		return image.Config{}, "", err
	}

	return decodeConfig(reader, format)
}

// decodeConfig decodes the image config for an already detected format.
func decodeConfig(reader *io.SectionReader, format imageFormat) (image.Config, string, error) {
	switch format {
	case imageFormatJPEG:
		cfg, err := jpeg.DecodeConfig(reader)

		// Read the frame header directly if the Go decoder cannot, e.g. for arithmetic coding.
		if err != nil {
			if _, seekErr := reader.Seek(0, io.SeekStart); seekErr == nil {
				if frameCfg, frameErr := jpegFrameConfig(reader); frameErr == nil {
					return frameCfg, "jpeg", nil
				}
			}
		}

		return cfg, "jpeg", err
	case imageFormatPNG:
		cfg, err := png.DecodeConfig(reader)
		return cfg, "png", err
	case imageFormatGIF:
		cfg, err := gif.DecodeConfig(reader)
		return cfg, "gif", err
	case imageFormatBMP:
		cfg, err := bmp.DecodeConfig(reader)

		// Read the header fields directly if the Go decoder cannot, e.g. for run-length encoding.
		if err != nil {
			if headerCfg, headerErr := BmpHeaderConfig(reader); headerErr == nil {
				return headerCfg, "bmp", nil
			}
		}

		return cfg, "bmp", err
	case imageFormatTIFF:
		cfg, err := tiff.DecodeConfig(reader)
		return cfg, "tiff", err
	case imageFormatWEBP:
		cfg, err := webp.DecodeConfig(reader)
		return cfg, "webp", err
	default:
		return image.Config{}, "", errUnsupportedImageFormat
	}
}

// ImageType returns the type of the image data as detected from its header, or TypeUnknown if it is not an image
// format the decoders read.
func ImageType(data []byte) Type {
	header := data[:min(16, len(data))]

	switch {
	case isJPEGHeader(header):
		return ImageJpeg
	case IsPNGHeader(header):
		return ImagePng
	case isGIFHeader(header):
		return ImageGif
	case isBMPHeader(header):
		return ImageBmp
	case isWEBPHeader(header):
		return ImageWebp
	case IsTIFFHeader(header):
		return ImageTiff
	default:
		return TypeUnknown
	}
}

// detectImageFormat inspects the header bytes and validates TIFF offsets before decode.
func detectImageFormat(reader *io.SectionReader) (imageFormat, error) {
	headerSize := reader.Size()
	if headerSize <= 0 {
		return imageFormatUnknown, io.ErrUnexpectedEOF
	}

	header := make([]byte, min(16, int(headerSize)))
	if _, err := reader.ReadAt(header, 0); err != nil && err != io.EOF {
		return imageFormatUnknown, err
	}

	switch ImageType(header) {
	case ImageJpeg:
		return imageFormatJPEG, nil
	case ImagePng:
		return imageFormatPNG, nil
	case ImageGif:
		return imageFormatGIF, nil
	case ImageBmp:
		return imageFormatBMP, nil
	case ImageWebp:
		return imageFormatWEBP, nil
	case ImageTiff:
		if err := validateTIFFOffset(header, reader.Size()); err != nil {
			return imageFormatUnknown, err
		}
		return imageFormatTIFF, nil
	default:
		return imageFormatUnknown, errUnsupportedImageFormat
	}
}

// isJPEGHeader reports whether the header matches the JPEG SOI marker.
func isJPEGHeader(header []byte) bool {
	return len(header) >= 2 && header[0] == 0xff && header[1] == 0xd8
}

// IsPNGHeader reports whether the header matches the PNG signature.
func IsPNGHeader(header []byte) bool {
	return len(header) >= 8 && bytes.Equal(header[:8], []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a})
}

// isGIFHeader reports whether the header matches a GIF signature.
func isGIFHeader(header []byte) bool {
	return len(header) >= 6 && (bytes.Equal(header[:6], []byte("GIF87a")) || bytes.Equal(header[:6], []byte("GIF89a")))
}

// isBMPHeader reports whether the header matches a BMP signature.
func isBMPHeader(header []byte) bool {
	return len(header) >= 2 && header[0] == 'B' && header[1] == 'M'
}

// isWEBPHeader reports whether the header matches a RIFF WEBP container.
func isWEBPHeader(header []byte) bool {
	return len(header) >= 12 && bytes.Equal(header[:4], []byte("RIFF")) && bytes.Equal(header[8:12], []byte("WEBP"))
}

// IsTIFFHeader reports whether the header matches a classic TIFF signature.
func IsTIFFHeader(header []byte) bool {
	return len(header) >= 8 && (bytes.Equal(header[:4], []byte{0x49, 0x49, 0x2a, 0x00}) || bytes.Equal(header[:4], []byte{0x4d, 0x4d, 0x00, 0x2a}))
}

// tiffByteOrder returns the byte order of a classic TIFF header, and false if it is not one.
func tiffByteOrder(header []byte) (binary.ByteOrder, bool) {
	switch {
	case len(header) < 4:
		return nil, false
	case bytes.Equal(header[:4], []byte{0x49, 0x49, 0x2a, 0x00}):
		return binary.LittleEndian, true
	case bytes.Equal(header[:4], []byte{0x4d, 0x4d, 0x00, 0x2a}):
		return binary.BigEndian, true
	default:
		return nil, false
	}
}

// validateTIFFOffset checks the initial TIFF IFD offset against the bounded reader size.
func validateTIFFOffset(header []byte, size int64) error {
	if len(header) < 8 {
		return io.ErrUnexpectedEOF
	}

	order, ok := tiffByteOrder(header)
	if !ok {
		return fmt.Errorf("invalid TIFF header")
	}

	ifdOffset := int64(order.Uint32(header[4:8]))
	if ifdOffset < 0 || ifdOffset >= size {
		return fmt.Errorf("invalid TIFF: IFD offset %d exceeds file size %d", ifdOffset, size)
	}

	return nil
}
