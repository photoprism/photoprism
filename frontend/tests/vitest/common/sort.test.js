import { describe, it, expect } from "vitest";
import { AlbumSortOrder } from "options/options";
import { albumOptions, albumPhotoOptions, labelOptions, photoOptions, normalizeSort, selectSort, sortReversed, sortLabel, photoSortKeys, resolveSort, sortParams } from "common/sort";

// storage creates a browser-like store with string values.
function storage(initial = {}) {
  const values = new Map(Object.entries(initial));
  return { getItem: (key) => values.get(key) ?? null, setItem: (key, value) => values.set(key, String(value)) };
}

const photos = photoOptions("browse");
const albums = albumOptions("album");

describe("sort options", () => {
  it.each(["review", "hidden"])("limits special options on %s", (route) => {
    expect(photoOptions(route).map((item) => item.value)).toEqual(["newest", "title", "name", "size", "duration", "added", "edited"]);
  });
  it.each(["all", "favorites", "videos", "live", "animated", "audio", "private", "unsorted", "media", "places_browse"])("keeps relevance and similarity on %s", (route) => {
    expect(photoOptions(route)).toEqual(photos);
  });
  it("offers search and archive options on the matching pages", () => {
    expect(photos.map((item) => item.value)).toEqual(["newest", "title", "name", "size", "duration", "added", "edited", "similar", "relevance"]);
    expect(photoOptions("archive").map((item) => item.value)).toEqual(["newest", "title", "name", "size", "duration", "added", "edited", "archived"]);
  });
  it("offers the album sort orders for the pictures of an album", () => {
    expect(albumPhotoOptions().map((item) => item.value)).toEqual(["newest", "title", "name", "size", "duration", "added", "relevance"]);
    const saved = AlbumSortOrder().map((item) => (item.value === "oldest" ? "newest" : item.value));
    expect([...new Set(saved)].sort()).toEqual(albumPhotoOptions().map((item) => item.value).sort());
  });
  it.each([
    ["album", ["name", "favorites", "place", "added", "edited"]],
    ["folder", ["name", "favorites", "newest", "place", "added"]],
    ["state", ["name", "favorites", "place", "added"]],
    ["moment", ["name", "favorites", "newest", "place", "added"]],
    ["month", ["name", "favorites", "newest", "place", "added"]],
  ])("offers the exact options for %s", (type, values) => {
    expect(albumOptions(type).map((item) => item.value)).toEqual(values);
  });
  it("labels the photo date option by the order it starts with", () => {
    expect(photos[0].text).toBe("Newest");
  });
  it.each(["moment", "month", "folder"])("labels the %s date option like the photo pages", (type) => {
    expect(albumOptions(type).find((item) => item.value === "newest").text).toBe("Newest");
  });
});

describe("sort transitions and wire values", () => {
  it.each([
    ["newest", "oldest", false], ["title", "title", true], ["name", "name", true],
    ["size", "size", true], ["duration", "duration", true], ["added", "added", true],
    ["edited", "edited", true], ["similar", "similar", true], ["relevance", "relevance", true],
  ])("toggles %s and returns to its default direction", (order, reversedOrder, reverse) => {
    const item = photos.find((entry) => entry.value === order);
    const first = selectSort({ order: "archived", reverse: true }, item);
    expect(first).toEqual({ order, reverse: false });
    const toggled = selectSort(first, item);
    expect(toggled).toEqual({ order: reversedOrder, reverse });
    expect(selectSort(toggled, item)).toEqual(first);
  });
  it.each(photos.map((item) => item.value))("selects both arrows of %s directly", (order) => {
    const item = photos.find((entry) => entry.value === order);
    for (const reversed of [true, false]) {
      const next = selectSort({ order: "archived", reverse: false }, item, reversed);
      expect(sortReversed(next)).toBe(reversed);
      expect(selectSort(next, item, reversed)).toEqual(next);
    }
  });
  it.each(albums.map((item) => item.value))("reverses the album option %s", (order) => {
    const item = albums.find((entry) => entry.value === order);
    expect(selectSort({ order, reverse: false }, item)).toEqual({ order, reverse: true });
  });
  it("reverses album creation dates without changing the order value", () => {
    expect(selectSort({ order: "added", reverse: false }, albums.find((item) => item.value === "added"))).toEqual({ order: "added", reverse: true });
  });
  it.each(["newest", "oldest"])("never serializes reverse with %s", (order) => {
    expect(sortParams({ order, reverse: true, q: "cats" })).toEqual({ order, q: "cats" });
  });
  it("omits false reverse without mutating filter state", () => {
    const state = { order: "name", reverse: false };
    expect(sortParams(state)).toEqual({ order: "name" });
    expect(state.reverse).toBe(false);
    expect(sortParams({ order: "name", reverse: true })).toEqual({ order: "name", reverse: true });
  });
});

