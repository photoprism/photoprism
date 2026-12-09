import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { shallowMount } from "@vue/test-utils";
import PAlbumHeader from "component/album/header.vue";
import Album from "model/album";
import { albumCoverTone } from "common/album-view";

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
    // The page disables text selection, so the title and description opt back in.
    expect(wrapper.find("h1").classes()).toContain("text-selectable");
    expect(wrapper.find(".album-header-description p").classes()).toContain("text-selectable");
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
    const context = { drawImage: vi.fn(), fillRect: vi.fn(), getImageData: vi.fn().mockReturnValue(white) };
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
    // The header background is filled first, so that translucent covers are sampled as shown.
    expect(context.fillRect).toHaveBeenCalledWith(0, 0, 600, 350);
    expect(context.fillRect.mock.invocationCallOrder[0]).toBeLessThan(context.drawImage.mock.invocationCallOrder[0]);
    expect(context.getImageData).toHaveBeenNthCalledWith(1, 0, 222, 286, 128);
    expect(context.getImageData).toHaveBeenNthCalledWith(2, 0, 0, 600, 72);
    wrapper.vm.measure();
    expect(context.getImageData).toHaveBeenCalledTimes(2);

    Object.defineProperty(copy, "offsetHeight", { value: 140 });
    context.getImageData.mockReturnValueOnce(black).mockReturnValueOnce(white);
    wrapper.vm.measure();
    expect(context.getImageData).toHaveBeenNthCalledWith(3, 0, 222, 286, 128);
    expect(wrapper.emitted("appearance").at(-1)[0]).toMatchObject({
      "--album-cover-ink": "#fff", "--album-cover-shade": "0", "--album-toolbar-shade": "0.54",
    });
  });
  it("leaves a smaller band of the cover above the caption on phones", () => {
    for (const [xs, band] of [[false, 120], [true, 56]]) {
      const component = { ...PAlbumHeader, computed: { ...PAlbumHeader.computed, $vuetify: () => ({ display: { xs } }) } };
      const wrapper = shallowMount(component, { props: { album: new Album({ UID: "as6sg6bxpogaaba8", Title: "Album", Description: "", Thumb: "" }) } });
      wrappers.push(wrapper);
      Object.defineProperty(wrapper.find(".album-header-copy").element, "clientHeight", { value: 60 });
      wrapper.vm.measure();
      expect(wrapper.vm.minimumHeight).toBe(48 + 60 + band);
    }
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
    const context = { drawImage: vi.fn(), fillRect: vi.fn(), getImageData: vi.fn(line) };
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
  it("lets a caption without a description use the contrast for large text", () => {
    const sky = { data: new Uint8ClampedArray([120, 160, 220, 255]) };
    const context = { drawImage: vi.fn(), fillRect: vi.fn(), getImageData: vi.fn().mockReturnValue(sky) };
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(context);
    // shadeOf samples the sky behind a header and returns its caption and toolbar shades.
    const shadeOf = (description) => {
      const wrapper = mountHeader({ UID: "as6sg6bxpogaaba8", Title: "Album", Description: description, Thumb: "" });
      const copy = wrapper.find(".album-header-copy").element;
      Object.defineProperties(wrapper.element, { clientWidth: { value: 600 }, clientHeight: { value: 350 } });
      Object.defineProperties(copy, { offsetLeft: { value: 12 }, offsetTop: { value: 246 }, offsetWidth: { value: 250 }, offsetHeight: { value: 100 } });
      Object.defineProperties(wrapper.find("img").element, { naturalWidth: { value: 1500 }, naturalHeight: { value: 500 }, complete: { value: true } });
      wrapper.vm.onImageLoad();
      return [Number(wrapper.vm.tone["--album-cover-shade"]), Number(wrapper.vm.tone["--album-toolbar-shade"])];
    };
    const [titleOnly, titleOnlyToolbar] = shadeOf("");
    const [withDescription, withDescriptionToolbar] = shadeOf("Description");
    expect(titleOnly).toBeLessThan(withDescription);
    expect(titleOnlyToolbar).toBe(withDescriptionToolbar);
  });
  it("samples the toolbar where its back link and actions are", () => {
    const wrapper = mountHeader();
    vi.spyOn(wrapper.element, "getBoundingClientRect").mockReturnValue({ left: 100 });
    Object.defineProperty(wrapper.element, "clientWidth", { value: 1000 });
    // Without a toolbar, the whole band is sampled.
    expect(wrapper.vm.toolbarFrames()).toEqual([{ left: 0, width: 1000 }]);

    const page = document.createElement("div");
    page.innerHTML = '<div class="p-album-toolbar"><a class="album-back-link"></a><div class="album-toolbar-actions"></div></div>';
    page.appendChild(wrapper.element);
    vi.spyOn(page.querySelector(".album-back-link"), "getBoundingClientRect").mockReturnValue({ left: 104, width: 90 });
    vi.spyOn(page.querySelector(".album-toolbar-actions"), "getBoundingClientRect").mockReturnValue({ left: 948, width: 148 });
    expect(wrapper.vm.toolbarFrames()).toEqual([{ left: 0, width: 106 }, { left: 840, width: 164 }]);
  });
  it("remeasures after a title edit and after toolbar changes", async () => {
    const measure = vi.spyOn(PAlbumHeader.methods, "measure");
    const queueMeasure = vi.spyOn(PAlbumHeader.methods, "queueMeasure");
    const wrapper = mountHeader({ UID: "as6sg6bxpogaaba8", Title: "Trip" });
    const page = document.createElement("div");
    page.innerHTML = '<div class="p-album-toolbar"><div class="album-toolbar-actions"></div></div>';
    page.appendChild(wrapper.element);
    wrapper.vm.observeToolbar();
    measure.mockClear();
    await wrapper.setProps({ album: new Album({ UID: "as6sg6bxpogaaba8", Title: "Summer Trip to the Snowy Alps" }) });
    await wrapper.vm.$nextTick();
    expect(measure).toHaveBeenCalled();

    queueMeasure.mockClear();
    page.querySelector(".album-toolbar-actions").appendChild(document.createElement("button"));
    await new Promise((resolve) => setTimeout(resolve));
    expect(queueMeasure).toHaveBeenCalled();
  });
  it("defers sampling while the description changes its height", () => {
    const context = { drawImage: vi.fn(), fillRect: vi.fn(), getImageData: vi.fn().mockReturnValue({ data: new Uint8ClampedArray([0, 0, 0, 255]) }) };
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(context);
    const wrapper = mountHeader();
    Object.defineProperties(wrapper.element, { clientWidth: { value: 600 }, clientHeight: { value: 350 } });
    Object.defineProperties(wrapper.find(".album-header-copy").element, { offsetLeft: { value: 12 }, offsetTop: { value: 246 }, offsetWidth: { value: 250 }, offsetHeight: { value: 100 } });
    Object.defineProperties(wrapper.find("img").element, { naturalWidth: { value: 1500 }, naturalHeight: { value: 500 }, complete: { value: true } });
    const description = wrapper.find(".album-header-description");
    const height = { propertyName: "height" };
    description.trigger("transitionrun", height);
    expect(wrapper.vm.resizing).toBe(true);
    wrapper.vm.measure();
    expect(context.getImageData).not.toHaveBeenCalled();

    // The fade of the last line ends at the same time, but only the height ends the deferral.
    description.trigger("transitionend", { propertyName: "--album-description-fade" });
    expect(wrapper.vm.resizing).toBe(true);
    description.trigger("transitionend", height);
    expect(wrapper.vm.resizing).toBe(false);
    expect(context.getImageData).toHaveBeenCalled();
    description.trigger("transitionrun", { propertyName: "--album-description-fade" });
    expect(wrapper.vm.resizing).toBe(false);

    // An interrupted transition also ends the deferral.
    description.trigger("transitionrun", height);
    description.trigger("transitioncancel", height);
    expect(wrapper.vm.resizing).toBe(false);

    // The compact toolbar does not show the shade, so it is not resampled.
    context.getImageData.mockClear();
    wrapper.vm.toneLayout = "";
    const page = document.createElement("div");
    page.innerHTML = '<div class="p-album-toolbar"><div class="v-toolbar"></div></div>';
    page.appendChild(wrapper.element);
    wrapper.vm.measure();
    expect(context.getImageData).not.toHaveBeenCalled();
  });
  it("keeps the regular contrast while Show More is shown and resets it without a description", async () => {
    const sky = { data: new Uint8ClampedArray([120, 160, 220, 255]) };
    const context = { drawImage: vi.fn(), fillRect: vi.fn(), getImageData: vi.fn().mockReturnValue(sky) };
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(context);
    const wrapper = mountHeader({ UID: "as6sg6bxpogaaba8", Title: "Album", Description: "", Thumb: "" });
    Object.defineProperties(wrapper.element, { clientWidth: { value: 600 }, clientHeight: { value: 350 } });
    Object.defineProperties(wrapper.find(".album-header-copy").element, { offsetLeft: { value: 12 }, offsetTop: { value: 246 }, offsetWidth: { value: 250 }, offsetHeight: { value: 100 } });
    Object.defineProperties(wrapper.find("img").element, { naturalWidth: { value: 1500 }, naturalHeight: { value: 500 }, complete: { value: true } });
    wrapper.vm.overflowing = true;
    wrapper.vm.updateTone();
    expect(wrapper.vm.tone["--album-cover-shade"]).toBe(albumCoverTone([120, 160, 220, 255])["--album-cover-shade"]);

    // Without a description, measuring clears the stale flag and the title alone uses the contrast for large text.
    wrapper.vm.measure();
    expect(wrapper.vm.overflowing).toBe(false);
    expect(wrapper.vm.tone["--album-cover-shade"]).toBe(albumCoverTone([120, 160, 220, 255], [120, 160, 220, 255], 3)["--album-cover-shade"]);
  });
  it("blurs the requested rectangle of a region sampled with a margin", () => {
    const wrapper = mountHeader();
    // stripe returns a black region that is white where x is between 100 and 124 on the canvas.
    const stripe = (x, y, w, h) => {
      const data = new Uint8ClampedArray(w * h * 4);
      for (let i = 0; i < w * h; i++) {
        const cx = x + (i % w);
        data.set(cx >= 100 && cx < 124 ? [255, 255, 255, 255] : [0, 0, 0, 255], i * 4);
      }
      return { data };
    };
    const context = { getImageData: vi.fn(stripe) };
    const samples = wrapper.vm.blurredRegion({ width: 600, height: 350 }, context, 100, 50, 24, 12);
    expect(context.getImageData).toHaveBeenCalledWith(76, 26, 72, 60);
    expect(Math.max(...samples.filter((_, i) => i % 4 === 0))).toBeGreaterThan(150);
  });
  it("weights the blur by the scrim masks behind the least blurred text", () => {
    const wrapper = mountHeader();
    const styles = new Map([
      ["copy::before", { "--album-scrim-length": "16px", "--album-scrim-fade": "112px" }],
      ["copy", { paddingTop: "12px" }],
      ["bar::before", { "--album-scrim-length": "16px", "--album-scrim-fade": "76px" }],
    ]);
    const copy = wrapper.find(".album-header-copy").element;
    const bar = document.createElement("div");
    vi.spyOn(window, "getComputedStyle").mockImplementation((element, pseudo) => {
      const values = styles.get(`${element === copy ? "copy" : "bar"}${pseudo || ""}`) || {};
      return { ...values, getPropertyValue: (name) => values[name] || "" };
    });
    const [caption, toolbar] = wrapper.vm.scrimWeights(bar);
    // The title starts 28px into the caption fade of 112px, the toolbar content ends 16px into its fade of 76px.
    expect(caption).toBeCloseTo(0.155);
    expect(toolbar).toBeCloseTo(0.1116, 3);
    expect(wrapper.vm.scrimWeights(null)[1]).toBe(1);
  });
  it("samples the part of the full-width caption that its text can occupy", () => {
    const wrapper = mountHeader();
    const copy = wrapper.find(".album-header-copy").element;
    const [title, description] = copy.children;
    vi.spyOn(window, "getComputedStyle").mockReturnValue({ paddingLeft: "28px", paddingRight: "28px" });
    Object.defineProperties(copy, { offsetLeft: { value: 0 }, offsetWidth: { value: 1000 } });
    // An empty layout falls back to the whole caption.
    expect(wrapper.vm.captionFrame()).toEqual({ left: 0, width: 1000 });

    Object.defineProperties(title, { offsetLeft: { value: 28, configurable: true }, offsetWidth: { value: 400, configurable: true } });
    Object.defineProperties(description, { offsetLeft: { value: 28, configurable: true }, offsetWidth: { value: 600, configurable: true } });
    expect(wrapper.vm.captionFrame()).toEqual({ left: 0, width: 656 });

    // Right-to-left text starts at the far end of the caption.
    Object.defineProperties(title, { offsetLeft: { value: 572 } });
    Object.defineProperties(description, { offsetLeft: { value: 372 } });
    expect(wrapper.vm.captionFrame()).toEqual({ left: 344, width: 656 });

    // Rendered text narrower than its block element limits the frame to the text.
    vi.spyOn(copy, "getBoundingClientRect").mockReturnValue({ left: 100 });
    vi.spyOn(document, "createRange").mockReturnValue({ selectNodeContents() {}, getBoundingClientRect: () => ({ left: 128, width: 200 }) });
    expect(wrapper.vm.captionFrame()).toEqual({ left: 0, width: 256 });
  });
  it("keeps a cross-origin cover visible when canvas sampling is blocked", () => {
    const context = { drawImage: vi.fn(), fillRect: vi.fn(), getImageData: vi.fn(() => { throw new DOMException("Canvas is tainted", "SecurityError"); }) };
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
    expect(description.element.style.height).toBe("80px");
    expect(wrapper.find(".album-header-copy").element.style.getPropertyValue("--album-description-line")).toBe("20px");
    expect(description.classes()).toContain("album-header-description--faded");
    await wrapper.find(".album-header-more").trigger("click");
    await wrapper.vm.$nextTick();
    expect(description.element.style.height).toBe("120px");
    expect(description.classes()).not.toContain("album-header-description--faded");
    await wrapper.find(".album-header-more").trigger("click");
    await wrapper.vm.$nextTick();
    expect(description.element.style.height).toBe("80px");
    expect(description.classes()).toContain("album-header-description--faded");
  });
  it("animates the description only while Show More or Show Less toggles it", async () => {
    const wrapper = mountHeader();
    const description = wrapper.find(".album-header-description");
    vi.spyOn(window, "getComputedStyle").mockReturnValue({ lineHeight: "20px" });
    Object.defineProperty(description.find("p").element, "scrollHeight", { value: 120 });
    wrapper.vm.measure();
    await wrapper.vm.$nextTick();
    expect(description.element.style.height).toBe("80px");
    expect(description.element.style.maxHeight).toBe("none");
    expect(description.classes()).not.toContain("album-header-description--animated");
    await wrapper.find(".album-header-more").trigger("click");
    expect(description.classes()).toContain("album-header-description--animated");
    description.trigger("transitionend", { propertyName: "--album-description-fade" });
    await wrapper.vm.$nextTick();
    expect(description.classes()).toContain("album-header-description--animated");
    description.trigger("transitionend", { propertyName: "height" });
    await wrapper.vm.$nextTick();
    expect(description.classes()).not.toContain("album-header-description--animated");
  });
  it("passes the Show More width to the fade behind it", async () => {
    const wrapper = mountHeader();
    vi.spyOn(window, "getComputedStyle").mockReturnValue({ lineHeight: "20px" });
    Object.defineProperty(wrapper.find(".album-header-description p").element, "scrollHeight", { value: 120 });
    wrapper.vm.measure();
    await wrapper.vm.$nextTick();
    Object.defineProperty(wrapper.find(".album-header-more").element, "offsetWidth", { value: 96 });
    wrapper.vm.measure();
    await wrapper.vm.$nextTick();
    await wrapper.vm.$nextTick();
    expect(wrapper.find(".album-header-copy").element.style.getPropertyValue("--album-description-more")).toBe("96px");
  });
  it("shows a four-line description in full without fading it", async () => {
    const wrapper = mountHeader();
    const description = wrapper.find(".album-header-description");
    vi.spyOn(window, "getComputedStyle").mockReturnValue({ lineHeight: "20px" });
    Object.defineProperty(description.find("p").element, "scrollHeight", { value: 80 });
    wrapper.vm.measure();
    await wrapper.vm.$nextTick();
    expect(wrapper.vm.overflowing).toBe(false);
    expect(description.element.style.height).toBe("80px");
    expect(description.classes()).not.toContain("album-header-description--faded");
    expect(wrapper.find(".album-header-more").exists()).toBe(false);
  });
});
