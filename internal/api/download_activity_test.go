package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/auth/tokens"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/config/customize"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/thumb/crop"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/http/header"
)

// TestDownloadActivity checks what downloads through the API record.
func TestDownloadActivity(t *testing.T) {
	app, router, conf := NewApiTest()
	conf.SetAuthMode(config.AuthModePasswd)
	t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })
	recentDownloads.Reset()
	t.Cleanup(recentDownloads.Reset)

	coarse, previewToken, uncached := tokens.CoarseDownload, conf.Options().PreviewToken, conf.Options().ThumbUncached
	conf.Options().ThumbUncached = true
	tokens.CoarseDownload, conf.Options().PreviewToken = "static-download", "static-preview"
	conf.Propagate()
	tokens.CoarseDownload = "static-download"
	t.Cleanup(func() {
		conf.Options().PreviewToken, conf.Options().ThumbUncached = previewToken, uncached
		conf.Propagate()
		tokens.CoarseDownload = coarse
	})

	admin := AuthenticateAdmin(app, router)

	GetDownload(router)
	GetPhotoDownload(router)
	GetPhotoYaml(router)
	GetThumb(router)
	GetVideo(router)
	DownloadAlbum(router)
	ZipCreate(router)
	ZipDownload(router)

	file := entity.FileFixtures.Get("exampleFileName.jpg")
	data := CreateTestOriginal(t, &file)

	alice := entity.FindUserByName("alice")
	sess := entity.NewSession(conf.SessionMaxAge(), 0).SetUser(alice)
	require.NoError(t, sess.Create())
	t.Cleanup(func() { _ = sess.Delete() })
	token := "?t=" + tokens.SignDownload(sess.ID)
	require.Greater(t, len(token), 10)

	log := activitytest.Start(t)

	// get sends a request, which can have a header, and returns the response.
	get := func(path string, h ...string) *httptest.ResponseRecorder {
		req, _ := http.NewRequest(http.MethodGet, path, nil)

		for i := 0; i+1 < len(h); i += 2 {
			req.Header.Set(h[i], h[i+1])
		}

		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)

		return w
	}

	t.Run("Original", func(t *testing.T) {
		for _, path := range []string{"/api/v1/dl/" + file.FileHash, "/api/v1/photos/" + file.PhotoUID + "/dl"} {
			require.Equal(t, http.StatusOK, get(path+token).Code, path)
			e := log.One(activity.ChannelDownload, activity.ActionOriginal)
			assert.Equal(t, []any{"alice", alice.UserUID, "succeeded", file.FileName, http.StatusOK}, []any{e.UserName, e.OwnerUID, e.Outcome, e.Path, e.Status})
			assert.Equal(t, map[string]any{"root": "/", "size": float64(len(data))}, e.Values)
			assert.Len(t, e.Targets, 2)
			assert.Contains(t, e.Targets, file.PhotoUID)
			assert.Contains(t, e.Targets, file.FileUID)
			assert.NotContains(t, e.JSON(), token[3:])
		}
	})
	t.Run("Ranges", func(t *testing.T) {
		// A download in parts is recorded once, a request that sends nothing not at all.
		for i := range 3 {
			w := get("/api/v1/dl/"+file.FileHash+token, "Range", "bytes="+strconv.Itoa(i*10)+"-"+strconv.Itoa(i*10+9))
			require.Equal(t, http.StatusPartialContent, w.Code)
		}

		e := log.One(activity.ChannelDownload, activity.ActionOriginal)
		assert.Equal(t, []any{http.StatusPartialContent, float64(len(data))}, []any{e.Status, e.Values["size"]}, "the size is that of the file")
		recentDownloads.Reset()
		require.Equal(t, http.StatusPartialContent, get("/api/v1/dl/"+file.FileHash+token, "Range", "bytes=0-0,-1").Code)
		assert.NotContains(t, log.One(activity.ChannelDownload, activity.ActionOriginal).Values, "size")
		require.Equal(t, http.StatusRequestedRangeNotSatisfiable, get("/api/v1/dl/"+file.FileHash+token, "Range", "bytes=99999999-").Code)
		modified := get("/api/v1/dl/" + file.FileHash + token).Header().Get("Last-Modified")
		log.One(activity.ChannelDownload, activity.ActionOriginal)
		require.Equal(t, http.StatusNotModified, get("/api/v1/dl/"+file.FileHash+token, "If-Modified-Since", modified).Code)
		assert.Empty(t, log.Events())
	})
	t.Run("StaticToken", func(t *testing.T) {
		require.Equal(t, http.StatusOK, get("/api/v1/dl/"+file.FileHash+"?t=static-download").Code)
		e := log.One(activity.ChannelDownload, activity.ActionOriginal)
		assert.Equal(t, []string{"", "", "token"}, []string{e.UserUID, e.OwnerUID, e.Source})
		assert.NotContains(t, e.JSON(), "static-download")
	})
	t.Run("Thumbnail", func(t *testing.T) {
		preview := "/api/v1/t/" + file.FileHash + "/" + conf.PreviewToken() + "/tile_500"
		require.Equal(t, http.StatusOK, get(preview).Code)
		assert.Empty(t, log.Events(), "viewing is not downloading")
		require.Equal(t, http.StatusOK, get(preview+"?download=1").Code)
		e := log.One(activity.ChannelDownload, activity.ActionExport)
		assert.Equal(t, "tile_500", e.Values["format"])
		assert.Contains(t, e.Targets, file.FileUID)
		assert.NotContains(t, e.JSON(), conf.PreviewToken())
	})
	t.Run("Yaml", func(t *testing.T) {
		path := "/api/v1/photos/" + file.PhotoUID + "/yaml"
		require.Equal(t, http.StatusOK, AuthenticatedRequest(app, http.MethodGet, path, admin).Code)
		assert.Empty(t, log.Events())
		require.Equal(t, http.StatusOK, AuthenticatedRequest(app, http.MethodGet, path+"?download=1", admin).Code)
		e := log.One(activity.ChannelDownload, activity.ActionExport)
		assert.Equal(t, []any{"admin", "yaml", file.FileName}, []any{e.UserName, e.Values["format"], e.Path})
		assert.Contains(t, e.Targets, file.PhotoUID)
	})
	t.Run("Zip", func(t *testing.T) {
		req := `{"photos": ["` + file.PhotoUID + `"]}`
		w := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/zip", req, sess.AuthToken())
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Empty(t, log.Events(), "nobody has received the archive yet")
		name := gjson.Get(w.Body.String(), "filename").String()
		require.NotNil(t, archives.Get(name))

		w = get("/api/v1/zip/" + name + token)
		require.Equal(t, http.StatusOK, w.Code)
		e := log.One(activity.ChannelDownload, activity.ActionZip)
		assert.Equal(t, []any{"alice", "succeeded", 1.0, []any{"/" + file.FileName}, float64(w.Body.Len())}, []any{e.UserName, e.Outcome, e.Values["count"], e.Values["files"], e.Values["size"]})
		assert.Contains(t, e.Targets, file.PhotoUID)
		assert.Contains(t, e.Targets, file.FileUID)
		assert.NotContains(t, e.JSON(), name, "the name of the archive identifies it")
		assert.Nil(t, archives.Get(name))
	})
	t.Run("Album", func(t *testing.T) {
		const title = "Activity Download Album"

		require.NoError(t, entity.AddPhotoToUserAlbums(file.PhotoUID, []string{title}, "", alice.UserUID))
		album := &entity.Album{}
		require.NoError(t, entity.UnscopedDb().Where("album_title = ?", title).First(album).Error)
		t.Cleanup(func() { _ = album.DeletePermanently() })

		w := get("/api/v1/albums/" + album.AlbumUID + "/dl" + token)
		require.Equal(t, http.StatusOK, w.Code)
		e := log.One(activity.ChannelDownload, activity.ActionZip)
		assert.Equal(t, []any{"succeeded", title, 1.0, float64(w.Body.Len())}, []any{e.Outcome, e.Values["title"], e.Values["count"], e.Values["size"]})
		assert.Contains(t, e.Targets, album.AlbumUID)
		assert.Contains(t, e.Targets, file.PhotoUID)
	})
	t.Run("Denied", func(t *testing.T) {
		setFeatures(t, func(f *customize.FeatureSettings) { f.Download, f.Export = false, false })

		require.Equal(t, http.StatusForbidden, get("/api/v1/dl/"+file.FileHash+token).Code)
		e := log.One(activity.ChannelDownload, activity.ActionOriginal)
		assert.Equal(t, []any{"alice", "denied", http.StatusForbidden, file.FileHash}, []any{e.UserName, e.Outcome, e.Status, e.Values["hash"]})
		require.Equal(t, http.StatusForbidden, get("/api/v1/dl/"+file.FileHash+"?t=invalid").Code)
		assert.Empty(t, log.Events(), "the session is not known")
	})
	t.Run("NotVisible", func(t *testing.T) {
		// A visitor who may not see a file is refused like for one that does not exist, and both are recorded alike.
		visitor, links := visitorSession(t, alice.UserUID)
		visitor.RefID = "sessxbuq1ikv"
		require.NoError(t, visitor.Create())
		t.Cleanup(func() { _ = visitor.Delete() })

		for _, hash := range []string{file.FileHash, "0000000000000000000000000000000000000000"} {
			require.Equal(t, http.StatusNotFound, get("/api/v1/dl/"+hash+"?t="+tokens.SignDownload(visitor.ID)).Code)
			e := log.One(activity.ChannelDownload, activity.ActionOriginal)
			assert.Equal(t, []any{"", alice.UserUID, "share", "denied", http.StatusNotFound, hash}, []any{e.UserUID, e.OwnerUID, e.Source, e.Outcome, e.Status, e.Values["hash"]})
			assert.Len(t, e.Targets, 1, "only the link")
			assert.Contains(t, e.Targets, links[0])
		}
	})
	t.Run("PreviewToken", func(t *testing.T) {
		// The token of an account does not tell which of its sessions has used it, but a session cookie does.
		preview := "/api/v1/t/" + file.FileHash + "/" + SessionPreviewToken(sess) + "/tile_500?download=1"
		require.Equal(t, http.StatusOK, get(preview).Code)
		e := log.One(activity.ChannelDownload, activity.ActionExport)
		assert.Equal(t, []string{"alice", alice.UserUID, "", "token"}, []string{e.UserName, e.OwnerUID, e.SessionRef, e.Source})
		assert.NotContains(t, e.JSON(), SessionPreviewToken(sess))

		for _, h := range [][]string{
			{"Cookie", SessionCookie + "=" + tokens.SignSessionCookie(sess.ID, time.Now().Add(time.Hour).Unix())},
			{header.XAuthToken, sess.AuthToken()},
		} {
			require.Equal(t, http.StatusOK, get(preview, h...).Code)
			e = log.One(activity.ChannelDownload, activity.ActionExport)
			assert.Equal(t, []string{"alice", sess.RefID, "web"}, []string{e.UserName, e.SessionRef, e.Source}, h[0])
		}

		// A session that does not own the token is not named.
		require.Equal(t, http.StatusOK, get("/api/v1/t/"+file.FileHash+"/"+conf.PreviewToken()+"/tile_500?download=1", header.XAuthToken, sess.AuthToken()).Code)
		assert.Empty(t, log.One(activity.ChannelDownload, activity.ActionExport).UserUID)
	})
	t.Run("PreviewTokenVisitor", func(t *testing.T) {
		visitor, links := visitorSession(t, alice.UserUID)
		visitor.RefID = "sessxbuq1ikx"
		require.NoError(t, visitor.Create())
		t.Cleanup(func() { _ = visitor.Delete() })
		require.NotEmpty(t, SessionPreviewToken(visitor))
		require.Equal(t, http.StatusOK, get("/api/v1/t/"+file.FileHash+"/"+SessionPreviewToken(visitor)+"/tile_500?download=1").Code)
		e := log.One(activity.ChannelDownload, activity.ActionExport)
		assert.Equal(t, []string{"", alice.UserUID, "share", visitor.RefID}, []string{e.UserUID, e.OwnerUID, e.Source, e.SessionRef})
		assert.Contains(t, e.Targets, links[0])
	})
	t.Run("Crop", func(t *testing.T) {
		const area = "016014058037"
		cropFile, err := crop.FileName(file.FileHash, area, crop.Sizes[crop.Tile160].Width, crop.Sizes[crop.Tile160].Height, conf.ThumbCachePath())
		require.NoError(t, err)
		require.NoError(t, fs.MkdirAll(filepath.Dir(cropFile)))
		require.NoError(t, os.WriteFile(cropFile, data, fs.ModeFile))
		t.Cleanup(func() { _ = os.Remove(cropFile) })
		path := "/api/v1/t/" + file.FileHash + "-" + area + "/" + SessionPreviewToken(sess) + "/tile_160"
		require.Equal(t, http.StatusOK, get(path).Code)
		assert.Empty(t, log.Events())
		require.Equal(t, http.StatusOK, get(path+"?download=1").Code)
		e := log.One(activity.ChannelDownload, activity.ActionExport)
		assert.Equal(t, []any{"alice", "tile_160"}, []any{e.UserName, e.Values["format"]})
		assert.Contains(t, e.Targets, file.FileUID)
	})
	t.Run("ZipMissingFile", func(t *testing.T) {
		// Only the files that are in the archive are named, and also who created it if someone else has fetched it.
		missing := entity.FileFixtures.Get("Photo09.jpg")
		row := entity.File{}
		require.NoError(t, entity.UnscopedDb().Where("file_uid = ?", missing.FileUID).First(&row).Error)
		t.Cleanup(func() {
			entity.UnscopedDb().Model(&entity.File{}).Where("file_uid = ?", missing.FileUID).UpdateColumn("file_missing", row.FileMissing)
		})

		w := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/zip", `{"photos": ["`+file.PhotoUID+`", "`+missing.PhotoUID+`"]}`, sess.AuthToken())
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		name := gjson.Get(w.Body.String(), "filename").String()
		require.Equal(t, http.StatusOK, get("/api/v1/zip/"+name+"?t=static-download").Code)
		e := log.One(activity.ChannelDownload, activity.ActionZip)
		assert.Equal(t, []any{"", 1.0}, []any{e.UserUID, e.Values["count"]})
		assert.NotContains(t, e.Targets, missing.FileUID)
		creator, _ := e.Values["createdBy"].(map[string]any)
		assert.Equal(t, []any{alice.UserUID, "alice", sess.RefID}, []any{creator["user"], creator["name"], creator["session"]})
	})
	t.Run("AlbumFailed", func(t *testing.T) {
		const title = "Activity Failed Album"

		require.NoError(t, entity.AddPhotoToUserAlbums(file.PhotoUID, []string{title}, "", alice.UserUID))
		album := &entity.Album{}
		require.NoError(t, entity.UnscopedDb().Where("album_title = ?", title).First(album).Error)
		t.Cleanup(func() { _ = album.DeletePermanently() })

		if os.Geteuid() == 0 {
			t.Skip("root can read any file")
		}

		fileName := filepath.Join(conf.OriginalsPath(), file.FileName)
		require.NoError(t, os.Chmod(fileName, 0))
		t.Cleanup(func() { _ = os.Chmod(fileName, fs.ModeFile) })
		get("/api/v1/albums/" + album.AlbumUID + "/dl" + token)
		e := log.One(activity.ChannelDownload, activity.ActionZip)
		assert.Equal(t, []any{"alice", "failed", 1.0}, []any{e.UserName, e.Outcome, e.Values["count"]})
		assert.Contains(t, e.Targets, file.FileUID)
	})
	t.Run("ZipFetchedTwice", func(t *testing.T) {
		// Another request can forget the content while the archive is being sent.
		w := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/zip", `{"photos": ["`+file.PhotoUID+`"]}`, sess.AuthToken())
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		name := gjson.Get(w.Body.String(), "filename").String()
		req, _ := http.NewRequest(http.MethodGet, "/api/v1/zip/"+name+token, nil)
		app.ServeHTTP(&hookedRecorder{ResponseRecorder: httptest.NewRecorder(), hook: func() { archives.Remove(name) }}, req)
		assert.Contains(t, log.One(activity.ChannelDownload, activity.ActionZip).Targets, file.FileUID)
	})
	t.Run("DeniedElsewhere", func(t *testing.T) {
		// denied checks the only entry, which names alice and has the action and value.
		denied := func(action activity.Action, code int, name string, value any) {
			t.Helper()
			e := log.One(activity.ChannelDownload, action)
			assert.Equal(t, []any{"alice", "denied", code, value}, []any{e.UserName, e.Outcome, e.Status, e.Values[name]})
		}

		require.Equal(t, http.StatusNotFound, get("/api/v1/albums/as6sg6bxpogaaxxx/dl"+token).Code)
		denied(activity.ActionZip, http.StatusNotFound, "album", "as6sg6bxpogaaxxx")

		setFeatures(t, func(f *customize.FeatureSettings) { f.Download, f.Export = false, false })
		require.Equal(t, http.StatusForbidden, get("/api/v1/photos/"+file.PhotoUID+"/dl"+token).Code)
		denied(activity.ActionOriginal, http.StatusForbidden, "picture", file.PhotoUID)
		require.Equal(t, http.StatusForbidden, get("/api/v1/albums/as6sg6bxpogaaba8/dl"+token).Code)
		denied(activity.ActionZip, http.StatusForbidden, "album", "as6sg6bxpogaaba8")
		require.Equal(t, http.StatusForbidden, get("/api/v1/videos/"+file.FileHash+"/"+SessionPreviewToken(sess)+"/avc?download=1").Code)
		denied(activity.ActionExport, http.StatusForbidden, "hash", file.FileHash)
		require.Equal(t, http.StatusForbidden, AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/zip", `{}`, sess.AuthToken()).Code)
		denied(activity.ActionZip, http.StatusForbidden, "", nil)
	})
	t.Run("DeniedRole", func(t *testing.T) {
		installGrant(t, acl.ResourcePhotos, acl.RoleAdmin, acl.Grant{acl.ActionView: true})
		require.Equal(t, http.StatusForbidden, AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/zip", `{}`, sess.AuthToken()).Code)
		assert.Equal(t, "alice", log.One(activity.ChannelDownload, activity.ActionZip).UserName)

		// The request is authorized by its header, so a token in the URL does not tell who has sent it.
		other := entity.NewSession(conf.SessionMaxAge(), 0).SetUser(entity.FindUserByName("bob"))
		require.NoError(t, other.Create())
		t.Cleanup(func() { _ = other.Delete() })
		require.Equal(t, http.StatusForbidden, AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/zip?t="+tokens.SignDownload(other.ID), `{}`, sess.AuthToken()).Code)
		assert.Equal(t, "alice", log.One(activity.ChannelDownload, activity.ActionZip).UserName)
		require.Equal(t, http.StatusUnauthorized, AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/zip", `{}`, "").Code)
		assert.Empty(t, log.Events())
	})
	t.Run("NotExportable", func(t *testing.T) {
		// The visitor may see the picture, which is in the shared album.
		visitor := entity.SessionFixtures.Get("visitor")
		path := "/api/v1/dl/" + file.FileHash + "?t=" + tokens.SignDownload(visitor.ID)
		require.Equal(t, http.StatusOK, get(path).Code)
		log.One(activity.ChannelDownload, activity.ActionOriginal)
		require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("file_uid = ?", file.FileUID).UpdateColumn("file_type", "yml").Error)
		t.Cleanup(func() {
			entity.UnscopedDb().Model(&entity.File{}).Where("file_uid = ?", file.FileUID).UpdateColumn("file_type", file.FileType)
		})
		require.Equal(t, http.StatusNotFound, get(path).Code)
		assert.Equal(t, "denied", log.One(activity.ChannelDownload, activity.ActionOriginal).Outcome)
	})
}

// TestDownloadFormat checks that only a converted copy has a format.
func TestDownloadFormat(t *testing.T) {
	f := &entity.File{FileRoot: entity.RootOriginals, FileName: "2026/clip.mp4"}
	assert.Empty(t, downloadFormat(f, photoprism.FileName(f.FileRoot, f.FileName), "avc"))
	assert.Equal(t, "avc", downloadFormat(f, "/cache/clip.mp4", "avc"))
	assert.Equal(t, "avc", downloadFormat(nil, "/cache/clip.mp4", "avc"))
}

// TestDownloadSize checks that the size is that of the file if only a part of it is sent.
func TestDownloadSize(t *testing.T) {
	// check compares the size, which is negative if it is not known.
	check := func(c *gin.Context, expected int64) {
		t.Helper()

		size, ok := downloadSize(c)
		assert.Equal(t, expected >= 0, ok)

		if ok {
			assert.Equal(t, expected, size)
		}
	}

	check(downloadTestContext(http.StatusOK, 10, 4), 10)
	c := downloadTestContext(http.StatusPartialContent, 1, 1)
	check(c, -1)
	c.Header(header.ContentRange, "bytes 0-0/1234")
	check(c, 1234)
	c.Header(header.ContentRange, "bytes 0-0/*")
	check(c, -1)
	c, _ = gin.CreateTestContext(httptest.NewRecorder())
	check(c, 0)
}

// TestRecordAlbumDownload checks the outcome of an album that was not sent completely.
func TestRecordAlbumDownload(t *testing.T) {
	log := activitytest.Start(t)
	content := &archiveContent{}
	content.Add(&entity.File{PhotoUID: "psfirst", FileUID: "fsfirst", FileRoot: "/", FileName: "first.jpg"})

	for _, failed := range []bool{false, true} {
		c := downloadTestContext(http.StatusOK, 0, 10)
		recordAlbumDownload(c, nil, entity.Album{}, content, failed)
		assert.Equal(t, map[bool]string{false: "succeeded", true: "failed"}[failed], log.One(activity.ChannelDownload, activity.ActionZip).Outcome)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		c.Request = c.Request.WithContext(ctx)
		recordAlbumDownload(c, nil, entity.Album{}, content, failed)
		e := log.One(activity.ChannelDownload, activity.ActionZip)
		assert.Equal(t, "canceled", e.Outcome)
		assert.Contains(t, e.Targets, "fsfirst")
	}
}

// TestArchiveContent_CreatedBy checks that the creator is named only if someone else has fetched the archive.
func TestArchiveContent_CreatedBy(t *testing.T) {
	alice := activity.Actor{UserUID: "uqxetse3cy5eo9z2", SessionRef: "sess1", Source: activity.SourceWeb}
	visitor := activity.Actor{SessionRef: "sess2", Source: activity.SourceShare}
	assert.Nil(t, (&archiveContent{}).createdBy(visitor))
	assert.Nil(t, (&archiveContent{creator: alice}).createdBy(activity.Actor{UserUID: alice.UserUID, SessionRef: "sess3"}))
	assert.Nil(t, (&archiveContent{creator: visitor}).createdBy(visitor))
	assert.Equal(t, alice.UserUID, (&archiveContent{creator: alice}).createdBy(visitor)["user"])
	assert.Equal(t, "sess2", (&archiveContent{creator: visitor}).createdBy(alice)["session"])
	assert.NotNil(t, (&archiveContent{creator: visitor}).createdBy(activity.Actor{Source: activity.SourceToken}))

	// The content is kept until the archive is fetched, so it does not hold request headers.
	alice.UserAgent, alice.ForwardedFor, alice.Endpoint = "agent", "192.0.2.1", "POST /api/v1/zip"
	content := newArchiveContent(alice)
	assert.Equal(t, activity.Actor{UserUID: alice.UserUID, SessionRef: "sess1", Source: activity.SourceWeb}, content.creator)
	assert.Equal(t, alice.UserUID, content.createdBy(visitor)["user"])
}

// hookedRecorder calls the hook when the response is written.
type hookedRecorder struct {
	*httptest.ResponseRecorder
	hook func()
}

// Write calls the hook before it writes the data.
func (r *hookedRecorder) Write(p []byte) (int, error) {
	r.hook()
	return r.ResponseRecorder.Write(p)
}

// TestExportSession checks whom a preview token names in the record of an export.
func TestExportSession(t *testing.T) {
	_, _, conf := NewApiTest()

	// request returns the context of a request with the preview token.
	request := func(token string) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/t/hash/"+token+"/tile_500", nil)
		c.Params = gin.Params{{Key: "token", Value: token}}

		return c
	}

	t.Run("Off", func(t *testing.T) {
		assert.Nil(t, exportSession(request("public")))
		assert.Same(t, get.Session().Public(), previewTokenSession(request("public")))
		assert.Nil(t, refusedSession(request("public")))
		assert.Nil(t, refusedDownloadSession(request("public")))
	})

	activitytest.Start(t)

	t.Run("Public", func(t *testing.T) {
		assert.Same(t, get.Session().Public(), exportSession(request("public")))
		assert.Same(t, get.Session().Public(), refusedDownloadSession(request("public")))
	})

	conf.SetAuthMode(config.AuthModePasswd)
	t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })

	t.Run("SignedToken", func(t *testing.T) {
		client := clientCredentialSession(t, conf, acl.RoleClient.String(), "photos", nil)
		require.True(t, client.SignedPreview())

		if sess := exportSession(request(tokens.PreviewToken(client.ID, client.ExpiresAt()))); assert.NotNil(t, sess) {
			assert.Equal(t, client.ID, sess.ID)
		}
	})
	t.Run("SharedVisitorToken", func(t *testing.T) {
		// If several visitors had the same token, it would not tell which share link was used.
		first, _ := visitorSession(t)
		second, _ := visitorSession(t)
		require.NoError(t, first.Create())
		t.Cleanup(func() { _ = first.Delete() })
		require.NotNil(t, exportSession(request(first.PreviewToken)))
		second.RefID = "sessxbuq1iky"
		require.NoError(t, second.SetPreviewToken(first.PreviewToken).Create())
		t.Cleanup(func() { _ = second.Delete() })
		require.Len(t, entity.PreviewToken.Keys(first.PreviewToken), 2)
		assert.Nil(t, exportSession(request(first.PreviewToken)))
	})
	t.Run("Unknown", func(t *testing.T) {
		assert.Nil(t, exportSession(request("unknown")))
		assert.Nil(t, exportSession(request("")))
	})
}

