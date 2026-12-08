import { describe, it, expect, beforeEach } from "vitest";
import PPhotoViewCards from "component/photo/view/cards.vue";
import PPhotoViewList from "component/photo/view/list.vue";
import * as contexts from "options/contexts";
import { createPhotoStub, mountPhotoView, stubIntersectionObserver } from "../../helpers/photo-views";
import "../../fixtures";

// mountCards mounts the cards view with a photo that has a hidden reason.
function mountCards(context) {
  return mountPhotoView(PPhotoViewCards, { context, photo: createPhotoStub({ getHiddenReason: () => "unsupported raw format" }) });
}

// mountList mounts the list view with a photo that has a hidden reason.
function mountList(context) {
  return mountPhotoView(PPhotoViewList, { context, photo: createPhotoStub({ getHiddenReason: () => "unsupported raw format" }) });
}

describe("component/photo/view hidden errors", () => {
  beforeEach(() => {
    stubIntersectionObserver();
  });

  it("renders hidden reason in cards view for hidden context", () => {
    const wrapper = mountCards(contexts.Hidden);
    expect(wrapper.find(".meta-error").exists()).toBe(true);
    expect(wrapper.html()).toContain("unsupported raw format");
  });

  it("does not render hidden reason in cards view outside hidden context", () => {
    const wrapper = mountCards(contexts.Photos);
    expect(wrapper.find(".meta-error").exists()).toBe(false);
  });

  it("renders hidden reason in list view for hidden context", () => {
    const wrapper = mountList(contexts.Hidden);
    expect(wrapper.find(".meta-error").exists()).toBe(true);
    expect(wrapper.html()).toContain("unsupported raw format");
  });

  it("does not render hidden reason in list view outside hidden context", () => {
    const wrapper = mountList(contexts.Photos);
    expect(wrapper.find(".meta-error").exists()).toBe(false);
  });
});