describe("legacy sort normalization", () => {
  it.each(["album", "state"])("maps oldest/newest to creation dates for %s", (type) => {
    expect(normalizeSort("oldest", false, albumOptions(type), "name")).toEqual({ order: "added", reverse: true });
    expect(normalizeSort("newest", false, albumOptions(type), "name")).toEqual({ order: "added", reverse: false });
  });
  it.each(["moment", "month", "folder"])("keeps the dated sort on %s", (type) => {
    expect(normalizeSort("oldest", false, albumOptions(type), "newest")).toEqual({ order: "oldest", reverse: false });
  });
  it("normalizes reversed date URLs and refuses unsupported menu values", () => {
    expect(normalizeSort("newest", "true", photos, "added")).toEqual({ order: "oldest", reverse: false });
    expect(normalizeSort("oldest", "true", photos, "added")).toEqual({ order: "newest", reverse: false });
    expect(normalizeSort("random", true, photos, "newest")).toEqual({ order: "newest", reverse: false });
    expect(normalizeSort("edited", true, albumOptions("folder"), "name")).toEqual({ order: "name", reverse: false });
    expect(normalizeSort("place", true, albums, "favorites")).toEqual({ order: "place", reverse: true });
  });
});

describe("per-page preference restoration", () => {
  it("lets a URL order reset a stored reverse direction", () => {
    const store = storage({ "photos.order": "size", "photos.reverse": "true" });
    const keys = photoSortKeys("browse");
    expect(resolveSort({ order: "title" }, store, keys, photos, "newest")).toEqual({ order: "title", reverse: false });
    expect(store.getItem(keys.reverse)).toBe("false");
  });
  it("restores directions, supports reverse-only URLs and explicit false", () => {
    const store = storage({ "photos.order": "size", "photos.reverse": "true" });
    const keys = photoSortKeys("browse");
    expect(resolveSort({}, store, keys, photos, "newest")).toEqual({ order: "size", reverse: true });
    expect(resolveSort({ reverse: "false" }, store, keys, photos, "newest")).toEqual({ order: "size", reverse: false });
    expect(resolveSort({ reverse: "true" }, store, keys, photos, "newest")).toEqual({ order: "size", reverse: true });
  });
  it("seeds new route preferences once from the old shared key", () => {
    const store = storage({ "photos.order": "oldest" });
    const videos = photoSortKeys("videos");
    const live = photoSortKeys("live");
    expect(resolveSort({}, store, videos, photoOptions("videos"), "newest").order).toBe("oldest");
    resolveSort({ order: "size", reverse: "true" }, store, videos, photoOptions("videos"), "newest");
    expect(resolveSort({}, store, live, photoOptions("live"), "newest")).toEqual({ order: "oldest", reverse: false });
    expect(resolveSort({}, store, videos, photoOptions("videos"), "newest")).toEqual({ order: "size", reverse: true });
    expect(store.getItem("photos.order")).toBe("oldest");
  });
  it.each(["archive", "favorites", "hidden", "review"])("preserves the %s storage key", (route) => {
    expect(photoSortKeys(route)).toEqual({ order: `${route}.order`, reverse: `${route}.reverse` });
  });
  it("uses the supplied page default when no preference exists", () => {
    expect(resolveSort({}, storage(), photoSortKeys("archive"), photoOptions("archive"), "archived")).toEqual({ order: "archived", reverse: false });
  });
});

describe("translated sort descriptions", () => {
  it.each([
    ["newest", false, "Sort Order: Newest ↓"],
    ["oldest", false, "Sort Order: Newest ↑"],
    ["title", false, "Sort Order: Title ↓"],
    ["title", true, "Sort Order: Title ↑"],
    ["added", false, "Sort Order: Recently Added ↓"],
    ["added", true, "Sort Order: Recently Added ↑"],
  ])("describes %s reverse=%s", (order, reverse, label) => {
    const item = photos.find((entry) => entry.value === (order === "oldest" ? "newest" : order));
    expect(sortLabel({ order, reverse }, item)).toBe(label);
  });
  it("describes reversed album locations", () => {
    const location = albums.find((item) => item.value === "place");
    expect(sortLabel({ order: "place", reverse: true }, location)).toBe("Sort Order: Location ↑");
  });
  it("has an accessible fallback for a missing option", () => {
    expect(sortLabel({}, undefined)).toBe("Sort Order");
  });
});

