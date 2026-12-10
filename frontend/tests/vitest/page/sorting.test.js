import { describe, it, expect, vi, beforeEach } from "vitest";
import Photos from "page/photos.vue";
import Albums from "page/albums.vue";
import Photo from "model/photo";
import Album from "model/album";
import { shallowMount, flushPromises } from "@vue/test-utils";
import { getAppStorage } from "common/storage";

beforeEach(() => getAppStorage().clear());

describe("page sort integration", () => {
  it.each([[Photos, "browse", "newest-desc"], [Photos, "archive", "archived-desc"], [Photos, "review", "added-desc"], [Photos, "hidden", "added-desc"]])("uses photo route defaults", (component, name, order) => {
    expect(component.methods.resolveSort.call({ $route: { name, query: {} } })).toEqual({ order });
  });
  it("shows album sorting without management access or filter-panel access", () => {
    const wrapper = shallowMount({ ...Albums, created() {}, mounted() {} }, {
      props: { staticFilter: { type: "album" }, defaultOrder: "favorites" },
      global: {
        mocks: {
          $route: { name: "albums", query: {} },
          $session: { isSuperAdmin: () => false },
          $view: { leave: vi.fn(), clearRestoreState: vi.fn() },
          $config: {
            allow: () => false, get: () => false, aclClasses: () => "", albumCategories: () => [],
            getSettings: () => ({ features: {} }), values: { count: { albums: 0 } },
          },
        },
        stubs: {
          VForm: { template: "<form><slot /></form>" },
          VToolbar: { template: "<div><slot /></div>" },
          VTextField: { template: '<div><slot name="prepend-inner" /><slot name="append-inner" /></div>' },
        },
      },
    });
    expect(wrapper.vm.canExpand).toBe(false);
    expect(wrapper.get(".input-search").findComponent({ name: "PSortMenu" }).exists()).toBe(true);
    wrapper.unmount();
  });
  it("keeps embedded photos newest first without changing storage", () => {
    const keysBefore = getAppStorage().getItem("photos.order");
    expect(Photos.methods.resolveSort.call({ embedded: true, $route: { name: "browse", query: { order: "oldest" } } })).toEqual({ order: "newest-desc" });
    expect(getAppStorage().getItem("photos.order")).toBe(keysBefore);
  });
  it.each([["album", "favorites", "favorites-desc"], ["folder", "name", "name-asc"], ["state", "place", "place-asc"], ["moment", "newest", "newest-desc"], ["month", "newest", "newest-desc"]])("uses the album type default for %s", (type, defaultOrder, order) => {
    expect(Albums.methods.resolveSort.call({ staticFilter: { type }, defaultOrder, $route: { query: {} } })).toEqual({ order });
  });
  it("persists album direction independently of other album types", () => {
    const folder = { staticFilter: { type: "folder" }, defaultOrder: "name", $route: { query: { order: "added", reverse: "true" } } };
    Albums.methods.resolveSort.call(folder);
    const moment = { staticFilter: { type: "moment" }, defaultOrder: "newest", $route: { query: {} } };
    expect(Albums.methods.resolveSort.call(moment)).toEqual({ order: "newest-desc" });
    folder.$route.query = {};
    expect(Albums.methods.resolveSort.call(folder)).toEqual({ order: "added-asc" });
  });
  it.each([Photos, Albums])("keeps filters intact and drops a legacy reverse flag from API requests", (component) => {
    const state = { filter: { order: "size", reverse: false, year: 2015, type: "raw", q: "cat" }, staticFilter: { favorite: "true" }, offset: 0, searchCount: () => 100 };
    const params = component.methods.searchParams.call(state);
    expect(params).toMatchObject({ order: "size", year: 2015, type: "raw", q: "cat", favorite: "true" });
    expect(params).not.toHaveProperty("reverse");
    expect(state.filter.reverse).toBe(false);
  });
  it.each([Photos, Albums])("does not partially mutate a loading page", (component) => {
    const updateFilter = vi.fn();
    expect(component.methods.updateQuery.call({ loading: true, updateFilter }, { order: "name" })).toBe(false);
    expect(updateFilter).not.toHaveBeenCalled();
  });
  it.each([Photos, Albums])("updates the route once, preserving unrelated filters", (component) => {
    const state = {
      loading: false,
      filter: { order: "size-desc", year: 2015, type: "raw", q: "cat" },
      settings: { view: "cards" },
      $route: { query: {} },
      $router: { replace: vi.fn() },
    };
    state.updateFilter = component.methods.updateFilter.bind(state);
    expect(component.methods.updateQuery.call(state, { order: "name-desc" })).toBe(true);
    expect(state.$router.replace).toHaveBeenCalledExactlyOnceWith({ query: { view: "cards", order: "name-desc", year: 2015, type: "raw", q: "cat" } });
  });
  it("does not carry the current media filter into a fixed-type search", () => {
    const state = {
      loading: false,
      filter: { q: "", type: "raw" },
      settings: { view: "cards" },
      $route: { query: { type: "raw", view: "cards" } },
      $router: { replace: vi.fn() },
    };
    state.updateFilter = Photos.methods.updateFilter.bind(state);
    expect(Photos.methods.updateQuery.call(state, { q: "documents" })).toBe(true);
    expect(state.$router.replace).toHaveBeenCalledExactlyOnceWith({ query: { view: "cards", q: "documents" } });
  });
  it.each([[Photos, Photo], [Albums, Album]])("normalizes pagination and refresh requests as well as initial searches", async (component, model) => {
    for (const order of ["newest-desc", "newest-asc", "name-desc", "name-asc"]) {
      const search = vi.spyOn(model, "search").mockResolvedValue({ models: [], count: 0, limit: 1, offset: 0 });
      const state = {
        scrollDisabled: false, $view: { isHidden: () => false },
        lastFilter: { order, reverse: true, type: "raw" }, staticFilter: { favorite: "true" },
        dirty: false, page: 0, batchSize: 10, offset: 0, results: [], lightbox: { open: false },
        restorePending: 0, setOffset: vi.fn(), $nextTick: vi.fn(), finishRestore: vi.fn(),
      };
      component.methods.loadMore.call(state);
      const params = search.mock.calls[0][0];
      expect(params).toMatchObject({ order, type: "raw", favorite: "true" });
      expect(params).not.toHaveProperty("reverse");
      await flushPromises();
      search.mockRestore();
    }
  });
  it.each([Photos, Albums])("applies a search change while a pagination request is pending", (component) => {
    const state = {
      loading: false,
      listen: false,
      filter: { q: "cat", year: 2015, order: "newest" },
      settings: { view: "cards" },
      $route: { query: { q: "cat", year: 2015, order: "newest", view: "cards" } },
      $router: { replace: vi.fn() },
    };
    state.updateFilter = component.methods.updateFilter.bind(state);
    expect(component.methods.updateQuery.call(state, { q: "", year: 2018 })).toBe(true);
    expect(state.$router.replace).toHaveBeenCalledExactlyOnceWith({ query: { view: "cards", year: 2018, order: "newest" } });
  });
  it.each([
    [Photos, Photo, false], [Photos, Photo, true],
    [Albums, Album, false], [Albums, Album, true],
  ])("ignores a superseded pagination response (%#)", async (component, model, failed) => {
    const oldPage = Promise.withResolvers();
    const newSearch = Promise.withResolvers();
    const search = vi.spyOn(model, "search").mockReturnValueOnce(oldPage.promise).mockReturnValueOnce(newSearch.promise);
    const current = { UID: "pqmxlr7188hz4bih", Files: [] };
    const stale = { UID: "pqmxlr7188hz4bin", Files: [] };
    const latest = { UID: "pqmxlr7188hz4bip", Files: [] };
    const state = {
      scrollDisabled: false, listen: true, dirty: false, loading: false,
      $view: { isHidden: () => false, wasBackwardNavigation: () => false },
      $notify: { info: vi.fn() }, $gettext: (text) => text,
      filter: { q: "dog" }, lastFilter: { q: "cat" },
      page: 0, batchSize: 2, offset: 2, results: [current], lightbox: { open: false },
      restorePending: 0, restoring: false, setOffset: vi.fn(), $nextTick: vi.fn(),
      finishRestore: vi.fn(), resetRestoreState: vi.fn(), hideExpansionPanel: vi.fn(), searchParams: () => ({ q: "dog" }),
    };
    try {
      component.methods.loadMore.call(state);
      component.methods.search.call(state);
      expect(search.mock.calls.map(([params]) => params.q)).toEqual(["cat", "dog"]);
      if (failed) {
        oldPage.reject(new Error("outdated request"));
      } else {
        oldPage.resolve({ models: [stale], count: 1, limit: 2, offset: 2 });
      }
      await flushPromises();
      expect(state).toMatchObject({ results: [current], loading: true, listen: false, offset: 0, scrollDisabled: true });
      newSearch.resolve({ models: [latest], count: 1, limit: 2, offset: 0 });
      await flushPromises();
      expect(state).toMatchObject({ results: [latest], loading: false, listen: true });
    } finally {
      search.mockRestore();
    }
  });
  it.each([
    [Photos, Photo, false], [Photos, Photo, true],
    [Albums, Album, false], [Albums, Album, true],
  ])("keeps the latest results when an earlier search finishes last (%#)", async (component, model, failed) => {
    const oldSearch = Promise.withResolvers();
    const newSearch = Promise.withResolvers();
    const search = vi.spyOn(model, "search").mockReturnValueOnce(oldSearch.promise).mockReturnValueOnce(newSearch.promise);
    const stale = { UID: "pqmxlr7188hz4bin", Files: [] };
    const latest = { UID: "pqmxlr7188hz4bip", Files: [] };
    const state = {
      filter: { q: "cat" }, lastFilter: {}, results: [], lightbox: { open: false },
      $view: { wasBackwardNavigation: () => false },
      $notify: { info: vi.fn() }, $gettext: (text) => text,
      setOffset: vi.fn(), resetRestoreState: vi.fn(), hideExpansionPanel: vi.fn(), $nextTick: vi.fn(),
      finishRestore: vi.fn(), reset: vi.fn(),
      searchParams: () => ({ ...state.filter }),
    };
    try {
      component.methods.search.call(state);
      state.filter.q = "dog";
      component.methods.search.call(state);
      expect(search.mock.calls.map(([params]) => params.q)).toEqual(["cat", "dog"]);

      newSearch.resolve({ models: [latest], count: 1, limit: 2, offset: 0 });
      await flushPromises();
      expect(state).toMatchObject({ results: [latest], loading: false, listen: true });

      if (failed) {
        oldSearch.reject(new Error("outdated request"));
      } else {
        oldSearch.resolve({ models: [stale], count: 1, limit: 2, offset: 0 });
      }
      await flushPromises();
      expect(state).toMatchObject({ results: [latest], loading: false, listen: true });
      expect(state.reset).not.toHaveBeenCalled();
    } finally {
      search.mockRestore();
    }
  });
  it.each([
    [Photos, Photo, false], [Photos, Photo, true],
    [Albums, Album, false], [Albums, Album, true],
  ])("keeps loading when an earlier search finishes first (%#)", async (component, model, failed) => {
    const oldSearch = Promise.withResolvers();
    const newSearch = Promise.withResolvers();
    const search = vi.spyOn(model, "search").mockReturnValueOnce(oldSearch.promise).mockReturnValueOnce(newSearch.promise);
    const stale = { UID: "pqmxlr7188hz4bin", Files: [] };
    const latest = { UID: "pqmxlr7188hz4bip", Files: [] };
    const state = {
      filter: { q: "cat" }, lastFilter: {}, results: [], lightbox: { open: false },
      $view: { wasBackwardNavigation: () => false },
      $notify: { info: vi.fn() }, $gettext: (text) => text,
      setOffset: vi.fn(), resetRestoreState: vi.fn(), hideExpansionPanel: vi.fn(), $nextTick: vi.fn(),
      finishRestore: vi.fn(), reset: vi.fn(),
      searchParams: () => ({ ...state.filter }),
    };
    try {
      component.methods.search.call(state);
      state.filter.q = "dog";
      component.methods.search.call(state);

      if (failed) {
        oldSearch.reject(new Error("outdated request"));
      } else {
        oldSearch.resolve({ models: [stale], count: 1, limit: 2, offset: 0 });
      }
      await flushPromises();
      expect(state).toMatchObject({ results: [], loading: true, listen: false });
      expect(state.reset).not.toHaveBeenCalled();

      newSearch.resolve({ models: [latest], count: 1, limit: 2, offset: 0 });
      await flushPromises();
      expect(state).toMatchObject({ results: [latest], loading: false, listen: true });
    } finally {
      search.mockRestore();
    }
  });
  it.each([[Photos, Photo], [Albums, Album]])("does not paginate while the initial search is loading", async (component, model) => {
    const search = vi.spyOn(model, "search").mockResolvedValue({ models: [], count: 0, limit: 2, offset: 0 });
    const state = {
      loading: true, scrollDisabled: false, listen: true, resultsRequest: Symbol(),
      $view: { isHidden: () => false }, page: 0, batchSize: 2, offset: 0, results: [],
      setOffset: vi.fn(), finishRestore: vi.fn(), $nextTick: vi.fn(),
    };
    const request = state.resultsRequest;
    try {
      component.methods.loadMore.call(state);
      await flushPromises();
      expect(search).not.toHaveBeenCalled();
      expect(state).toMatchObject({ resultsRequest: request, scrollDisabled: false, listen: true });
    } finally {
      search.mockRestore();
    }
  });
  it.each([[Photos, Photo], [Albums, Album]])("finishes the initial load before filling a short page", async (component, model) => {
    const search = vi.spyOn(model, "search").mockResolvedValue({ models: ["first card"], count: 1, limit: 1, offset: 0 });
    const state = {
      dirty: true, resultsRequest: null, results: [],
      $view: { wasBackwardNavigation: () => false },
      $root: { $el: { clientHeight: 0 } },
      filter: { q: "cat" }, lastFilter: {}, lightbox: { open: false },
      setOffset: vi.fn(), $nextTick: (callback) => Promise.resolve().then(callback),
      hideExpansionPanel: vi.fn(), resetRestoreState: vi.fn(), finishRestore: vi.fn(),
      persistRestoreState: vi.fn(), searchParams: () => ({ q: "cat" }),
      loadMore: vi.fn(() => ({ loading: state.loading, dirty: state.dirty, listen: state.listen, results: [...state.results] })),
    };
    state.loadMoreIfShort = component.methods.loadMoreIfShort.bind(state);
    try {
      component.methods.search.call(state);
      await flushPromises();
      expect(state.loadMore).toHaveBeenCalledOnce();
      expect(state.loadMore).toHaveReturnedWith({ loading: false, dirty: false, listen: true, results: ["first card"] });

      state.loadMoreIfShort(state.resultsRequest);
      state.resultsRequest = Symbol();
      await flushPromises();
      expect(state.loadMore).toHaveBeenCalledOnce();
    } finally {
      search.mockRestore();
    }
  });
  it.each([
    [{ photo: "true" }, { type: "video", q: "stacks" }, ""],
    [{ photo: "true" }, { type: "video", q: "scans" }, ""],
    [{ photo: "true" }, { type: "raw" }, "raw"],
    [{}, { type: "video", q: "mono:true quality:3 photo:true" }, ""],
    [{ media: "true" }, { type: "raw" }, ""],
    [{ media: "true" }, { type: "video" }, "video"],
    [{}, { type: "image", q: "vectors" }, ""],
    [{}, { type: "video", q: "documents" }, ""],
    [{}, { type: "raw", q: "animated" }, "raw"],
    [{}, { type: "raw", q: "live" }, "raw"],
    [{}, { type: "raw", q: "cats documents" }, "raw"],
    [{ media: "true" }, { type: "audio" }, "audio"],
    [{}, { type: "unknown" }, ""],
    [{}, { type: ["raw"] }, ""],
    [{}, { type: "audio" }, "audio"],
    [{}, { type: "document" }, "document"],
  ])("validates the URL media type against %j / %j", (staticFilter, query, expected) => {
    expect(Photos.methods.mediaType.call({ staticFilter }, query)).toBe(expected);
  });
  it("restores media types only on unrestricted photo pages", () => {
    expect(Photos.methods.mediaType.call({ staticFilter: {} }, { type: "raw" })).toBe("raw");
    expect(Photos.methods.mediaType.call({ staticFilter: {} }, {})).toBe("");
    for (const key of ["video", "live", "audio", "animated"]) {
      expect(Photos.methods.mediaType.call({ staticFilter: { [key]: "true" } }, { type: "raw" })).toBe("");
    }
  });
});
