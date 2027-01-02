package photoprism

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/proc"
)

// heifCodingFile writes a 64x48 HEIF file to dir, encoded by heif-enc with the specified flags, with the major
// brand mif1, as a general HEIF file of that coding has.
func heifCodingFile(t *testing.T, dir, name string, flags ...string) string {
	t.Helper()
	bin, err := exec.LookPath("heif-enc")
	if err != nil {
		t.Skip("heif-enc is required to create HEIF files with a specific coding")
	}
	pngName := writeGradientPng(t, 64, 48)
	fileName := filepath.Join(dir, name)
	// #nosec G204 -- test runs heif-enc with constant flags on its own files.
	out, err := exec.Command(bin, append(flags, "-o", fileName, pngName)...).CombinedOutput()
	require.NoError(t, err, string(out))
	data, err := os.ReadFile(fileName) //nolint:gosec // test reads its own file
	require.NoError(t, err)
	copy(data[8:12], "mif1")
	require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))
	return fileName
}

// writeGradientPng writes a PNG of the specified size with a gradient to a temporary file and returns its name.
func writeGradientPng(t *testing.T, width, height int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for x := 0; x < width; x++ {
		for y := 0; y < height; y++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 4), G: uint8(y * 5), B: 128, A: 255})
		}
	}
	pngName := filepath.Join(t.TempDir(), "source.png")
	file, err := os.Create(pngName) //nolint:gosec // test writes its own temporary file
	require.NoError(t, err)
	require.NoError(t, png.Encode(file, img))
	require.NoError(t, file.Close())
	return pngName
}

// heifTwoImageFile writes an uncompressed HEIF file with a 64x48 primary image and a 32x24 second top-level image.
func heifTwoImageFile(t *testing.T, dir, name string) string {
	t.Helper()
	bin, err := exec.LookPath("heif-enc")
	if err != nil {
		t.Skip("heif-enc is required to create HEIF files with a specific coding")
	}
	fileName := filepath.Join(dir, name)
	// #nosec G204 -- test runs heif-enc with constant flags on its own files.
	out, err := exec.Command(bin, "-U", "-o", fileName, writeGradientPng(t, 64, 48), writeGradientPng(t, 32, 24)).CombinedOutput()
	require.NoError(t, err, string(out))
	return fileName
}

func TestMediaFile_HeifExternalDecode(t *testing.T) {
	dir := t.TempDir()
	t.Run("Hevc", func(t *testing.T) {
		mf, err := NewMediaFile("../../assets/samples/iphone_7.heic")
		require.NoError(t, err)
		external, estimate := mf.HeifExternalDecode()
		assert.False(t, external)
		assert.Zero(t, estimate)
	})
	for name, flags := range map[string][]string{"j2k1.heif": {"--jpeg2000"}, "avc1.heif": {"--avc"}, "unci.heif": {"-U", "--unci-compression", "deflate"}} {
		t.Run(name, func(t *testing.T) {
			mf, err := NewMediaFile(heifCodingFile(t, dir, name, flags...))
			require.NoError(t, err)
			require.True(t, mf.IsHeic(), mf.BaseType())
			external, estimate := mf.HeifExternalDecode()
			assert.True(t, external)
			assert.GreaterOrEqual(t, estimate, int64(5*64*48))
		})
	}
	t.Run("Unreadable", func(t *testing.T) {
		// A file whose header cannot be read is left to the external converter.
		data, err := os.ReadFile("../../assets/samples/iphone_7.heic")
		require.NoError(t, err)
		fileName := filepath.Join(dir, "truncated.heic")
		require.NoError(t, os.WriteFile(fileName, data[:256], fs.ModeFile))
		mf, err := NewMediaFile(fileName)
		require.NoError(t, err)
		require.True(t, mf.IsHeic())
		external, estimate := mf.HeifExternalDecode()
		assert.True(t, external)
		assert.Equal(t, heifUnknownDecodeBytes, estimate)
	})
	t.Run("Jpeg", func(t *testing.T) {
		mf, err := NewMediaFile("testdata/2015-02-04.jpg")
		require.NoError(t, err)
		external, _ := mf.HeifExternalDecode()
		assert.False(t, external)
	})
}

