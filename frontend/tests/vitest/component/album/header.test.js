import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { shallowMount } from "@vue/test-utils";
import PAlbumHeader from "component/album/header.vue";
import Album from "model/album";

let wrappers;

beforeEach(() => {
  wrappers = [];
  vi.stubGlobal("IntersectionObserver", class {
    observe() {}
    disconnect() {}
  });
});
afterEach(() => {
  wrappers.forEach((wrapper) => wrapper.unmount());
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

// mountHeader creates an isolated header with a supplied album model.
function mountHeader(album = { UID: "as6sg6bxpogaaba8", Title: "Album", Description: "Description", Thumb: "" }) {
  const wrapper = shallowMount(PAlbumHeader, { props: { album: new Album(album) } });
  wrappers.push(wrapper);
  return wrapper;
}

describe("album cover header", () => {
  it("renders metadata and requests the album model's fallback thumbnail", () => {
    const wrapper = mountHeader();
    const album = wrapper.props("album");
    expect(wrapper.find("h1").text()).toBe("Album");
    expect(wrapper.text()).toContain("Description");
    expect(wrapper.find("img").attributes("src")).toBe(album.thumbnailUrl("cover"));
    expect(wrapper.find("img").attributes("src")).toContain(`/albums/${album.UID}/t/`);
  });
  it("refreshes a fallback cover on revision and follows a new stored hash", async () => {
    const wrapper = mountHeader();
    const fallback = wrapper.find("img").attributes("src");
    await wrapper.setProps({ revision: 1 });
    expect(wrapper.find("img").attributes("src")).toBe(`${fallback}?v=1`);

    const album = new Album({ UID: wrapper.props("album").UID, Thumb: "b".repeat(40) });
    await wrapper.setProps({ album, revision: 2 });
    expect(wrapper.find("img").attributes("src")).toBe(album.thumbnailUrl("cover"));
    expect(wrapper.find("img").attributes("src")).toContain(`/t/${album.Thumb}/`);
    await wrapper.setProps({ revision: 3 });
    expect(wrapper.find("img").attributes("src")).toBe(album.thumbnailUrl("cover"));
  });
  it("samples the centered crop and resamples after the caption expands", () => {
    const white = { data: new Uint8ClampedArray([255, 255, 255, 255]) };
    const black = { data: new Uint8ClampedArray([0, 0, 0, 255]) };
    const context = { drawImage: vi.fn(), getImageData: vi.fn().mockReturnValue(white) };
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(context);
    const wrapper = mountHeader();
    const image = wrapper.find("img").element;
    const copy = wrapper.find(".album-header-copy").element;
    Object.defineProperties(wrapper.element, { clientWidth: { value: 600 }, clientHeight: { value: 350 } });
    Object.defineProperties(copy, { offsetLeft: { value: 12 }, offsetTop: { value: 246 }, offsetWidth: { value: 250 }, offsetHeight: { value: 100, configurable: true } });
    Object.defineProperties(image, { naturalWidth: { value: 1600 }, naturalHeight: { value: 1200 }, complete: { value: true } });
    wrapper.vm.onImageLoad();
    expect(wrapper.vm.tone["--album-cover-ink"]).toBe("#fff");
    expect(wrapper.vm.tone["--album-cover-shade"]).toBe("0.54");
    expect(context.drawImage).toHaveBeenCalledWith(image, 0, -50, 600, 450);
    expect(context.getImageData).toHaveBeenNthCalledWith(1, 12, 246, 250, 100);
    expect(context.getImageData).toHaveBeenNthCalledWith(2, 0, 0, 600, 48);
    wrapper.vm.measure();
    expect(context.getImageData).toHaveBeenCalledTimes(2);

    Object.defineProperty(copy, "offsetHeight", { value: 140 });
    context.getImageData.mockReturnValueOnce(black).mockReturnValueOnce(white);
    wrapper.vm.measure();
    expect(context.getImageData).toHaveBeenNthCalledWith(3, 12, 246, 250, 140);
    expect(wrapper.emitted("appearance").at(-1)[0]).toMatchObject({
      "--album-cover-ink": "#fff", "--album-cover-shade": "0", "--album-toolbar-shade": "0.54",
    });
  });
  it("derives the shade from the blurred backdrop rather than single bright pixels", () => {
    // line returns a black region with a two-pixel white column, as getImageData would.
    const line = (x, y, w, h) => {
      const data = new Uint8ClampedArray(w * h * 4);
      for (let i = 0; i < w * h; i++) {
        const white = i % w === 20 || i % w === 21;
        data.set(white ? [255, 255, 255, 255] : [0, 0, 0, 255], i * 4);
      }
      return { data };
    };
    const context = { drawImage: vi.fn(), getImageData: vi.fn(line) };
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(context);
    const wrapper = mountHeader();
    const image = wrapper.find("img").element;
    const copy = wrapper.find(".album-header-copy").element;
    Object.defineProperties(wrapper.element, { clientWidth: { value: 600 }, clientHeight: { value: 350 } });
    Object.defineProperties(copy, { offsetLeft: { value: 12 }, offsetTop: { value: 246 }, offsetWidth: { value: 250 }, offsetHeight: { value: 100 } });
    Object.defineProperties(image, { naturalWidth: { value: 1500 }, naturalHeight: { value: 500 }, complete: { value: true } });
    wrapper.vm.onImageLoad();
    expect(Number(wrapper.vm.tone["--album-cover-shade"])).toBeLessThan(0.54);
    expect(Number(wrapper.vm.tone["--album-toolbar-shade"])).toBeLessThan(0.54);
  });
  it("keeps a cross-origin cover visible when canvas sampling is blocked", () => {
    const context = { drawImage: vi.fn(), getImageData: vi.fn(() => { throw new DOMException("Canvas is tainted", "SecurityError"); }) };
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(context);
    const wrapper = mountHeader();
    const image = wrapper.find("img");
    Object.defineProperties(wrapper.element, { clientWidth: { value: 600 }, clientHeight: { value: 350 } });
    Object.defineProperties(wrapper.find(".album-header-copy").element, { offsetWidth: { value: 250 }, offsetHeight: { value: 100 } });
    Object.defineProperties(image.element, { naturalWidth: { value: 1600 }, naturalHeight: { value: 1200 }, complete: { value: true } });
    wrapper.vm.onImageLoad();
    expect(context.getImageData).toHaveBeenCalled();
    expect(image.attributes("crossorigin")).toBeUndefined();
    expect(wrapper.find("img").exists()).toBe(true);
    expect(wrapper.emitted("appearance").at(-1)[0]).toMatchObject({
      "--album-cover-ink": "#fff", "--album-cover-shade": "0.54", "--album-toolbar-shade": "0.54",
    });
  });
  it("expands a truncated description and keeps a readable missing-cover state", async () => {
    const wrapper = mountHeader();
    expect(wrapper.classes()).not.toContain("album-header--placeholder");
    await wrapper.find("img").trigger("error");
    expect(wrapper.classes()).toContain("album-header--placeholder");
    expect(wrapper.find("img").exists()).toBe(false);
    await wrapper.setProps({ revision: 1 });
    expect(wrapper.find("img").exists()).toBe(true);

    const description = wrapper.find(".album-header-description");
    const text = description.find("p").element;
    vi.spyOn(window, "getComputedStyle").mockReturnValue({ lineHeight: "20px" });
    Object.defineProperty(text, "scrollHeight", { value: 120 });
    wrapper.vm.measure();
    await wrapper.vm.$nextTick();
    expect(description.element.style.height).toBe("40px");
    await wrapper.find(".album-header-more").trigger("click");
    await wrapper.vm.$nextTick();
    expect(description.element.style.height).toBe("120px");
    await wrapper.find(".album-header-more").trigger("click");
    await wrapper.vm.$nextTick();
    expect(description.element.style.height).toBe("40px");
  });
});
