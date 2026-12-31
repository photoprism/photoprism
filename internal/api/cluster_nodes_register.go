package api

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/auth/oidc"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity/track"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/internal/service/cluster"
	"github.com/photoprism/photoprism/internal/service/cluster/provisioner"
	reg "github.com/photoprism/photoprism/internal/service/cluster/registry"
	"github.com/photoprism/photoprism/internal/service/cluster/theme"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/http/dns"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/http/scheme"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// ClusterNodesRegister registers the Portal-only node registration endpoint.
//
//	@Summary	registers a node, provisions DB credentials, and issues ClientSecret
//	@Id			ClusterNodesRegister
//	@Tags		Cluster
//	@Accept		json
//	@Produce	json
//	@Param		request								body		object	true	"registration payload (NodeName required; optional: NodeRole, Labels, AdvertiseUrl, SiteUrl, AllowGroups, AllowGroupRoles, DefaultRoleGroups, GroupsFullView, AppName, AppVersion, Theme, NodeUUID, RotateDatabase, RotateSecret). New-node joins require the Bearer join token. Existing-node mutations require a Bearer OAuth access token that belongs to the same node client."
//	@Success	200,201								{object}	cluster.RegisterResponse
//	@Failure	400,401,403,404,409,413,429,500,503	{object}	i18n.Response
//	@Router		/api/v1/cluster/nodes/register [post]
func ClusterNodesRegister(router *gin.RouterGroup) {
	router.POST("/cluster/nodes/register", func(c *gin.Context) {
		// Prevent CDNs from caching this endpoint.
		if header.IsCdn(c.Request) {
			AbortNotFound(c)
			return
		}

		conf := get.Config()

		// Must be a portal.
		if !conf.Portal() {
			AbortFeatureDisabled(c)
			return
		}

		// Don't cache requests to this endpoint.
		c.Header(header.CacheControl, header.CacheControlNoStore)

		// Rate limit by IP (reuse existing limiter).
		clientIp := ClientIP(c)
		r := limiter.Auth.Request(clientIp)

		if r.Reject() {
			event.RateLimitExceeded(clientIp, "cluster register")
			limiter.AbortJSON(c)
			return
		}

		// Optional IP-based allowance via ClusterCIDR.
		if cidr := strings.TrimSpace(conf.ClusterCIDR()); cidr != "" {
			if !clusterCIDRAllowsClientIP(cidr, clientIp) {
				// A valid join token is audited as a warning, other requests at debug level.
				if clusterJoinTokenValid(c, conf.JoinToken()) {
					event.AuditWarn([]string{clientIp, string(acl.ResourceCluster), "register", "client ip outside cluster-cidr", status.Denied})
				} else {
					event.AuditDebug([]string{clientIp, string(acl.ResourceCluster), "register", "client ip outside cluster-cidr", status.Denied})
				}

				r.Success() // Return reserved tokens before aborting.
				AbortUnauthorized(c)
				return
			}
		}

		// Parse request.
		var req cluster.RegisterRequest

		LimitRequestBodyBytes(c, MaxClusterRegisterBytes)

		if err := c.ShouldBindJSON(&req); err != nil {
			if IsRequestBodyTooLarge(err) {
				event.AuditWarn([]string{clientIp, string(acl.ResourceCluster), "register", "request too large", status.Error(err)})
				AbortRequestTooLarge(c, i18n.ErrBadRequest)
				return
			}

			event.AuditWarn([]string{clientIp, string(acl.ResourceCluster), "register", "invalid form", status.Error(err)})
			AbortBadRequest(c)
			return
		}

		appName := clean.TypeUnicode(req.AppName)
		appVersion := clean.TypeUnicode(req.AppVersion)
		nodeTheme := clean.TypeUnicode(req.Theme)

		name := clean.DNSLabel(req.NodeName)

		// Enforce DNS label semantics for node names: lowercase [a-z0-9-], 1–32, start/end alnum.
		if name == "" || len(name) > 32 || name[0] == '-' || name[len(name)-1] == '-' {
			event.AuditWarn([]string{clientIp, string(acl.ResourceCluster), "register", "invalid name", status.Failed})
			AbortBadRequest(c)
			return
		}

		for i := 0; i < len(name); i++ {
			b := name[i]
			if b != '-' && (b < 'a' || b > 'z') && (b < '0' || b > '9') {
				event.AuditWarn([]string{clientIp, string(acl.ResourceCluster), "register", "invalid name chars", status.Failed})
				AbortBadRequest(c)
				return
			}
		}

		// Validate advertise URL if provided (http/https allowed for intra-cluster routing).
		if u := strings.TrimSpace(req.AdvertiseUrl); u != "" {
			if !validateAdvertiseURL(u) {
				event.AuditWarn([]string{clientIp, string(acl.ResourceCluster), "register", "invalid advertise url", status.Failed})
				AbortBadRequest(c)
				return
			}
		}

		// Validate site URL if provided (https required for non-local domains).
		if su := strings.TrimSpace(req.SiteUrl); su != "" {
			if !validateSiteURL(su) {
				event.AuditWarn([]string{clientIp, string(acl.ResourceCluster), "register", "invalid site url", status.Failed})
				AbortBadRequest(c)
				return
			}
		}

		// Sanitize requested NodeUUID; generation happens later depending on path (existing vs new).
		requestedUUID := rnd.SanitizeUUID(req.NodeUUID)

		if req.NodeUUID != "" && !rnd.IsCanonicalUUID(requestedUUID) {
			event.AuditWarn([]string{clientIp, string(acl.ResourceCluster), "register", "invalid node uuid", status.Failed})
			AbortBadRequest(c)
			return
		}

		// Registry (client-backed).
		regy, err := reg.NewClientRegistryWithConfig(conf)

		if err != nil {
			event.AuditErr([]string{clientIp, string(acl.ResourceCluster), "register", status.Error(err)})
			AbortUnexpectedError(c)
			return
		}

		portalTheme := ""
		if t, err := theme.DetectVersion(conf.PortalThemePath()); err == nil {
			portalTheme = t
		}

		// Join token is only valid in Authorization Bearer format for first-time joins.
		joinTokenValid := clusterJoinTokenValid(c, conf.JoinToken())

		// Resolve existing node by requested name before selecting auth mode.
		existingNode, _ := regy.FindByName(name)
		node := existingNode

		// authSessionID is the access token of an existing-node request, which a secret rotation keeps.
		var authSessionID string
		var authSession *entity.Session

		// Existing-name requests are mutation paths and require node OAuth ownership.
		if existingNode != nil {
			// A valid join token must never mutate an existing node registration.
			if joinTokenValid {
				r.Success()
				event.AuditWarn([]string{clientIp, string(acl.ResourceCluster), "node", "%s", "join token cannot mutate existing node", status.Denied}, clean.Log(name))
				c.JSON(http.StatusConflict, gin.H{"error": registerNameConflictError(name)})
				return
			}

			s := Auth(c, acl.ResourceCluster, acl.ActionUpdateOwn)

			switch {
			case s.Abort(c):
				return
			case !s.IsClient() || s.ClientUID == "":
				event.AuditWarn([]string{clientIp, string(acl.ResourceCluster), "node", "%s", "register mutation requires client token", status.Denied}, clean.Log(name))
				AbortUnauthorized(c)
				return
			case s.ClientUID != existingNode.ClientID:
				event.AuditWarn([]string{clientIp, string(acl.ResourceCluster), "node", "%s", "name claimed by different client", status.Denied}, clean.Log(name))
				c.JSON(http.StatusConflict, gin.H{"error": registerNameConflictError(name)})
				return
			}

			authSession, authSessionID = s, s.ID

			// Only a node client registers a node, and the registry shares its name space
			// with ordinary OAuth clients.
			if role := cluster.NormalizeNodeRole(existingNode.Role); role != cluster.RoleInstance && role != cluster.RoleService {
				event.AuditWarn([]string{clientIp, string(acl.ResourceCluster), "node", "%s", "client role not allowed", status.Denied}, clean.Log(name))
				AbortForbidden(c)
				return
			}
		} else if !joinTokenValid {
			// Without a valid join token, only an authenticated node client may
			// mutate its own registration under a new (currently unused) name.
			s := Auth(c, acl.ResourceCluster, acl.ActionUpdateOwn)

			if s.Abort(c) {
				return
			}

			if !s.IsClient() || s.ClientUID == "" {
				event.AuditWarn([]string{clientIp, string(acl.ResourceCluster), "register", "invalid join token", status.Denied})
				r.Success()
				AbortUnauthorized(c)
				return
			}

			owner, findErr := regy.FindByClientID(s.ClientUID)

			if findErr != nil || owner == nil {
				event.AuditWarn([]string{clientIp, string(acl.ResourceCluster), "register", "client token is not a registered node", status.Denied})
				AbortUnauthorized(c)
				return
			}

			role := cluster.NormalizeNodeRole(owner.Role)

			if role != cluster.RoleInstance && role != cluster.RoleService {
				event.AuditWarn([]string{clientIp, string(acl.ResourceCluster), "register", "client token role not allowed", status.Denied})
				AbortUnauthorized(c)
				return
			}

			node = owner
			authSession, authSessionID = s, s.ID
		}

		// Existing-node mutation path (including node-owned rename to an unused name).
		if node != nil {
			// Identifier changes are audited once the write lands, so a denied or failed
			// request does not report an update it never persisted.
			renamedFrom := ""

			if oldName := node.Name; oldName != "" && oldName != name {
				node.Name = name
				renamedFrom = oldName
			}

			if req.AdvertiseUrl != "" {
				node.AdvertiseUrl = req.AdvertiseUrl
			}
			if req.Labels != nil {
				node.Labels = req.Labels
			}
			if s := normalizeSiteURL(req.SiteUrl); s != "" {
				node.SiteUrl = s
			}
			if dn := clean.TypeUnicode(req.DisplayName); dn != "" {
				// Instance-reported name; NameSrc defaults to SrcAuto ("").
				node.DisplayName = dn
			}
			if appName != "" {
				node.AppName = appName
			}
			if appVersion != "" {
				node.AppVersion = appVersion
			}
			if nodeTheme != "" {
				node.Theme = nodeTheme
			}

			applyRequestGroupConfig(node, &req)

			uuidChangedFrom, uuidAssigned := "", false

			if requestedUUID != "" && requestedUUID != node.UUID {
				if nodeUUIDClaimedBy(requestedUUID, node.ClientID) {
					event.AuditWarn([]string{clientIp, string(acl.ResourceCluster), "client %s", "node", "%s", "uuid %s registered to a different client", status.Denied}, clean.Log(node.ClientID), clean.Log(name), clean.Log(requestedUUID))
					AbortForbidden(c)
					return
				}

				uuidChangedFrom = node.UUID
				node.UUID = requestedUUID
			} else if node.UUID == "" {
				node.UUID = rnd.UUIDv7()
				uuidAssigned = true
			}

			client := track.Client(ActivityActor(c, authSession), node.ClientID)
			defer func() { client.Record(c.Writer.Status()) }()

			if putErr := regy.Put(node); putErr != nil {
				if errors.Is(putErr, reg.ErrIdentifierMismatch) {
					event.AuditWarn([]string{clientIp, string(acl.ResourceCluster), "client %s", "node", "%s", "uuid %s registered to a different client", status.Denied}, clean.Log(node.ClientID), clean.Log(name), clean.Log(node.UUID))
					c.JSON(http.StatusConflict, gin.H{"error": registerUUIDConflictError(node.UUID)})
					return
				}

				event.AuditErr([]string{clientIp, string(acl.ResourceCluster), "node", "%s", "persist", status.Error(putErr)}, clean.Log(name))
				AbortUnexpectedError(c)
				return
			}

			if renamedFrom != "" {
				event.AuditInfo([]string{clientIp, string(acl.ResourceCluster), "node", "%s", "change name old %s new %s", status.Updated}, clean.Log(name), clean.Log(renamedFrom), clean.Log(name))
			}

			switch {
			case uuidChangedFrom != "":
				event.AuditInfo([]string{clientIp, string(acl.ResourceCluster), "node", "%s", "change uuid old %s new %s", status.Updated}, clean.Log(name), clean.Log(uuidChangedFrom), clean.Log(node.UUID))
			case uuidAssigned:
				event.AuditInfo([]string{clientIp, string(acl.ResourceCluster), "node", "%s", "assign uuid %s", status.Created}, clean.Log(name), clean.Log(node.UUID))
			}

			var respSecret *cluster.RegisterSecrets

			var creds provisioner.Credentials
			haveCreds := false
			shouldProvisionDB := req.RotateDatabase

			if shouldProvisionDB {
				var credsErr error

				creds, _, credsErr = provisioner.EnsureCredentials(c, conf, node.UUID, node.Name, req.RotateDatabase)

				if credsErr != nil {
					event.AuditWarn([]string{clientIp, string(acl.ResourceCluster), "node", "%s", "ensure database", status.Error(credsErr)}, clean.Log(name))
					recordIncompleteDatabase(clientIp, regy, node, creds, credsErr)
					code, reason := registerProvisionError(credsErr)
					c.JSON(code, gin.H{"error": reason})
					return
				}

				haveCreds = true

				if node.Database == nil {
					node.Database = &cluster.NodeDatabase{}
				}

				node.Database.Name = creds.Name
				node.Database.User = creds.User
				node.Database.Driver = creds.Driver

				if creds.RotatedAt != "" {
					node.Database.RotatedAt = creds.RotatedAt
				}

				if putErr := regy.Put(node); putErr != nil {
					event.AuditErr([]string{clientIp, string(acl.ResourceCluster), "node", "%s", "persist", status.Error(putErr)}, clean.Log(name))
					AbortUnexpectedError(c)
					return
				}

				if req.RotateDatabase {
					event.AuditInfo([]string{clientIp, string(acl.ResourceCluster), "node", "%s", "rotate database", status.Succeeded}, clean.Log(name))
				}
			}

			// The secret is rotated last, so a failed database step leaves the current one valid.
			if req.RotateSecret {
				if node, err = regy.RotateSecretByClientID(node.ClientID, authSessionID); err != nil {
					event.AuditErr([]string{clientIp, string(acl.ResourceCluster), "node", "%s", "rotate secret", status.Error(err)}, clean.Log(name))
					AbortUnexpectedError(c)
					return
				}

				respSecret = &cluster.RegisterSecrets{ClientSecret: node.ClientSecret, RotatedAt: node.RotatedAt}
				event.AuditInfo([]string{clientIp, string(acl.ResourceCluster), "node", "%s", "rotate secret", status.Succeeded}, clean.Log(name))
			}

			resp := cluster.RegisterResponse{
				UUID:               conf.ClusterUUID(),
				ClusterCIDR:        conf.ClusterCIDR(),
				Node:               reg.BuildClusterNode(*node, reg.NodeOptsForSelf()),
				Secrets:            respSecret,
				JWKSUrl:            buildJWKSURL(conf),
				PortalLoginUrl:     buildPortalLoginURL(conf),
				PortalOIDCIssuer:   buildPortalOIDCIssuer(conf),
				AlreadyRegistered:  true,
				AlreadyProvisioned: node.Database != nil && node.Database.Name != "",
			}

			if portalTheme != "" {
				resp.Theme = portalTheme
				log.Debugf("cluster: reporting portal theme hint %s for instance %s", clean.Log(portalTheme), clean.Log(name))
			}

			if node.Database != nil {
				driver := node.Database.Driver
				if driver == "" {
					driver = provisioner.DatabaseDriver
				}
				resp.Database = cluster.RegisterDatabase{Host: provisioner.DatabaseHost, Port: provisioner.DatabasePort, Name: node.Database.Name, User: node.Database.User, Driver: driver, RotatedAt: node.Database.RotatedAt}
			}

			if req.RotateDatabase && haveCreds {
				resp.Database.Password = creds.Password
				resp.Database.DSN = creds.DSN
				resp.Database.RotatedAt = creds.RotatedAt
			}

			event.AuditInfo([]string{clientIp, string(acl.ResourceCluster), "node", "%s", status.Confirmed}, clean.Log(name))
			c.JSON(http.StatusOK, resp)
			return
		}

		if !joinTokenValid {
			event.AuditWarn([]string{clientIp, string(acl.ResourceCluster), "register", "invalid join token", status.Denied})
			r.Success()
			AbortUnauthorized(c)
			return
		}

		// A join token admits a new node, so a UUID that already belongs to a registration
		// is refused.
		if nodeUUIDClaimedBy(requestedUUID, "") {
			event.AuditWarn([]string{clientIp, string(acl.ResourceCluster), "register", "%s", "uuid %s already registered", status.Denied}, clean.Log(name), clean.Log(requestedUUID))
			c.JSON(http.StatusConflict, gin.H{"error": registerUUIDConflictError(requestedUUID)})
			return
		}

		// A join creates an OAuth client, so the role it may carry is limited to the node
		// roles rather than taken from the request.
		nodeRole := cluster.RoleInstance

		if strings.TrimSpace(req.NodeRole) != "" {
			switch role := cluster.NormalizeNodeRole(req.NodeRole); role {
			case cluster.RoleInstance, cluster.RoleService:
				nodeRole = role
			default:
				event.AuditWarn([]string{clientIp, string(acl.ResourceCluster), "register", "%s", "node role not allowed", status.Denied}, clean.Log(name))
				AbortBadRequest(c)
				return
			}
		}

		// New node (client UID will be generated in registry.Create).
		n := &reg.Node{
			Node: cluster.Node{
				Name:       name,
				Role:       nodeRole,
				UUID:       requestedUUID,
				Labels:     req.Labels,
				AppName:    appName,
				AppVersion: appVersion,
				Theme:      nodeTheme,
			},
		}

		if n.UUID == "" {
			n.UUID = rnd.UUIDv7()
		}

		// Derive a sensible default advertise URL when not provided by the client.
		if req.AdvertiseUrl != "" {
			n.AdvertiseUrl = req.AdvertiseUrl
		} else if d := conf.ClusterDomain(); d != "" {
			n.AdvertiseUrl = "https://" + name + "." + d
		}

		if s := normalizeSiteURL(req.SiteUrl); s != "" {
			n.SiteUrl = s
		}

		if dn := clean.TypeUnicode(req.DisplayName); dn != "" {
			// Instance-reported name; NameSrc defaults to SrcAuto ("").
			n.DisplayName = dn
		}

		applyRequestGroupConfig(n, &req)

		// Generate node secret (must satisfy client secret format for entity.Client).
		n.ClientSecret = rnd.ClientSecret()
		n.RotatedAt = nowRFC3339()

		// The database is recorded before it is created, so the registry names any database that may exist.
		shouldProvisionDB := req.RotateDatabase
		var creds provisioner.Credentials
		dbIncomplete := false

		// Deferred, so that a registration which is removed again is not recorded, and one that remains after an error is.
		defer func() { track.RecordNewClient(ActivityActor(c, nil), n.ClientID, c.Writer.Status()) }()

		if err = createJoiningNode(conf, regy, n, shouldProvisionDB); err != nil {
			if errors.Is(err, provisioner.ErrUnsupportedDriver) || errors.Is(err, provisioner.ErrNotConfigured) {
				event.AuditWarn([]string{clientIp, string(acl.ResourceCluster), "register", "ensure database", "node %s", status.Error(err)}, clean.Log(name))
				code, reason := registerProvisionError(err)
				c.JSON(code, gin.H{"error": reason})
				return
			} else if errors.Is(err, reg.ErrIdentifierMismatch) {
				event.AuditWarn([]string{clientIp, string(acl.ResourceCluster), "register", "%s", "uuid %s already registered", status.Denied}, clean.Log(name), clean.Log(n.UUID))
				c.JSON(http.StatusConflict, gin.H{"error": registerUUIDConflictError(n.UUID)})
				return
			}

			event.AuditErr([]string{clientIp, string(acl.ResourceCluster), "register", "persist", status.Error(err)})
			AbortUnexpectedError(c)
			return
		}

		// Force rotation at the create path to return a password.
		if shouldProvisionDB {
			if creds, _, err = provisioner.EnsureCredentials(c, conf, n.UUID, name, true); err == nil {
				n.Database.RotatedAt = creds.RotatedAt
				persistJoinedDatabase(clientIp, regy, n)
			} else if errors.Is(err, provisioner.ErrIncomplete) {
				// The node can complete the database it is registered with later.
				event.AuditWarn([]string{clientIp, string(acl.ResourceCluster), "register", "ensure database", "node %s", status.Error(err)}, clean.Log(name))
				dbIncomplete = true
			} else {
				// No database was created, so the registration is removed and the node may retry.
				event.AuditWarn([]string{clientIp, string(acl.ResourceCluster), "register", "ensure database", "node %s", status.Error(err)}, clean.Log(name))
				purgeJoinedNode(clientIp, n)
				code, reason := registerProvisionError(err)
				c.JSON(code, gin.H{"error": reason})
				return
			}
		}

		resp := cluster.RegisterResponse{
			UUID:               conf.ClusterUUID(),
			ClusterCIDR:        conf.ClusterCIDR(),
			Node:               reg.BuildClusterNode(*n, reg.NodeOptsForSelf()),
			Secrets:            &cluster.RegisterSecrets{ClientSecret: n.ClientSecret, RotatedAt: n.RotatedAt},
			JWKSUrl:            buildJWKSURL(conf),
			PortalLoginUrl:     buildPortalLoginURL(conf),
			PortalOIDCIssuer:   buildPortalOIDCIssuer(conf),
			AlreadyRegistered:  false,
			AlreadyProvisioned: shouldProvisionDB && !dbIncomplete,
		}

		if portalTheme != "" {
			resp.Theme = portalTheme
			log.Debugf("cluster: portal theme hint %s for instance %s", clean.Log(portalTheme), clean.Log(name))
		}

		// If DB provisioning is skipped, leave Database fields zero-value. An incomplete database is
		// reported without its name and user, which clients save only together with a password.
		if dbIncomplete {
			resp.Database = cluster.RegisterDatabase{Host: provisioner.DatabaseHost, Port: provisioner.DatabasePort, Driver: creds.Driver, Incomplete: true}
		} else if shouldProvisionDB {
			resp.Database = cluster.RegisterDatabase{Host: provisioner.DatabaseHost, Port: provisioner.DatabasePort, Name: creds.Name, User: creds.User, Driver: creds.Driver, Password: creds.Password, DSN: creds.DSN, RotatedAt: creds.RotatedAt}
		}

		event.AuditInfo([]string{clientIp, string(acl.ResourceCluster), "node", "%s", status.Joined}, clean.Log(name))
		c.JSON(http.StatusCreated, resp)
	})
}