// TestConvert_HeifRoute checks that HEIF files with an external coding are converted by the limited heif-dec
// command and not in-process, while HEVC files still are, and that both are screened the same way.
func TestConvert_HeifRoute(t *testing.T) {
	conf := config.NewMinimalTestConfig(t.TempDir())
	if !conf.HeifConvertEnabled() {
		t.Skip("heif-dec is required")
	}
	require.NoError(t, fs.MkdirAll(conf.OriginalsPath()))
	require.NoError(t, fs.MkdirAll(conf.SidecarPath()))
	require.NoError(t, fs.MkdirAll(conf.TempPath()))
	convert := NewConvert(conf)
	unci, err := NewMediaFile(heifCodingFile(t, conf.OriginalsPath(), "unci.heif", "-U", "--unci-compression", "deflate"))
	require.NoError(t, err)
	hevcName := filepath.Join(conf.OriginalsPath(), "iphone_7.heic")
	require.NoError(t, fs.Copy("../../assets/samples/iphone_7.heic", hevcName, false))
	hevc, err := NewMediaFile(hevcName)
	require.NoError(t, err)

	t.Run("Commands", func(t *testing.T) {
		cmds, _, err := convert.JpegConvertCmds(unci, filepath.Join(t.TempDir(), "out.jpg"), "")
		require.NoError(t, err)
		require.NotEmpty(t, cmds)
		var found bool
		for _, c := range cmds {
			if proc.Name(c.Cmd) == filepath.Base(conf.HeifConvertBin()) {
				found = true
				assert.Positive(t, c.DecodeEstimate)
				if runtime.GOOS == "linux" {
					assert.Equal(t, "sh", filepath.Base(c.Cmd.Path))
					assert.Contains(t, c.Cmd.Args, "2097152")
					assert.Contains(t, c.Cmd.Args, "1000")
				}
			}
		}
		assert.True(t, found)
		for _, mf := range []*MediaFile{unci, hevc} {
			cmds, _, err = convert.PngConvertCmds(mf, filepath.Join(t.TempDir(), "out.png"))
			require.NoError(t, err)
			found = false
			for _, c := range cmds {
				if proc.Name(c.Cmd) == filepath.Base(conf.HeifConvertBin()) {
					found = true
					assert.Positive(t, c.DecodeEstimate)
					if runtime.GOOS == "linux" {
						assert.Equal(t, "sh", filepath.Base(c.Cmd.Path))
						assert.Contains(t, c.Cmd.Args, "2097152")
					}
				}
			}
			assert.True(t, found, mf.FileName())
		}
	})
	t.Run("ToImage", func(t *testing.T) {
		for _, mf := range []*MediaFile{unci, hevc} {
			img, err := convert.ToImage(mf, true)
			require.NoError(t, err, mf.FileName())
			assert.True(t, img.IsJpeg())
			require.NoError(t, img.Remove())
		}
	})
	t.Run("WithoutConverter", func(t *testing.T) {
		// Without heif-dec, a file with an external coding is not converted, while HEVC still is in-process.
		disabled := conf.Options().DisableHeifConvert
		t.Cleanup(func() { conf.Options().DisableHeifConvert = disabled })
		conf.Options().DisableHeifConvert = true
		_, err := convert.ToImage(unci, true)
		assert.Error(t, err)
		_, cleanup, err := convert.tempPreviews(unci, nil)
		assert.Error(t, err)
		if cleanup != nil {
			cleanup()
		}
		img, err := convert.ToImage(hevc, true)
		require.NoError(t, err)
		require.NoError(t, img.Remove())
		_, cleanup, err = convert.tempPreviews(hevc, nil)
		require.NoError(t, err)
		cleanup()
	})
	t.Run("SeveralImages", func(t *testing.T) {
		// Of the files heif-dec writes for several top-level images, the one of the primary image is used.
		mf, err := NewMediaFile(heifTwoImageFile(t, conf.OriginalsPath(), "two.heif"))
		require.NoError(t, err)
		require.True(t, mf.heifExternal())
		img, err := convert.ToImage(mf, true)
		require.NoError(t, err)
		cfg, _, err := fs.DecodeImageConfigFile(img.FileName())
		require.NoError(t, err)
		assert.Equal(t, 64, cfg.Width)
		assert.Equal(t, 48, cfg.Height)
		matches, err := filepath.Glob(strings.TrimSuffix(img.FileName(), ".jpg") + "-*")
		require.NoError(t, err)
		assert.Empty(t, matches)
		require.NoError(t, img.Remove())
		fileNames, cleanup, err := convert.tempPreviews(mf, nil)
		require.NoError(t, err)
		assert.Len(t, fileNames, 1)
		cleanup()
	})
	t.Run("WaitsForBudget", func(t *testing.T) {
		// An external decode does not start while its estimate does not fit within the decode memory budget.
		minBytes, maxBytes, waitTimeout := fs.MinDecodeAdmitBytes, fs.MaxDecodeBytes, fs.DecodeWaitTimeout
		t.Cleanup(func() {
			fs.MinDecodeAdmitBytes, fs.MaxDecodeBytes, fs.DecodeWaitTimeout = minBytes, maxBytes, waitTimeout
		})
		fs.MinDecodeAdmitBytes, fs.MaxDecodeBytes, fs.DecodeWaitTimeout = 0, 256*fs.MB, 50*time.Millisecond
		release, err := fs.AcquireDecode(256 * fs.MB)
		require.NoError(t, err)
		defer release()
		_, err = convert.ToImage(unci, true)
		assert.Error(t, err)
		assert.NoFileExists(t, filepath.Join(conf.SidecarPath(), "unci.heif.jpg"))
		_, cleanup, err := convert.tempPreviews(unci, nil)
		assert.Error(t, err)
		if cleanup != nil {
			cleanup()
		}
	})
	t.Run("Screening", func(t *testing.T) {
		for _, mf := range []*MediaFile{unci, hevc} {
			fileNames, cleanup, err := convert.tempPreviews(mf, nil)
			require.NoError(t, err, mf.FileName())
			assert.Len(t, fileNames, 1)
			cleanup()
		}
	})
}

