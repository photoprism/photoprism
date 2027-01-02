import { describe, it, expect } from "vitest";
import {
  albumOptions,
  albumPhotoOptions,
  canonicalOrder,
  formatOrder,
  labelOptions,
  naturalSuffix,
  normalizeSort,
  orderKey,
  parseOrder,
  photoOptions,
  photoSortKeys,
  resolveOrder,
  resolveSort,
  selectSort,
  sortLabel,
  sortParams,
  sortArrow,
  sortArrowIcon,
  sortDescending,
  sortReversed,
} from "common/sort";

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

describe("order strings", () => {
  it.each([
    ["", "", ""],
    ["newest", "newest", ""],
    ["newest-desc", "newest", "desc"],
    [" Newest-DESC ", "newest", "desc"],
    ["display_name-desc", "display_name", "desc"],
    ["name-foo", "name-foo", ""],
    ["oldest", "newest", "desc"],
    ["oldest-asc", "newest", "asc"],
    ["name_reverse", "name", "desc"],
    [undefined, "", ""],
  ])("parses %o", (value, key, suffix) => {
    expect(parseOrder(value)).toEqual({ key, suffix });
    expect(orderKey(value)).toBe(key);
  });
  it("knows the natural direction of each key like the backend", () => {
    for (const key of ["relevance", "size", "duration", "count", "favorites"]) {
      expect(naturalSuffix(key)).toBe("desc");
    }
    for (const key of ["newest", "added", "imported", "edited", "updated", "updated_at", "archived", "moment", "name", "title", "slug", "place", "path", "category", "similar"]) {
      expect(naturalSuffix(key)).toBe("asc");
    }
    for (const key of ["random", ""]) {
      expect(naturalSuffix(key)).toBe("");
    }
  });
  it.each([
    ["newest", false, "newest", false],
    ["newest", true, "newest", true],
    ["newest-asc", true, "newest", false],
    ["newest-desc", false, "newest", true],
    ["name-asc", "true", "name", false],
    ["name-desc", false, "name", true],
    ["oldest", false, "newest", true],
    ["oldest", "true", "newest", false],
    ["name_reverse", false, "name", true],
    ["random", true, "random", false],
    ["relevance", true, "relevance", true],
    ["relevance-desc", true, "relevance", false],
    ["relevance-asc", false, "relevance", true],
    ["", true, "", true],
  ])("resolves %s with reverse=%s", (value, reverse, key, reversed) => {
    expect(resolveOrder(value, reverse)).toEqual({ key, reversed });
  });
  it.each([
    ["newest", false, "newest"],
    ["newest-asc", false, "newest"],
    ["newest", true, "newest-desc"],
    ["oldest", false, "newest-desc"],
    ["name", false, "name"],
    ["name-asc", true, "name"],
    ["name", true, "name-desc"],
    ["name_reverse", false, "name-desc"],
    ["added", false, "added"],
    ["Title-DESC", true, "title-desc"],
    ["random", true, "random"],
  ])("canonicalizes %s with reverse=%s", (value, reverse, result) => {
    expect(canonicalOrder(value, reverse)).toBe(result);
  });
  it("formats both directions of a key", () => {
    expect(formatOrder("newest", false)).toBe("newest");
    expect(formatOrder("newest", true)).toBe("newest-desc");
    expect(formatOrder("title", false)).toBe("title");
    expect(formatOrder("title", true)).toBe("title-desc");
  });
});

describe("album picture options", () => {
  it("offers the album orders with the menu labels and without a separate oldest option", () => {
    const items = albumPhotoOptions();
    expect(items.map((item) => item.value)).toEqual(["newest", "title", "name", "size", "duration", "added", "relevance"]);
    expect(items[0].text).toBe("Newest");
    expect(items.every((item) => item.icon)).toBe(true);
  });
});