// normalizeSiteURL validates and normalizes a site URL for storage.
// Rules: require http/https scheme, non-empty host, <=255 chars; lowercase host.
func normalizeSiteURL(u string) string {
	u = strings.TrimSpace(u)

	if u == "" {
		return ""
	}

	if len(u) > 255 {
		return ""
	}

	parsed, err := url.Parse(u)

	if err != nil {
		return ""
	}

	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return ""
	}

	if parsed.Host == "" {
		return ""
	}

	parsed.Host = strings.ToLower(parsed.Host)

	return parsed.String()
}

// validateAdvertiseURL checks that the URL is absolute with a host and scheme.
// HTTP and HTTPS are both allowed to support internal cluster traffic.
func validateAdvertiseURL(u string) bool {
	parsed, err := url.Parse(strings.TrimSpace(u))

	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return false
	}

	switch parsed.Scheme {
	case "http", "https":
		return true
	default:
		return false
	}
}

func buildJWKSURL(conf *config.Config) string {
	if conf == nil {
		return "/.well-known/jwks.json"
	}

	path := conf.BaseUri("/.well-known/jwks.json")

	if path == "" {
		path = "/.well-known/jwks.json"
	}

	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}

	site := strings.TrimRight(conf.SiteUrl(), "/")

	if site == "" {
		return path
	}

	return site + path
}