// TestDownloadActivity_Off checks that a download causes no more session queries while recording is off.
func TestDownloadActivity_Off(t *testing.T) {
	require.False(t, activity.Enabled())
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/t/hash/token/tile_500?t=1.2.3", nil)
	c.Request.Header.Set(header.XAuthToken, "invalid")
	queries := countSessionQueries(t)
	f := entity.FileFixtures.Pointer("exampleFileName.jpg")
	recordFileDownload(c, exportSession(c), f, "")
	recordDownloadDenied(c, refusedSession(c), activity.ActionZip, nil)
	recordDownloadDenied(c, refusedDownloadSession(c), activity.ActionZip, nil)
	recordAlbumDownload(c, nil, entity.Album{}, &archiveContent{}, false)
	recordArchiveDownload(c, nil, nil, "a.zip", 1, nil)
	assert.Zero(t, queries.Load())
}

// downloadTestContext returns the context of a request whose response has the status and size.
func downloadTestContext(code int, length, sent int) *gin.Context {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	c.Header(header.ContentLength, strconv.Itoa(length))
	c.Status(code)
	_, _ = c.Writer.Write(make([]byte, sent))

	return c
}

func TestRecordDownload(t *testing.T) {
	recentDownloads.Reset()
	t.Cleanup(recentDownloads.Reset)

	entry := activity.Entry{Channel: activity.ChannelDownload, Action: activity.ActionOriginal}
	entry.SessionRef = "sessxbuq1iks"

	t.Run("Off", func(t *testing.T) {
		RecordDownload(downloadTestContext(http.StatusPartialContent, 10, 10), entry, "a")
		assert.True(t, recentDownloads.First("sessxbuq1iks|a"), "nothing was remembered")
		recentDownloads.Reset()
	})

	log := activitytest.Start(t)

	t.Run("Canceled", func(t *testing.T) {
		canceled := entry
		canceled.Data = map[string]any{}
		RecordDownload(downloadTestContext(http.StatusOK, 10, 4), canceled, "a")
		e := log.One(activity.ChannelDownload, activity.ActionOriginal)
		assert.Equal(t, []any{"canceled", 4.0}, []any{e.Outcome, e.Values["sent"]})

		// The client can leave right after it has received everything.
		c := downloadTestContext(http.StatusOK, 10, 10)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		c.Request = c.Request.WithContext(ctx)
		RecordDownload(c, entry, "a")
		assert.Equal(t, "succeeded", log.One(activity.ChannelDownload, activity.ActionOriginal).Outcome)
	})
	t.Run("Partial", func(t *testing.T) {
		RecordDownload(downloadTestContext(http.StatusPartialContent, 10, 10), entry, "a")
		RecordDownload(downloadTestContext(http.StatusPartialContent, 10, 10), entry, "a")
		RecordDownload(downloadTestContext(http.StatusPartialContent, 10, 10), entry, "b")

		other := entry
		other.SessionRef, other.UserUID, other.ClientIP = "", "uqxetse3cy5eo9z2", "192.0.2.1"
		RecordDownload(downloadTestContext(http.StatusPartialContent, 10, 10), other, "a")
		other.ClientIP = "192.0.2.2"
		RecordDownload(downloadTestContext(http.StatusPartialContent, 10, 10), other, "a")
		assert.Len(t, log.Events(), 4)
	})
	t.Run("NoDownload", func(t *testing.T) {
		for _, code := range []int{http.StatusNotModified, http.StatusNotFound, http.StatusRequestedRangeNotSatisfiable} {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Status(code)
			RecordDownload(c, entry, "c")
		}

		assert.Empty(t, log.Events())
	})
}

