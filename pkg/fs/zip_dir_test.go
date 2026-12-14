package fs

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// zipBytes returns an archive with n empty stored entries, preceded by prefix.
func zipBytes(t *testing.T, prefix []byte, n int) []byte {
	t.Helper()

	var buf bytes.Buffer
	buf.Write(prefix)
	zw := zip.NewWriter(&buf)

	for i := range n {
		_, err := zw.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("%d.txt", i), Method: zip.Store})
		require.NoError(t, err)
	}

	require.NoError(t, zw.Close())

	return buf.Bytes()
}

// setZip64Records sets the number of entries in the zip64 end record of an archive.
func setZip64Records(t *testing.T, b []byte, records uint64) {
	t.Helper()

	i := bytes.LastIndex(b, []byte{0x50, 0x4b, 0x06, 0x06})
	require.Positive(t, i)
	binary.LittleEndian.PutUint64(b[i+24:], records)
	binary.LittleEndian.PutUint64(b[i+32:], records)
}

func TestCheckZipEntries(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		b := zipBytes(t, nil, 5)
		assert.NoError(t, checkZipEntries(bytes.NewReader(b), int64(len(b)), 5))
	})
	t.Run("Declared", func(t *testing.T) {
		b := zipBytes(t, nil, 5)
		assert.ErrorIs(t, checkZipEntries(bytes.NewReader(b), int64(len(b)), 4), ErrZipEntryLimit)
	})
	t.Run("Unlimited", func(t *testing.T) {
		b := zipBytes(t, nil, 5)
		assert.NoError(t, checkZipEntries(bytes.NewReader(b), int64(len(b)), 0))
	})
	t.Run("Zip64", func(t *testing.T) {
		b := zipBytes(t, nil, 65537)
		assert.NoError(t, checkZipEntries(bytes.NewReader(b), int64(len(b)), 65537))
		assert.ErrorIs(t, checkZipEntries(bytes.NewReader(b), int64(len(b)), 65536), ErrZipEntryLimit)
	})
	t.Run("MoreRecordsThanDeclared", func(t *testing.T) {
		b := zipBytes(t, nil, 65537)
		setZip64Records(t, b, 1)
		r, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		require.NoError(t, err)
		require.Len(t, r.File, 65537)
		assert.ErrorIs(t, checkZipEntries(bytes.NewReader(b), int64(len(b)), 100), ErrZipEntryLimit)
		assert.NoError(t, checkZipEntries(bytes.NewReader(b), int64(len(b)), 65537))
	})
	t.Run("NegativeZip64Offset", func(t *testing.T) {
		b := zipBytes(t, nil, 131071)
		end64 := bytes.LastIndex(b, []byte{0x50, 0x4b, 0x06, 0x06})
		loc := bytes.LastIndex(b, []byte{0x50, 0x4b, 0x06, 0x07})
		end := bytes.LastIndex(b, []byte{0x50, 0x4b, 0x05, 0x06})
		require.Positive(t, end64)
		binary.LittleEndian.PutUint64(b[loc+8:], 1<<63)
		binary.LittleEndian.PutUint32(b[end+12:], uint32(binary.LittleEndian.Uint64(b[end64+40:]))) //nolint:gosec // test archive below 4 GiB
		binary.LittleEndian.PutUint32(b[end+16:], uint32(binary.LittleEndian.Uint64(b[end64+48:]))) //nolint:gosec // test archive below 4 GiB
		r, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		require.NoError(t, err)
		require.Len(t, r.File, 131071)
		assert.ErrorIs(t, checkZipEntries(bytes.NewReader(b), int64(len(b)), 100000), ErrZipEntryLimit)
	})
	t.Run("ShortInput", func(t *testing.T) {
		end := make([]byte, zipDirEndLen)
		binary.LittleEndian.PutUint32(end, zipDirEndSig)
		for _, b := range [][]byte{nil, []byte("0123456789"), end} {
			assert.NoError(t, checkZipEntries(bytes.NewReader(b), int64(len(b)), 1))
		}
	})
	t.Run("Prefix", func(t *testing.T) {
		b := zipBytes(t, bytes.Repeat([]byte{'x'}, 100), 5)
		r, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		require.NoError(t, err)
		require.Len(t, r.File, 5)
		assert.NoError(t, checkZipEntries(bytes.NewReader(b), int64(len(b)), 5))
		assert.ErrorIs(t, checkZipEntries(bytes.NewReader(b), int64(len(b)), 4), ErrZipEntryLimit)
	})
	t.Run("NotAnArchive", func(t *testing.T) {
		b := bytes.Repeat([]byte{'x'}, 2000)
		assert.NoError(t, checkZipEntries(bytes.NewReader(b), int64(len(b)), 1))
	})
}