// validateSiteURL checks that the URL is absolute with a host and scheme, and carries no user info, query or
// fragment. HTTPS is required for non-local hosts; HTTP is only allowed for loopback or cluster-internal
// service domains.
func validateSiteURL(u string) bool {
	return validateClusterURL(u, false)
}

// validateClusterURL accepts an absolute HTTPS URL, or HTTP for a loopback or cluster-internal host, that
// carries no user info or fragment, and no query unless allowQuery is set.
func validateClusterURL(u string, allowQuery bool) bool {
	u = strings.TrimSpace(u)
	parsed, err := url.Parse(u)

	if err != nil || parsed.Scheme == "" || parsed.Hostname() == "" || parsed.User != nil || strings.Contains(u, "#") {
		return false
	} else if !allowQuery && (parsed.RawQuery != "" || parsed.ForceQuery) {
		return false
	}

	switch parsed.Scheme {
	case "https":
		return true
	case "http":
		host := strings.ToLower(parsed.Hostname())
		return dns.IsLoopbackHost(host) || isClusterServiceHost(host)
	default:
		return false
	}
}

// applyRequestGroupConfig copies the declared group admission config from the request to the node,
// normalizing identifiers, dropping unsupported roles, and admitting DefaultRoleGroups with the role
// default. The source node lets the registry keep an admin override, except for the role default, and
// clear declared values that are no longer sent.
func applyRequestGroupConfig(n *reg.Node, req *cluster.RegisterRequest) {
	n.AllowGroups = oidc.MergeGroups(req.AllowGroups)
	n.AllowGroupRoles = sanitizeAllowGroupRoles(req.AllowGroupRoles)

	// The role of these groups is managed by the instance, unless it also declares a specific one.
	var defaults []string

	for _, group := range oidc.MergeGroups(req.DefaultRoleGroups) {
		if _, found := n.AllowGroupRoles[group]; !found {
			defaults = append(defaults, group)
		}
	}

	if len(defaults) > 0 {
		n.AllowGroups = oidc.MergeGroups(n.AllowGroups, defaults)

		if n.AllowGroupRoles == nil {
			n.AllowGroupRoles = make(map[string]string, len(defaults))
		}

		for _, group := range defaults {
			n.AllowGroupRoles[group] = acl.RoleDefault.String()
		}
	}

	if req.GroupsFullView {
		v := true
		n.GroupsFullView = &v
	} else {
		n.GroupsFullView = nil
	}

	n.GroupsSrc = entity.ClientGroupsSrcNode
}

