package photoprism

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/media"
)

// xmpTestTime is the modification time of the files written by writeXmpTestFiles, which names them on import.
var xmpTestTime = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

// writeXmpTestFiles writes files with unique content to a folder and returns them as media files.
func writeXmpTestFiles(t *testing.T, dir string, names ...string) MediaFiles {
	t.Helper()

	require.NoError(t, fs.MkdirAll(dir))

	files := make(MediaFiles, 0, len(names))

	for _, name := range names {
		fileName := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(fileName, []byte(xmpTestContent(name)), fs.ModeFile)) //nolint:gosec // G703: test-owned path
		require.NoError(t, os.Chtimes(fileName, xmpTestTime, xmpTestTime))
		f, err := NewMediaFile(fileName)
		require.NoError(t, err)
		files = append(files, f)
	}

	return files
}

// xmpTestContent returns the content of a test file, which starts with a NUL byte for RAW files, so that
// RAW formats other than DNG pass the type check.
func xmpTestContent(name string) string {
	if media.FromName(name) == media.Raw {
		return "\x00content of " + name
	}

	return "content of " + name
}

// xmpTestName returns the name of the file whose content xmpTestContent returned.
func xmpTestName(data []byte) string {
	return strings.TrimPrefix(strings.TrimPrefix(string(data), "\x00"), "content of ")
}

// xmpPairNames returns the base names of the pairs returned by xmpPairs.
func xmpPairNames(files MediaFiles) map[string]string {
	result := make(map[string]string)

	for f, sidecar := range xmpPairs(files) {
		result[f.BaseName()] = sidecar.BaseName()
	}

	return result
}

func TestXmpPairs(t *testing.T) {
	t.Run("BaseName", func(t *testing.T) {
		files := writeXmpTestFiles(t, t.TempDir(), "IMG_1.CR2", "IMG_1.jpg", "IMG_1.xmp")
		assert.Equal(t, map[string]string{"IMG_1.CR2": "IMG_1.xmp", "IMG_1.jpg": "IMG_1.xmp"}, xmpPairNames(files))
	})
	t.Run("FullNameFirst", func(t *testing.T) {
		files := writeXmpTestFiles(t, t.TempDir(), "IMG_1.CR2", "IMG_1.cr2", "IMG_1.cr2.xmp", "IMG_1.xmp")
		assert.Equal(t, map[string]string{"IMG_1.CR2": "IMG_1.xmp", "IMG_1.cr2": "IMG_1.cr2.xmp"}, xmpPairNames(files))
	})
	t.Run("OtherBaseName", func(t *testing.T) {
		files := writeXmpTestFiles(t, t.TempDir(), "IMG_1.CR2", "IMG_1.xmp", "IMG_1_abcd.NEF")
		assert.Equal(t, map[string]string{"IMG_1.CR2": "IMG_1.xmp"}, xmpPairNames(files))
	})
	t.Run("FirstOfSameName", func(t *testing.T) {
		files := writeXmpTestFiles(t, t.TempDir(), "IMG_1.CR2", "IMG_1.XMP", "IMG_1.xmp")
		assert.Equal(t, map[string]string{"IMG_1.CR2": "IMG_1.XMP"}, xmpPairNames(files))
	})
	t.Run("NoSidecar", func(t *testing.T) {
		files := writeXmpTestFiles(t, t.TempDir(), "IMG_1.CR2", "IMG_1.json")
		assert.Empty(t, xmpPairs(files))
	})
}

