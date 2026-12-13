import { describe, it, expect, vi } from "vitest";
import { shallowMount } from "@vue/test-utils";
import PShareDialog from "component/share/dialog.vue";

// mountShareDialog mounts the share dialog with the given Services feature state.
function mountShareDialog(services) {
  return shallowMount(PShareDialog, {
    props: {
      visible: false,
      model: {
        modelName: () => "Album",
        links: vi.fn().mockResolvedValue({ count: 0, models: [] }),
      },
    },
    global: {
      renderStubDefaultSlot: true,
      mocks: {
        $config: {
          feature: (name) => (name === "services" ? services : true),
        },
        $gettext: (msg) => msg,
        $isRtl: false,
      },
    },
  });
}

describe("component/share/dialog", () => {
  it("offers WebDAV upload while services are enabled", () => {
    const wrapper = mountShareDialog(true);
    expect(wrapper.find(".action-webdav").exists()).toBe(true);
    expect(wrapper.text()).toContain("upload files directly to WebDAV servers");
    expect(wrapper.find(".action-close").exists()).toBe(true);
    wrapper.unmount();
  });

  it("hides WebDAV upload while services are disabled", () => {
    const wrapper = mountShareDialog(false);
    expect(wrapper.find(".action-webdav").exists()).toBe(false);
    expect(wrapper.text()).not.toContain("upload files directly to WebDAV servers");
    expect(wrapper.find(".action-close").exists()).toBe(true);
    wrapper.unmount();
  });

  it("does not emit upload while services are disabled", () => {
    const disabled = mountShareDialog(false);
    disabled.vm.upload();
    expect(disabled.emitted("upload")).toBeUndefined();
    disabled.unmount();

    const enabled = mountShareDialog(true);
    enabled.vm.upload();
    expect(enabled.emitted("upload")).toHaveLength(1);
    enabled.unmount();
  });
});
