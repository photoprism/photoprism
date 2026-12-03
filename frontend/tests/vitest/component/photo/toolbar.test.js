import { describe, it, expect, vi, afterEach } from "vitest";
import { shallowMount, config as VTUConfig } from "@vue/test-utils";
import PPhotoToolbar from "component/photo/toolbar.vue";
import { photoOptions } from "common/sort";
import { PhotoTypes } from "options/options";
import { reactive } from "vue";
import * as contexts from "options/contexts";
import "../../fixtures";

// mountToolbar mounts the toolbar with configurable scope and accessibility settings.
function mountToolbar({
  context = contexts.Photos,
  embedded = false,
  filter = {
    q: "",
    country: "",
    camera: 0,
    year: 0,
    month: 0,
    color: "",
    label: "",
    order: "newest",
    latlng: null,
  },
  staticFilter = {},
  settings = { view: "mosaic" },
  featuresOverrides = {},
  searchOverrides = {},
  allowMock,
  display,
  refresh = vi.fn(),
  updateFilter = vi.fn(),
  updateQuery = vi.fn(),
  eventPublish,
  routerOverrides = {},
  clipboard,
  openUrlSpy,
  hoverSettings = reactive({ enabled: false }),
  stubs = {},
} = {}) {
  const baseConfig = VTUConfig.global.mocks.$config;
  const baseSettings = baseConfig.getSettings ? baseConfig.getSettings() : { features: {} };

  const features = {
    ...(baseSettings.features || {}),
    upload: true,
    delete: true,
    settings: true,
    ...featuresOverrides,
  };

  const search = {
    listView: true,
    ...searchOverrides,
  };

  const configMock = {
    ...baseConfig,
    getSettings: vi.fn(() => ({
      ...baseSettings,
      features,
      search,
    })),
    allow: allowMock || vi.fn(() => true),
    values: {
      countries: [],
      cameras: [],
      categories: [],
      ...(baseConfig.values || {}),
    },
  };

  const publish = eventPublish || vi.fn();

  const router = {
    push: vi.fn(),
    resolve: vi.fn((route) => ({
      href: `/library/${route.name || "browse"}`,
    })),
    ...routerOverrides,
  };

  const clipboardMock =
    clipboard ||
    {
      clear: vi.fn(),
    };

  const baseUtil = VTUConfig.global.mocks.$util || {};
  const util = {
    ...baseUtil,
    openUrl: openUrlSpy || vi.fn(),
    shouldOpenOnHover: () => hoverSettings.enabled,
  };

  const component = display ? { ...PPhotoToolbar, computed: { ...PPhotoToolbar.computed, $vuetify: () => ({ display }) } } : PPhotoToolbar;
  const wrapper = shallowMount(component, {
    props: {
      context,
      sortOptions: photoOptions(context === contexts.Archive ? "archive" : "browse"),
      filter,
      staticFilter,
      settings,
      embedded,
      refresh,
      updateFilter,
      updateQuery,
    },
    global: {
      mocks: {
        $config: configMock,
        $session: { isSuperAdmin: vi.fn(() => false) },
        $event: {
          ...(VTUConfig.global.mocks.$event || {}),
          publish,
        },
        $router: router,
        $clipboard: clipboardMock,
        $util: util,
      },
      stubs: {
        ...(display ? {
          VForm: { template: "<form><slot /></form>" },
          VToolbar: { template: "<div><slot /></div>" },
          VMenu: { name: "VMenu", props: ["openOnHover"], template: '<div><slot name="activator" :props="{}" /><slot /></div>' },
        } : {}),
        PActionMenu: true,
        PConfirmDialog: true,
        ...stubs,
      },
    },
  });

  return {
    wrapper,
    configMock,
    publish,
    router,
    clipboard: clipboardMock,
    refresh,
    updateFilter,
    updateQuery,
    openUrl: util.openUrl,
  };
}