describe("sort transitions and wire values", () => {
  it("reverses relevance to the least relevant first", () => {
    const item = photos.find((entry) => entry.value === "relevance");
    expect(item.text).toBe("Relevance");
    expect(selectSort("relevance", item)).toBe("relevance-asc");
    expect(selectSort("newest", item, true)).toBe("relevance-asc");
    expect(sortReversed("relevance-asc")).toBe(true);
    expect(canonicalOrder("relevance", "true")).toBe("relevance-asc");
    expect(canonicalOrder("relevance-desc")).toBe("relevance");
  });
  it.each(photos.filter((item) => naturalSuffix(item.value)).map((item) => item.value))("toggles %s and returns to its default direction", (order) => {
    const item = photos.find((entry) => entry.value === order);
    const first = selectSort("archived-desc", item);
    expect(first).toBe(formatOrder(order, false));
    expect(sortReversed(first)).toBe(false);
    const toggled = selectSort(first, item);
    expect(toggled).toBe(formatOrder(order, true));
    expect(sortReversed(toggled)).toBe(true);
    expect(selectSort(toggled, item)).toBe(first);
  });
  it.each(photos.filter((item) => naturalSuffix(item.value)).map((item) => item.value))("selects both arrows of %s directly", (order) => {
    const item = photos.find((entry) => entry.value === order);
    for (const reversed of [true, false]) {
      const next = selectSort("archived-asc", item, reversed);
      expect(sortReversed(next)).toBe(reversed);
      expect(selectSort(next, item, reversed)).toBe(next);
    }
  });
  it("toggles a legacy oldest order to newest first", () => {
    expect(selectSort("oldest", photos[0])).toBe("newest");
  });
  it("drops a legacy reverse flag from the request", () => {
    const state = { order: "name-desc", reverse: true };
    expect(sortParams(state)).toEqual({ order: "name-desc" });
    expect(state.reverse).toBe(true);
  });
});

describe("legacy sort normalization", () => {
  it.each(["album", "state"])("maps oldest/newest to creation dates for %s", (type) => {
    expect(normalizeSort("oldest", false, albumOptions(type), "name")).toBe("added-desc");
    expect(normalizeSort("newest", false, albumOptions(type), "name")).toBe("added");
    expect(normalizeSort("newest-desc", false, albumOptions(type), "name")).toBe("added-desc");
  });
  it.each(["moment", "month", "folder"])("keeps the dated sort on %s", (type) => {
    expect(normalizeSort("oldest", false, albumOptions(type), "newest")).toBe("newest-desc");
  });
  it("normalizes reversed date URLs and refuses unsupported menu values", () => {
    expect(normalizeSort("newest", "true", photos, "added")).toBe("newest-desc");
    expect(normalizeSort("oldest", "true", photos, "added")).toBe("newest");
    expect(normalizeSort("newest-asc", "true", photos, "added")).toBe("newest");
    expect(normalizeSort("random", true, photos, "newest")).toBe("newest");
    expect(normalizeSort("edited", true, albumOptions("folder"), "name")).toBe("name");
    expect(normalizeSort("place", true, albums, "favorites")).toBe("place-desc");
  });
});

