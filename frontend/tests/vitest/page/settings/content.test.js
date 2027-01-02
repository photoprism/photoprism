import { describe, it, expect, vi } from "vitest";
import { shallowMount, flushPromises } from "@vue/test-utils";
import { Mock } from "../../fixtures";
import PSettingsContent from "page/settings/content.vue";

const sources = ["title", "caption", "subject", "keywords"];

// mountContent mounts the page with all label sources enabled.
const mountContent = (isSuperAdmin) => {
  const settings = {
    features: { download: true },
    index: {},
    stack: {},
    labels: { sources: { title: true, caption: true, subject: true, keywords: true } },
    search: {},
    download: {},
  };

  return shallowMount(PSettingsContent, {
    global: {
      renderStubDefaultSlot: true,
      mocks: {
        $config: {
          isDemo: () => false,
          get: () => false,
          loading: () => false,
          load: () => Promise.resolve(),
          getSettings: () => JSON.parse(JSON.stringify(settings)),
          setSettings: vi.fn(),
          values: {},
        },
        $session: {
          getUser: () => ({ Role: "admin" }),
          isAdmin: () => true,
          isSuperAdmin: () => isSuperAdmin,
        },
        $event: { subscribe: vi.fn(), unsubscribe: vi.fn() },
        $notify: { blockUI: vi.fn(), unblockUI: vi.fn(), success: vi.fn() },
        $gettext: (s) => s,
      },
    },
  });
};

describe("page/settings/content", () => {
  it("shows the label sources to super admins", async () => {
    const wrapper = mountContent(true);
    await flushPromises();
    const inputs = wrapper.findAll("[class*='input-labels-']");
    expect(inputs.map((input) => input.attributes("label"))).toEqual(["Title", "Caption", "Subject", "Keywords"]);
    expect(inputs.every((input) => input.attributes("hint")?.startsWith("Assign existing labels"))).toBe(true);
    wrapper.unmount();
  });
  it("hides the label sources from other users", async () => {
    const wrapper = mountContent(false);
    await flushPromises();
    expect(wrapper.findAll("[class*='input-labels-']")).toHaveLength(0);
    expect(wrapper.findAll(".input-search-titles")).toHaveLength(1);
    wrapper.unmount();
  });
  it.each(sources)("saves the label source %s", async (key) => {
    Mock.resetHistory();
    Mock.onPost("api/v1/settings").replyOnce((request) => [200, JSON.parse(request.data)]);
    const wrapper = mountContent(true);
    await flushPromises();
    wrapper.findComponent(`.input-labels-${key}`).vm.$emit("update:modelValue", false);
    await flushPromises();
    expect(Mock.history.post).toHaveLength(1);
    const expected = Object.fromEntries(sources.map((source) => [source, source !== key]));
    expect(JSON.parse(Mock.history.post[0].data)).toEqual({ labels: { sources: expected } });
    wrapper.unmount();
  });
});
