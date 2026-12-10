import { describe, it, expect, vi, afterEach } from "vitest";
import PAlbumPhotos from "page/album/photos.vue";
import { Photo } from "model/photo";

// queryStub supplies route and query state without mounting the photo views.
function queryStub() {
  const stub = {
    uid: "as6sg6bxpogaaba8", filter: { q: "cat", country: "", camera: 0 }, settings: { view: "cards" },
    $route: { query: { q: "cat", order: "size", reverse: "true" } }, $router: { replace: vi.fn(), push: vi.fn() },
    updateFilter: PAlbumPhotos.methods.updateFilter,
  };
  return stub;
}

afterEach(() => vi.restoreAllMocks());

describe("album URL queries", () => {
  it("preserves temporary sorting when searching or clearing", () => {
    const stub = queryStub();
    PAlbumPhotos.methods.updateQuery.call(stub, { q: "zebra" });
    expect(stub.$router.replace).toHaveBeenLastCalledWith({ query: { q: "zebra", order: "size", reverse: "true", view: "cards" } });
    PAlbumPhotos.methods.updateQuery.call(stub, { q: "" });
    expect(stub.$router.replace).toHaveBeenLastCalledWith({ query: { order: "size", reverse: "true", view: "cards" } });
  });
  it.each([
    ["added", "added-desc"],
    ["relevance", "relevance-asc"],
  ])("requests the reversed album sort for %s", (order, normalized) => {
    const stub = {
      ...queryStub(), model: { Order: "oldest" }, currentSort: PAlbumPhotos.methods.currentSort,
      $route: { query: { order, reverse: "true" } },
    };
    const reversed = PAlbumPhotos.methods.searchParams.call(stub);
    expect(reversed).toMatchObject({ s: stub.uid, order: normalized });
    expect(reversed).not.toHaveProperty("reverse");
    stub.$route.query = {};
    const saved = PAlbumPhotos.methods.searchParams.call(stub);
    expect(saved.order).toBe("newest-desc");
    expect(saved).not.toHaveProperty("reverse");
  });
  it("restores the album title after a query change within the album", () => {
    const stub = {
      ...queryStub(), routeName: "album", albumLoading: false, search: vi.fn(), getViewType: () => "cards", updateTitle: PAlbumPhotos.methods.updateTitle,
      model: { UID: "as6sg6bxpogaaba8", Title: "Berlin" }, $view: { isActive: () => true, focus: vi.fn() },
      $config: { get: () => "PhotoPrism" }, $util: { isolate: (text) => text },
    };
    stub.$route = { name: "album", params: { album: stub.uid }, query: { q: "dog" } };
    window.document.title = "PhotoPrism";
    PAlbumPhotos.watch.$route.call(stub);
    expect(window.document.title).toBe("PhotoPrism: Berlin");
    expect(stub.search).toHaveBeenCalled();
    stub.model = { UID: stub.uid, Title: "" };
    window.document.title = "PhotoPrism";
    PAlbumPhotos.methods.updateTitle.call(stub);
    expect(window.document.title).toBe("PhotoPrism");
    stub.model = { UID: "as6sg6bxpogaaba7", Title: "Previous Album" };
    PAlbumPhotos.methods.updateTitle.call(stub);
    expect(window.document.title).toBe("PhotoPrism");
  });
  it("keeps focus in the page controls when the query changes", () => {
    const field = document.createElement("input");
    const page = document.createElement("div");
    page.appendChild(field);
    document.body.appendChild(page);
    field.focus();
    const stub = {
      ...queryStub(), routeName: "album", albumLoading: false, search: vi.fn(), getViewType: () => "cards", updateTitle: vi.fn(),
      $refs: { page }, $view: { isActive: () => true, focus: vi.fn() },
    };
    stub.$route = { name: "album", params: { album: stub.uid }, query: { q: "" } };
    PAlbumPhotos.watch.$route.call(stub);
    expect(stub.$view.focus).not.toHaveBeenCalled();
    field.blur();
    PAlbumPhotos.watch.$route.call(stub);
    expect(stub.$view.focus).toHaveBeenCalledWith(page);
    stub.$view.focus.mockClear();
    field.focus();
    Object.assign(stub, { resetLastFilter: vi.fn(), reset: vi.fn(), loadAlbum: vi.fn(), searchGeneration: 0, albumGeneration: 0 });
    stub.$route = { name: "album", params: { album: "as6sg6bxpogaaba7" }, query: {} };
    PAlbumPhotos.watch.$route.call(stub);
    expect(stub.$view.focus).toHaveBeenCalledWith(page);
    expect(stub.loadAlbum).toHaveBeenCalled();
    page.remove();
  });
  it("opens the full album map without the active query or the clicked location", () => {
    const stub = { ...queryStub(), hasPlaces: true, canAccessLibrary: true, results: [{ CellID: "47a851" }] };
    PAlbumPhotos.methods.openLocation.call(stub, 0);
    expect(stub.$router.push).toHaveBeenCalledWith({ name: "places_view", params: { s: stub.uid } });
  });
  it("reloads a sort-only change and ignores a superseded response", async () => {
    const deferred = [];
    vi.spyOn(Photo, "search").mockImplementation(() => new Promise((resolve) => deferred.push(resolve)));
    const stub = {
      ...queryStub(), searchGeneration: 0, batchSize: 60, lightbox: { open: false }, results: [],
      currentSort: PAlbumPhotos.methods.currentSort,
      model: { Order: "newest" }, searchParams: PAlbumPhotos.methods.searchParams,
      $notify: { info: vi.fn(), warn: vi.fn() }, $gettext: (text) => text, hideExpansionPanel: vi.fn(),
      $nextTick: vi.fn(),
    };
    PAlbumPhotos.methods.search.call(stub);
    stub.$route.query.order = "title";
    PAlbumPhotos.methods.search.call(stub);
    expect(Photo.search).toHaveBeenCalledTimes(2);
    deferred[1]({ count: 1, models: [{ UID: "new-result" }] });
    await vi.waitFor(() => expect(stub.loading).toBe(false));
    deferred[0]({ count: 1, models: [{ UID: "old-result" }] });
    await Promise.resolve();
    expect(stub.results).toEqual([{ UID: "new-result" }]);
  });
});