// expectedParams states the request each menu choice must send, written out rather than derived from the helpers.
function expectedParams(order, reversed) {
  if (order === "newest") {
    return { order: reversed ? "oldest" : "newest" };
  }
  return reversed ? { order, reverse: true } : { order };
}

describe("request parameters of every menu choice", () => {
  const routes = ["browse", "all", "favorites", "videos", "archive", "hidden", "review", "private"];
  const types = ["album", "folder", "state", "moment", "month"];
  const cases = [
    ...routes.flatMap((route) => photoOptions(route).map((item) => [`photos ${route}`, item])),
    ...types.flatMap((type) => albumOptions(type).map((item) => [`albums ${type}`, item])),
    ...labelOptions().map((item) => ["labels", item]),
  ];
  it.each(cases)("%s sends the expected order for %o in both directions", (page, item) => {
    for (const reversed of [false, true]) {
      expect(sortParams({ ...selectSort({ order: "archived", reverse: false }, item, reversed), q: "x" })).toEqual({ ...expectedParams(item.value, reversed), q: "x" });
    }
    // Choosing the row of an inactive option selects its default direction, and choosing it again reverses it.
    const first = selectSort({ order: "none", reverse: false }, item);
    expect(sortParams(first)).toEqual(expectedParams(item.value, false));
    expect(sortParams(selectSort(first, item))).toEqual(expectedParams(item.value, true));
  });
  it.each([
    [{ order: "oldest" }, photos, { order: "oldest" }],
    [{ order: "oldest", reverse: "true" }, photos, { order: "newest" }],
    [{ order: "oldest", reverse: "false" }, photos, { order: "oldest" }],
    [{ order: "newest", reverse: "true" }, photos, { order: "oldest" }],
    [{ order: "newest" }, photos, { order: "newest" }],
    [{ order: "title", reverse: "true" }, photos, { order: "title", reverse: true }],
    [{ order: "title", reverse: "false" }, photos, { order: "title" }],
    [{ order: "title" }, photos, { order: "title" }],
    [{ order: "oldest" }, albums, { order: "added", reverse: true }],
    [{ order: "newest", reverse: "true" }, albums, { order: "added", reverse: true }],
    [{ order: "oldest" }, albumOptions("moment"), { order: "oldest" }],
    [{ order: "place", reverse: "true" }, albums, { order: "place", reverse: true }],
  ])("resolves the legacy URL %o to the same request", (query, items, params) => {
    expect(sortParams(resolveSort(query, storage(), { order: "o", reverse: "r" }, items, "added"))).toEqual(params);
  });
  it.each([
    [{ o: "oldest" }, photos, { order: "oldest" }],
    [{ o: "oldest", r: "true" }, photos, { order: "newest" }],
    [{ o: "size", r: "true" }, photos, { order: "size", reverse: true }],
    [{ o: "size", r: "false" }, photos, { order: "size" }],
    [{ o: "size" }, photos, { order: "size" }],
  ])("resolves the stored order %o to the same request", (stored, items, params) => {
    expect(sortParams(resolveSort({}, storage(stored), { order: "o", reverse: "r" }, items, "added"))).toEqual(params);
  });
});

describe("label sort options", () => {
  const keys = { order: "labels.order", reverse: "labels.reverse" };
  it("offers relevance, name and count", () => {
    expect(labelOptions().map((item) => item.value)).toEqual(["relevance", "slug", "count"]);
  });
  it("keeps a stored labels order that has no stored direction", () => {
    expect(resolveSort({}, storage({ "labels.order": "slug" }), keys, labelOptions(), "relevance")).toEqual({ order: "slug", reverse: false });
  });
  it("restores and remembers a reversed order", () => {
    const store = storage();
    expect(resolveSort({ order: "count", reverse: "true" }, store, keys, labelOptions(), "relevance")).toEqual({ order: "count", reverse: true });
    expect(resolveSort({}, store, keys, labelOptions(), "relevance")).toEqual({ order: "count", reverse: true });
  });
  it.each([[{ order: "random" }], [{ order: "newest" }], [{ order: ["slug", "count"] }]])("refuses the URL order %o and stores the default", (query) => {
    const store = storage({ "labels.order": "slug" });
    expect(resolveSort(query, store, keys, labelOptions(), "relevance")).toEqual({ order: "relevance", reverse: false });
    expect(store.getItem("labels.order")).toBe("relevance");
  });
});