// TestRecordDownloadOnce checks that a file is recorded once, with its size, if the client has received anything of it.
func TestRecordDownloadOnce(t *testing.T) {
	recentDownloads.Reset()
	t.Cleanup(recentDownloads.Reset)

	calls := 0
	entry := activity.Entry{Channel: activity.ChannelWebDAV, Action: activity.ActionDownload}
	record := func(c *gin.Context) {
		RecordDownloadOnce(c, entry, "a", 20, func(e *activity.Entry) { calls++; e.Path = "a.txt" })
	}

	record(downloadTestContext(http.StatusOK, 10, 10))
	assert.Zero(t, calls, "recording is off")

	log := activitytest.Start(t)
	record(downloadTestContext(http.StatusNotFound, 10, 10))

	// unsent returns a response without any content.
	unsent := func(code int) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		c.Status(code)

		return c
	}

	record(unsent(http.StatusOK))
	canceled := log.One(activity.ChannelWebDAV, activity.ActionDownload)
	assert.Equal(t, []any{"canceled", 20.0, 0.0}, []any{canceled.Outcome, canceled.Values["size"], canceled.Values["sent"]})
	record(unsent(http.StatusPartialContent))
	assert.Empty(t, log.Events(), "again nothing was sent")

	record(downloadTestContext(http.StatusOK, 20, 4))
	e := log.One(activity.ChannelWebDAV, activity.ActionDownload)
	assert.Equal(t, []any{"succeeded", "a.txt", map[string]any{"size": 20.0}}, []any{e.Outcome, e.Path, e.Values})
	record(downloadTestContext(http.StatusPartialContent, 10, 10))
	record(downloadTestContext(http.StatusOK, 20, 20))
	recentDownloads.Forget(downloadKey(entry, "a|canceled"))
	record(unsent(http.StatusOK))
	assert.Empty(t, log.Events(), "the file was recorded before")
	assert.Equal(t, 2, calls)

	// A write can fail after a part was sent, and an encoder can keep the whole file back until the response ends.
	for _, code := range []int{http.StatusOK, http.StatusPartialContent} {
		recentDownloads.Reset()
		stopped, _ := gin.CreateTestContext(failingWriter{httptest.NewRecorder()})
		stopped.Status(code)
		_, err := stopped.Writer.Write([]byte("x"))
		require.Error(t, err)
		stopped.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		record(stopped)
		assert.Equal(t, "succeeded", log.One(activity.ChannelWebDAV, activity.ActionDownload).Outcome, code)
	}

	recentDownloads.Reset()
	encoded := unsent(http.StatusOK)
	encoded.Header(header.ContentEncoding, "zstd")
	record(encoded)
	assert.Equal(t, "succeeded", log.One(activity.ChannelWebDAV, activity.ActionDownload).Outcome)
	RecordDownloadOnce(unsent(http.StatusOK), entry, "empty", 0, func(*activity.Entry) {})
	assert.Equal(t, "succeeded", log.One(activity.ChannelWebDAV, activity.ActionDownload).Outcome, "an empty file has no content")
}

