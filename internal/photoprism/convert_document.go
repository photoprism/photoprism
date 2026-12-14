package photoprism

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"time"

	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/proc"
)

const (
	// pageInfoTimeout limits the time Ghostscript may take to report the size of the first page.
	pageInfoTimeout = 30 * time.Second
	// defaultPaperFit is the long side of an A4 page in points plus one, which also fits a US Letter page.
	defaultPaperFit = 843
	// documentDensity is the resolution in dots per inch at which ImageMagick renders PDF pages.
	documentDensity = 300
)

// pdfInfoPage matches the size Ghostscript reports for the first page of a PDF document.
var pdfInfoPage = regexp.MustCompile(`(?m)^Page 1 (?:UserUnit: ([+.\d]+)\s+)?MediaBox: \[\s*([-+.\deE]+)\s+([-+.\deE]+)\s+([-+.\deE]+)\s+([-+.\deE]+)\s*\]`)

// pdfContent reports whether a file starts with the signature of a PDF document, after an optional byte order
// mark and line breaks, so that Ghostscript reads it as PDF rather than running it as PostScript.
func pdfContent(fileName string) bool {
	file, err := os.Open(fileName) //nolint:gosec // callers pass media files they selected

	if err != nil {
		return false
	}

	defer file.Close()

	head := make([]byte, 64)
	n, _ := file.Read(head)
	head = bytes.TrimLeft(bytes.TrimPrefix(head[:n], []byte{0xEF, 0xBB, 0xBF}), "\r\n")

	return bytes.HasPrefix(head, []byte("%PDF-"))
}

// markupContent reports whether a file starts with markup, such as XML or SVG, after an optional byte order mark
// and whitespace, or is compressed with gzip or bzip2, so that ImageMagick does not render it as SVG whatever its
// extension.
func markupContent(fileName string) bool {
	file, err := os.Open(fileName) //nolint:gosec // callers pass media files they selected

	if err != nil {
		return false
	}

	defer file.Close()

	head := make([]byte, 64)
	n, _ := file.Read(head)
	head = head[:n]

	// ImageMagick decompresses gzip and bzip2 by itself.
	if bytes.HasPrefix(head, []byte{0x1F, 0x8B}) || bytes.HasPrefix(head, []byte("BZh")) {
		return true
	}

	head = bytes.TrimLeft(bytes.TrimPrefix(head, []byte{0xEF, 0xBB, 0xBF}), " \t\r\n")

	// A tag, declaration or processing instruction, not a binary header that starts with "<".
	return len(head) > 1 && head[0] == '<' && (head[1] == '?' || head[1] == '!' || head[1] >= 'a' && head[1] <= 'z' || head[1] >= 'A' && head[1] <= 'Z')
}

// svgSizeArgs returns the rsvg-convert arguments that render an SVG file within the size its root element
// declares, or within pageBox if it is larger or cannot be read for certain, keeping the aspect ratio. Explicit
// dimensions also apply when CSS sets a different size.
func (w *Convert) svgSizeArgs(f *MediaFile) []string {
	fitBox := pageBox(w.conf.PngSize(), w.conf.ResolutionLimit())
	width, height := fitBox, fitBox

	if file, err := os.Open(f.FileName()); err == nil {
		svgWidth, svgHeight, ok := fs.SvgSize(file)
		_ = file.Close()

		if ok && svgWidth <= float64(fitBox) && svgHeight <= float64(fitBox) {
			width, height = max(int(math.Ceil(svgWidth)), 1), max(int(math.Ceil(svgHeight)), 1)
		}
	}

	return []string{"-a", "-w", strconv.Itoa(width), "-h", strconv.Itoa(height)}
}

// postScriptSide returns the longest side in points that the bounding box comments of a PostScript or EPS file
// declare, and false if there are none.
func postScriptSide(fileName string) (float64, bool) {
	file, err := os.Open(fileName) //nolint:gosec // callers pass media files they selected

	if err != nil {
		return 0, false
	}

	defer file.Close()

	info, err := file.Stat()

	if err != nil {
		return 0, false
	}

	return fs.PostScriptBoundingBox(file, info.Size())
}