func TestXmpTargets(t *testing.T) {
	files := writeXmpTestFiles(t, t.TempDir(), "IMG_1.CR2", "IMG_1.jpg", "IMG_1.xmp", "IMG_2.xmp")
	related := RelatedFiles{Main: files[1], Files: files}
	pairs := xmpPairs(files)

	t.Run("MainFirst", func(t *testing.T) {
		placed := map[*MediaFile]string{files[0]: "/o/c.cr2", files[1]: "/o/c.jpg"}
		assert.Equal(t, []string{"/o/c.jpg", "/o/c.cr2"}, xmpTargets(files[2], related, pairs, placed))
	})
	t.Run("PlacedOnly", func(t *testing.T) {
		placed := map[*MediaFile]string{files[0]: "/o/c.cr2"}
		assert.Equal(t, []string{"/o/c.cr2"}, xmpTargets(files[2], related, pairs, placed))
	})
	t.Run("Unpaired", func(t *testing.T) {
		placed := map[*MediaFile]string{files[0]: "/o/c.cr2", files[1]: "/o/c.jpg"}
		assert.Empty(t, xmpTargets(files[3], related, pairs, placed))
	})
}

func TestRawFiles_WithBase(t *testing.T) {
	dir := t.TempDir()
	writeXmpTestFiles(t, dir, "c.cr2", "c.NEF", "C.arw", "c.tif.dng", "c.jpg", "c.xmp", "c.00001.cr2", "c.cr2.xmp")

	t.Run("Success", func(t *testing.T) {
		expected := []string{filepath.Join(dir, "c.cr2"), filepath.Join(dir, "c.NEF"), filepath.Join(dir, "C.arw"), filepath.Join(dir, "c.tif.dng")}
		assert.ElementsMatch(t, expected, make(rawFiles).withBase(filepath.Join(dir, "c")))
	})
	t.Run("None", func(t *testing.T) {
		assert.Empty(t, make(rawFiles).withBase(filepath.Join(dir, "d")))
	})
	t.Run("Folders", func(t *testing.T) {
		other := t.TempDir()
		writeXmpTestFiles(t, other, "f.cr2")
		raws := make(rawFiles)
		assert.Len(t, raws.withBase(filepath.Join(dir, "c")), 4)
		assert.Equal(t, []string{filepath.Join(other, "f.cr2")}, raws.withBase(filepath.Join(other, "f")))
		assert.Empty(t, raws.withBase(filepath.Join(dir, "f")))
	})
	t.Run("ReadOnce", func(t *testing.T) {
		raws := make(rawFiles)
		assert.Empty(t, raws.withBase(filepath.Join(dir, "e")))
		writeXmpTestFiles(t, dir, "e.cr2")
		assert.Empty(t, raws.withBase(filepath.Join(dir, "e")))
		assert.Len(t, make(rawFiles).withBase(filepath.Join(dir, "e")), 1)
	})
}

func TestRawFiles_PairsWith(t *testing.T) {
	dir := t.TempDir()
	writeXmpTestFiles(t, dir, "c.cr2", "c.jpg", "d.jpg")

	t.Run("BaseName", func(t *testing.T) {
		assert.True(t, make(rawFiles).pairsWith(filepath.Join(dir, "c.xmp")))
	})
	t.Run("FullName", func(t *testing.T) {
		assert.True(t, make(rawFiles).pairsWith(filepath.Join(dir, "c.cr2.xmp")))
	})
	t.Run("NoRaw", func(t *testing.T) {
		assert.False(t, make(rawFiles).pairsWith(filepath.Join(dir, "d.xmp")))
		assert.False(t, make(rawFiles).pairsWith(filepath.Join(dir, "c.jpg.xmp")))
		assert.False(t, make(rawFiles).pairsWith(filepath.Join(dir, "c.00001.xmp")))
	})
}