func TestArchiveContents(t *testing.T) {
	contents := &archiveContents{items: make(map[string]*archiveContent)}
	contents.Set("off", &archiveContent{})
	assert.Nil(t, contents.Get("off"), "recording is off")
	activitytest.Start(t)

	for i := range maxArchives + 5 {
		contents.Set(strconv.Itoa(i), &archiveContent{targets: make([]activity.Target, 2)})
	}

	assert.Len(t, contents.items, maxArchives)
	assert.Len(t, contents.order, maxArchives)
	assert.Equal(t, 2*maxArchives, contents.targets)
	assert.Nil(t, contents.Get("0"))
	assert.NotNil(t, contents.Get("5"))

	// The targets of the oldest are forgotten if there are too many, but not what is being recorded.
	held := contents.Get("5")
	contents.Set("large", &archiveContent{targets: make([]activity.Target, maxArchiveTargets+1)})
	assert.Equal(t, maxArchiveTargets+1, contents.targets)
	assert.Len(t, contents.Get("large").targets, maxArchiveTargets+1)
	assert.True(t, contents.Get("7").omitted)
	assert.Empty(t, contents.Get("7").targets)
	assert.Len(t, held.targets, 2)
	assert.Len(t, contents.order, maxArchives)

	for _, name := range append([]string{"large"}, contents.order...) {
		contents.Remove(name)
	}

	assert.Zero(t, contents.targets)
	assert.Empty(t, contents.items)
}

