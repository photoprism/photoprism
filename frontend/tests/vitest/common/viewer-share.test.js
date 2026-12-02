import { afterEach, describe, expect, it, vi } from "vitest";
import Thumb from "model/thumb";
import { canShareViewerFile, loadViewerShareFile, viewerShareMedia } from "common/viewer-share";

const thumbs = [{ size: "fit_1920", w: 1920, h: 1920 }, { size: "fit_720", w: 720, h: 720 }, { size: "fit_1280", w: 1280, h: 1280 }];

// options builds a client config for the advertised preview sizes.
function options(thumbPrecacheLimit, sizes = thumbs) {
  return { config: { apiUri: "/api/v1", previewToken: "preview", values: { thumbPrecacheLimit, thumbs: sizes } }, shortVideoDuration: 5 };
}

// rendition creates a share descriptor with realistic indexed slide data.
function rendition(name, type, limit, extra = {}) {
  const slide = new Thumb({ Hash: "a".repeat(40), OriginalName: "path/" + name, Type: type, ...extra });
  return viewerShareMedia(slide, options(limit));
}

afterEach(() => vi.unstubAllGlobals());

describe("viewer share media", () => {
  it.each(["beach.jpg", "beach.CR3", "beach.heic", "beach.png", "beach.tiff", "beach.svg"])("sends a 1920px JPEG for %s", (name) => {
    expect(rendition(name, "image", 1920)).toMatchObject({
      name: "beach.jpg",
      type: "image/jpeg",
      url: expect.stringMatching(/\/fit_1920$/),
      preload: true,
    });
  });
  it.each([[1600, "fit_1280"], [1280, "fit_1280"], [1000, "fit_720"], [undefined, "fit_720"], [7680, "fit_1920"]])("resolves cached limit %s to %s", (limit, size) => {
    expect(rendition("beach.jpg", "image", limit).url).toMatch(new RegExp("/" + size + "$"));
  });
  it.each([
    ["holiday.mov", "video", 1e9, false],
    ["cat.gif", "animated", 10e9, true],
    ["loop.webp", "animated", 3e9, true],
    ["loop.heic", "animated", 6e9, false],
    ["loop.png", "animated", 0, false],
  ])("pins %s to AVC and applies the preload policy", (name, type, Duration, preload) => {
    expect(rendition(name, type, 1920, { Duration, Codec: "hvc1" })).toEqual({
      name: name.replace(/\.[^.]+$/, ".mp4"),
      type: "video/mp4",
      url: expect.stringMatching(/\/videos\/[a-f0-9]{40}\/[^/]+\/avc$/),
      preload,
    });
  });
  it("uses the advertised pre-generated size and ignores crops and larger previews", () => {
    const sizes = [...thumbs, { size: "tile_1600", w: 1600, h: 1600 }, { size: "fit_1500", w: 1500, h: 1200 }];
    const slide = new Thumb({ Hash: "a".repeat(40), Type: "image", OriginalName: "beach.jpg" });
    expect(viewerShareMedia(slide, options(1600, sizes)).url).toMatch(/fit_1500$/);
  });
  it("uses the still's indexed name and preview hash for an Apple Live Photo", () => {
    expect(rendition("still.heic", "live", 1920, { PreviewHash: "d".repeat(40) })).toMatchObject({
      name: "still.jpg", url: expect.stringMatching(/d{40}\/[^/]+\/fit_1920$/),
    });
  });
  it("keeps the Android motion photo stem and shares a still", () => {
    expect(rendition("PXL_0001.MP.jpg", "live", 1920)).toMatchObject({ name: "PXL_0001.MP.jpg", type: "image/jpeg", url: expect.stringMatching(/\/fit_1920$/) });
  });
  it("uses the selected preview hash and flattens the original name", () => {
    expect(rendition("original.png", "image", 1920, { PreviewHash: "e".repeat(40) })).toMatchObject({
      name: "original.jpg", url: expect.stringMatching(/e{40}\/[^/]+\/fit_1920$/),
    });
  });
});

describe("viewer share file", () => {
  it("requires secure context and tests the supplied File", () => {
    const file = new File([], "beach.jpg", { type: "image/jpeg" });
    const canShare = vi.fn().mockReturnValueOnce(true).mockReturnValueOnce(false).mockImplementationOnce(() => { throw Error(); });
    vi.stubGlobal("navigator", { share: vi.fn(), canShare });
    vi.stubGlobal("isSecureContext", true);
    expect(canShareViewerFile(file)).toBe(true);
    expect(canShare).toHaveBeenCalledWith({ files: [file] });
    expect(canShareViewerFile(file)).toBe(false);
    expect(canShareViewerFile(file)).toBe(false);
    vi.stubGlobal("isSecureContext", false);
    expect(canShareViewerFile(file)).toBe(false);
    expect(canShare).toHaveBeenCalledTimes(3);
  });
  it("keeps bytes, filename, and type, accepting MIME parameters", async () => {
    const signal = new AbortController().signal;
    const fetch = vi.fn().mockResolvedValue(new Response("sample", { headers: { "content-type": "video/mp4; codecs=avc1" } }));
    vi.stubGlobal("fetch", fetch);
    const file = await loadViewerShareFile({ url: "/video/avc", name: "holiday.mp4", type: "video/mp4" }, signal);
    expect(file).toBeInstanceOf(File);
    expect(file).toMatchObject({ name: "holiday.mp4", type: "video/mp4", size: 6 });
    expect(fetch).toHaveBeenCalledWith("/video/avc", { signal });
  });
  it.each([[500, "image/jpeg", "sample"], [200, "image/svg+xml", "sample"], [200, "image/jpeg", ""]])("rejects an invalid rendition (%s, %s, %j)", async (status, type, body) => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(body, { status, headers: { "content-type": type } })));
    await expect(loadViewerShareFile({ url: "/photo", name: "beach.jpg", type: "image/jpeg" })).rejects.toThrow();
  });
});
