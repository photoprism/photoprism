package photoprism

import (
	"encoding/xml"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/ffmpeg/encode"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
)

func TestMagickNames(t *testing.T) {
	t.Run("Plain", func(t *testing.T) {
		assert.True(t, magickNames("/a/b.psd", "/c/b.psd.jpg"))
	})
	t.Run("Characters", func(t *testing.T) {
		for _, name := range []string{"b%d.psd", "b*.psd", "b?.psd", "b[1].psd", "b{a,b}.psd"} {
			assert.False(t, magickNames("/a/"+name), name)
			assert.False(t, magickNames("/a/b.psd", "/c/"+name+".jpg"), name)
		}
	})
	t.Run("Folder", func(t *testing.T) {
		assert.True(t, magickNames("/a/[1]*/b.psd"))
		assert.False(t, magickNames("/a/%d/b.psd"))
		assert.False(t, magickNames("/a/b.psd", "/c/%d/b.psd.jpg"))
	})
	t.Run("None", func(t *testing.T) {
		assert.True(t, magickNames())
	})
}

// magickPolicyFile is the ImageMagick policy that the images install.
const magickPolicyFile = "../../scripts/dist/convert/policy.xml"

// magickPolicy contains the rules of an ImageMagick policy file.
type magickPolicy struct {
	Rules []struct {
		Domain  string `xml:"domain,attr"`
		Rights  string `xml:"rights,attr"`
		Pattern string `xml:"pattern,attr"`
	} `xml:"policy"`
}

// coderPermits reports whether the last coder rule that matches the name grants the right.
func (p magickPolicy) coderPermits(right, name string) (ok bool) {
	for _, rule := range p.Rules {
		names := strings.Split(strings.Trim(rule.Pattern, "{}"), ",")

		if rule.Domain == "coder" && (rule.Pattern == "*" || slices.Contains(names, name)) {
			ok = slices.Contains(strings.Split(rule.Rights, "|"), right)
		}
	}

	return ok
}

// TestMagickPolicy checks that the policy permits every file type that is converted with ImageMagick. A type
// that was added needs its coder name in the policy, and below if that differs from the name of the type.
func TestMagickPolicy(t *testing.T) {
	cnf := config.NewMinimalTestConfig(t.TempDir())
	convert := NewConvert(cnf)
	dir := t.TempDir()

	if !cnf.ImageMagickEnabled() || !cnf.VectorEnabled() {
		t.Skip("ImageMagick and vector graphics support must be enabled")
	}

	data, err := os.ReadFile(magickPolicyFile)
	require.NoError(t, err)

	var policy magickPolicy
	require.NoError(t, xml.Unmarshal(data, &policy))

	// ImageMagick has its own coder names for these types and extensions.
	typeNames := map[fs.Type]string{fs.ImageJpeg: "JPEG", fs.ImageInsp: "JPEG"}
	extNames := map[string]string{".psb": "PSB", ".epi": "EPI", ".ept": "EPT", ".epsf": "EPSF", ".epsi": "EPSI"}

	t.Run("Read", func(t *testing.T) {
		found := make(map[fs.Type]bool)

		for _, e := range fs.ExtensionList {
			// The type of files with unknown content is taken from the extension, except for these.
			content := []byte{0, 1, 2, 3}

			switch e.Type {
			case fs.DocumentPDF:
				content = []byte("%PDF-1.4\n")
			case fs.ImageJpegXL:
				content = []byte{0xFF, 0x0A}
			case fs.ImageThumb:
				// Thumbnail files are not converted.
				continue
			}

			fileName := filepath.Join(dir, "sample"+e.Ext)
			require.NoError(t, os.WriteFile(fileName, content, fs.ModeFile))
			mf, fileErr := NewMediaFile(fileName)
			require.NoError(t, fileErr)

			jpegCmds, _, _ := convert.JpegConvertCmds(mf, fileName+fs.ExtJpeg, "")
			pngCmds, _, _ := convert.PngConvertCmds(mf, fileName+fs.ExtPng)

			if magickCmdCount(append(jpegCmds, pngCmds...), cnf.ImageMagickBin()) == 0 {
				continue
			}

			name := strings.ToUpper(e.Type.String())

			if s := extNames[e.Ext]; s != "" {
				name = s
			} else if s = typeNames[e.Type]; s != "" {
				name = s
			}

			found[e.Type] = true
			assert.True(t, policy.coderPermits("read", name), "%s files need %s in %s", e.Ext, name, magickPolicyFile)
		}

		// The commands above must include these types for the check to be meaningful.
		for _, fileType := range []fs.Type{fs.ImageJpeg, fs.ImageTiff, fs.ImagePsd, fs.ImageCineon, fs.ImageWebp, fs.DocumentPDF, fs.VectorAI, fs.VectorEPS} {
			assert.True(t, found[fileType], fileType.String())
		}
	})
	t.Run("Page", func(t *testing.T) {
		// Ghostscript may return a page in any of these formats, and BigTIFF has its own name.
		for _, name := range []string{"PNG", "PAM", "PBM", "PGM", "PNM", "PPM", "TIFF64"} {
			assert.True(t, policy.coderPermits("read", name), name)
		}
	})
	t.Run("Write", func(t *testing.T) {
		// Previews, videos, and the frames from which a video is encoded.
		for _, name := range []string{"JPG", "PNG", "MP4", "WEBP", "PAM"} {
			assert.True(t, policy.coderPermits("write", name), name)
		}
	})
	t.Run("Other", func(t *testing.T) {
		assert.False(t, policy.coderPermits("read", "OTHER"))
		assert.False(t, policy.coderPermits("write", "OTHER"))
		assert.False(t, policy.coderPermits("read", "MP4"))
		assert.False(t, policy.coderPermits("write", "TIFF"))

		// These types are converted with other programs.
		for _, name := range []string{"SVG", "HEIC", "AVIF", "JXL", "DNG"} {
			assert.False(t, policy.coderPermits("read", name), name)
		}
	})
}

