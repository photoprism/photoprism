import { describe, it, expect, afterEach } from "vitest";
import { mount } from "@vue/test-utils";
import PSortRow from "component/sort/row.vue";
import { photoOptions } from "common/sort";

const wrappers = [];
const title = photoOptions("browse").find((item) => item.value === "title");

// mountRow mounts one sort row for the Title option.
function mountRow(modelValue) {
  const wrapper = mount(PSortRow, { attachTo: document.body, props: { item: title, modelValue } });
  wrappers.push(wrapper);
  return wrapper;
}

afterEach(() => {
  wrappers.splice(0).forEach((wrapper) => wrapper.unmount());
  document.body.innerHTML = "";
});

describe("sort row", () => {
  it("emits the name without and the arrows with a direction", async () => {
    const wrapper = mountRow("newest");
    await wrapper.get('.v-list-item[data-sort="title"]').trigger("click");
    await wrapper.get('button[data-direction="reversed"]').trigger("click");
    await wrapper.get('button[data-direction="default"]').trigger("click");
    expect(wrapper.emitted("choose")).toEqual([[], [true], [false]]);
  });
  it("labels each arrow with the order it selects and marks the current one", () => {
    const wrapper = mountRow("title-desc");
    const reversed = wrapper.get('button[data-direction="reversed"]');
    const natural = wrapper.get('button[data-direction="default"]');
    expect(reversed.attributes("aria-label")).toBe("Sort Order: Title ↑");
    expect(natural.attributes("aria-label")).toBe("Sort Order: Title ↓");
    expect(reversed.attributes("aria-pressed")).toBe("true");
    expect(natural.attributes("aria-pressed")).toBe("false");
    expect(reversed.find(".mdi-arrow-up").exists()).toBe(true);
    expect(wrapper.classes()).toContain("action-menu__row--active");
  });
  it("shows the SQL direction for an option whose default is descending", () => {
    const size = photoOptions("browse").find((item) => item.value === "size");
    const wrapper = mount(PSortRow, { attachTo: document.body, props: { item: size, modelValue: "size" } });
    wrappers.push(wrapper);
    const [up, down] = wrapper.findAll("button");
    expect(up.find(".mdi-arrow-up").exists()).toBe(true);
    expect(up.attributes("data-direction")).toBe("default");
    expect(up.attributes("aria-pressed")).toBe("true");
    expect(up.attributes("aria-label")).toBe("Sort Order: File Size ↑");
    expect(down.find(".mdi-arrow-down").exists()).toBe(true);
    expect(down.attributes("data-direction")).toBe("reversed");
    expect(down.attributes("aria-label")).toBe("Sort Order: File Size ↓");
  });
  it("puts up before down for an option whose default is ascending", () => {
    const [up, down] = mountRow("title").findAll("button");
    expect(up.find(".mdi-arrow-up").exists()).toBe(true);
    expect(up.attributes("data-direction")).toBe("reversed");
    expect(down.find(".mdi-arrow-down").exists()).toBe(true);
    expect(down.attributes("data-direction")).toBe("default");
  });
  it("has no arrows for an option without a direction", () => {
    const wrapper = mount(PSortRow, { attachTo: document.body, props: { item: { value: "random", text: "random" }, modelValue: "random" } });
    wrappers.push(wrapper);
    expect(wrapper.findAll("button")).toHaveLength(0);
  });
  it("is inactive for another option", () => {
    const wrapper = mountRow("newest");
    expect(wrapper.classes()).not.toContain("action-menu__row--active");
    expect(wrapper.get('.v-list-item[data-sort="title"]').attributes("aria-pressed")).toBe("false");
  });
});
