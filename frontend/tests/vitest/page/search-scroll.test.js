// Calls search() of the infinite-scrolling pages with a stub `this` to pin that an unchanged
// filter leaves scrolling and the remembered offset alone, while a changed one reloads from the top.
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";

import PPagePhotos from "page/photos.vue";
import PPageAlbumPhotos from "page/album/photos.vue";
import PPageAlbums from "page/albums.vue";
import PPageLabels from "page/labels.vue";
import PPagePeopleRecognized from "page/people/recognized.vue";
import { Photo } from "model/photo";
import Album from "model/album";
import Label from "model/label";
import Subject from "model/subject";
import { getAppStorage } from "common/storage";

const appStorage = getAppStorage();

const pages = [
  { name: "photos", page: PPagePhotos, model: Photo, lightbox: true, storageKey: "photos.offset", filter: { q: "cat", order: "newest" } },
  { name: "album/photos", page: PPageAlbumPhotos, model: Photo, lightbox: true, storageKey: "", filter: { q: "cat", order: "newest-desc" } },
  { name: "albums", page: PPageAlbums, model: Album, storageKey: "albums.offset", filter: { q: "trip", order: "name" } },
  { name: "labels", page: PPageLabels, model: Label, storageKey: "labels.offset", filter: { q: "dog", order: "relevance" } },
  { name: "people/recognized", page: PPagePeopleRecognized, model: Subject, storageKey: "people.recognized.offset", filter: { q: "jane" } },
];

// newStub returns a loaded page with scrolling enabled and every page method bound to it.
function newStub(page, filter, lastFilter, backNav) {
  const stub = {
    batchSize: 60,
    offset: 120,
    page: 2,
    loading: false,
    listen: true,
    active: true,
    complete: false,
    dirty: false,
    scrollDisabled: false,
    filter: { ...filter },
    lastFilter: { ...lastFilter },
    staticFilter: {},
    settings: {},
    results: [],
    lightbox: { open: false, results: [] },
    restoring: false,
    restoreTargetCount: 240,
    restorePending: 0,
    uid: "as6sg6bxpogaaba7",
    model: { Order: "newest-desc" },
    $route: { name: "test", query: {} },
    $view: { wasBackwardNavigation: () => backNav, isHidden: () => false },
    $refs: {},
  };

  for (const [key, fn] of Object.entries(page.methods)) {
    stub[key] = fn.bind(stub);
  }

  // The album page compares the last search key, which also holds the album and its sort order.
  if (stub.currentSort) {
    stub.lastSearch = { ...lastFilter, s: stub.uid, ...stub.currentSort() };
  }

  return stub;
}

describe.each(pages)("page/$name search", ({ page, model, lightbox, storageKey, filter }) => {
  let searchSpy;

  beforeEach(() => {
    searchSpy = vi.spyOn(model, "search").mockReturnValue(new Promise(() => {}));
    if (storageKey) {
      appStorage.setItem(storageKey, "120");
    }
  });
  afterEach(() => {
    vi.restoreAllMocks();
    if (storageKey) {
      appStorage.removeItem(storageKey);
    }
  });

  // Albums and labels reset lastFilter before each search, so this pins the order rather than a reachable path there.
  it("keeps scrolling enabled when the filter is unchanged", () => {
    const stub = newStub(page, filter, filter, false);

    page.methods.search.call(stub);

    expect(searchSpy).not.toHaveBeenCalled();
    expect(stub.scrollDisabled).toBe(false);
    expect(stub.offset).toBe(120);
    expect(stub.restoreTargetCount).toBe(240);
    if (storageKey) {
      expect(appStorage.getItem(storageKey)).toBe("120");
    }

    stub.loadMore();

    expect(searchSpy).toHaveBeenCalledTimes(1);
    expect(searchSpy.mock.calls[0][0]).toMatchObject({ offset: 120, count: 60, q: filter.q });
  });
  it("skips the search while the lightbox is open", () => {
    const stub = newStub(page, filter, { ...filter, q: "other" }, false);
    stub.lightbox.open = true;

    page.methods.search.call(stub);

    expect(searchSpy).toHaveBeenCalledTimes(lightbox ? 0 : 1);
    expect(stub.scrollDisabled).toBe(!lightbox);
  });
  it("reloads from the top when the filter changed", () => {
    const stub = newStub(page, filter, { ...filter, q: "other" }, false);

    page.methods.search.call(stub);

    expect(searchSpy).toHaveBeenCalledTimes(1);
    expect(searchSpy.mock.calls[0][0]).toMatchObject({ offset: 0, count: 60, q: filter.q });
    expect(stub.scrollDisabled).toBe(true);
    expect(stub.lastFilter).toEqual(filter);
    if (storageKey) {
      expect(Number(appStorage.getItem(storageKey))).toBe(0);
    }
  });
  it("keeps the remembered offset on back navigation", () => {
    const stub = newStub(page, filter, {}, true);

    page.methods.search.call(stub);

    expect(searchSpy).toHaveBeenCalledTimes(1);
    expect(searchSpy.mock.calls[0][0]).toMatchObject({ offset: 0, count: storageKey ? 180 : 60 });
    expect(stub.scrollDisabled).toBe(true);
    if (storageKey) {
      expect(appStorage.getItem(storageKey)).toBe("120");
    }
  });
  it("caps the remembered offset on back navigation", () => {
    if (storageKey) {
      appStorage.setItem(storageKey, "1000000");
    }
    const stub = newStub(page, filter, {}, true);

    page.methods.search.call(stub);

    expect(searchSpy).toHaveBeenCalledTimes(1);
    expect(searchSpy.mock.calls[0][0]).toMatchObject({ offset: 0, count: storageKey ? model.restoreCap(60) : 60 });
    expect(model.restoreCap(60)).toBe(600);
  });
  it.each(["-5", "-500", "abc", "0"])("loads one batch on back navigation with a remembered offset of %s", (value) => {
    if (storageKey) {
      appStorage.setItem(storageKey, value);
    }
    const stub = newStub(page, filter, {}, true);

    page.methods.search.call(stub);

    expect(searchSpy).toHaveBeenCalledTimes(1);
    expect(searchSpy.mock.calls[0][0]).toMatchObject({ offset: 0, count: 60 });
  });
});
