package api

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/i18n"
)

// FindSubjectForSession returns the subject with the given uid only when the session may read it.
// Callers answer not found, so a person a session cannot see reads the same as one that does not
// exist. entity.FindSubject stays unscoped because renaming needs it; see specs.
func FindSubjectForSession(uid string, s *entity.Session) *entity.Subject {
	subj := entity.FindSubject(clean.UID(uid))

	if subj == nil || subj.Deleted() {
		return nil
	} else if subj.NameWithheld() && !search.SubjectSessionSeesPrivate(s) {
		return nil
	}

	return subj
}

// GetSubject returns a subject as JSON.
//
//	@Summary	returns a subject as JSON
//	@Id			GetSubject
//	@Tags		Subjects
//	@Produce	json
//	@Success	200				{object}	entity.Subject
//	@Failure	401,403,404,429	{object}	i18n.Response
//	@Param		uid				path		string	true	"subject uid"
//	@Router		/api/v1/subjects/{uid} [get]
func GetSubject(router *gin.RouterGroup) {
	router.GET("/subjects/:uid", func(c *gin.Context) {
		s := Auth(c, acl.ResourcePeople, acl.ActionView)

		if s.Abort(c) {
			return
		}

		subj := FindSubjectForSession(c.Param("uid"), s)

		if subj == nil {
			Abort(c, http.StatusNotFound, i18n.ErrSubjectNotFound)
			return
		}

		c.JSON(http.StatusOK, subj)
	})
}

// UpdateSubject updates subject properties.
//
//	@Summary	updates subject properties
//	@Id			UpdateSubject
//	@Tags		Subjects
//	@Accept		json
//	@Produce	json
//	@Success	200								{object}	entity.Subject
//	@Failure	400,401,403,404,409,413,429,500	{object}	i18n.Response
//	@Param		uid								path		string			true	"subject uid"
//	@Param		subject							body		form.Subject	true	"properties to be updated (only submit values that should be changed)"
//	@Router		/api/v1/subjects/{uid} [put]
func UpdateSubject(router *gin.RouterGroup) {
	router.PUT("/subjects/:uid", func(c *gin.Context) {
		// Authorized before the lock, so a request that is refused never holds it.
		s := Auth(c, acl.ResourcePeople, acl.ActionUpdate)

		if s.Abort(c) {
			return
		}

		// Read before the lock, so a body that arrives slowly is not waited for under it.
		body, ok := readRequestBody(c, MaxMutationRequestBytes)

		if !ok {
			return
		}

		if err := mutex.UpdatePeople.Start(); err != nil {
			AbortBusy(c)
			return
		}

		defer mutex.UpdatePeople.Stop()

		// Abort if a face migration is rebuilding the people this would rename.
		if faceMigrationRunning(c) {
			return
		}

		uid := clean.UID(c.Param("uid"))
		m := FindSubjectForSession(uid, s)

		if m == nil {
			Abort(c, http.StatusNotFound, i18n.ErrSubjectNotFound)
			return
		}

		// Create request value form.
		frm, err := form.NewSubject(*m)

		// Assign and validate request form values.
		if err != nil {
			log.Errorf("subject: %s (new form)", err)
			AbortSaveFailed(c)
			return
		}

		if err = binding.JSON.BindBody(body, frm); err != nil {
			log.Errorf("subject: %s (update form)", err)
			AbortBadRequest(c, err)
			return
		}

		// A name that another person has merges both.
		items := trackItems(c, s, activity.ChannelSubject, uid)
		defer recordItems(c, items)

		if items != nil {
			if existing := entity.FindSubjectByName(clean.Name(frm.SubjName), false); existing != nil {
				items.MergedInto(existing.SubjUID)
			}
		}

		// Update subject from form values.
		if changed, err := m.SaveForm(frm); errors.Is(err, entity.ErrInvalidValue) {
			// A value the client must correct is a bad request, not a server fault. Logged at warn
			// as well, since AbortBadRequest only reaches the debug log and a caller submitting
			// rejected values in a loop would otherwise leave no record at all.
			log.Warnf("subject: %s", err)
			AbortBadRequest(c, err)
			return
		} else if err != nil {
			log.Errorf("subject: %s", err)
			AbortSaveFailed(c)
			return
		} else if changed {
			// Show success message.
			if m.IsPerson() {
				event.SuccessMsg(i18n.MsgPersonSaved)
			} else {
				event.SuccessMsg(i18n.MsgSubjectSaved)
			}
		}

		c.JSON(http.StatusOK, m)
	})
}

// LikeSubject flags a subject as favorite.
//
//	@Summary	flags a subject as favorite
//	@Id			LikeSubject
//	@Tags		Subjects
//	@Accept		json
//	@Produce	json
//	@Failure	401,403,404,429,500	{object}	i18n.Response
//	@Param		uid					path		string	true	"subject uid"
//	@Router		/api/v1/subjects/{uid}/like [post]
func LikeSubject(router *gin.RouterGroup) {
	router.POST("/subjects/:uid/like", func(c *gin.Context) {
		s := Auth(c, acl.ResourcePeople, acl.ActionUpdate)

		if s.Abort(c) {
			return
		}

		uid := clean.UID(c.Param("uid"))
		subj := FindSubjectForSession(uid, s)

		if subj == nil {
			Abort(c, http.StatusNotFound, i18n.ErrSubjectNotFound)
			return
		}

		changed := trackItems(c, s, activity.ChannelSubject, uid)
		defer recordItems(c, changed)

		if err := subj.Update("SubjFavorite", true); err != nil {
			systemErr("subjects", err)
			AbortSaveFailed(c)
			return
		}

		PublishSubjectEvent(StatusUpdated, uid)

		c.JSON(http.StatusOK, http.Response{})
	})
}

// DislikeSubject removes the favorite flag from a subject.
//
//	@Summary	removes the favorite flag from a subject
//	@Id			DislikeSubject
//	@Tags		Subjects
//	@Accept		json
//	@Produce	json
//	@Failure	401,403,404,429,500	{object}	i18n.Response
//	@Param		uid					path		string	true	"subject uid"
//	@Router		/api/v1/subjects/{uid}/like [delete]
func DislikeSubject(router *gin.RouterGroup) {
	router.DELETE("/subjects/:uid/like", func(c *gin.Context) {
		s := Auth(c, acl.ResourcePeople, acl.ActionUpdate)

		if s.Abort(c) {
			return
		}

		uid := clean.UID(c.Param("uid"))
		subj := FindSubjectForSession(uid, s)

		if subj == nil {
			Abort(c, http.StatusNotFound, i18n.ErrSubjectNotFound)
			return
		}

		changed := trackItems(c, s, activity.ChannelSubject, uid)
		defer recordItems(c, changed)

		if err := subj.Update("SubjFavorite", false); err != nil {
			systemErr("subjects", err)
			AbortSaveFailed(c)
			return
		}

		PublishSubjectEvent(StatusUpdated, uid)

		c.JSON(http.StatusOK, http.Response{})
	})
}
