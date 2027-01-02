import { afterEach, describe, expect, it, vi } from "vitest";
import { $config } from "app/session";
import Photo from "model/photo";
import Util from "common/util";
import { canShareViewerFile, loadViewerShareFile, viewerShareMedia } from "common/viewer-share";

vi.hoisted(() => vi.resetModules());
vi.mock("common/can", async (importOriginal) => ({ ...await importOriginal(), useMp4Hvc: true }));

const hash = "a".repeat(40);
const primaryHash = "b".repeat(40);
const thumbs = [
  { size: "fit_1920", w: 1920, h: 1200 },
  { size: "fit_720", w: 720, h: 720 },
  { size: "fit_1280", w: 1280, h: 1280 },
  { size: "fit_2560", w: 2560, h: 2560 },
  { size: "tile_1920", w: 1920, h: 1920 },
  { size: "fit_1600", w: 1200, h: 1600 },
];

// options builds a client config with the advertised thumbnail sizes.
function options(thumbLimit, sizes = thumbs) {
  return {
    config: { apiUri: "/api/v1", previewToken: "preview", values: { thumbs: sizes, thumbLimit } },
    shortVideoDuration: 5,
  };
}

// photoWithFile creates a Photo with one indexed media file.
function photoWithFile(name = "beach.jpg", type = "image", file = {}, values = {}) {
  return new Photo({
    Type: type,
    Files: [{ Name: "path/" + name, FileType: name.split(".").pop().toLowerCase(), Hash: hash, Root: "/", ...file }],
    ...values,
  });
}

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("Photo share filename", () => {
  it("uses the indexed original's name for file and the camera name for original", () => {
    const photo = photoWithFile("elephantRAW.CR2", "raw", {}, {
      Files: [
        { Name: "path/elephantRAW.jpg", FileType: "jpg", Primary: true, Hash: primaryHash },
        { Name: "path/elephantRAW.CR2", OriginalName: "camera/IMG_0042.CR2", FileType: "cr2", MediaType: "raw", Root: "/", Hash: hash },
      ],
    });
    expect(photo.shareFileName("file")).toBe("elephantRAW.jpg");
    expect(photo.shareFileName("original")).toBe("IMG_0042.jpg");
    expect(viewerShareMedia(photo, options()).url).toBe(`/api/v1/t/${primaryHash}/preview/fit_1920`);
  });

  it("reads the download setting and falls back to the indexed name when the original name is empty", () => {
    const getSettings = vi.spyOn($config, "getSettings").mockReturnValue({ download: { name: "original" } });
    expect(photoWithFile("holiday.mov", "video", { OriginalName: "camera\\clip.mov" }).shareFileName()).toBe("clip.mp4");
    expect(photoWithFile("holiday.mov", "video").shareFileName()).toBe("holiday.mp4");
    getSettings.mockReturnValue(undefined);
    expect(photoWithFile("holiday.mov", "video", { OriginalName: "clip.mov" }).shareFileName()).toBe("holiday.mp4");
  });

  it("uses the localized capture time and slugified title for share", () => {
    const photo = photoWithFile("beach.jpg", "image", {}, {
      Title: "Beach & Sunshine!",
      TakenAtLocal: "2024-02-03T11:05:06Z",
      TakenAt: "2024-02-03T15:05:06Z",
    });
    expect(photo.shareFileName("share")).toBe("20240203-110506-beach-and-sunshine.jpg");
  });

  it.each([
    { TakenAt: "2024-02-03T15:05:06Z" },
    { Title: "Beach" },
    { Title: "Beach", TakenAt: "0001-01-01T00:00:00Z" },
  ])("falls back to the file name when title or capture time is absent (%j)", (values) => {
    const photo = photoWithFile("PXL_0001.MP.jpg", "live", { OriginalName: "camera.jpg" }, values);
    expect(photo.shareFileName("share")).toBe("PXL_0001.MP.jpg");
  });

  it("caps a long title while keeping the timestamp and extension", () => {
    const photo = photoWithFile("loop.gif", "animated", {}, { Title: "Long title ".repeat(40), TakenAt: "2024-02-03T15:05:06Z" });
    expect(photo.shareFileName("share")).toMatch(/^20240203-150506-long-title.*\.mp4$/);
    expect(photo.shareFileName("share").length).toBeLessThanOrEqual(124);
  });
});

