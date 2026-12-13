import { describe, it, expect, afterEach, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import PSortSelect from "component/sort/select.vue";
import { albumPhotoOptions } from "common/sort";

const wrappers = [];

// mountSelect mounts the form sort select with the album picture options.
function mountSelect(props = {}) {
  const wrapper = mount(PSortSelect, {
    attachTo: document.body,
    props: { options: albumPhotoOptions(), modelValue: "newest-desc", label: "Sort Order", ...props },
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
    expect(wrapper.vm.key).toBe("newest");
    expect(wrapper.get(".p-sort-select__field input").element.value).toBe("Newest");
    expect(wrapper.get(".p-sort-select__field input").attributes("role")).toBe("button");
    expect(wrapper.find('[aria-haspopup="listbox"]').exists()).toBe(false);
    expect(wrapper.get(".p-sort-select__field input").attributes("aria-label")).toBe("Sort Order: Newest ↑");
    const button = wrapper.get("button.action-sort-direction");
    expect(button.find(".mdi-arrow-up").exists()).toBe(true);
    expect(button.attributes("aria-pressed")).toBeUndefined();
    expect(button.attributes("data-direction")).toBe("reversed");
    expect(button.attributes("aria-label")).toBe("Sort Order: Newest ↓");
    expect(button.attributes("title")).toBe(button.attributes("aria-label"));
  });
  it("shows the SQL direction of an option whose default is descending", () => {
    const wrapper = mountSelect({ modelValue: "size" });
    expect(wrapper.get(".p-sort-select__field input").attributes("aria-label")).toBe("Sort Order: File Size ↑");
    const button = wrapper.get("button.action-sort-direction");
    expect(button.find(".mdi-arrow-up").exists()).toBe(true);
    expect(button.attributes("aria-label")).toBe("Sort Order: File Size ↓");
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
    expect(wrapper.emitted("update:modelValue")[1]).toEqual(["title"]);
  });
  it("keeps keys on the direction button from reaching the select", async () => {
    const wrapper = mountSelect();
    const onKeydown = vi.fn();
    wrapper.element.addEventListener("keydown", onKeydown);
    for (const key of ["Enter", " ", "ArrowDown", "ArrowUp"]) {
      await wrapper.get("button.action-sort-direction").trigger("keydown", { key });
    }
    expect(onKeydown).not.toHaveBeenCalled();
    for (const key of ["Escape", "Tab"]) {
      await wrapper.get("button.action-sort-direction").trigger("keydown", { key });
    }
    expect(onKeydown).toHaveBeenCalledTimes(2);
  });
  it("returns focus to the direction button after the form was disabled while saving", async () => {
    // Disables the field in the change handler, as the settings page does while it saves.
    const wrapper = mountSelect({ modelValue: "title-asc", "onUpdate:modelValue": (value) => wrapper.setProps({ disabled: true, modelValue: value }) });
    const button = wrapper.get("button.action-sort-direction");
    button.element.focus();
    await button.trigger("click");
    await wrapper.vm.$nextTick();
    expect(wrapper.vm.restoreFocus).toBe("direction");
    document.activeElement.blur();
    expect(document.activeElement).toBe(document.body);
    await wrapper.setProps({ disabled: false });
    await wrapper.vm.$nextTick();
    expect(document.activeElement).toBe(wrapper.get("button.action-sort-direction").element);
  });
  it("leaves focus where the user moved it while the form was saving", async () => {
    const other = document.createElement("button");
    document.body.appendChild(other);
    const wrapper = mountSelect({ modelValue: "title-asc", "onUpdate:modelValue": (value) => wrapper.setProps({ disabled: true, modelValue: value }) });
    await wrapper.get("button.action-sort-direction").trigger("click");
    await wrapper.vm.$nextTick();
    other.focus();
    await wrapper.setProps({ disabled: false });
    await wrapper.vm.$nextTick();
    expect(document.activeElement).toBe(other);
    expect(wrapper.vm.restoreFocus).toBe("");
  });
  it("does not take focus later when the form did not disable it after the change", async () => {
    const wrapper = mountSelect({ modelValue: "title-asc" });
    await wrapper.get("button.action-sort-direction").trigger("click");
    await wrapper.vm.$nextTick();
    expect(wrapper.vm.restoreFocus).toBe("");
    await wrapper.setProps({ disabled: true });
    await wrapper.setProps({ disabled: false });
    await wrapper.vm.$nextTick();
    expect(document.activeElement).toBe(document.body);
  });
  it("offers the rows of the sort menu and applies a name or an arrow in one click", async () => {
    const wrapper = mountSelect({ modelValue: "newest-desc" });
    wrapper.vm.menuOpen = true;
    await flushPromises();
    const rows = document.querySelectorAll(".p-sort-select__menu .action-menu__row");
    expect([...rows].map((row) => row.querySelector(".v-list-item").getAttribute("data-sort"))).toEqual(albumPhotoOptions().map((item) => item.value));
    expect(document.querySelector('.p-sort-select__menu .action-menu__row--active .v-list-item').getAttribute("data-sort")).toBe("newest");
    expect(document.querySelector('.p-sort-select__menu button[data-sort="newest"][data-direction="reversed"]').getAttribute("aria-pressed")).toBe("true");
    document.querySelector('.p-sort-select__menu button[data-sort="title"][data-direction="reversed"]').click();
    expect(wrapper.emitted("update:modelValue")).toEqual([["title-desc"]]);
    expect(wrapper.vm.menuOpen).toBe(false);
    wrapper.vm.menuOpen = true;
    await flushPromises();
    document.querySelector('.p-sort-select__menu .v-list-item[data-sort="size"]').click();
    expect(wrapper.emitted("update:modelValue")[1]).toEqual(["size"]);
  });
  it("keeps the caller's class on the field wrapper", () => {
    const wrapper = mount(PSortSelect, { attachTo: document.body, attrs: { class: "input-album-order" }, props: { options: albumPhotoOptions(), modelValue: "newest" } });
    wrappers.push(wrapper);
    expect(wrapper.classes()).toContain("input-album-order");
    expect(wrapper.find(".input-album-order .v-input__control").exists()).toBe(true);
    expect(wrapper.find(".input-album-order button.action-sort-direction").exists()).toBe(true);
  });
  it("opens the menu with Enter and Space on the field, but not while disabled", async () => {
    const wrapper = mountSelect();
    await wrapper.get(".p-sort-select__field input").trigger("keydown", { key: "Enter" });
    expect(wrapper.vm.menuOpen).toBe(true);
    wrapper.vm.menuOpen = false;
    await wrapper.get(".p-sort-select__field input").trigger("keydown", { key: " " });
    expect(wrapper.vm.menuOpen).toBe(true);
    const disabled = mountSelect({ disabled: true });
    disabled.vm.openMenu();
    expect(disabled.vm.menuOpen).toBe(false);
  });
  it("returns focus to the field after a row choice that the form disabled while saving", async () => {
    const wrapper = mountSelect({ modelValue: "newest", "onUpdate:modelValue": (value) => wrapper.setProps({ disabled: true, modelValue: value }) });
    wrapper.vm.chooseRow({ value: "title" }, true);
    await wrapper.vm.$nextTick();
    expect(wrapper.vm.restoreFocus).toBe("field");
    document.activeElement.blur();
    await wrapper.setProps({ disabled: false });
    await wrapper.vm.$nextTick();
    expect(document.activeElement).toBe(wrapper.get(".p-sort-select__field input").element);
  });
  it("selects another option by its name in the order its label describes", () => {
    const wrapper = mountSelect({ modelValue: "newest-desc" });
    wrapper.vm.chooseRow({ value: "size" });
    expect(wrapper.emitted("update:modelValue")).toEqual([["size"]]);
    expect(wrapper.vm.menuOpen).toBe(false);
  });
  it("emits nothing when the selected row stays the same", () => {
    for (const modelValue of ["name", "name-asc"]) {
      const wrapper = mountSelect({ modelValue });
      wrapper.vm.chooseRow({ value: "name" });
      wrapper.vm.chooseRow({ value: "name" }, false);
      expect(wrapper.emitted("update:modelValue")).toBeUndefined();
    }
  });
  it("emits nothing for a row while disabled", () => {
    const wrapper = mountSelect({ disabled: true });
    wrapper.vm.chooseRow({ value: "title" }, true);
    expect(wrapper.emitted("update:modelValue")).toBeUndefined();
  });
  it("keeps an unlisted stored order visible with its menu label", () => {
    expect(mountSelect({ modelValue: "edited-asc" }).vm.items.at(-1)).toMatchObject({ value: "edited", text: "Recently Edited" });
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
