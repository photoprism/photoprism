import { describe, it, expect } from "vitest";
import { albumPhotoSort, albumCoverBlurred, albumCoverFrame, albumCoverTone, albumCollapseProgress } from "common/album-view";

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
  // image returns a width x height RGBA buffer filled by color(x, y).
  const image = (width, height, color) => {
    const pixels = new Uint8ClampedArray(width * height * 4);
    for (let y = 0; y < height; y++) {
      for (let x = 0; x < width; x++) {
        pixels.set(color(x, y), (y * width + x) * 4);
      }
    }
    return pixels;
  };
  it("averages the pixels a blurred backdrop shows", () => {
    const uniform = albumCoverBlurred(image(48, 24, () => [200, 100, 50, 255]), 48, 24);
    expect(uniform.length).toBe(4 * 7 * 3);
    expect(uniform.slice(0, 4)).toEqual([200, 100, 50, 255]);

    // A thin bright line on black needs far less shade once blurred.
    const line = image(48, 24, (x) => (x === 20 || x === 21 ? [255, 255, 255, 255] : [0, 0, 0, 255]));
    expect(Math.max(...albumCoverBlurred(line, 48, 24).filter((_, i) => i % 4 === 0))).toBe(43);
    expect(Number(albumCoverTone(albumCoverBlurred(line, 48, 24))["--album-cover-shade"])).toBeLessThan(Number(albumCoverTone(line)["--album-cover-shade"]));

    // A bright patch of one and a half blur radii keeps its full brightness at some step, wherever it is.
    const patch = image(48, 24, (x, y) => (x >= 13 && x < 31 && y >= 3 && y < 21 ? [255, 255, 255, 255] : [0, 0, 0, 255]));
    expect(albumCoverTone(albumCoverBlurred(patch, 48, 24))["--album-cover-shade"]).toBe(albumCoverTone([255, 255, 255, 255])["--album-cover-shade"]);
  });
  it("samples the far edges of the region", () => {
    // Boxes at half-box steps end before the last columns and rows of a 50 x 31 region.
    const edge = image(50, 31, (x, y) => (x >= 48 || y >= 30 ? [255, 255, 255, 255] : [0, 0, 0, 255]));
    const blurred = albumCoverBlurred(edge, 50, 31);
    expect(blurred.length).toBe(4 * 8 * 5);
    expect(Math.max(...blurred.filter((_, i) => i % 4 === 0))).toBe(60);
    const translucentEdge = albumCoverBlurred(image(50, 12, (x) => [0, 0, 0, x === 49 ? 100 : 255]), 50, 12);
    expect(translucentEdge.filter((_, i) => i % 4 === 3)).toContain(100);
    expect(albumCoverBlurred(edge, 50, 31, 1)).toBe(edge);
  });
  it("keeps translucency and unexpected input unchanged", () => {
    const translucent = albumCoverBlurred(image(24, 24, (x) => [128, 128, 128, x === 3 ? 100 : 255]), 24, 24);
    expect(translucent.filter((_, i) => i % 4 === 3)).toContain(100);
    const pixels = [255, 255, 255, 255];
    expect(albumCoverBlurred(pixels, 10, 10)).toBe(pixels);
    expect(albumCoverBlurred(pixels, 0, 0)).toBe(pixels);
    expect(albumCoverBlurred(image(6, 4, () => [10, 20, 30, 255]), 6, 4)).toEqual([10, 20, 30, 255, 10, 20, 30, 255]);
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
