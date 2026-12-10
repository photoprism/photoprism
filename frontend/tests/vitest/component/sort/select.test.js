import { describe, it, expect, afterEach } from "vitest";
import { mount } from "@vue/test-utils";
import PSortSelect from "component/sort/select.vue";
import { albumPhotoOptions } from "common/sort";

const wrappers = [];

// mountSelect mounts the form sort select with the album picture options.
function mountSelect(props = {}) {
  const wrapper = mount(PSortSelect, {
    attachTo: document.body,
    props: { options: albumPhotoOptions(), modelValue: "newest-asc", label: "Sort Order", ...props },
  });
  wrappers.push(wrapper);
  return wrapper;
}

afterEach(() => {
  wrappers.splice(0).forEach((wrapper) => wrapper.unmount());
  document.body.innerHTML = "";
});

describe("sort select", () => {
  it("shows the option key and an up arrow for a reversed order", () => {
    const wrapper = mountSelect();
    expect(wrapper.findComponent({ name: "VSelect" }).props("modelValue")).toBe("newest");
    const button = wrapper.get("button.action-sort-direction");
    expect(button.find(".mdi-arrow-up").exists()).toBe(true);
    expect(button.attributes("aria-pressed")).toBeUndefined();
    expect(button.attributes("data-direction")).toBe("reversed");
    expect(button.attributes("aria-label")).toBe("Sort Order: Newest ↓");
    expect(button.attributes("title")).toBe(button.attributes("aria-label"));
  });
  it.each([
    ["oldest", "newest", true],
    ["newest", "newest", false],
    ["name", "name", false],
    ["title-desc", "title", true],
  ])("reads the stored order %s", (order, key, reversed) => {
    const wrapper = mountSelect({ modelValue: order });
    expect(wrapper.vm.key).toBe(key);
    expect(wrapper.vm.reversed).toBe(reversed);
    expect(wrapper.emitted("update:modelValue")).toBeUndefined();
  });
  it("toggles the direction with a single order string", async () => {
    const wrapper = mountSelect({ modelValue: "title-asc" });
    await wrapper.get("button.action-sort-direction").trigger("click");
    expect(wrapper.emitted("update:modelValue")).toEqual([["title-desc"]]);
    await wrapper.setProps({ modelValue: "title-desc" });
    await wrapper.get("button.action-sort-direction").trigger("click");
    expect(wrapper.emitted("update:modelValue")[1]).toEqual(["title-asc"]);
  });
  it("selects another option in the order its label describes", () => {
    const wrapper = mountSelect({ modelValue: "newest-asc" });
    wrapper.findComponent({ name: "VSelect" }).vm.$emit("update:modelValue", "size");
    expect(wrapper.emitted("update:modelValue")).toEqual([["size-desc"]]);
  });
  it("emits nothing when the selected option stays the same", () => {
    const wrapper = mountSelect({ modelValue: "name-asc" });
    wrapper.findComponent({ name: "VSelect" }).vm.$emit("update:modelValue", "name");
    expect(wrapper.emitted("update:modelValue")).toBeUndefined();
  });
  it("keeps an unlisted stored order visible with its menu label", () => {
    expect(mountSelect({ modelValue: "edited-desc" }).vm.items.at(-1)).toMatchObject({ value: "edited", text: "Recently Edited" });
    expect(mountSelect({ modelValue: "bogus" }).vm.items.at(-1)).toEqual({ value: "bogus", text: "bogus" });
  });
  it("disables the direction when the form is disabled or the order has none", async () => {
    const wrapper = mountSelect({ disabled: true });
    await wrapper.get("button.action-sort-direction").trigger("click");
    expect(wrapper.emitted("update:modelValue")).toBeUndefined();
    expect(wrapper.get("button.action-sort-direction").attributes("disabled")).toBeDefined();
    await wrapper.setProps({ disabled: false, modelValue: "random" });
    expect(wrapper.get("button.action-sort-direction").attributes("disabled")).toBeDefined();
  });
});
