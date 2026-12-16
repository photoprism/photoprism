import { describe, it, expect, beforeEach, vi } from "vitest";
import { Mock } from "../fixtures";
import { $config } from "app/session";
import $api from "common/api";
import Session from "common/session";
import { buildNamespace, createNamespacedStorage } from "common/storage";
import StorageShim from "node-storage-shim";
import { Photo } from "model/photo";

// Lets the suite drain the dynamic import + microtask chain that
// Session.reset() uses to call Photo.clearCache().
const flushMicrotasks = () => new Promise((resolve) => setTimeout(resolve, 0));

const createConfig = (baseUri, storageNamespace) => {
  const config = Object.assign(Object.create(Object.getPrototypeOf($config)), $config);
  config.baseUri = baseUri;
  config.storageNamespace = storageNamespace;
  config.values = { ...config.values, storageNamespace };
  config.progress = () => {};
  return config;
};

describe("common/session", () => {
  beforeEach(() => {
    window.onbeforeunload = () => "Oh no!";
    window.localStorage.clear();
    window.sessionStorage.clear();
  });

  it("should construct session", () => {
    const storage = new StorageShim();
    const session = new Session(storage, $config);
    expect(session.authToken).toBe(null);
  });

  it("should set, get and delete token", () => {
    const storage = new StorageShim();
    const session = new Session(storage, $config);
    expect(session.hasToken("2lbh9x09")).toBe(false);
    session.setAuthToken("999900000000000000000000000000000000000000000000");
    expect(session.authToken).toBe("999900000000000000000000000000000000000000000000");
    const result = session.getAuthToken();
    expect(result).toBe("999900000000000000000000000000000000000000000000");
    session.reset();
    expect(session.authToken).toBe(null);
  });

  it("marks, detects, and clears the login-redirect loop guard", () => {
    const storage = new StorageShim();
    const session = new Session(storage, $config);
    expect(session.loginRedirectLooping()).toBe(false);
    session.markLoginRedirectAttempt();
    expect(session.loginRedirectLooping()).toBe(true);
    session.clearLoginRedirectAttempt();
    expect(session.loginRedirectLooping()).toBe(false);
  });

  it("stops reporting a login-redirect loop after the loop window elapses", () => {
    vi.useFakeTimers();
    try {
      const storage = new StorageShim();
      const session = new Session(storage, $config);
      session.markLoginRedirectAttempt();
      expect(session.loginRedirectLooping()).toBe(true);
      vi.advanceTimersByTime(7000); // exceeds the 6s loop window
      expect(session.loginRedirectLooping()).toBe(false);
    } finally {
      vi.useRealTimers();
    }
  });

  it("should set, get and delete user", () => {
    const storage = new StorageShim();
    const session = new Session(storage, $config);
    expect(session.user.hasId()).toBe(false);

    const user = {
      ID: 5,
      NickName: "Foo",
      GivenName: "Max",
      DisplayName: "Max Example",
      Email: "test@test.com",
      SuperAdmin: true,
      Role: "admin",
    };

    const data = {
      user,
    };

    expect(session.hasId()).toBe(false);
    expect(session.hasAuthToken()).toBe(false);
    expect(session.isAuthenticated()).toBe(false);
    expect(session.hasProvider()).toBe(false);
    session.setData();
    expect(session.user.DisplayName).toBe("");
    session.setData(data);
    expect(session.hasId()).toBe(false);
    expect(session.hasAuthToken()).toBe(false);
    expect(session.hasProvider()).toBe(false);
    session.setId("a9b8ff820bf40ab451910f8bbfe401b2432446693aa539538fbd2399560a722f");
    session.setAuthToken("234200000000000000000000000000000000000000000000");
    session.setProvider("public");
    expect(session.hasId()).toBe(true);
    expect(session.hasAuthToken()).toBe(true);
    expect(session.isAuthenticated()).toBe(true);
    expect(session.hasProvider()).toBe(true);
    expect(session.user.DisplayName).toBe("Max Example");
    expect(session.user.SuperAdmin).toBe(true);
    expect(session.user.Role).toBe("admin");
    session.reset();
    expect(session.user.DisplayName).toBe("");
    expect(session.user.SuperAdmin).toBe(false);
    expect(session.user.Role).toBe("");
    session.setUser(user);
    expect(session.user.DisplayName).toBe("Max Example");
    expect(session.user.SuperAdmin).toBe(true);
    expect(session.user.Role).toBe("admin");

    const result = session.getUser();

    expect(result.DisplayName).toBe("Max Example");
    expect(result.SuperAdmin).toBe(true);
    expect(result.Role).toBe("admin");
    expect(result.Email).toBe("test@test.com");
    expect(result.ID).toBe(5);
    session.deleteData();
    expect(session.user.hasId()).toBe(true);
    session.deleteUser();
    expect(session.user.hasId()).toBe(false);
  });

  it("should get user email", () => {
    const storage = new StorageShim();
    const session = new Session(storage, $config);

    session.setId("a9b8ff820bf40ab451910f8bbfe401b2432446693aa539538fbd2399560a722f");
    session.setAuthToken("234200000000000000000000000000000000000000000000");
    session.setProvider("public");

    const values = {
      user: {
        ID: 5,
        Name: "foo",
        DisplayName: "Max Last",
        Email: "test@test.com",
        Role: "admin",
      },
    };

    session.setData(values);
    const result = session.getEmail();
    expect(result).toBe("test@test.com");
    const values2 = {
      user: {
        Name: "foo",
        DisplayName: "Max Last",
        Email: "test@test.com",
        Role: "admin",
      },
    };
    session.setData(values2);
    const result2 = session.getEmail();
    expect(result2).toBe("");
    session.deleteData();
  });

  it("should get user display name", () => {
    const storage = new StorageShim();
    const session = new Session(storage, $config);
    const values = {
      user: {
        ID: 5,
        Name: "foo",
        DisplayName: "Max Last",
        Email: "test@test.com",
        Role: "admin",
      },
    };
    session.setData(values);
    const result = session.getDisplayName();
    expect(result).toBe("Max Last");
    const values2 = {
      id: "a9b8ff820bf40ab451910f8bbfe401b2432446693aa539538fbd2399560a722f",
      access_token: "234200000000000000000000000000000000000000000000",
      provider: "public",
      data: {},
      user: {
        ID: 5,
        Name: "bar",
        DisplayName: "",
        Email: "test@test.com",
        Role: "admin",
      },
    };
    session.setData(values2);
    const result2 = session.getDisplayName();
    expect(result2).toBe("Bar");
    session.deleteData();
  });

  it("should get user full name", () => {
    const storage = new StorageShim();
    const session = new Session(storage, $config);
    const values = {
      user: {
        ID: 5,
        Name: "foo",
        DisplayName: "Max Last",
        Email: "test@test.com",
        Role: "admin",
      },
    };
    session.setData(values);
    const result = session.getDisplayName();
    expect(result).toBe("Max Last");
    const values2 = {
      user: {
        Name: "bar",
        DisplayName: "Max New",
        Email: "test@test.com",
        Role: "admin",
      },
    };
    session.setData(values2);
    const result2 = session.getDisplayName();
    expect(result2).toBe("");
    session.deleteData();
  });

  it("should manage scope state", () => {
    const storage = new StorageShim();
    const session = new Session(storage, $config);

    // Default scope is unrestricted.
    expect(session.hasScope()).toBe(false);
    expect(session.getScope()).toBe("*");

    session.setId("a9b8ff820bf40ab451910f8bbfe401b2432446693aa539538fbd2399560a722f");
    session.setAuthToken("234200000000000000000000000000000000000000000000");
    session.setScope("photos:view");
    expect(session.hasScope()).toBe(true);
    expect(session.getScope()).toBe("photos:view");

    // Scope flag should survive re-instantiation with the same storage.
    const restoredSession = new Session(storage, $config);
    expect(restoredSession.hasScope()).toBe(true);
    expect(restoredSession.getScope()).toBe("photos:view");

    session.deleteAuthentication();
  });

  it("should test whether user is set", () => {
    const storage = new StorageShim();
    const session = new Session(storage, $config);
    const values = {
      user: {
        ID: 5,
        Name: "foo",
        DisplayName: "Max Last",
        Email: "test@test.com",
        Role: "admin",
      },
    };
    session.setData(values);
    const result = session.isUser();
    expect(result).toBe(true);
    session.deleteData();
  });

  it("should test whether user is admin", () => {
    const storage = new StorageShim();
    const session = new Session(storage, $config);
    const values = {
      user: {
        ID: 5,
        Name: "foo",
        DisplayName: "Max Last",
        Email: "test@test.com",
        Role: "admin",
      },
    };
    session.setData(values);
    const result = session.isAdmin();
    expect(result).toBe(true);
    session.deleteData();
  });

  it("should test whether user is anonymous", () => {
    const storage = new StorageShim();
    const session = new Session(storage, $config);
    const values = {
      user: {
        ID: 5,
        DisplayName: "Foo",
        FullName: "Max Last",
        Email: "test@test.com",
        Role: "admin",
      },
    };
    session.setData(values);
    const result = session.isAnonymous();
    expect(result).toBe(false);
    session.deleteData();
  });

  it("should use session storage", () => {
    const storage = new StorageShim();
    const session = new Session(storage, $config);
    expect(storage.getItem("session")).toBe(null);
    session.useSessionStorage();
    expect(storage.getItem("session")).toBe("true");
    session.deleteData();
  });

  it("should persist auth tokens in namespaced storage", () => {
    const rawStorage = new StorageShim();
    const baseUri = "/i/pro-1";
    const namespaceKey = "ns-pro-1";
    const storage = createNamespacedStorage(rawStorage, namespaceKey);
    const session = new Session(storage, createConfig(baseUri, namespaceKey));
    const token = "999900000000000000000000000000000000000000000000";

    session.setAuthToken(token);

    const namespaced = buildNamespace(namespaceKey) + "session.token";
    expect(rawStorage.getItem(namespaced)).toBe(token);
    expect(rawStorage.getItem("session.token")).toBeNull();
  });

  it("should migrate legacy auth tokens into namespaced storage", () => {
    const rawStorage = new StorageShim();
    const baseUri = "/i/pro-1";
    const namespaceKey = "ns-pro-1";
    const namespaced = buildNamespace(namespaceKey) + "session.token";
    rawStorage.setItem("session.token", "legacy-token");

    const storage = createNamespacedStorage(rawStorage, namespaceKey);
    const session = new Session(storage, createConfig(baseUri, namespaceKey));

    expect(session.getAuthToken()).toBe("legacy-token");
    expect(rawStorage.getItem(namespaced)).toBe("legacy-token");
  });

  it("should use local storage", () => {
    const storage = new StorageShim();
    const session = new Session(storage, $config);
    expect(storage.getItem("session")).toBe(null);
    session.useLocalStorage();
    expect(storage.getItem("session")).toBe("false");
    session.deleteData();
  });

  it("should restore session data from namespaced session storage when preferred", () => {
    const namespaceKey = "ns-session-pref";
    const namespaced = buildNamespace(namespaceKey);
    const token = "999900000000000000000000000000000000000000000000";
    const sessionID = "a9b8ff820bf40ab451910f8bbfe401b2432446693aa539538fbd2399560a722f";

    window.localStorage.clear();
    window.sessionStorage.clear();
    window.localStorage.setItem(namespaced + "session", "true");
    window.sessionStorage.setItem(namespaced + "session.token", token);
    window.sessionStorage.setItem(namespaced + "session.id", sessionID);
    window.sessionStorage.setItem(namespaced + "session.provider", "public");
    window.sessionStorage.setItem(namespaced + "session.user", JSON.stringify({ ID: 5, Name: "foo", DisplayName: "Foo" }));

    const storage = createNamespacedStorage(window.localStorage, namespaceKey);
    const session = new Session(storage, createConfig("/library", namespaceKey));

    expect(session.getAuthToken()).toBe(token);
    expect(session.getId()).toBe(sessionID);
    expect(session.getProvider()).toBe("public");
    expect(session.getUser().DisplayName).toBe("Foo");
  });

  it("should restore preferred session storage using the client config storageNamespace value", () => {
    const namespaceKey = "ns-session-config-values";
    const namespaced = buildNamespace(namespaceKey);
    const token = "999900000000000000000000000000000000000000000000";
    const sessionID = "a9b8ff820bf40ab451910f8bbfe401b2432446693aa539538fbd2399560a722f";

    window.localStorage.clear();
    window.sessionStorage.clear();
    window.localStorage.setItem(namespaced + "session", "true");
    window.sessionStorage.setItem(namespaced + "session.token", token);
    window.sessionStorage.setItem(namespaced + "session.id", sessionID);
    window.sessionStorage.setItem(namespaced + "session.provider", "public");
    window.sessionStorage.setItem(namespaced + "session.user", JSON.stringify({ ID: 5, Name: "foo", DisplayName: "Foo" }));

    const config = createConfig("/library", namespaceKey);
    delete config.storageNamespace;

    const storage = createNamespacedStorage(window.localStorage, namespaceKey);
    const session = new Session(storage, config);

    expect(session.getAuthToken()).toBe(token);
    expect(session.getId()).toBe(sessionID);
    expect(session.getProvider()).toBe("public");
    expect(session.getUser().DisplayName).toBe("Foo");
  });

  it("should clear only the current namespace from both storage backends on reset", () => {
    const namespaceKey = "ns-reset-current";
    const otherNamespaceKey = "ns-reset-other";
    const namespace = buildNamespace(namespaceKey);
    const otherNamespace = buildNamespace(otherNamespaceKey);
    const sessionID = "a9b8ff820bf40ab451910f8bbfe401b2432446693aa539538fbd2399560a722f";
    const token = "999900000000000000000000000000000000000000000000";

    window.localStorage.clear();
    window.sessionStorage.clear();

    window.localStorage.setItem(namespace + "session", "true");
    window.localStorage.setItem(namespace + "session.token", token);
    window.localStorage.setItem(namespace + "session.id", sessionID);
    window.localStorage.setItem(namespace + "session.user", JSON.stringify({ ID: 5, Name: "foo", DisplayName: "Foo" }));
    window.localStorage.setItem(otherNamespace + "session.token", "other-local-token");

    window.sessionStorage.setItem(namespace + "session.token", token);
    window.sessionStorage.setItem(namespace + "session.id", sessionID);
    window.sessionStorage.setItem(namespace + "session.provider", "public");
    window.sessionStorage.setItem(namespace + "clipboard.photos", '["p123"]');
    window.sessionStorage.setItem(otherNamespace + "session.token", "other-session-token");

    const storage = createNamespacedStorage(window.localStorage, namespaceKey);
    const session = new Session(storage, createConfig("/library", namespaceKey));

    session.reset();

    expect(window.localStorage.getItem(namespace + "session")).toBe("true");
    expect(window.localStorage.getItem(namespace + "session.token")).toBeNull();
    expect(window.localStorage.getItem(namespace + "session.id")).toBeNull();
    expect(window.localStorage.getItem(namespace + "session.user")).toBeNull();
    expect(window.sessionStorage.getItem(namespace + "session.token")).toBeNull();
    expect(window.sessionStorage.getItem(namespace + "session.id")).toBeNull();
    expect(window.sessionStorage.getItem(namespace + "session.provider")).toBeNull();
    expect(window.sessionStorage.getItem(namespace + "clipboard.photos")).toBeNull();

    expect(window.localStorage.getItem(otherNamespace + "session.token")).toBe("other-local-token");
    expect(window.sessionStorage.getItem(otherNamespace + "session.token")).toBe("other-session-token");
  });

  it("should remove legacy auth and payload keys from both storage backends on reset", () => {
    const namespaceKey = "ns-reset-legacy";
    const sessionID = "a9b8ff820bf40ab451910f8bbfe401b2432446693aa539538fbd2399560a722f";
    const token = "999900000000000000000000000000000000000000000000";

    window.localStorage.clear();
    window.sessionStorage.clear();

    const storage = createNamespacedStorage(window.localStorage, namespaceKey);
    const session = new Session(storage, createConfig("/library", namespaceKey));

    session.setId(sessionID);
    session.setAuthToken(token);
    session.setProvider("public");
    session.setScope("photos:view");

    window.localStorage.setItem("session.token", token);
    window.localStorage.setItem("authToken", token);
    window.localStorage.setItem("session.id", sessionID);
    window.localStorage.setItem("sessionId", sessionID);
    window.localStorage.setItem("session_id", sessionID);
    window.localStorage.setItem("provider", "public");
    window.localStorage.setItem("session.provider", "public");
    window.localStorage.setItem("session.scope", "photos:view");
    window.localStorage.setItem("sessionData", '{"user":{"ID":5}}');
    window.localStorage.setItem("session.data", '{"user":{"ID":5}}');
    window.localStorage.setItem("user", '{"ID":5,"Name":"foo"}');
    window.localStorage.setItem("session.user", '{"ID":5,"Name":"foo"}');

    window.sessionStorage.setItem("session.token", "other-token");
    window.sessionStorage.setItem("sessionId", "other-session-id");
    window.sessionStorage.setItem("provider", "other-provider");
    window.sessionStorage.setItem("session.scope", "other-scope");
    window.sessionStorage.setItem("sessionData", '{"user":{"ID":9}}');
    window.sessionStorage.setItem("session.data", '{"user":{"ID":9}}');
    window.sessionStorage.setItem("user", '{"ID":9,"Name":"bar"}');
    window.sessionStorage.setItem("session.user", '{"ID":9,"Name":"bar"}');

    session.reset();

    expect(window.localStorage.getItem("session.token")).toBeNull();
    expect(window.localStorage.getItem("authToken")).toBeNull();
    expect(window.localStorage.getItem("session.id")).toBeNull();
    expect(window.localStorage.getItem("sessionId")).toBeNull();
    expect(window.localStorage.getItem("session_id")).toBeNull();
    expect(window.localStorage.getItem("provider")).toBeNull();
    expect(window.localStorage.getItem("session.provider")).toBeNull();
    expect(window.localStorage.getItem("session.scope")).toBeNull();
    expect(window.localStorage.getItem("sessionData")).toBeNull();
    expect(window.localStorage.getItem("session.data")).toBeNull();
    expect(window.localStorage.getItem("user")).toBeNull();
    expect(window.localStorage.getItem("session.user")).toBeNull();

    expect(window.sessionStorage.getItem("session.token")).toBeNull();
    expect(window.sessionStorage.getItem("sessionId")).toBeNull();
    expect(window.sessionStorage.getItem("provider")).toBeNull();
    expect(window.sessionStorage.getItem("session.scope")).toBeNull();
    expect(window.sessionStorage.getItem("sessionData")).toBeNull();
    expect(window.sessionStorage.getItem("session.data")).toBeNull();
    expect(window.sessionStorage.getItem("user")).toBeNull();
    expect(window.sessionStorage.getItem("session.user")).toBeNull();
  });

  it("should discard malformed stored json values", () => {
    const rawStorage = new StorageShim();
    const namespaceKey = "ns-bad-json";
    const namespaced = buildNamespace(namespaceKey);
    rawStorage.setItem(namespaced + "session.token", "999900000000000000000000000000000000000000000000");
    rawStorage.setItem(namespaced + "session.id", "a9b8ff820bf40ab451910f8bbfe401b2432446693aa539538fbd2399560a722f");
    rawStorage.setItem(namespaced + "session.user", "{bad json");

    const storage = createNamespacedStorage(rawStorage, namespaceKey);
    const session = new Session(storage, createConfig("/library", namespaceKey));

    expect(session.getAuthToken()).toBe("999900000000000000000000000000000000000000000000");
    expect(session.getUser().hasId()).toBe(false);
    expect(rawStorage.getItem(namespaced + "session.user")).toBe(null);
  });

  it("should test redeem token", async () => {
    const storage = new StorageShim();
    const session = new Session(storage, $config);
    expect(session.data).toBe(null);
    await session.redeemToken("token123");
    expect(session.data.token).toBe("123token");
    session.deleteData();
  });

  it("should send sign-in requests as JSON", async () => {
    const session = new Session(new StorageShim(), $config);
    Mock.resetHistory();

    await session.login("test", "secret");
    await session.redeemToken("token123");

    const calls = Mock.history.post.filter((r) => r.url === "session");
    expect(calls).toHaveLength(2);
    calls.forEach((r) => {
      expect(r.headers.get("Content-Type")).toMatch(/^application\/json\b/);
      expect(() => JSON.parse(r.data)).not.toThrow();
    });
    expect(JSON.parse(calls[0].data)).toMatchObject({ username: "test", password: "secret" });
    session.deleteData();
  });

  describe("login redirect persistence", () => {
    // The OIDC roundtrip hard-navigates the browser through the IdP and back,
    // which wipes every in-memory property on the Session instance. The deep
    // link must survive in namespaced localStorage so the post-callback boot
    // can return the user to the originally-requested page.
    it("persists the redirect URL to namespaced storage so it survives a fresh Session instance", () => {
      const rawStorage = new StorageShim();
      const namespaceKey = "ns-redirect";
      const storage = createNamespacedStorage(rawStorage, namespaceKey);
      const original = new Session(storage, createConfig("/library", namespaceKey));

      original.setLoginRedirectUrl("/library/albums/at1sqs7gr75pl5r7/view");
      expect(rawStorage.getItem(buildNamespace(namespaceKey) + "login.next")).toBe("/library/albums/at1sqs7gr75pl5r7/view");

      // Simulate the OIDC roundtrip: a brand-new Session reads from storage.
      const reborn = new Session(storage, createConfig("/library", namespaceKey));
      expect(reborn.getLoginRedirectUrl(null)).toBe("/library/albums/at1sqs7gr75pl5r7/view");
    });

    it("clears the persisted redirect URL on clearLoginRedirectUrl()", () => {
      const rawStorage = new StorageShim();
      const namespaceKey = "ns-redirect-clear";
      const storage = createNamespacedStorage(rawStorage, namespaceKey);
      const session = new Session(storage, createConfig("/library", namespaceKey));

      session.setLoginRedirectUrl("/library/people");
      session.clearLoginRedirectUrl();
      expect(rawStorage.getItem(buildNamespace(namespaceKey) + "login.next")).toBeNull();
      expect(session.getLoginRedirectUrl(null)).toBeNull();
    });

    // hasLoginRedirectUrl() is the deep-link arrival signal the /login
    // route guard uses to decide whether to auto-bounce through OIDC. A
    // stored URL means the global router guard sent the user here from a
    // protected page; no URL means the user opened /login directly.
    it("hasLoginRedirectUrl() reports the deep-link arrival signal across the OIDC roundtrip", () => {
      const rawStorage = new StorageShim();
      const namespaceKey = "ns-redirect-has";
      const storage = createNamespacedStorage(rawStorage, namespaceKey);
      const session = new Session(storage, createConfig("/library", namespaceKey));

      expect(session.hasLoginRedirectUrl()).toBe(false);

      session.setLoginRedirectUrl("/library/albums/at1sqs7gr75pl5r7/view");
      expect(session.hasLoginRedirectUrl()).toBe(true);

      // A brand-new Session (the post-OIDC reboot) still sees the signal
      // from namespaced storage even though in-memory state is fresh.
      const reborn = new Session(storage, createConfig("/library", namespaceKey));
      expect(reborn.hasLoginRedirectUrl()).toBe(true);

      reborn.clearLoginRedirectUrl();
      expect(reborn.hasLoginRedirectUrl()).toBe(false);
    });

    it("returns the default URL when no redirect is recorded", () => {
      const storage = new StorageShim();
      const session = new Session(storage, $config);
      expect(session.getLoginRedirectUrl("/")).toBe("/");
      expect(session.getLoginRedirectUrl(null)).toBeNull();
    });

    // Defends against null/undefined/whitespace inputs and crafted
    // ?return_to=/login URLs. Storing a login page as the deep-link target
    // would either no-op the post-login redirect (same-URL guard in
    // view.redirect) or re-trigger auto-OIDC forever.
    it("rejects invalid post-login redirect URLs via invalidRedirectUrl", () => {
      const rawStorage = new StorageShim();
      const namespaceKey = "ns-redirect-valid-guard";
      const storage = createNamespacedStorage(rawStorage, namespaceKey);
      const session = new Session(storage, createConfig("/library", namespaceKey));

      // Direct helper checks: rejected inputs.
      expect(session.invalidRedirectUrl(null)).toBe(true);
      expect(session.invalidRedirectUrl(undefined)).toBe(true);
      expect(session.invalidRedirectUrl("")).toBe(true);
      expect(session.invalidRedirectUrl("   ")).toBe(true);
      expect(session.invalidRedirectUrl(42)).toBe(true);
      expect(session.invalidRedirectUrl("/portal/login")).toBe(true);
      expect(session.invalidRedirectUrl("/library/login?return_to=evil")).toBe(true);
      expect(session.invalidRedirectUrl("/library/login/")).toBe(true);

      // Direct helper checks: accepted inputs.
      expect(session.invalidRedirectUrl("/library/photos")).toBe(false);
      expect(session.invalidRedirectUrl("/api/v1/oauth/authorize?client_id=x")).toBe(false);

      // setLoginRedirectUrl gates on the helper.
      session.setLoginRedirectUrl("/portal/login");
      expect(session.hasLoginRedirectUrl()).toBe(false);
      session.setLoginRedirectUrl("   ");
      expect(session.hasLoginRedirectUrl()).toBe(false);
      session.setLoginRedirectUrl(null);
      expect(session.hasLoginRedirectUrl()).toBe(false);

      // Non-login deep links still record normally.
      session.setLoginRedirectUrl("/library/photos");
      expect(session.getLoginRedirectUrl(null)).toBe("/library/photos");
    });

    it("clears any stale redirect on logout so a fresh session does not return to the previous deep link", () => {
      const rawStorage = new StorageShim();
      const namespaceKey = "ns-redirect-logout";
      const storage = createNamespacedStorage(rawStorage, namespaceKey);
      const session = new Session(storage, createConfig("/library", namespaceKey));

      session.setLoginRedirectUrl("/library/albums/old/view");
      session.onLogout(true);

      expect(rawStorage.getItem(buildNamespace(namespaceKey) + "login.next")).toBeNull();
    });
  });

  describe("logout redirect target", () => {
    // A cluster-OIDC sign-out lands directly on the Portal login page (re-auth →
    // instance chooser) so the just-left instance is never pinned as return_to;
    // everyone else stays on the local form.
    const oidcLoginUri = "/library/api/v1/oidc/login";
    const portalLoginUri = "https://app.example.com/portal/login";

    // clusterOidcConfig builds a config whose ext.oidc advertises cluster OIDC.
    const clusterOidcConfig = (namespaceKey, { cluster = true, loginUri = oidcLoginUri, portalUri = portalLoginUri } = {}) => {
      const config = createConfig("/library", namespaceKey);
      config.loginUri = "/library/login";
      config.values.ext = { ...(config.values.ext || {}), oidc: { enabled: true, redirect: true, cluster, loginUri, portalLoginUri: portalUri } };
      return config;
    };

    it("redirects a cluster-OIDC session to the Portal login page", () => {
      const rawStorage = new StorageShim();
      const namespaceKey = "ns-logout-cluster-oidc";
      const storage = createNamespacedStorage(rawStorage, namespaceKey);
      const session = new Session(storage, clusterOidcConfig(namespaceKey));
      session.provider = "oidc";
      const spy = vi.spyOn(session, "followRedirect").mockImplementation(() => {});

      session.onLogout();

      expect(spy).toHaveBeenCalledWith(portalLoginUri);
    });

    it("falls back to the local login when the Portal login page is unknown", () => {
      // The instance OIDC roundtrip must never be re-initiated on sign-out —
      // it would pin the Portal login's return_to to the just-left instance.
      const rawStorage = new StorageShim();
      const namespaceKey = "ns-logout-cluster-oidc-fallback";
      const storage = createNamespacedStorage(rawStorage, namespaceKey);
      const session = new Session(storage, clusterOidcConfig(namespaceKey, { portalUri: "" }));
      session.provider = "oidc";
      const spy = vi.spyOn(session, "followRedirect").mockImplementation(() => {});

      session.onLogout();

      expect(spy).toHaveBeenCalledWith("/library/login");
    });

    it("captures the provider before reset() clears it", () => {
      const rawStorage = new StorageShim();
      const namespaceKey = "ns-logout-provider-captured";
      const storage = createNamespacedStorage(rawStorage, namespaceKey);
      const session = new Session(storage, clusterOidcConfig(namespaceKey));
      session.provider = "oidc";
      const spy = vi.spyOn(session, "followRedirect").mockImplementation(() => {});

      session.onLogout();

      // reset() runs inside onLogout and clears the provider, yet the redirect
      // still targets the Portal login because the target was resolved first.
      expect(session.provider).toBe("");
      expect(spy).toHaveBeenCalledWith(portalLoginUri);
    });

    it("redirects a local session to the local login page", () => {
      const rawStorage = new StorageShim();
      const namespaceKey = "ns-logout-local";
      const storage = createNamespacedStorage(rawStorage, namespaceKey);
      const session = new Session(storage, clusterOidcConfig(namespaceKey));
      session.provider = "local";
      const spy = vi.spyOn(session, "followRedirect").mockImplementation(() => {});

      session.onLogout();

      expect(spy).toHaveBeenCalledWith("/library/login");
    });

    it("redirects an external-IdP OIDC session to the local login page", () => {
      const rawStorage = new StorageShim();
      const namespaceKey = "ns-logout-external-oidc";
      const storage = createNamespacedStorage(rawStorage, namespaceKey);
      const session = new Session(storage, clusterOidcConfig(namespaceKey, { cluster: false }));
      session.provider = "oidc";
      const spy = vi.spyOn(session, "followRedirect").mockImplementation(() => {});

      session.onLogout();

      expect(spy).toHaveBeenCalledWith("/library/login");
    });

    it("prefers a backend-provided provider logout URL over the local target", () => {
      const rawStorage = new StorageShim();
      const namespaceKey = "ns-logout-provider-uri";
      const storage = createNamespacedStorage(rawStorage, namespaceKey);
      const session = new Session(storage, clusterOidcConfig(namespaceKey, { cluster: false }));
      session.provider = "oidc";
      const spy = vi.spyOn(session, "followRedirect").mockImplementation(() => {});

      const providerLogoutUri = "https://keycloak.localssl.dev/realms/master/protocol/openid-connect/logout?id_token_hint=abc";
      session.onLogout(false, providerLogoutUri);

      expect(spy).toHaveBeenCalledWith(providerLogoutUri);
    });
  });

  describe("logout RP-initiated provider redirect", () => {
    it("passes providerLogoutUri from the DELETE response to onLogout", async () => {
      const storage = new StorageShim();
      const session = new Session(storage, createConfig("/library", "ns-logout-rp"));
      session.setAuthToken("999900000000000000000000000000000000000000000000");
      session.applyId("a9b8ff820bf40ab451910f8bbfe401b2432446693aa539538fbd2399560a722f");
      session.user = new (session.user.constructor)({ ID: 7, Name: "x", DisplayName: "X" });
      expect(session.isAuthenticated()).toBe(true);

      const providerLogoutUri = "https://keycloak.localssl.dev/realms/master/protocol/openid-connect/logout?id_token_hint=abc";
      const deleteSpy = vi.spyOn($api, "delete").mockResolvedValue({ data: { status: "deleted", providerLogoutUri } });
      const onLogoutSpy = vi.spyOn(session, "onLogout").mockReturnValue(Promise.resolve());

      await session.logout();

      expect(deleteSpy).toHaveBeenCalledWith("session");
      expect(onLogoutSpy).toHaveBeenCalledWith(undefined, providerLogoutUri);
      deleteSpy.mockRestore();
    });

    it("falls back to local logout when the response carries no provider URL", async () => {
      const storage = new StorageShim();
      const session = new Session(storage, createConfig("/library", "ns-logout-rp-none"));
      session.setAuthToken("999900000000000000000000000000000000000000000000");
      session.applyId("a9b8ff820bf40ab451910f8bbfe401b2432446693aa539538fbd2399560a722f");
      session.user = new (session.user.constructor)({ ID: 7, Name: "x", DisplayName: "X" });

      const deleteSpy = vi.spyOn($api, "delete").mockResolvedValue({ data: { status: "deleted" } });
      const onLogoutSpy = vi.spyOn(session, "onLogout").mockReturnValue(Promise.resolve());

      await session.logout();

      expect(onLogoutSpy).toHaveBeenCalledWith(undefined, undefined);
      deleteSpy.mockRestore();
    });
  });

  describe("signOut", () => {
    // /logout is a SPA route that runs in vue-router's beforeEnter, so it must
    // reset client-side session state synchronously — otherwise the login
    // route's guard would still see an authenticated user and bounce to the
    // default page.
    it("synchronously clears session state so the next route guard sees an unauthenticated user", () => {
      const rawStorage = new StorageShim();
      const namespaceKey = "ns-signout-sync";
      const storage = createNamespacedStorage(rawStorage, namespaceKey);
      const session = new Session(storage, createConfig("/library", namespaceKey));
      session.setAuthToken("999900000000000000000000000000000000000000000000");
      session.applyId("a9b8ff820bf40ab451910f8bbfe401b2432446693aa539538fbd2399560a722f");
      session.user = new (session.user.constructor)({ ID: 7, Name: "x", DisplayName: "X" });

      expect(session.isAuthenticated()).toBe(true);
      session.signOut();
      expect(session.isAuthenticated()).toBe(false);
      expect(session.getAuthToken()).toBeNull();
    });

    it("raises the one-shot logout flag so a direct /logout visit suppresses auto-OIDC", () => {
      const rawStorage = new StorageShim();
      const namespaceKey = "ns-signout-flag";
      const storage = createNamespacedStorage(rawStorage, namespaceKey);
      const session = new Session(storage, createConfig("/library", namespaceKey));

      session.signOut();
      expect(rawStorage.getItem(buildNamespace(namespaceKey) + "login.logout")).toBe("1");
    });
  });

  describe("logout signal", () => {
    // The one-shot logout flag tells the login page to skip a single
    // auto-OIDC bounce so an explicit logout actually shows the login form
    // when PHOTOPRISM_OIDC_REDIRECT is enabled.
    it("raises a one-shot flag on logout that consumeLogoutSignal() reads and clears", () => {
      const rawStorage = new StorageShim();
      const namespaceKey = "ns-logout-signal";
      const storage = createNamespacedStorage(rawStorage, namespaceKey);
      const session = new Session(storage, createConfig("/library", namespaceKey));

      expect(session.consumeLogoutSignal()).toBe(false);

      session.onLogout(true);
      expect(rawStorage.getItem(buildNamespace(namespaceKey) + "login.logout")).toBe("1");

      // First read consumes the flag; subsequent reads are false.
      expect(session.consumeLogoutSignal()).toBe(true);
      expect(session.consumeLogoutSignal()).toBe(false);
      expect(rawStorage.getItem(buildNamespace(namespaceKey) + "login.logout")).toBeNull();
    });
  });

  describe("OIDC attempt one-shot", () => {
    // The /login route guard uses markOidcAttempt + consumeOidcAttempt to cap
    // auto-OIDC at one attempt per browser tab. Without it, a deep-link target
    // persisted to localStorage during a failed/abandoned OIDC roundtrip would
    // re-trigger the redirect on every subsequent /login visit, locking the
    // user out of the local form indefinitely.
    it("markOidcAttempt sets a one-shot flag in namespaced sessionStorage", () => {
      const rawStorage = new StorageShim();
      const namespaceKey = "ns-oidc-attempt-set";
      const storage = createNamespacedStorage(rawStorage, namespaceKey);
      const session = new Session(storage, createConfig("/library", namespaceKey));

      session.markOidcAttempt();
      const key = buildNamespace(namespaceKey) + "login.oidc.attempt";
      expect(window.sessionStorage.getItem(key)).toBe("1");
    });

    it("consumeOidcAttempt returns true once then false", () => {
      const rawStorage = new StorageShim();
      const namespaceKey = "ns-oidc-attempt-consume";
      const storage = createNamespacedStorage(rawStorage, namespaceKey);
      const session = new Session(storage, createConfig("/library", namespaceKey));

      expect(session.consumeOidcAttempt()).toBe(false);

      session.markOidcAttempt();
      expect(session.consumeOidcAttempt()).toBe(true);
      expect(session.consumeOidcAttempt()).toBe(false);

      const key = buildNamespace(namespaceKey) + "login.oidc.attempt";
      expect(window.sessionStorage.getItem(key)).toBeNull();
    });

    it("clearLoginRedirectUrl also clears the OIDC attempt so the next deep link can retry", () => {
      const rawStorage = new StorageShim();
      const namespaceKey = "ns-oidc-attempt-paired";
      const storage = createNamespacedStorage(rawStorage, namespaceKey);
      const session = new Session(storage, createConfig("/library", namespaceKey));

      session.setLoginRedirectUrl("/library/people");
      session.markOidcAttempt();
      session.clearLoginRedirectUrl();

      const key = buildNamespace(namespaceKey) + "login.oidc.attempt";
      expect(window.sessionStorage.getItem(key)).toBeNull();
      expect(session.consumeOidcAttempt()).toBe(false);
    });

    it("onLogout clears the OIDC attempt alongside the deep link target", () => {
      const rawStorage = new StorageShim();
      const namespaceKey = "ns-oidc-attempt-logout";
      const storage = createNamespacedStorage(rawStorage, namespaceKey);
      const session = new Session(storage, createConfig("/library", namespaceKey));

      session.markOidcAttempt();
      session.onLogout(true);

      const key = buildNamespace(namespaceKey) + "login.oidc.attempt";
      expect(window.sessionStorage.getItem(key)).toBeNull();
    });
  });

  describe("Photo cache invalidation on reset", () => {
    // Session.reset() dynamically imports model/photo and calls
    // Photo.clearCache() so metadata fetched under one role cannot leak
    // to another after logout, login, or role change. Pin the contract
    // here because the cache lives in a separate module and is wired
    // up via a runtime import — easy to break without noticing.
    it("clears the Photo LRU cache when reset() runs", async () => {
      const storage = new StorageShim();
      const session = new Session(storage, $config);

      Photo._cache.clear();
      Photo._cache.set("uid-pre-reset", { UID: "uid-pre-reset", Title: "Cached" });
      expect(Photo._cache.has("uid-pre-reset")).toBe(true);

      session.reset();

      // The dynamic import resolves on the microtask queue.
      await flushMicrotasks();

      expect(Photo._cache.has("uid-pre-reset")).toBe(false);
    });

    // End-to-end repro of the post-logout race spec Open Question #1
    // describes: an in-flight Photo.findCached() under role A must
    // neither re-seed Photo._cache after Session.reset() has wiped it
    // NOR resolve to role-A data that a caller's .then handler could
    // route into role-B UI. The ModelCache epoch counter rejects the
    // stale fetch so both guarantees hold.
    it("rejects in-flight findCached() after reset() so neither cache nor UI sees role-A data", async () => {
      const storage = new StorageShim();
      const session = new Session(storage, $config);

      Photo._cache.clear();

      let resolveFind;
      const findSpy = vi.spyOn(Photo.prototype, "find").mockImplementation(
        () =>
          new Promise((res) => {
            resolveFind = res;
          })
      );

      // Open the sidebar under role A — issues Photo.findCached().
      const inFlight = Photo.findCached("uid-leak");
      // Let the loader actually run.
      await Promise.resolve();

      // Logout while the request is still pending.
      session.reset();
      await flushMicrotasks();
      expect(Photo._cache.size()).toBe(0);

      // Backend response from role A finally arrives.
      resolveFind(new Photo({ UID: "uid-leak", Title: "Role A" }));

      // The promise rejects — both guarantees hold:
      //   1. cache stays empty (next read reissues under role B)
      //   2. waiter's .then never fires (no role-A data into UI)
      await expect(inFlight).rejects.toThrow(/stale fetch/i);
      expect(Photo._cache.has("uid-leak")).toBe(false);
      expect(Photo._cache.size()).toBe(0);

      findSpy.mockRestore();
    });
  });

  // A10 contract: isUser / isAdmin / isSuperAdmin must always return a Boolean,
  // so bindings like `:disabled="isAdmin"` never pass null/undefined to a
  // Vuetify Boolean prop.
  describe("isUser / isAdmin / isSuperAdmin Boolean contract", () => {
    it("return Boolean false when no user is loaded", () => {
      const session = new Session(new StorageShim(), $config);
      for (const fn of ["isUser", "isAdmin", "isSuperAdmin"]) {
        const result = session[fn]();
        expect(typeof result, fn).toBe("boolean");
        expect(result, fn).toBe(false);
      }
    });
    it("return Boolean true for an admin user (super-admin only for isSuperAdmin)", () => {
      const session = new Session(new StorageShim(), $config);
      session.setData({ user: { ID: 1, Name: "admin", Role: "admin", SuperAdmin: true } });
      for (const fn of ["isUser", "isAdmin", "isSuperAdmin"]) {
        expect(typeof session[fn](), fn).toBe("boolean");
        expect(session[fn](), fn).toBe(true);
      }
      session.deleteData();
    });
    it("isSuperAdmin returns Boolean false for a non-super admin", () => {
      const session = new Session(new StorageShim(), $config);
      session.setData({ user: { ID: 2, Name: "ops", Role: "admin", SuperAdmin: false } });
      expect(typeof session.isSuperAdmin()).toBe("boolean");
      expect(session.isSuperAdmin()).toBe(false);
      session.deleteData();
    });
  });

  describe("logoutEverywhere", () => {
    it("revokes each peer session server-side, clears their storage, then signs out locally", async () => {
      // Mirror the app: Session is constructed with a NamespacedStorage wrapper
      // (getAppStorage), so logoutEverywhere must unwrap to the raw backend.
      const raw = new StorageShim();
      const appStorage = createNamespacedStorage(raw, "ns-current");
      const session = new Session(appStorage, createConfig("/", "ns-current"));

      // Seed two peer sessions directly in the raw backend, as the app stores them.
      const pro2 = buildNamespace("ns-pro-2");
      const portal = buildNamespace("ns-portal");
      raw.setItem(pro2 + "session.token", "tok2");
      raw.setItem(pro2 + "instance.url", "https://app.example.com/i/pro-2/");
      raw.setItem(portal + "session.token", "tokp");
      raw.setItem(portal + "instance.url", "https://app.example.com/");

      const fetchCalls = [];
      const originalFetch = window.fetch;
      window.fetch = (url, opts) => {
        fetchCalls.push({ url, token: opts?.headers?.["X-Auth-Token"], method: opts?.method });
        return Promise.resolve({ ok: true });
      };
      const logoutSpy = vi.spyOn(session, "logout").mockResolvedValue(undefined);

      try {
        await session.logoutEverywhere(true);
      } finally {
        window.fetch = originalFetch;
      }

      // Both peers were revoked with their own token via DELETE.
      expect(fetchCalls).toHaveLength(2);
      expect(fetchCalls.every((c) => c.method === "DELETE")).toBe(true);
      expect(fetchCalls.map((c) => c.url).sort()).toEqual([
        "https://app.example.com/api/v1/session",
        "https://app.example.com/i/pro-2/api/v1/session",
      ]);
      expect(fetchCalls.find((c) => c.url.includes("pro-2")).token).toBe("tok2");
      // Peer storage was cleared from the raw backend (no double-prefixed leftovers).
      expect(raw.getItem(pro2 + "session.token")).toBeNull();
      expect(raw.getItem(portal + "session.token")).toBeNull();
      expect(raw.getItem(pro2 + "instance.url")).toBeNull();
      expect(logoutSpy).toHaveBeenCalledWith(true);
    });

    it("still signs out locally on a standalone deployment with no peers", async () => {
      const storage = new StorageShim();
      const session = new Session(storage, createConfig("/", "ns-current"));
      const logoutSpy = vi.spyOn(session, "logout").mockResolvedValue(undefined);
      await session.logoutEverywhere();
      expect(logoutSpy).toHaveBeenCalledTimes(1);
    });

    it("signOut revokes peers and clears their storage for the /logout route guard", () => {
      // The /logout route guard calls signOut() synchronously; it must still fan
      // out the cluster-wide revocation, not just drop the current session.
      const raw = new StorageShim();
      const appStorage = createNamespacedStorage(raw, "ns-current");
      const session = new Session(appStorage, createConfig("/", "ns-current"));

      const pro2 = buildNamespace("ns-pro-2");
      raw.setItem(pro2 + "session.token", "tok2");
      raw.setItem(pro2 + "instance.url", "https://app.example.com/i/pro-2/");

      const fetchCalls = [];
      const originalFetch = window.fetch;
      window.fetch = (url, opts) => {
        fetchCalls.push({ url, method: opts?.method, token: opts?.headers?.["X-Auth-Token"] });
        return Promise.resolve({ ok: true });
      };
      const onLogoutSpy = vi.spyOn(session, "onLogout").mockReturnValue(Promise.resolve());

      try {
        // Synchronous: returns this so the route guard can proceed immediately.
        expect(session.signOut()).toBe(session);
      } finally {
        window.fetch = originalFetch;
      }

      // The peer was revoked server-side and its storage cleared synchronously.
      expect(fetchCalls).toEqual([{ url: "https://app.example.com/i/pro-2/api/v1/session", method: "DELETE", token: "tok2" }]);
      expect(raw.getItem(pro2 + "session.token")).toBeNull();
      expect(onLogoutSpy).toHaveBeenCalledWith(true);
    });

    it("delegates the Portal session to the Portal OP on a cluster-OIDC Sign-Out (no instance-side Portal DELETE)", async () => {
      // With RP-initiated logout enabled, the instance must NOT revoke the Portal
      // session itself — the Portal's end-session endpoint ends it and performs the
      // upstream RP-logout. The instance still revokes peer instances and clears all
      // peer storage (including the Portal's stale token).
      const raw = new StorageShim();
      const appStorage = createNamespacedStorage(raw, "ns-current");
      const config = createConfig("/library", "ns-current");
      config.values.ext = { oidc: { enabled: true, cluster: true, logout: true, portalLoginUri: "https://app.example.com/portal/login" } };
      const session = new Session(appStorage, config);
      session.provider = "oidc";

      const pro2 = buildNamespace("ns-pro-2");
      const portal = buildNamespace("ns-portal");
      raw.setItem(pro2 + "session.token", "tok2");
      raw.setItem(pro2 + "instance.url", "https://app.example.com/i/pro-2/");
      raw.setItem(portal + "session.token", "tokp");
      raw.setItem(portal + "instance.url", "https://app.example.com/");
      raw.setItem(portal + "instance.portal", "true"); // Portal flags its own session

      const fetchCalls = [];
      const originalFetch = window.fetch;
      window.fetch = (url, opts) => {
        fetchCalls.push({ url, method: opts?.method });
        return Promise.resolve({ ok: true });
      };
      try {
        await session.revokePeerSessions();
      } finally {
        window.fetch = originalFetch;
      }

      // Only the peer instance was DELETEd; the Portal session was NOT revoked here.
      expect(fetchCalls).toEqual([{ url: "https://app.example.com/i/pro-2/api/v1/session", method: "DELETE" }]);
      // Both peers' local storage is still cleared, including the Portal's stale token.
      expect(raw.getItem(pro2 + "session.token")).toBeNull();
      expect(raw.getItem(portal + "session.token")).toBeNull();
    });
  });
});
