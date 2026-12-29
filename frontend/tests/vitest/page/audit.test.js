import { describe, it, expect, vi } from "vitest";
import { mount } from "@vue/test-utils";
// Relative paths, since editions replace these files.
import PPageAudit from "../../../src/page/audit.vue";
import PLightboxSidebarExtra from "../../../src/component/lightbox/sidebar/extra.vue";
import PNavigationExtra from "../../../src/component/navigation/extra.vue";

describe("page/audit", () => {
  it("redirects to the default route", () => {
    const replace = vi.fn();
    mount(PPageAudit, { global: { mocks: { $router: { replace }, $session: { getDefaultRoute: () => "albums" }, $view: { enter: vi.fn(), leave: vi.fn() } } } });
    expect(replace).toHaveBeenCalledWith({ name: "albums" });
  });
});

describe("component/navigation/extra", () => {
  it.each([{}, { mini: true }, { menu: true }, { sub: true }])("renders nothing with %j", (props) => {
    expect(mount(PNavigationExtra, { props }).text()).toBe("");
    expect(mount(PNavigationExtra, { props }).findAll("*").length).toBe(0);
  });
});

describe("component/lightbox/sidebar/extra", () => {
  it("renders nothing", () => {
    expect(mount(PLightboxSidebarExtra, { props: { uid: "ps6sg6be2lvl0yh7" } }).findAll("*").length).toBe(0);
  });
});
