package acl

import "github.com/photoprism/photoprism/pkg/list"

// ChannelScope is the resource and action a session scope must permit for events on a channel. A channel
// without a resource is received under every scope.
type ChannelScope struct {
	Resource Resource
	Action   Permission
}

// Permits reports whether the parsed scope permits events on the channel.
func (c ChannelScope) Permits(attr list.Attr) bool {
	if c.Resource == "" {
		return true
	}

	return ScopeAttrPermits(attr, c.Resource, Permissions{c.Action})
}

// ChannelScopes maps event channels to the resource and action of the REST endpoints serving the same data.
// A session with a scope receives no channel this map does not list.
var ChannelScopes = map[Resource]ChannelScope{
	ChannelPhotos:    {ResourcePhotos, ActionSubscribe},
	ChannelIndex:     {ResourcePhotos, ActionSubscribe},
	ChannelImport:    {ResourceFiles, ActionSubscribe},
	ChannelUpload:    {ResourceFiles, ActionSubscribe},
	ChannelAlbums:    {ResourceAlbums, ActionSubscribe},
	ChannelLabels:    {ResourceLabels, ActionSubscribe},
	ChannelSubjects:  {ResourcePeople, ActionSubscribe},
	ChannelPeople:    {ResourcePeople, ActionSubscribe},
	ChannelCameras:   {ResourceCameras, ActionSubscribe},
	ChannelLenses:    {ResourceLenses, ActionSubscribe},
	ChannelCountries: {ResourcePlaces, ActionSubscribe},
	ChannelConfig:    {ResourceConfig, ActionSubscribe},
	ChannelLog:       {ResourceLogs, ActionSubscribe},
	ChannelAudit:     {ResourceSessions, ActionAudit},
	ChannelRecording: {ResourceAudit, ActionView},
	ChannelSync:      {ResourceServices, ActionSubscribe},
	ChannelNotify:    {},
	ChannelCount:     {},
}
