// Pins the review shortcut and suggestion-list gating in page/people/new.vue: only the tile being
// edited receives the people list, so the item state a mounted grid holds stays
// proportional to the list length instead of list length times tile count.
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { ref } from "vue";

import PPageFaces from "page/people/new.vue";
import Face from "model/face";
import typeaheadCache from "common/typeahead-cache";

const people = [
  { UID: "js6sg6b2h8njw0sx", Name: "John Doe" },
  { UID: "js6sg6b1h1njaaaa", Name: "Jane Roe" },
];

// VComboboxStub exposes the items prop without rendering Vuetify's menu.
const VComboboxStub = {
  name: "VCombobox",
  props: ["items"],
  template: "<div class='combobox-stub'></div>",
};

describe("PPageFaces tiles", () => {
  let wrapper;
  let canUpdateFiles;

  beforeEach(async () => {
    canUpdateFiles = ref(true);
    typeaheadCache.clear();
    vi.spyOn(typeaheadCache, "getPeople").mockResolvedValue(people);
    vi.spyOn(Face, "search").mockResolvedValue({
      models: [
        new Face({ ID: "FACE1", SubjUID: "", Name: "" }),
        new Face({ ID: "FACE2", SubjUID: "", Name: "" }),
        new Face({ ID: "FACE3", SubjUID: "", Name: "" }),
      ],
      count: 3,
      limit: 999,
      offset: 0,
    });

    wrapper = mount(PPageFaces, {
      props: { staticFilter: { markers: true, unknown: true }, active: true },
      global: {
        mocks: {
          $gettext: (msg) => msg,
          $notify: { info: vi.fn(), warn: vi.fn(), error: vi.fn(), success: vi.fn(), blockUI: vi.fn(), unblockUI: vi.fn() },
          $session: { getUserUID: vi.fn() },
          $config: {
            values: {},
            get: vi.fn(() => false),
            feature: (name) => name === "people",
            allow: (res, action) => (res === "people" && action === "manage") || (res === "files" && action === "update" && canUpdateFiles.value),
          },
          $route: { query: {}, name: "people_faces" },
          $router: { replace: vi.fn(), push: vi.fn() },
          $event: { subscribe: vi.fn(() => 1), unsubscribe: vi.fn() },
        },
        stubs: {
          VCombobox: VComboboxStub,
          VTextField: true,
          VImg: true,
          PScroll: true,
          PLoading: true,
        },
      },
    });

    await flushPromises();
  });
  afterEach(() => {
    vi.restoreAllMocks();
    if (wrapper) {
      wrapper.unmount();
    }
  });

  it("opens the selected cluster in Review Faces without naming it or opening the photo search", async () => {
    const review = wrapper.get('[data-id="FACE2"] .action-review-faces');
    expect(review.text()).toContain("Review Faces");
    await review.trigger("click");
    expect(wrapper.vm.$router.push).toHaveBeenCalledTimes(1);
    expect(wrapper.vm.$router.push).toHaveBeenCalledWith({ name: "people_review", query: { cluster: "FACE2" } });
    expect(wrapper.vm.results[1].SubjUID).toBe("");
  });
  it("preserves the hidden view for the return to New", async () => {
    wrapper.vm.filter.hidden = "yes";
    await wrapper.get('[data-id="FACE3"] .action-review-faces').trigger("click");
    expect(wrapper.vm.$router.push).toHaveBeenCalledWith({ name: "people_review", query: { cluster: "FACE3", hidden: "yes" } });
  });
  it("offers review only for unnamed groups and sessions allowed to edit files", async () => {
    wrapper.vm.results[0].SubjUID = people[0].UID;
    await wrapper.vm.$nextTick();
    expect(wrapper.find('[data-id="FACE1"] .action-review-faces').exists()).toBe(false);
    expect(wrapper.findAll(".action-review-faces")).toHaveLength(2);
    canUpdateFiles.value = false;
    await wrapper.vm.$nextTick();
    expect(wrapper.find(".action-review-faces").exists()).toBe(false);
  });
  it("puts the last saved person first on the next tile and leaves other tiles empty", async () => {
    const vm = wrapper.vm;
    vm.$session.getUserUID.mockReturnValue("new-faces-user");
    const save = vi.spyOn(Face.prototype, "setName").mockResolvedValueOnce(undefined);
    await vm.onSelectPerson(vm.results[0], people[1]);
    await vm.onFocusName(vm.results[1]);
    await flushPromises();
    expect(save).toHaveBeenCalledWith("Jane Roe");
    const boxes = wrapper.findAllComponents(VComboboxStub);
    expect(boxes[0].props("items")).toEqual([people[1], people[0]]);
    expect(boxes[1].props("items")).toEqual([]);
    expect(vm.people).toEqual(people);
  });
  it("hands every unfocused tile an empty list", () => {
    const boxes = wrapper.findAllComponents(VComboboxStub);
    expect(boxes).toHaveLength(3);
    boxes.forEach((box) => expect(box.props("items")).toHaveLength(0));
  });
  it("shares one array instance across the unfocused tiles", () => {
    const boxes = wrapper.findAllComponents(VComboboxStub);
    expect(boxes[0].props("items")).toBe(boxes[1].props("items"));
    expect(boxes[1].props("items")).toBe(boxes[2].props("items"));
  });
  it("hands the list to the focused tile only", async () => {
    await wrapper.vm.onFocusName({ ID: "FACE2" });
    await flushPromises();

    const boxes = wrapper.findAllComponents(VComboboxStub);
    expect(boxes[1].props("items")).toEqual(people);
    expect(boxes[0].props("items")).toHaveLength(0);
    expect(boxes[2].props("items")).toHaveLength(0);
  });
  it("moves the list when another tile is focused", async () => {
    await wrapper.vm.onFocusName({ ID: "FACE2" });
    await flushPromises();
    await wrapper.vm.onFocusName({ ID: "FACE3" });
    await flushPromises();

    const boxes = wrapper.findAllComponents(VComboboxStub);
    expect(boxes[2].props("items")).toEqual(people);
    expect(boxes[0].props("items")).toHaveLength(0);
    expect(boxes[1].props("items")).toHaveLength(0);
  });
});