// magickCmdCount returns the number of ImageMagick commands in the list.
func magickCmdCount(cmds ConvertCmds, bin string) (n int) {
	for _, c := range cmds {
		if c.Cmd.Path == bin {
			n++
		}
	}

	return n
}

func TestConvert_ConvertCmds_MagickNames(t *testing.T) {
	cnf := config.NewMinimalTestConfig(t.TempDir())
	convert := NewConvert(cnf)
	dir := t.TempDir()

	if cnf.ImageMagickBin() == "" {
		t.Skip("imagemagick not found")
	}

	for name, expected := range map[string]int{"img.psd": 1, "img[1].psd": 0, "img%d.psd": 0, "img*.psd": 0, "x%d/img.psd": 0} {
		t.Run(name, func(t *testing.T) {
			fileName := filepath.Join(dir, name)
			require.NoError(t, os.MkdirAll(filepath.Dir(fileName), fs.ModeDir))
			require.NoError(t, fs.Copy(filepath.Join(cnf.SamplesPath(), "photoshop-standard-small.psd"), fileName, false))
			mf, err := NewMediaFile(fileName)
			require.NoError(t, err)

			jpegCmds, _, err := convert.JpegConvertCmds(mf, fileName+".jpg", "")
			require.NoError(t, err)
			assert.Equal(t, expected, magickCmdCount(jpegCmds, cnf.ImageMagickBin()))

			pngCmds, _, _ := convert.PngConvertCmds(mf, fileName+".png")
			assert.Equal(t, expected, magickCmdCount(pngCmds, cnf.ImageMagickBin()))
		})
	}
}

func TestConvert_TranscodeToAvcCmd_MagickNames(t *testing.T) {
	cnf := config.NewMinimalTestConfig(t.TempDir())
	convert := NewConvert(cnf)
	dir := t.TempDir()

	if cnf.ImageMagickBin() == "" {
		t.Skip("imagemagick not found")
	}

	for name, magick := range map[string]bool{"anim.webp": true, "anim[1].webp": false} {
		t.Run(name, func(t *testing.T) {
			fileName := filepath.Join(dir, name)
			require.NoError(t, fs.Copy("testdata/windows95.webp", fileName, false))
			mf, err := NewMediaFile(fileName)
			require.NoError(t, err)
			mf.MetaData()
			mf.metaData.Duration = time.Second
			require.True(t, mf.IsAnimated())

			cmd, _, err := convert.TranscodeToAvcCmd(mf, fileName+".mp4", encode.SoftwareAvc)
			require.NoError(t, err)
			assert.Equal(t, magick, cmd.Path == cnf.ImageMagickBin())
		})
	}
}

