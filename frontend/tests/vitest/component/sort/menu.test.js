import { describe, it, expect, afterEach } from "vitest";
import { reactive } from "vue";
import { mount, flushPromises } from "@vue/test-utils";
import PSortMenu from "component/sort/menu.vue";
import { photoOptions, albumOptions } from "common/sort";

const wrappers = [];

// mountMenu mounts the actual Vuetify menu and tracks its cleanup.
function mountMenu(props = {}, hoverSettings = reactive({ enabled: false })) {
  const wrapper = mount(PSortMenu, {
    attachTo: document.body,
    global: { mocks: { $util: { shouldOpenOnHover: () => hoverSettings.enabled } } },
    props: { options: photoOptions("browse"), modelValue: "newest-asc", ...props },
  });
  wrappers.push(wrapper);
  return wrapper;
}

afterEach(() => {
  wrappers.splice(0).forEach((wrapper) => wrapper.unmount());
  document.body.innerHTML = "";
});

describe("sort menu", () => {
  it("updates the hover preference without remounting", async () => {
    const settings = reactive({ enabled: false });
    const wrapper = mountMenu({}, settings);
    const menu = wrapper.findComponent({ name: "VMenu" });
    expect(menu.props("openOnHover")).toBe(false);
    settings.enabled = true;
    await wrapper.vm.$nextTick();
    expect(menu.props("openOnHover")).toBe(true);
  });
  it("makes the content of the closed hover menu inert", async () => {
    const wrapper = mountMenu({}, reactive({ enabled: true }));
    wrapper.vm.open = true;
    await flushPromises();
    const content = wrapper.vm.$refs.menu.contentEl;
    expect(content).toBeInstanceOf(HTMLElement);
    expect(content.inert).not.toBe(true);
    wrapper.vm.open = false;
    await flushPromises();
    expect(content.inert).toBe(true);
  });
  it("uses shared compact action menu styles and a single native tooltip", async () => {
    const wrapper = mountMenu({ listClass: "album-overlay-menu" });
    expect(wrapper.get(".action-sort").attributes("title")).toBe("Sort Order: Newest ↓");
    await wrapper.get(".action-sort").trigger("click");
    await flushPromises();
    expect(document.querySelector(".v-tooltip")).toBeNull();
    expect(document.querySelector(".v-menu.action-menu")).not.toBeNull();
    const list = document.querySelector(".action-menu__list");
    expect(list.classList.contains("v-list--density-compact")).toBe(true);
    expect(list.classList.contains("album-overlay-menu")).toBe(true);
    expect(list.getAttribute("aria-label")).toBe("Sort Order");
    const selected = list.querySelector('.v-list-item[data-sort="newest"]');
    const row = selected.closest(".action-menu__row");
    expect(row.classList.contains("action-menu__row--active")).toBe(true);
    expect(selected.classList.contains("v-list-item--active")).toBe(true);
    expect(list.querySelector('.v-list-item[data-sort="title"]').classList.contains("v-list-item--active")).toBe(false);
    expect(row.querySelector('[data-direction="default"]').classList.contains("v-btn--variant-tonal")).toBe(true);
    expect(row.querySelector('[data-direction="reversed"]').classList.contains("v-btn--variant-plain")).toBe(true);
  });
  it("keeps mousedown and keyup on the button from reaching a surrounding search field", async () => {
    const wrapper = mountMenu();
    const field = { mousedown: 0, keyup: 0 };
    const onMousedown = () => field.mousedown++;
    const onKeyup = () => field.keyup++;
    document.body.addEventListener("mousedown", onMousedown);
    document.body.addEventListener("keyup", onKeyup);
    const button = wrapper.get(".action-sort");
    await button.trigger("mousedown");
    await button.trigger("keyup", { key: "Enter" });
    document.body.removeEventListener("mousedown", onMousedown);
    document.body.removeEventListener("keyup", onKeyup);
    expect(field).toEqual({ mousedown: 0, keyup: 0 });
    await button.trigger("click");
    await flushPromises();
    expect(document.querySelector(".p-sort-menu__list")).not.toBeNull();
  });
  it("names the current sort in the button label", () => {
    const wrapper = mountMenu();
    expect(wrapper.get(".action-sort").attributes("aria-label")).toBe("Sort Order: Newest ↓");
    expect(wrapper.get(".action-sort").attributes("title")).toBe("Sort Order: Newest ↓");
  });
  it("opens the real menu and toggles the active date row", async () => {
    const wrapper = mountMenu();
    await wrapper.get(".action-sort").trigger("click");
    await flushPromises();
    const row = document.querySelector('.v-list-item[data-sort="newest"]');
    expect(row).not.toBeNull();
    row.click();
    await flushPromises();
    expect(wrapper.emitted("update:modelValue")).toEqual([["newest-desc"]]);
    expect(wrapper.vm.open).toBe(false);
  });
  it.each([
    ["size", "File Size", "\u2193", "mdi-arrow-down", "size-asc"],
    ["edited", "Recently Edited", "\u2191", "mdi-arrow-up", "edited-desc"],
  ])("uses the %s arrow without toggling its row", async (order, label, arrowChar, icon, emitted) => {
    const wrapper = mountMenu();
    await wrapper.get(".action-sort").trigger("click");
    await flushPromises();
    const arrow = document.querySelector(`button[data-sort="${order}"][data-direction="reversed"]`);
    expect(arrow.getAttribute("aria-label")).toBe(`Sort Order: ${label} ${arrowChar}`);
    expect(arrow.querySelector(`.${icon}`)).not.toBeNull();
    expect(arrow.closest(".v-list-item")).toBeNull();
    arrow.click();
    await flushPromises();
    expect(wrapper.emitted("update:modelValue")).toEqual([[emitted]]);
  });
  it("does not emit when the active direction is selected", () => {
    const wrapper = mountMenu({ modelValue: "added" });
    wrapper.vm.choose(wrapper.vm.options.find((item) => item.value === "added"), false);
    expect(wrapper.emitted("update:modelValue")).toBeUndefined();
    wrapper.vm.choose(wrapper.vm.options.find((item) => item.value === "added"));
    expect(wrapper.emitted("update:modelValue")).toEqual([["added-desc"]]);
  });
  it.each([
    ["size", "mdi-arrow-up"],
    ["size-asc", "mdi-arrow-down"],
    ["title", "mdi-arrow-down"],
    ["title-desc", "mdi-arrow-up"],
  ])("shows the SQL direction of %s on the menu button", (modelValue, icon) => {
    const wrapper = mountMenu({ modelValue });
    expect(wrapper.get("button.action-sort").find(`.${icon}`).exists()).toBe(true);
  });
  it("shows no arrow for an active option without a direction", () => {
    const wrapper = mountMenu({ options: [{ value: "random", text: "Random", icon: "mdi-shuffle" }], modelValue: "random" });
    const button = wrapper.get("button.action-sort");
    expect(button.find(".mdi-arrow-down").exists()).toBe(false);
    expect(button.find(".mdi-arrow-up").exists()).toBe(false);
    expect(button.attributes("aria-label")).toBe("Sort Order: Random");
  });
  it("does not emit for an explicit natural suffix of the active direction", () => {
    const wrapper = mountMenu({ modelValue: "added-asc" });
    wrapper.vm.choose(wrapper.vm.options.find((item) => item.value === "added"), false);
    expect(wrapper.emitted("update:modelValue")).toBeUndefined();
  });
  it("offers both directions for every option, including location", async () => {
    const wrapper = mountMenu({ options: albumOptions("album"), modelValue: "place-asc" });
    await wrapper.get(".action-sort").trigger("click");
    await flushPromises();
    for (const item of albumOptions("album")) {
      expect(document.querySelectorAll(`button[data-sort="${item.value}"]`)).toHaveLength(2);
    }
    const reversed = document.querySelector('button[data-sort="place"][data-direction="reversed"]');
    expect(reversed.getAttribute("aria-label")).toBe("Sort Order: Location ↑");
    reversed.click();
    await flushPromises();
    expect(wrapper.emitted("update:modelValue")).toEqual([["place-desc"]]);
  });
  it("points the default order down and its reverse up", async () => {
    const wrapper = mountMenu();
    expect(wrapper.get(".action-sort").find(".mdi-arrow-down").exists()).toBe(true);
    await wrapper.get(".action-sort").trigger("click");
    await flushPromises();
    expect(document.querySelector('button[data-sort="title"][data-direction="default"] .mdi-arrow-down')).not.toBeNull();
    expect(document.querySelector('button[data-sort="title"][data-direction="reversed"] .mdi-arrow-up')).not.toBeNull();
    await wrapper.setProps({ modelValue: "oldest" });
    expect(wrapper.get(".action-sort").find(".mdi-arrow-up").exists()).toBe(true);
  });
  it("reacts to route-driven direction changes", async () => {
    const wrapper = mountMenu();
    await wrapper.setProps({ modelValue: "oldest" });
    expect(wrapper.vm.isReversed).toBe(true);
    expect(wrapper.get(".action-sort").attributes("aria-label")).toBe("Sort Order: Newest ↑");
  });
  it("exposes row actions and their selected state to assistive technology", async () => {
    const wrapper = mountMenu({ modelValue: "added-asc" });
    await wrapper.get(".action-sort").trigger("click");
    await flushPromises();
    const row = document.querySelector('.v-list-item[data-sort="added"]');
    expect(row.getAttribute("role")).toBe("button");
    expect(row.getAttribute("aria-pressed")).toBe("true");
    expect(document.querySelector('.v-list-item[data-sort="title"]').getAttribute("aria-pressed")).toBe("false");
  });
  it("restores focus after loading and respects a deliberately focused input", async () => {
    const wrapper = mountMenu();
    wrapper.vm.restoreFocus = true;
    await wrapper.setProps({ disabled: true });
    document.body.focus();
    await wrapper.setProps({ disabled: false });
    await flushPromises();
    expect(document.activeElement).toBe(wrapper.get(".action-sort").element);
    const input = document.createElement("input");
    document.body.appendChild(input);
    input.focus();
    wrapper.vm.restoreFocus = true;
    await wrapper.setProps({ disabled: true });
    await wrapper.setProps({ disabled: false });
    await flushPromises();
    expect(document.activeElement).toBe(input);
  });
  it("keeps focus restoration pending across asynchronous route navigation", async () => {
    const wrapper = mountMenu();
    wrapper.vm.choose(wrapper.vm.options[1]);
    await flushPromises();
    expect(wrapper.vm.restoreFocus).toBe(true);
    await wrapper.setProps({ disabled: true });
    wrapper.get(".action-sort").element.blur();
    await wrapper.setProps({ disabled: false });
    await flushPromises();
    expect(document.activeElement).toBe(wrapper.get(".action-sort").element);
    expect(wrapper.vm.restoreFocus).toBe(false);
  });
  it.each(["Enter", " "])("activates an option using the %s key", async (key) => {
    const wrapper = mountMenu();
    await wrapper.get(".action-sort").trigger("click");
    await flushPromises();
    const row = document.querySelector('.v-list-item[data-sort="title"]');
    row.focus();
    row.dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true }));
    await flushPromises();
    expect(wrapper.emitted("update:modelValue")).toEqual([["title"]]);
  });
  it("closes on Escape without changing the sort", async () => {
    const wrapper = mountMenu();
    await wrapper.get(".action-sort").trigger("click");
    await flushPromises();
    expect(document.querySelector(".p-sort-menu__list")).not.toBeNull();
    expect(wrapper.vm.open).toBe(true);
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    await flushPromises();
    expect(wrapper.vm.open).toBe(false);
    expect(wrapper.emitted("update:modelValue")).toBeUndefined();
  });
  it("disables selection while results are loading", () => {
    const wrapper = mountMenu({ disabled: true });
    expect(wrapper.get(".action-sort").attributes("disabled")).toBeDefined();
    wrapper.vm.choose(wrapper.vm.options[1]);
    expect(wrapper.emitted("update:modelValue")).toBeUndefined();
  });
});
