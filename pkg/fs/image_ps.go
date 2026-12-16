package fs

import (
	"io"
	"math"
	"regexp"
	"strconv"
)

const (
	// psChunkBytes is the size of the blocks a PostScript file is scanned in.
	psChunkBytes = 4 * MB
	// psOverlapBytes is the overlap of consecutive blocks, longer than a bounding box comment.
	psOverlapBytes = KB
)

// psBoundingBox matches the bounding box comments of a PostScript file at the start of a line.
var psBoundingBox = regexp.MustCompile(`(?:^|[\r\n])%%(?:HiRes)?BoundingBox:[ \t]*([-+.\deE]+)[ \t]+([-+.\deE]+)[ \t]+([-+.\deE]+)[ \t]+([-+.\deE]+)`)

// PostScriptBoundingBox returns the longest side in points of all bounding box comments (%%BoundingBox and
// %%HiResBoundingBox) in a PostScript or EPS file, and false if there is none.
func PostScriptBoundingBox(reader io.ReaderAt, size int64) (side float64, found bool) {
	chunk := make([]byte, psChunkBytes+psOverlapBytes)

	for offset := int64(0); offset < size; offset += psChunkBytes {
		n, err := reader.ReadAt(chunk[:min(int64(len(chunk)), size-offset)], offset)

		if err != nil && err != io.EOF {
			return 0, false
		}

		for _, m := range psBoundingBox.FindAllSubmatch(chunk[:n], -1) {
			var v [4]float64

			for i := range v {
				if v[i], err = strconv.ParseFloat(string(m[i+1]), 64); err != nil {
					return 0, false
				}
			}

			side, found = max(side, math.Abs(v[2]-v[0]), math.Abs(v[3]-v[1])), true
		}
	}

	return side, found
}
