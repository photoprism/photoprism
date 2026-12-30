import { describe, it, expect, vi, afterEach, beforeEach } from "vitest";
import { shallowMount, config as VTUConfig } from "@vue/test-utils";
import PNavigation from "component/navigation.vue";
import { buildNamespace } from "common/storage";
import clientConfig from "../config";
import { setViewportWidth } from "../helpers/viewport";

const navigationModeKey = `${buildNamespace(clientConfig.storageNamespace)}navigation.mode`;

// setDisplayWidth resizes the window for one test, since the Vuetify display breakpoints are read-only.
function setDisplayWidth(wrapper, width) {
  setViewportWidth(wrapper.vm.$vuetify.display, width);
}

function mountNavigation({
  routeName = "photos",
  routeMeta = { hideNav: false },
  isPublic = false,
  isRestricted = false,
  sessionAuth = true,
  featureOverrides = {},
  configValues = {},
  allowMock,
  denyMock,
  routerPush,
  vuetifyDisplay = { smAndDown: false },
  eventPublish,
  utilOverrides = {},
  sessionOverrides = {},
} = {}) {
  const baseConfig = VTUConfig.global.mocks.$config || {};
  const baseEvent = VTUConfig.global.mocks.$event || {};
  const baseUtil = VTUConfig.global.mocks.$util || {};
  const baseNotify = VTUConfig.global.mocks.$notify || {};

  const featureFlags = {
    files: true,
    settings: true,
    upload: true,
    account: true,
    logs: true,
    library: true,
    places: true,
    ...featureOverrides,
  };

  const values = {
    siteUrl: "http://localhost:2342/",
    usage: { filesTotal: 1024, filesUsed: 512 },
    legalUrl: configValues.legalUrl ?? null,
    legalInfo: configValues.legalInfo ?? "",
    disable: { settings: false },
    count: {},
    ...configValues,
  };

  const configMock = {
    ...baseConfig,
    getName: baseConfig.getName || vi.fn(() => "PhotoPrism"),
    getAbout: baseConfig.getAbout || vi.fn(() => "About"),
    getIcon: baseConfig.getIcon || vi.fn(() => "/icon.png"),
    getTier: baseConfig.getTier || vi.fn(() => 1),
    isPro: baseConfig.isPro || vi.fn(() => false),
    isSponsor: baseConfig.isSponsor || vi.fn(() => false),
    get: vi.fn((key) => {
      if (key === "demo") {
        return false;
      }
      if (key === "public") {
        return isPublic;
      }
      if (key === "readonly") {
        return false;
      }
      return false;
    }),
    feature: vi.fn((name) => {
      if (name in featureFlags) {
        return !!featureFlags[name];
      }
      return true;
    }),
    allow: allowMock || baseConfig.allow || vi.fn(() => true),
    deny: denyMock || vi.fn((resource, action) => (resource === "photos" && action === "access_library" ? isRestricted : false)),
    values,
    disconnected: false,
    page: { title: "Photos" },
    test: false,
  };

  const session = {
    auth: sessionAuth,
    isAdmin: vi.fn(() => true),
    isSuperAdmin: vi.fn(() => true),
    hasScope: vi.fn(() => false),
    getUser: vi.fn(() => ({
      getDisplayName: vi.fn(() => "Test User"),
      getAccountInfo: vi.fn(() => "test@example.com"),
      getAvatarURL: vi.fn(() => "/avatar.jpg"),
    })),
    logout: vi.fn(),
    ...sessionOverrides,
  };

  const publish = eventPublish || baseEvent.publish || vi.fn();

  const eventBus = {
    ...baseEvent,
    publish,
    subscribe: baseEvent.subscribe || vi.fn(() => "sub-id"),
    unsubscribe: baseEvent.unsubscribe || vi.fn(),
  };

  const notify = {
    ...baseNotify,
    info: baseNotify.info || vi.fn(),
    blockUI: baseNotify.blockUI || vi.fn(),
  };

  const util = {
    ...baseUtil,
    openExternalUrl: vi.fn(),
    gigaBytes: vi.fn((bytes) => bytes),
    ...utilOverrides,
  };

  const push = routerPush || vi.fn();

  const wrapper = shallowMount(PNavigation, {
    global: {
      mocks: {
        $config: configMock,
        $session: session,
        $router: { push },
        $route: { name: routeName, meta: routeMeta },
        $vuetify: { display: { smAndDown: !!vuetifyDisplay.smAndDown } },
        $event: eventBus,
        $util: util,
        $notify: notify,
        $isRtl: false,
      },
      stubs: {
        "router-link": { template: "<a><slot /></a>" },
        "v-navigation-drawer": true,
      },
    },
  });

  return {
    wrapper,
    configMock,
    session,
    eventBus,
    notify,
    util,
    push,
  };
}