func TestImport_XmpDestination(t *testing.T) {
	cfg := config.NewMinimalTestConfig(t.TempDir())
	imp := &Import{conf: cfg}
	src := writeXmpTestFiles(t, filepath.Join(t.TempDir(), "src"), "IMG_1.CR2", "IMG_1.xmp")
	main, sidecar := src[0], src[1]
	dir := filepath.Dir(filepath.Join(cfg.OriginalsPath(), main.DateCreated().Format("2006/01"), "x"))
	canonical := filepath.Join(dir, main.CanonicalNameDefault())

	// place writes files to the destination folder and removes them when the subtest ends.
	place := func(t *testing.T, names ...string) {
		writeXmpTestFiles(t, dir, names...)
		t.Cleanup(func() {
			for _, name := range names {
				_ = os.Remove(filepath.Join(dir, name))
			}
		})
	}

	base := filepath.Base(canonical)

	t.Run("BaseName", func(t *testing.T) {
		place(t, base+".cr2", base+".jpg")
		dest, err := imp.xmpDestination(main, sidecar, "", []string{canonical + ".cr2"}, nil)
		require.NoError(t, err)
		assert.Equal(t, canonical+".xmp", dest)
	})
	t.Run("NumberedFile", func(t *testing.T) {
		place(t, base+".cr2", base+".00001.cr2")
		dest, err := imp.xmpDestination(main, sidecar, "", []string{canonical + ".00001.cr2"}, nil)
		require.NoError(t, err)
		assert.Equal(t, canonical+".00001.xmp", dest)
	})
	t.Run("SharedBaseName", func(t *testing.T) {
		place(t, base+".cr2", base+".nef")
		dest, err := imp.xmpDestination(main, sidecar, "", []string{canonical + ".cr2"}, nil)
		require.NoError(t, err)
		assert.Equal(t, canonical+".cr2.xmp", dest)
	})
	t.Run("BaseNameOfPairedFiles", func(t *testing.T) {
		place(t, base+".cr2", base+".nef")
		dest, err := imp.xmpDestination(main, sidecar, "", []string{canonical + ".cr2", canonical + ".nef"}, nil)
		require.NoError(t, err)
		assert.Equal(t, canonical+".xmp", dest)
	})
	t.Run("BaseNameTaken", func(t *testing.T) {
		place(t, base+".cr2", base+".xmp")
		dest, err := imp.xmpDestination(main, sidecar, "", []string{canonical + ".cr2"}, nil)
		require.NoError(t, err)
		assert.Equal(t, canonical+".cr2.xmp", dest)
	})
	t.Run("SameContent", func(t *testing.T) {
		place(t, base+".cr2")
		require.NoError(t, fs.Copy(sidecar.FileName(), canonical+".xmp", false))
		t.Cleanup(func() { _ = os.Remove(canonical + ".xmp") })
		dest, err := imp.xmpDestination(main, sidecar, "", []string{canonical + ".cr2"}, nil)
		require.ErrorIs(t, err, errDestinationExists)
		assert.Equal(t, canonical+".xmp", dest)
	})
	t.Run("SameContentSharedBaseName", func(t *testing.T) {
		place(t, base+".cr2", base+".nef")
		require.NoError(t, fs.Copy(sidecar.FileName(), canonical+".xmp", false))
		t.Cleanup(func() { _ = os.Remove(canonical + ".xmp") })
		dest, err := imp.xmpDestination(main, sidecar, "", []string{canonical + ".cr2"}, nil)
		require.ErrorIs(t, err, errDestinationExists)
		assert.Equal(t, canonical+".xmp", dest)
	})
	t.Run("SameContentNextToStored", func(t *testing.T) {
		place(t, base+".cr2", base+".nef")
		require.NoError(t, fs.Copy(sidecar.FileName(), canonical+".cr2.xmp", false))
		t.Cleanup(func() { _ = os.Remove(canonical + ".cr2.xmp") })
		dest, err := imp.xmpDestination(main, sidecar, "", nil, []string{canonical + ".cr2"})
		require.ErrorIs(t, err, errDestinationExists)
		assert.Equal(t, canonical+".cr2.xmp", dest)
	})
	t.Run("NotNextToStored", func(t *testing.T) {
		place(t, base+".cr2")
		dest, err := imp.xmpDestination(main, sidecar, "", nil, []string{canonical + ".cr2"})
		require.NoError(t, err)
		assert.Equal(t, canonical+".00001.xmp", dest)
	})
	t.Run("TargetBeforeStored", func(t *testing.T) {
		place(t, base+".cr2")
		other := t.TempDir()
		require.NoError(t, fs.Copy(sidecar.FileName(), filepath.Join(other, "other.xmp"), false))
		dest, err := imp.xmpDestination(main, sidecar, "", []string{canonical + ".cr2"}, []string{filepath.Join(other, "other.jpg")})
		require.NoError(t, err)
		assert.Equal(t, canonical+".xmp", dest)
	})
	t.Run("StoredRawSharesBaseName", func(t *testing.T) {
		place(t, base+".cr2", base+".jpg")
		dest, err := imp.xmpDestination(main, sidecar, "", []string{canonical + ".jpg"}, []string{canonical + ".cr2"})
		require.NoError(t, err)
		assert.Equal(t, canonical+".jpg.xmp", dest)
	})
	t.Run("SecondTarget", func(t *testing.T) {
		place(t, base+".cr2", base+".xmp", base+".cr2.xmp", base+".00001.jpg")
		dest, err := imp.xmpDestination(main, sidecar, "", []string{canonical + ".cr2", canonical + ".00001.jpg"}, nil)
		require.NoError(t, err)
		assert.Equal(t, canonical+".00001.xmp", dest)
	})
	t.Run("SymlinkHoldsName", func(t *testing.T) {
		place(t, base+".cr2")
		require.NoError(t, os.Symlink(filepath.Join(dir, "missing"), canonical+".xmp"))
		t.Cleanup(func() { _ = os.Remove(canonical + ".xmp") })
		dest, err := imp.xmpDestination(main, sidecar, "", []string{canonical + ".cr2"}, nil)
		require.NoError(t, err)
		assert.Equal(t, canonical+".cr2.xmp", dest)
	})
	t.Run("Unpaired", func(t *testing.T) {
		place(t, base+".cr2", base+".00001.cr2", base+".00002.xmp")
		dest, err := imp.xmpDestination(main, sidecar, "", nil, nil)
		require.NoError(t, err)
		assert.Equal(t, canonical+".00003.xmp", dest)
		assert.False(t, make(rawFiles).pairsWith(dest))
	})
	t.Run("UnpairedWithoutRaw", func(t *testing.T) {
		place(t, base+".jpg")
		dest, err := imp.xmpDestination(main, sidecar, "", nil, nil)
		require.NoError(t, err)
		assert.Equal(t, canonical+".xmp", dest)
	})
	t.Run("Folder", func(t *testing.T) {
		dest, err := imp.xmpDestination(main, sidecar, "users/guest", nil, nil)
		require.NoError(t, err)
		assert.True(t, strings.HasPrefix(dest, filepath.Join(cfg.OriginalsPath(), "users/guest")+"/"), dest)
	})
}