// pdfPageSide returns the longest side in points of the first page of a PDF document, scaled by its user space
// unit, as Ghostscript reads it, so that the size matches the page it renders.
func (w *Convert) pdfPageSide(fileName string) (float64, bool) {
	bin, err := exec.LookPath("gs")

	if err != nil {
		return 0, false
	}

	var out limitedBuffer

	// #nosec G204 -- the file name is passed as a single argument.
	cmd := exec.Command(bin, "-q", "-dNODISPLAY", "-dSAFER", "-dBATCH", "-dNOPAUSE", "-dPDFINFO", "-dFirstPage=1", "-dLastPage=1", "-f"+fileName)
	cmd.Stdout, cmd.Stderr, cmd.Env = &out, io.Discard, w.cmdEnv("")

	// Output that reached the limit may lack the page size.
	if err = proc.Run(cmd, pageInfoTimeout); err != nil || out.Len() >= fs.MB {
		return 0, false
	}

	side := 0.0

	for _, m := range pdfInfoPage.FindAllSubmatch(out.Bytes(), -1) {
		var v [4]float64

		for i := range v {
			if v[i], err = strconv.ParseFloat(string(m[i+2]), 64); err != nil {
				return 0, false
			}
		}

		unit := 1.0

		if len(m[1]) > 0 {
			if unit, err = strconv.ParseFloat(string(m[1]), 64); err != nil {
				return 0, false
			}
		}

		side = max(side, math.Abs(v[2]-v[0])*max(unit, 1), math.Abs(v[3]-v[1])*max(unit, 1))
	}

	return side, side > 0
}

// limitedBuffer keeps the first MB written to it and discards the rest.
type limitedBuffer struct {
	bytes.Buffer
}

// Write implements io.Writer.
func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := fs.MB - b.Len(); room > 0 {
		b.Buffer.Write(p[:min(len(p), room)])
	}

	return len(p), nil
}

// fitArgs returns the ImageMagick defines with which Ghostscript scales a PDF or PostScript page to fit into
// a square of fit points, also for files ImageMagick reads as PDF or PostScript by their content.
func fitArgs(fit int) []string {
	size := fmt.Sprintf("%dx%d", fit, fit)

	// The EPS crop box would take precedence over the page fit.
	return []string{"-define", "pdf:fit-page=" + size, "-define", "eps:fit-page=" + size, "-define", "eps:use-cropbox=false"}
}

// pageBox returns the size in pixels to which a page that does not fit into box is scaled: box, or less if
// a square of that size would exceed the resolution limit in megapixels, so that the preview is indexed.
func pageBox(box, megapixels int) int {
	if megapixels <= 0 {
		return box
	}

	return min(box, int(math.Sqrt(float64(megapixels)*1000000)))
}

// documentPageArgs returns the density arguments for rendering the first page of a PDF document at 300 dpi, or,
// if the page does not fit into box pixels at that density or its size cannot be read, a page fit to pageBox.
func (w *Convert) documentPageArgs(f *MediaFile, box int) []string {
	args := []string{"-density", strconv.Itoa(documentDensity)}

	// Only a file that Ghostscript reads as PDF reports its page size truthfully.
	if !pdfContent(f.FileName()) {
		return append(args, fitArgs(pageBox(box, w.conf.ResolutionLimit())*72/documentDensity)...)
	} else if side, ok := w.pdfPageSide(f.FileName()); ok && side*documentDensity/72 <= float64(box) {
		return args
	}

	return append(args, fitArgs(pageBox(box, w.conf.ResolutionLimit())*72/documentDensity)...)
}

// vectorPageArgs returns the arguments for rendering an Illustrator, PostScript or EPS file at the default
// density of 72 dpi with a page fit: to the size of the first page Ghostscript reports for PDF-compatible content
// or the bounding box of PostScript, if smaller than pageBox, and otherwise to pageBox.
func (w *Convert) vectorPageArgs(f *MediaFile, box int) []string {
	fitBox := pageBox(box, w.conf.ResolutionLimit())

	switch {
	case pdfContent(f.FileName()):
		// A page fit to its own size renders as without one.
		if side, ok := w.pdfPageSide(f.FileName()); ok && side < float64(fitBox) {
			return fitArgs(int(math.Ceil(side)) + 1)
		}
	default:
		// A point more keeps the size Ghostscript rounds down to. Without a bounding box, ImageMagick renders
		// about the default paper size, which fits into one point more than an A4 page.
		if side, ok := postScriptSide(f.FileName()); ok && side < float64(fitBox) {
			return fitArgs(int(math.Ceil(side)) + 1)
		} else if !ok {
			return fitArgs(min(defaultPaperFit, fitBox))
		}
	}

	return fitArgs(fitBox)
}

// imagePageArgs returns the page fit defines for images ImageMagick converts, which only apply if their content
// is a PDF or PostScript page.
func (w *Convert) imagePageArgs(box int) []string {
	return fitArgs(pageBox(box, w.conf.ResolutionLimit()))
}