describe("component/photo/toolbar", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  describe("menuActions", () => {
    it("shows upload and docs actions for photos context when upload is allowed", () => {
      const { wrapper } = mountToolbar();

      const actions = wrapper.vm.menuActions();
      const byName = (name) => actions.find((a) => a.name === name);

      const refreshAction = byName("refresh");
      const uploadAction = byName("upload");
      const docsAction = byName("docs");
      const troubleshootingAction = byName("troubleshooting");

      expect(refreshAction).toBeDefined();
      expect(uploadAction).toBeDefined();
      expect(docsAction).toBeDefined();
      expect(troubleshootingAction).toBeDefined();

      expect(refreshAction.visible).toBe(true);
      expect(uploadAction.visible).toBe(true);
      expect(docsAction.visible).toBe(true);
      expect(troubleshootingAction.visible).toBe(false);
    });

    it("hides upload action in archive and hidden contexts", () => {
      const { wrapper: archiveWrapper } = mountToolbar({ context: contexts.Archive });
      const archiveActions = archiveWrapper.vm.menuActions();
      const archiveUpload = archiveActions.find((a) => a.name === "upload");
      const archiveDocs = archiveActions.find((a) => a.name === "docs");
      const archiveTroubleshooting = archiveActions.find((a) => a.name === "troubleshooting");

      expect(archiveUpload).toBeDefined();
      expect(archiveDocs).toBeDefined();
      expect(archiveTroubleshooting).toBeDefined();

      expect(archiveUpload.visible).toBe(false);
      expect(archiveDocs.visible).toBe(true);
      expect(archiveTroubleshooting.visible).toBe(false);

      const { wrapper: hiddenWrapper } = mountToolbar({ context: contexts.Hidden });
      const hiddenActions = hiddenWrapper.vm.menuActions();
      const hiddenUpload = hiddenActions.find((a) => a.name === "upload");
      const hiddenDocs = hiddenActions.find((a) => a.name === "docs");
      const hiddenTroubleshooting = hiddenActions.find((a) => a.name === "troubleshooting");

      expect(hiddenUpload).toBeDefined();
      expect(hiddenDocs).toBeDefined();
      expect(hiddenTroubleshooting).toBeDefined();

      expect(hiddenUpload.visible).toBe(false);
      expect(hiddenDocs.visible).toBe(false);
      expect(hiddenTroubleshooting.visible).toBe(true);
    });

    it("invokes refresh prop and publishes upload dialog events on click", () => {
      const refresh = vi.fn();
      const publish = vi.fn();
      const { wrapper } = mountToolbar({ refresh, eventPublish: publish });

      const actions = wrapper.vm.menuActions();
      const refreshAction = actions.find((a) => a.name === "refresh");
      const uploadAction = actions.find((a) => a.name === "upload");

      expect(refreshAction).toBeDefined();
      expect(uploadAction).toBeDefined();

      refreshAction.click();
      expect(refresh).toHaveBeenCalledTimes(1);

      uploadAction.click();
      expect(publish).toHaveBeenCalledWith("dialog.upload");
    });
  });

  describe("view handling", () => {
    it("setView keeps list when listView search setting is enabled", () => {
      const refresh = vi.fn();
      const { wrapper } = mountToolbar({
        refresh,
        searchOverrides: { listView: true },
      });

      wrapper.vm.expanded = true;
      wrapper.vm.setView("list");

      expect(refresh).toHaveBeenCalledWith({ view: "list" });
      expect(wrapper.vm.expanded).toBe(false);
    });

    it("setView falls back to mosaic when list view is disabled", () => {
      const refresh = vi.fn();
      const { wrapper } = mountToolbar({
        refresh,
        searchOverrides: { listView: false },
      });

      wrapper.vm.expanded = true;
      wrapper.vm.setView("list");

      expect(refresh).toHaveBeenCalledWith({ view: "mosaic" });
      expect(wrapper.vm.expanded).toBe(false);
    });
  });

  describe("sortOptions", () => {
    it("provides archive-specific sort options for archive context", () => {
      const { wrapper } = mountToolbar({ context: contexts.Archive });

      const values = wrapper.vm.sortOptions.map((o) => o.value);
      expect(values).toContain("archived");
      expect(values).not.toContain("similar");
      expect(values).not.toContain("relevance");
    });

    it("includes similarity and relevance options in default photos context", () => {
      const { wrapper } = mountToolbar({ context: contexts.Photos });

      const values = wrapper.vm.sortOptions.map((o) => o.value);
      expect(values).toContain("similar");
      expect(values).toContain("relevance");
    });
  });

  describe("sort visibility and compact view", () => {
    it("shows sorting inside the search field even when all management permissions are denied", () => {
      const { wrapper } = mountToolbar({
        allowMock: () => false,
        display: { smAndDown: false, mdAndUp: true },
        stubs: { VTextField: { template: '<div><slot name="prepend-inner" /><slot name="append-inner" /></div>' } },
      });
      expect(wrapper.get(".input-search").findComponent({ name: "PSortMenu" }).exists()).toBe(true);
    });
    it("replaces the desktop view toggle with a menu on small displays", () => {
      const { wrapper } = mountToolbar({ display: { smAndDown: true, mdAndUp: false } });
      expect(wrapper.findComponent({ name: "VBtnToggle" }).exists()).toBe(false);
      expect(wrapper.find(".action-view").exists()).toBe(true);
      expect(wrapper.vm.viewOptions.map((item) => item.icon)).toEqual(["mdi-view-column", "mdi-view-list", "mdi-view-comfy"]);
    });
    it("omits List from the compact menu when disabled", () => {
      const { wrapper } = mountToolbar({ display: { smAndDown: true, mdAndUp: false }, searchOverrides: { listView: false } });
      expect(wrapper.vm.viewOptions.map((item) => item.value)).toEqual(["cards", "mosaic"]);
    });
    it("retains the view toggle on larger displays", () => {
      const { wrapper } = mountToolbar({ display: { smAndDown: false, mdAndUp: true } });
      expect(wrapper.findComponent({ name: "VBtnToggle" }).exists()).toBe(true);
      expect(wrapper.find(".action-view").exists()).toBe(false);
    });
  });

  it("updates the compact menu hover preference without remounting", async () => {
    const hoverSettings = reactive({ enabled: false });
    const { wrapper } = mountToolbar({ display: { smAndDown: true, mdAndUp: false }, hoverSettings });
    const menu = wrapper.findComponent({ name: "VMenu" });
    expect(menu.props("openOnHover")).toBe(false);
    hoverSettings.enabled = true;
    await wrapper.vm.$nextTick();
    expect(menu.props("openOnHover")).toBe(true);
  });

  describe("media filters", () => {
    it("offers the specified media types including an empty All Media value", () => {
      const { wrapper } = mountToolbar();
      expect(wrapper.vm.showMediaType).toBe(true);
      expect(wrapper.vm.mediaOptions).toEqual([{ value: "", text: "All Media" }, ...PhotoTypes()]);
    });

    it.each(["video", "live", "animated", "audio"])("shows the static %s type as read-only", (type) => {
      const { wrapper } = mountToolbar({
        staticFilter: { [type]: "true" },
        filter: { type: "raw" },
        display: { smAndDown: false, mdAndUp: true },
        stubs: { VExpandTransition: false, VCard: false, VCardText: false, VRow: false, VCol: false },
      });
      const select = wrapper.get(".p-media-type-select").getComponent({ name: "VSelect" });
      expect(select.props("modelValue")).toBe(type);
      expect(select.props("items")).toEqual(PhotoTypes().filter((item) => item.value === type));
      expect(select.props("readonly")).toBe(true);
    });

    it.each([
      [{ photo: "true" }, "stacks", ["", "image", "raw", "live"]],
      [{ photo: "true" }, "scans", ["", "image", "raw", "live"]],
      [{}, "mono:true quality:3 photo:true", ["", "image", "raw", "live"]],
      [{ media: "true" }, "", ["", "live", "video", "audio", "animated"]],
    ])("limits options to the page scope %j / %s", (staticFilter, q, values) => {
      const { wrapper } = mountToolbar({ staticFilter, filter: { q } });
      expect(wrapper.vm.mediaOptions.map((item) => item.value)).toEqual(values);
    });

    it.each([["vectors", "vector"], ["documents", "document"]])("shows only the named type for %s and updates after navigation", async (q, type) => {
      const { wrapper } = mountToolbar({ filter: { q } });
      expect(wrapper.vm.showMediaType).toBe(true);
      expect(wrapper.vm.fixedMediaType).toBe(type);
      expect(wrapper.vm.mediaOptions.map((item) => item.value)).toEqual([type]);
      await wrapper.setProps({ filter: { q: "cats" } });
      expect(wrapper.vm.fixedMediaType).toBe("");
      expect(wrapper.vm.mediaOptions).toEqual([{ value: "", text: "All Media" }, ...PhotoTypes()]);
    });

    it.each(["live", "raw", "animated", "audio", "video", "monochrome", "cats documents"])("keeps the selector and selected RAW for search %s", async (q) => {
      const { wrapper } = mountToolbar({ filter: { q: "", type: "raw" } });
      await wrapper.setProps({ filter: { q, type: "raw" } });
      expect(wrapper.vm.showMediaType).toBe(true);
      expect(wrapper.vm.mediaOptions).toEqual([{ value: "", text: "All Media" }, ...PhotoTypes()]);
      expect(wrapper.props("filter").type).toBe("raw");
    });

    it("hides the selector on embedded lists", () => {
      const { wrapper } = mountToolbar({ embedded: true });
      expect(wrapper.vm.showMediaType).toBe(false);
      expect(wrapper.findComponent({ name: "PSortMenu" }).exists()).toBe(false);
    });
  });

  describe("delete actions", () => {
    it("deleteAll opens confirmation dialog only when delete is allowed", () => {
      const allowAll = vi.fn(() => true);
      const { wrapper } = mountToolbar({
        allowMock: allowAll,
        featuresOverrides: { delete: true },
      });

      wrapper.vm.deleteAll();
      expect(wrapper.vm.dialog.delete).toBe(true);

      const denyDelete = vi.fn((resource, action) => {
        if (resource === "photos" && action === "delete") {
          return false;
        }
        return true;
      });
      const { wrapper: noDeleteWrapper } = mountToolbar({
        allowMock: denyDelete,
        featuresOverrides: { delete: true },
      });

      noDeleteWrapper.vm.deleteAll();
      expect(noDeleteWrapper.vm.dialog.delete).toBe(false);
    });

    it("batchDelete posts delete request and clears clipboard on success", async () => {
      const clipboard = { clear: vi.fn() };
      const { default: $notify } = await import("common/notify");
      const { default: $api } = await import("common/api");

      const postSpy = vi.spyOn($api, "post").mockResolvedValue({ data: {} });
      const notifySpy = vi.spyOn($notify, "success");

      const { wrapper } = mountToolbar({
        clipboard,
        featuresOverrides: { delete: true },
      });

      wrapper.vm.dialog.delete = true;

      await wrapper.vm.batchDelete();

      expect(postSpy).toHaveBeenCalledWith("batch/photos/delete", { all: true });
      expect(wrapper.vm.dialog.delete).toBe(false);
      expect(notifySpy).toHaveBeenCalledWith("Permanently deleted");
      expect(clipboard.clear).toHaveBeenCalledTimes(1);
    });
  });

  describe("browse actions", () => {
    it("clearLocation navigates back to browse list", () => {
      const push = vi.fn();
      const { wrapper } = mountToolbar({
        routerOverrides: {
          push,
        },
      });

      wrapper.vm.clearLocation();
      expect(push).toHaveBeenCalledWith({ name: "browse" });
    });

    it("onBrowse opens places browse in new tab on desktop", () => {
      const push = vi.fn();
      const openUrlSpy = vi.fn();

      const staticFilter = { q: "country:US" };
      const { wrapper, router, openUrl } = mountToolbar({
        staticFilter,
        routerOverrides: {
          push,
          resolve: vi.fn((route) => ({
            href: `/library/${route.name}?q=${route.query?.q || ""}`,
          })),
        },
        openUrlSpy,
      });

      wrapper.vm.onBrowse();

      expect(push).not.toHaveBeenCalled();
      expect(router.resolve).toHaveBeenCalledWith({ name: "places_browse", query: staticFilter });
      expect(openUrl).toHaveBeenCalledWith("/library/places_browse?q=country:US");
    });
  });

  describe("countryOptions", () => {
    it("localizes the name of the unknown country from the server list", () => {
      const ctx = {
        all: { countries: [{ ID: "", Name: "All Countries" }] },
        config: { countries: [{ ID: "de", Name: "Germany" }, { ID: "zz", Name: "Unknown" }] },
        $gettext: (msgid) => (msgid === "Unknown" ? "Unbekannt" : msgid),
      };
      expect(PPhotoToolbar.computed.countryOptions.call(ctx)).toEqual([
        { ID: "", Name: "All Countries" },
        { ID: "de", Name: "Germany" },
        { ID: "zz", Name: "Unbekannt" },
      ]);
      expect(ctx.config.countries[1].Name).toBe("Unknown");
    });
  });
});