describe("viewer share media", () => {
  it.each([
    ["beach.jpg", "image"], ["beach.CR2", "raw"], ["beach.heic", "image"],
    ["beach.png", "image"], ["beach.gif", "image"], ["beach.heic", "live"],
  ])("uses a JPEG for %s (%s)", (name, type) => {
    expect(viewerShareMedia(photoWithFile(name, type), options())).toEqual({
      name: "beach.jpg",
      type: "image/jpeg",
      url: `/api/v1/t/${hash}/preview/fit_1920`,
      preload: true,
    });
  });

  it.each([
    [1600, "fit_1600"], [1280, "fit_1280"], [1000, "fit_720"], [640, "fit_720"],
    [undefined, "fit_1920"], [7680, "fit_1920"],
  ])("resolves thumbLimit %s to %s", (limit, size) => {
    expect(viewerShareMedia(photoWithFile(), options(limit)).url).toBe(`/api/v1/t/${hash}/preview/${size}`);
  });

  it("checks both advertised dimensions and ignores crop sizes", () => {
    const sizes = [{ size: "fit_1800", w: 1400, h: 2000 }, { size: "tile_1700", w: 1700, h: 1700 }, { size: "fit_1500", w: 1500, h: 1500 }];
    expect(viewerShareMedia(photoWithFile(), options(1800, sizes)).url).toBe(`/api/v1/t/${hash}/preview/fit_1500`);
  });

  it("downloads an indexed AVC MP4 directly", () => {
    const photo = photoWithFile("Gopher.mp4", "video", { Codec: "avc1", Mime: "video/mp4", Video: true });
    expect(viewerShareMedia(photo, options())).toEqual({
      name: "Gopher.mp4",
      type: "video/mp4",
      url: `/api/v1/videos/${hash}/preview/avc?download=1`,
      preload: false,
    });
  });

  it("loads H.264 in a MOV container as MP4 on demand", async () => {
    const photo = photoWithFile("holiday.mov", "video", { Codec: "avc1", Mime: "video/quicktime", Video: true, Duration: 1e9 });
    const rendition = viewerShareMedia(photo, options());
    expect(rendition.preload).toBe(false);
    const fetch = vi.fn().mockResolvedValue(new Response("sample", { headers: { "content-type": "video/mp4" } }));
    vi.stubGlobal("fetch", fetch);
    const file = await loadViewerShareFile(rendition);
    expect(fetch).toHaveBeenCalledExactlyOnceWith(`/api/v1/videos/${hash}/preview/avc?download=1`, expect.any(Object));
    expect(file).toMatchObject({ name: "holiday.mp4", type: "video/mp4", size: 6 });
  });

  it("preloads the GIF's AVC rendition when stacked with a same-name MP4", () => {
    const photo = photoWithFile("cat.gif", "animated", { Duration: 3e9 });
    photo.Files.push({ Name: "path/cat.mp4", FileType: "mp4", Codec: "avc1", Video: true, Hash: primaryHash });
    expect(viewerShareMedia(photo, options())).toEqual({
      name: "cat.mp4",
      type: "video/mp4",
      url: `/api/v1/videos/${hash}/preview/avc?download=1`,
      preload: true,
    });
  });

  it("requests AVC conversion even when the browser prefers HEVC playback", () => {
    const Codec = "hvc1";
    const Mime = "video/mp4";
    expect(Util.videoFormat(Codec, Mime)).toBe("hvc");
    const photo = photoWithFile("holiday.mp4", "video", { Codec, Mime, Video: true });
    expect(viewerShareMedia(photo, options())).toEqual({
      name: "holiday.mp4",
      type: "video/mp4",
      url: `/api/v1/videos/${hash}/preview/avc?download=1`,
      preload: false,
    });
  });

  it.each([
    ["holiday.mov", "video", 1e9, false],
    ["cat.gif", "animated", 5e9, true],
    ["cat.gif", "animated", 10e9, false],
    ["loop.webp", "animated", 3e9, true],
    ["loop.webp", "animated", 6e9, false],
  ])("uses AVC for %s (%s, %d ns)", (name, type, Duration, preload) => {
    const photo = photoWithFile(name, type, { Duration, Video: type === "video", Primary: false });
    expect(viewerShareMedia(photo, options())).toEqual({
      name: name.replace(/\.[^.]+$/, ".mp4"),
      type: "video/mp4",
      url: `/api/v1/videos/${hash}/preview/avc?download=1`,
      preload,
    });
  });

  it.each([
    ["beach.jpg", "image"], ["holiday.mp4", "video"], ["cat.gif", "animated"],
  ])("does not share %s when its resolved file is unavailable", (name, type) => {
    expect(viewerShareMedia(photoWithFile(name, type, { Missing: true }), options())).toBeNull();
    expect(viewerShareMedia(photoWithFile(name, type, { Error: "unavailable" }), options())).toBeNull();
    expect(viewerShareMedia(photoWithFile(name, type, { Hash: "" }), options())).toBeNull();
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

  it.each(["avc1", "hvc1"])("keeps bytes, filename, and type for %s, accepting MIME parameters", async (Codec) => {
    const rendition = viewerShareMedia(photoWithFile("holiday.mp4", "video", { Codec }), options());
    const signal = new AbortController().signal;
    const fetch = vi.fn().mockResolvedValue(new Response("sample", {
      headers: { "content-type": "video/mp4; codecs=avc1", "content-disposition": 'attachment; filename="someone-else.mp4"' },
    }));
    vi.stubGlobal("fetch", fetch);
    const file = await loadViewerShareFile(rendition, signal);
    expect(file).toBeInstanceOf(File);
    expect(file).toMatchObject({ name: "holiday.mp4", type: "video/mp4", size: 6 });
    expect(fetch).toHaveBeenCalledWith(rendition.url, { signal });
  });

  it.each([[500, "image/jpeg", "sample"], [200, "image/svg+xml", "sample"], [200, "image/jpeg", ""]])("rejects an invalid rendition (%s, %s, %j)", async (status, type, body) => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(body, { status, headers: { "content-type": type } })));
    await expect(loadViewerShareFile(viewerShareMedia(photoWithFile(), options()))).rejects.toThrow();
  });

  it("preserves AbortError for the caller to ignore", async () => {
    const error = new DOMException("Aborted", "AbortError");
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(error));
    await expect(loadViewerShareFile(viewerShareMedia(photoWithFile(), options()))).rejects.toBe(error);
  });
});
