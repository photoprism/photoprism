package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
)

// TestLinkActivity checks what changes to share links record.
func TestLinkActivity(t *testing.T) {
	const albumUID = "as6sg6bxpogaaba7"

	app, router, conf := NewApiTest()
	conf.SetAuthMode(config.AuthModePasswd)
	t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })
	CreateAlbumLink(router)
	UpdateAlbumLink(router)
	DeleteAlbumLink(router)
	token := AuthenticateAdmin(app, router)
	album := entity.FindAlbum(entity.Album{AlbumUID: albumUID})
	require.NotNil(t, album)
	log := activitytest.Start(t)
	path := "/api/v1/albums/" + albumUID + "/links"

	r := AuthenticatedRequestWithBody(app, http.MethodPost, path, `{"Slug": "summer", "Expires": 3600}`, token)
	require.Equal(t, http.StatusOK, r.Code)

	var link entity.Link
	require.NoError(t, json.Unmarshal(r.Body.Bytes(), &link))
	t.Cleanup(func() { entity.UnscopedDb().Delete(&entity.Link{}, "link_uid = ?", link.LinkUID) })

	e := log.One(activity.ChannelLink, activity.ActionCreate)
	assert.Equal(t, []string{"admin", entity.Admin.UserUID, "succeeded"}, []string{e.UserName, e.OwnerUID, e.Outcome})
	assert.Equal(t, map[string]any{"slug": link.ShareSlug, "title": album.AlbumTitle}, e.Values)
	assert.Contains(t, e.Targets, albumUID)
	assert.Equal(t, map[string]any{"old": 0.0, "new": 3600.0}, e.Targets[link.LinkUID]["Expires"])
	assert.NotContains(t, e.JSON(), link.LinkToken)

	r = AuthenticatedRequestWithBody(app, http.MethodPut, path+"/"+link.LinkUID, `{"Slug": "summer", "Expires": 3600}`, token)
	require.Equal(t, http.StatusOK, r.Code)
	assert.Empty(t, log.Events(), "nothing changed")

	r = AuthenticatedRequestWithBody(app, http.MethodPut, path+"/"+link.LinkUID, `{"Slug": "summer", "Expires": 60, "Token": "newtoken123"}`, token)
	require.Equal(t, http.StatusOK, r.Code)
	e = log.One(activity.ChannelLink, activity.ActionUpdate)
	assert.Equal(t, map[string]any{"Expires": map[string]any{"old": 3600.0, "new": 60.0}, "Token": map[string]any{"changed": true}}, e.Targets[link.LinkUID])
	assert.NotContains(t, e.JSON(), "newtoken123")
	assert.NotContains(t, e.JSON(), link.LinkToken)

	r = AuthenticatedRequest(app, http.MethodDelete, path+"/"+link.LinkUID, token)
	require.Equal(t, http.StatusOK, r.Code)
	e = log.One(activity.ChannelLink, activity.ActionDelete)
	assert.Equal(t, album.AlbumTitle, e.Values["title"])
	assert.Empty(t, e.Targets[link.LinkUID])
	assert.Contains(t, e.Targets, link.LinkUID)
	assert.NotContains(t, e.JSON(), "newtoken123")
}
