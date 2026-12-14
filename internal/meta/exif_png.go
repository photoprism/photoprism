package meta

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"os"

	pngstructure "github.com/dsoprea/go-png-image-structure/v2"
)

// pngReadBuffer is the size of the buffer a PNG file is read through.
const pngReadBuffer = 64 << 10

// errPngNoHeader is returned for a PNG file whose first chunk is not a complete IHDR chunk.
var errPngNoHeader = errors.New("png: first chunk is not IHDR")

// parsePngExif returns the IHDR chunk of a PNG file, without its data, and its first eXIf chunk as the chunk
// slice the Exif lookup reads. Every complete chunk is read once to check its CRC, without keeping the image data,
// so files are refused where PngMediaParser.ParseFile refuses them; an incomplete chunk at the end is ignored.
func parsePngExif(fileName string) (*pngstructure.ChunkSlice, error) {
	f, err := os.Open(fileName) //nolint:gosec // callers pass the path of a media file to be indexed
	if err != nil {
		return nil, err
	}

	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, err
	} else if info.Size() > ExifMaxFileBytes {
		return nil, ErrExifFileTooLarge
	}

	r := bufio.NewReaderSize(f, pngReadBuffer)
	signature := make([]byte, len(pngstructure.PngSignature))

	if n, readErr := io.ReadFull(r, signature); n == 0 && readErr != nil {
		return nil, readErr
	} else if !bytes.Equal(signature, pngstructure.PngSignature[:]) {
		return nil, pngstructure.ErrNotPng
	}

	var chunks []*pngstructure.Chunk
	var exifFound bool
	offset := int64(len(signature))
	head := make([]byte, 8)
	sum := make([]byte, 4)
	buf := make([]byte, 32<<10)
	exifType := []byte(pngstructure.EXifChunkType)

chunks:
	for {
		if _, err = io.ReadFull(r, head); err != nil {
			break
		}

		offset += int64(len(head))
		length := binary.BigEndian.Uint32(head[:4])
		chunkType := head[4:8]

		// The first chunk must be IHDR, as NewChunkSlice requires.
		if len(chunks) == 0 && string(chunkType) != pngstructure.IHDRChunkType {
			return nil, errPngNoHeader
		}

		crc := crc32.Update(0, crc32.IEEETable, chunkType)
		var data []byte

		if !exifFound && bytes.Equal(chunkType, exifType) && int64(length) <= info.Size()-offset {
			data = make([]byte, length)

			if _, err = io.ReadFull(r, data); err != nil {
				break
			}

			crc = crc32.Update(crc, crc32.IEEETable, data)
		} else {
			for rest := int(length); rest > 0; rest -= len(buf) {
				n := min(rest, len(buf))

				if _, err = io.ReadFull(r, buf[:n]); err != nil {
					break chunks
				}

				crc = crc32.Update(crc, crc32.IEEETable, buf[:n])
			}
		}

		offset += int64(length) + int64(len(sum))

		if _, err = io.ReadFull(r, sum); err != nil {
			break
		} else if checksum := binary.BigEndian.Uint32(sum); checksum != crc {
			return nil, pngstructure.ErrCrcFailure
		} else if data != nil || len(chunks) == 0 {
			chunks = append(chunks, &pngstructure.Chunk{Length: length, Type: string(chunkType), Data: data, Crc: checksum})
			exifFound = exifFound || data != nil
		}
	}

	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	} else if len(chunks) == 0 {
		return nil, errPngNoHeader
	}

	return pngstructure.NewChunkSlice(chunks), nil
}