func TestArchiveContent_Add(t *testing.T) {
	activitytest.Start(t)
	content := &archiveContent{}

	for i := range 1000 {
		content.Add(&entity.File{PhotoUID: "p", FileUID: strconv.Itoa(i), FileRoot: "/", FileName: "2026/picture-" + strconv.Itoa(i) + ".jpg"})
	}

	assert.Equal(t, 1000, content.count)
	assert.Len(t, content.targets, 2000)

	data := make(map[string]any)
	content.files.AddTo(data)
	names := activity.NewEvent(activity.Entry{Data: data}).Data
	assert.True(t, strings.HasPrefix(names, `{"files":["/2026/picture-0.jpg",`), names)
	assert.Equal(t, 1000, strings.Count(names, ".jpg")+content.files.Omitted(), "names that do not fit are counted")
}

func TestRecordArchiveDownload(t *testing.T) {
	log := activitytest.Start(t)
	recentDownloads.Reset()
	t.Cleanup(recentDownloads.Reset)

	// The archive was created before a restart.
	recordArchiveDownload(downloadTestContext(http.StatusOK, 10, 10), nil, nil, "photoprism-download-20261228-120000-secret12.zip", 10, nil)
	e := log.One(activity.ChannelDownload, activity.ActionZip)
	assert.Equal(t, "succeeded", e.Outcome)
	assert.NotContains(t, e.JSON(), "secret12")
	assert.NotContains(t, e.Values, "count")

	recordArchiveDownload(downloadTestContext(http.StatusOK, 10, 10), nil, nil, "a-b.zip", 10, errors.New("broken pipe"))
	assert.Equal(t, "canceled", log.One(activity.ChannelDownload, activity.ActionZip).Outcome)

	for range 2 {
		recordArchiveDownload(downloadTestContext(http.StatusPartialContent, 10, 10), nil, nil, "a-b.zip", 10, nil)
	}

	log.One(activity.ChannelDownload, activity.ActionZip)
}