func TestHeifDecodeLimits(t *testing.T) {
	maxBytes, oomGroup := fs.MaxDecodeBytes, heifOOMGroup
	t.Cleanup(func() { fs.MaxDecodeBytes, heifOOMGroup = maxBytes, oomGroup })
	heifOOMGroup = func() (bool, bool) { return false, true }
	fs.MaxDecodeBytes = 0
	t.Run("Budget", func(t *testing.T) {
		budget := fs.MaxDecodeBytes
		t.Cleanup(func() { fs.MaxDecodeBytes = budget })
		fs.MaxDecodeBytes = 3 << 30
		assert.Equal(t, int64(6<<30), heifDecodeLimits(10<<30).AddressSpace)
		fs.MaxDecodeBytes = 1 << 30
		assert.Equal(t, int64(2<<30), heifDecodeLimits(10<<30).AddressSpace)
		fs.MaxDecodeBytes = 512 << 20
		assert.Equal(t, int64(2<<30), heifDecodeLimits(10<<30).AddressSpace)
		fs.MaxDecodeBytes = math.MaxInt64
		assert.Equal(t, int64(2<<40), heifDecodeLimits(1<<50).AddressSpace)
	})
	t.Run("OOMGroup", func(t *testing.T) {
		// An out of memory kill that also ends PhotoPrism keeps the ceiling at the budget.
		budget, oomGroup := fs.MaxDecodeBytes, heifOOMGroup
		t.Cleanup(func() { fs.MaxDecodeBytes, heifOOMGroup = budget, oomGroup })
		fs.MaxDecodeBytes = 3 << 30
		heifOOMGroup = func() (bool, bool) { return true, true }
		assert.Equal(t, int64(3<<30), heifDecodeLimits(10<<30).AddressSpace)
		assert.Equal(t, int64(2<<30), heifDecodeLimits(1<<30).AddressSpace)
		fs.MaxDecodeBytes = 1 << 30
		assert.Equal(t, int64(2<<30), heifDecodeLimits(10<<30).AddressSpace)
		heifOOMGroup = func() (bool, bool) { return false, true }
		fs.MaxDecodeBytes = 3 << 30
		assert.Equal(t, int64(6<<30), heifDecodeLimits(10<<30).AddressSpace)
		heifOOMGroup = func() (bool, bool) { return true, false }
		assert.Equal(t, int64(6<<30), heifDecodeLimits(10<<30).AddressSpace)
	})
	t.Run("Container", func(t *testing.T) {
		// The budget of a container with 4 GiB of memory, in which heif-dec needs about 2.0 GiB of address
		// space for 144 MP and 3.4 GiB for 268 MP of uncompressed items.
		budget := fs.MaxDecodeBytes
		t.Cleanup(func() { fs.MaxDecodeBytes = budget })
		fs.MaxDecodeBytes = 2 << 30
		assert.Equal(t, int64(2*10*144000000), heifDecodeLimits(10*144000000).AddressSpace)
		assert.Equal(t, int64(4<<30), heifDecodeLimits(10*268000000).AddressSpace)
	})
	t.Run("Minimum", func(t *testing.T) {
		assert.Equal(t, proc.Limits{AddressSpace: 2 << 30, OOMScoreAdj: 1000}, heifDecodeLimits(0))
	})
	t.Run("Estimate", func(t *testing.T) {
		// 144 MP of uncompressed items, which needs about 2 GiB of address space.
		assert.Equal(t, int64(2*10*144000000), heifDecodeLimits(10*144000000).AddressSpace)
	})
	t.Run("Maximum", func(t *testing.T) {
		assert.Equal(t, 2*fs.DefaultDecodeBytes, heifDecodeLimits(17*600000000).AddressSpace)
	})
}