describe("per-page preference restoration", () => {
  it("lets a URL order reset a stored reverse direction", () => {
    const store = storage({ "photos.order": "size", "photos.reverse": "true" });
    const keys = photoSortKeys("browse");
    expect(resolveSort({ order: "title" }, store, keys, photos, "newest")).toEqual({ order: "title" });
    expect(store.getItem(keys.order)).toBe("title");
  });
  it("restores legacy directions, supports reverse-only URLs and explicit false", () => {
    const keys = photoSortKeys("browse");
    expect(resolveSort({}, storage({ "photos.order": "size", "photos.reverse": "true" }), keys, photos, "newest")).toEqual({ order: "size-asc" });
    expect(resolveSort({ reverse: "false" }, storage({ "photos.order": "size", "photos.reverse": "true" }), keys, photos, "newest")).toEqual({ order: "size" });
    expect(resolveSort({ reverse: "true" }, storage({ "photos.order": "size" }), keys, photos, "newest")).toEqual({ order: "size-asc" });
  });
  it("ignores a stale stored reverse flag once the order has a suffix", () => {
    const store = storage({ "photos.order": "size", "photos.reverse": "true" });
    const keys = photoSortKeys("browse");
    expect(resolveSort({}, store, keys, photos, "newest")).toEqual({ order: "size-asc" });
    expect(resolveSort({}, store, keys, photos, "newest")).toEqual({ order: "size-asc" });
    expect(resolveSort({ order: "size-desc" }, store, keys, photos, "newest")).toEqual({ order: "size" });
    expect(resolveSort({}, store, keys, photos, "newest")).toEqual({ order: "size" });
  });
  it("resets a stale stored reverse flag once the natural order is saved without a suffix", () => {
    const store = storage({ "photos.order": "size-desc", "photos.reverse": "true" });
    const keys = photoSortKeys("browse");
    expect(resolveSort({}, store, keys, photos, "newest")).toEqual({ order: "size" });
    expect(store.getItem(keys.reverse)).toBe("false");
    expect(resolveSort({}, store, keys, photos, "newest")).toEqual({ order: "size" });
  });
  it("seeds new route preferences once from the old shared key", () => {
    const store = storage({ "photos.order": "oldest" });
    const videos = photoSortKeys("videos");
    const live = photoSortKeys("live");
    expect(resolveSort({}, store, videos, photoOptions("videos"), "newest").order).toBe("newest-desc");
    resolveSort({ order: "size", reverse: "true" }, store, videos, photoOptions("videos"), "newest");
    expect(resolveSort({}, store, live, photoOptions("live"), "newest")).toEqual({ order: "newest-desc" });
    expect(resolveSort({}, store, videos, photoOptions("videos"), "newest")).toEqual({ order: "size-asc" });
    expect(store.getItem("photos.order")).toBe("oldest");
  });
  it.each(["archive", "favorites", "hidden", "review"])("preserves the %s storage key", (route) => {
    expect(photoSortKeys(route)).toEqual({ order: `${route}.order`, reverse: `${route}.reverse` });
  });
  it("uses the supplied page default when no preference exists", () => {
    expect(resolveSort({}, storage(), photoSortKeys("archive"), photoOptions("archive"), "archived")).toEqual({ order: "archived" });
  });
});

describe("translated sort descriptions", () => {
  it.each([
    ["newest", "Sort Order: Newest \u2193"],
    ["newest-asc", "Sort Order: Newest \u2193"],
    ["oldest", "Sort Order: Newest \u2191"],
    ["newest-desc", "Sort Order: Newest \u2191"],
    ["title-asc", "Sort Order: Title \u2193"],
    ["title-desc", "Sort Order: Title \u2191"],
    ["added-asc", "Sort Order: Recently Added \u2193"],
    ["added-desc", "Sort Order: Recently Added \u2191"],
  ])("describes %s", (order, label) => {
    const item = photos.find((entry) => entry.value === orderKey(order));
    expect(sortLabel(order, item)).toBe(label);
  });
  it.each([
    ["size", "Sort Order: File Size \u2191"],
    ["size-asc", "Sort Order: File Size \u2193"],
    ["duration", "Sort Order: Video Duration \u2191"],
    ["duration-asc", "Sort Order: Video Duration \u2193"],
  ])("shows the SQL direction of %s", (order, label) => {
    expect(sortLabel(order, photos.find((entry) => entry.value === orderKey(order)))).toBe(label);
  });
  it.each([
    ["favorites", "Sort Order: Favorites \u2191"],
    ["favorites-asc", "Sort Order: Favorites \u2193"],
  ])("shows the SQL direction of the album option %s", (order, label) => {
    expect(sortLabel(order, albums.find((entry) => entry.value === "favorites"))).toBe(label);
  });
  it.each([
    ["newest", false, false, "mdi-arrow-down", "\u2193"],
    ["newest", true, true, "mdi-arrow-up", "\u2191"],
    ["size", false, true, "mdi-arrow-up", "\u2191"],
    ["size", true, false, "mdi-arrow-down", "\u2193"],
    ["count", false, true, "mdi-arrow-up", "\u2191"],
  ])("shows %s reversed=%s as the SQL direction", (key, reversed, descending, icon, arrow) => {
    expect(sortDescending(key, reversed)).toBe(descending);
    expect(sortArrowIcon(key, reversed)).toBe(icon);
    expect(sortArrow(key, reversed)).toBe(arrow);
  });
  it("names relevance with its arrow and an option without a direction without one", () => {
    const relevance = photos.find((item) => item.value === "relevance");
    expect(sortLabel("relevance", relevance)).toBe("Sort Order: Relevance \u2191");
    expect(sortLabel("relevance-asc", relevance)).toBe("Sort Order: Relevance \u2193");
    expect(sortLabel("random", { value: "random", text: "Random" })).toBe("Sort Order: Random");
  });
  it("describes reversed album locations", () => {
    const location = albums.find((item) => item.value === "place");
    expect(sortLabel("place-desc", location)).toBe("Sort Order: Location \u2191");
  });
  it("has an accessible fallback for a missing option", () => {
    expect(sortLabel("", undefined)).toBe("Sort Order");
  });
});

