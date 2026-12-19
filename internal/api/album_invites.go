package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/mail"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// SendInviteMail delivers an invite mail; tests replace it with a recorder.
var SendInviteMail = func(conf *config.Config, to, subject, body string) error {
	if conf == nil || !conf.SmtpEnabled() {
		return mail.ErrDisabled
	}

	return mail.NewMailer(mail.Config{
		Enabled:  true,
		Host:     conf.SmtpHost(),
		Port:     conf.SmtpPort(),
		Username: conf.SmtpUsername(),
		Password: conf.SmtpPassword(),
		From:     conf.SmtpFrom(),
		UseTLS:   conf.SmtpTLS(),
	}).Send(mail.Mail{To: to, Subject: subject, TextBody: body})
}

// CreateAlbumInvite creates a single-use email invite for an album and mails it.
//
//	@Summary	creates a single-use email invite for an album and mails it
//	@Id			CreateAlbumInvite
//	@Tags		Albums
//	@Accept		json
//	@Produce	json
//	@Success	200							{object}	entity.Invite
//	@Failure	400,401,403,404,409,413,429	{object}	i18n.Response
//	@Failure	503							{object}	i18n.Response
//	@Param		uid							path		string	true	"album uid"
//	@Param		invite						body		form.Invite	true	"invite settings: Email, optional ExpiresAt"
//	@Router		/api/v1/albums/{uid}/invites [post]
func CreateAlbumInvite(router *gin.RouterGroup) {
	router.POST("/albums/:uid/invites", func(c *gin.Context) {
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
			event.AuditWarn([]string{ClientIP(c), "session %s", "album %s", "invite", status.Denied}, s.RefID, clean.Log(album.AlbumUID))
			AbortForbidden(c)
			return
		}

		var frm form.Invite

		LimitRequestBodyBytes(c, MaxMutationRequestBytes)

		if err := c.BindJSON(&frm); err != nil {
			if IsRequestBodyTooLarge(err) {
				AbortRequestTooLarge(c, i18n.ErrBadRequest)
				return
			}

			AbortBadRequest(c, err)
			return
		}

		expiresAt := time.Now().Add(7 * 24 * time.Hour)

		if frm.ExpiresAt != nil {
			if frm.ExpiresAt.Before(time.Now()) {
				AbortBadRequest(c)
				return
			}

			expiresAt = *frm.ExpiresAt
		}

		inv, raw, err := entity.NewInvite(album.AlbumUID, frm.Email, expiresAt, s.UserUID)

		if err != nil {
			event.AuditWarn([]string{ClientIP(c), "session %s", "album %s", "invalid invite", status.Denied}, s.RefID, clean.Log(album.AlbumUID))
			AbortBadRequest(c)
			return
		}

		if err := inv.Create(); err != nil {
			Abort(c, http.StatusConflict, i18n.ErrSaveFailed)
			return
		}

		conf := get.Config()
		acceptURL := strings.TrimSuffix(conf.SiteUrl(), "/") + "/api/v1/invites/" + raw + "/accept"
		subject := fmt.Sprintf("Album invite: %s", album.AlbumTitle)
		body := fmt.Sprintf("You have been invited to view %q.\n\nAccept your invite:\n%s\n\nThis single-use link expires on %s.\n", album.AlbumTitle, acceptURL, expiresAt.Format(time.RFC1123))

		if err := SendInviteMail(conf, inv.Email, subject, body); err != nil {
			_ = inv.Delete()

			event.AuditWarn([]string{ClientIP(c), "session %s", "album %s", "invite mail failed", status.Denied}, s.RefID, clean.Log(album.AlbumUID))
			Abort(c, http.StatusServiceUnavailable, i18n.ErrMailUnavailable)

			return
		}

		event.AuditInfo([]string{ClientIP(c), "session %s", "invite %s", "created", status.Succeeded}, s.RefID, clean.Log(inv.UID))

		inv.AcceptUrl = acceptURL

		c.JSON(http.StatusOK, inv)
	})
}

// GetAlbumInvites returns all album invites for the given album UID as JSON.
//
//	@Summary	returns all album invites for the given album UID as JSON
//	@Id			GetAlbumInvites
//	@Tags		Albums
//	@Produce	json
//	@Success	200				{array}		entity.Invite
//	@Failure	401,403,404,429	{object}	i18n.Response
//	@Param		uid				path		string	true	"album uid"
//	@Router		/api/v1/albums/{uid}/invites [get]
func GetAlbumInvites(router *gin.RouterGroup) {
	router.GET("/albums/:uid/invites", func(c *gin.Context) {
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
			event.AuditWarn([]string{ClientIP(c), "session %s", "album %s", "list invites", status.Denied}, s.RefID, clean.Log(album.AlbumUID))
			AbortForbidden(c)
			return
		}

		invites, err := entity.FindAlbumInvites(album.AlbumUID)

		if err != nil {
			AbortUnexpectedError(c)
			return
		}

		c.JSON(http.StatusOK, invites)
	})
}