// sanitizeAllowGroupRoles normalizes an instance-declared group → role mapping,
// dropping malformed keys and non-instance roles instead of failing the
// registration — declarative env config must not turn a typo into a boot loop.
func sanitizeAllowGroupRoles(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}

	out := make(map[string]string, len(in))

	for group, roleName := range in {
		g := oidc.NormalizeGroupID(group)

		if g == "" {
			continue
		}

		role, ok := acl.ClusterInstanceRole(roleName)

		if !ok {
			continue
		}

		out[g] = role.String()
	}

	if len(out) == 0 {
		return nil
	}

	return out
}

// buildPortalLoginURL returns the Portal's browser-facing login page URL
// (SiteUrl origin + login route) reported to nodes at registration, so an
// instance can land cluster sign-outs on the Portal login without pinning a
// return_to. A custom absolute LoginUri is returned as-is.
func buildPortalLoginURL(conf *config.Config) string {
	if conf == nil {
		return ""
	}

	path := conf.LoginUri()

	if strings.Contains(path, "://") {
		return path
	}

	origin := scheme.OriginURL(conf.SiteUrl())

	if origin == "" {
		return ""
	}

	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}

	return strings.TrimRight(origin, "/") + path
}

// buildPortalOIDCIssuer returns the Portal's OIDC issuer as published in discovery, or an empty string if
// instances cannot use it.
func buildPortalOIDCIssuer(conf *config.Config) string {
	if conf == nil {
		return ""
	}

	if iss, ok := config.ValidOIDCIssuer(conf.PortalOIDCIssuer()); ok {
		return iss
	}

	return ""
}

