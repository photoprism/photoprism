import { describe, it, expect, vi, afterEach } from "vitest";
import { mount } from "@vue/test-utils";
import { nextTick } from "vue";
import $util from "common/util";
import PNotify from "component/notify.vue";

// notifyStub returns the surface of `this` that onNotify uses.
const notifyStub = () => ({ $config: { test: false }, $util, addSuccessMessage: vi.fn(), isolateParams: PNotify.methods.isolateParams });

describe("component/notify", () => {
  it("capitalizes the first letter of a message", () => {
    const stub = notifyStub();
    PNotify.methods.onNotify.call(stub, "notify.success", { message: "dog added" });
    expect(stub.addSuccessMessage).toHaveBeenCalledWith("Dog added");
  });
  it("isolates string parameters of translated messages", () => {
    const stub = notifyStub();
    PNotify.methods.onNotify.call(stub, "notify.success", { messageId: "One entry added to %s", messageParams: ["رحلة 2026"] });
    expect(stub.addSuccessMessage).toHaveBeenCalledWith("One entry added to \u2068رحلة 2026\u2069");
    expect(PNotify.methods.isolateParams.call(stub, [3, "a"])).toEqual([3, "\u2068a\u2069"]);
    expect(PNotify.methods.isolateParams.call(stub, undefined)).toBeUndefined();
  });
  it("capitalizes the first letter of an isolated name", () => {
    const stub = notifyStub();
    PNotify.methods.onNotify.call(stub, "notify.success", { message: "\u2068dog\u2069 wurde hinzugefügt" });
    expect(stub.addSuccessMessage).toHaveBeenCalledWith("\u2068Dog\u2069 wurde hinzugefügt");
  });

  describe("test mode", () => {
    let wrapper;

    // mountNotify mounts the component with a real transition and the given test mode state.
    const mountNotify = (test) =>
      mount(PNotify, {
        global: {
          mocks: { $config: { test }, $util, $event: { subscribe: vi.fn(), unsubscribe: vi.fn() } },
          stubs: { teleport: true, transition: false },
        },
      });

    afterEach(() => {
      wrapper?.unmount();
      vi.restoreAllMocks();
    });

    it("shows and logs a notification, and removes it without animation", async () => {
      const log = vi.spyOn(console, "log").mockImplementation(() => {});
      wrapper = mountNotify(true);
      wrapper.vm.onNotify("notify.success", { message: "Album created" });
      await nextTick();
      expect(log).toHaveBeenCalledWith("success: album created");
      expect(wrapper.find(".p-notify__text").text()).toBe("Album created");
      expect(wrapper.find(".p-notify").classes()).not.toContain("fade-transition-enter-active");
      await wrapper.find(".p-notify").trigger("click");
      expect(wrapper.find(".p-notify").exists()).toBe(false);
    });
    it("animates a notification and does not log it otherwise", async () => {
      const log = vi.spyOn(console, "log").mockImplementation(() => {});
      wrapper = mountNotify(false);
      wrapper.vm.onNotify("notify.success", { message: "Album created" });
      await nextTick();
      expect(log).not.toHaveBeenCalled();
      expect(wrapper.find(".p-notify__text").text()).toBe("Album created");
      expect(wrapper.find(".p-notify").classes()).toContain("fade-transition-enter-active");
    });
  });
});
