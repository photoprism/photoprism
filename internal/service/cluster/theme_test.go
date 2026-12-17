package cluster

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/fs"
)

// themeZipEntry describes an entry of a test theme archive.
type themeZipEntry struct {
	name, content string
	mode          os.FileMode
}

// writeThemeZip creates a theme archive with the specified entries, in order.
func writeThemeZip(t *testing.T, entries ...themeZipEntry) string {
	t.Helper()

	zipPath := filepath.Join(t.TempDir(), "theme.zip")
	file, err := os.Create(zipPath) //nolint:gosec // test temp directory
	require.NoError(t, err)

	zw := zip.NewWriter(file)

	for _, e := range entries {
		header := &zip.FileHeader{Name: e.name, Method: zip.Store}

		if e.mode != 0 {
			header.SetMode(e.mode)
		}

		w, createErr := zw.CreateHeader(header)
		require.NoError(t, createErr)
		_, err = w.Write([]byte(e.content))
		require.NoError(t, err)
	}

	require.NoError(t, zw.Close())
	require.NoError(t, file.Close())

	return zipPath
}

// themeFile returns a regular theme archive entry.
func themeFile(name, content string) themeZipEntry {
	return themeZipEntry{name: name, content: content}
}

// useThemeLimits sets the theme archive bounds for the duration of a test.
func useThemeLimits(t *testing.T, fileLimit, totalLimit int64) {
	t.Helper()

	prevFile, prevTotal := themeFileSizeLimit, themeTotalSizeLimit
	t.Cleanup(func() { themeFileSizeLimit, themeTotalSizeLimit = prevFile, prevTotal })
	themeFileSizeLimit, themeTotalSizeLimit = fileLimit, totalLimit
}