func TestRunConvertCmd(t *testing.T) {
	maxBytes, waitTimeout := fs.MaxDecodeBytes, fs.DecodeWaitTimeout
	t.Cleanup(func() { fs.MaxDecodeBytes, fs.DecodeWaitTimeout = maxBytes, waitTimeout })
	fs.MaxDecodeBytes = 256 * fs.MB
	fs.DecodeWaitTimeout = 50 * time.Millisecond

	t.Run("Admitted", func(t *testing.T) {
		c := NewConvertCmd(exec.Command("true")).WithDecodeEstimate(128 * fs.MB)
		assert.NoError(t, runConvertCmd(c, NewConvertBudget(time.Minute), nil, ""))
	})
	t.Run("WaitsForBudget", func(t *testing.T) {
		// A command whose estimate does not fit next to the decodes running does not start.
		release, err := fs.AcquireDecode(256 * fs.MB)
		require.NoError(t, err)
		defer release()
		marker := filepath.Join(t.TempDir(), "ran")
		c := NewConvertCmd(exec.Command("touch", marker)).WithDecodeEstimate(128 * fs.MB)
		assert.ErrorIs(t, runConvertCmd(c, NewConvertBudget(time.Minute), nil, ""), fs.ErrDecodeBusy)
		assert.NoFileExists(t, marker)
	})
	t.Run("NoEstimate", func(t *testing.T) {
		release, err := fs.AcquireDecode(256 * fs.MB)
		require.NoError(t, err)
		defer release()
		assert.NoError(t, runConvertCmd(NewConvertCmd(exec.Command("true")), NewConvertBudget(time.Minute), nil, ""))
	})
}

func TestMediaFile_heifExternal(t *testing.T) {
	dir := t.TempDir()
	unci, err := NewMediaFile(heifCodingFile(t, dir, "unci.heif", "-U"))
	require.NoError(t, err)
	assert.True(t, unci.heifExternal())
	hevc, err := NewMediaFile("../../assets/samples/iphone_7.heic")
	require.NoError(t, err)
	assert.False(t, hevc.heifExternal())
}