// DeleteAlbumInvite revokes an album invite and returns it as JSON.
//
//	@Summary	revokes an album invite and returns it as JSON
//	@Id			DeleteAlbumInvite
//	@Tags		Albums
//	@Accept		json
//	@Produce	json
//	@Success	200						{object}	entity.Invite
//	@Failure	400,401,403,404,409,429	{object}	i18n.Response
//	@Param		uid						path		string	true	"album uid"
//	@Param		token					path		string	true	"invite token"
//	@Router		/api/v1/albums/{uid}/invites/{token} [delete]
func DeleteAlbumInvite(router *gin.RouterGroup) {
	router.DELETE("/albums/:uid/invites/:token", func(c *gin.Context) {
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
			event.AuditWarn([]string{ClientIP(c), "session %s", "album %s", "delete invite", status.Denied}, s.RefID, clean.Log(album.AlbumUID))
			AbortForbidden(c)
			return
		}

		inv := entity.FindInviteByToken(strings.TrimSpace(c.Param("token")))

		if inv == nil || inv.ShareUID != album.AlbumUID {
			event.AuditWarn([]string{ClientIP(c), "session %s", "album %s", "delete invite", status.NotFound}, s.RefID, clean.Log(album.AlbumUID))
			AbortEntityNotFound(c)
			return
		}

		if err := inv.Delete(); err != nil {
			Abort(c, http.StatusConflict, i18n.ErrDeleteFailed)
			return
		}

		event.AuditInfo([]string{ClientIP(c), "session %s", "invite %s", "deleted", status.Succeeded}, s.RefID, clean.Log(inv.UID))

		c.JSON(http.StatusOK, inv)
	})
}

// AcceptAlbumInvite consumes a single-use invite token, creates the user
// account and grants it a view-only share of the album.
//
// This endpoint is intentionally public and skips the share feature gate:
// possession of the unguessable single-use token is the authorization,
// and the issuing manager already passed every gate at creation time.
//
//	@Summary	consumes a single-use invite token, creates the user account and grants a view-only album share
//	@Id			AcceptAlbumInvite
//	@Tags		Albums
//	@Accept		json
//	@Produce	json
//	@Success	200						{object}	entity.UserShare
//	@Failure	400,404,409,413,429		{object}	i18n.Response
//	@Param		token					path		string	true	"invite token"
//	@Param		account					body		form.User	true	"account settings: Name, Password"
//	@Router		/api/v1/invites/{token}/accept [post]
func AcceptAlbumInvite(router *gin.RouterGroup) {
	router.POST("/invites/:token/accept", func(c *gin.Context) {
		inv := entity.FindInviteByToken(strings.TrimSpace(c.Param("token")))

		if inv == nil || inv.Expired() || inv.Used() {
			event.AuditWarn([]string{ClientIP(c), "invite", "invalid token", status.Denied})
			AbortEntityNotFound(c)
			return
		}

		var frm form.User

		LimitRequestBodyBytes(c, MaxMutationRequestBytes)

		if err := c.BindJSON(&frm); err != nil {
			if IsRequestBodyTooLarge(err) {
				AbortRequestTooLarge(c, i18n.ErrBadRequest)
				return
			}

			AbortBadRequest(c, err)
			return
		}

		frm.UserRole = acl.RoleGuest.String()
		frm.UserEmail = inv.Email
		frm.CanLogin = true

		if err := entity.AddUser(frm); err != nil {
			if entity.IsUserValidationError(err) {
				AbortBadRequest(c)
				return
			}

			Abort(c, http.StatusConflict, i18n.ErrSaveFailed)
			return
		}

		user := entity.FindUserByName(frm.UserName)

		if user == nil {
			AbortUnexpectedError(c)
			return
		}

		if err := inv.Consume(); err != nil {
			event.AuditWarn([]string{ClientIP(c), "invite %s", "consume", status.Denied}, clean.Log(inv.UID))
			removeInviteOrphan(user.UserUID)
			Abort(c, http.StatusConflict, i18n.ErrSaveFailed)
			return
		}

		share := entity.NewUserShare(user.UserUID, inv.ShareUID, entity.PermView, nil)

		if err := share.Save(); err != nil {
			Abort(c, http.StatusConflict, i18n.ErrSaveFailed)
			return
		}

		entity.FlushUserSessionCache(user.UserUID)

		UpdateClientConfig()

		PublishAlbumEvent(StatusUpdated, inv.ShareUID)

		event.AuditInfo([]string{ClientIP(c), "invite %s", "accepted", status.Succeeded}, clean.Log(inv.UID))

		c.JSON(http.StatusOK, share)
	})
}

// removeInviteOrphan best-effort deletes an account created for an invite
// that could not be consumed (lost consume race).
func removeInviteOrphan(uid string) {
	if uid == "" {
		return
	}

	db := entity.UnscopedDb()
	_ = db.Delete(&entity.UserDetails{}, "user_uid = ?", uid).Error
	_ = db.Delete(&entity.UserSettings{}, "user_uid = ?", uid).Error
	_ = db.Delete(&entity.Password{}, "uid = ?", uid).Error
	_ = db.Delete(&entity.User{}, "user_uid = ?", uid).Error
}