func TestImportWorker_XmpPairing(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	// importRounds imports the group of the first file of each round, and returns the name in originals of each
	// original name, the original name of the last main file, and the number of files in originals.
	useTestDb(t, "import-xmp")
	cfg := config.NewMinimalTestConfigWithDb("import-xmp", filepath.Join(t.TempDir(), "storage"))
	oldCfg := Config()
	SetConfig(cfg)
	t.Cleanup(func() {
		SetConfig(oldCfg)
		_ = cfg.CloseDb()
		oldCfg.RegisterDb()
	})

	// Placing files is what these cases check, so the import creates no previews.
	indexOpt := IndexOptionsAll(cfg)
	indexOpt.Convert = false

	importRounds := func(t *testing.T, name string, rounds ...[]string) (dests map[string]string, main string, count int) {
		importDir := filepath.Join(t.TempDir(), "import")
		convert := NewConvert(cfg)

		for _, names := range rounds {
			files := writeXmpTestFiles(t, importDir, names...)
			related, err := files[0].RelatedFiles(false)
			require.NoError(t, err)
			require.Len(t, related.Files, len(names))
			main = related.Main.BaseName()

			before := slices.Clone(related.Files)
			jobs := make(chan ImportJob, 1)
			jobs <- ImportJob{FileName: files[0].FileName(), Related: related, IndexOpt: indexOpt,
				ImportOpt: ImportOptionsMove(importDir, name), Imp: NewImport(cfg, NewIndex(cfg, convert, NewFiles(), NewPhotos()), convert)}
			close(jobs)
			ImportWorker(jobs)

			assert.Equal(t, before, related.Files)
		}

		dests = make(map[string]string)
		require.NoError(t, filepath.Walk(filepath.Join(cfg.OriginalsPath(), name), func(fileName string, info os.FileInfo, walkErr error) error {
			if walkErr == nil && !info.IsDir() {
				data, readErr := os.ReadFile(fileName) //nolint:gosec // G304: test-owned path
				require.NoError(t, readErr)
				dests[xmpTestName(data)] = fileName
				count++
			}
			return nil
		}))

		for _, names := range rounds {
			for _, name := range names {
				require.Contains(t, dests, name)
			}
		}

		return dests, main, count
	}

	// importGroup imports the same group as often as given by rounds.
	importGroup := func(t *testing.T, name string, rounds int, names ...string) (map[string]string, string, int) {
		return importRounds(t, name, slices.Repeat([][]string{names}, rounds)...)
	}

	// developedWith returns the original name of the XMP sidecar a RAW file in originals is developed with.
	developedWith := func(t *testing.T, fileName string) string {
		xmpName := xmpFor(fileName)

		if xmpName == "" {
			return ""
		}

		data, err := os.ReadFile(xmpName) //nolint:gosec // G304: test-owned path
		require.NoError(t, err)

		return xmpTestName(data)
	}

	t.Run("NumberedFiles", func(t *testing.T) {
		dests, _, _ := importGroup(t, "import-xmp-numbered", 1, "IMG_1.DNG", "IMG_1.dng", "IMG_1.DNG.xmp", "IMG_1.xmp")
		assert.Equal(t, "IMG_1.DNG.xmp", developedWith(t, dests["IMG_1.DNG"]))
		assert.Equal(t, "IMG_1.xmp", developedWith(t, dests["IMG_1.dng"]))
	})
	t.Run("MainFile", func(t *testing.T) {
		dests, main, _ := importGroup(t, "import-xmp-main", 1, "IMG_8.DNG", "IMG_8.dng", "IMG_8.xmp")
		assert.Equal(t, "IMG_8.xmp", developedWith(t, dests[main]))
	})
	t.Run("SharedBaseName", func(t *testing.T) {
		dests, _, _ := importGroup(t, "import-xmp-shared", 1, "IMG_1.CR2", "IMG_1.xmp", "IMG_1_abcd.NEF")
		assert.Equal(t, "IMG_1.xmp", developedWith(t, dests["IMG_1.CR2"]))
		assert.Equal(t, "", developedWith(t, dests["IMG_1_abcd.NEF"]))
		assert.Equal(t, dests["IMG_1.CR2"]+".xmp", dests["IMG_1.xmp"])
	})
	t.Run("RawAndJpeg", func(t *testing.T) {
		dests, _, _ := importGroup(t, "import-xmp-jpeg", 1, "IMG_2.CR2", "IMG_2.jpg", "IMG_2.xmp")
		assert.Equal(t, fs.StripExt(dests["IMG_2.CR2"])+".xmp", dests["IMG_2.xmp"])
	})
	t.Run("FullName", func(t *testing.T) {
		dests, _, _ := importGroup(t, "import-xmp-full", 1, "IMG_3.CR2", "IMG_3.CR2.xmp")
		assert.Equal(t, fs.StripExt(dests["IMG_3.CR2"])+".xmp", dests["IMG_3.CR2.xmp"])
	})
	t.Run("Reimport", func(t *testing.T) {
		_, _, count := importGroup(t, "import-xmp-reimport", 2, "IMG_5.CR2", "IMG_5.xmp")
		assert.Equal(t, 2, count)
	})
	t.Run("ReimportSharedBaseName", func(t *testing.T) {
		_, _, count := importGroup(t, "import-xmp-reimport-shared", 2, "IMG_6.CR2", "IMG_6.xmp", "IMG_6_abcd.NEF")
		assert.Equal(t, 3, count)
	})
	t.Run("NewRawNextToStoredSidecar", func(t *testing.T) {
		dests, _, _ := importRounds(t, "import-xmp-stored", []string{"IMG_7.CR2", "IMG_7.xmp"}, []string{"IMG_7.ARW", "IMG_7.CR2"})
		assert.Equal(t, fs.StripExt(dests["IMG_7.CR2"])+".00001.arw", dests["IMG_7.ARW"])
		assert.Equal(t, "IMG_7.xmp", developedWith(t, dests["IMG_7.CR2"]))
		assert.Equal(t, "", developedWith(t, dests["IMG_7.ARW"]))
	})
	t.Run("Unpaired", func(t *testing.T) {
		dests, _, _ := importGroup(t, "import-xmp-unpaired", 1, "IMG_4.CR2", "IMG_4.jpg.xmp")
		assert.Equal(t, "", developedWith(t, dests["IMG_4.CR2"]))
		assert.False(t, make(rawFiles).pairsWith(dests["IMG_4.jpg.xmp"]), dests["IMG_4.jpg.xmp"])
	})
}

