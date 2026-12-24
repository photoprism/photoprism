import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import Review from "component/photo/face-review/dialog.vue";
import $api from "common/api";
import typeaheadCache from "common/typeahead-cache";

const faces = [
  { UID: "a", Name: "Alex", SubjUID: "p1", PhotoUID: "photo1", Thumb: "hash-crop1", FileHash: "hash", Revision: "r1", X: 0.25, Y: 0.125, W: 0.25, H: 0.5 },
  { UID: "b", Name: "Sam", SubjUID: "p2", PhotoUID: "photo1", Thumb: "hash-crop2", FileHash: "hash", Revision: "r2" },
  { UID: "c", Name: "Alex", SubjUID: "p1", PhotoUID: "photo2", Thumb: "hash2-crop3", FileHash: "hash2", Revision: "r3" },
  { UID: "d", Name: "", SubjUID: "", PhotoUID: "photo3", Thumb: "hash3-crop4", FileHash: "hash3", Revision: "r4" },
];
const preview = { data: { Markers: faces, Total: 105 } };
const job = { ID: "job-id", State: "queued" };

describe("Face review", () => {
  let wrapper;
  let get;
  let post;

  async function open(props = {}) {
    wrapper = mount(Review, {
      props,
      global: {
        mocks: {
          $config: { contentUri: "/api/v1", previewToken: "preview" },
          $util: { isolate: (name) => name },
        },
        stubs: {
          VDialog: { props: ["modelValue"], template: '<div v-if="modelValue"><slot /></div>' },
          VAutocomplete: true,
          VSelect: true,
          VPagination: true,
        },
      },
    });
    await flushPromises();
    return wrapper.vm;
  }

  beforeEach(() => {
    get = vi.spyOn($api, "get").mockResolvedValue(preview);
    post = vi.spyOn($api, "post").mockImplementation(async (path) => (path === "face-review/preview" ? preview : { data: job }));
    vi.spyOn(typeaheadCache, "getPeople").mockResolvedValue([
      { UID: "p1", Name: "Alex" },
      { UID: "p2", Name: "Sam" },
    ]);
  });

  afterEach(() => {
    wrapper?.unmount();
    vi.restoreAllMocks();
  });

  it("does not fetch on an inactive tab and paginates only the originally selected photos", async () => {
    const vm = await open({ visible: false, photos: ["photo1", "photo2"] });
    expect(post).not.toHaveBeenCalled();
    await wrapper.setProps({ visible: true });
    await flushPromises();
    expect(get).not.toHaveBeenCalled();
    expect(post).toHaveBeenCalledWith("face-review/preview", { Photos: ["photo1", "photo2"], Count: 100, Offset: 0, Subject: "" }, expect.anything());
    vm.changePage(2);
    await flushPromises();
    expect(post.mock.lastCall[1].Offset).toBe(100);
    vm.changeSubject("p1");
    await flushPromises();
    expect(post.mock.lastCall[1]).toEqual({ Photos: ["photo1", "photo2"], Count: 100, Offset: 0, Subject: "p1" });
  });

  it("checks individual faces and sends only those revisions after confirmation", async () => {
    const vm = await open();
    expect(vm.selected.size).toBe(0);
    await wrapper.get('[data-uid="a"] .face-toggle').trigger("click");
    await wrapper.get('[data-uid="c"] .face-toggle').trigger("click");
    expect(vm.samePerson).toBe("Alex");
    await wrapper.get(".action-reject").trigger("click");
    expect(post).not.toHaveBeenCalled();
    await wrapper.get(".action-confirm").trigger("click");
    await flushPromises();
    expect(post).toHaveBeenCalledWith("face-review/jobs", {
      Action: "reject",
      Markers: [{ UID: "a", Revision: "r1" }, { UID: "c", Revision: "r3" }],
    });
    expect(wrapper.emitted("queued")).toEqual([[job, ["a", "c"]]]);
    expect(vm.selected.size).toBe(0);
    expect(vm.panel).toBe("");
  });

  it("prevents assigning multiple faces in the same photo and requires an existing target", async () => {
    const vm = await open();
    vm.toggle(vm.markers[0]);
    vm.toggle(vm.markers[1]);
    expect(vm.samePerson).toBe("");
    expect(vm.duplicatePhoto).toBe(true);
    vm.ask("assign");
    vm.target = "p2";
    await vm.submit();
    expect(post).not.toHaveBeenCalled();
    vm.toggle(vm.markers[1]);
    vm.target = "typed name";
    expect(vm.canSubmit).toBe(false);
    vm.target = "p2";
    await vm.submit();
    expect(post).toHaveBeenCalledWith("face-review/jobs", { Action: "assign", SubjUID: "p2", Markers: [{ UID: "a", Revision: "r1" }] });
  });

  it("skips queued faces, keeps review in progress stable and defers a background refresh", async () => {
    const vm = await open({ pending: ["a"] });
    vm.togglePage();
    expect([...vm.selected.keys()]).toEqual(["b", "c", "d"]);
    await wrapper.setProps({ refreshKey: 1 });
    expect(get).toHaveBeenCalledTimes(1);
    vm.ask("invalid");
    await vm.submit();
    await flushPromises();
    expect(post).toHaveBeenCalledWith("face-review/jobs", {
      Action: "invalid",
      Markers: [{ UID: "b", Revision: "r2" }, { UID: "c", Revision: "r3" }, { UID: "d", Revision: "r4" }],
    });
    expect(get).toHaveBeenCalledTimes(2);
  });

  it("opens the full photo at the selected rectangle and never selects a face on preview alone", async () => {
    const vm = await open();
    await wrapper.get('[data-uid="a"] .face-expand').trigger("click");
    expect(wrapper.get(".face-photo img").attributes("src")).toBe("/api/v1/t/hash/preview/fit_1920");
    expect(vm.outline).toEqual({ left: "25%", top: "12.5%", width: "25%", height: "50%" });
    vm.step(1);
    expect(vm.preview.UID).toBe("b");
    vm.close();
    expect(vm.selected.size).toBe(0);
  });

  it("keeps selected faces on enqueue failure and clears them on a new person filter", async () => {
    const vm = await open();
    vm.toggle(vm.markers[3]);
    vm.ask("reject");
    expect(vm.canSubmit).toBe(false);
    vm.ask("invalid");
    post.mockRejectedValueOnce(new Error("busy"));
    await vm.submit();
    expect(vm.submitError).toBe(true);
    expect(vm.selected.size).toBe(1);
    vm.close();
    vm.changeSubject("unknown");
    await flushPromises();
    expect(vm.selected.size).toBe(0);
    expect(get.mock.lastCall[1].params.subject).toBe("unknown");
  });

  it("requires a fresh selection if a previously checked face changed", async () => {
    const vm = await open();
    vm.toggle(vm.markers[0]);
    vm.toggle(vm.markers[2]);
    get.mockResolvedValueOnce({ data: { Markers: [{ ...faces[0], Revision: "new" }, faces[2]], Total: 2 } });
    await vm.load();
    expect([...vm.selected.keys()]).toEqual(["c"]);
  });

  it("ignores stale results and keeps checked faces when navigating between pages", async () => {
    const vm = await open();
    vm.toggle(vm.markers[0]);
    let resolveOld;
    get.mockImplementationOnce(() => new Promise((resolve) => {
      resolveOld = resolve;
    }));
    vm.changePage(2);
    vm.changePage(1);
    await flushPromises();
    resolveOld({ data: { Total: 105, Markers: [] } });
    await flushPromises();
    expect(vm.markers).toHaveLength(faces.length);
    expect(vm.selected.has("a")).toBe(true);
  });
});
