import { describe, it, expect } from "vitest";
import { AlbumSortOptions, albumOrder, nextAlbumOrder, albumCoverFrame, albumCoverTone, albumCollapseProgress } from "common/album-view";

describe("album view ordering", () => {
  it("uses saved ordering and normalizes URL directions", () => {
    expect(albumOrder({}, "oldest")).toEqual({ order: "oldest", reverse: false });
    expect(albumOrder({ order: "added", reverse: "true" })).toEqual({ order: "added", reverse: false });
    expect(albumOrder({ order: "newest", reverse: "true" })).toEqual({ order: "newest", reverse: false });
    expect(albumOrder({ order: "size", reverse: "true" })).toEqual({ order: "size", reverse: true });
    expect(albumOrder({ order: "unknown" })).toEqual({ order: "newest", reverse: false });
  });
  it("uses separate date orders and reverses other two-direction options", () => {
    expect(nextAlbumOrder("newest", { order: "newest" })).toEqual({ order: "oldest", reverse: false });
    expect(nextAlbumOrder("newest", { order: "oldest" })).toEqual({ order: "newest", reverse: false });
    for (const order of ["title", "name", "size", "duration"]) {
      expect(nextAlbumOrder(order, { order, reverse: false })).toEqual({ order, reverse: true });
      expect(nextAlbumOrder(order, { order, reverse: true })).toEqual({ order, reverse: false });
    }
    for (const order of ["added", "edited", "relevance"]) {
      expect(nextAlbumOrder(order, { order, reverse: true })).toEqual({ order, reverse: false });
      expect(AlbumSortOptions.find((item) => item.value === order).reversible).toBeUndefined();
    }
  });
});

describe("album cover framing", () => {
  it("computes the centered crop in landscape and portrait layouts", () => {
    expect(albumCoverFrame(600, 300, 200, 200)).toEqual({ width: 600, height: 600, left: 0, top: -150 });
    expect(albumCoverFrame(300, 600, 200, 200)).toEqual({ width: 600, height: 600, left: -150, top: 0 });
    expect(albumCoverFrame(0, 100, 200, 100)).toEqual({ width: 0, height: 0, left: 0, top: 0 });
  });
  it("independently shades both regions for white text", () => {
    const white = [255, 255, 255, 255];
    const black = [0, 0, 0, 255];
    expect(albumCoverTone(white, black)).toEqual({
      "--album-cover-ink": "#fff",
      "--album-cover-shade": "0.54",
      "--album-cover-outline": 0,
      "--album-toolbar-shade": "0",
      "--album-toolbar-outline": 0,
    });
    expect(albumCoverTone(black, white)).toMatchObject({
      "--album-cover-ink": "#fff",
      "--album-cover-shade": "0",
      "--album-toolbar-shade": "0.54",
    });
  });
  it("adds an outline only to the region with bright, varying pixels", () => {
    const brightDetail = [255, 255, 255, 255, 230, 230, 230, 255];
    const darkDetail = [0, 0, 0, 255, 140, 140, 140, 255];
    expect(albumCoverTone(brightDetail, darkDetail)).toMatchObject({
      "--album-cover-ink": "#fff",
      "--album-cover-outline": 1,
      "--album-toolbar-outline": 0,
    });
    expect(albumCoverTone(darkDetail, brightDetail)).toMatchObject({
      "--album-cover-outline": 0,
      "--album-toolbar-outline": 1,
    });
  });
  it("uses the fallback shade where the cover is unavailable", () => {
    expect(albumCoverTone()["--album-cover-shade"]).toBe("0.54");
    expect(albumCoverTone([0, 0, 0, 0])["--album-toolbar-shade"]).toBe("0.54");
  });
});

describe("album toolbar transition", () => {
  it("is transparent at the top and fades continuously before the cover disappears", () => {
    expect(albumCollapseProgress(350)).toBe(0);
    expect(albumCollapseProgress(198)).toBe(0.5);
    expect(albumCollapseProgress(108)).toBe(1);
    expect(albumCollapseProgress(-100)).toBe(1);
  });
});