func TestXmpFor(t *testing.T) {
	dir := t.TempDir()
	writeXmpTestFiles(t, dir, "a.cr2", "a.xmp", "a.cr2.xmp", "b.cr2", "b.cr2.xmp", "c.cr2")

	t.Run("BaseName", func(t *testing.T) {
		assert.Equal(t, filepath.Join(dir, "a.xmp"), xmpFor(filepath.Join(dir, "a.cr2")))
	})
	t.Run("FullName", func(t *testing.T) {
		assert.Equal(t, filepath.Join(dir, "b.cr2.xmp"), xmpFor(filepath.Join(dir, "b.cr2")))
	})
	t.Run("None", func(t *testing.T) {
		assert.Equal(t, "", xmpFor(filepath.Join(dir, "c.cr2")))
	})
}

func TestImport_DestinationTaken(t *testing.T) {
	cfg := config.NewMinimalTestConfig(t.TempDir())
	imp := &Import{conf: cfg}
	dir := t.TempDir()
	files := writeXmpTestFiles(t, dir, "a.jpg", "b.jpg")
	require.NoError(t, fs.Copy(files[0].FileName(), filepath.Join(dir, "copy.jpg"), false))

	t.Run("Free", func(t *testing.T) {
		taken, err := imp.destinationTaken(filepath.Join(dir, "free.jpg"), files[0])
		assert.False(t, taken)
		assert.NoError(t, err)
	})
	t.Run("OtherContent", func(t *testing.T) {
		taken, err := imp.destinationTaken(files[1].FileName(), files[0])
		assert.True(t, taken)
		assert.NoError(t, err)
	})
	t.Run("SameContent", func(t *testing.T) {
		taken, err := imp.destinationTaken(filepath.Join(dir, "copy.jpg"), files[0])
		assert.True(t, taken)
		assert.ErrorIs(t, err, errDestinationExists)
	})
	t.Run("DanglingLink", func(t *testing.T) {
		require.NoError(t, os.Symlink(filepath.Join(dir, "missing"), filepath.Join(dir, "link.jpg")))
		taken, err := imp.destinationTaken(filepath.Join(dir, "link.jpg"), files[0])
		assert.True(t, taken)
		assert.NoError(t, err)
	})
}

