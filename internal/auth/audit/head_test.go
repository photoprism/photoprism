package audit

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/pkg/fs"
)

func TestHeadFile(t *testing.T) {
	signer := testSigner("test")
	now := time.Now().UTC().Truncate(time.Second)
	want := headFile{ID: 7, Hash: "hash", KeyID: "key",
		Gaps:   []gap{{IDs: []string{"gap"}, First: now, Last: now, Count: 2, Actions: map[string]uint64{"download/zip": 2}}},
		Marker: newMarker(activity.ActionRestore),
	}

	t.Run("RoundTrip", func(t *testing.T) {
		dir := t.TempDir()

		require.NoError(t, writeHead(dir, signer, want))

		found, state, err := readHead(dir, signer)

		require.NoError(t, err)
		assert.Equal(t, headValid, state)
		assert.NotEmpty(t, found.Sig)
		found.Sig = ""
		assert.Equal(t, want, found)

		// No staged file is left behind.
		files, err := os.ReadDir(dir)

		require.NoError(t, err)
		assert.Len(t, files, 1)
	})
	t.Run("Stored", func(t *testing.T) {
		// A file that was written before must remain valid. Otherwise, its instance reports a break.
		const content = `{"id":7,"hash":"0011","key":"key","gaps":[{"ids":["abc"],"first":"2026-12-29T10:11:12Z","last":"2026-12-29T10:11:13Z","count":2,"actions":{"download/zip":2}}],"marker":{"id":"def","action":"restore","time":"2026-12-29T10:11:14Z"},"sig":"47e088db1c83fd9f3b353321799fe3b3e9995be53f5fbd18ac2c4979ad8c0287"}`

		dir := t.TempDir()
		require.NoError(t, os.WriteFile(headFileName(dir), []byte(content), fs.ModeFile))

		found, state, err := readHead(dir, signer)

		require.NoError(t, err)
		assert.Equal(t, headValid, state)
		assert.Equal(t, uint(7), found.ID)
		assert.Equal(t, []string{"abc"}, gapIDs(found.Gaps))
		assert.Equal(t, map[string]uint64{"download/zip": 2}, found.Gaps[0].Actions)
		assert.Equal(t, activity.ActionRestore, found.Marker.Action)
	})
	t.Run("Missing", func(t *testing.T) {
		_, state, err := readHead(t.TempDir(), signer)

		require.NoError(t, err)
		assert.Equal(t, headMissing, state)
	})
	t.Run("OtherKey", func(t *testing.T) {
		dir := t.TempDir()

		require.NoError(t, writeHead(dir, testSigner("other"), want))

		found, state, err := readHead(dir, signer)

		require.NoError(t, err)
		assert.Equal(t, headInvalid, state)
		assert.Equal(t, headFile{}, found)
	})
	t.Run("Damaged", func(t *testing.T) {
		dir := t.TempDir()

		for _, content := range []string{"", "{", `{"id":7,"hash":"hash"}`, `{"id":7,"hash":"hash","key":"key","sig":"00"}`} {
			require.NoError(t, os.WriteFile(headFileName(dir), []byte(content), fs.ModeFile))

			_, state, err := readHead(dir, signer)

			require.NoError(t, err)
			assert.Equal(t, headInvalid, state, content)
		}
	})
	t.Run("NotReadable", func(t *testing.T) {
		dir := t.TempDir()

		require.NoError(t, os.Mkdir(headFileName(dir), fs.ModeDir))

		_, _, err := readHead(dir, signer)

		require.Error(t, err, "it is not known whether the file is damaged")
		assert.True(t, unavailable(err))
	})
	t.Run("KeepsMode", func(t *testing.T) {
		dir := t.TempDir()

		require.NoError(t, writeHead(dir, signer, want))

		info, err := os.Stat(headFileName(dir))

		require.NoError(t, err)
		assert.Equal(t, fs.ModeConfigFile, info.Mode().Perm())
		require.NoError(t, os.Chmod(headFileName(dir), 0o640)) //nolint:gosec // holds no secret
		require.NoError(t, writeHead(dir, signer, want))

		info, err = os.Stat(headFileName(dir))

		require.NoError(t, err)
		assert.EqualValues(t, 0o640, info.Mode().Perm())
	})
	t.Run("NotWritable", func(t *testing.T) {
		assert.Error(t, writeHead(filepath.Join(t.TempDir(), "missing"), signer, want))
	})
}