func TestExtractTheme(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		dir := t.TempDir()
		zipPath := writeThemeZip(t,
			themeFile("app.js", "js"),
			themeFile("nested/good.css", "css"),
			themeFile("~font.css", "css"),
			themeFile("$logo.svg", "svg"),
		)

		require.NoError(t, ExtractTheme(zipPath, dir))
		assert.FileExists(t, filepath.Join(dir, "app.js"))
		assert.FileExists(t, filepath.Join(dir, "nested", "good.css"))
		assert.FileExists(t, filepath.Join(dir, "~font.css"))
		assert.FileExists(t, filepath.Join(dir, "$logo.svg"))
	})
	t.Run("HiddenAndSystemNamesAreSkipped", func(t *testing.T) {
		dir := t.TempDir()
		zipPath := writeThemeZip(t,
			themeFile("app.js", "js"),
			themeFile(".hidden", "x"),
			themeFile("@eaDir/thumb.jpg", "x"),
			themeFile("@x.txt", "x"),
			themeFile("__MACOSX/app.js", "x"),
			themeFile("nested/._good.css", "x"),
			themeFile(".git/config.css", "x"),
			themeFile("css\\.hidden.css", "x"),
			themeFile("./main.css", "css"),
		)

		require.NoError(t, ExtractTheme(zipPath, dir))
		assert.FileExists(t, filepath.Join(dir, "app.js"))
		assert.FileExists(t, filepath.Join(dir, "main.css"))
		assert.NoFileExists(t, filepath.Join(dir, ".hidden"))
		assert.NoFileExists(t, filepath.Join(dir, "@x.txt"))
		assert.NoFileExists(t, filepath.Join(dir, "nested", "._good.css"))
		assert.NoDirExists(t, filepath.Join(dir, "@eaDir"))
		assert.NoDirExists(t, filepath.Join(dir, ".git"))
		assert.NoDirExists(t, filepath.Join(dir, "css"))
		assert.NoDirExists(t, filepath.Join(dir, "__MACOSX"))
	})
	t.Run("CreationMode", func(t *testing.T) {
		dir := t.TempDir()
		zipPath := writeThemeZip(t,
			themeZipEntry{name: "app.js", content: "js", mode: os.ModeSetuid | os.ModeSetgid | os.ModeSticky | 0o777},
			themeZipEntry{name: "app.css", content: "css", mode: 0o400},
		)

		require.NoError(t, ExtractTheme(zipPath, dir))

		for _, name := range []string{"app.js", "app.css"} {
			info, err := os.Stat(filepath.Join(dir, name))
			require.NoError(t, err)
			assert.Zero(t, info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky), name)
			assert.Zero(t, info.Mode().Perm()&0o111, name)
			assert.Equal(t, os.FileMode(0o600), info.Mode().Perm()&0o600, name)
		}
	})
	t.Run("UnsafeEntriesFail", func(t *testing.T) {
		for _, name := range []string{"../outside.txt", "safe/../../escape.txt", "/absolute.txt", "C:/drive.txt", "..\\win-outside.txt", "fonts/a..b.css"} {
			t.Run(name, func(t *testing.T) {
				root := t.TempDir()
				dir := filepath.Join(root, "theme")
				require.NoError(t, os.Mkdir(dir, 0o700))

				err := ExtractTheme(writeThemeZip(t, themeFile("app.js", "js"), themeFile(name, "x")), dir)

				require.Error(t, err)
				assert.NoFileExists(t, filepath.Join(dir, "app.js"))
				assert.NoFileExists(t, filepath.Join(root, "outside.txt"))
				assert.NoFileExists(t, filepath.Join(root, "escape.txt"))
			})
		}
	})
	t.Run("NestedFilesAreRemoved", func(t *testing.T) {
		// Implicit parent directories may remain, but no extracted file does.
		dir := t.TempDir()
		zipPath := writeThemeZip(t, themeFile("app.js", "js"), themeFile("css/nested/app.css", "css"), themeFile("../outside.txt", "x"))

		require.Error(t, ExtractTheme(zipPath, dir))
		assert.NoFileExists(t, filepath.Join(dir, "app.js"))
		assert.NoFileExists(t, filepath.Join(dir, "css", "nested", "app.css"))
	})
	t.Run("SymlinkFails", func(t *testing.T) {
		dir := t.TempDir()
		zipPath := writeThemeZip(t, themeFile("app.js", "js"), themeZipEntry{name: "link.css", content: "/etc/passwd", mode: os.ModeSymlink | 0o777})

		require.Error(t, ExtractTheme(zipPath, dir))
		assert.NoFileExists(t, filepath.Join(dir, "app.js"))
		assert.NoFileExists(t, filepath.Join(dir, "link.css"))
	})
	t.Run("BackslashNameUsesSlash", func(t *testing.T) {
		dir := t.TempDir()

		require.NoError(t, ExtractTheme(writeThemeZip(t, themeFile("nested\\win.css", "css")), dir))
		assert.FileExists(t, filepath.Join(dir, "nested", "win.css"))
	})
	t.Run("FileAtLimit", func(t *testing.T) {
		useThemeLimits(t, 40, 100)
		dir := t.TempDir()

		require.NoError(t, ExtractTheme(writeThemeZip(t, themeFile("app.css", strings.Repeat("a", 40))), dir))
		assert.FileExists(t, filepath.Join(dir, "app.css"))
	})
	t.Run("FileOverLimit", func(t *testing.T) {
		useThemeLimits(t, 40, 100)
		dir := t.TempDir()
		zipPath := writeThemeZip(t, themeFile("app.js", "js"), themeFile("app.css", strings.Repeat("a", 41)))

		require.Error(t, ExtractTheme(zipPath, dir))
		assert.NoFileExists(t, filepath.Join(dir, "app.js"))
		assert.NoFileExists(t, filepath.Join(dir, "app.css"))
	})
	t.Run("TotalBelowLimit", func(t *testing.T) {
		useThemeLimits(t, 40, 100)
		zipPath := writeThemeZip(t, themeFile("a.css", strings.Repeat("a", 40)), themeFile("b.css", strings.Repeat("b", 40)), themeFile("c.css", strings.Repeat("c", 19)))

		require.NoError(t, ExtractTheme(zipPath, t.TempDir()))
	})
	t.Run("TotalAtLimitFails", func(t *testing.T) {
		// fs.Unzip requires each file to leave at least one byte of the total budget.
		useThemeLimits(t, 40, 100)
		dir := t.TempDir()
		zipPath := writeThemeZip(t, themeFile("app.js", strings.Repeat("a", 40)), themeFile("b.css", strings.Repeat("b", 40)), themeFile("c.css", strings.Repeat("c", 20)))

		require.Error(t, ExtractTheme(zipPath, dir))
		assert.NoFileExists(t, filepath.Join(dir, "app.js"))
		assert.NoFileExists(t, filepath.Join(dir, "b.css"))
	})
	t.Run("MissingArchive", func(t *testing.T) {
		require.Error(t, ExtractTheme(filepath.Join(t.TempDir(), "missing.zip"), t.TempDir()))
	})
}

