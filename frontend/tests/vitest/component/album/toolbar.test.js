import { describe, it, expect, vi, afterEach } from "vitest";
import { shallowMount, config } from "@vue/test-utils";
import PAlbumToolbar from "component/album/toolbar.vue";
import { $session } from "app/session";
import PSortMenu from "component/sort/menu.vue";

let wrapper;
afterEach(() => {
  wrapper?.unmount();
  vi.restoreAllMocks();
});

// mountToolbar supplies the session and route state used by album controls.
function mountToolbar(role = "admin", q = "cat", order = "newest", query = { q: "cat", order: "size" }) {
  vi.spyOn($session, "getUser").mockReturnValue({ Role: role });
  const updateQuery = vi.fn();
  const replace = vi.fn();
  wrapper = shallowMount(PAlbumToolbar, {
    props: { album: { UID: "as6sg6bxpogaaba8", Title: "Album", Order: order, getId: () => "as6sg6bxpogaaba8" }, filter: { q }, settings: { view: "cards" }, updateQuery },
    global: { renderStubDefaultSlot: true, stubs: {
      VMenu: { template: '<div><slot name="activator" :props="{}" /><slot /></div>' },
      VTextField: {
        name: "VTextField",
        props: ["variant", "rounded", "color", "bgColor"],
        methods: { focus() {}, blur() {} },
        template: '<div><slot name="append-inner" /></div>',
      },
    }, mocks: {
      $config: { ...config.global.mocks.$config, albumCategories: () => [] },
      $route: { query, meta: {} }, $router: { replace },
    } },
  });
  return { updateQuery, replace };
}