// normalizeRedirectURIs validates each entry and returns a deduplicated slice.
// nil in = nil out ("no change"); non-nil in = non-nil out (replaces the persisted set).
func normalizeRedirectURIs(in []string) ([]string, error) {
	if in == nil {
		return nil, nil
	}

	out := make([]string, 0, len(in))
	seen := make(map[string]struct{}, len(in))

	for _, raw := range in {
		uri := strings.TrimSpace(raw)
		if uri == "" {
			continue
		}
		if !validateRedirectURI(uri) {
			return nil, fmt.Errorf("invalid redirect uri: %s", clean.Log(uri))
		}
		if _, dup := seen[uri]; dup {
			continue
		}
		seen[uri] = struct{}{}
		out = append(out, uri)
	}

	return out, nil
}

// validateRedirectURI accepts HTTPS or loopback / cluster-internal HTTP, with a host and neither user info nor
// a fragment. A query is allowed, since a registered callback may carry one.
func validateRedirectURI(u string) bool {
	return validateClusterURL(u, true)
}

// isClusterServiceHost reports whether the host refers to a cluster-internal
// service DNS name so that HTTP can be permitted for intra-cluster traffic.
func isClusterServiceHost(host string) bool {
	host = strings.TrimSuffix(host, ".")

	if host == "" {
		return false
	}

	// Allow cluster internal service hosts.
	if strings.HasSuffix(host, ".svc") || strings.Contains(host, ".svc.") {
		return true
	}

	// Allow hosts with .local or .internal domain.
	if strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return true
	}

	return false
}