func TestMediaFile_heifDecodeCmd(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("limits are set on Linux only")
	}
	t.Run("External", func(t *testing.T) {
		unci, err := NewMediaFile(heifCodingFile(t, t.TempDir(), "unci.heif", "-U"))
		require.NoError(t, err)
		c := unci.heifDecodeCmd(exec.Command("true"))
		assert.Equal(t, int64(10*64*48), c.DecodeEstimate)
		assert.Equal(t, "true", proc.Name(c.Cmd))
		assert.Contains(t, c.Cmd.Args, "2097152")
		assert.Contains(t, c.Cmd.Args, "1000")
	})
	t.Run("UnreadableHeader", func(t *testing.T) {
		// A file whose header the parser refuses is admitted at half the address space it runs with.
		fileName := filepath.Join(t.TempDir(), "unreadable.heic")
		require.NoError(t, os.WriteFile(fileName, []byte("\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic"), fs.ModeFile))
		mf, err := NewMediaFile(fileName)
		require.NoError(t, err)
		_, headerErr := mf.heifInfo()
		require.Error(t, headerErr)
		outName := filepath.Join(t.TempDir(), "out.jpg")
		c := mf.heifDecodeCmd(exec.Command("true", outName))
		assert.Equal(t, heifUnknownDecodeBytes, c.DecodeEstimate)
		assert.Contains(t, c.Cmd.Args, "2097152")
		assert.Equal(t, outName, c.HeifOutput)
		assert.Zero(t, c.HeifOutputs)
	})
	t.Run("InProcess", func(t *testing.T) {
		hevc, err := NewMediaFile("../../assets/samples/iphone_7.heic")
		require.NoError(t, err)
		c := hevc.heifDecodeCmd(exec.Command("true"))
		info, err := hevc.heifInfo()
		require.NoError(t, err)
		assert.Equal(t, 5*info.Pixels, c.DecodeEstimate)
		assert.Contains(t, c.Cmd.Args, "2097152")
	})
}

func TestConvertCmd_WithDecodeEstimate(t *testing.T) {
	assert.Equal(t, int64(42), NewConvertCmd(exec.Command("true")).WithDecodeEstimate(42).DecodeEstimate)
	assert.Zero(t, NewConvertCmd(exec.Command("true")).WithDecodeEstimate(-1).DecodeEstimate)
}

func TestConvertCmd_Admit(t *testing.T) {
	maxBytes, waitTimeout := fs.MaxDecodeBytes, fs.DecodeWaitTimeout
	t.Cleanup(func() { fs.MaxDecodeBytes, fs.DecodeWaitTimeout = maxBytes, waitTimeout })
	fs.MaxDecodeBytes, fs.DecodeWaitTimeout = 256*fs.MB, 50*time.Millisecond
	release, err := NewConvertCmd(exec.Command("true")).WithDecodeEstimate(200 * fs.MB).Admit()
	require.NoError(t, err)
	_, err = NewConvertCmd(exec.Command("true")).WithDecodeEstimate(200 * fs.MB).Admit()
	assert.ErrorIs(t, err, fs.ErrDecodeBusy)
	release()
	release()
	again, err := NewConvertCmd(exec.Command("true")).WithDecodeEstimate(200 * fs.MB).Admit()
	require.NoError(t, err)
	again()
}

// heifDecoyFile writes an uncompressed HEIF file with two 64x48 top-level images, red and blue, whose primary
// image is the second one, the blue image.
func heifDecoyFile(t *testing.T, dir string) string {
	t.Helper()
	bin, err := exec.LookPath("heif-enc")
	if err != nil {
		t.Skip("heif-enc is required to create HEIF files with a specific coding")
	}
	// solid writes a 64x48 PNG in one color.
	solid := func(c color.RGBA) string {
		img := image.NewRGBA(image.Rect(0, 0, 64, 48))
		for x := 0; x < 64; x++ {
			for y := 0; y < 48; y++ {
				img.Set(x, y, c)
			}
		}
		name := filepath.Join(t.TempDir(), "solid.png")
		file, createErr := os.Create(name) //nolint:gosec // test writes its own temporary file
		require.NoError(t, createErr)
		require.NoError(t, png.Encode(file, img))
		require.NoError(t, file.Close())
		return name
	}
	fileName := filepath.Join(dir, "decoy.heif")
	// #nosec G204 -- test runs heif-enc with constant flags on its own files.
	out, err := exec.Command(bin, "-U", "-o", fileName, solid(color.RGBA{R: 255, A: 255}), solid(color.RGBA{B: 255, A: 255})).CombinedOutput()
	require.NoError(t, err, string(out))
	data, err := os.ReadFile(fileName) //nolint:gosec // test reads its own file
	require.NoError(t, err)
	// The pitm box holds the item ID of the primary image after its version and flags; the second image is the
	// item with which the file still has two images and the primary image second.
	pitm := bytes.Index(data, []byte("pitm"))
	require.Positive(t, pitm)
	for _, id := range []byte{2, 3, 4} {
		data[pitm+9] = id
		if info, headerErr := fs.HeifHeader(io.NewSectionReader(bytes.NewReader(data), 0, int64(len(data)))); headerErr == nil && info.Images == 2 && info.Index == 2 {
			require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))
			return fileName
		}
	}
	t.Fatal("no second image found")
	return ""
}