func TestNumberedName(t *testing.T) {
	t.Run("First", func(t *testing.T) {
		assert.Equal(t, "/o/2026/c.cr2", numberedName("/o/2026", "c", 0, ".cr2"))
	})
	t.Run("Numbered", func(t *testing.T) {
		assert.Equal(t, "/o/2026/c.00012.cr2", numberedName("/o/2026", "c", 12, ".cr2"))
	})
}

func TestImport_DestinationFilenameNextToXmp(t *testing.T) {
	cfg := config.NewMinimalTestConfig(t.TempDir())
	imp := &Import{conf: cfg}
	src := writeXmpTestFiles(t, filepath.Join(t.TempDir(), "src"), "IMG_1.CR2", "IMG_1.jpg")
	raw, jpg := src[0], src[1]
	pathPattern, namePattern := cfg.Settings().Import.GetDestName()
	canonical := filepath.Join(cfg.OriginalsPath(), raw.DateCreated().Format(pathPattern), raw.CanonicalName(namePattern))
	require.NoError(t, fs.MkdirAll(filepath.Dir(canonical)))

	t.Run("Raw", func(t *testing.T) {
		require.NoError(t, os.WriteFile(canonical+".xmp", []byte("other"), fs.ModeFile))
		t.Cleanup(func() { _ = os.Remove(canonical + ".xmp") })
		dest, err := imp.destinationFilename(raw, raw, "", storedResult{queried: true})
		require.NoError(t, err)
		assert.Equal(t, canonical+".00001.cr2", dest)
	})
	t.Run("RawFullName", func(t *testing.T) {
		require.NoError(t, os.WriteFile(canonical+".cr2.xmp", []byte("other"), fs.ModeFile))
		t.Cleanup(func() { _ = os.Remove(canonical + ".cr2.xmp") })
		dest, err := imp.destinationFilename(raw, raw, "", storedResult{queried: true})
		require.NoError(t, err)
		assert.Equal(t, canonical+".00001.cr2", dest)
	})
	t.Run("NotRaw", func(t *testing.T) {
		require.NoError(t, os.WriteFile(canonical+".xmp", []byte("other"), fs.ModeFile))
		t.Cleanup(func() { _ = os.Remove(canonical + ".xmp") })
		dest, err := imp.destinationFilename(raw, jpg, "", storedResult{queried: true})
		require.NoError(t, err)
		assert.Equal(t, canonical+".jpg", dest)
	})
	t.Run("NoSidecar", func(t *testing.T) {
		dest, err := imp.destinationFilename(raw, raw, "", storedResult{queried: true})
		require.NoError(t, err)
		assert.Equal(t, canonical+".cr2", dest)
	})
}

