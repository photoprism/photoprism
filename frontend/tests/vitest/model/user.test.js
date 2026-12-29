import { describe, it, expect, afterEach } from "vitest";
import "../fixtures";
import User from "model/user";
import File from "model/file";
import Config from "common/config";
import StorageShim from "node-storage-shim";
import { $config, $session } from "app/session";

const defaultConfig = new Config(new StorageShim(), window.__CONFIG__);

describe("model/user", () => {
  it("should get handle", () => {
    const values = {
      ID: 5,
      Name: "max",
      DisplayName: "Max Last",
      Email: "test@test.com",
      Role: "admin",
    };

    const user = new User(values);
    const result = user.getHandle();
    expect(result).toBe("max");

    const values2 = {
      ID: 6,
      Name: "",
      DisplayName: "",
      Email: "test@test.com",
      Role: "admin",
    };

    const user2 = new User(values2);
    const result2 = user2.getHandle();
    expect(result2).toBe("");
  });

  it("should get default base path", () => {
    const values = {
      ID: 5,
      Name: "max",
      DisplayName: "Max Last",
      Email: "test@test.com",
      Role: "admin",
    };

    const user = new User(values);
    const result = user.defaultBasePath();
    expect(result).toBe("users/max");

    const values2 = {
      ID: 6,
      Name: "",
      DisplayName: "",
      Email: "test@test.com",
      Role: "admin",
    };

    const user2 = new User(values2);
    const result2 = user2.defaultBasePath();
    expect(result2).toBe("");
  });

  it("should get display name", () => {
    const values = {
      ID: 5,
      Name: "max",
      DisplayName: "Max Last",
      Email: "test@test.com",
      Role: "admin",
    };

    const user = new User(values);
    const result = user.getDisplayName();
    expect(result).toBe("Max Last");

    const values2 = {
      ID: 6,
      Name: "",
      DisplayName: "",
      Email: "test@test.com",
      Role: "admin",
    };

    const user2 = new User(values2);
    const result2 = user2.getDisplayName();
    expect(result2).toBe("Unknown");

    const values3 = {
      ID: 7,
      Name: "",
      DisplayName: "",
      Email: "test@test.com",
      Role: "admin",
      Details: {
        NickName: "maxi",
        GivenName: "Maximilian",
      },
    };

    const user3 = new User(values3);
    const result3 = user3.getDisplayName();
    expect(result3).toBe("maxi");

    const values4 = {
      ID: 8,
      Name: "",
      DisplayName: "",
      Email: "test@test.com",
      Role: "admin",
      Details: {
        NickName: "",
        GivenName: "Maximilian",
      },
    };

    const user4 = new User(values4);
    const result4 = user4.getDisplayName();
    expect(result4).toBe("Maximilian");
  });

  it("should get account info", () => {
    const values = {
      ID: 5,
      Name: "max",
      DisplayName: "Max Last",
      Email: "test@test.com",
      Role: "admin",
    };

    const user = new User(values);
    const result = user.getAccountInfo();
    expect(result).toBe("max");

    const values2 = {
      ID: 6,
      Name: "",
      DisplayName: "",
      Email: "test@test.com",
      Role: "admin",
    };

    const user2 = new User(values2);
    const result2 = user2.getAccountInfo();
    expect(result2).toBe("test@test.com");

    const values3 = {
      ID: 7,
      Name: "",
      DisplayName: "",
      Email: "",
      Role: "admin",
    };

    const user3 = new User(values3);
    const result3 = user3.getAccountInfo();
    expect(result3).toBe("Admin");

    const values4 = {
      ID: 8,
      Name: "",
      DisplayName: "",
      Email: "",
      Role: "",
    };

    const user4 = new User(values4);
    const result4 = user4.getAccountInfo();
    expect(result4).toBe("Account");

    const values5 = {
      ID: 9,
      Name: "",
      DisplayName: "",
      Email: "",
      Role: "admin",
      Details: {
        JobTitle: "Developer",
      },
    };

    const user5 = new User(values5);
    const result5 = user5.getAccountInfo();
    expect(result5).toBe("Developer");
  });

  it("should get entity name", () => {
    const values = {
      ID: 5,
      Name: "max",
      DisplayName: "Max Last",
      Email: "test@test.com",
      Role: "admin",
    };

    const user = new User(values);
    const result = user.getEntityName();
    expect(result).toBe("Max Last");
  });

  it("should manage scope helpers", () => {
    const unrestricted = new User({ Scope: "*" });
    expect(unrestricted.hasScope()).toBe(false);
    expect(unrestricted.getScope()).toBe("*");

    const restricted = new User({ Scope: "photos:view" });
    expect(restricted.hasScope()).toBe(true);
    expect(restricted.getScope()).toBe("photos:view");
  });

  it("should get id", () => {
    const values = {
      ID: 5,
      Name: "max",
      DisplayName: "Max Last",
      Email: "test@test.com",
      Role: "admin",
    };

    const user = new User(values);
    const result = user.getId();
    expect(result).toBe(5);
  });

  it("should get model name", () => {
    const result = User.getModelName();
    expect(result).toBe("User");
  });

  it("should get collection resource", () => {
    const result = User.getCollectionResource();
    expect(result).toBe("users");
  });

  it("should get register form", async () => {
    const values = { ID: 52, Name: "max", DisplayName: "Max Last" };
    const user = new User(values);
    const result = await user.getRegisterForm();
    expect(result.definition.foo).toBe("register");
  });

  it("should get avatar url", async () => {
    const values = { ID: 52, Name: "max", DisplayName: "Max Last" };
    const user = new User(values);
    const result = await user.getAvatarURL();
    expect(result).toBe("/static/img/avatar/tile_500.jpg");

    const values2 = {
      ID: 53,
      Name: "max",
      DisplayName: "Max Last",
      Thumb: "91e6c374afb78b28a52d7b4fd4fd2ea861b87123",
    };
    const user2 = new User(values2);
    const result2 = await user2.getAvatarURL("tile_500", defaultConfig);
    expect(result2).toBe("/api/v1/t/91e6c374afb78b28a52d7b4fd4fd2ea861b87123/public/tile_500");
  });

  it("should upload avatar", async () => {
    const values = { ID: 52, Name: "max", DisplayName: "Max Last" };
    const user = new User(values);

    const values2 = {
      InstanceID: 5,
      UID: "ABC123",
      Hash: "54ghtfd",
      FileType: "jpg",
      MediaType: "image",
      Name: "1/2/IMG123.jpg",
      CreatedAt: "2012-07-08T14:45:39Z",
      UpdatedAt: "2012-07-08T14:45:39Z",
    };
    const file = new File(values2);

    const Files = [file];

    const response = await user.uploadAvatar(Files);
    expect(response.Thumb).toBe("abc");
    expect(response.ThumbSrc).toBe("manual");
  });

  it("should get profile form", async () => {
    const values = { ID: 53, Name: "max", DisplayName: "Max Last" };
    const user = new User(values);
    const result = await user.getProfileForm();
    expect(result.definition.foo).toBe("profile");
  });

  it("should return whether user is remote", async () => {
    const values = { ID: 52, Name: "max", DisplayName: "Max Last", AuthProvider: "local" };
    const user = new User(values);
    const result = await user.isRemote();
    expect(result).toBe(false);

    const values2 = { ID: 51, Name: "max", DisplayName: "Max Last", AuthProvider: "ldap" };
    const user2 = new User(values2);
    const result2 = await user2.isRemote();
    expect(result2).toBe(true);
  });

  it("should return auth info", async () => {
    const values = { ID: 50, Name: "max", DisplayName: "Max Last", AuthProvider: "oidc" };
    const user = new User(values);
    const result = await user.authInfo();
    expect(result).toBe("OIDC");

    const values2 = { ID: 52, Name: "max", DisplayName: "Max Last", AuthProvider: "oidc", AuthMethod: "session" };
    const user2 = new User(values2);
    const result2 = await user2.authInfo();
    expect(result2).toBe("OIDC (Session)");
  });

  it("should get change password", async () => {
    const values = {
      ID: 54,
      Name: "max",
      DisplayName: "Max Last",
      Email: "test@test.com",
      Role: "admin",
    };

    const user = new User(values);
    const result = await user.changePassword("old", "new");
    expect(result.new_password).toBe("new");
  });

  describe("removeAccount", () => {
    it("resolves to the response data of the delete request", async () => {
      const { Mock } = await import("../fixtures");
      const user = new User({ ID: 9, UID: "uqxetse3cy5eo9z9", Name: "remove-me" });
      let deleted = false;
      Mock.onDelete("api/v1/users/uqxetse3cy5eo9z9").reply(() => {
        deleted = true;
        return [200, { code: 200, message: "Account deleted", syncWarning: "revoke failed on 1 instance" }];
      });

      const data = await user.removeAccount();

      expect(deleted).toBe(true);
      expect(data.syncWarning).toBe("revoke failed on 1 instance");
      expect(data.message).toBe("Account deleted");

      Mock.resetHandlers();
    });
    it("resolves to an empty object without response data", async () => {
      const { Mock } = await import("../fixtures");
      const user = new User({ ID: 9, UID: "uqxetse3cy5eo9z7", Name: "no-body" });
      Mock.onDelete("api/v1/users/uqxetse3cy5eo9z7").reply(204);

      expect(await user.removeAccount()).toEqual({});

      Mock.resetHandlers();
    });
    it("rejects when the request fails", async () => {
      const { Mock } = await import("../fixtures");
      const user = new User({ ID: 9, UID: "uqxetse3cy5eo9z8", Name: "keep-me" });
      Mock.onDelete("api/v1/users/uqxetse3cy5eo9z8").reply(403, { error: "Permission denied" });

      await expect(user.removeAccount()).rejects.toBeDefined();

      Mock.resetHandlers();
    });
  });

  // A10 contract: isRemote / hasWebDAV must always return a Boolean, so a
  // `:disabled` binding to these methods never passes undefined / "" to a
  // Vuetify Boolean prop.
  describe("isRemote / hasWebDAV Boolean contract", () => {
    it("isRemote returns Boolean false when AuthProvider is missing", () => {
      const user = new User({ ID: 1, Name: "max" });
      const result = user.isRemote();
      expect(typeof result).toBe("boolean");
      expect(result).toBe(false);
    });
    it("isRemote returns Boolean false when AuthProvider is empty string", () => {
      const user = new User({ ID: 1, Name: "max", AuthProvider: "" });
      expect(typeof user.isRemote()).toBe("boolean");
      expect(user.isRemote()).toBe(false);
    });
    it("hasWebDAV returns Boolean false when WebDAV is missing", () => {
      const user = new User({ ID: 1, Name: "max", Role: "admin" });
      const result = user.hasWebDAV();
      expect(typeof result).toBe("boolean");
      expect(result).toBe(false);
    });
    it("hasWebDAV returns Boolean false when WebDAV is 0", () => {
      const user = new User({ ID: 1, Name: "max", Role: "admin", WebDAV: 0 });
      const result = user.hasWebDAV();
      expect(typeof result).toBe("boolean");
      expect(result).toBe(false);
    });
    it("hasWebDAV returns Boolean true when WebDAV is true and role permits", () => {
      const user = new User({ ID: 1, Name: "max", Role: "admin", WebDAV: true });
      const result = user.hasWebDAV();
      expect(typeof result).toBe("boolean");
      expect(result).toBe(true);
    });
  });

  // The MCP switch shows whether MCP is usable: the -1/0/1 setting allows it and the role is one the
  // client config lists in mcpRoles. Switching back restores the saved value, so an untouched 0 stays 0.
  describe("MCP setting", () => {
    const roles = $config.values.mcpRoles;

    afterEach(() => {
      $config.values.mcpRoles = roles;
    });

    it("defaults to 0", () => {
      expect(new User().getDefaults().MCP).toBe(0);
    });
    it("canEnableMCP follows the roles in the client config", () => {
      $config.values.mcpRoles = ["admin", "user", "viewer"];
      expect(new User({ ID: 1, Name: "max", Role: "viewer" }).canEnableMCP()).toBe(true);
      expect(new User({ ID: 1, Name: "max", Role: "guest" }).canEnableMCP()).toBe(false);
      expect(new User({ ID: 1, Name: "max", Role: "viewer", AuthProvider: "none" }).canEnableMCP()).toBe(false);
      expect(new User({ ID: 1, Name: "", Role: "viewer" }).canEnableMCP()).toBe(false);
      $config.values.mcpRoles = undefined;
      expect(new User({ ID: 1, Name: "max", Role: "admin" }).canEnableMCP()).toBe(false);
    });
    it("hasMCP shows the default as on for eligible roles only", () => {
      $config.values.mcpRoles = ["admin", "user"];
      expect(new User({ ID: 1, Name: "max", Role: "user", MCP: 0 }).hasMCP()).toBe(true);
      expect(new User({ ID: 1, Name: "max", Role: "user", MCP: 1 }).hasMCP()).toBe(true);
      expect(new User({ ID: 1, Name: "max", Role: "user", MCP: -1 }).hasMCP()).toBe(false);
      expect(new User({ ID: 1, Name: "max", Role: "contributor", MCP: 0 }).hasMCP()).toBe(false);
      expect(new User({ ID: 1, Name: "max", Role: "contributor", MCP: 1 }).hasMCP()).toBe(false);
    });
    it("setMCP sends -1 when switched off and nothing when switched back on", () => {
      $config.values.mcpRoles = ["admin", "user"];
      const user = new User({ ID: 1, UID: "us1234567890mcp1", Name: "max", Role: "user", MCP: 0 });
      user.setMCP(false);
      expect(user.MCP).toBe(-1);
      expect(user.getValues(true)).toEqual({ MCP: -1 });
      user.setMCP(true);
      expect(user.MCP).toBe(0);
      expect(user.getValues(true)).toEqual({});
    });
    it("a role change leaves the setting unchanged", () => {
      $config.values.mcpRoles = ["admin", "user"];
      const user = new User({ ID: 1, UID: "us1234567890mcp2", Name: "max", Role: "user", MCP: 0 });
      user.Role = "contributor";
      expect(user.hasMCP()).toBe(false);
      user.Role = "user";
      expect(user.hasMCP()).toBe(true);
      expect(user.MCP).toBe(0);
    });
  });

  // canHavePassword gates the admin "change password" action: visitors, system
  // users, and accounts with authentication disabled cannot have a local password,
  // mirroring the backend, which only allows passwords for registered accounts.
  describe("canHavePassword", () => {
    it("returns true for a registered local user", () => {
      expect(new User({ ID: 1, Name: "max", Role: "user", AuthProvider: "local" }).canHavePassword()).toBe(true);
    });
    it("returns true for a registered user without an explicit provider", () => {
      expect(new User({ ID: 1, Name: "max", Role: "admin" }).canHavePassword()).toBe(true);
    });
    it("returns false for a visitor, even when named guest", () => {
      expect(new User({ ID: 1, Name: "guest", Role: "visitor", AuthProvider: "link" }).canHavePassword()).toBe(false);
    });
    it("returns false for an account without a role", () => {
      expect(new User({ ID: 1, Name: "max", Role: "", AuthProvider: "local" }).canHavePassword()).toBe(false);
    });
    it("returns false for a remote LDAP account (credentials managed by the directory)", () => {
      expect(new User({ ID: 1, Name: "max", Role: "user", AuthProvider: "ldap" }).canHavePassword()).toBe(false);
    });
    it("returns true for an OIDC account (a local password remains usable)", () => {
      expect(new User({ ID: 1, Name: "max", Role: "user", AuthProvider: "oidc" }).canHavePassword()).toBe(true);
    });
    it("returns false when authentication is disabled (provider none)", () => {
      expect(new User({ ID: 1, Name: "max", Role: "user", AuthProvider: "none" }).canHavePassword()).toBe(false);
    });
    it("returns false for a system user with ID below 1", () => {
      expect(new User({ ID: 0, Name: "max", Role: "user" }).canHavePassword()).toBe(false);
    });
    it("returns false without a username", () => {
      expect(new User({ ID: 1, Name: "", Role: "user" }).canHavePassword()).toBe(false);
    });
  });

  // canEnableLogin gates the admin "Web Login" toggle: visitors, system users, role-less
  // and deactivated accounts cannot log in, but LDAP and OIDC accounts can (unlike passwords).
  describe("canEnableLogin", () => {
    it("returns true for a registered local user", () => {
      expect(new User({ ID: 1, Name: "max", Role: "user", AuthProvider: "local" }).canEnableLogin()).toBe(true);
    });
    it("returns true for an LDAP account, unlike canHavePassword", () => {
      const user = new User({ ID: 1, Name: "max", Role: "user", AuthProvider: "ldap" });
      expect(user.canEnableLogin()).toBe(true);
      expect(user.canHavePassword()).toBe(false);
    });
    it("returns true for an OIDC account", () => {
      expect(new User({ ID: 1, Name: "max", Role: "user", AuthProvider: "oidc" }).canEnableLogin()).toBe(true);
    });
    it("returns false for a visitor", () => {
      expect(new User({ ID: 1, Name: "guest", Role: "visitor", AuthProvider: "link" }).canEnableLogin()).toBe(false);
    });
    it("returns false for an account without a role", () => {
      expect(new User({ ID: 1, Name: "max", Role: "", AuthProvider: "local" }).canEnableLogin()).toBe(false);
    });
    it("returns false when authentication is disabled (provider none)", () => {
      expect(new User({ ID: 1, Name: "max", Role: "user", AuthProvider: "none" }).canEnableLogin()).toBe(false);
    });
    it("returns false for a system user with ID below 1", () => {
      expect(new User({ ID: 0, Name: "max", Role: "user" }).canEnableLogin()).toBe(false);
    });
  });

  // keepsLogin and hasLogin make the "Web Login" switch show super admins as enabled and read-only.
  describe("keepsLogin", () => {
    it("returns true for a super admin, also with web login disabled", () => {
      expect(new User({ ID: 2, Name: "alice", Role: "admin", SuperAdmin: true, CanLogin: false, AuthProvider: "local" }).keepsLogin()).toBe(true);
    });
    it("returns false for an admin who is not a super admin", () => {
      expect(new User({ ID: 2, Name: "bob", Role: "admin", SuperAdmin: false, CanLogin: true, AuthProvider: "local" }).keepsLogin()).toBe(false);
    });
    it("returns false for a super admin with provider none", () => {
      expect(new User({ ID: 2, Name: "alice", Role: "admin", SuperAdmin: true, CanLogin: true, AuthProvider: "none" }).keepsLogin()).toBe(false);
    });
    it("returns false where login cannot be enabled", () => {
      expect(new User({ ID: 0, Name: "alice", Role: "admin", SuperAdmin: true, AuthProvider: "local" }).keepsLogin()).toBe(false);
      expect(new User({ ID: 2, Name: "alice", Role: "visitor", SuperAdmin: true, AuthProvider: "local" }).keepsLogin()).toBe(false);
    });
  });
  describe("hasLogin", () => {
    it("follows the web login setting of other accounts", () => {
      expect(new User({ ID: 2, Name: "bob", Role: "admin", CanLogin: true, AuthProvider: "local" }).hasLogin()).toBe(true);
      expect(new User({ ID: 2, Name: "bob", Role: "admin", CanLogin: false, AuthProvider: "local" }).hasLogin()).toBe(false);
    });
    it("returns true for a super admin with web login disabled", () => {
      expect(new User({ ID: 2, Name: "alice", Role: "admin", SuperAdmin: true, CanLogin: false, AuthProvider: "local" }).hasLogin()).toBe(true);
    });
    it("returns false for a super admin with provider none", () => {
      expect(new User({ ID: 2, Name: "alice", Role: "admin", SuperAdmin: true, CanLogin: false, AuthProvider: "none" }).hasLogin()).toBe(false);
    });
  });

  // isCurrentUser drives the admin-UI self-lockout guards: the table login
  // toggle and the dialog role/auth/login fields lock for the signed-in user so
  // an operator cannot lock themselves out.
  describe("isCurrentUser", () => {
    it("returns true for the signed-in user and false for others", () => {
      $session.setUser({ ID: 5, UID: "us1234567890self", Name: "max", Role: "admin" });

      const me = new User({ ID: 5, UID: "us1234567890self", Name: "max", Role: "admin" });
      expect(me.isCurrentUser()).toBe(true);

      const other = new User({ ID: 6, UID: "us1234567890othr", Name: "alice", Role: "user" });
      expect(other.isCurrentUser()).toBe(false);
    });
    it("returns Boolean false when the account has no UID", () => {
      $session.setUser({ ID: 5, UID: "us1234567890self", Name: "max", Role: "admin" });

      const blank = new User({ ID: 0, Name: "" });
      expect(typeof blank.isCurrentUser()).toBe("boolean");
      expect(blank.isCurrentUser()).toBe(false);
    });
  });

  describe("canBeDeleted", () => {
    it("refuses the signed-in user's own account", () => {
      $session.setUser({ ID: 5, UID: "us1234567890self", Name: "max", Role: "admin", SuperAdmin: true });
      expect(new User({ ID: 5, UID: "us1234567890self", Name: "max", Role: "admin", SuperAdmin: true }).canBeDeleted()).toBe(false);
    });
    it("allows a super admin to delete other accounts, super admins included", () => {
      $session.setUser({ ID: 5, UID: "us1234567890self", Name: "max", Role: "admin", SuperAdmin: true });
      expect(new User({ ID: 6, UID: "us1234567890supr", Name: "alice", Role: "admin", SuperAdmin: true }).canBeDeleted()).toBe(true);
      expect(new User({ ID: 7, UID: "us1234567890user", Name: "bob", Role: "user" }).canBeDeleted()).toBe(true);
    });
    it("allows an admin to delete accounts other than super admins", () => {
      $session.setUser({ ID: 5, UID: "us1234567890self", Name: "max", Role: "admin" });
      expect(new User({ ID: 6, UID: "us1234567890supr", Name: "alice", Role: "admin", SuperAdmin: true }).canBeDeleted()).toBe(false);
      expect(new User({ ID: 7, UID: "us1234567890admn", Name: "bob", Role: "admin" }).canBeDeleted()).toBe(true);
    });
  });

  describe("canBeRestored", () => {
    it("allows a super admin to restore any account", () => {
      $session.setUser({ ID: 5, UID: "us1234567890self", Name: "max", Role: "admin", SuperAdmin: true });
      expect(new User({ ID: 6, UID: "us1234567890supr", Name: "alice", Role: "admin", SuperAdmin: true }).canBeRestored()).toBe(true);
      expect(new User({ ID: 7, UID: "us1234567890user", Name: "bob", Role: "user" }).canBeRestored()).toBe(true);
    });
    it("allows an admin to restore accounts other than super admins", () => {
      $session.setUser({ ID: 5, UID: "us1234567890self", Name: "max", Role: "admin" });
      expect(new User({ ID: 6, UID: "us1234567890supr", Name: "alice", Role: "admin", SuperAdmin: true }).canBeRestored()).toBe(false);
      expect(new User({ ID: 7, UID: "us1234567890admn", Name: "bob", Role: "admin" }).canBeRestored()).toBe(true);
    });
  });

  // isAdmin / isClusterAdmin replace hardcoded role-string checks in the admin
  // dialogs (e.g. the Super Admin toggle); isAdmin mirrors the backend admin-tier
  // set {admin, cluster_admin}, isClusterAdmin matches only the Portal operator role.
  describe("isAdmin / isClusterAdmin", () => {
    it("isAdmin is true for admin and cluster_admin, false otherwise", () => {
      expect(new User({ ID: 1, Name: "a", Role: "admin" }).isAdmin()).toBe(true);
      expect(new User({ ID: 2, Name: "b", Role: "cluster_admin" }).isAdmin()).toBe(true);
      expect(new User({ ID: 3, Name: "c", Role: "user" }).isAdmin()).toBe(false);
      expect(new User({ ID: 4, Name: "d", Role: "" }).isAdmin()).toBe(false);
    });
    it("isClusterAdmin is true only for cluster_admin", () => {
      expect(new User({ ID: 2, Name: "b", Role: "cluster_admin" }).isClusterAdmin()).toBe(true);
      expect(new User({ ID: 1, Name: "a", Role: "admin" }).isClusterAdmin()).toBe(false);
    });
    it("isInitialAdmin is true only for the built-in super admin (ID 1)", () => {
      expect(new User({ ID: 1, Name: "admin", Role: "admin", SuperAdmin: true }).isInitialAdmin()).toBe(true);
      expect(new User({ ID: 2, Name: "sven", Role: "admin", SuperAdmin: true }).isInitialAdmin()).toBe(false);
      expect(new User({ ID: 0, Name: "" }).isInitialAdmin()).toBe(false);
    });
  });

  // Account-dialog auth field gating shared by the Pro and Portal "Add Account"
  // dialogs. The external-auth branches read the global $config (ext.oidc/ext.ldap),
  // so each case sets and restores it explicitly.
  describe("auth field gating", () => {
    const setExt = (ext) => {
      $config.values.ext = ext;
    };
    afterEach(() => {
      setExt(undefined);
    });
    it("shows the password field for default, local and oidc but not ldap or none", () => {
      expect(new User({ AuthProvider: "default" }).showsPasswordField()).toBe(true);
      expect(new User({ AuthProvider: "local" }).showsPasswordField()).toBe(true);
      expect(new User({ AuthProvider: "oidc" }).showsPasswordField()).toBe(true);
      expect(new User({ AuthProvider: "ldap" }).showsPasswordField()).toBe(false);
      expect(new User({ AuthProvider: "none" }).showsPasswordField()).toBe(false);
    });
    it("requires a password for local, and for default without an external identity", () => {
      expect(new User({ AuthProvider: "local" }).passwordIsRequired()).toBe(true);
      // "default" with no OIDC/LDAP configured must require a password (regression:
      // previously optional, so the ADD button enabled with only a username).
      expect(new User({ AuthProvider: "default" }).passwordIsRequired()).toBe(true);
      expect(new User({ AuthProvider: "oidc" }).passwordIsRequired()).toBe(false);
      expect(new User({ AuthProvider: "ldap" }).passwordIsRequired()).toBe(false);
      expect(new User({ AuthProvider: "none" }).passwordIsRequired()).toBe(false);
    });
    it("makes the password optional for default when external auth can be supplied", () => {
      setExt({ oidc: { enabled: true } });
      expect(new User({ AuthProvider: "default" }).passwordIsRequired()).toBe(false);
      expect(new User({ AuthProvider: "default" }).showsAuthIdField()).toBe(true);
    });
    it("shows the auth-id field for oidc and ldap, and for default only when configured", () => {
      expect(new User({ AuthProvider: "oidc" }).showsAuthIdField()).toBe(true);
      expect(new User({ AuthProvider: "ldap" }).showsAuthIdField()).toBe(true);
      expect(new User({ AuthProvider: "default" }).showsAuthIdField()).toBe(false);
      setExt({ ldap: { enabled: true } });
      expect(new User({ AuthProvider: "default" }).showsAuthIdField()).toBe(true);
      expect(new User({ AuthProvider: "local" }).showsAuthIdField()).toBe(false);
      expect(new User({ AuthProvider: "none" }).showsAuthIdField()).toBe(false);
    });
    it("requires the auth-id only for an explicit oidc account", () => {
      expect(new User({ AuthProvider: "oidc" }).authIdIsRequired()).toBe(true);
      setExt({ oidc: { enabled: true } });
      expect(new User({ AuthProvider: "default" }).authIdIsRequired()).toBe(false);
      expect(new User({ AuthProvider: "ldap" }).authIdIsRequired()).toBe(false);
    });
    it("treats the auth-id as a DN for ldap, and for default when only LDAP is configured", () => {
      expect(new User({ AuthProvider: "ldap" }).authIdIsDn()).toBe(true);
      expect(new User({ AuthProvider: "oidc" }).authIdIsDn()).toBe(false);
      setExt({ ldap: { enabled: true } });
      expect(new User({ AuthProvider: "default" }).authIdIsDn()).toBe(true);
      setExt({ oidc: { enabled: true }, ldap: { enabled: true } });
      expect(new User({ AuthProvider: "default" }).authIdIsDn()).toBe(false);
    });
    it("labels the auth-id field from authIdIsDn", () => {
      expect(new User({ AuthProvider: "ldap" }).authIdFieldLabel()).toBe("Distinguished Name (DN)");
      expect(new User({ AuthProvider: "oidc" }).authIdFieldLabel()).toBe("Subject ID");
    });
    it("requires a local password when one is mandatory, independent of form timing", () => {
      // "local" always needs a password, so the Add button must stay disabled until it is set.
      expect(new User({ AuthProvider: "local" }).hasLoginCredential()).toBe(false);
      expect(new User({ AuthProvider: "local", Password: "secret123" }).hasLoginCredential()).toBe(true);
      // "default" without external auth behaves like a local account.
      expect(new User({ AuthProvider: "default" }).hasLoginCredential()).toBe(false);
      expect(new User({ AuthProvider: "default", Password: "secret123" }).hasLoginCredential()).toBe(true);
    });
    it("requires a password or Subject ID for default with OIDC configured", () => {
      setExt({ oidc: { enabled: true } });
      // default + OIDC, neither password nor Subject ID → inert, blocked.
      expect(new User({ AuthProvider: "default" }).hasLoginCredential()).toBe(false);
      expect(new User({ AuthProvider: "default", Password: "secret123" }).hasLoginCredential()).toBe(true);
      expect(new User({ AuthProvider: "default", AuthID: "sub-123" }).hasLoginCredential()).toBe(true);
    });
    it("requires the AuthID (DN) for default authenticating against LDAP", () => {
      setExt({ ldap: { enabled: true } });
      // default + LDAP: a globally enabled directory is not enough; a DN (or password) is required.
      expect(new User({ AuthProvider: "default" }).hasLoginCredential()).toBe(false);
      const dnOnly = new User({ AuthProvider: "default", AuthID: "cn=jane,dc=example,dc=com" });
      expect(dnOnly.hasLoginCredential()).toBe(true);
      // A DN without a password creates an LDAP account, since "default" requires a local password.
      expect(dnOnly.newAccountProvider()).toBe("ldap");
      const withPassword = new User({ AuthProvider: "default", Password: "secret123" });
      expect(withPassword.hasLoginCredential()).toBe(true);
      expect(withPassword.newAccountProvider()).toBe("default");
      expect(new User({ AuthProvider: "default", AuthID: "cn=jane,dc=example,dc=com", Password: "secret123" }).newAccountProvider()).toBe("default");
      // explicit ldap: a DN is optional, so a username-only account is allowed.
      expect(new User({ AuthProvider: "ldap" }).hasLoginCredential()).toBe(true);
    });
    it("requires the Subject ID for an explicit OIDC account, independent of form timing", () => {
      expect(new User({ AuthProvider: "oidc" }).hasLoginCredential()).toBe(false);
      expect(new User({ AuthProvider: "oidc", AuthID: "sub-123" }).hasLoginCredential()).toBe(true);
    });
    it("defers to the per-field rules for the none provider", () => {
      setExt({ oidc: { enabled: true } });
      expect(new User({ AuthProvider: "none" }).hasLoginCredential()).toBe(true);
    });
    it("creates a default account when a password is set", () => {
      setExt({ oidc: { enabled: true } });
      const user = new User({ AuthProvider: "default", Password: "secret123" });
      expect(user.hasLoginCredential()).toBe(true);
      expect(user.newAccountProvider()).toBe("default");
      expect(new User({ AuthProvider: "default", Password: "secret123", AuthID: "sub-123" }).newAccountProvider()).toBe("default");
    });
    it("creates an oidc account for a Subject ID without a password when OIDC is enabled", () => {
      setExt({ oidc: { enabled: true } });
      const user = new User({ AuthProvider: "default", AuthID: "sub-123" });
      expect(user.hasLoginCredential()).toBe(true);
      expect(user.newAccountProvider()).toBe("oidc");
      // With OIDC and LDAP enabled, the field is the Subject ID, so the account is an OIDC account.
      setExt({ oidc: { enabled: true }, ldap: { enabled: true } });
      const both = new User({ AuthProvider: "default", AuthID: "sub-123" });
      expect(both.authIdFieldLabel()).toBe("Subject ID");
      expect(both.newAccountProvider()).toBe("oidc");
    });
    it("requires a password for default when neither OIDC nor LDAP is enabled", () => {
      const user = new User({ AuthProvider: "default", AuthID: "sub-123" });
      expect(user.showsAuthIdField()).toBe(false);
      expect(user.passwordIsRequired()).toBe(true);
      expect(user.hasLoginCredential()).toBe(false);
      expect(user.newAccountProvider()).toBe("default");
    });
    it("keeps the chosen provider for local and oidc accounts", () => {
      setExt({ oidc: { enabled: true } });
      expect(new User({ AuthProvider: "local" }).hasLoginCredential()).toBe(false);
      expect(new User({ AuthProvider: "local", AuthID: "sub-123" }).newAccountProvider()).toBe("local");
      expect(new User({ AuthProvider: "oidc" }).hasLoginCredential()).toBe(false);
      expect(new User({ AuthProvider: "oidc", AuthID: "sub-123" }).newAccountProvider()).toBe("oidc");
      expect(new User({ AuthProvider: "default" }).newAccountProvider()).toBe("default");
    });
    it("ignores a Subject ID that is only whitespace", () => {
      setExt({ oidc: { enabled: true } });
      const user = new User({ AuthProvider: "default", AuthID: "   " });
      expect(user.hasAuthId()).toBe(false);
      expect(user.hasLoginCredential()).toBe(false);
      expect(user.newAccountProvider()).toBe("default");
      expect(new User({ AuthID: " sub-123 " }).hasAuthId()).toBe(true);
      expect(new User({ AuthID: null }).hasAuthId()).toBe(false);
    });
    it("does not change the provider of an existing account on update", async () => {
      const { Mock } = await import("../fixtures");
      setExt({ oidc: { enabled: true } });
      const user = new User({ ID: 8, UID: "uqxetse3cy5eo9z4", Name: "existing", AuthProvider: "default", AuthID: "", Password: "" });
      let put;
      let posted = false;
      Mock.onPut("api/v1/users/uqxetse3cy5eo9z4").reply((config) => {
        put = JSON.parse(config.data);
        return [200, { ...user.getValues(), ...put }];
      });
      Mock.onPost("api/v1/users").reply(() => {
        posted = true;
        return [500, {}];
      });
      user.AuthID = "sub-123";

      await user.save();
      expect(posted).toBe(false);
      expect(put).toEqual({ AuthID: "sub-123" });
      expect(user.AuthProvider).toBe("default");

      Mock.resetHandlers();
    });
    it("submits the new account provider without changing the form value", async () => {
      const { Mock } = await import("../fixtures");
      setExt({ oidc: { enabled: true } });
      const user = new User({ Name: "oidc-only", AuthProvider: "default", AuthID: "sub-123", Password: "" });
      let sent;
      Mock.onPost("api/v1/users").reply((config) => {
        sent = JSON.parse(config.data);
        return [500, {}];
      });

      await expect(user.save()).rejects.toBeDefined();
      expect(sent.AuthProvider).toBe("oidc");
      expect(sent.AuthID).toBe("sub-123");
      expect(user.AuthProvider).toBe("default");

      Mock.onPost("api/v1/users").reply((config) => {
        sent = JSON.parse(config.data);
        return [200, { ...sent, ID: 7, UID: "uqxetse3cy5eo9z3" }];
      });
      user.Password = "secret123";

      await user.save();
      expect(sent.AuthProvider).toBe("default");
      expect(user.AuthProvider).toBe("default");
      expect(user.ID).toBe(7);

      Mock.resetHandlers();
    });
  });
});

