import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import Lightbox from "component/lightbox.vue";
import Menu from "component/lightbox/menu.vue";
import ConfirmDialog from "component/confirm/dialog.vue";
import Util from "common/util";
import Thumb from "model/thumb";
import Photo from "model/photo";

const slideHash = "a".repeat(40);

// setup mounts the Lightbox with its real menu and confirmation components.
async function setup(type = "image", name = "beach.jpg", canDownload = true, file = {}) {
  const notify = { error: vi.fn() };
  const wrapper = mount(Lightbox, {
    global: {
      components: {
        VDialog: { props: ["modelValue"], template: '<div><slot v-if="modelValue" /></div>' },
        VMenu: { props: ["modelValue"], template: '<div v-if="modelValue"><slot /></div>' },
        VListItem: { props: ["disabled", "title"], template: '<button :disabled="disabled">{{ title }}</button>' },
        VProgressLinear: { template: "<div></div>" },
        VList: { template: "<div><slot /></div>" },
        VCard: { template: "<div><slot /></div>" },
        VCardTitle: { template: "<div><slot /></div>" },
        VCardActions: { template: "<div><slot /></div>" },
        VIcon: { template: "<span></span>" },
        VBtn: { template: "<button><slot /></button>" },
      },
      stubs: {
        "p-photo-export-dialog": true,
        "p-meta-face-markers": true,
        "p-pdf-viewer": true,
      },
      mocks: { $notify: notify, $util: Util },
    },
  });
  const model = new Thumb({ UID: "ps6sg6be2lvl0yh7", Hash: slideHash, Type: type });
  const photo = new Photo({
    UID: model.UID,
    Type: type,
    Files: [{ Name: name, Hash: "b".repeat(40), Primary: true, Video: type === "video", ...file }],
  });
  const loadPhoto = vi.spyOn(model, "loadPhoto").mockResolvedValue(photo);
  await wrapper.setData({ visible: true, canDownload, model, menuElement: document.createElement("button") });
  const openMenu = async () => {
    wrapper.findComponent(Menu).vm.show();
    await flushPromises();
  };
  return { wrapper, lightbox: wrapper.vm.$.proxy, notify, openMenu, loadPhoto };
}

// changeSlide moves the open viewer to a second photo through PhotoSwipe's change handler.
async function changeSlide(lightbox) {
  const next = new Thumb({ UID: "ps6sg6be2lvl0yh8", Type: "image" });
  await wrapper.setData({ index: 0, models: [lightbox.model, next] });
  await wrapper.setData({ lightbox: { pswp: { currIndex: 1 } } });
  try {
    lightbox.onChange();
    expect(lightbox.model.UID).toBe(next.UID);
  } finally {
    await wrapper.setData({ lightbox: null });
  }
}

// mediaResponse creates a minimal rendition with the requested MIME type.
function mediaResponse(type, status = 200) {
  return new Response("media", { status, headers: { "content-type": type } });
}

let share;
let canShare;
let fetchMedia;
let wrapper;

beforeEach(() => {
  share = vi.fn().mockResolvedValue(undefined);
  canShare = vi.fn().mockReturnValue(true);
  fetchMedia = vi.fn().mockImplementation(async () => mediaResponse("image/jpeg"));
  vi.stubGlobal("isSecureContext", true);
  vi.stubGlobal("navigator", { canShare, share });
  vi.stubGlobal("fetch", fetchMedia);
});

afterEach(() => {
  wrapper?.unmount();
  wrapper = null;
  vi.unstubAllGlobals();
});