func TestZipDirRecords(t *testing.T) {
	b := zipBytes(t, nil, 5)
	_, offsets := zipDirectory(bytes.NewReader(b), int64(len(b)))
	require.Len(t, offsets, 1)

	t.Run("Success", func(t *testing.T) {
		assert.Equal(t, 5, zipDirRecords(bytes.NewReader(b), offsets[0], int64(len(b)), 10))
	})
	t.Run("StopsAboveLimit", func(t *testing.T) {
		assert.Equal(t, 3, zipDirRecords(bytes.NewReader(b), offsets[0], int64(len(b)), 2))
	})
	t.Run("NoRecord", func(t *testing.T) {
		assert.Equal(t, 0, zipDirRecords(bytes.NewReader(b), 0, int64(len(b)), 10))
	})
}

func TestZipDirectory(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		b := zipBytes(t, nil, 3)
		records, offsets := zipDirectory(bytes.NewReader(b), int64(len(b)))
		assert.Equal(t, uint64(3), records)
		assert.Equal(t, []int64{int64(bytes.Index(b, []byte{0x50, 0x4b, 0x01, 0x02}))}, offsets)
	})
	t.Run("Prefix", func(t *testing.T) {
		b := zipBytes(t, bytes.Repeat([]byte{'x'}, 100), 3)
		records, offsets := zipDirectory(bytes.NewReader(b), int64(len(b)))
		assert.Equal(t, uint64(3), records)
		dir := int64(bytes.Index(b, []byte{0x50, 0x4b, 0x01, 0x02}))
		assert.Equal(t, []int64{dir, dir - 100}, offsets)
	})
	t.Run("Comment", func(t *testing.T) {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		require.NoError(t, zw.SetComment(string(bytes.Repeat([]byte{'c'}, 2000))))
		_, err := zw.Create("a.txt")
		require.NoError(t, err)
		require.NoError(t, zw.Close())
		records, offsets := zipDirectory(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
		assert.Equal(t, uint64(1), records)
		assert.Len(t, offsets, 1)
	})
	t.Run("NoDirectory", func(t *testing.T) {
		b := bytes.Repeat([]byte{'x'}, 100)
		records, offsets := zipDirectory(bytes.NewReader(b), int64(len(b)))
		assert.Zero(t, records)
		assert.Empty(t, offsets)
	})
}

func TestZipDirEndIndex(t *testing.T) {
	end := make([]byte, zipDirEndLen)
	binary.LittleEndian.PutUint32(end, zipDirEndSig)

	t.Run("Success", func(t *testing.T) {
		assert.Equal(t, 3, zipDirEndIndex(append([]byte("abc"), end...)))
	})
	t.Run("Last", func(t *testing.T) {
		b := append(append(slices.Clone(end), 'x', 'y'), end...)
		assert.Equal(t, zipDirEndLen+2, zipDirEndIndex(b))
	})
	t.Run("CommentTooLong", func(t *testing.T) {
		b := slices.Clone(end)
		binary.LittleEndian.PutUint16(b[zipDirEndLen-2:], 10)
		assert.Equal(t, -1, zipDirEndIndex(b))
	})
	t.Run("None", func(t *testing.T) {
		assert.Equal(t, -1, zipDirEndIndex([]byte("no record here, just text")))
	})
}

func TestUnzip_EntryLimitBeforeExtraction(t *testing.T) {
	dir := t.TempDir()
	zipName := filepath.Join(dir, "limit.zip")
	require.NoError(t, os.WriteFile(zipName, zipBytes(t, nil, 5), ModeFile))

	orig := MaxUnzipEntries
	MaxUnzipEntries = 3
	t.Cleanup(func() { MaxUnzipEntries = orig })

	out := filepath.Join(dir, "out")
	files, skipped, err := Unzip(zipName, out, 0, -1)
	assert.ErrorIs(t, err, ErrZipEntryLimit)
	assert.Empty(t, files)
	assert.Empty(t, skipped)
	assert.NoDirExists(t, out)

	MaxUnzipEntries = 5
	files, _, err = Unzip(zipName, out, 0, -1)
	assert.NoError(t, err)
	assert.Len(t, files, 5)
}
