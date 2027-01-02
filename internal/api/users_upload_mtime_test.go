package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/pkg/http/header"
)

func TestParseUploadMtime(t *testing.T) {
	want := time.Date(2011, 5, 1, 12, 0, 0, 0, time.UTC)
	now := time.Now().UTC()

	t.Run("Success", func(t *testing.T) {
		cases := []struct {
			name  string
			value string
			want  time.Time
		}{
			{name: "UnixSeconds", value: "1304251200", want: want},
			{name: "RFC3339", value: "2011-05-01T12:00:00Z", want: want},
			{name: "ISOFractional", value: "2011-05-01T12:00:00.000Z", want: want},
			{name: "WithOffset", value: "2011-05-01T20:00:00+08:00", want: want},
			{name: "Whitespace", value: "  2011-05-01T12:00:00Z  ", want: want},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got, err := parseUploadMtime(tc.value)
				require.NoError(t, err)
				assert.Equal(t, tc.want.Unix(), got.Unix())
				assert.Equal(t, time.UTC, got.Location())
			})
		}
	})
	t.Run("Invalid", func(t *testing.T) {
		cases := []struct {
			name  string
			value string
		}{
			{name: "Empty", value: ""},
			{name: "Blank", value: "   "},
			{name: "NonNumeric", value: "not-a-date"},
			{name: "DateOnly", value: "2011-05-01"},
			{name: "ZeroUnix", value: "0"},
			{name: "NegativeUnix", value: "-1"},
			{name: "BeforeEpoch", value: "1969-12-31T23:59:59Z"},
			{name: "UnixFuture", value: fmt.Sprintf("%d", time.Now().Add(time.Hour).Unix())},
			{name: "ISOFuture", value: now.Add(time.Hour).Format(time.RFC3339)},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, err := parseUploadMtime(tc.value)
				require.Error(t, err)
			})
		}
	})
}

func TestSetUploadFileMtime(t *testing.T) {
	mtime := time.Date(2011, 5, 1, 12, 0, 0, 0, time.UTC)

	t.Run("Success", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "photo.jpg")
		require.NoError(t, os.WriteFile(fileName, []byte("x"), 0o600))

		require.NoError(t, setUploadFileMtime(fileName, mtime))

		info, err := os.Stat(fileName)
		require.NoError(t, err)
		assert.Equal(t, mtime.Unix(), info.ModTime().Unix())
	})
	t.Run("InvalidFileName", func(t *testing.T) {
		assert.Error(t, setUploadFileMtime("", mtime))
	})
	t.Run("InvalidTime", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "photo.jpg")
		require.NoError(t, os.WriteFile(fileName, []byte("x"), 0o600))
		assert.Error(t, setUploadFileMtime(fileName, time.Time{}))
	})
	t.Run("MissingFile", func(t *testing.T) {
		assert.Error(t, setUploadFileMtime(filepath.Join(t.TempDir(), "missing.jpg"), mtime))
	})
}

func TestUploadUserFiles_Multipart_LastModified(t *testing.T) {
	jpg := NewTestJpeg(t, 300, 200)
	want := time.Date(2011, 5, 1, 12, 0, 0, 0, time.UTC)

	cases := []struct {
		name      string
		token     string
		value     string
		wantMtime time.Time
	}{
		{name: "RFC3339", token: "mtimeiso", value: "2011-05-01T12:00:00Z", wantMtime: want},
		{name: "ISOFractional", token: "mtimefrac", value: "2011-05-01T12:00:00.000Z", wantMtime: want},
		{name: "UnixSeconds", token: "mtimeunix", value: "1304251200", wantMtime: want},
		{name: "InvalidIgnored", token: "mtimebad", value: "not-a-date"},
		{name: "FutureIgnored", token: "mtimefut", value: time.Now().Add(time.Hour).UTC().Format(time.RFC3339)},
		{name: "NoHeader", token: "mtimenone", value: ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			flag := mutex.UserUploads.Load()
			t.Cleanup(func() { mutex.UserUploads.Store(flag) })

			app, router, conf := NewApiTest()
			origNSFW := conf.Options().UploadNSFW
			conf.Options().UploadNSFW = true
			t.Cleanup(func() { conf.Options().UploadNSFW = origNSFW })

			UploadUserFiles(router)
			token := AuthenticateAdmin(app, router)

			adminUid := entity.Admin.UserUID
			uploadBase := filepath.Join(conf.UserStoragePath(adminUid), "upload")
			t.Cleanup(func() { removeUploadDirsForToken(t, uploadBase, tc.token) })

			body, ctype, err := buildMultipart(map[string][]byte{"mtime.jpg": jpg})
			require.NoError(t, err)

			req := httptest.NewRequest(http.MethodPost, "/api/v1/users/"+adminUid+"/upload/"+tc.token, body)
			req.Header.Set("Content-Type", ctype)
			if tc.value != "" {
				req.Header.Set(header.XLastModified, tc.value)
			}
			header.SetAuthorization(req, token)

			w := httptest.NewRecorder()
			app.ServeHTTP(w, req)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())

			files := findUploadedFilesForToken(t, uploadBase, tc.token)
			require.NotEmpty(t, files)

			var uploaded string

			for _, f := range files {
				if filepath.Base(f) == "mtime.jpg" {
					uploaded = f
					break
				}
			}

			require.NotEmpty(t, uploaded, "uploaded JPEG not found")

			info, statErr := os.Stat(uploaded)
			require.NoError(t, statErr)

			if tc.wantMtime.IsZero() {
				assert.WithinDuration(t, time.Now(), info.ModTime(), time.Minute)
				assert.NotEqual(t, want.Unix(), info.ModTime().Unix())
			} else {
				assert.Equal(t, tc.wantMtime.Unix(), info.ModTime().Unix())
			}
		})
	}
}
