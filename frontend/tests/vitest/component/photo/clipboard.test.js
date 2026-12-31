import { describe, it, expect, vi } from "vitest";
import { flushPromises, shallowMount } from "@vue/test-utils";
import { AxiosError } from "axios";
import PPhotoClipboard from "component/photo/clipboard.vue";
import Photo from "model/photo";
import Rest from "model/rest";
import $notify from "common/notify";
import $api, { requestErrorDetails } from "common/api";

const baseFeatures = {
  edit: true,
  batchEdit: true,
  private: true,
  archive: true,
  delete: true,
  download: true,
  share: true,
  albums: true,
};

function mountClipboard({ featureOverrides = {}, allowAccessAll = true, allowDelete = true, allowManage = true, props = {} } = {}) {
  const publish = vi.fn();
  const clipboard = {
    selection: ["pt5y3865st5p3k5l", "pt5y3863oyip9a2d"],
    clear: vi.fn(),
  };

  const features = { ...baseFeatures, ...featureOverrides };

  const allowMock = vi.fn((resource, action) => {
    if (resource === "photos" && action === "access_all") {
      return allowAccessAll;
    }
    if (resource === "photos" && action === "delete") {
      return allowDelete;
    }
    if (resource === "photos" && action === "manage") {
      return allowManage;
    }
    return true;
  });

  const wrapper = shallowMount(PPhotoClipboard, {
    props,
    global: {
      mocks: {
        $config: {
          getSettings: () => ({ features }),
          allow: allowMock,
          allowFaceReview: () => !!features.people,
          feature: vi.fn().mockReturnValue(true),
          values: {},
          apiUri: "/api/v1",
          downloadToken: "2lbh9x09",
        },
        $clipboard: clipboard,
        $router: { push: vi.fn() },
        $notify: {
          success: vi.fn(),
          error: vi.fn(),
        },
        $event: {
          PubSub: { publish },
        },
        $gettext: (msg) => msg,
        $pgettext: (_ctx, msg) => msg,
        $isRtl: false,
      },
      stubs: {
        "v-speed-dial": { template: "<div><slot></slot></div>" },
        "v-btn": { template: "<button><slot></slot></button>" },
        "v-icon": { template: "<i></i>" },
        "p-photo-archive-dialog": true,
        "p-confirm-dialog": true,
        "p-photo-album-dialog": true,
        "p-service-upload": true,
      },
    },
  });

  return { wrapper, publish, clipboard };
}

