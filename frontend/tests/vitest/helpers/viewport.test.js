import { describe, it, expect, onTestFinished } from "vitest";
import { matchesWidth, setViewportWidth } from "./viewport";
import setup from "../setup";

describe("helpers/viewport", () => {
  describe("matchesWidth", () => {
    it("evaluates min-width and max-width queries", () => {
      expect(matchesWidth("(min-width: 600px)", 600)).toBe(true);
      expect(matchesWidth("(min-width: 600px)", 599)).toBe(false);
      expect(matchesWidth(" (max-width:599.98px) ", 599)).toBe(true);
      expect(matchesWidth("(max-width: 599.98px)", 600)).toBe(false);
    });
    it("returns null for other queries", () => {
      expect(matchesWidth("(prefers-color-scheme: dark)", 500)).toBeNull();
      expect(matchesWidth("(min-width: 40em)", 500)).toBeNull();
      expect(matchesWidth("screen and (min-width: 600px)", 500)).toBeNull();
      expect(matchesWidth(undefined, 500)).toBeNull();
    });
  });
  describe("setViewportWidth", () => {
    it("moves the Vuetify display breakpoints to the width and restores them after the test", () => {
      const display = setup.vuetify.display;
      const initialWidth = window.innerWidth;
      const initialMatchMedia = window.matchMedia;

      // Registered first, so it runs after the helper restored the window.
      onTestFinished(() => {
        expect(window.innerWidth).toBe(initialWidth);
        expect(window.matchMedia).toBe(initialMatchMedia);
        expect(display.width.value).toBe(initialWidth);
      });

      setViewportWidth(display, 375);
      expect(window.innerWidth).toBe(375);
      expect(display.width.value).toBe(375);
      expect(display.xs.value).toBe(true);
      expect(display.smAndDown.value).toBe(true);
      expect(window.matchMedia("(min-width: 600px)").matches).toBe(false);
      expect(window.matchMedia("(prefers-color-scheme: dark)")).toHaveProperty("matches");
    });
  });
});
