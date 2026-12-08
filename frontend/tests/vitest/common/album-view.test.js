import { describe, it, expect } from "vitest";
import { albumPhotoSort, albumCoverFrame, albumCoverTone, albumCollapseProgress } from "common/album-view";

describe("album view ordering", () => {
  it("uses the saved order without a URL override", () => {
    expect(albumPhotoSort({}, "oldest")).toEqual({ order: "oldest", reverse: false });
    expect(albumPhotoSort({ reverse: "true" }, "size")).toEqual({ order: "size", reverse: false });
    expect(albumPhotoSort({ order: "unknown" })).toEqual({ order: "newest", reverse: false });
  });

  it.each(["added", "relevance"])("normalizes the URL override for %s", (order) => {
    expect(albumPhotoSort({ order, reverse: "true" }, "oldest")).toEqual({ order, reverse: true });
  });

  it.each(["edited", "similar"])("ignores %s, which albums cannot save as their order", (order) => {
    expect(albumPhotoSort({ order, reverse: "true" }, "oldest")).toEqual({ order: "newest", reverse: false });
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
  it.each([
    [255, 255, 0],
    [130, 159, 0],
    [145, 160, 0],
    [144, 160, 1],
  ])("applies the outline thresholds for gray pixels %i and %i", (dark, light, outline) => {
    const pixels = [dark, dark, dark, 255, light, light, light, 255];
    expect(albumCoverTone(pixels)).toMatchObject({
      "--album-cover-outline": outline,
      "--album-toolbar-outline": outline,
    });
  });
  it("uses the fallback shade where the cover is unavailable", () => {
    expect(albumCoverTone()["--album-cover-shade"]).toBe("0.54");
    expect(albumCoverTone([0, 0, 0, 0])["--album-toolbar-shade"]).toBe("0.54");
  });
  it("uses the fallback shade for the translucent cover placeholder", () => {
    const placeholder = [128, 128, 128, 102, 128, 128, 128, 15];
    expect(albumCoverTone(placeholder, [0, 0, 0, 255, ...placeholder])).toMatchObject({
      "--album-cover-shade": "0.54",
      "--album-toolbar-shade": "0.54",
    });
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