describe("component/navigation", () => {
  beforeEach(() => {
    localStorage.clear();
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  describe("canViewArchived", () => {
    // mountAs mounts the navigation for a role with the given permissions on pictures.
    const mountAs = (...perms) => {
      const allow = (resource, perm) => resource === "photos" && perms.includes(perm);
      return mountNavigation({ allowMock: vi.fn(allow), denyMock: vi.fn((resource, perm) => !allow(resource, perm)) }).wrapper.vm;
    };

    it("is true for roles that may view but not delete archived pictures", () => {
      expect(mountAs("access_library", "access_archived").canViewArchived).toBe(true);
    });

    it("is false for all other roles", () => {
      expect(mountAs("access_library").canViewArchived).toBe(false);
      expect(mountAs("access_archived").canViewArchived).toBe(false);
      expect(mountAs("access_library", "access_archived", "delete").canViewArchived).toBe(false);
    });
  });

  describe("extra entries", () => {
    afterEach(() => {
      VTUConfig.global.renderStubDefaultSlot = false;
    });

    it("are part of the sidebar and the mobile menu of signed-in users", async () => {
      // The sidebar is the content of a stubbed drawer.
      VTUConfig.global.renderStubDefaultSlot = true;
      const extras = async (options) => {
        const { wrapper } = mountNavigation(options);
        await wrapper.setData({ isMini: false });
        return wrapper.findAllComponents({ name: "PNavigationExtra" }).map((e) => {
          const name = ["notice", "menu", "sub"].find((prop) => e.props(prop)) || "main";
          return e.props("settings") ? `${name} with settings` : name;
        });
      };

      expect(await extras()).toEqual(["notice", "main with settings", "sub", "menu"]);
      // Without the settings, they are main entries.
      expect(await extras({ featureOverrides: { settings: false } })).toEqual(["notice", "main", "menu"]);
      expect(await extras({ configValues: { disable: { settings: true } } })).toEqual(["notice", "main", "menu"]);
      expect(await extras({ sessionAuth: false })).toEqual([]);
    });

    it("follow the entry for users, and are not part of the sub-navigation while the sidebar is collapsed", async () => {
      VTUConfig.global.renderStubDefaultSlot = true;
      const { wrapper } = mountNavigation();
      await wrapper.setData({ isMini: false });
      const html = wrapper.html();
      const positions = ["nav-admin-users", '<p-navigation-extra-stub mini="false" menu="false" sub="true"', "nav-services"].map((s) => html.indexOf(s));
      expect(positions.every((p) => p > 0)).toBe(true);
      expect(positions).toEqual([...positions].sort((a, b) => a - b));
      await wrapper.setData({ isMini: true });
      expect(wrapper.findAllComponents({ name: "PNavigationExtra" }).map((e) => ["notice", "menu", "sub", "mini"].find((prop) => e.props(prop)))).toEqual([
        "notice",
        "mini",
        "menu",
      ]);
    });
  });

  describe("routeName", () => {
    it("returns true when current route starts with given name", () => {
      const { wrapper } = mountNavigation({ routeName: "photos_browse" });
      expect(wrapper.vm.routeName("photos")).toBe(true);
      expect(wrapper.vm.routeName("albums")).toBe(false);
    });

    it("returns false when name or route name is missing", () => {
      const { wrapper } = mountNavigation({ routeName: "" });
      expect(wrapper.vm.routeName("photos")).toBe(false);
      expect(wrapper.vm.routeName("")).toBe(false);
    });
  });

  describe("auth and visibility", () => {
    it("auth is true when session is authenticated", () => {
      const { wrapper } = mountNavigation({ sessionAuth: true, isPublic: false });
      expect(wrapper.vm.auth).toBe(true);
    });

    it("auth is true when instance is public even without session", () => {
      const { wrapper } = mountNavigation({ sessionAuth: false, isPublic: true });
      expect(wrapper.vm.auth).toBe(true);
    });

    it("auth is false when neither session nor public access is available", () => {
      const { wrapper } = mountNavigation({ sessionAuth: false, isPublic: false });
      expect(wrapper.vm.auth).toBe(false);
    });

    it("visible is false when route meta.hideNav is true", () => {
      const { wrapper } = mountNavigation({ routeMeta: { hideNav: true } });
      expect(wrapper.vm.visible).toBe(false);
    });
  });

  describe("drawer behavior", () => {
    it("toggleDrawer toggles drawer on small screens", () => {
      const { wrapper } = mountNavigation({
        vuetifyDisplay: { smAndDown: true },
        sessionAuth: true,
      });

      // Force small-screen mode and authenticated session
      setDisplayWidth(wrapper, 500);
      wrapper.vm.session.auth = true;
      wrapper.vm.isPublic = false;

      wrapper.vm.drawer = false;
      wrapper.vm.toggleDrawer({ target: {} });
      expect(wrapper.vm.drawer).toBe(true);

      wrapper.vm.toggleDrawer({ target: {} });
      expect(wrapper.vm.drawer).toBe(false);
    });

    it("toggleDrawer toggles mini mode on desktop", () => {
      const { wrapper } = mountNavigation({
        vuetifyDisplay: { smAndDown: false },
        isRestricted: false,
      });

      const initial = wrapper.vm.isMini;
      wrapper.vm.toggleDrawer({ target: {} });
      expect(wrapper.vm.isMini).toBe(!initial);
    });

    it("toggleIsMini respects restricted mode and updates localStorage", () => {
      const setItemSpy = vi.spyOn(Storage.prototype, "setItem");

      const { wrapper } = mountNavigation({ isRestricted: false });
      const initial = wrapper.vm.isMini;

      wrapper.vm.toggleIsMini();
      expect(wrapper.vm.isMini).toBe(!initial);
      expect(setItemSpy).toHaveBeenCalledWith(navigationModeKey, `${!initial}`);

      wrapper.vm.isRestricted = true;
      const before = wrapper.vm.isMini;
      wrapper.vm.toggleIsMini();
      expect(wrapper.vm.isMini).toBe(before);
    });
  });

  describe("legal navigation", () => {
    it("showLegalInfo opens external URL when legalUrl is configured", () => {
      const { wrapper, util } = mountNavigation({
        configValues: { legalUrl: "https://example.com/legal" },
      });

      wrapper.vm.showLegalInfo();
      expect(util.openExternalUrl).toHaveBeenCalledWith("https://example.com/legal");
    });

    it("showLegalInfo routes to about page when legalUrl is missing", () => {
      const { wrapper, push } = mountNavigation({
        configValues: { legalUrl: null },
      });

      wrapper.vm.showLegalInfo();
      expect(push).toHaveBeenCalledWith({ name: "about" });
    });
  });

  describe("account navigation", () => {
    it("onAccount routes to account settings when the account feature is enabled", () => {
      const { wrapper, push } = mountNavigation({ featureOverrides: { account: true } });
      wrapper.vm.onAccount();
      expect(push).toHaveBeenCalledWith({ name: "settings_account" });
    });

    it("onAccount falls back to general settings when the account feature is disabled", () => {
      const { wrapper, push } = mountNavigation({ featureOverrides: { account: false } });
      wrapper.vm.onAccount();
      expect(push).toHaveBeenCalledWith({ name: "settings" });
    });
  });

  describe("home and upload actions", () => {
    it("onHome toggles drawer on small screens and does not navigate", () => {
      const { wrapper, push } = mountNavigation({
        vuetifyDisplay: { smAndDown: true },
        routeName: "browse",
      });

      // Ensure mobile mode and authenticated session so drawer logic runs
      setDisplayWidth(wrapper, 500);
      wrapper.vm.session.auth = true;
      wrapper.vm.isPublic = false;
      wrapper.vm.drawer = false;

      wrapper.vm.onHome({ target: {} });
      expect(wrapper.vm.drawer).toBe(true);
      expect(push).not.toHaveBeenCalled();
    });

    it("onHome navigates to home on desktop when not already there", () => {
      const { wrapper, push } = mountNavigation({
        vuetifyDisplay: { smAndDown: false },
        routeName: "albums",
      });

      // Force desktop mode explicitly to avoid relying on Vuetify defaults
      setDisplayWidth(wrapper, 1280);

      wrapper.vm.onHome({ target: {} });
      expect(push).toHaveBeenCalledWith({ name: "home" });
    });

    it("openUpload publishes dialog.upload event", () => {
      const publish = vi.fn();
      const { wrapper, eventBus } = mountNavigation({ eventPublish: publish });

      wrapper.vm.openUpload();
      expect(eventBus.publish).toHaveBeenCalledWith("dialog.upload");
    });
  });

  describe("info and usage actions", () => {
    it("reloadApp shows info notification and blocks UI", () => {
      vi.useFakeTimers();
      const { wrapper, notify } = mountNavigation();
      const setTimeoutSpy = vi.spyOn(global, "setTimeout");

      wrapper.vm.reloadApp();

      expect(notify.info).toHaveBeenCalledWith("Reloading…");
      expect(notify.blockUI).toHaveBeenCalled();
      expect(setTimeoutSpy).toHaveBeenCalled();
      vi.useRealTimers();
    });

    it("showUsageInfo routes to index files", () => {
      const { wrapper, push } = mountNavigation();
      wrapper.vm.showUsageInfo();
      expect(push).toHaveBeenCalledWith({ path: "/index/files" });
    });

    it("showServerConnectionHelp routes to websockets help", () => {
      const { wrapper, push } = mountNavigation();
      wrapper.vm.showServerConnectionHelp();
      expect(push).toHaveBeenCalledWith({ path: "/help/websockets" });
    });
  });

  describe("indexing state", () => {
    it("onIndex sets indexing true for file, folder and indexing events", () => {
      const { wrapper } = mountNavigation();

      wrapper.vm.onIndex("index.file");
      expect(wrapper.vm.indexing).toBe(true);

      wrapper.vm.onIndex("index.folder");
      expect(wrapper.vm.indexing).toBe(true);

      wrapper.vm.onIndex("index.indexing");
      expect(wrapper.vm.indexing).toBe(true);
    });

    it("onIndex sets indexing false when completed", () => {
      const { wrapper } = mountNavigation();

      wrapper.vm.indexing = true;
      wrapper.vm.onIndex("index.completed");
      expect(wrapper.vm.indexing).toBe(false);
    });
  });

  describe("logout", () => {
    it("onLogout calls session.logoutEverywhere", () => {
      const logoutEverywhere = vi.fn();
      const { wrapper, session } = mountNavigation({
        sessionOverrides: { logoutEverywhere },
      });

      wrapper.vm.onLogout();
      expect(session.logoutEverywhere).toHaveBeenCalled();
    });
  });
});