func TestNamedXmps(t *testing.T) {
	names := func(files MediaFiles) (result []string) {
		for _, f := range files {
			result = append(result, f.BaseName())
		}
		return result
	}

	t.Run("EditedFile", func(t *testing.T) {
		dir := t.TempDir()
		files := writeXmpTestFiles(t, dir, "IMG_1234.dng", "IMG_E1234.dng")
		writeXmpTestFiles(t, dir, "IMG_E1234.xmp", "IMG_E1234.dng.XMP", "Img_e1234.xmp")
		related := RelatedFiles{Main: files[1], Files: files}
		assert.ElementsMatch(t, []string{"IMG_E1234.xmp", "IMG_E1234.dng.XMP"}, names(namedXmps(related, nil)))
	})
	t.Run("NamedOutside", func(t *testing.T) {
		dir := t.TempDir()
		files := writeXmpTestFiles(t, dir, "IMG_1234.jpg", "IMG_E1234.jpg")
		writeXmpTestFiles(t, dir, "IMG_E1234.dng", "IMG_E1234.xmp")
		assert.Empty(t, namedXmps(RelatedFiles{Main: files[0], Files: files}, nil))
	})
	t.Run("CaseDiffers", func(t *testing.T) {
		dir := t.TempDir()
		if insensitive, err := fs.CaseInsensitiveDir(dir); err != nil || !insensitive {
			t.Skip("the folder does not ignore case")
		}
		files := writeXmpTestFiles(t, dir, "x.dng")
		writeXmpTestFiles(t, dir, "X.xmp")
		assert.Empty(t, namedXmps(RelatedFiles{Main: files[0], Files: files}, nil))
	})
	t.Run("AlreadyInGroup", func(t *testing.T) {
		dir := t.TempDir()
		files := writeXmpTestFiles(t, dir, "IMG_1.dng", "IMG_1.xmp")
		assert.Empty(t, namedXmps(RelatedFiles{Main: files[0], Files: files}, nil))
	})
	t.Run("Skip", func(t *testing.T) {
		dir := t.TempDir()
		files := writeXmpTestFiles(t, dir, "IMG_2.dng")
		writeXmpTestFiles(t, dir, "IMG_2.xmp")
		skip := func(fileName string) bool { return filepath.Base(fileName) == "IMG_2.xmp" }
		assert.Empty(t, namedXmps(RelatedFiles{Main: files[0], Files: files}, skip))
	})
}