describe("component/photo/clipboard", () => {
  it("opens face review only for an allowed selection without putting its photo IDs in the URL", async () => {
    const { wrapper } = mountClipboard({ featureOverrides: { people: true } });
    await wrapper.get(".action-review-faces").trigger("click");
    expect(wrapper.vm.$router.push).toHaveBeenCalledWith({ name: "people_review", query: { selection: "1" } });
    wrapper.vm.selection = [];
    wrapper.vm.reviewFaces();
    expect(wrapper.vm.$router.push).toHaveBeenCalledOnce();
    const denied = mountClipboard().wrapper;
    expect(denied.find(".action-review-faces").exists()).toBe(false);
    denied.vm.reviewFaces();
    expect(denied.vm.$router.push).not.toHaveBeenCalled();
  });

  it("publishes dialog.batchedit when the feature flag is enabled and multiple photos are selected", () => {
    const { wrapper, publish, clipboard } = mountClipboard();

    wrapper.vm.edit();

    expect(publish).toHaveBeenCalledWith("dialog.batchedit", {
      selection: clipboard.selection,
      album: wrapper.vm.album,
      index: 0,
    });
  });

  it("falls back to dialog.edit when the batchEdit flag is disabled", () => {
    const { wrapper, publish, clipboard } = mountClipboard({ featureOverrides: { batchEdit: false } });

    wrapper.vm.edit();

    expect(publish).toHaveBeenCalledWith("dialog.edit", {
      selection: clipboard.selection,
      album: wrapper.vm.album,
      index: 0,
    });
  });

  it("does not allow batch edit when access_all permission is missing", () => {
    const { wrapper, publish, clipboard } = mountClipboard({ allowAccessAll: false });

    wrapper.vm.edit();

    expect(publish).toHaveBeenCalledWith("dialog.edit", {
      selection: clipboard.selection,
      album: wrapper.vm.album,
      index: 0,
    });
  });

  describe("download() prompt", () => {
    const warnMessage = "No files available for download";

    it("shows the Downloading prompt when the single photo download starts", async () => {
      const { wrapper } = mountClipboard();
      const found = new Photo({ UID: "pt5y3865st5p3k5l" });
      const findSpy = vi.spyOn(Rest.prototype, "find").mockResolvedValue(found);
      const dlSpy = vi.spyOn(found, "downloadAll").mockReturnValue({ downloaded: 1, skipped: 0 });
      const successSpy = vi.spyOn($notify, "success").mockImplementation(() => {});
      const warnSpy = vi.spyOn($notify, "warn").mockImplementation(() => {});
      wrapper.vm.selection = ["pt5y3865st5p3k5l"];

      wrapper.vm.download();
      await flushPromises();

      expect(findSpy).toHaveBeenCalledWith("pt5y3865st5p3k5l");
      expect(dlSpy).toHaveBeenCalledTimes(1);
      expect(successSpy).toHaveBeenCalledTimes(1);
      expect(successSpy).toHaveBeenCalledWith("Downloading…");
      expect(warnSpy).not.toHaveBeenCalled();
      expect(wrapper.vm.busy).toBe(false);
      findSpy.mockRestore();
      successSpy.mockRestore();
      warnSpy.mockRestore();
    });

    it("warns instead when every file was excluded and no download started", async () => {
      const { wrapper } = mountClipboard();
      const found = new Photo({ UID: "pt5y3865st5p3k5l" });
      const findSpy = vi.spyOn(Rest.prototype, "find").mockResolvedValue(found);
      const dlSpy = vi.spyOn(found, "downloadAll").mockReturnValue({ downloaded: 0, skipped: 1 });
      const successSpy = vi.spyOn($notify, "success").mockImplementation(() => {});
      const warnSpy = vi.spyOn($notify, "warn").mockImplementation(() => {});
      wrapper.vm.selection = ["pt5y3865st5p3k5l"];

      wrapper.vm.download();
      await flushPromises();

      expect(dlSpy).toHaveBeenCalledTimes(1);
      expect(successSpy).not.toHaveBeenCalled();
      expect(warnSpy).toHaveBeenCalledTimes(1);
      expect(warnSpy).toHaveBeenCalledWith(warnMessage);
      expect(wrapper.vm.busy).toBe(false);
      findSpy.mockRestore();
      successSpy.mockRestore();
      warnSpy.mockRestore();
    });

    it("warns when the single photo has no files to download at all", async () => {
      const { wrapper } = mountClipboard();
      const found = new Photo({ UID: "pt5y3865st5p3k5l" });
      const findSpy = vi.spyOn(Rest.prototype, "find").mockResolvedValue(found);
      const dlSpy = vi.spyOn(found, "downloadAll").mockReturnValue({ downloaded: 0, skipped: 0 });
      const successSpy = vi.spyOn($notify, "success").mockImplementation(() => {});
      const warnSpy = vi.spyOn($notify, "warn").mockImplementation(() => {});
      wrapper.vm.selection = ["pt5y3865st5p3k5l"];

      wrapper.vm.download();
      await flushPromises();

      expect(dlSpy).toHaveBeenCalledTimes(1);
      expect(successSpy).not.toHaveBeenCalled();
      expect(warnSpy).toHaveBeenCalledTimes(1);
      expect(warnSpy).toHaveBeenCalledWith(warnMessage);
      expect(wrapper.vm.busy).toBe(false);
      findSpy.mockRestore();
      successSpy.mockRestore();
      warnSpy.mockRestore();
    });

    it("logs the error and warns when the single photo download throws", async () => {
      const { wrapper } = mountClipboard();
      const found = new Photo({ UID: "pt5y3865st5p3k5l" });
      const err = new Error("unexpected file data");
      const findSpy = vi.spyOn(Rest.prototype, "find").mockResolvedValue(found);
      vi.spyOn(found, "downloadAll").mockImplementation(() => {
        throw err;
      });
      const logSpy = vi.spyOn(console, "warn").mockImplementation(() => {});
      const successSpy = vi.spyOn($notify, "success").mockImplementation(() => {});
      const warnSpy = vi.spyOn($notify, "warn").mockImplementation(() => {});
      wrapper.vm.selection = ["pt5y3865st5p3k5l"];

      wrapper.vm.download();
      await flushPromises();

      expect(logSpy).toHaveBeenCalledWith("download failed", err);
      expect(successSpy).not.toHaveBeenCalled();
      expect(warnSpy).toHaveBeenCalledTimes(1);
      expect(warnSpy).toHaveBeenCalledWith(warnMessage);
      expect(wrapper.vm.busy).toBe(false);
      findSpy.mockRestore();
      logSpy.mockRestore();
      successSpy.mockRestore();
      warnSpy.mockRestore();
    });

    it("leaves failed single photo requests to the API client notification", async () => {
      const { wrapper } = mountClipboard();
      const err = new AxiosError("Request failed with status code 404", AxiosError.ERR_BAD_REQUEST, { method: "get", url: "photos/pt5y3865st5p3k5l" });
      const findSpy = vi.spyOn(Rest.prototype, "find").mockRejectedValue(err);
      const logSpy = vi.spyOn(console, "warn").mockImplementation(() => {});
      const successSpy = vi.spyOn($notify, "success").mockImplementation(() => {});
      const warnSpy = vi.spyOn($notify, "warn").mockImplementation(() => {});
      wrapper.vm.selection = ["pt5y3865st5p3k5l"];

      wrapper.vm.download();
      await flushPromises();

      expect(logSpy).toHaveBeenCalledWith("download failed", "api: GET photos/pt5y3865st5p3k5l › Request failed with status code 404");
      expect(requestErrorDetails(err)).not.toBe(err);
      expect(successSpy).not.toHaveBeenCalled();
      expect(warnSpy).not.toHaveBeenCalled();
      expect(wrapper.vm.busy).toBe(false);
      findSpy.mockRestore();
      logSpy.mockRestore();
      successSpy.mockRestore();
      warnSpy.mockRestore();
    });

    it("always shows the Downloading prompt for multi-photo zip downloads", async () => {
      const { wrapper, clipboard } = mountClipboard();
      const postSpy = vi.spyOn($api, "post").mockResolvedValue({ data: { filename: "photos-123.zip" } });
      const successSpy = vi.spyOn($notify, "success").mockImplementation(() => {});
      const warnSpy = vi.spyOn($notify, "warn").mockImplementation(() => {});
      const hrefs = [];
      vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function () {
        hrefs.push(this.getAttribute("href"));
      });

      wrapper.vm.download();

      expect(successSpy).toHaveBeenCalledTimes(1);
      expect(successSpy).toHaveBeenCalledWith("Downloading…");
      expect(wrapper.vm.busy).toBe(true);

      await flushPromises();

      expect(postSpy).toHaveBeenCalledWith("zip", { photos: clipboard.selection });
      expect(hrefs).toEqual(["/api/v1/zip/photos-123.zip?t=2lbh9x09"]);
      expect(successSpy).toHaveBeenCalledTimes(1);
      expect(warnSpy).not.toHaveBeenCalled();
      expect(wrapper.vm.busy).toBe(false);
      postSpy.mockRestore();
      successSpy.mockRestore();
      warnSpy.mockRestore();
    });
  });

  describe("approve action", () => {
    const approveButton = (wrapper) => wrapper.find(".action-approve");

    it("is shown in the review", () => {
      const { wrapper } = mountClipboard({ props: { context: "review" } });
      expect(approveButton(wrapper).exists()).toBe(true);
    });

    it("is shown in the review while albums are disabled", () => {
      const { wrapper } = mountClipboard({ props: { context: "review" }, featureOverrides: { albums: false } });
      expect(approveButton(wrapper).exists()).toBe(true);
    });

    it("is not shown without permission to manage pictures", () => {
      const { wrapper } = mountClipboard({ props: { context: "review" }, allowManage: false });
      expect(approveButton(wrapper).exists()).toBe(false);
    });

    it("is not shown outside the review", () => {
      const { wrapper } = mountClipboard({ props: { context: "photos" } });
      expect(approveButton(wrapper).exists()).toBe(false);
    });

    it("approves the selection while albums are disabled", async () => {
      const postSpy = vi.spyOn($api, "post").mockResolvedValue({ data: {} });
      const { wrapper } = mountClipboard({ props: { context: "review" }, featureOverrides: { albums: false } });

      wrapper.vm.batchApprove();
      await flushPromises();

      expect(postSpy).toHaveBeenCalledWith("batch/photos/approve", { photos: ["pt5y3865st5p3k5l", "pt5y3863oyip9a2d"] });
      postSpy.mockRestore();
    });
  });

  describe("album actions", () => {
    it("are not shown while albums are disabled", () => {
      const { wrapper } = mountClipboard({ props: { context: "review" }, featureOverrides: { albums: false } });
      expect(wrapper.find(".action-album").exists()).toBe(false);
    });

    it("do not add pictures to an album while albums are disabled", () => {
      const postSpy = vi.spyOn($api, "post").mockResolvedValue({ data: {} });
      const { wrapper } = mountClipboard({ featureOverrides: { albums: false } });

      wrapper.vm.addToAlbum("as6sg6bxpogaaba8");

      expect(postSpy).not.toHaveBeenCalled();
      postSpy.mockRestore();
    });
  });

  describe("delete action", () => {
    const deleteButton = (wrapper) => wrapper.find(".action-delete");

    it("is shown in the archive", () => {
      const { wrapper } = mountClipboard({ props: { context: "archive" } });
      expect(deleteButton(wrapper).exists()).toBe(true);
    });

    it("is shown for hidden pictures while archiving is disabled", () => {
      const { wrapper } = mountClipboard({ props: { context: "hidden" }, featureOverrides: { archive: false } });
      expect(deleteButton(wrapper).exists()).toBe(true);
    });

    it("is not shown for hidden pictures while archiving is enabled", () => {
      const { wrapper } = mountClipboard({ props: { context: "hidden" } });
      expect(deleteButton(wrapper).exists()).toBe(false);
    });

    it("is not shown for hidden pictures when deleting is disabled", () => {
      const { wrapper } = mountClipboard({ props: { context: "hidden" }, featureOverrides: { archive: false, delete: false } });
      expect(deleteButton(wrapper).exists()).toBe(false);
    });

    it("is not shown for hidden pictures without permission to delete", () => {
      const { wrapper } = mountClipboard({ props: { context: "hidden" }, featureOverrides: { archive: false }, allowDelete: false });
      expect(deleteButton(wrapper).exists()).toBe(false);
    });

    it("is not shown for hidden pictures in an album", () => {
      const { wrapper } = mountClipboard({ props: { context: "hidden", album: { UID: "as6sg6bxpogaaba7", Type: "album" } }, featureOverrides: { archive: false } });
      expect(deleteButton(wrapper).exists()).toBe(false);
    });

    it("is not shown in other views while archiving is disabled", () => {
      const { wrapper } = mountClipboard({ props: { context: "photos" }, featureOverrides: { archive: false } });
      expect(deleteButton(wrapper).exists()).toBe(false);
    });

    it("sends the hidden selection to batch delete", async () => {
      const { wrapper, clipboard } = mountClipboard({ props: { context: "hidden" }, featureOverrides: { archive: false } });
      const post = vi.spyOn($api, "post").mockResolvedValue({ data: {} });

      wrapper.vm.deletePhotos();
      expect(wrapper.vm.dialog.delete).toBe(true);
      wrapper.vm.batchDelete();
      await flushPromises();

      expect(post).toHaveBeenCalledWith("batch/photos/delete", { photos: clipboard.selection, state: "hidden" });
      post.mockRestore();
    });

    it("sends the archived selection to batch delete", async () => {
      const { wrapper, clipboard } = mountClipboard({ props: { context: "archive" } });
      const post = vi.spyOn($api, "post").mockResolvedValue({ data: {} });

      wrapper.vm.batchDelete();
      await flushPromises();

      expect(post).toHaveBeenCalledWith("batch/photos/delete", { photos: clipboard.selection, state: "archived" });
      post.mockRestore();
    });
  });
});
