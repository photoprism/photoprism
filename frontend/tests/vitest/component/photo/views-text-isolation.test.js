import { describe, it, expect, beforeEach } from "vitest";
import PPhotoViewCards from "component/photo/view/cards.vue";
import PPhotoViewList from "component/photo/view/list.vue";
import * as contexts from "options/contexts";
import { createPhotoStub as createViewPhoto, createViewConfig, mountPhotoView, stubIntersectionObserver } from "../../helpers/photo-views";
import "../../fixtures";

// createPhotoStub returns a photo with right-to-left title, caption and file name.
function createPhotoStub(reason = "", overrides = {}) {
  return createViewPhoto({
    Title: "صورة من العائلة",
    Caption: "شاطئ البحر",
    getOriginalName: () => "صورة.dng",
    getHiddenReason: () => reason,
    ...overrides,
  });
}

// mountCards mounts the cards view with one photo.
function mountCards(context, showTitles = true, photo = createPhotoStub()) {
  return mountPhotoView(PPhotoViewCards, { context, photo, config: createViewConfig({ showTitles }) });
}

// mountList mounts the list view with one photo.
function mountList(context, showTitles = true, photo = createPhotoStub()) {
  return mountPhotoView(PPhotoViewList, { context, photo, config: createViewConfig({ showTitles }) });
}

describe("component/photo/view text isolation", () => {
  beforeEach(() => {
    stubIntersectionObserver();
  });

  it("isolates titles, captions and file names in cards view", async () => {
    const wrapper = mountCards(contexts.Photos);
    const title = wrapper.find(".result:not(.placeholder) .meta-title bdi");
    expect(title.text()).toBe("صورة من العائلة");
    expect(wrapper.find(".result:not(.placeholder) .meta-title").attributes("dir")).toBeUndefined();
    expect(wrapper.find(".result:not(.placeholder) .meta-caption bdi").text()).toBe("شاطئ البحر");
    expect(wrapper.find(".meta-filename bdi").text()).toBe("صورة.dng");
    expect(wrapper.find(".meta-filename bdi").attributes("dir")).toBe("ltr");
    expect(wrapper.find(".result:not(.placeholder) .meta-title bdi").attributes("dir")).toBe("auto");

    await wrapper.setData({ firstVisibleElementIndex: 1, lastVisibleElementIndex: 1 });
    expect(wrapper.find(".placeholder .meta-title bdi").text()).toBe("صورة من العائلة");
    expect(wrapper.find(".placeholder .meta-caption bdi").text()).toBe("شاطئ البحر");
  });

  it("isolates the title in list view", () => {
    const wrapper = mountList(contexts.Photos);
    expect(wrapper.find(".text-truncate bdi").text()).toBe("صورة من العائلة");
  });

  it("balances isolates in titles and captions", () => {
    const photo = createPhotoStub("", { Title: "رحلة\u2069\u200F 2026", Caption: "a\u2029b\u2067c" });
    const cards = mountCards(contexts.Photos, true, photo);
    expect(cards.find(".result:not(.placeholder) .meta-title bdi").text()).toBe("رحلة\u200F 2026");
    expect(cards.find(".result:not(.placeholder) .meta-caption bdi").text()).toBe("a b\u2067c\u2069");
    expect(mountList(contexts.Photos, true, photo).find(".text-truncate bdi").text()).toBe("رحلة\u200F 2026");
  });

  it("shows file names left to right when titles are hidden", () => {
    const cards = mountCards(contexts.Photos, false);
    expect(cards.find(".result:not(.placeholder) .meta-title bdi").attributes("dir")).toBe("ltr");
    expect(cards.find(".result:not(.placeholder) .meta-title bdi").text()).toBe("صورة.dng");

    const list = mountList(contexts.Photos, false);
    expect(list.find(".text-truncate bdi").attributes("dir")).toBe("ltr");
    expect(mountList(contexts.Photos).find(".text-truncate bdi").attributes("dir")).toBe("auto");
  });

  it("uses the displayed name as hover text in cards view", () => {
    const hidden = mountCards(contexts.Photos, false);
    expect(hidden.find(".result:not(.placeholder) .preview").attributes("title")).toBe("صورة.dng");
    expect(hidden.find(".result:not(.placeholder) .meta-title").attributes("title")).toBe("صورة.dng");

    const shown = mountCards(contexts.Photos, true);
    expect(shown.find(".result:not(.placeholder) .preview").attributes("title")).toBe("صورة من العائلة");
    expect(shown.find(".result:not(.placeholder) .meta-title").attributes("title")).toBe("صورة من العائلة");

    const untitled = mountCards(contexts.Photos, true, createPhotoStub("", { Title: "" }));
    expect(untitled.find(".result:not(.placeholder) .preview").attributes("title")).toBe("صورة.dng");
  });
});
