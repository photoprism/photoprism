package photoprism

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/proc"
)

// writePdf writes a one-page PDF document of width x height points to a file in dir, with the given
// MediaBox entry if box is set.
func writePdf(t *testing.T, dir, name string, width, height int, box bool) string {
	t.Helper()

	mediaBox := ""

	if box {
		mediaBox = fmt.Sprintf("/MediaBox [0 0 %d %d]", width, height)
	}

	content := fmt.Sprintf("0 0 1 rg 10 10 %d %d re f", width-20, height-20)
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		fmt.Sprintf("<< /Type /Page /Parent 2 0 R %s /Contents 4 0 R >>", mediaBox),
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
	}

	data := "%PDF-1.4\n"
	offsets := make([]int, len(objects))

	for i, o := range objects {
		offsets[i] = len(data)
		data += fmt.Sprintf("%d 0 obj\n%s\nendobj\n", i+1, o)
	}

	xref := len(data)
	data += fmt.Sprintf("xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)

	for _, o := range offsets {
		data += fmt.Sprintf("%010d 00000 n \n", o)
	}

	data += fmt.Sprintf("trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	fileName := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(fileName, []byte(data), fs.ModeFile))

	return fileName
}

func TestPdfContent(t *testing.T) {
	dir := t.TempDir()
	assert.True(t, pdfContent(writePdf(t, dir, "letter.pdf", 612, 792, true)))
	assert.True(t, pdfContent(writePdf(t, dir, "letter.eps", 612, 792, true)))
	fileName := filepath.Join(dir, "image.eps")
	require.NoError(t, os.WriteFile(fileName, []byte("%!PS-Adobe-3.0 EPSF-3.0\n%%BoundingBox: 0 0 300 200\n"), fs.ModeFile))
	assert.False(t, pdfContent(fileName))
	assert.False(t, pdfContent(filepath.Join(dir, "missing.pdf")))
}

func TestMarkupContent(t *testing.T) {
	dir := t.TempDir()

	// write returns the name of a file with data in dir.
	write := func(name string, data []byte) string {
		fileName := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))
		return fileName
	}

	assert.True(t, markupContent(write("svg.eps", []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`))))
	assert.True(t, markupContent(write("xml.psd", []byte("\xEF\xBB\xBF \n<?xml version=\"1.0\"?><svg/>"))))
	assert.True(t, markupContent(write("doctype.cin", []byte("<!DOCTYPE svg><svg/>"))))
	assert.True(t, markupContent(write("gzip.ai", []byte{0x1F, 0x8B, 0x08, 0x00})))
	assert.True(t, markupContent(write("bzip2.cin", []byte("BZh91AY&SY"))))
	assert.False(t, markupContent(write("tga.tga", []byte{0x3C, 0x00, 0x02, 0x00})))
	assert.False(t, markupContent(write("eps.eps", []byte("%!PS-Adobe-3.0 EPSF-3.0\n"))))
	assert.False(t, markupContent(filepath.Join(dir, "missing.eps")))
}

func TestConvert_svgSizeArgs(t *testing.T) {
	conf := config.NewMinimalTestConfig(t.TempDir())
	w := NewConvert(conf)
	dir := t.TempDir()
	fitBox := strconv.Itoa(pageBox(conf.PngSize(), conf.ResolutionLimit()))

	// svg returns a media file with an SVG document.
	svg := func(name, data string) *MediaFile {
		fileName := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(fileName, []byte(data), fs.ModeFile))
		f, err := NewMediaFile(fileName)
		require.NoError(t, err)
		return f
	}

	assert.Equal(t, []string{"-a", "-w", "400", "-h", "300"}, w.svgSizeArgs(svg("small.svg", `<svg width="400" height="300"/>`)))
	assert.Equal(t, []string{"-a", "-w", "11", "-h", "8"}, w.svgSizeArgs(svg("css.svg", `<svg width="10.5" height="7.2" style="width:30000px;height:30000px"/>`)))
	assert.Equal(t, []string{"-a", "-w", fitBox, "-h", fitBox}, w.svgSizeArgs(svg("large.svg", `<svg width="40000" height="300"/>`)))
	assert.Equal(t, []string{"-a", "-w", fitBox, "-h", fitBox}, w.svgSizeArgs(svg("unknown.svg", `<svg width="10em" height="10em"/>`)))
}

func TestPostScriptSide(t *testing.T) {
	dir := t.TempDir()
	fileName := filepath.Join(dir, "image.eps")
	require.NoError(t, os.WriteFile(fileName, []byte("%!PS-Adobe-3.0 EPSF-3.0\n%%BoundingBox: 0 0 300 200\n"), fs.ModeFile))
	side, ok := postScriptSide(fileName)
	require.True(t, ok)
	assert.Equal(t, 300.0, side)
	_, ok = postScriptSide(filepath.Join(dir, "missing.eps"))
	assert.False(t, ok)
}

func TestFitArgs(t *testing.T) {
	assert.Equal(t, []string{"-define", "pdf:fit-page=100x100", "-define", "eps:fit-page=100x100", "-define", "eps:use-cropbox=false"}, fitArgs(100))
}

func TestConvert_pdfPageSide(t *testing.T) {
	if _, err := exec.LookPath("gs"); err != nil {
		t.Skip("Ghostscript must be installed")
	}

	dir := t.TempDir()
	w := NewConvert(config.NewMinimalTestConfig(t.TempDir()))

	t.Run("Letter", func(t *testing.T) {
		side, ok := w.pdfPageSide(writePdf(t, dir, "letter.pdf", 612, 792, true))
		require.True(t, ok)
		assert.Equal(t, 792.0, side)
	})
	t.Run("FirstPageOnly", func(t *testing.T) {
		fileName := writePdf(t, dir, "two.pdf", 612, 792, true)
		data, err := os.ReadFile(fileName)
		require.NoError(t, err)
		// A second page of 200000 pt in the page tree, without a cross-reference entry, which Ghostscript repairs.
		text := strings.Replace(string(data), "/Kids [3 0 R] /Count 1", "/Kids [3 0 R 5 0 R] /Count 2", 1)
		text = strings.Replace(text, "xref", "5 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200000 200000] >>\nendobj\nxref", 1)
		require.NoError(t, os.WriteFile(fileName, []byte(text), fs.ModeFile))
		side, ok := w.pdfPageSide(fileName)
		require.True(t, ok)
		assert.Equal(t, 792.0, side)
	})
	t.Run("UserUnit", func(t *testing.T) {
		fileName := writePdf(t, dir, "unit.pdf", 612, 792, true)
		data, err := os.ReadFile(fileName)
		require.NoError(t, err)
		data = []byte(strings.Replace(string(data), "/MediaBox [0 0 612 792]", "/MediaBox [0 0 612 792] /UserUnit 10", 1))
		require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))
		side, ok := w.pdfPageSide(fileName)
		require.True(t, ok)
		assert.Equal(t, 7920.0, side)
	})
	t.Run("NotPdf", func(t *testing.T) {
		fileName := filepath.Join(dir, "text.pdf")
		require.NoError(t, os.WriteFile(fileName, []byte("not a pdf"), fs.ModeFile))
		_, ok := w.pdfPageSide(fileName)
		assert.False(t, ok)
	})
}

func TestLimitedBuffer(t *testing.T) {
	var b limitedBuffer
	n, err := b.Write(make([]byte, fs.MB+10))
	require.NoError(t, err)
	assert.Equal(t, fs.MB+10, n)
	assert.Equal(t, fs.MB, b.Len())
	n, err = b.Write([]byte("more"))
	require.NoError(t, err)
	assert.Equal(t, 4, n)
	assert.Equal(t, fs.MB, b.Len())
}

func TestPageArgs(t *testing.T) {
	if _, err := exec.LookPath("gs"); err != nil {
		t.Skip("Ghostscript must be installed")
	}

	dir := t.TempDir()
	conf := config.NewMinimalTestConfig(t.TempDir())
	w := NewConvert(conf)
	fitBox := pageBox(7680, conf.ResolutionLimit())

	// newFile returns a media file for fileName.
	newFile := func(t *testing.T, fileName string) *MediaFile {
		f, err := NewMediaFile(fileName)
		require.NoError(t, err)
		return f
	}

	letter := newFile(t, writePdf(t, dir, "letter.pdf", 612, 792, true))
	poster := newFile(t, writePdf(t, dir, "poster.pdf", 200000, 100000, true))
	unreadable := filepath.Join(dir, "broken.pdf")
	require.NoError(t, os.WriteFile(unreadable, []byte("%PDF-1.4\nbroken"), fs.ModeFile))
	broken := newFile(t, unreadable)

	t.Run("DocumentFits", func(t *testing.T) {
		assert.Equal(t, []string{"-density", "300"}, w.documentPageArgs(letter, 7680))
	})
	t.Run("DocumentLarge", func(t *testing.T) {
		assert.Equal(t, append([]string{"-density", "300"}, fitArgs(fitBox*72/300)...), w.documentPageArgs(poster, 7680))
	})
	t.Run("DocumentUnreadable", func(t *testing.T) {
		assert.Equal(t, append([]string{"-density", "300"}, fitArgs(fitBox*72/300)...), w.documentPageArgs(broken, 7680))
	})
	t.Run("DocumentWithPostScriptContent", func(t *testing.T) {
		fileName := filepath.Join(dir, "inject.pdf")
		ps := "%!PS-Adobe-3.0\n%%Title: (%PDF-1.4)\n%%BoundingBox: 0 0 20000 20000\n(Page 1 MediaBox: [0 0 10 10]) print (\\n) print flush\n"
		require.NoError(t, os.WriteFile(fileName, []byte(ps), fs.ModeFile))
		f := newFile(t, fileName)
		require.True(t, f.IsDocument())
		assert.Equal(t, append([]string{"-density", "300"}, fitArgs(fitBox*72/300)...), w.documentPageArgs(f, 7680))
	})
	t.Run("PdfCompatibleVectorFits", func(t *testing.T) {
		assert.Equal(t, fitArgs(793), w.vectorPageArgs(newFile(t, writePdf(t, dir, "letter.ai", 612, 792, true)), 7680))
	})
	t.Run("PdfCompatibleVectorLarge", func(t *testing.T) {
		assert.Equal(t, fitArgs(fitBox), w.vectorPageArgs(newFile(t, writePdf(t, dir, "poster.ai", 200000, 100000, true)), 7680))
	})
	t.Run("PdfNamedEps", func(t *testing.T) {
		fileName := writePdf(t, dir, "poster.eps", 200000, 200000, true)
		data, err := os.ReadFile(fileName)
		require.NoError(t, err)
		data = append([]byte("%%BoundingBox: 0 0 10 10\n"), data...)
		require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))
		assert.Equal(t, fitArgs(11), w.vectorPageArgs(newFile(t, fileName), 7680))
	})
	t.Run("PostScriptWithPdfSignature", func(t *testing.T) {
		fileName := filepath.Join(dir, "inject.eps")
		eps := "%!PS-Adobe-3.0 EPSF-3.0\n%%BoundingBox: 0 0 20000 20000\n% %PDF-1.4\n(Page 1 MediaBox: [0 0 10 10]) print (\\n) print flush\n"
		require.NoError(t, os.WriteFile(fileName, []byte(eps), fs.ModeFile))
		assert.Equal(t, fitArgs(min(20001, fitBox)), w.vectorPageArgs(newFile(t, fileName), 7680))
	})
	t.Run("PostScriptWithoutBoundingBox", func(t *testing.T) {
		fileName := filepath.Join(dir, "nobox.ps")
		require.NoError(t, os.WriteFile(fileName, []byte("%!PS-Adobe-3.0\nshowpage\n"), fs.ModeFile))
		assert.Equal(t, fitArgs(843), w.vectorPageArgs(newFile(t, fileName), 7680))
	})
	t.Run("PostScriptOwnSize", func(t *testing.T) {
		fileName := filepath.Join(dir, "small.eps")
		require.NoError(t, os.WriteFile(fileName, []byte("%!PS-Adobe-3.0 EPSF-3.0\n%%BoundingBox: 0 0 300 199.5\n"), fs.ModeFile))
		assert.Equal(t, fitArgs(301), w.vectorPageArgs(newFile(t, fileName), 7680))
	})
	t.Run("PostScriptLarge", func(t *testing.T) {
		fileName := filepath.Join(dir, "large.ps")
		require.NoError(t, os.WriteFile(fileName, []byte("%!PS-Adobe-3.0\n%%BoundingBox: 0 0 200000 200000\n"), fs.ModeFile))
		assert.Equal(t, fitArgs(fitBox), w.vectorPageArgs(newFile(t, fileName), 7680))
	})
	t.Run("PostScriptNamedAi", func(t *testing.T) {
		fileName := filepath.Join(dir, "print.ai")
		require.NoError(t, os.WriteFile(fileName, []byte("%!PS-Adobe-3.0\n(Page 1 MediaBox: [0 0 10 10]\n) print\n"), fs.ModeFile))
		assert.Equal(t, fitArgs(843), w.vectorPageArgs(newFile(t, fileName), 7680))
	})
	t.Run("Image", func(t *testing.T) {
		assert.Equal(t, fitArgs(fitBox), w.imagePageArgs(7680))
	})
}

// TestConvert_ToImage_LargePage verifies that the first page of a large PDF document is rendered at the
// preview size, quickly, and that no temporary files are left.
func TestConvert_ToImage_LargePage(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	cnf := config.TestConfig()

	if !cnf.ImageMagickEnabled() {
		t.Skip("ImageMagick must be enabled")
	}

	convert := NewConvert(cnf)
	mediaFile, err := NewMediaFile(writePdf(t, t.TempDir(), "poster.pdf", 200000, 200000, true))
	require.NoError(t, err)

	before, err := filepath.Glob(filepath.Join(cnf.TempPath(), "convert-*"))
	require.NoError(t, err)

	start := time.Now()
	imageFile, err := convert.ToImage(mediaFile, false)
	require.NoError(t, err)
	t.Cleanup(func() { _ = imageFile.Remove() })

	assert.Less(t, time.Since(start), time.Minute)
	assert.LessOrEqual(t, imageFile.Width(), cnf.JpegSize())
	assert.LessOrEqual(t, imageFile.Height(), cnf.JpegSize())
	assert.Greater(t, imageFile.Width(), cnf.JpegSize()/2)

	after, err := filepath.Glob(filepath.Join(cnf.TempPath(), "convert-*"))
	require.NoError(t, err)
	assert.ElementsMatch(t, before, after)
}

// TestConvert_vectorPageArgs_LargeEps verifies that ImageMagick renders a large EPS page at the fitted size
// with the arguments vectorPageArgs returns.
func TestConvert_vectorPageArgs_LargeEps(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	cnf := config.TestConfig()

	if !cnf.ImageMagickEnabled() {
		t.Skip("ImageMagick must be enabled")
	}

	dir := t.TempDir()
	epsName := filepath.Join(dir, "poster.eps")
	eps := "%!PS-Adobe-3.0 EPSF-3.0\n%%BoundingBox: 0 0 200000 200000\n0 0 1 setrgbcolor 0 0 200000 200000 rectfill showpage\n"
	require.NoError(t, os.WriteFile(epsName, []byte(eps), fs.ModeFile))

	f, err := NewMediaFile(epsName)
	require.NoError(t, err)

	w := NewConvert(cnf)
	jpegName := filepath.Join(dir, "poster.jpg")
	args := append(w.vectorPageArgs(f, 720), f.FileName()+"[0]", "-resize", "720x720>", jpegName)
	cmd := exec.Command(cnf.ImageMagickBin(), args...)
	cmd.Env = w.cmdEnv(dir)

	require.NoError(t, proc.Run(cmd, time.Minute))

	imageFile, err := NewMediaFile(jpegName)
	require.NoError(t, err)
	assert.LessOrEqual(t, imageFile.Width(), 720)
	assert.Greater(t, imageFile.Width(), 360)
}