// clusterJoinTokenValid reports whether the request carries the configured join token as Bearer token.
func clusterJoinTokenValid(c *gin.Context, joinToken string) bool {
	expected := strings.TrimSpace(joinToken)
	bearer := header.BearerToken(c)

	return expected != "" && bearer != "" && subtle.ConstantTimeCompare([]byte(expected), []byte(bearer)) == 1
}

// clusterCIDRAllowsClientIP reports whether clientIP is within the configured cidr.
func clusterCIDRAllowsClientIP(cidr, clientIP string) bool {
	return cluster.CIDRsContain(cidr, clientIP)
}

// registerNameConflictError returns a clear operator-facing conflict message.
func registerNameConflictError(name string) string {
	return fmt.Sprintf(
		"node name %q is already registered; delete the stale registration first and retry join",
		clean.DNSLabel(name),
	)
}

// registerUUIDConflictError returns a clear operator-facing conflict message.
func registerUUIDConflictError(uuid string) string {
	return fmt.Sprintf(
		"node uuid %q is already registered; delete the stale registration before retrying",
		clean.Log(uuid),
	)
}

// registerProvisionError returns the status and generic reason reported for a failed database provisioning.
// Configuration errors are a conflict, while other failures may be retried.
func registerProvisionError(err error) (int, string) {
	switch {
	case errors.Is(err, provisioner.ErrUnsupportedDriver):
		return http.StatusConflict, "database auto-provisioning is not supported by the portal database configuration"
	case errors.Is(err, provisioner.ErrNotConfigured):
		return http.StatusConflict, "database auto-provisioning is not configured on the portal"
	default:
		return http.StatusServiceUnavailable, "database provisioning failed; check the portal logs"
	}
}

