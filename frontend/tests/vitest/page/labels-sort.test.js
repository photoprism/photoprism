// Calls the Options API members of page/labels.vue with a stub `this` to pin how the page
// resolves its sort order and passes it to the label search.
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";

import PPageLabels from "page/labels.vue";
import Label from "model/label";
import { getAppStorage } from "common/storage";

const appStorage = getAppStorage();

// newStub returns the surface of `this` that data() and the route watcher read.
function newStub(query) {
  return {
    $route: { name: "labels", query },
    $config: {
      values: {},
      getSettings: () => ({ features: { albums: true, upload: true } }),
      allow: () => true,
    },
    $view: { isActive: () => true, focus: vi.fn() },
    $refs: {},
    defaultOrder: "relevance",
    resolveSort: PPageLabels.methods.resolveSort,
    queryParam: PPageLabels.methods.queryParam,
    initRestoreState: vi.fn(),
    search: vi.fn(),
  };
}

describe("page/labels.vue sort", () => {
  beforeEach(() => {
    appStorage.removeItem("labels.order");
    appStorage.removeItem("labels.reverse");
  });
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("takes order and direction from the URL", () => {
    expect(PPageLabels.data.call(newStub({ order: "slug", reverse: "true" })).filter).toEqual({ q: "", order: "slug", all: "", reverse: true });
  });
  it("lists by relevance without a URL or stored order", () => {
    expect(PPageLabels.data.call(newStub({})).filter).toEqual({ q: "", order: "relevance", all: "", reverse: false });
  });
  it("reads a stored labels order", () => {
    appStorage.setItem("labels.order", "count");
    expect(PPageLabels.data.call(newStub({})).filter).toEqual({ q: "", order: "count", all: "", reverse: false });
  });
  it("stores only orders of the sort menu", () => {
    expect(PPageLabels.data.call(newStub({ order: "x" })).filter.order).toBe("relevance");
    expect(appStorage.getItem("labels.order")).toBe("relevance");
  });
  it("ignores repeated query and filter parameters", () => {
    const filter = PPageLabels.data.call(newStub({ q: ["a", "b"], all: ["true", "true"] })).filter;
    expect(filter.q).toBe("");
    expect(filter.all).toBe("");
    expect(PPageLabels.data.call(newStub({ q: "cat", all: "true" })).filter).toMatchObject({ q: "cat", all: "true" });
  });
  it("updates the search and sort when the route changes", () => {
    const stub = newStub({ q: "cat", all: "true", order: "count", reverse: "true" });
    stub.filter = { q: "", order: "relevance", all: "", reverse: false };

    PPageLabels.watch.$route.call(stub);

    expect(stub.filter).toEqual({ q: "cat", order: "count", all: "true", reverse: true });
    expect(stub.search).toHaveBeenCalledTimes(1);
  });
  it("keeps the direction in the URL only when reversed", () => {
    const replace = vi.fn();
    const page = {
      loading: false,
      settings: { view: "" },
      filter: { q: "", order: "slug", all: "", reverse: false },
      $route: { query: {} },
      $router: { replace },
      updateFilter: PPageLabels.methods.updateFilter,
    };

    PPageLabels.methods.updateQuery.call(page, { order: "count", reverse: true });
    expect(replace).toHaveBeenLastCalledWith({ query: { order: "count", reverse: true } });

    PPageLabels.methods.updateQuery.call(page, { order: "slug", reverse: false });
    expect(replace).toHaveBeenLastCalledWith({ query: { order: "slug" } });
  });
  it("loads more results with the same sort", () => {
    const search = vi.spyOn(Label, "search").mockReturnValue(new Promise(() => {}));
    const page = {
      scrollDisabled: false,
      loading: false,
      dirty: false,
      offset: 60,
      batchSize: 60,
      results: [],
      restoring: false,
      restorePending: 0,
      lastFilter: { q: "", order: "count", all: "", reverse: false },
      searchCount: () => 60,
    };

    PPageLabels.methods.loadMore.call(page, true);
    expect(search).toHaveBeenLastCalledWith({ count: 60, offset: 60, q: "", order: "count", all: "" });

    page.lastFilter.reverse = true;
    page.loading = false;
    PPageLabels.methods.loadMore.call(page, true);
    expect(search.mock.lastCall[0]).toMatchObject({ order: "count", reverse: true });
  });
  it("sends reverse with the search only when set", () => {
    const params = (filter) => PPageLabels.methods.searchParams.call({ offset: 0, searchCount: () => 60, filter });

    expect(params({ q: "", order: "slug", all: "", reverse: true })).toEqual({ count: 60, offset: 0, q: "", order: "slug", all: "", reverse: true });
    expect(params({ q: "", order: "slug", all: "", reverse: false })).toEqual({ count: 60, offset: 0, q: "", order: "slug", all: "" });
  });
  it("has no sort entries in the action menu", () => {
    const stub = { ...newStub({}), filter: { all: "" }, canUpload: true, $vuetify: { display: { mdAndUp: true } }, $gettext: (s) => s };
    expect(PPageLabels.methods.menuActions.call(stub).map((item) => item.name)).toEqual(["refresh", "show-all", "show-important", "upload", "docs"]);
  });
});
