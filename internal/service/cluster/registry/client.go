package registry

import (
	"errors"
	"maps"
	"slices"
	"sort"
	"time"

	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/service/cluster"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// ClientRegistry implements Registry using auth_clients + passwords.
type ClientRegistry struct{ conf *config.Config }

// NewClientRegistry creates a client-backed registry without wiring a config.
// It exists for legacy callers that only depend on the registry interface.
func NewClientRegistry() *ClientRegistry { return &ClientRegistry{} }

// NewClientRegistryWithConfig returns a client-backed registry; the config is accepted for parity with file-backed init.
func NewClientRegistryWithConfig(c *config.Config) (*ClientRegistry, error) {
	return &ClientRegistry{conf: c}, nil
}

// toNode maps an auth client to the registry.Node DTO used by response builders.
func toNode(c *entity.Client) *Node {
	if c == nil {
		return nil
	}

	n := &Node{}
	role := cluster.NormalizeNodeRole(c.ClientRole)
	if role == "" {
		role = c.ClientRole
	}

	n.Node = cluster.Node{
		UUID:         c.NodeUUID,
		Name:         c.ClientName,
		Role:         role,
		DisplayName:  c.DisplayName,
		ClientID:     c.ClientUID,
		AdvertiseUrl: c.ClientURL,
		AppName:      c.AppName,
		AppVersion:   c.AppVersion,
		Labels:       map[string]string{},
		CreatedAt:    c.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:    c.UpdatedAt.UTC().Format(time.RFC3339),
	}
	n.AuthEnabled = c.AuthEnabled
	data := c.GetData()

	if data != nil {
		if data.Labels != nil {
			n.Labels = data.Labels
		}
		n.SiteUrl = data.SiteURL
		if db := data.Database; db != nil {
			dest := n.ensureDatabase()
			dest.Name = db.Name
			dest.User = db.User
			dest.Driver = db.Driver
			dest.RotatedAt = db.RotatedAt
		}
		n.RotatedAt = data.RotatedAt
		n.Theme = data.Theme
		if len(data.RedirectURIs) > 0 {
			n.RedirectURIs = append([]string(nil), data.RedirectURIs...)
		}
		if len(data.AllowGroups) > 0 {
			n.AllowGroups = append([]string(nil), data.AllowGroups...)
		}
		if len(data.AllowGroupRoles) > 0 {
			n.AllowGroupRoles = maps.Clone(data.AllowGroupRoles)
		}
		if data.GroupsFullView {
			v := true
			n.GroupsFullView = &v
		}
		// n.Node.GroupsSrc is the read DTO field; n.GroupsSrc (registry.Node) is
		// the separate write-control input, so this assignment is qualified.
		n.Node.GroupsSrc = data.GroupsSrc
	}

	return n
}

// applyGroupConfig applies the group admission config of the node to data, based on n.GroupsSrc.
// A declaration (node) replaces the previous one. It never replaces a pinned config (manual), but
// removes groups with the role default that it does not contain. If the source is empty, nil values
// mean no change and the stored source is kept.
func applyGroupConfig(data *entity.ClientData, n *Node) {
	switch n.GroupsSrc {
	case entity.ClientGroupsSrcManual:
		changed := false
		if n.AllowGroups != nil {
			data.AllowGroups = append([]string(nil), n.AllowGroups...)
			changed = true
		}
		if n.AllowGroupRoles != nil {
			data.AllowGroupRoles = maps.Clone(n.AllowGroupRoles)
			changed = true
		}
		if n.GroupsFullView != nil {
			data.GroupsFullView = *n.GroupsFullView
			changed = true
		}
		if !changed {
			return
		}
		// A fully cleared config un-pins the override so a declared instance
		// config can repopulate it on the next registration.
		if len(data.AllowGroups) == 0 && len(data.AllowGroupRoles) == 0 && !data.GroupsFullView {
			data.GroupsSrc = ""
		} else {
			data.GroupsSrc = entity.ClientGroupsSrcManual
		}
	case entity.ClientGroupsSrcNode:
		removeUndeclaredDefaults(data, n)

		if data.GroupsSrc == entity.ClientGroupsSrcManual {
			return
		}
		if len(n.AllowGroups) > 0 || len(n.AllowGroupRoles) > 0 || (n.GroupsFullView != nil && *n.GroupsFullView) {
			data.AllowGroups = append([]string(nil), n.AllowGroups...)
			data.AllowGroupRoles = maps.Clone(n.AllowGroupRoles)
			data.GroupsFullView = n.GroupsFullView != nil && *n.GroupsFullView
			data.GroupsSrc = entity.ClientGroupsSrcNode
		} else if data.GroupsSrc == entity.ClientGroupsSrcNode {
			// The instance stopped declaring a config; clear only values it
			// previously declared, never unmanaged or admin-set ones.
			data.AllowGroups = nil
			data.AllowGroupRoles = nil
			data.GroupsFullView = false
			data.GroupsSrc = ""
		}
	default:
		if n.AllowGroups != nil {
			data.AllowGroups = append([]string(nil), n.AllowGroups...)
		}
		if n.AllowGroupRoles != nil {
			data.AllowGroupRoles = maps.Clone(n.AllowGroupRoles)
		}
		if n.GroupsFullView != nil {
			data.GroupsFullView = *n.GroupsFullView
		}
	}
}

// removeUndeclaredDefaults removes the stored groups with the role default that the node does not
// declare with it, also from a pinned config, which stays pinned even if nothing else remains.
func removeUndeclaredDefaults(data *entity.ClientData, n *Node) {
	keyword := acl.RoleDefault.String()

	for group, role := range data.AllowGroupRoles {
		if role != keyword || n.AllowGroupRoles[group] == keyword {
			continue
		}

		delete(data.AllowGroupRoles, group)
		data.AllowGroups = slices.DeleteFunc(data.AllowGroups, func(g string) bool { return g == group })
	}
}

// RecordDatabase stores db with a node that records no database yet, and reports whether it did.
// A recorded database is kept, since removing the node drops the database its record names.
func (r *ClientRegistry) RecordDatabase(n *Node, db cluster.NodeDatabase) (bool, error) {
	if n == nil || db.Name == "" {
		return false, nil
	} else if n.Database != nil && n.Database.Name != "" {
		return false, nil
	}

	n.Database = &db

	if err := r.Put(n); err != nil {
		return false, err
	}

	return true, nil
}

// Create adds a node record, and refuses identifiers that resolve to an existing one.
// A caller with no client identifier cannot show which record is its own, so it may not
// reach an existing one; use Put to update a resolved record.
func (r *ClientRegistry) Create(n *Node) error {
	return r.put(n, true)
}

// Put creates or updates a node record, resolving it by NodeUUID, then ClientID, then Name,
// and updates the provided Node pointer with the persisted identifiers.
// A UUID and a client ID must resolve to the same record; a pair naming two records is
// rejected, so a write always applies to a single registration.
func (r *ClientRegistry) Put(n *Node) error {
	return r.put(n, false)
}

// put creates or updates a node record; with insertOnly, an identifier that resolves to an
// existing record is refused, so a create never writes into one.
func (r *ClientRegistry) put(n *Node, insertOnly bool) error {
	// Upsert client preferring NodeUUID (primary), then ClientID, then Name.
	var m *entity.Client

	// 1) Try NodeUUID first, if provided. A UUID that resolves to no current record but
	// still has rows is retired rather than free, so it is refused instead of re-assigned.
	if n.UUID != "" {
		if existing := entity.FindClientByNodeUUID(n.UUID); existing != nil && existing.ClientUID != "" {
			m = existing
		} else if len(entity.FindClientsByNodeUUID(n.UUID)) > 0 {
			return ErrIdentifierMismatch
		}
	}

	// 2) Resolve the ClientID if it is valid, so a mismatch is caught rather than
	// silently writing to whichever record the other identifier named. The lookup reads
	// deleted records too, because the mismatch below must see them; a retired one is
	// refused rather than written to, since its identifiers are reserved, not available.
	if rnd.IsUID(n.ClientID, entity.ClientUID) {
		if existing := entity.FindClientByUID(n.ClientID); existing != nil {
			switch {
			case m != nil && m.ClientUID != existing.ClientUID:
				return ErrIdentifierMismatch
			case existing.Deleted():
				return ErrIdentifierMismatch
			case m == nil:
				m = existing
			}
		}
	}

	// 3) Finally, try by Name (latest by UpdatedAt). Avoid mismatching when a UUID is provided but
	// name belongs to another node. Deleted records are skipped: a name is released by deletion,
	// so a request carrying one creates a record rather than writing into the retired one.
	if name := clean.DNSLabel(n.Name); m == nil && name != "" {
		var list []entity.Client
		if err := entity.Db().Where("client_name = ?", name).Find(&list).Error; err == nil && len(list) > 0 {
			// pick latest
			latest := &list[0]
			for i := 1; i < len(list); i++ {
				if list[i].UpdatedAt.After(latest.UpdatedAt) {
					latest = &list[i]
				}
			}
			// If caller provided a UUID, do not attach to a different UUID.
			if n.UUID == "" || latest.NodeUUID == n.UUID || latest.NodeUUID == "" {
				m = latest
			}
		}
	}

	if m == nil {
		m = entity.NewClient()
	} else if insertOnly {
		return ErrIdentifierMismatch
	}

	// Apply fields.
	if n.Name != "" {
		m.ClientName = clean.DNSLabel(n.Name)
	}
	if n.Role != "" {
		m.SetRole(n.Role)
	}

	// Ensure a default scope for node clients (instance/service) if none is set.
	// Always include "vision"; this only permits access to Vision endpoints WHEN the Portal enables them.
	if m.Scope() == "" {
		role := m.AclRole().String()
		if role == cluster.RoleInstance || role == cluster.RoleService {
			m.SetScope("cluster vision")
		}
	}
	if n.AdvertiseUrl != "" {
		m.ClientURL = n.AdvertiseUrl
	}
	if v := clean.TypeUnicode(n.AppName); v != "" {
		m.AppName = v
	}
	if v := clean.TypeUnicode(n.AppVersion); v != "" {
		m.AppVersion = v
	}

	data := m.GetData()

	if data.Labels == nil {
		data.Labels = map[string]string{}
	}
	maps.Copy(data.Labels, n.Labels)
	if n.SiteUrl != "" {
		data.SiteURL = n.SiteUrl
	}

	// DisplayName follows the same source-priority rule as User.SetDisplayName:
	// an admin override (SrcManual) pins the value so later instance
	// registrations (SrcAuto) can't overwrite it, and clearing it un-pins.
	m.SetDisplayName(n.DisplayName, n.NameSrc)
	if n.UUID != "" {
		m.NodeUUID = n.UUID
	}

	// nil = no change so callers that don't touch the field can't clear it; non-nil replaces.
	if n.RedirectURIs != nil {
		data.RedirectURIs = append([]string(nil), n.RedirectURIs...)
	}

	applyGroupConfig(data, n)

	data.RotatedAt = n.RotatedAt

	if theme := clean.TypeUnicode(n.Theme); theme != "" {
		data.Theme = theme
	}

	if db := n.Database; db != nil && (db.Name != "" || db.User != "" || db.RotatedAt != "") {
		if data.Database == nil {
			data.Database = &entity.ClientDatabase{}
		}
		data.Database.Name = db.Name
		data.Database.User = db.User
		data.Database.Driver = db.Driver
		data.Database.RotatedAt = db.RotatedAt
	}

	m.SetData(data)

	// Persist base record.
	if m.HasUID() {
		if err := m.Save(); err != nil {
			return err
		}
	} else {
		if err := m.Create(); err != nil {
			return err
		}
	}

	// Reflect persisted values back into the provided node pointer so callers
	// (e.g., API handlers) can return the actual ClientID and timestamps.
	// Note: Do not overwrite sensitive in-memory fields like Secret.
	n.ClientID = m.ClientUID
	n.Name = m.ClientName
	n.Role = m.ClientRole
	n.DisplayName = m.DisplayName
	n.AdvertiseUrl = m.ClientURL
	n.AppName = m.AppName
	n.AppVersion = m.AppVersion
	n.CreatedAt = m.CreatedAt.UTC().Format(time.RFC3339)
	n.UpdatedAt = m.UpdatedAt.UTC().Format(time.RFC3339)

	if d := m.GetData(); d != nil {
		// Labels and Site URL as persisted.
		if d.Labels != nil {
			n.Labels = d.Labels
		}
		n.SiteUrl = d.SiteURL
		if db := d.Database; db != nil {
			dest := n.ensureDatabase()
			dest.Name = db.Name
			dest.User = db.User
			dest.RotatedAt = db.RotatedAt
		}
		n.RotatedAt = d.RotatedAt
		n.Theme = d.Theme
		if len(d.RedirectURIs) > 0 {
			n.RedirectURIs = append([]string(nil), d.RedirectURIs...)
		} else {
			n.RedirectURIs = nil
		}
		if len(d.AllowGroups) > 0 {
			n.AllowGroups = append([]string(nil), d.AllowGroups...)
		} else {
			n.AllowGroups = nil
		}
		if len(d.AllowGroupRoles) > 0 {
			n.AllowGroupRoles = maps.Clone(d.AllowGroupRoles)
		} else {
			n.AllowGroupRoles = nil
		}
		if d.GroupsFullView {
			v := true
			n.GroupsFullView = &v
		} else {
			n.GroupsFullView = nil
		}
		// Reflect the persisted provenance back into the read DTO field
		// (qualified to bypass the registry.Node write-control GroupsSrc).
		n.Node.GroupsSrc = d.GroupsSrc
	}

	// Set initial secret if provided on create/update.
	if n.ClientSecret != "" {
		if err := m.SetSecret(n.ClientSecret); err != nil {
			return err
		}
	}

	return nil
}

// Get returns the latest node record for the given NodeUUID.
func (r *ClientRegistry) Get(id string) (*Node, error) {
	// Get by NodeUUID (UUID is primary identifier)
	if id == "" {
		return nil, ErrNotFound
	}

	c := entity.FindClientByNodeUUID(id)

	if c == nil || c.ClientUID == "" {
		return nil, ErrNotFound
	}

	return toNode(c), nil
}

// FindByName resolves a node by its sanitized DNS label and returns the most
// recently updated record when multiple matches exist.
func (r *ClientRegistry) FindByName(name string) (*Node, error) {
	if name = clean.DNSLabel(name); name == "" {
		return nil, ErrNotFound
	}

	m := &entity.Client{}
	if err := entity.Db().
		Where("client_name = ?", name).
		Order("updated_at DESC").
		First(m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	return toNode(m), nil
}

// FindByNodeUUID looks up a node by its NodeUUID and returns the latest current record.
func (r *ClientRegistry) FindByNodeUUID(nodeUUID string) (*Node, error) {
	if nodeUUID == "" {
		return nil, ErrNotFound
	}

	c := entity.FindClientByNodeUUID(nodeUUID)

	if c == nil {
		return nil, ErrNotFound
	}

	return toNode(c), nil
}

// FindRetiredByNodeUUID looks up a node that has been deleted but whose NodeUUID is still
// reserved, returning the most recently updated record. Operator tooling uses it to report or
// release a registration that no ordinary lookup resolves anymore.
func (r *ClientRegistry) FindRetiredByNodeUUID(nodeUUID string) (*Node, error) {
	if nodeUUID == "" {
		return nil, ErrNotFound
	}

	for _, c := range entity.FindClientsByNodeUUID(nodeUUID) {
		if c.Deleted() {
			return toNode(&c), nil
		}
	}

	return nil, ErrNotFound
}

// FindByClientID looks up a current node by its OAuth client identifier. The underlying
// lookup reports deleted records too, because ownership checks need them, so this resolves
// only the ones a caller may still act on.
func (r *ClientRegistry) FindByClientID(id string) (*Node, error) {
	if !rnd.IsUID(id, entity.ClientUID) {
		return nil, ErrNotFound
	}

	c := entity.FindClientByUID(id)

	if c.Deleted() {
		return nil, ErrNotFound
	}

	return toNode(c), nil
}

// GetClusterNodeByUUID returns a redacted cluster.Node DTO for a given NodeUUID.
// Use NodeOptsForSession to control exposure when wiring to HTTP handlers.
func (r *ClientRegistry) GetClusterNodeByUUID(nodeUUID string, opts NodeOpts) (cluster.Node, error) {
	n, err := r.FindByNodeUUID(nodeUUID)

	if err != nil || n == nil {
		return cluster.Node{}, err
	}

	return BuildClusterNode(*n, opts), nil
}

// List returns all nodes that currently register a NodeUUID, ordered by
// latest update first.
func (r *ClientRegistry) List() ([]Node, error) {
	var list []entity.Client

	// Identify cluster nodes primarily by presence of NodeUUID.
	if err := entity.Db().Where("node_uuid <> ''").Find(&list).Error; err != nil {
		return nil, err
	}

	sort.Slice(list, func(i, j int) bool { return list[i].UpdatedAt.After(list[j].UpdatedAt) })
	out := make([]Node, 0, len(list))

	for i := range list {
		if n := toNode(&list[i]); n != nil {
			out = append(out, *n)
		}
	}

	return out, nil
}

// Delete removes the most recent client record for the provided NodeUUID.
func (r *ClientRegistry) Delete(uuid string) error {
	if uuid == "" {
		return ErrNotFound
	}

	// Delete the latest record for this UUID (typical case: only one).
	n, err := r.FindByNodeUUID(uuid)

	if err != nil || n == nil || n.ClientID == "" {
		return ErrNotFound
	}

	c := entity.FindClientByUID(n.ClientID)

	if c.Deleted() {
		return ErrNotFound
	}

	return c.Delete()
}

// DeleteAllByUUID removes all client rows that match the given NodeUUID.
func (r *ClientRegistry) DeleteAllByUUID(uuid string) error {
	if uuid == "" {
		return ErrNotFound
	}

	list := entity.FindClientsByNodeUUID(uuid)

	if len(list) == 0 {
		return ErrNotFound
	}

	for i := range list {
		if err := list[i].Delete(); err != nil {
			return err
		}
	}

	return nil
}

// NodeDatabases returns the databases recorded by every record that holds the given NodeUUID,
// including retired ones, in the order the records are read. A caller that releases the identifier
// removes all of those records, so it has to see all of their databases rather than one record's.
func (r *ClientRegistry) NodeDatabases(uuid string) []string {
	if uuid == "" {
		return nil
	}

	var names []string

	for _, c := range entity.FindClientsByNodeUUID(uuid) {
		if n := toNode(&c); n != nil && n.Database != nil {
			if name := n.Database.Name; name != "" {
				names = append(names, name)
			} else if user := n.Database.User; user != "" {
				names = append(names, user)
			}
		}
	}

	return names
}

// PurgeAllByUUID permanently removes every client row that matches the given NodeUUID,
// including retired ones, which releases the UUID so a later node may claim it. Callers are
// responsible for the database and the grants that the UUID names; this removes neither.
func (r *ClientRegistry) PurgeAllByUUID(uuid string) error {
	if uuid == "" {
		return ErrNotFound
	}

	list := entity.FindClientsByNodeUUID(uuid)

	if len(list) == 0 {
		return ErrNotFound
	}

	for i := range list {
		if err := list[i].Purge(); err != nil {
			return err
		}
	}

	return nil
}

// RotateSecret issues a new client secret for the node identified by NodeUUID
// and returns the updated node with the plaintext secret populated for the
// caller to deliver.
func (r *ClientRegistry) RotateSecret(uuid string) (*Node, error) {
	if uuid == "" {
		return nil, ErrNotFound
	}

	n, err := r.FindByNodeUUID(uuid)

	if err != nil || n == nil || n.ClientID == "" {
		return nil, ErrNotFound
	}

	return r.RotateSecretByClientID(n.ClientID)
}

// RotateSecretByClientID issues a new secret for the given OAuth client, revokes its sessions
// except those in omitSessions, and returns the node with the plaintext secret to deliver.
// The client identifier rather than the UUID selects whose secret is replaced.
func (r *ClientRegistry) RotateSecretByClientID(clientID string, omitSessions ...string) (*Node, error) {
	if clientID == "" {
		return nil, ErrNotFound
	}

	c := entity.FindClientByUID(clientID)

	// The lookup reports deleted records too, and rotating writes the new hash before the
	// record is saved, so a retired one is refused before anything is replaced.
	if c.Deleted() {
		return nil, ErrNotFound
	}

	// Generate and persist new secret (hashed in passwords).
	secret, err := c.NewSecret()
	if err != nil {
		return nil, err
	}

	// Update rotation timestamp in data.
	data := c.GetData()
	data.RotatedAt = time.Now().UTC().Format(time.RFC3339)
	c.SetData(data)
	if err := c.Save(); err != nil {
		return nil, err
	}

	// Access tokens issued with the previous secret stay valid until revoked.
	c.RevokeSessions(omitSessions)

	n := toNode(c)
	n.ClientSecret = secret // plaintext only in-memory for response composition

	return n, nil
}