describe("model/user grants", () => {
  it("finds and revokes connected apps", async () => {
    const { Mock } = await import("../fixtures");
    const user = new User({ UID: "uqxetse3cy5eo9z2", Name: "admin" });
    Mock.onGet("api/v1/users/uqxetse3cy5eo9z2/grants").reply(200, [{ UID: "gs5gfen1bgxz7s9i", ClientName: "Claude" }]);
    Mock.onDelete("api/v1/users/uqxetse3cy5eo9z2/grants/gs5gfen1bgxz7s9i").reply(200, { UID: "gs5gfen1bgxz7s9i" });

    const grants = await user.findGrants();
    expect(grants[0].ClientName).toBe("Claude");

    const revoked = await user.revokeGrant("gs5gfen1bgxz7s9i");
    expect(revoked.UID).toBe("gs5gfen1bgxz7s9i");

    Mock.resetHandlers();
  });

  it("rejects requests without a UID", async () => {
    const user = new User({ Name: "admin" });
    await expect(user.findGrants()).rejects.toBeUndefined();
    await expect(user.revokeGrant("gs5gfen1bgxz7s9i")).rejects.toBeUndefined();
  });
});

describe("model/user paths", () => {
  it.each([
    ["contributor", true, true],
    ["guest", true, false],
    ["auditor", false, false],
    ["viewer", false, false],
    ["user", false, true],
  ])("role %s supports a base path: %s, an upload path: %s", (role, basePath, uploadPath) => {
    const user = new User({ Role: role });
    expect(user.canHaveBasePath()).toBe(basePath);
    expect(user.canHaveUploadPath()).toBe(uploadPath);
  });
});