// TestConvert_ToImage_MagickNames converts a file whose name ImageMagick would read as a pattern next to
// a file the pattern matches, and checks that the preview of the other file is left unchanged.
func TestConvert_ToImage_MagickNames(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	bin, err := exec.LookPath("magick")
	if err != nil {
		t.Skip("magick not found")
	}

	cnf := config.TestConfig()
	convert := NewConvert(cnf)
	dir := filepath.Join(cnf.OriginalsPath(), "magick-names")
	require.NoError(t, os.MkdirAll(dir, fs.ModeDir))
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	// writeImage creates a small PSD of the given color under a literal file name.
	writeImage := func(t *testing.T, fileName, color string) {
		t.Helper()
		tmpName := filepath.Join(filepath.Dir(fileName), "tmp"+filepath.Ext(fileName))
		// #nosec G204 -- arguments are test constants.
		out, runErr := exec.Command(bin, "-size", "8x8", "xc:"+color, tmpName).CombinedOutput()
		require.NoError(t, runErr, string(out))
		require.NoError(t, os.Rename(tmpName, fileName))
	}

	src := filepath.Join(dir, "img[1].psd")
	sibling := filepath.Join(dir, "img1.psd")
	writeImage(t, src, "red")
	writeImage(t, sibling, "blue")

	siblingImage, err := fs.FileName(sibling, cnf.SidecarPath(), cnf.OriginalsPath(), fs.ExtJpeg)
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(siblingImage)) })
	require.NoError(t, fs.Copy("testdata/flash.jpg", siblingImage, false))
	before, err := os.ReadFile(siblingImage) //nolint:gosec // test file in the test storage folder
	require.NoError(t, err)

	mf, err := NewMediaFile(src)
	require.NoError(t, err)

	_, _ = convert.ToImage(mf, false)

	after, err := os.ReadFile(siblingImage) //nolint:gosec // test file in the test storage folder
	require.NoError(t, err)
	assert.True(t, string(before) == string(after), "the preview of the other file must be unchanged")

	entries, err := os.ReadDir(filepath.Dir(siblingImage))
	require.NoError(t, err)

	for _, entry := range entries {
		assert.False(t, strings.HasPrefix(entry.Name(), "img0"), "unexpected file %s", entry.Name())
	}
}

// TestConvert_CmdsAbsoluteSourceNames checks that converter commands receive the source file by its
// absolute name.
func TestConvert_CmdsAbsoluteSourceNames(t *testing.T) {
	cnf := config.TestConfig()
	convert := NewConvert(cnf)

	// assertAbsolute checks every argument that names the source file, and that one does.
	assertAbsolute := func(t *testing.T, cmd *exec.Cmd, fileName string) {
		t.Helper()
		found := false
		for _, arg := range cmd.Args[1:] {
			if !strings.Contains(arg, filepath.Base(fileName)) {
				continue
			}
			found = true
			assert.True(t, filepath.IsAbs(strings.TrimSuffix(arg, "[0]")), "%s: %s", filepath.Base(cmd.Path), arg)
		}
		assert.True(t, found, "%s does not name %s", clean.Cmd(cmd), filepath.Base(fileName))
	}

	t.Run("Image", func(t *testing.T) {
		mf, err := NewMediaFile(filepath.Join(cnf.SamplesPath(), "photoshop-standard-small.psd"))
		require.NoError(t, err)
		jpegCmds, _, err := convert.JpegConvertCmds(mf, filepath.Join(t.TempDir(), "out.jpg"), "")
		require.NoError(t, err)
		require.NotEmpty(t, jpegCmds)
		for _, c := range jpegCmds {
			assertAbsolute(t, c.Cmd, mf.FileName())
		}
		pngCmds, _, err := convert.PngConvertCmds(mf, filepath.Join(t.TempDir(), "out.png"))
		require.NoError(t, err)
		require.NotEmpty(t, pngCmds)
		for _, c := range pngCmds {
			assertAbsolute(t, c.Cmd, mf.FileName())
		}
	})
	t.Run("Video", func(t *testing.T) {
		mf, err := NewMediaFile(filepath.Join(cnf.SamplesPath(), "gopher-video.mp4"))
		require.NoError(t, err)
		cmd, _, err := convert.TranscodeToAvcCmd(mf, filepath.Join(t.TempDir(), "out.mp4"), encode.SoftwareAvc)
		require.NoError(t, err)
		assertAbsolute(t, cmd, mf.FileName())
	})
}
