package api

import (
	"sort"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config/customize"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// featureSwitch is a feature in Settings > General that API endpoints check before they act.
type featureSwitch struct {
	name    string
	enabled func(f customize.FeatureSettings) bool
}

// Feature switches checked by API endpoints, as described in Settings > General.
var (
	featureDelete    = featureSwitch{name: "delete", enabled: func(f customize.FeatureSettings) bool { return f.Delete }}
	featureArchive   = featureSwitch{name: "archive", enabled: func(f customize.FeatureSettings) bool { return f.Archive }}
	featureShare     = featureSwitch{name: "share", enabled: func(f customize.FeatureSettings) bool { return f.Share }}
	featureEdit      = featureSwitch{name: "edit", enabled: func(f customize.FeatureSettings) bool { return f.Edit }}
	featureBatchEdit = featureSwitch{name: "batch edit", enabled: func(f customize.FeatureSettings) bool { return f.BatchEdit && f.Edit }}
)

// Enabled reports whether the switch is on in the global settings.
func (f featureSwitch) Enabled() bool {
	return f.enabled(get.Config().Settings().Features)
}

// Disabled aborts the request with 403 Forbidden and returns true if the switch is off in the global settings.
// Roles and scopes are left to Auth, so the switch applies to every session alike.
func (f featureSwitch) Disabled(c *gin.Context, s *entity.Session) bool {
	if f.Enabled() {
		return false
	}

	event.AuditWarn([]string{ClientIP(c), "session %s", "%s", "feature disabled", status.Denied}, s.RefID, f.name)
	AbortFeatureDisabled(c)

	return true
}

// featurePermission is a resource and permission that an endpoint's Auth call requires.
type featurePermission struct {
	resource acl.Resource
	perm     acl.Permission
}

// featureGate is an endpoint that checks a feature switch, with the permissions its Auth calls require.
type featureGate struct {
	endpoint string
	feature  featureSwitch
	requires []featurePermission
}

// featureGates lists the endpoints that check a feature switch; keep it in sync with their Auth calls.
var featureGates = []featureGate{
	{"DELETE /photos/:uid/files/:file_uid", featureDelete, []featurePermission{{acl.ResourceFiles, acl.ActionDelete}}},
	{"PUT /photos/:uid/files/:file_uid/orientation", featureEdit, []featurePermission{{acl.ResourceFiles, acl.ActionUpdate}}},
	{"POST /batch/photos/delete", featureDelete, []featurePermission{{acl.ResourcePhotos, acl.ActionDelete}}},
	{"POST /batch/photos/archive", featureArchive, []featurePermission{{acl.ResourcePhotos, acl.ActionDelete}}},
	{"POST /batch/photos/restore", featureArchive, []featurePermission{{acl.ResourcePhotos, acl.ActionDelete}}},
	{"POST /albums/:uid/links", featureShare, []featurePermission{{acl.ResourceAlbums, acl.ActionShare}, {acl.ResourceShares, acl.ActionCreate}}},
	{"PUT /albums/:uid/links/:link", featureShare, []featurePermission{{acl.ResourceAlbums, acl.ActionShare}, {acl.ResourceShares, acl.ActionUpdate}}},
	{"POST /services/:id/upload", featureShare, []featurePermission{{acl.ResourceServices, acl.ActionUpload}}},
	{"PUT /photos/:uid", featureEdit, []featurePermission{{acl.ResourcePhotos, acl.ActionUpdate}}},
	{"POST /batch/photos/edit", featureBatchEdit, []featurePermission{{acl.ResourcePhotos, acl.ActionUpdate}, {acl.ResourcePhotos, acl.AccessAll}}},
	{"POST /albums/:uid/shares", featureShare, []featurePermission{{acl.ResourceAlbums, acl.ActionShare}, {acl.ResourceShares, acl.ActionCreate}}},
	{"DELETE /albums/:uid/shares/:useruid", featureShare, []featurePermission{{acl.ResourceAlbums, acl.ActionShare}, {acl.ResourceShares, acl.ActionDelete}}},
	{"POST /albums/:uid/invites", featureShare, []featurePermission{{acl.ResourceAlbums, acl.ActionShare}, {acl.ResourceShares, acl.ActionCreate}}},
	{"DELETE /albums/:uid/invites/:token", featureShare, []featurePermission{{acl.ResourceAlbums, acl.ActionShare}, {acl.ResourceShares, acl.ActionDelete}}},
}

// FeatureGateConflicts returns the user roles that the rules authorize for an endpoint checking a feature
// switch while the web UI hides that feature from them, as sorted "role: endpoint" strings.
func FeatureGateConflicts(rules acl.ACL, roles acl.RoleStrings) []string {
	// Start with the gated switches on, as PHOTOPRISM_DISABLE_FEATURES may change the defaults.
	defaults := customize.NewDefaultSettings()
	defaults.Features.Delete = true
	defaults.Features.Archive = true
	defaults.Features.Share = true
	defaults.Features.Edit = true
	defaults.Features.BatchEdit = true
	found := make(map[string]bool)

	for _, role := range roles {
		features := defaults.ApplyACL(rules, role).Features

		for _, gate := range featureGates {
			authorized := true

			for _, p := range gate.requires {
				authorized = authorized && rules.Allow(p.resource, role, p.perm)
			}

			if authorized && !gate.feature.enabled(features) {
				found[string(role)+": "+gate.endpoint] = true
			}
		}
	}

	conflicts := make([]string, 0, len(found))

	for conflict := range found {
		conflicts = append(conflicts, conflict)
	}

	sort.Strings(conflicts)

	return conflicts
}