func TestRunHeifDecode(t *testing.T) {
	conf := config.NewMinimalTestConfig(t.TempDir())
	if !conf.HeifConvertEnabled() {
		t.Skip("heif-dec is required")
	}
	dir := t.TempDir()
	t.Run("Primary", func(t *testing.T) {
		// Of two images of the same size, the file of the primary image is used, which heif-dec writes second.
		mf, err := NewMediaFile(heifDecoyFile(t, dir))
		require.NoError(t, err)
		info, err := mf.heifInfo()
		require.NoError(t, err)
		require.Equal(t, 2, info.Index)
		outName := filepath.Join(dir, "decoy.png")
		c := mf.heifDecodeCmd(exec.Command(conf.HeifConvertBin(), mf.FileName(), outName))
		tempDir := t.TempDir()
		require.NoError(t, runConvertCmd(c, NewConvertBudget(time.Minute), nil, tempDir))
		file, err := os.Open(outName) //nolint:gosec // test reads its own file
		require.NoError(t, err)
		img, err := png.Decode(file)
		require.NoError(t, file.Close())
		require.NoError(t, err)
		r, _, b, _ := img.At(32, 24).RGBA()
		assert.Greater(t, b, r)
		entries, err := os.ReadDir(tempDir)
		require.NoError(t, err)
		assert.Empty(t, entries)
		entries, err = os.ReadDir(dir)
		require.NoError(t, err)
		assert.Len(t, entries, 2)
	})
	t.Run("OutputTaken", func(t *testing.T) {
		mf, err := NewMediaFile(heifTwoImageFile(t, t.TempDir(), "two.heif"))
		require.NoError(t, err)
		outName := filepath.Join(t.TempDir(), "taken.png")
		require.NoError(t, os.WriteFile(outName, []byte("taken"), fs.ModeFile))
		c := mf.heifDecodeCmd(exec.Command(conf.HeifConvertBin(), mf.FileName(), outName))
		assert.Error(t, runConvertCmd(c, NewConvertBudget(time.Minute), nil, t.TempDir()))
		data, err := os.ReadFile(outName) //nolint:gosec // test reads its own file
		require.NoError(t, err)
		assert.Equal(t, "taken", string(data))
	})
	t.Run("Failure", func(t *testing.T) {
		// A failed decode leaves no files behind.
		mf, err := NewMediaFile(heifTwoImageFile(t, t.TempDir(), "two.heif"))
		require.NoError(t, err)
		outDir, tempDir := t.TempDir(), t.TempDir()
		c := mf.heifDecodeCmd(exec.Command("false", mf.FileName(), filepath.Join(outDir, "out.png")))
		assert.Error(t, runConvertCmd(c, NewConvertBudget(time.Minute), nil, tempDir))
		for _, d := range []string{outDir, tempDir} {
			entries, err := os.ReadDir(d)
			require.NoError(t, err)
			assert.Empty(t, entries, d)
		}
	})
	t.Run("UnexpectedCount", func(t *testing.T) {
		// Files that do not match the number of images in the header are not used.
		outName := filepath.Join(t.TempDir(), "out.jpg")
		script := `for n in 1 2 3; do echo x > "${1%.jpg}-$n.jpg"; done`
		c := &ConvertCmd{Cmd: exec.Command("sh", "-c", script, "sh", outName), HeifOutput: outName, HeifIndex: 2, HeifOutputs: 2}
		assert.Error(t, runHeifDecode(c, NewConvertBudget(time.Minute), nil, t.TempDir()))
		assert.NoFileExists(t, outName)
		c = &ConvertCmd{Cmd: exec.Command("sh", "-c", script, "sh", outName), HeifOutput: outName, HeifIndex: 2, HeifOutputs: 3}
		assert.NoError(t, runHeifDecode(c, NewConvertBudget(time.Minute), nil, t.TempDir()))
		assert.FileExists(t, outName)
	})
	t.Run("UnexpectedArgs", func(t *testing.T) {
		c := &ConvertCmd{Cmd: exec.Command("true", "a"), HeifOutput: "b", HeifIndex: 1}
		assert.Error(t, runHeifDecode(c, NewConvertBudget(time.Minute), nil, t.TempDir()))
	})
}

