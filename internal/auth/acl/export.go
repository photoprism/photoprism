package acl

import "github.com/photoprism/photoprism/pkg/list"

// ExportPermissions lists the permissions on photos that a role needs to export pictures.
var ExportPermissions = Permissions{AccessAll, ActionDownload}

// ScopePermitsExport reports whether a credential scope permits exporting pictures: an unrestricted scope, or
// one that names photos. The client config and the download endpoints share this rule.
func ScopePermitsExport(scope string) bool {
	return scope == "" || scope == list.Any || ScopeAttr(scope).Contains(ResourcePhotos.String())
}
