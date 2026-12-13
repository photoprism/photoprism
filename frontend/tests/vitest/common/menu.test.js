import { describe, it, expect } from "vitest";
import { inertWhenClosed } from "common/menu";

describe("common/menu", () => {
  describe("inertWhenClosed", () => {
    it("makes the content of a closed menu inert", () => {
      const menu = { contentEl: document.createElement("div") };
      inertWhenClosed(menu, false);
      expect(menu.contentEl.inert).toBe(true);
    });
    it("leaves the content of an open menu interactive", () => {
      const menu = { contentEl: document.createElement("div") };
      inertWhenClosed(menu, true);
      expect(menu.contentEl.inert).not.toBe(true);
    });
    it("ignores a menu without rendered content", () => {
      expect(() => inertWhenClosed(undefined, false)).not.toThrow();
      expect(() => inertWhenClosed({ contentEl: undefined }, false)).not.toThrow();
    });
  });
});