func TestLockKeys(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		dir := testKeysPath(t)
		unlock, err := lockKeys(dir, time.Second)

		require.NoError(t, err)

		_, err = lockKeys(dir, 20*time.Millisecond)

		require.Error(t, err)
		assert.True(t, unavailable(err))
		unlock()

		unlock, err = lockKeys(dir, 0)

		require.NoError(t, err)
		unlock()
	})
	t.Run("ReadOnly", func(t *testing.T) {
		// A key from a read-only volume can be locked as well.
		dir := testKeysPath(t)

		require.NoError(t, os.Chmod(filepath.Join(dir, fs.AuditKeyFile), 0o400))

		unlock, err := lockKeys(dir, time.Second)

		require.NoError(t, err)

		_, err = lockKeys(dir, 0)

		require.Error(t, err)
		unlock()
	})
	t.Run("Missing", func(t *testing.T) {
		_, err := lockKeys(t.TempDir(), time.Second)

		require.Error(t, err)
		assert.True(t, unavailable(err))
	})
}

func TestNewMarker(t *testing.T) {
	a, b := newMarker(activity.ActionReset), newMarker(activity.ActionReset)

	assert.Equal(t, activity.ActionReset, a.Action)
	assert.NotEqual(t, a.ID, b.ID)
	assert.False(t, a.Time.IsZero())
}