func TestHeifDecode(t *testing.T) {
	maxBytes, oomGroup := fs.MaxDecodeBytes, heifOOMGroup
	t.Cleanup(func() { fs.MaxDecodeBytes, heifOOMGroup = maxBytes, oomGroup })
	heifOOMGroup = func() (bool, bool) { return false, true }
	fs.MaxDecodeBytes = 6 << 30
	t.Run("InProcessCoding", func(t *testing.T) {
		// HEVC files that heif-dec decodes when libvips failed are admitted and limited at 5 bytes per pixel.
		limits, estimate := heifDecode(fs.HeifInfo{Pixels: 500000000, Codings: []string{"hvc1"}})
		assert.Equal(t, int64(5*500000000), estimate)
		assert.Equal(t, int64(2*5*500000000), limits.AddressSpace)
		limits, _ = heifDecode(fs.HeifInfo{Pixels: 12000000, Codings: []string{"hvc1"}})
		assert.Equal(t, int64(2<<30), limits.AddressSpace)
	})
	t.Run("InProcessCodingAv1", func(t *testing.T) {
		limits, estimate := heifDecode(fs.HeifInfo{Pixels: 300000000, Codings: []string{"av01"}})
		assert.Equal(t, int64(10*300000000), estimate)
		assert.Equal(t, int64(2*10*300000000), limits.AddressSpace)
	})
	t.Run("InProcessCodingTenBit", func(t *testing.T) {
		_, estimate := heifDecode(fs.HeifInfo{Pixels: 24000000, Codings: []string{"hvc1"}, Depth: 10})
		assert.Equal(t, int64(25*24000000/2), estimate)
		_, estimate = heifDecode(fs.HeifInfo{Pixels: 24000000, Codings: []string{"av01"}, Depth: 10})
		assert.Equal(t, int64(25*24000000), estimate)
	})
	t.Run("ExternalCoding", func(t *testing.T) {
		limits, estimate := heifDecode(fs.HeifInfo{Pixels: 144000000, Codings: []string{"unci"}, Depth: 10})
		assert.Equal(t, int64(25*144000000), estimate)
		assert.Equal(t, int64(2*25*144000000), limits.AddressSpace)
		assert.Equal(t, 1000, limits.OOMScoreAdj)
	})
}