// createJoiningNode registers a joining node, with the database it will be provisioned before any statement
// runs, so the registry names every database that may exist. A configuration that cannot provision is refused first.
func createJoiningNode(conf *config.Config, regy *reg.ClientRegistry, n *reg.Node, provisionDB bool) error {
	if provisionDB {
		if err := provisioner.CheckConfig(); err != nil {
			return err
		}

		dbName, dbUser, _ := provisioner.GenerateCredentials(conf, n.UUID, n.Name)
		n.Database = &cluster.NodeDatabase{Name: dbName, User: dbUser, Driver: strings.ToLower(provisioner.DatabaseDriver)}
	}

	return regy.Create(n)
}

// persistJoinedDatabase saves the rotation time of a newly provisioned database. The registry already
// names the database, so a failure is recorded without failing the join.
func persistJoinedDatabase(clientIp string, regy *reg.ClientRegistry, n *reg.Node) {
	secret := n.ClientSecret
	n.ClientSecret = ""
	defer func() { n.ClientSecret = secret }()

	if err := regy.Put(n); err != nil {
		event.AuditErr([]string{clientIp, string(acl.ResourceCluster), "node", "%s", "persist database", status.Error(err)}, clean.Log(n.Name))
	}
}

// purgeJoinedNode removes the registration a failed first join created, so its name and UUID remain free.
func purgeJoinedNode(clientIp string, n *reg.Node) {
	if n == nil || n.ClientID == "" {
		return
	}

	if err := entity.FindClientByUID(n.ClientID).Purge(); err != nil {
		event.AuditErr([]string{clientIp, string(acl.ResourceCluster), "node", "%s", "remove registration", status.Error(err)}, clean.Log(n.Name))
	}
}

// recordIncompleteDatabase stores the database of an incomplete provisioning with a node that records none,
// so removing the node also removes it.
func recordIncompleteDatabase(clientIp string, regy *reg.ClientRegistry, node *reg.Node, creds provisioner.Credentials, err error) {
	if node == nil || !errors.Is(err, provisioner.ErrIncomplete) {
		return
	}

	if _, putErr := regy.RecordDatabase(node, cluster.NodeDatabase{Name: creds.Name, User: creds.User, Driver: creds.Driver}); putErr != nil {
		event.AuditErr([]string{clientIp, string(acl.ResourceCluster), "node", "%s", "record database %s", status.Error(putErr)}, clean.Log(node.Name), clean.Log(creds.Name))
	}
}

// nodeUUIDClaimedBy reports whether a node UUID is registered to a different client.
// The UUID names a registration rather than proving ownership of one, so a request may carry
// only an unassigned value or its own. The column is not unique, so every match is checked.
func nodeUUIDClaimedBy(uuid, clientID string) bool {
	if uuid == "" {
		return false
	}

	for _, c := range entity.FindClientsByNodeUUID(uuid) {
		if c.ClientUID != clientID {
			return true
		}
	}

	return false
}
