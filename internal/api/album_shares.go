package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// canManageAlbumShares reports whether the session may manage direct user shares for the album.
func canManageAlbumShares(s *entity.Session, album entity.Album) bool {
	if s == nil {
		return false
	}

	return (album.CreatedBy != "" && album.CreatedBy == s.UserUID) ||
		s.GrantsAny(acl.ResourceAlbums, acl.Permissions{acl.AccessAll, acl.AccessLibrary})
}

// CreateAlbumShare grants a registered user direct access to an album and returns the share as JSON.
//
//	@Summary	grants a registered user direct access to an album and returns the share as JSON
//	@Id			CreateAlbumShare
//	@Tags		Albums
//	@Accept		json
//	@Produce	json
//	@Success	200							{object}	entity.UserShare
//	@Failure	400,401,403,404,409,413,429	{object}	i18n.Response
//	@Param		uid							path		string	true	"album uid"
//	@Param		share						body		form.Share	true	"share settings: UserUID, optional Perm (view only), optional ExpiresAt"
//	@Router		/api/v1/albums/{uid}/shares [post]
func CreateAlbumShare(router *gin.RouterGroup) {
	router.POST("/albums/:uid/shares", func(c *gin.Context) {
		s := Auth(c, acl.ResourceAlbums, acl.ActionShare)

		if s.Abort(c) {
			return
		}

		if s2 := Auth(c, acl.ResourceShares, acl.ActionCreate); s2.Abort(c) {
			return
		}

		if featureShare.Disabled(c, s) {
			return
		}

		album, err := query.AlbumByUID(clean.UID(c.Param("uid")))

		if err != nil {
			AbortAlbumNotFound(c)
			return
		}

		if !canManageAlbumShares(s, album) {
			event.AuditWarn([]string{ClientIP(c), "session %s", "album %s", "share", status.Denied}, s.RefID, clean.Log(album.AlbumUID))
			AbortForbidden(c)
			return
		}

		var frm form.Share

		LimitRequestBodyBytes(c, MaxMutationRequestBytes)

		if err := c.BindJSON(&frm); err != nil {
			if IsRequestBodyTooLarge(err) {
				AbortRequestTooLarge(c, i18n.ErrBadRequest)
				return
			}

			AbortBadRequest(c, err)
			return
		}

		if frm.Perm != nil && *frm.Perm != entity.PermView {
			event.AuditWarn([]string{ClientIP(c), "session %s", "album %s", "invalid share perm", status.Denied}, s.RefID, clean.Log(album.AlbumUID))
			AbortBadRequest(c)
			return
		}

		var recipient *entity.User
		if userUID := clean.UID(frm.UserUID); userUID != "" {
			recipient = entity.FindUserByUID(userUID)
		}

		if recipient == nil {
			AbortEntityNotFound(c)
			return
		}

		if !recipient.IsRegistered() || recipient.IsSystemOrInvalid() || recipient.IsDeleted() || recipient.AclRole() == acl.RoleNone {
			event.AuditWarn([]string{ClientIP(c), "session %s", "user %s", "ineligible share recipient", status.Denied}, s.RefID, clean.Log(recipient.UserUID))
			AbortBadRequest(c)
			return
		}

		if existing := entity.FindUserShare(entity.UserShare{UserUID: recipient.UserUID, ShareUID: album.AlbumUID}); existing != nil && existing.LinkUID != "" {
			event.AuditWarn([]string{ClientIP(c), "session %s", "share %s", "direct share over link share", status.Denied}, s.RefID, clean.Log(existing.RefID))
			Abort(c, http.StatusConflict, i18n.ErrSaveFailed)
			return
		}

		share := entity.NewUserShare(recipient.UserUID, album.AlbumUID, entity.PermView, frm.ExpiresAt)

		if err := share.Save(); err != nil {
			Abort(c, http.StatusConflict, i18n.ErrSaveFailed)
			return
		}

		event.AuditInfo([]string{ClientIP(c), "session %s", "share %s", "created", status.Succeeded}, s.RefID, clean.Log(share.RefID))

		entity.FlushUserSessionCache(recipient.UserUID)

		UpdateClientConfig()

		PublishAlbumEvent(StatusUpdated, album.AlbumUID)

		c.JSON(http.StatusOK, share)
	})
}