func TestThemeNameHidden(t *testing.T) {
	t.Run("Visible", func(t *testing.T) {
		for _, name := range []string{"app.js", "css/app.css", "./main.css", "fonts/", "~font.css", "$logo.svg", "nested\\win.css"} {
			assert.False(t, themeNameHidden(name), name)
		}
	})
	t.Run("Hidden", func(t *testing.T) {
		for _, name := range []string{".hidden", "@x.txt", "@eaDir/thumb.jpg", ".git/config", "nested/._good.css", "__MACOSX/app.js", "css\\.hidden.css", ".well-known/"} {
			assert.True(t, themeNameHidden(name), name)
		}
	})
}

// themeArchive returns a theme archive with the specified entries.
func themeArchive(t *testing.T, entries ...themeZipEntry) []byte {
	t.Helper()

	data, err := os.ReadFile(writeThemeZip(t, entries...)) //nolint:gosec // test temp directory
	require.NoError(t, err)

	return data
}

// writeThemeV1 writes an installed theme into dir, including a file the next version no longer has.
func writeThemeV1(t *testing.T, dir string) {
	t.Helper()

	require.NoError(t, os.MkdirAll(filepath.Join(dir, "css"), fs.ModeDir))
	require.NoError(t, os.WriteFile(filepath.Join(dir, fs.AppJsFile), []byte("v1"), fs.ModeFile))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "v1-only.css"), []byte("v1"), fs.ModeFile))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "css", "style.css"), []byte("v1"), fs.ModeFile))
}

// assertThemeV1 checks that dir still holds the theme writeThemeV1 wrote, and no staging folder.
func assertThemeV1(t *testing.T, dir string) {
	t.Helper()

	for _, name := range []string{fs.AppJsFile, "v1-only.css", filepath.Join("css", "style.css")} {
		data, err := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // test temp directory
		require.NoError(t, err, name)
		assert.Equal(t, "v1", string(data), name)
	}

	assertNoThemeStage(t, dir)
}

// assertNoThemeStage checks that dir holds no staging folder.
func assertNoThemeStage(t *testing.T, dir string) {
	t.Helper()

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)

	for _, entry := range entries {
		assert.False(t, strings.HasPrefix(entry.Name(), themeStagePrefix), entry.Name())
	}
}

// failingReader returns its data and then an error, like a download that is interrupted.
type failingReader struct{ data []byte }

// Read returns the remaining data, then io.ErrUnexpectedEOF.
func (r *failingReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.ErrUnexpectedEOF
	}

	n := copy(p, r.data)
	r.data = r.data[n:]

	return n, nil
}