describe("album toolbar controls", () => {
  it.each([
    ["oldest", {}, "newest-desc"],
    ["oldest", { order: "title", reverse: "true" }, "title-desc"],
    ["title", { reverse: "true" }, "title-desc"],
  ])("passes the %s album order with URL %j to the sort menu as %s", (order, query, expected) => {
    mountToolbar("admin", "cat", order, query);
    expect(wrapper.findComponent(PSortMenu).props("modelValue")).toBe(expected);
  });
  it.each(["size-asc", "added-desc"])("keeps submitted search when selecting the %s order", async (order) => {
    const { replace } = mountToolbar();
    const write = vi.spyOn(Storage.prototype, "setItem");
    await wrapper.findComponent(PSortMenu).vm.$emit("update:modelValue", order);
    expect(write).not.toHaveBeenCalled();
    expect(wrapper.props("album").Order).toBe("newest");
    expect(replace).toHaveBeenCalledWith({ query: { q: "cat", order } });
  });
  it.each([
    [0, "0.2", "0.2"],
    [0.5, "0.2", "0.54"],
    [0.5, "0.7", "0.7"],
    [0.5, undefined, "0.54"],
    [0.5, "invalid", "0.54"],
    [1, "0.2", "0.2"],
  ])("applies the toolbar shade at %s collapse with sample %s", async (collapseProgress, shade, expected) => {
    mountToolbar();
    const coverStyle = shade === undefined ? {} : { "--album-toolbar-shade": shade };
    await wrapper.setProps({ compact: collapseProgress === 1, collapseProgress, coverStyle });
    expect(wrapper.vm.toolbarStyle["--album-toolbar-shade"]).toBe(expected);
    expect(wrapper.vm.toolbarStyle["--album-toolbar-opacity"]).toBe(collapseProgress);
  });
  it("keeps the cover visible behind the open search field", async () => {
    mountToolbar();
    await wrapper.setData({ searchOpen: false });
    await wrapper.setProps({ compact: false, collapseProgress: 0, coverStyle: { "--album-cover-ink": "#fff", "--album-toolbar-shade": "0.2" } });
    expect(wrapper.vm.toolbarStyle["--album-toolbar-opacity"]).toBe(0);
    expect(wrapper.vm.toolbarStyle["--album-cover-ink"]).toBe("#fff");
    expect(wrapper.vm.toolbarStyle["--album-toolbar-shade"]).toBe("0.2");
    await wrapper.setProps({ collapseProgress: 0.5 });
    expect(wrapper.vm.toolbarStyle["--album-toolbar-opacity"]).toBe(0.5);
    expect(wrapper.vm.toolbarStyle["--album-toolbar-shade"]).toBe("0.54");
    await wrapper.setData({ searchOpen: true });
    expect(wrapper.vm.toolbarStyle["--album-toolbar-opacity"]).toBe(0.5);
    expect(wrapper.find(".album-toolbar--cover").exists()).toBe(true);
    const field = wrapper.findComponent({ name: "VTextField" });
    expect(field.props()).toMatchObject({ variant: "solo", rounded: "pill", color: "surface-variant", bgColor: "bg-transparent" });
    expect(field.classes()).toContain("background-inherit");
  });
  it("retains the selected view when sorting after a search", () => {
    const { replace } = mountToolbar();
    wrapper.vm.setView("mosaic");
    expect(replace).toHaveBeenLastCalledWith({ query: { q: "cat", order: "size", view: "mosaic" } });
    wrapper.vm.$route.query.view = "mosaic";
    wrapper.vm.$route.query.reverse = "true";
    wrapper.findComponent(PSortMenu).vm.$emit("update:modelValue", "title");
    expect(replace).toHaveBeenLastCalledWith({ query: { q: "cat", order: "title", view: "mosaic" } });
  });
  it("offers shared photo sort options and styles the cover menu", async () => {
    mountToolbar();
    const menu = wrapper.findComponent(PSortMenu);
    expect(menu.props("options").map(({ value }) => value)).toEqual([
      "newest", "title", "name", "size", "duration", "added", "relevance",
    ]);
    expect(menu.props("options")[0].text).toBe("Newest");
    expect(menu.props("listClass")).toBe("");
    await wrapper.setProps({ compact: false });
    expect(menu.props("listClass")).toBe("album-overlay-menu");
  });
  it("clears search without changing order and submits a draft", () => {
    const { updateQuery } = mountToolbar();
    wrapper.vm.clearSearch();
    expect(updateQuery).toHaveBeenLastCalledWith({ q: "" });
    wrapper.vm.searchText = "zebra";
    wrapper.vm.submitSearch();
    expect(updateQuery).toHaveBeenLastCalledWith({ q: "zebra" });
  });
  it("restores the album toolbar when focus leaves an unsubmitted search", async () => {
    const { updateQuery } = mountToolbar();
    await wrapper.setProps({ filter: { q: "" }, compact: false, collapseProgress: 0 });
    await wrapper.setData({ searchOpen: true, searchText: "zebra" });
    await wrapper.find(".album-search-field").trigger("focusout");
    expect(wrapper.find(".album-search-field").exists()).toBe(false);
    expect(wrapper.find(".action-album-search").exists()).toBe(true);
    expect(wrapper.vm.searchText).toBe("");
    expect(updateQuery).not.toHaveBeenCalled();
  });
  it("applies an unsubmitted search when the keyboard closes on a touch device", async () => {
    const { updateQuery } = mountToolbar();
    await wrapper.setProps({ filter: { q: "" } });
    await wrapper.setData({ searchOpen: true, searchText: "zebra" });
    wrapper.vm.onSearchPointerDown({ pointerType: "touch" });
    await wrapper.find(".album-search-field").trigger("focusout");
    expect(updateQuery).toHaveBeenCalledWith({ q: "zebra" });
  });
  it("discards an unsubmitted search when a mouse user leaves the field", async () => {
    const { updateQuery } = mountToolbar();
    await wrapper.setProps({ filter: { q: "" } });
    await wrapper.setData({ searchOpen: true, searchText: "zebra" });
    wrapper.vm.onSearchPointerDown({ pointerType: "mouse" });
    await wrapper.find(".album-search-field").trigger("focusout");
    expect(updateQuery).not.toHaveBeenCalled();
    expect(wrapper.vm.searchText).toBe("");
  });
  it("keeps the active query when the keyboard closes without changes", async () => {
    const { updateQuery } = mountToolbar();
    wrapper.vm.onSearchPointerDown({ pointerType: "touch" });
    await wrapper.find(".album-search-field").trigger("focusout");
    expect(updateQuery).not.toHaveBeenCalled();
    expect(wrapper.vm.searchOpen).toBe(true);
  });
  it.each([
    ["touch", 1],
    ["mouse", 0],
  ])("closes the keyboard after a %s user submits a search", (pointerType, blurs) => {
    const { updateQuery } = mountToolbar();
    const blur = vi.spyOn(wrapper.vm.$refs.search, "blur");
    wrapper.vm.onSearchPointerDown({ pointerType });
    wrapper.vm.searchText = "zebra";
    wrapper.vm.submitSearch();
    expect(updateQuery).toHaveBeenLastCalledWith({ q: "zebra" });
    expect(blur).toHaveBeenCalledTimes(blurs);
  });
  it("offers a search key on the on-screen keyboard", () => {
    mountToolbar();
    expect(wrapper.find(".album-search-field").attributes("enterkeyhint")).toBe("search");
  });
  it("closes the keyboard when a touch outside the toolbar scrolls the page", () => {
    mountToolbar();
    const blur = vi.spyOn(wrapper.vm.$refs.search, "blur");
    const add = vi.spyOn(document, "addEventListener");
    const field = wrapper.find(".album-search-field").element;
    wrapper.vm.onSearchPointerDown({ pointerType: "touch" });
    wrapper.vm.onSearchFocusIn({ target: field });
    expect(add).toHaveBeenCalledWith("touchmove", wrapper.vm.onSearchTouchMove, { capture: true, passive: true });
    wrapper.vm.onSearchTouchStart({ target: document.body, touches: [{ clientX: 100, clientY: 400 }] });
    wrapper.vm.onSearchTouchMove({ touches: [{ clientX: 100, clientY: 390 }] });
    expect(blur).not.toHaveBeenCalled();
    wrapper.vm.onSearchTouchMove({ touches: [{ clientX: 100, clientY: 380 }] });
    expect(blur).toHaveBeenCalledTimes(1);
  });
  it("keeps the keyboard open for touches inside the toolbar and after focus leaves the field", () => {
    mountToolbar();
    const blur = vi.spyOn(wrapper.vm.$refs.search, "blur");
    const remove = vi.spyOn(document, "removeEventListener");
    const field = wrapper.find(".album-search-field").element;
    wrapper.vm.onSearchPointerDown({ pointerType: "touch" });
    wrapper.vm.onSearchFocusIn({ target: field });
    wrapper.vm.onSearchTouchStart({ target: field, touches: [{ clientX: 100, clientY: 20 }] });
    wrapper.vm.onSearchTouchMove({ touches: [{ clientX: 100, clientY: 200 }] });
    expect(blur).not.toHaveBeenCalled();
    wrapper.vm.onSearchFocusOut({ target: field, relatedTarget: document.body });
    expect(remove).toHaveBeenCalledWith("touchmove", wrapper.vm.onSearchTouchMove, { capture: true });
  });
  it("ignores scroll gestures while a mouse user types", () => {
    mountToolbar();
    const add = vi.spyOn(document, "addEventListener");
    wrapper.vm.onSearchPointerDown({ pointerType: "mouse" });
    wrapper.vm.onSearchFocusIn({ target: wrapper.find(".album-search-field").element });
    expect(add).not.toHaveBeenCalledWith("touchmove", expect.anything(), expect.anything());
  });
  it("shows a back button next to the open search field", async () => {
    mountToolbar();
    const back = wrapper.find(".action-album-back");
    expect(wrapper.find(".album-search-field").exists()).toBe(true);
    expect(back.exists()).toBe(true);
    expect(back.attributes("aria-label")).toBe(wrapper.vm.T(wrapper.vm.collectionTitle));
    expect(back.attributes("variant")).toBe("plain");
    await wrapper.setProps({ filter: { q: "" } });
    await wrapper.setData({ searchOpen: false });
    expect(wrapper.find(".action-album-back").exists()).toBe(false);
  });
  it("uses the back arrow in the back link", async () => {
    mountToolbar("admin", "");
    await wrapper.setProps({ compact: false });
    await wrapper.setData({ searchOpen: false });
    const back = wrapper.find(".album-back-link");
    expect(back.text()).toContain("mdi-arrow-left");
    expect(back.attributes("variant")).toBe("plain");
    expect(back.attributes("density")).toBe("comfortable");
  });
  it("keeps an empty search field open while focus moves to the back button", async () => {
    mountToolbar();
    await wrapper.setProps({ filter: { q: "" } });
    await wrapper.setData({ searchOpen: true, searchText: "" });
    const back = document.createElement("a");
    back.className = "action-album-back";
    await wrapper.find(".album-search-field").trigger("focusout", { relatedTarget: back });
    expect(wrapper.vm.searchOpen).toBe(true);
    await wrapper.find(".album-search-field").trigger("focusout", { relatedTarget: document.body });
    expect(wrapper.vm.searchOpen).toBe(false);
  });
  it("keeps the submitted search visible when focus leaves the field", async () => {
    const { updateQuery } = mountToolbar();
    await wrapper.setData({ searchText: "unsubmitted" });
    await wrapper.find(".album-search-field").trigger("focusout");
    expect(wrapper.find(".album-search-field").exists()).toBe(true);
    expect(wrapper.vm.searchText).toBe("cat");
    expect(updateQuery).not.toHaveBeenCalled();
  });
  it("allows a guest to search and hides search for a share-link visitor", async () => {
    mountToolbar("guest", "");
    expect(wrapper.find(".action-album-search").exists()).toBe(true);
    wrapper.unmount();
    vi.restoreAllMocks();
    mountToolbar("visitor", "");
    expect(wrapper.find(".action-album-search").exists()).toBe(false);
    await wrapper.setProps({ filter: { q: "cat" }, compact: false });
    expect(wrapper.vm.searchOpen).toBe(false);
    expect(wrapper.find(".album-toolbar--cover").exists()).toBe(true);
    expect(wrapper.find(".album-search-field").exists()).toBe(false);
    expect(wrapper.findComponent(PSortMenu).exists()).toBe(true);
  });
  it("keeps search closed when a visitor opens an album with a query", () => {
    mountToolbar("visitor", "cat");
    expect(wrapper.vm.searchOpen).toBe(false);
    expect(wrapper.find(".album-search-field").exists()).toBe(false);
  });
  it("keeps the default title inset unless the breadcrumb starts with the back icon", async () => {
    mountToolbar("admin", "");
    const inset = () => !wrapper.find(".page__title").classes().includes("ms-0");
    await wrapper.setProps({ compact: true });
    await wrapper.setData({ narrowBreadcrumb: false });
    expect(inset()).toBe(true);
    await wrapper.setData({ narrowBreadcrumb: true });
    expect(inset()).toBe(false);
    await wrapper.setProps({ compact: false });
    await wrapper.setData({ narrowBreadcrumb: false });
    expect(inset()).toBe(false);
  });
  it("uses the shared view toggle with the album menu style on the cover", async () => {
    mountToolbar("admin", "");
    const toggle = () => wrapper.getComponent({ name: "PViewToggle" });
    expect(toggle().props("modelValue")).toBe("cards");
    expect(toggle().props()).toMatchObject({ menu: true, border: false });
    await wrapper.setProps({ compact: false });
    expect(toggle().props("listClass")).toBe("album-overlay-menu");
    await wrapper.setProps({ compact: true });
    expect(toggle().props("listClass")).toBe("");
  });
  it("switches the view through the shared view toggle", async () => {
    const { replace } = mountToolbar("admin", "");
    const refresh = vi.fn();
    await wrapper.setProps({ refresh });
    wrapper.getComponent({ name: "PViewToggle" }).vm.$emit("update:modelValue", "mosaic");
    expect(refresh).toHaveBeenCalledWith({ view: "mosaic" });
    expect(replace).toHaveBeenCalledWith({ query: { q: "cat", order: "size", view: "mosaic" } });
  });
  it("moves the sort menu into the open search field", async () => {
    mountToolbar("admin", "cat");
    const inField = () => wrapper.get(".album-search-field").findComponent(PSortMenu).exists();
    expect(inField()).toBe(true);
    expect(wrapper.findAllComponents(PSortMenu)).toHaveLength(1);
    await wrapper.setProps({ filter: { q: "" } });
    wrapper.vm.closeSearch();
    await wrapper.vm.$nextTick();
    expect(wrapper.find(".album-search-field").exists()).toBe(false);
    expect(wrapper.findAllComponents(PSortMenu)).toHaveLength(1);
  });
  it("keeps the search field open while focus moves into its sort menu", async () => {
    mountToolbar("admin", "");
    wrapper.vm.openSearch();
    await wrapper.vm.$nextTick();
    const field = wrapper.get(".album-search-field").element;
    const list = document.createElement("div");
    list.className = "v-list p-sort-menu__list";
    const item = document.createElement("div");
    list.appendChild(item);
    wrapper.vm.onSearchFocusOut({ target: field, relatedTarget: item });
    expect(wrapper.vm.searchOpen).toBe(true);
    wrapper.vm.onSearchFocusOut({ target: field, relatedTarget: document.body });
    expect(wrapper.vm.searchOpen).toBe(false);
  });
  it("uses the shared search label", () => {
    mountToolbar("admin", "");
    expect(wrapper.find(".action-album-search").attributes("aria-label")).toBe("Search");
  });
  it("styles the search button like the sort and view buttons", () => {
    mountToolbar("admin", "");
    const search = wrapper.find(".action-album-search");
    expect(search.attributes("variant")).toBe("plain");
    expect(search.attributes("rounded")).toBe("pill");
  });
  it("measures how much space the compact breadcrumb has", () => {
    mountToolbar();
    const state = { $refs: { breadcrumb: { clientWidth: 100 }, breadcrumbLabel: { scrollWidth: 120 } } };
    PAlbumToolbar.methods.measureBreadcrumb.call(state);
    expect(state.narrowBreadcrumb).toBe(true);
    state.$refs.breadcrumb.clientWidth = 150;
    PAlbumToolbar.methods.measureBreadcrumb.call(state);
    expect(state.narrowBreadcrumb).toBe(false);
  });
});