describe("Lightbox share", () => {
  it("preloads the photo and shares the cached File next to Download", async () => {
    const ctx = await setup();
    wrapper = ctx.wrapper;
    await ctx.openMenu();
    expect(fetchMedia).toHaveBeenCalledTimes(1);
    expect(ctx.loadPhoto).toHaveBeenCalledOnce();
    expect(wrapper.get(".action-download").element.nextElementSibling).toBe(wrapper.get(".action-share").element);
    await wrapper.get(".action-share").trigger("click");
    expect(share).toHaveBeenCalledExactlyOnceWith({ files: [expect.objectContaining({ name: "beach.jpg", type: "image/jpeg", size: 5 })] });
    expect(wrapper.findComponent(ConfirmDialog).props("visible")).toBe(false);
  });

  it("preloads only a JPEG when opening the menu for a still GIF", async () => {
    const ctx = await setup("image", "cat.gif", true, { FileType: "gif" });
    wrapper = ctx.wrapper;
    await ctx.openMenu();
    expect(fetchMedia).toHaveBeenCalledExactlyOnceWith(expect.stringMatching(/\/t\/b{40}\/[^/]*\/fit_\d+$/), expect.any(Object));
    expect(ctx.lightbox.shareFile).toMatchObject({ name: "cat.jpg", type: "image/jpeg" });
  });

  it.each(["shareLoading", "shareInProgress"])("blocks a direct onShare call while %s is set", async (guard) => {
    const ctx = await setup();
    wrapper = ctx.wrapper;
    await ctx.openMenu();
    expect(ctx.lightbox.shareFile).toBeInstanceOf(File);
    expect(ctx.lightbox.isCurrentShare(ctx.lightbox.shareJob)).toBe(true);
    await wrapper.setData({ [guard]: true });
    await ctx.lightbox.onShare();
    expect(share).not.toHaveBeenCalled();
  });

  it("aborts share preparation and clears the job when onChange switches slides", async () => {
    const ctx = await setup();
    wrapper = ctx.wrapper;
    await ctx.openMenu();
    const { controller } = ctx.lightbox.shareJob;
    expect(ctx.lightbox.shareFile).toBeInstanceOf(File);
    await changeSlide(ctx.lightbox);
    expect(controller.signal.aborted).toBe(true);
    expect(ctx.lightbox.shareJob).toBeNull();
    expect(ctx.lightbox.sharePhoto).toBeNull();
    expect(ctx.lightbox.shareFile).toBeNull();
  });

  it("discards a file that finishes loading after the slide changes", async () => {
    const ctx = await setup();
    wrapper = ctx.wrapper;
    const pending = Promise.withResolvers();
    fetchMedia.mockReturnValueOnce(pending.promise);
    await ctx.openMenu();
    const request = ctx.lightbox.onShare();
    expect(ctx.lightbox.shareLoading).toBe(true);
    await changeSlide(ctx.lightbox);
    pending.resolve(mediaResponse("image/jpeg"));
    await request;
    expect(ctx.lightbox.shareFile).toBeNull();
    expect(share).not.toHaveBeenCalled();
    expect(ctx.notify.error).not.toHaveBeenCalled();
  });

  it("resets a pending browser share and ignores its completion during the next share", async () => {
    const ctx = await setup();
    wrapper = ctx.wrapper;
    const first = Promise.withResolvers();
    const second = Promise.withResolvers();
    share.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);
    await ctx.openMenu();
    const firstShare = ctx.lightbox.onShare();
    expect(ctx.lightbox.shareInProgress).toBe(true);
    ctx.lightbox.resetShare();
    expect(ctx.lightbox.shareInProgress).toBe(false);

    ctx.lightbox.prepareShare();
    await flushPromises();
    const secondShare = ctx.lightbox.onShare();
    expect(share).toHaveBeenCalledTimes(2);
    first.resolve();
    await firstShare;
    expect(ctx.lightbox.shareInProgress).toBe(true);
    second.resolve();
    await secondShare;
    expect(ctx.lightbox.shareInProgress).toBe(false);
  });

  it.each(["denied", "missing canShare", "missing share", "insecure", "mime refused"])("hides Share when %s", async (reason) => {
    if (reason === "missing canShare") {
      vi.stubGlobal("navigator", { share });
    } else if (reason === "missing share") {
      vi.stubGlobal("navigator", { canShare });
    } else if (reason === "insecure") {
      vi.stubGlobal("isSecureContext", false);
    } else if (reason === "mime refused") {
      canShare.mockReturnValue(false);
    }
    const ctx = await setup("image", "beach.jpg", reason !== "denied");
    wrapper = ctx.wrapper;
    await ctx.openMenu();
    expect(wrapper.find(".action-share").exists()).toBe(false);
    expect(wrapper.find(".action-download").exists()).toBe(reason !== "denied");
    expect(fetchMedia).not.toHaveBeenCalled();
    expect(ctx.loadPhoto).toHaveBeenCalledTimes(reason === "mime refused" ? 1 : 0);
  });

  it.each([{ Missing: true }, { Error: "unavailable" }])("hides Share for an unavailable file (%j)", async (file) => {
    const ctx = await setup("image", "beach.jpg", true, file);
    wrapper = ctx.wrapper;
    await ctx.openMenu();
    expect(ctx.loadPhoto).toHaveBeenCalledOnce();
    expect(wrapper.find(".action-share").exists()).toBe(false);
    expect(fetchMedia).not.toHaveBeenCalled();
  });

  it("keeps Share hidden while photo details load and discards details after a close", async () => {
    const ctx = await setup();
    wrapper = ctx.wrapper;
    const pending = Promise.withResolvers();
    ctx.loadPhoto.mockReturnValueOnce(pending.promise);
    await ctx.openMenu();
    expect(wrapper.find(".action-share").exists()).toBe(false);
    await wrapper.setData({ visible: false });
    pending.resolve(new Photo({ Files: [{ Name: "beach.jpg", Hash: slideHash }] }));
    await flushPromises();
    expect(ctx.lightbox.sharePhoto).toBeNull();
    expect(fetchMedia).not.toHaveBeenCalled();
  });

  it("loads a video on selection, blocks duplicate clicks, and confirms with the same File", async () => {
    const ctx = await setup("video", "holiday.mov", true, { Codec: "avc1", Mime: "video/quicktime", FileType: "mov" });
    wrapper = ctx.wrapper;
    let finish;
    fetchMedia.mockImplementation(() => new Promise((resolve) => { finish = resolve; }));
    share.mockRejectedValueOnce(new DOMException("Activation expired", "NotAllowedError"));
    await ctx.openMenu();
    expect(fetchMedia).not.toHaveBeenCalled();
    await wrapper.get(".action-share").trigger("click");
    await wrapper.get(".action-share").trigger("click");
    expect(wrapper.find(".p-lightbox-share-progress").exists()).toBe(true);
    expect(wrapper.get('[role="status"]').text()).toBe("Please wait…");
    expect(wrapper.get(".action-share").attributes("disabled")).toBeDefined();
    finish(mediaResponse("video/mp4"));
    await flushPromises();
    expect(wrapper.find(".p-lightbox-share-progress").exists()).toBe(false);
    expect(share).toHaveBeenCalledTimes(1);
    const dialog = wrapper.findComponent(ConfirmDialog);
    expect(dialog.props("visible")).toBe(true);
    expect(dialog.props("text")).toBe("Share now?");
    expect(ctx.lightbox.shareFile).toMatchObject({ name: "holiday.mp4", type: "video/mp4" });
    await dialog.get(".action-confirm").trigger("click");
    expect(share).toHaveBeenCalledTimes(2);
    expect(share.mock.calls[0][0].files[0]).toBe(share.mock.calls[1][0].files[0]);
    expect(fetchMedia).toHaveBeenCalledTimes(1);
  });

  it("allows another share after dismissing the share sheet or confirmation dialog", async () => {
    const ctx = await setup();
    wrapper = ctx.wrapper;
    share.mockRejectedValueOnce(new DOMException("Dismissed", "AbortError"));
    share.mockRejectedValueOnce(new DOMException("Expired", "NotAllowedError"));
    await ctx.openMenu();
    await wrapper.get(".action-share").trigger("click");
    await flushPromises();
    expect(ctx.notify.error).not.toHaveBeenCalled();
    await wrapper.get(".action-share").trigger("click");
    await flushPromises();
    const dialog = wrapper.findComponent(ConfirmDialog);
    await dialog.get(".action-cancel").trigger("click");
    await flushPromises();
    expect(share).toHaveBeenCalledTimes(2);
    expect(dialog.props("visible")).toBe(false);
    expect(wrapper.get(".action-share").attributes("disabled")).toBeUndefined();
    expect(ctx.lightbox.model.Hash).toBe(slideHash);
    expect(ctx.notify.error).not.toHaveBeenCalled();
  });

  it("notifies on failed media requests and lets the user retry", async () => {
    const ctx = await setup();
    wrapper = ctx.wrapper;
    fetchMedia.mockResolvedValueOnce(mediaResponse("image/jpeg", 500)).mockResolvedValueOnce(mediaResponse("image/jpeg", 500));
    await ctx.openMenu();
    await wrapper.get(".action-share").trigger("click");
    await flushPromises();
    expect(ctx.notify.error).toHaveBeenCalledWith("Something went wrong, try again");
    expect(share).not.toHaveBeenCalled();
    await wrapper.get(".action-share").trigger("click");
    await flushPromises();
    expect(share).toHaveBeenCalledTimes(1);
  });

  it("retries a failed preload on the first Share click", async () => {
    const ctx = await setup();
    wrapper = ctx.wrapper;
    fetchMedia.mockResolvedValueOnce(mediaResponse("image/jpeg", 500));
    await ctx.openMenu();
    await wrapper.get(".action-share").trigger("click");
    await flushPromises();
    expect(fetchMedia).toHaveBeenCalledTimes(2);
    expect(share).toHaveBeenCalledOnce();
    expect(ctx.notify.error).not.toHaveBeenCalled();
  });

  it("ignores an aborted media request", async () => {
    const ctx = await setup("video", "holiday.mov");
    wrapper = ctx.wrapper;
    fetchMedia.mockRejectedValueOnce(new DOMException("Aborted", "AbortError"));
    await ctx.openMenu();
    await ctx.lightbox.onShare();
    expect(share).not.toHaveBeenCalled();
    expect(ctx.notify.error).not.toHaveBeenCalled();
    expect(ctx.lightbox.shareLoading).toBe(false);
  });

  it("reports failure when the fresh confirmation gesture is refused", async () => {
    const ctx = await setup();
    wrapper = ctx.wrapper;
    share.mockRejectedValue(new DOMException("Activation expired", "NotAllowedError"));
    await ctx.openMenu();
    await wrapper.get(".action-share").trigger("click");
    const dialog = wrapper.findComponent(ConfirmDialog);
    await dialog.get(".action-confirm").trigger("click");
    await flushPromises();
    expect(share).toHaveBeenCalledTimes(2);
    expect(dialog.props("visible")).toBe(false);
    expect(ctx.notify.error).toHaveBeenCalledExactlyOnceWith("Something went wrong, try again");
    expect(fetchMedia).toHaveBeenCalledOnce();
  });

  it.each([
    [50 * 1024 * 1024 + 1, "NotAllowedError", "File too large"],
    [50 * 1024 * 1024, "NotAllowedError", "Something went wrong, try again"],
    [50 * 1024 * 1024 + 1, "DataError", "Something went wrong, try again"],
  ])("reports the confirmed share failure for %d bytes and %s", async (size, error, message) => {
    const ctx = await setup("video", "holiday.mov");
    wrapper = ctx.wrapper;
    fetchMedia.mockResolvedValueOnce(mediaResponse("video/mp4"));
    share.mockRejectedValueOnce(new DOMException("Expired", "NotAllowedError")).mockRejectedValueOnce(new DOMException("Denied", error));
    await ctx.openMenu();
    const file = await ctx.lightbox.loadShare(ctx.lightbox.shareJob);
    Object.defineProperty(file, "size", { value: size });
    await ctx.lightbox.onShare();
    expect(ctx.lightbox.shareConfirm).toBe(true);
    expect(ctx.notify.error).not.toHaveBeenCalled();
    await ctx.lightbox.onShareConfirm();
    expect(share).toHaveBeenCalledTimes(2);
    expect(ctx.lightbox.shareConfirm).toBe(false);
    expect(ctx.notify.error).toHaveBeenCalledExactlyOnceWith(message);
  });

  it("removes the action if the browser refuses the loaded File", async () => {
    const ctx = await setup();
    wrapper = ctx.wrapper;
    canShare.mockImplementation(({ files }) => files[0].size === 0);
    await ctx.openMenu();
    expect(fetchMedia).toHaveBeenCalledOnce();
    expect(wrapper.find(".action-share").exists()).toBe(false);
    expect(share).not.toHaveBeenCalled();
  });

  it("invalidates a pending File and suppresses notification when the viewer closes", async () => {
    const ctx = await setup();
    wrapper = ctx.wrapper;
    let finish;
    fetchMedia.mockImplementation(() => new Promise((resolve) => { finish = resolve; }));
    await ctx.openMenu();
    await wrapper.get(".action-share").trigger("click");
    const { signal } = fetchMedia.mock.calls[0][1];
    await wrapper.setData({ visible: false });
    expect(signal.aborted).toBe(true);
    finish(mediaResponse("image/jpeg"));
    await flushPromises();
    expect(share).not.toHaveBeenCalled();
    expect(ctx.notify.error).not.toHaveBeenCalled();
    expect(ctx.lightbox.shareFile).toBeNull();
  });
});