// naturalDesc lists the menu keys that sort in descending order by default, written out rather than derived.
const naturalDesc = ["relevance", "size", "duration", "favorites", "count"];

// expectedOrder states the request each menu choice must send, written out rather than derived from the helpers.
function expectedOrder(key, reversed) {
  if (!reversed) {
    return key;
  }
  return `${key}-${naturalDesc.includes(key) ? "asc" : "desc"}`;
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
      expect(sortParams({ order: selectSort("none", item, reversed), q: "x" })).toEqual({ order: expectedOrder(item.value, reversed), q: "x" });
    }
    // Choosing the row of an inactive option selects its default direction, and choosing it again reverses it.
    const first = selectSort("none", item);
    expect(first).toBe(expectedOrder(item.value, false));
    expect(selectSort(first, item)).toBe(expectedOrder(item.value, true));
  });
  it.each([
    [{ order: "oldest" }, photos, "newest-desc"],
    [{ order: "oldest", reverse: "true" }, photos, "newest"],
    [{ order: "oldest", reverse: "false" }, photos, "newest-desc"],
    [{ order: "newest", reverse: "true" }, photos, "newest-desc"],
    [{ order: "newest" }, photos, "newest"],
    [{ order: "newest-desc", reverse: "true" }, photos, "newest-desc"],
    [{ order: "title", reverse: "true" }, photos, "title-desc"],
    [{ order: "title", reverse: "false" }, photos, "title"],
    [{ order: "title" }, photos, "title"],
    [{ order: "oldest" }, albums, "added-desc"],
    [{ order: "newest", reverse: "true" }, albums, "added-desc"],
    [{ order: "oldest" }, albumOptions("moment"), "newest-desc"],
    [{ order: "place", reverse: "true" }, albums, "place-desc"],
    [{ order: "name_reverse" }, albums, "name-desc"],
  ])("resolves the legacy URL %o to the same request", (query, items, order) => {
    expect(sortParams(resolveSort(query, storage(), { order: "o", reverse: "r" }, items, "added"))).toEqual({ order });
  });
  it.each([
    [{ o: "oldest" }, photos, "newest-desc"],
    [{ o: "oldest", r: "true" }, photos, "newest"],
    [{ o: "size", r: "true" }, photos, "size-asc"],
    [{ o: "size", r: "false" }, photos, "size"],
    [{ o: "size" }, photos, "size"],
    [{ o: "size-asc", r: "false" }, photos, "size-asc"],
  ])("resolves the stored order %o to the same request", (stored, items, order) => {
    expect(sortParams(resolveSort({}, storage(stored), { order: "o", reverse: "r" }, items, "added"))).toEqual({ order });
  });
});

describe("label sort options", () => {
  const keys = { order: "labels.order", reverse: "labels.reverse" };
  it("offers relevance, name and count", () => {
    expect(labelOptions().map((item) => item.value)).toEqual(["relevance", "slug", "count"]);
  });
  it("keeps a stored labels order that has no stored direction", () => {
    expect(resolveSort({}, storage({ "labels.order": "slug" }), keys, labelOptions(), "relevance")).toEqual({ order: "slug" });
  });
  it("restores and remembers a reversed order", () => {
    const store = storage();
    expect(resolveSort({ order: "count", reverse: "true" }, store, keys, labelOptions(), "relevance")).toEqual({ order: "count-asc" });
    expect(resolveSort({}, store, keys, labelOptions(), "relevance")).toEqual({ order: "count-asc" });
  });
  it.each([[{ order: "random" }], [{ order: "newest" }], [{ order: ["slug", "count"] }]])("refuses the URL order %o and stores the default", (query) => {
    const store = storage({ "labels.order": "slug" });
    expect(resolveSort(query, store, keys, labelOptions(), "relevance")).toEqual({ order: "relevance" });
    expect(store.getItem("labels.order")).toBe("relevance");
  });
});
