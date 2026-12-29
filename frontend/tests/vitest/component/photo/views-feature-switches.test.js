import { describe, it, expect, vi, beforeEach } from "vitest";
import PPhotoViewCards from "component/photo/view/cards.vue";
import PPhotoViewMosaic from "component/photo/view/mosaic.vue";
import PPhotoViewList from "component/photo/view/list.vue";
import * as contexts from "options/contexts";
import { createPhotoStub, createViewConfig, mountPhotoView, stubIntersectionObserver } from "../../helpers/photo-views";
import "../../fixtures";

function mountReviewCards(features = {}, quality = 1) {
  return mountPhotoView(PPhotoViewCards, {
    context: contexts.Review,
    photo: createPhotoStub({ Quality: quality, archive: vi.fn(), approve: vi.fn() }),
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

    it("shows no review actions without permission to update pictures", () => {
      const config = createViewConfig({ features: { archive: false } });
      config.allow = vi.fn((resource, perm) => perm !== "update");
      const wrapper = mountPhotoView(PPhotoViewCards, { context: contexts.Review, photo: createPhotoStub({ Quality: 1 }), config });
      expect(wrapper.find(".review").exists()).toBe(false);
      expect(config.allow).toHaveBeenCalledWith("photos", "update");
    });

    it.each([-1, 3])("shows no review actions for quality %s", (quality) => {
      const wrapper = mountReviewCards({}, quality);
      expect(wrapper.find(".review").exists()).toBe(false);
    });
  });

  describe("list columns", () => {
    it.each([true, false])("match the header while favorites are %s", (favorites) => {
      const wrapper = mountPhotoView(PPhotoViewList, { context: contexts.Photos, config: createViewConfig({ features: { favorites } }) });
      expect(wrapper.findAll("thead th").length).toBe(wrapper.findAll("tbody tr:first-child td").length);
    });
  });

  describe("favorite star", () => {
    const views = [
      ["cards", PPhotoViewCards],
      ["mosaic", PPhotoViewMosaic],
      ["list", PPhotoViewList],
    ];

    it.each(views)("is shown in the %s view while favorites are enabled", (_name, view) => {
      const wrapper = mountPhotoView(view, { context: contexts.Photos });
      expect(wrapper.find(".input-favorite").exists()).toBe(true);
    });

    it.each(views)("is hidden in the %s view while favorites are disabled", (_name, view) => {
      const wrapper = mountPhotoView(view, { context: contexts.Photos, config: createViewConfig({ features: { favorites: false } }) });
      expect(wrapper.find(".input-favorite").exists()).toBe(false);
      expect(wrapper.find(".input-select").exists() || wrapper.find(".col-select").exists()).toBe(true);
    });
  });
});