func TestPlacedOutside(t *testing.T) {
	dir := t.TempDir()
	files := writeXmpTestFiles(t, dir, "c.00001.dng", "c.00001.xmp", "c.dng", "c.xmp")
	related := RelatedFiles{Main: files[0], Files: files[:2]}

	t.Run("Success", func(t *testing.T) {
		var result []string
		for _, f := range placedOutside(related, []string{files[0].FileName(), files[2].FileName(), files[3].FileName(), files[2].FileName()}) {
			result = append(result, f.BaseName())
		}
		assert.Equal(t, []string{"c.dng", "c.xmp"}, result)
	})
	t.Run("Missing", func(t *testing.T) {
		assert.Empty(t, placedOutside(related, []string{filepath.Join(dir, "missing.dng")}))
	})
	t.Run("NotAllowed", func(t *testing.T) {
		other := writeXmpTestFiles(t, t.TempDir(), "GOPR0124.LRV", "c.zip")
		empty := filepath.Join(t.TempDir(), "empty.jpg")
		require.NoError(t, os.WriteFile(empty, nil, fs.ModeFile))
		assert.Empty(t, placedOutside(related, []string{other[0].FileName(), other[1].FileName(), empty}))
	})
}

func TestRelatedFileAllowed(t *testing.T) {
	files := writeXmpTestFiles(t, t.TempDir(), "a.dng", "GOPR0124.LRV", "a.zip")

	t.Run("Allowed", func(t *testing.T) {
		assert.True(t, relatedFileAllowed(files[0], true))
		assert.True(t, relatedFileAllowed(files[1], false))
	})
	t.Run("ProxyWithoutPartner", func(t *testing.T) {
		assert.False(t, relatedFileAllowed(files[1], true))
	})
	t.Run("Archive", func(t *testing.T) {
		assert.False(t, relatedFileAllowed(files[2], true))
	})
	t.Run("RawDisabled", func(t *testing.T) {
		disabled := Config().Options().DisableRaw
		Config().Options().DisableRaw = true
		t.Cleanup(func() { Config().Options().DisableRaw = disabled })
		assert.False(t, relatedFileAllowed(files[0], true))
	})
	t.Run("Nil", func(t *testing.T) {
		assert.False(t, relatedFileAllowed(nil, true))
	})
}

func TestMainCandidates(t *testing.T) {
	t.Run("MainFirst", func(t *testing.T) {
		assert.Equal(t, []string{"/o/c.00001.dng", "/o/c.dng", "/o/c.jpg"}, mainCandidates("/o/c.00001.dng", []string{"/o/c.dng", "/o/c.00001.dng", "/o/c.xmp", "/o/c.jpg", "/o/c.dng"}, nil))
	})
	t.Run("NoMain", func(t *testing.T) {
		assert.Equal(t, []string{"/o/c.dng"}, mainCandidates("", []string{"/o/c.dng", "/o/c.json"}, nil))
	})
	t.Run("Allowed", func(t *testing.T) {
		allowed := func(name string) bool { return name != "/o/c.jpg" }
		assert.Equal(t, []string{"/o/c.00001.dng", "/o/c.dng"}, mainCandidates("/o/c.00001.dng", []string{"/o/c.dng", "/o/c.jpg"}, allowed))
	})
	t.Run("None", func(t *testing.T) {
		assert.Empty(t, mainCandidates("", nil, nil))
	})
}

func TestFileNameSet(t *testing.T) {
	files := writeXmpTestFiles(t, t.TempDir(), "a.jpg", "b.jpg")

	t.Run("Success", func(t *testing.T) {
		assert.Equal(t, map[string]bool{files[0].FileName(): true, files[1].FileName(): true}, fileNameSet(append(files, nil)))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Empty(t, fileNameSet(nil))
	})
}
