import { describe, it, expect } from "vitest";
import { shallowMount, config as VTUConfig } from "@vue/test-utils";
import { reactive } from "vue";
import PViewToggle from "component/view/toggle.vue";
import "../../fixtures";

// mountToggle renders the view toggle for a small or large display.
function mountToggle({ smAndDown = false, props = {}, hover = reactive({ enabled: false }) } = {}) {
  const component = { ...PViewToggle, computed: { ...PViewToggle.computed, $vuetify: () => ({ display: { smAndDown } }) } };
  return shallowMount(component, {
    props: { modelValue: "cards", listView: true, ...props },
    global: {
      renderStubDefaultSlot: true,
      mocks: { $util: { ...(VTUConfig.global.mocks.$util || {}), shouldOpenOnHover: () => hover.enabled } },
      stubs: {
        VMenu: {
          name: "VMenu",
          props: ["openOnHover"],
          data: () => ({ contentEl: document.createElement("div") }),
          template: '<div><slot name="activator" :props="{}" /><slot /></div>',
        },
      },
    },
  });
}

describe("component/view/toggle", () => {
  it("shows a button group with every view on larger displays", () => {
    const wrapper = mountToggle({ props: { modelValue: "list", buttonClass: "ms-1" } });
    const group = wrapper.getComponent({ name: "VBtnToggle" });
    expect(group.props("modelValue")).toBe("list");
    expect(group.classes()).toContain("ms-1");
    expect(wrapper.findAll(".action-view-cards, .action-view-list, .action-view-mosaic")).toHaveLength(3);
    expect(wrapper.find(".action-view").exists()).toBe(false);
  });
  it("shows the current view as a menu button without an arrow on small displays", () => {
    const wrapper = mountToggle({ smAndDown: true, props: { modelValue: "mosaic" } });
    expect(wrapper.findComponent({ name: "VBtnToggle" }).exists()).toBe(false);
    const button = wrapper.get(".action-view");
    expect(button.attributes("icon")).toBe("mdi-view-comfy");
    expect(wrapper.find(".action-view-mosaic").attributes("active")).toBe("true");
    expect(wrapper.find(".action-view-mosaic").attributes("color")).toBe("primary");
    expect(wrapper.find(".action-view-cards").attributes("active")).toBe("false");
  });
  it("can always use the menu with a borderless button", () => {
    const wrapper = mountToggle({ props: { menu: true, border: false } });
    expect(wrapper.findComponent({ name: "VBtnToggle" }).exists()).toBe(false);
    expect(wrapper.get(".action-view").attributes("border")).toBe("false");
    expect(mountToggle({ smAndDown: true }).get(".action-view").attributes("border")).toBe("true");
  });
  it("omits List when the list view is disabled", () => {
    const wrapper = mountToggle({ smAndDown: true, props: { listView: false, modelValue: "mosaic" } });
    expect(wrapper.find(".action-view-list").exists()).toBe(false);
    expect(wrapper.findAll(".action-view-cards, .action-view-mosaic")).toHaveLength(2);
  });
  it("emits the chosen view", async () => {
    const wrapper = mountToggle({ smAndDown: true });
    const item = wrapper.findAllComponents({ name: "VListItem" }).find((c) => c.classes().includes("action-view-list"));
    item.vm.$emit("click");
    expect(wrapper.emitted("update:modelValue")).toEqual([["list"]]);
  });
  it("emits the view chosen in the button group", () => {
    const wrapper = mountToggle();
    const button = wrapper.findAllComponents({ name: "VBtn" }).find((c) => c.classes().includes("action-view-mosaic"));
    button.vm.$emit("click");
    expect(wrapper.emitted("update:modelValue")).toEqual([["mosaic"]]);
  });
  it("shows the list icon for a list view that is not offered", () => {
    const wrapper = mountToggle({ smAndDown: true, props: { listView: false, modelValue: "list" } });
    expect(wrapper.get(".action-view").attributes("icon")).toBe("mdi-view-list");
  });
  it("makes the content of the closed menu inert", async () => {
    const wrapper = mountToggle({ smAndDown: true, hover: reactive({ enabled: true }) });
    const content = wrapper.vm.$refs.menu.contentEl;
    await wrapper.setData({ open: true });
    expect(content.inert).not.toBe(true);
    await wrapper.setData({ open: false });
    expect(content.inert).toBe(true);
  });
  it("updates the menu hover preference without remounting", async () => {
    const hover = reactive({ enabled: false });
    const wrapper = mountToggle({ smAndDown: true, hover });
    const menu = wrapper.findComponent({ name: "VMenu" });
    expect(menu.props("openOnHover")).toBe(false);
    hover.enabled = true;
    await wrapper.vm.$nextTick();
    expect(menu.props("openOnHover")).toBe(true);
  });
});
