import { describe, it, expect, beforeEach, afterEach } from "vitest";
import { createVuetify } from "vuetify";

import * as themes from "../../../src/options/themes";

import { customDark, customLight } from "../helpers/themes";

describe("options/themes", () => {
  beforeEach(() => {
    themes.SetOptions([
      {
        text: "Default",
        value: "default",
        disabled: false,
      },
    ]);

    themes.Set("default", {
      name: "default",
      title: "Default",
      colors: {},
      variables: {},
    });
  });

  it("assigns multiple themes and enforces forced theme", () => {
    const forcedTheme = {
      name: "forced",
      title: "Forced",
      force: true,
      colors: { background: "#000000" },
      variables: {},
    };

    const optionalTheme = {
      name: "optional",
      title: "Optional",
      colors: { background: "#ffffff" },
      variables: {},
    };

    themes.Assign([optionalTheme, forcedTheme]);

    const available = themes.Options();
    expect(available).toHaveLength(1);
    expect(available[0].value).toBe("forced");

    const forced = themes.Get("default", true);
    expect(forced.name).toBe("forced");
    expect(forced.colors.background).toBe("#000000");
  });

  it("does not add duplicate entries when Assign is called multiple times", () => {
    const theme = {
      name: "example",
      title: "Example",
      colors: { background: "#123456" },
      variables: {},
    };

    themes.Assign([theme]);
    themes.Assign([theme]);

    const available = themes.Options();
    expect(available.findIndex((option) => option.value === "example")).toBeGreaterThan(-1);
    const filtered = available.filter((option) => option?.value === "example");
    expect(filtered).toHaveLength(1);
  });

  it("returns all themes as a plain object keyed by name", () => {
    const all = themes.All();
    expect(Array.isArray(all)).toBe(false);
    expect(Object.getPrototypeOf(all)).toBe(Object.prototype);
    expect(all.default).toBeDefined();
    expect(all.default.dark).toBe(false);
    expect(Object.keys(all.default.colors).length).toBeGreaterThan(0);
  });

  afterEach(() => {
    themes.Remove(customDark.name);
    themes.Remove(customLight.name);
  });

  it("fills in what Vuetify 4 adds for custom themes written for Vuetify 3", () => {
    themes.Assign([customDark]);
    themes.Set(customLight.name, customLight);

    const dark = themes.Get("custom-dark");
    expect(dark.dark).toBe(true);
    expect(dark.colors.background).toBe("#2c2d2f");
    expect(dark.variables["btn-height"]).toBe("34px");
    expect(dark.variables["theme-on-dark"]).toBeDefined();
    expect(dark.variables["theme-on-light"]).toBeDefined();

    const light = themes.Get("custom-light");
    expect(light.dark).toBe(false);
    expect(light.colors.primary).toBe("#788195");
    expect(light.variables["theme-on-dark"]).toBeDefined();
    expect(light.variables["theme-on-light"]).toBeDefined();
  });

  it("builds Vuetify 4 themes from custom themes written for Vuetify 3", () => {
    themes.Assign([customDark]);
    themes.Set(customLight.name, customLight);

    const vuetify = createVuetify({ theme: { defaultTheme: "custom-dark", themes: themes.All(), variations: themes.variations } });
    const computed = vuetify.theme.computedThemes.value;

    // Vuetify derives each on-* color a theme leaves out; building the style sheet parses every color.
    expect(computed["custom-dark"].colors["on-primary"]).toMatch(/^#([0-9a-f]{3}|[0-9a-f]{6})$/i);
    expect(computed["custom-light"].colors["on-background"]).toMatch(/^#([0-9a-f]{3}|[0-9a-f]{6})$/i);
    expect(computed["custom-light"].colors["on-card"]).toMatch(/^#([0-9a-f]{3}|[0-9a-f]{6})$/i);
    expect(computed["custom-dark"].colors["on-surface"]).toBe("#ffffff");
    expect(vuetify.theme.styles.value).toContain(".v-theme--custom-light");
  });

  it("keeps the Nordic muted and notification text at 4.5:1", () => {
    const rgb = (hex) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));
    const mix = (fg, bg, alpha) => fg.map((c, i) => alpha * c + (1 - alpha) * bg[i]);
    const luminance = (c) => {
      const [r, g, b] = c.map((v) => (v / 255 <= 0.03928 ? v / 255 / 12.92 : ((v / 255 + 0.055) / 1.055) ** 2.4));
      return 0.2126 * r + 0.7152 * g + 0.0722 * b;
    };
    const contrast = (a, b) => {
      const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
      return (hi + 0.05) / (lo + 0.05);
    };
    const { colors, variables } = themes.Get("nordic");
    const textSurfaces = ["background", "surface", "card", "table", "secondary", "navigation", "selected"];

    for (const name of textSurfaces) {
      const bg = rgb(colors[name]);
      const muted = mix(rgb(colors["on-surface"]), bg, variables["medium-emphasis-opacity"]);
      expect(contrast(muted, bg), name).toBeGreaterThanOrEqual(4.5);
    }

    const page = rgb(colors.background);
    const hint = mix(rgb(colors["on-background"]), page, variables["medium-emphasis-opacity"]);
    expect(contrast(hint, page), "on-background").toBeGreaterThanOrEqual(4.5);

    // Snackbars tint the page with the notification color at the alpha set in css/notify.css.
    for (const [name, alpha] of [["success", 0.36], ["info", 0.36], ["warning", 0.4], ["error", 0.42]]) {
      for (const page of ["background", "surface"]) {
        const bg = mix(rgb(colors[name]), rgb(colors[page]), alpha);
        expect(contrast(rgb(colors["on-" + name]), bg), `${name} on ${page}`).toBeGreaterThanOrEqual(4.5);
      }
    }
  });
});
