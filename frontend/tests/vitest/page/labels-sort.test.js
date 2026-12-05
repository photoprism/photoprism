// Calls the Options API members of page/labels.vue with a stub `this` to pin how the page
// passes the URL's reverse flag to its label search.
import { describe, it, expect, vi } from "vitest";

import PPageLabels from "page/labels.vue";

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
    sortOrder: () => "relevance",
    sortReverse: PPageLabels.methods.sortReverse,
    initRestoreState: vi.fn(),
    search: vi.fn(),
  };
}

describe("page/labels.vue reverse", () => {
  it("adds the reverse flag of the URL to the filter", () => {
    expect(PPageLabels.data.call(newStub({ reverse: "true" })).filter).toEqual({ q: "", order: "relevance", all: "", reverse: "true" });
  });
  it("leaves the filter unchanged without a reverse flag", () => {
    expect(PPageLabels.data.call(newStub({})).filter).toEqual({ q: "", order: "relevance", all: "", reverse: "" });
    expect(PPageLabels.data.call(newStub({ reverse: "false" })).filter.reverse).toBe("");
    expect(PPageLabels.data.call(newStub({ reverse: null })).filter.reverse).toBe("");
    expect(PPageLabels.data.call(newStub({ reverse: ["true", "true"] })).filter.reverse).toBe("");
  });
  it("updates the reverse flag when the route changes", () => {
    const stub = newStub({ reverse: "true" });
    stub.filter = { q: "", order: "relevance", all: "", reverse: "" };

    PPageLabels.watch.$route.call(stub);

    expect(stub.filter.reverse).toBe("true");
    expect(stub.search).toHaveBeenCalledTimes(1);

    stub.$route.query = {};
    PPageLabels.watch.$route.call(stub);

    expect(stub.filter.reverse).toBe("");
  });
  it("sends the reverse flag with the search and keeps it in the URL only when set", () => {
    const stub = {
      offset: 0,
      searchCount: () => 60,
      filter: { q: "", order: "slug", all: "", reverse: "true" },
    };

    expect(PPageLabels.methods.searchParams.call(stub)).toEqual({ count: 60, offset: 0, q: "", order: "slug", all: "", reverse: "true" });

    const replace = vi.fn();
    const page = {
      loading: false,
      settings: { view: "" },
      filter: { q: "", order: "slug", all: "", reverse: "true" },
      $route: { query: {} },
      $router: { replace },
      updateFilter: PPageLabels.methods.updateFilter,
    };

    PPageLabels.methods.updateQuery.call(page, { order: "count" });
    expect(replace).toHaveBeenLastCalledWith({ query: { order: "count", reverse: "true" } });

    page.filter.reverse = "";
    PPageLabels.methods.updateQuery.call(page, { order: "slug" });
    expect(replace).toHaveBeenLastCalledWith({ query: { order: "slug" } });
  });
});
