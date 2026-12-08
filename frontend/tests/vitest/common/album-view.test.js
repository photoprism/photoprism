import { describe, it, expect } from "vitest";
import { albumPhotoSort, albumCoverBlurred, albumCoverFrame, albumCoverTone, albumCollapseProgress, albumScrimWeight } from "common/album-view";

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
  // red returns the red channel of each sample.
  const red = (samples) => samples.filter((_, i) => i % 4 === 0);
  it("estimates the colors a Gaussian backdrop blur shows", () => {
    const uniform = albumCoverBlurred(image(48, 24, () => [200, 100, 50, 255]), 48, 24);
    expect(uniform.length).toBe(4 * 16 * 8);
    expect(uniform.slice(0, 4)).toEqual([200, 100, 50, 255]);

    // A two-pixel bright line keeps about 10% of its brightness after an 8px blur.
    const line = image(96, 96, (x) => (x === 47 || x === 48 ? [255, 255, 255, 255] : [0, 0, 0, 255]));
    const blurredLine = albumCoverBlurred(line, 96, 96);
    expect(Math.max(...red(blurredLine))).toBeGreaterThan(18);
    expect(Math.max(...red(blurredLine))).toBeLessThan(34);
    expect(Number(albumCoverTone(blurredLine)["--album-cover-shade"])).toBeLessThan(Number(albumCoverTone(line)["--album-cover-shade"]));

    // A bright area much wider than the blur stays bright at its center.
    const wide = image(160, 80, (x) => (x >= 20 && x < 140 ? [255, 255, 255, 255] : [0, 0, 0, 255]));
    expect(Math.max(...red(albumCoverBlurred(wide, 160, 80)))).toBeGreaterThan(250);
  });
  it("returns the inner rectangle of a region with a margin", () => {
    // White outside the inner rectangle still reaches its edge through the blur.
    const region = image(120, 84, (x) => (x >= 96 ? [255, 255, 255, 255] : [0, 0, 0, 255]));
    const inner = albumCoverBlurred(region, 120, 84, { left: 36, top: 36, width: 48, height: 12 });
    expect(inner.length).toBe(4 * 16 * 4);
    expect(red(inner)[0]).toBeLessThan(red(inner).at(-1));
    expect(red(inner).at(-1)).toBeGreaterThan(10);
  });
  it("mixes in the unblurred colors where the blur shows only partly", () => {
    const line = image(96, 96, (x) => (x === 47 || x === 48 ? [255, 255, 255, 255] : [0, 0, 0, 255]));
    const blurred = Math.max(...red(albumCoverBlurred(line, 96, 96)));
    const sharp = Math.max(...red(albumCoverBlurred(line, 96, 96, undefined, undefined, 0)));
    const half = Math.max(...red(albumCoverBlurred(line, 96, 96, undefined, undefined, 0.5)));
    // Unblurred, the line shows at full brightness.
    expect(sharp).toBe(255);
    expect(half).toBeGreaterThan(blurred);
    expect(half).toBeLessThan(sharp);
    // A dark cell next to bright detail keeps at least its blurred value, which deeper rows of text show.
    const edge = image(96, 96, (x) => (x >= 48 ? [255, 255, 255, 255] : [0, 0, 0, 255]));
    const blurredEdge = albumCoverBlurred(edge, 96, 96);
    const weightedEdge = albumCoverBlurred(edge, 96, 96, undefined, undefined, 0.155);
    expect(red(weightedEdge).every((value, i) => value >= red(blurredEdge)[i])).toBe(true);
  });
  it("follows the eased scrim mask", () => {
    expect(albumScrimWeight(0, 112)).toBe(0);
    expect(albumScrimWeight(56, 112)).toBeCloseTo(0.5);
    expect(albumScrimWeight(28, 112)).toBeCloseTo(0.155);
    expect(albumScrimWeight(200, 112)).toBe(1);
    expect(albumScrimWeight(10, NaN)).toBe(1);
    expect(albumScrimWeight(10, 0)).toBe(1);
    // An unknown distance assumes the text is on the unblurred cover.
    expect(albumScrimWeight(NaN, 112)).toBe(0);
  });
  it("keeps translucency and unexpected input unchanged", () => {
    const translucent = image(24, 24, (x) => [128, 128, 128, x === 3 ? 100 : 255]);
    expect(albumCoverBlurred(translucent, 24, 24)).toBe(translucent);
    const pixels = [255, 255, 255, 255];
    expect(albumCoverBlurred(pixels, 10, 10)).toBe(pixels);
    expect(albumCoverBlurred(pixels, 0, 0)).toBe(pixels);
    expect(albumCoverBlurred(image(4, 4, () => [10, 20, 30, 255]), 4, 4, undefined, 0)).toHaveLength(64);
  });
  it("uses a contrast ratio of 3 for large caption text only", () => {
    const sky = [120, 160, 220, 255];
    const regular = albumCoverTone(sky, sky);
    const large = albumCoverTone(sky, sky, 3);
    expect(Number(large["--album-cover-shade"])).toBeLessThan(Number(regular["--album-cover-shade"]));
    expect(large["--album-toolbar-shade"]).toBe(regular["--album-toolbar-shade"]);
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
    // The lowest header leaves 176px below a 64px toolbar at rest.
    expect(albumCollapseProgress(64 + 176, 64)).toBe(0);
    expect(albumCollapseProgress(163)).toBe(0.5);
    expect(albumCollapseProgress(108)).toBe(1);
    expect(albumCollapseProgress(-100)).toBe(1);
  });
});
