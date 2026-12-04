import { afterEach, describe, expect, it, vi } from "vitest";
import Thumb from "model/thumb";
import Util from "common/util";
import { canShareViewerFile, loadViewerShareFile, viewerShareMedia } from "common/viewer-share";

vi.hoisted(() => vi.resetModules());
vi.mock("common/can", async (importOriginal) => ({ ...await importOriginal(), useMp4Hvc: true }));

const thumbs = [{ size: "fit_1920", w: 1920, h: 1200 }, { size: "fit_720", w: 720, h: 720 }, { size: "fit_1280", w: 1280, h: 1280 }];

// options builds a client config for the advertised preview sizes.
function options(thumbPrecacheLimit, sizes = thumbs) {
  const values = { thumbs: sizes };
  if (thumbPrecacheLimit !== undefined) {
    values.thumbPrecacheLimit = thumbPrecacheLimit;
  }
  return { config: { apiUri: "/api/v1", previewToken: "preview", values }, shortVideoDuration: 5 };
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
      url: expect.stringMatching(/\/fit_1920\?filename=1$/),
      preload: true,
    });
  });
  it.each([[1600, "fit_1280"], [1280, "fit_1280"], [1000, "fit_720"], [undefined, "fit_720"], [7680, "fit_1920"]])("resolves cached limit %s to %s", (limit, size) => {
    expect(rendition("beach.jpg", "image", limit).url).toBe(`/api/v1/t/${"a".repeat(40)}/preview/${size}?filename=1`);
  });
  it("uses the JPEG preview for an indexed still GIF", () => {
    const result = rendition("cat.gif", "image", 1920, { Mime: "image/gif", PreviewHash: "b".repeat(40) });
    expect(result).toEqual({ name: "cat.jpg", type: "image/jpeg", url: `/api/v1/t/${"b".repeat(40)}/preview/fit_1920?filename=1`, preload: true });
    expect(result.url).not.toContain("/videos/");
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
  it("requests AVC for Share even when the browser chooses HEVC for playback", () => {
    expect(Util.videoFormat("hvc1", "video/mp4")).toBe("hvc");
    const result = rendition("Gopher.mp4", "video", 1920, { Codec: "hvc1", Mime: "video/mp4" });
    expect(result).toMatchObject({ name: "Gopher.mp4", type: "video/mp4", preload: false });
    expect(result.url).toMatch(/\/videos\/a{40}\/[^/]+\/avc$/);
  });
  it("uses the advertised pre-generated size and ignores crops and larger previews", () => {
    const sizes = [...thumbs, { size: "tile_1600", w: 1600, h: 1600 }, { size: "fit_1500", w: 1500, h: 1200 }];
    const slide = new Thumb({ Hash: "a".repeat(40), Type: "image", OriginalName: "beach.jpg" });
    expect(viewerShareMedia(slide, options(1600, sizes)).url).toMatch(/fit_1500\?filename=1$/);
  });
  it("uses the still's indexed name and preview hash for an Apple Live Photo", () => {
    expect(rendition("still.heic", "live", 1920, { PreviewHash: "d".repeat(40) })).toMatchObject({
      name: "still.jpg", url: expect.stringMatching(/d{40}\/[^/]+\/fit_1920\?filename=1$/),
    });
  });
  it("keeps the Android motion photo stem and shares a still", () => {
    expect(rendition("PXL_0001.MP.jpg", "live", 1920)).toMatchObject({ name: "PXL_0001.MP.jpg", type: "image/jpeg", url: expect.stringMatching(/\/fit_1920\?filename=1$/) });
  });
  it("uses the selected preview hash and flattens the original name", () => {
    expect(rendition("original.png", "image", 1920, { PreviewHash: "e".repeat(40) })).toMatchObject({
      name: "original.jpg", url: expect.stringMatching(/e{40}\/[^/]+\/fit_1920\?filename=1$/),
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
  it("rejects a marked placeholder even when the response is a nonempty 200 MP4", async () => {
    const response = new Response("placeholder", {
      status: 200,
      headers: { "content-type": "video/mp4", "X-Photoprism-Placeholder": "1" },
    });
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(response));
    await expect(loadViewerShareFile({ url: "/video/avc", name: "holiday.mp4", type: "video/mp4" })).rejects.toThrow("Invalid share rendition");
    expect(response.bodyUsed).toBe(false);
  });
  it.each([
    ['attachment; filename="Beach; Morning_fit_720.jpg"', "Beach; Morning_fit_720.jpg"],
    ["attachment; filename*=UTF-8''Caf%C3%A9+Paris_fit_720.jpg", "Café Paris_fit_720.jpg"],
    ["attachment; filename*=UTF-8''..%2Ffolder%5Ca%3Ab%E2%80%AE.png", "a_b.jpg"],
    ["attachment; filename*=UTF-8''%XX", "beach.jpg"],
    [null, "beach.jpg"],
  ])("uses a safe attachment name or the rendition fallback for %j", async (disposition, name) => {
    const headers = { "content-type": "image/jpeg" };
    if (disposition) {
      headers["content-disposition"] = disposition;
    }
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("sample", { headers })));
    const file = await loadViewerShareFile({ url: "/photo?filename=1", name: "beach.jpg", type: "image/jpeg" });
    expect(file).toMatchObject({ name, type: "image/jpeg", size: 6 });
  });
  it.each([
    ["elephantRAW.CR2", null, "raw", "elephantRAW.jpg"],
    ["elephantRAW.CR2", "attachment; filename*=UTF-8''%XX", "raw", "elephantRAW.jpg"],
    ["Shot_1.png", null, "image", "Shot_1.jpg"],
    ["Shot_1.png", "attachment; filename*=UTF-8''%XX", "image", "Shot_1.jpg"],
  ])("shares %s as the indexed JPEG basename with fallback header %j", async (original, disposition, mediaType, name) => {
    const headers = { "content-type": "image/jpeg" };
    if (disposition) {
      headers["content-disposition"] = disposition;
    }
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("sample", { headers })));
    const file = await loadViewerShareFile(rendition(original, mediaType, 1920));
    expect(file).toMatchObject({ name, type: "image/jpeg" });
  });
  it.each([[500, "image/jpeg", "sample"], [200, "image/svg+xml", "sample"], [200, "image/jpeg", ""]])("rejects an invalid rendition (%s, %s, %j)", async (status, type, body) => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(body, { status, headers: { "content-type": type } })));
    await expect(loadViewerShareFile({ url: "/photo", name: "beach.jpg", type: "image/jpeg" })).rejects.toThrow();
  });
});
