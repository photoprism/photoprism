import { describe, it, expect } from "vitest";
import { createRequire } from "node:module";
import path from "node:path";
import { pathToFileURL } from "node:url";
import postcss from "postcss";
import * as sass from "sass-embedded";

const require = createRequire(import.meta.url);
const vuetifyDir = path.dirname(require.resolve("vuetify/package.json"));
const settingsUrl = pathToFileURL(path.resolve(import.meta.dirname, "../../../src/css/vuetify/settings.scss"));

// vuetifyImporter resolves the Vuetify Sass entry points the way vite-plugin-vuetify does.
const vuetifyImporter = {
  findFileUrl(url) {
    if (url === "vuetify/settings") {
      return pathToFileURL(path.join(vuetifyDir, "_settings.scss"));
    } else if (url.startsWith("vuetify/lib/")) {
      return pathToFileURL(path.join(vuetifyDir, url.slice("vuetify/".length)));
    }
    return null;
  },
};

// compileComponent compiles a Vuetify component style sheet with the app's Sass settings.
async function compileComponent(name) {
  const source = `@use "${settingsUrl}";\n@use "vuetify/lib/components/${name}/${name}.sass";`;
  const result = await sass.compileStringAsync(source, { importers: [vuetifyImporter] });
  return result.css;
}

// declarationOf returns the first value of a property in a rule whose selector list contains the selector.
function declarationOf(css, selector, prop) {
  let value;
  postcss.parse(css).walkRules((rule) => {
    if (value === undefined && rule.selectors.includes(selector)) {
      rule.walkDecls(prop, (decl) => {
        value ??= decl.value;
      });
    }
  });
  return value;
}

describe("vuetify/settings.scss", () => {
  it("keeps progress bar tracks on the theme's border opacity", async () => {
    const css = await compileComponent("VProgressLinear");
    expect(declarationOf(css, ".v-progress-linear__background", "opacity")).toBe("var(--v-border-opacity)");
    expect(declarationOf(css, ".v-progress-linear__wavy > .v-progress-linear__track", "opacity")).toBe("var(--v-border-opacity)");
  });
  it("keeps the progress circle underlay on the theme's border opacity", async () => {
    const css = await compileComponent("VProgressCircular");
    expect(declarationOf(css, ".v-progress-circular__underlay", "color")).toBe("rgba(var(--v-border-color), var(--v-border-opacity))");
  });
  it("keeps the data table sort badge on the theme's border opacity", async () => {
    const css = await compileComponent("VDataTable");
    expect(declarationOf(css, ".v-data-table-header__sort-badge", "background")).toBe("rgba(var(--v-border-color), var(--v-border-opacity))");
  });
});