func TestHeadCheck(t *testing.T) {
	row := func(id uint, hash string) entity.AuditEventHead {
		return entity.AuditEventHead{EventID: id, RowHash: hash, KeyID: "key"}
	}

	restore, reset := newMarker(activity.ActionRestore), newMarker(activity.ActionReset)

	for _, tc := range []struct {
		name   string
		h      headCheck
		ok     bool
		want   Break
		action activity.Action
		next   uint
	}{
		{"Empty", headCheck{fileFound: true}, true, Break{}, "", 1},
		{"NothingWritten", headCheck{state: headValid, fileFound: true}, true, Break{}, "", 1},
		{"Match", headCheck{file: headFile{ID: 7, Hash: "a"}, state: headValid, fileFound: true, head: row(7, "a"), lastID: 7, lastHash: "a"}, true, Break{}, "", 8},
		{"OutdatedFile", headCheck{file: headFile{ID: 5, Hash: "x"}, state: headValid, fileFound: true, head: row(7, "a"), lastID: 7, lastHash: "a"}, true, Break{}, "", 8},
		{"MissingFile", headCheck{fileFound: true, head: row(7, "a"), lastID: 7, lastHash: "a"}, false, Break{Reason: ReasonHead}, activity.ActionBreak, 8},
		{"InvalidFile", headCheck{state: headInvalid, fileFound: true}, false, Break{Reason: ReasonHead}, activity.ActionBreak, 1},
		{"MissingFileAndTail", headCheck{fileFound: true, head: row(9, "b"), lastID: 7, lastHash: "a"}, false, Break{8, 9, ReasonTail}, activity.ActionBreak, 10},
		{"Tail", headCheck{file: headFile{ID: 9}, state: headValid, head: row(7, "a"), lastID: 7, lastHash: "a"}, false, Break{8, 9, ReasonTail}, activity.ActionBreak, 10},
		{"TailOutdatedFile", headCheck{file: headFile{ID: 8}, state: headValid, head: row(9, "b"), lastID: 7, lastHash: "a"}, false, Break{8, 9, ReasonTail}, activity.ActionBreak, 10},
		{"Everything", headCheck{file: headFile{ID: 9}, state: headValid}, false, Break{1, 9, ReasonTail}, activity.ActionBreak, 10},
		{"OtherRow", headCheck{file: headFile{ID: 5, Hash: "x"}, state: headValid, head: row(7, "a"), lastID: 7, lastHash: "a"}, false, Break{5, 5, ReasonTail}, activity.ActionBreak, 8},
		{"HeadRowReset", headCheck{file: headFile{ID: 7, Hash: "a"}, state: headValid, fileFound: true, head: row(3, "c"), lastID: 7, lastHash: "a"}, false, Break{Reason: ReasonHead}, activity.ActionBreak, 8},
		{"HeadRowHash", headCheck{file: headFile{ID: 7, Hash: "a"}, state: headValid, fileFound: true, head: row(7, "c"), lastID: 7, lastHash: "a"}, false, Break{Reason: ReasonHead}, activity.ActionBreak, 8},
		{"HeadRowKey", headCheck{file: headFile{ID: 7, Hash: "a"}, state: headValid, fileFound: true, head: entity.AuditEventHead{EventID: 7, RowHash: "a"}, lastID: 7, lastHash: "a"}, false, Break{Reason: ReasonHead}, activity.ActionBreak, 8},
		{"HeadRowTooHigh", headCheck{file: headFile{ID: 7, Hash: "a"}, state: headValid, fileFound: true, head: row(4294967290, "a"), lastID: 7, lastHash: "a"}, false, Break{Reason: ReasonHead}, activity.ActionBreak, 8},
		{"Restore", headCheck{file: headFile{ID: 9, Marker: restore}, state: headValid, head: row(7, "a"), lastID: 7, lastHash: "a"}, false, Break{8, 9, ReasonTail}, activity.ActionRestore, 10},
		{"RestoreNothingLost", headCheck{file: headFile{ID: 7, Marker: restore}, state: headValid, fileFound: true, head: row(7, "a"), lastID: 7, lastHash: "a"}, true, Break{}, activity.ActionRestore, 8},
		{"Reset", headCheck{file: headFile{ID: 9, Marker: reset}, state: headValid}, false, Break{1, 9, ReasonTail}, activity.ActionReset, 10},
		{"ResetNothingWritten", headCheck{file: headFile{Marker: reset}, state: headValid, fileFound: true}, true, Break{}, activity.ActionReset, 1},
		{"ResetNothingRemoved", headCheck{file: headFile{ID: 7, Marker: reset}, state: headValid, fileFound: true, head: row(7, "a"), lastID: 7, lastHash: "a"}, true, Break{}, "", 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.h.keyID = "key"

			b, ok := tc.h.compare()

			assert.Equal(t, tc.ok, ok)
			assert.Equal(t, tc.want, b)
			assert.Equal(t, tc.next, tc.h.nextID())

			it, recorded := tc.h.item()

			if tc.action == "" {
				assert.Nil(t, it)
				return
			}

			require.NotNil(t, it)
			assert.Equal(t, string(tc.action), it.event.Action)
			assert.Equal(t, tc.action == activity.ActionBreak, recorded != nil)

			if m := tc.h.file.Marker; m != nil {
				assert.Contains(t, string(it.event.Data), `"ids":["`+m.ID+`"]`)
			}
		})
	}
}

func TestHeadCheck_IsKey(t *testing.T) {
	other := entity.AuditEventHead{EventID: 7, KeyID: "other"}

	for _, tc := range []struct {
		name string
		h    headCheck
		want bool
	}{
		{"Empty", headCheck{}, true},
		{"HeadRow", headCheck{head: entity.AuditEventHead{EventID: 7, KeyID: "key"}, lastID: 7, lastKeyID: "other"}, true},
		{"LastEntry", headCheck{head: other, lastID: 7, lastKeyID: "key"}, true},
		{"HeadFile", headCheck{file: headFile{ID: 7}, state: headValid, head: other, lastID: 7, lastKeyID: "other"}, true},
		{"NewHeadFile", headCheck{state: headValid, head: other, lastID: 7, lastKeyID: "other"}, false},
		{"Other", headCheck{state: headInvalid, head: other, lastID: 7, lastKeyID: "other"}, false},
		{"NoHeadRow", headCheck{lastID: 7, lastKeyID: "other"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.h.keyID = "key"
			assert.Equal(t, tc.want, tc.h.isKey())
		})
	}
}
