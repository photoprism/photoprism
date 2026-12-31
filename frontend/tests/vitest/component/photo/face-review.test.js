import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import Review from "component/photo/face-review/dialog.vue";
import Filters from "component/photo/face-review/filters.vue";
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
          $config: { contentUri: "/api/v1", previewToken: "preview", values: { years: [2023, 2024] } },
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
    vi.useRealTimers();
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

  it("keeps the unnamed group on every preview and only offers applicable actions", async () => {
    const cluster = "ABCDEF234567ABCDEF234567ABCDEFGH";
    get.mockResolvedValue({ data: { Markers: [faces[3]], Total: 106 } });
    const vm = await open({ cluster });
    expect(get.mock.lastCall[1].params).toEqual({ cluster, count: 100, offset: 0 });
    expect(wrapper.find(".input-person").exists()).toBe(false);
    vm.changeCriteria({ order: "score", year: 2024 });
    await flushPromises();
    vm.changePage(2);
    await flushPromises();
    expect(get.mock.lastCall[1].params).toMatchObject({ cluster, year: 2024, order: "score", offset: 100 });
    await wrapper.get(".face-toggle").trigger("click");
    expect(wrapper.find(".action-reject").exists()).toBe(false);
    expect(wrapper.find(".action-assign").exists()).toBe(true);
    await wrapper.get(".action-invalid").trigger("click");
    await wrapper.get(".action-confirm").trigger("click");
    await flushPromises();
    expect(post).toHaveBeenCalledWith("face-review/jobs", { Action: "invalid", Markers: [{ UID: "d", Revision: "r4" }] });
    await wrapper.setProps({ refreshKey: 1, exclude: "batch" });
    await flushPromises();
    expect(get.mock.lastCall[1].params).toMatchObject({ cluster, exclude: "batch" });
    await wrapper.setProps({ photos: ["photo3"] });
    await flushPromises();
    expect(post.mock.lastCall[1]).toMatchObject({ Photos: ["photo3"], Cluster: cluster });
  });

  it("checks individual faces and sends only those revisions after confirmation", async () => {
    get.mockResolvedValueOnce({ data: { Markers: faces, Total: faces.length } });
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
    expect(wrapper.emitted("queued")).toEqual([[job]]);
    expect(get).toHaveBeenCalledTimes(1);
    expect(vm.selected.size).toBe(0);
    expect(vm.panel).toBe("");
    expect(vm.markers.map((face) => face.UID)).toEqual(["b", "d"]);
    expect(vm.total).toBe(2);
    expect(wrapper.find('[data-uid="a"]').exists()).toBe(false);
    expect(wrapper.find('[data-uid="b"]').exists()).toBe(true);
  });

  it("fills gaps left by a pending batch before advancing and keeps new selections", async () => {
    const rows = Array.from({ length: 200 }, (_, i) => ({ ...faces[0], UID: String(i + 1) }));
    get.mockResolvedValueOnce({ data: { Markers: rows.slice(0, 100), Total: 200 } });
    const vm = await open();
    vm.setSelected(vm.markers.slice(0, 40), true);
    vm.ask("invalid");
    let refill;
    get.mockImplementationOnce(() => new Promise((resolve) => {
      refill = resolve;
    }));
    await vm.submit();
    await flushPromises();
    expect(vm.markers).toHaveLength(60);
    vm.changePage(2);
    expect(vm.page).toBe(1);
    vm.toggle(vm.markers[0]);
    refill({ data: { Markers: rows.slice(40, 140), Total: 160 } });
    await flushPromises();
    expect(vm.markers.map((m) => m.UID)).toEqual(rows.slice(40, 140).map((m) => m.UID));
    get.mockResolvedValueOnce({ data: { Markers: rows.slice(140), Total: 160 } });
    vm.changePage(2);
    await flushPromises();
    expect(get.mock.lastCall[1].params.offset).toBe(100);
    expect(vm.markers[0].UID).toBe("141");
    expect([...vm.selected.keys()]).toEqual(["41"]);
  });

  it("keeps skipped-face review scoped while sorting, paginating and reloading selected photos", async () => {
    const skipped = "b000000000000001";
    const vm = await open({ skipped });
    expect(get.mock.lastCall[1].params).toMatchObject({ skipped, offset: 0 });
    vm.changeCriteria({ order: "name" });
    await flushPromises();
    vm.changePage(2);
    await flushPromises();
    expect(get.mock.lastCall[1].params).toMatchObject({ skipped, order: "name", offset: 100 });
    await wrapper.setProps({ photos: ["photo2"] });
    await flushPromises();
    expect(post.mock.lastCall[1]).toMatchObject({ Photos: ["photo2"], Skipped: skipped, Offset: 0 });
  });

  it("refills a submitted page immediately if no tiles remain and other faces are available", async () => {
    const vm = await open();
    vm.togglePage();
    vm.ask("invalid");
    get.mockResolvedValueOnce({ data: { Markers: [{ ...faces[0], UID: "e" }], Total: 101 } });
    await vm.submit();
    await flushPromises();
    expect(get).toHaveBeenCalledTimes(2);
    expect(vm.markers.map((m) => m.UID)).toEqual(["e"]);
  });

  it("keeps the open photo anchored to its UID as queued faces disappear", async () => {
    const vm = await open();
    await wrapper.get('[data-uid="c"] .face-expand').trigger("click");
    await wrapper.setProps({ pending: ["a"] });
    expect(vm.preview.UID).toBe("c");
    vm.step(-1);
    expect(vm.preview.UID).toBe("b");
    await wrapper.setProps({ pending: ["a", "b"] });
    expect(vm.panel).toBe("");
    expect(wrapper.findAll(".face-toggle")).toHaveLength(2);
  });

  it("limits range selection to visible faces and waits for fresh data before restoring a face", async () => {
    const vm = await open({ pending: ["b"] });
    await wrapper.get('[data-uid="a"] .face-toggle').trigger("click");
    await wrapper.get('[data-uid="c"] .face-toggle').trigger("click", { shiftKey: true });
    expect([...vm.selected.keys()]).toEqual(["a", "c"]);
    await wrapper.setProps({ pending: ["a", "b", "c", "d"] });
    expect(vm.selected.size).toBe(0);
    expect(wrapper.findAll(".face-toggle")).toHaveLength(0);
    expect(wrapper.find(".action-select-page").exists()).toBe(false);
    await wrapper.setProps({ pending: [] });
    expect(wrapper.findAll(".face-toggle")).toHaveLength(0);
    await wrapper.setProps({ refreshKey: 1 });
    await flushPromises();
    expect(wrapper.findAll(".face-toggle")).toHaveLength(4);
  });

  it("keeps exclusions on page changes for both scopes and requests a reset on manual refresh and filter changes", async () => {
    const vm = await open({ exclude: "one,two" });
    expect(get.mock.lastCall[1].params.exclude).toBe("one,two");
    vm.changePage(2);
    await flushPromises();
    expect(get.mock.lastCall[1].params).toMatchObject({ exclude: "one,two", offset: 100 });
    await wrapper.setProps({ photos: ["photo1"] });
    await flushPromises();
    expect(post.mock.lastCall[1]).toMatchObject({ Photos: ["photo1"], Exclude: "one,two" });
    expect(wrapper.emitted("reset-exclusions")).toBeUndefined();
    await vm.refresh();
    expect(wrapper.emitted("reset-exclusions")).toHaveLength(1);
    await vm.changeSubject("p1");
    expect(wrapper.emitted("reset-exclusions")).toHaveLength(2);
  });

  it("refills the previous page if completing the last batch removes the final page", async () => {
    const vm = await open();
    vm.changePage(2);
    await flushPromises();
    get.mockResolvedValueOnce({ data: { Markers: [], Total: 100 } }).mockResolvedValueOnce({ data: { Markers: faces, Total: 100 } });
    await wrapper.setProps({ refreshKey: 1, exclude: "one" });
    await flushPromises();
    expect(vm.page).toBe(1);
    expect(get.mock.lastCall[1].params).toMatchObject({ exclude: "one", offset: 0 });
    expect(wrapper.findAll(".face-toggle")).toHaveLength(4);
  });

  it("assigns two distinct faces from one photo to the same existing person", async () => {
    const vm = await open();
    await wrapper.get('[data-uid="a"] .face-toggle').trigger("click");
    await wrapper.get('[data-uid="b"] .face-toggle').trigger("click");
    expect(vm.samePerson).toBe("");
    expect(vm.selectedPhotoCount).toBe(1);
    await wrapper.get(".action-assign").trigger("click");
    expect(vm.panel).toBe("assign");
    vm.target = "typed name";
    expect(vm.canSubmit).toBe(false);
    await vm.submit();
    expect(post).not.toHaveBeenCalled();
    vm.target = "p2";
    await vm.submit();
    expect(post).toHaveBeenCalledWith("face-review/jobs", { Action: "assign", SubjUID: "p2", Markers: [{ UID: "a", Revision: "r1" }, { UID: "b", Revision: "r2" }] });
    expect(vm.markers.map((m) => m.UID)).toEqual(["c", "d"]);
  });

  it("resets pagination and selection on filters, retains selection on sort, and scopes both APIs", async () => {
    const vm = await open({ exclude: "prior" });
    vm.changePage(2);
    await flushPromises();
    vm.toggle(vm.markers[0]);
    const filters = wrapper.getComponent(Filters);
    await filters.get(".action-direction").trigger("click");
    expect(vm.page).toBe(1);
    expect(vm.selected.size).toBe(1);
    expect(get.mock.lastCall[1].params).toMatchObject({ reverse: true, offset: 0 });
    await filters.get(".action-filters").trigger("click");
    await filters.get(".action-multiple").trigger("click");
    expect(vm.selected.size).toBe(0);
    await filters.get(".action-favorites").trigger("click");
    filters.vm.update({ year: 2024, type: "photo", order: "name" });
    await flushPromises();
    expect(get.mock.lastCall[1].params).toMatchObject({ favorite: true, multiple: true, year: 2024, type: "photo", order: "name", reverse: true, exclude: "prior" });
    expect(filters.vm.ascending).toBe(false);
    await wrapper.setProps({ photos: ["photo1"] });
    await flushPromises();
    expect(post.mock.lastCall[1]).toMatchObject({ Photos: ["photo1"], Favorite: true, Multiple: true, Year: 2024, Type: "photo", Order: "name", Reverse: true, Exclude: "prior" });
    await filters.get(".action-clear-filters").trigger("click");
    expect(vm.criteria).toEqual({ order: "name", reverse: true });
    expect(post.mock.lastCall[1].Multiple).toBeUndefined();
  });

  it("gives all search menus a visible label and a scalar value for every option", async () => {
    await open();
    const filters = wrapper.getComponent(Filters);
    await filters.get(".action-filters").trigger("click");
    const menus = filters.findAllComponents({ name: "VSelect" }).filter((menu) => !menu.classes("input-size"));
    expect(menus).toHaveLength(3);
    for (const menu of menus) {
      const { items, itemTitle, itemValue } = menu.props();
      expect(items.length).toBeGreaterThan(1);
      for (const item of items) {
        expect(item[itemTitle]).toEqual(expect.any(String));
        expect(["string", "number"]).toContain(typeof item[itemValue]);
      }
    }
  });

  it("debounces file searches and cancels pending input on clear and unmount", async () => {
    const vm = await open();
    vi.useFakeTimers();
    const filters = wrapper.getComponent(Filters).vm;
    filters.editQuery("sc");
    filters.editQuery(" screenshot ");
    expect(get).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(400);
    expect(get).toHaveBeenCalledTimes(2);
    expect(get.mock.lastCall[1].params.q).toBe("screenshot");
    expect(vm.detail({ FileName: "Gallery/test.jpg" })).toBe("test.jpg");
    filters.editQuery("pending");
    filters.editQuery(null);
    await vi.advanceTimersByTimeAsync(500);
    expect(get).toHaveBeenCalledTimes(3);
    expect(get.mock.lastCall[1].params.q).toBeUndefined();
    filters.editQuery("gone");
    wrapper.unmount();
    wrapper = null;
    await vi.advanceTimersByTimeAsync(500);
    expect(get).toHaveBeenCalledTimes(3);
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
    expect(wrapper.find('[data-uid="d"]').exists()).toBe(true);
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
