import { describe, it, expect, vi, beforeEach } from "vitest";
import PPhotoViewCards from "component/photo/view/cards.vue";
import * as contexts from "options/contexts";
import { createPhotoStub, createViewConfig, mountPhotoView, stubIntersectionObserver } from "../../helpers/photo-views";
import "../../fixtures";

function mountReviewCards(features = {}) {
  return mountPhotoView(PPhotoViewCards, {
    context: contexts.Review,
    photo: createPhotoStub({ Quality: 1, archive: vi.fn(), approve: vi.fn() }),
    config: createViewConfig({ features }),
  });
}

describe("component/photo/view feature switches", () => {
  beforeEach(() => {
    stubIntersectionObserver();
  });

  describe("review card", () => {
    it("shows archive and approve while archive is enabled", () => {
      const wrapper = mountReviewCards();
      expect(wrapper.find(".review .action-archive").exists()).toBe(true);
      expect(wrapper.find(".review .action-approve").exists()).toBe(true);
    });

    it("hides archive but keeps approve while archive is disabled", () => {
      const wrapper = mountReviewCards({ archive: false });
      expect(wrapper.find(".review .action-archive").exists()).toBe(false);
      expect(wrapper.find(".review .action-approve").exists()).toBe(true);
      expect(wrapper.find(".review").element.children.length).toBe(1);
    });
  });
});
