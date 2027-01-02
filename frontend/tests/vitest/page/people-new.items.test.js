// Pins the suggestion-list gating in page/people/new.vue: only the tile being
// edited receives the people list, so the item state a mounted grid holds stays
// proportional to the list length instead of list length times tile count.
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";

import PPageFaces from "page/people/new.vue";
import Face from "model/face";
import { $session } from "app/session";
import $api from "common/api";
import { getAppStorage } from "common/storage";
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

describe("PPageFaces suggestion-list gating", () => {
  let wrapper;

  beforeEach(async () => {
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
          $config: { values: {}, get: vi.fn(() => false), feature: vi.fn(() => true) },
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

  it("suggests the last saved person first on the next focused tile", async () => {
    const vm = wrapper.vm;
    const userUID = "us6sg6b2h8njw0sw";
    vi.spyOn($session, "getUserUID").mockReturnValue(userUID);
    vi.spyOn($api, "put").mockResolvedValueOnce({ data: { SubjUID: people[1].UID, Name: people[1].Name } });
    await vm.onSelectPerson(vm.results[0], people[1]);
    await vm.onFocusName(vm.results[1]);
    await flushPromises();
    const boxes = wrapper.findAllComponents(VComboboxStub);
    expect(boxes[0].props("items")).toEqual([people[1], people[0]]);
    expect(boxes[1].props("items")).toEqual([]);
    expect(vm.people).toEqual(people);
    getAppStorage().removeItem("people.lastAssigned." + userUID);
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