// GetAlbumShares returns all direct user shares for the given album UID as JSON.
//
//	@Summary	returns all direct user shares for the given album UID as JSON
//	@Id			GetAlbumShares
//	@Tags		Albums
//	@Produce	json
//	@Success	200				{array}		entity.UserShare
//	@Failure	401,403,404,429	{object}	i18n.Response
//	@Param		uid				path		string	true	"album uid"
//	@Router		/api/v1/albums/{uid}/shares [get]
func GetAlbumShares(router *gin.RouterGroup) {
	router.GET("/albums/:uid/shares", func(c *gin.Context) {
		s := AuthAccess(c, acl.ResourceAlbums, acl.ActionView, acl.Permissions{acl.ActionShare})

		if s.Abort(c) {
			return
		}

		album, err := query.AlbumByUID(clean.UID(c.Param("uid")))

		if err != nil {
			AbortAlbumNotFound(c)
			return
		}

		if !canManageAlbumShares(s, album) {
			event.AuditWarn([]string{ClientIP(c), "session %s", "album %s", "list shares", status.Denied}, s.RefID, clean.Log(album.AlbumUID))
			AbortForbidden(c)
			return
		}

		shares := entity.UserShares{}

		if err := entity.UnscopedDb().
			Where("share_uid = ? AND (link_uid IS NULL OR link_uid = '')", album.AlbumUID).
			Order("user_uid").
			Find(&shares).Error; err != nil {
			AbortUnexpectedError(c)
			return
		}

		c.JSON(http.StatusOK, shares)
	})
}

// DeleteAlbumShare deletes a direct user share for an album and returns it as JSON.
//
//	@Summary	deletes a direct user share for an album and returns it as JSON
//	@Id			DeleteAlbumShare
//	@Tags		Albums
//	@Accept		json
//	@Produce	json
//	@Success	200						{object}	entity.UserShare
//	@Failure	400,401,403,404,409,429	{object}	i18n.Response
//	@Param		uid						path		string	true	"album uid"
//	@Param		useruid					path		string	true	"user uid"
//	@Router		/api/v1/albums/{uid}/shares/{useruid} [delete]
func DeleteAlbumShare(router *gin.RouterGroup) {
	router.DELETE("/albums/:uid/shares/:useruid", func(c *gin.Context) {
		s := Auth(c, acl.ResourceAlbums, acl.ActionShare)

		if s.Abort(c) {
			return
		}

		if s2 := Auth(c, acl.ResourceShares, acl.ActionDelete); s2.Abort(c) {
			return
		}

		if featureShare.Disabled(c, s) {
			return
		}

		album, err := query.AlbumByUID(clean.UID(c.Param("uid")))

		if err != nil {
			AbortAlbumNotFound(c)
			return
		}

		if !canManageAlbumShares(s, album) {
			event.AuditWarn([]string{ClientIP(c), "session %s", "album %s", "delete share", status.Denied}, s.RefID, clean.Log(album.AlbumUID))
			AbortForbidden(c)
			return
		}

		existing := entity.FindUserShare(entity.UserShare{UserUID: clean.UID(c.Param("useruid")), ShareUID: album.AlbumUID})

		if existing == nil {
			event.AuditWarn([]string{ClientIP(c), "session %s", "share %s", "delete", status.NotFound}, s.RefID, clean.Log(c.Param("useruid")))
			AbortEntityNotFound(c)
			return
		}

		if existing.LinkUID != "" {
			event.AuditWarn([]string{ClientIP(c), "session %s", "share %s", "delete link share", status.Denied}, s.RefID, clean.Log(existing.RefID))
			AbortBadRequest(c)
			return
		}

		if err := entity.UnscopedDb().Delete(existing).Error; err != nil {
			Abort(c, http.StatusConflict, i18n.ErrDeleteFailed)
			return
		}

		event.AuditInfo([]string{ClientIP(c), "session %s", "share %s", "deleted", status.Succeeded}, s.RefID, clean.Log(existing.RefID))

		entity.FlushUserSessionCache(existing.UserUID)

		UpdateClientConfig()

		PublishAlbumEvent(StatusUpdated, album.AlbumUID)

		c.JSON(http.StatusOK, existing)
	})
}
