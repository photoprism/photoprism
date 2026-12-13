package search

import (
	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
)

// deniedPhotoState reports whether a selection includes a visibility state the session may not see, with the
// checks of the session blocks: private content, archived content or content in review, and hidden files.
// A search without a session sees every state.
func deniedPhotoState(sess *entity.Session, resource acl.Resource, private, archived, review, hidden bool) bool {
	if sess == nil {
		return false
	}

	return private && sess.Denies(resource, acl.AccessPrivate) ||
		(archived || review) && sess.Denies(resource, acl.ActionDelete) ||
		hidden && !SessionSeesHidden(sess)
}

// SessionSeesHidden reports whether the session may see hidden pictures, i.e. those without a valid primary file.
func SessionSeesHidden(sess *entity.Session) bool {
	return sess == nil || !sess.Denies(acl.ResourceFiles, acl.AccessAll)
}