func TestInstallTheme(t *testing.T) {
	t.Run("NewFolder", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "theme")
		require.NoError(t, InstallTheme(bytes.NewReader(themeArchive(t, themeFile(fs.AppJsFile, "v2"))), dir))
		assert.FileExists(t, filepath.Join(dir, fs.AppJsFile))
		assertNoThemeStage(t, dir)
	})
	t.Run("ReplacesEntries", func(t *testing.T) {
		dir := t.TempDir()
		writeThemeV1(t, dir)
		archive := themeArchive(t, themeFile(fs.AppJsFile, "v2"), themeFile("css/style.css", "v2"), themeFile(".hidden", "x"))
		require.NoError(t, InstallTheme(bytes.NewReader(archive), dir))
		data, err := os.ReadFile(filepath.Join(dir, fs.AppJsFile)) //nolint:gosec // test temp directory
		require.NoError(t, err)
		assert.Equal(t, "v2", string(data))
		data, err = os.ReadFile(filepath.Join(dir, "css", "style.css")) //nolint:gosec // test temp directory
		require.NoError(t, err)
		assert.Equal(t, "v2", string(data))
		assert.NoFileExists(t, filepath.Join(dir, "v1-only.css"))
		assert.NoFileExists(t, filepath.Join(dir, ".hidden"))
		assertNoThemeStage(t, dir)
	})
	t.Run("ArchiveAtLimit", func(t *testing.T) {
		archive := themeArchive(t, themeFile(fs.AppJsFile, "v2"))
		useThemeArchiveLimit(t, int64(len(archive)))
		dir := t.TempDir()
		writeThemeV1(t, dir)
		require.NoError(t, InstallTheme(bytes.NewReader(archive), dir))
		assert.NoFileExists(t, filepath.Join(dir, "v1-only.css"))
	})
	t.Run("ArchiveTooLargeKeepsTheme", func(t *testing.T) {
		archive := themeArchive(t, themeFile(fs.AppJsFile, "v2"))
		useThemeArchiveLimit(t, int64(len(archive))-1)
		dir := t.TempDir()
		writeThemeV1(t, dir)
		assert.ErrorIs(t, InstallTheme(bytes.NewReader(archive), dir), ErrThemeArchiveTooLarge)
		assertThemeV1(t, dir)
	})
	t.Run("InterruptedDownloadKeepsTheme", func(t *testing.T) {
		archive := themeArchive(t, themeFile(fs.AppJsFile, "v2"))
		dir := t.TempDir()
		writeThemeV1(t, dir)
		assert.ErrorIs(t, InstallTheme(&failingReader{data: archive[:len(archive)/2]}, dir), io.ErrUnexpectedEOF)
		assertThemeV1(t, dir)
	})
	t.Run("InvalidArchiveKeepsTheme", func(t *testing.T) {
		dir := t.TempDir()
		writeThemeV1(t, dir)
		assert.Error(t, InstallTheme(strings.NewReader("not a zip"), dir))
		assertThemeV1(t, dir)
	})
	t.Run("UnsafeEntryKeepsTheme", func(t *testing.T) {
		dir := t.TempDir()
		writeThemeV1(t, dir)
		archive := themeArchive(t, themeFile(fs.AppJsFile, "v2"), themeFile("css/../v1-only.css", "v2"))
		assert.Error(t, InstallTheme(bytes.NewReader(archive), dir))
		assertThemeV1(t, dir)
	})
	t.Run("SuccessAfterFailedAttempt", func(t *testing.T) {
		dir := t.TempDir()
		writeThemeV1(t, dir)
		assert.Error(t, InstallTheme(bytes.NewReader(themeArchive(t, themeFile("css/../app.js", "v2"))), dir))
		require.NoError(t, InstallTheme(bytes.NewReader(themeArchive(t, themeFile(fs.AppJsFile, "v2"))), dir))
		data, err := os.ReadFile(filepath.Join(dir, fs.AppJsFile)) //nolint:gosec // test temp directory
		require.NoError(t, err)
		assert.Equal(t, "v2", string(data))
		assert.NoFileExists(t, filepath.Join(dir, "v1-only.css"))
		assertNoThemeStage(t, dir)
	})
	t.Run("RemovesStaleStage", func(t *testing.T) {
		dir := t.TempDir()
		writeThemeV1(t, dir)
		stale := filepath.Join(dir, themeStagePrefix+"stale")
		require.NoError(t, os.MkdirAll(stale, fs.ModeDir))
		require.NoError(t, os.WriteFile(filepath.Join(stale, "theme.zip"), []byte("x"), fs.ModeFile))
		require.NoError(t, InstallTheme(bytes.NewReader(themeArchive(t, themeFile(fs.AppJsFile, "v2"))), dir))
		assert.NoDirExists(t, stale)
		assertNoThemeStage(t, dir)
	})
	t.Run("DestinationIsFile", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "theme")
		require.NoError(t, os.WriteFile(dir, []byte("x"), fs.ModeFile))
		assert.Error(t, InstallTheme(bytes.NewReader(themeArchive(t, themeFile(fs.AppJsFile, "v2"))), dir))
	})
}

func TestSaveThemeArchive(t *testing.T) {
	t.Run("AtLimit", func(t *testing.T) {
		useThemeArchiveLimit(t, 4)
		zipName := filepath.Join(t.TempDir(), "theme.zip")
		require.NoError(t, saveThemeArchive(strings.NewReader("1234"), zipName))
		data, err := os.ReadFile(zipName) //nolint:gosec // test temp directory
		require.NoError(t, err)
		assert.Equal(t, "1234", string(data))
	})
	t.Run("AboveLimit", func(t *testing.T) {
		useThemeArchiveLimit(t, 4)
		err := saveThemeArchive(strings.NewReader("12345"), filepath.Join(t.TempDir(), "theme.zip"))
		assert.ErrorIs(t, err, ErrThemeArchiveTooLarge)
	})
	t.Run("ExistingFile", func(t *testing.T) {
		zipName := filepath.Join(t.TempDir(), "theme.zip")
		require.NoError(t, os.WriteFile(zipName, []byte("x"), fs.ModeFile))
		assert.ErrorIs(t, saveThemeArchive(strings.NewReader("1234"), zipName), os.ErrExist)
	})
}