// TestConvert_ToImage_AvifBrands verifies that AVIF files get the same preview, size and type for every major
// brand writers use, and that .avif files with HEIC content are converted like .heic files.
func TestConvert_ToImage_AvifBrands(t *testing.T) {
	samples := config.TestConfig().SamplesPath()
	cnf := config.NewMinimalTestConfig(t.TempDir())
	require.NoError(t, cnf.CreateDirectories())
	cnf.Options().ImageMagickExclude = "heif, heic, heics, avif, avifs, jxl, thm"
	previous := Config()
	SetConfig(cnf)
	t.Cleanup(func() { SetConfig(previous) })
	convert := NewConvert(cnf)

	// newFile copies a sample to a file of the given name and replaces its major brand.
	newFile := func(t *testing.T, name, sample, brand string) *MediaFile {
		t.Helper()
		data, err := os.ReadFile(sample) //nolint:gosec // test sample
		require.NoError(t, err)
		copy(data[8:12], brand)
		fileName := filepath.Join(cnf.OriginalsPath(), name)
		require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))
		f, err := NewMediaFile(fileName)
		require.NoError(t, err)
		return f
	}

	// preview returns the content of the preview created for a file.
	preview := func(t *testing.T, f *MediaFile) []byte {
		t.Helper()
		img, err := convert.ToImage(f, false)
		require.NoError(t, err)
		data, err := os.ReadFile(img.FileName())
		require.NoError(t, err)
		return data
	}

	avifSample := filepath.Join(samples, "fox.profile0.8bpc.yuv420.avif")
	heicSample := filepath.Join(samples, "iphone_7.heic")

	t.Run("Still", func(t *testing.T) {
		reference := newFile(t, "fox.avif", avifSample, "avif")
		expected := preview(t, reference)

		for brand, mimeType := range map[string]string{"mif1": "image/heif", "msf1": "image/heif-sequence", "avis": "image/avif"} {
			f := newFile(t, brand+".avif", avifSample, brand)
			assert.Equal(t, mimeType, f.BaseType(), brand)
			assert.Equal(t, fs.ImageAvif, f.FileType(), brand)
			assert.NoError(t, f.CheckType(), brand)
			assert.True(t, f.IsAvif() && f.IsHeif() && f.IsImageNative() && f.ExifSupported(), brand)
			assert.False(t, f.IsHeic() || f.IsAvifS() || f.IsAnimated(), brand)
			assert.Equal(t, 1, f.Megapixels(), brand)
			assert.Equal(t, reference.Width(), f.Width(), brand)
			assert.Equal(t, expected, preview(t, f), brand)

			names, cleanup, err := convert.TempPreviews(f)
			require.NoError(t, err, brand)
			assert.Len(t, names, 1, brand)
			cleanup()
		}
	})
	t.Run("Sequence", func(t *testing.T) {
		expected := preview(t, newFile(t, "star.avif", "testdata/star.avifs", "avis"))
		assert.Equal(t, expected, preview(t, newFile(t, "star-msf1.avif", "testdata/star.avifs", "msf1")))
		assert.Equal(t, expected, preview(t, newFile(t, "star-mif1.avif", "testdata/star.avifs", "mif1")))
	})
	t.Run("Heic", func(t *testing.T) {
		expected := preview(t, newFile(t, "iphone.heic", heicSample, "heic"))

		for _, brand := range []string{"heic", "mif1"} {
			f := newFile(t, "iphone-"+brand+".avif", heicSample, brand)
			assert.Equal(t, fs.ImageAvif, f.FileType(), brand)
			assert.Equal(t, expected, preview(t, f), brand)
		}

		f := newFile(t, "fox.heic", avifSample, "avif")
		assert.Equal(t, fs.ImageHeic, f.FileType())
		assert.False(t, f.IsAvif())
	})
	t.Run("Limits", func(t *testing.T) {
		// The pixel budget and the route to heif-dec apply to every brand.
		f := newFile(t, "limits.avif", avifSample, "mif1")
		external, _ := f.HeifExternalDecode()
		assert.False(t, external)
		setMaxImagePixels(t, 900000)
		_, err := convert.ToImage(f, false)
		assert.ErrorIs(t, err, fs.ErrImageTooLarge)

		fileName := filepath.Join(cnf.OriginalsPath(), "header.avif")
		require.NoError(t, os.WriteFile(fileName, []byte{0, 0, 0, 16, 'f', 't', 'y', 'p', 'm', 'i', 'f', '1', 0, 0, 0, 0}, fs.ModeFile))
		f, err = NewMediaFile(fileName)
		require.NoError(t, err)
		external, estimate := f.HeifExternalDecode()
		assert.True(t, external)
		assert.Equal(t, heifUnknownDecodeBytes, estimate)
	})
	t.Run("ExternalCoding", func(t *testing.T) {
		if !cnf.HeifConvertEnabled() {
			t.Skip("heif-dec is required")
		}

		f, err := NewMediaFile(heifCodingFile(t, cnf.OriginalsPath(), "unci.avif", "-U"))
		require.NoError(t, err)
		require.True(t, f.IsAvif(), f.BaseType())
		external, estimate := f.HeifExternalDecode()
		assert.True(t, external)

		cmds, _, err := convert.JpegConvertCmds(f, filepath.Join(t.TempDir(), "out.jpg"), "")
		require.NoError(t, err)
		require.Len(t, cmds, 1)
		assert.Equal(t, filepath.Base(cnf.HeifConvertBin()), proc.Name(cmds[0].Cmd))
		assert.GreaterOrEqual(t, cmds[0].DecodeEstimate, estimate)
		if runtime.GOOS == "linux" {
			assert.Contains(t, cmds[0].Cmd.Args, "2097152")
		}
		assert.NotEmpty(t, preview(t, f))
	})
	t.Run("OtherContent", func(t *testing.T) {
		f := newFile(t, "jpeg.avif", filepath.Join(samples, "cat_black.jpg"), "JFIF")
		assert.False(t, f.IsAvif())
		assert.False(t, f.IsHeif())
		f = newFile(t, "mp4.avif", filepath.Join(samples, "blue-go-video.mp4"), "isom")
		assert.False(t, f.IsAvif())
		assert.False(t, f.IsHeif())
	})
}