func TestReplaceThemeFiles(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		dir := t.TempDir()
		writeThemeV1(t, dir)
		stage, err := os.MkdirTemp(dir, themeStagePrefix+"*")
		require.NoError(t, err)
		src := filepath.Join(stage, "files")
		require.NoError(t, os.MkdirAll(src, fs.ModeDir))
		require.NoError(t, os.WriteFile(filepath.Join(src, fs.AppJsFile), []byte("v2"), fs.ModeFile))
		require.NoError(t, replaceThemeFiles(src, dir, stage))
		assert.FileExists(t, filepath.Join(dir, fs.AppJsFile))
		assert.NoFileExists(t, filepath.Join(dir, "v1-only.css"))
		assert.DirExists(t, stage)
	})
	t.Run("FailureRestoresEntries", func(t *testing.T) {
		dir := t.TempDir()
		writeThemeV1(t, dir)
		stage, err := os.MkdirTemp(dir, themeStagePrefix+"*")
		require.NoError(t, err)
		assert.Error(t, replaceThemeFiles(filepath.Join(stage, "missing"), dir, stage))
		require.NoError(t, os.RemoveAll(stage))
		assertThemeV1(t, dir)
	})
	t.Run("FailureRemovesAddedEntries", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("skipping test as root: moving a read-only folder needs no write permission")
		}
		dir := t.TempDir()
		writeThemeV1(t, dir)
		stage, err := os.MkdirTemp(dir, themeStagePrefix+"*")
		require.NoError(t, err)
		src := filepath.Join(stage, "files")
		locked := filepath.Join(src, "b")
		require.NoError(t, os.MkdirAll(locked, fs.ModeDir))
		require.NoError(t, os.WriteFile(filepath.Join(src, "a.css"), []byte("v2"), fs.ModeFile))
		require.NoError(t, os.Chmod(locked, 0o500))       //nolint:gosec // test folder
		t.Cleanup(func() { _ = os.Chmod(locked, 0o700) }) //nolint:gosec // test folder
		assert.Error(t, replaceThemeFiles(src, dir, stage))
		assert.NoFileExists(t, filepath.Join(dir, "a.css"))
		assert.NoDirExists(t, filepath.Join(dir, "b"))
		require.NoError(t, os.Chmod(locked, 0o700)) //nolint:gosec // test folder
		require.NoError(t, os.RemoveAll(stage))
		assertThemeV1(t, dir)
	})
	t.Run("RestoreFailed", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("skipping test as root: moving a read-only folder needs no write permission")
		}
		dir := t.TempDir()
		writeThemeV1(t, dir)
		stage, err := os.MkdirTemp(dir, themeStagePrefix+"*")
		require.NoError(t, err)
		src := filepath.Join(stage, "files")
		locked := filepath.Join(src, "css", "locked")
		blocked := filepath.Join(src, "zz")
		require.NoError(t, os.MkdirAll(locked, fs.ModeDir))
		require.NoError(t, os.MkdirAll(blocked, fs.ModeDir))
		require.NoError(t, os.WriteFile(filepath.Join(locked, "f"), []byte("v2"), fs.ModeFile))
		require.NoError(t, os.Chmod(locked, 0o500))  //nolint:gosec // test folder
		require.NoError(t, os.Chmod(blocked, 0o500)) //nolint:gosec // test folder
		t.Cleanup(func() {
			_ = os.Chmod(filepath.Join(dir, "css", "locked"), 0o700) //nolint:gosec // test folder
			_ = os.Chmod(locked, 0o700)                              //nolint:gosec // test folder
			_ = os.Chmod(blocked, 0o700)                             //nolint:gosec // test folder
		})
		err = replaceThemeFiles(src, dir, stage)
		assert.ErrorIs(t, err, errThemeRestore)
		assert.FileExists(t, filepath.Join(stage, "previous", "css", "style.css"))
	})
}

// useThemeArchiveLimit sets the theme archive size limit for the duration of a test.
func useThemeArchiveLimit(t *testing.T, limit int64) {
	t.Helper()

	prev := themeArchiveSizeLimit
	t.Cleanup(func() { themeArchiveSizeLimit = prev })
	themeArchiveSizeLimit = limit
}
