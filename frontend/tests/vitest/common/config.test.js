import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import "../fixtures";
import Config from "common/config";
import StorageShim from "node-storage-shim";
import * as themes from "options/themes";
import * as options from "options/options";

const defaultConfig = new Config(new StorageShim(), window.__CONFIG__);

const createTestConfig = () => {
  const values = JSON.parse(JSON.stringify(window.__CONFIG__));
  return new Config(new StorageShim(), values);
};

const resetThemesToDefault = () => {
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
};

describe("common/config", () => {
  beforeEach(() => {
    resetThemesToDefault();
  });

  afterEach(() => {
    resetThemesToDefault();
  });
  it("should get all config values", () => {
    const storage = new StorageShim();
    const values = { siteTitle: "Foo", name: "testConfig", year: "2300" };

    const cfg = new Config(storage, values);
    const result = cfg.getValues();
    expect(result.name).toBe("testConfig");
  });

  it("should set multiple config values", () => {
    const storage = new StorageShim();
    const values = {
      siteTitle: "Foo",
      country: "Germany",
      city: "Hamburg",
      settings: { ui: { language: "de", theme: "default" } },
    };
    const newValues = {
      siteTitle: "Foo",
      new: "xxx",
      city: "Berlin",
      debug: true,
      settings: { ui: { language: "en", theme: "lavender" } },
    };
    const cfg = new Config(storage, values);
    expect(cfg.values.settings.ui.theme).toBe("default");
    expect(cfg.values.settings.ui.language).toBe("de");
    expect(cfg.values.new).toBeUndefined();
    expect(cfg.values.city).toBe("Hamburg");
    cfg.setValues();
    expect(cfg.values.new).toBeUndefined();
    expect(cfg.values.city).toBe("Hamburg");
    cfg.setValues(newValues);
    const result = cfg.getValues();
    expect(result.city).toBe("Berlin");
    expect(result.new).toBe("xxx");
    expect(result.country).toBe("Germany");
    expect(cfg.values.settings.ui.theme).toBe("lavender");
    expect(cfg.values.settings.ui.language).toBe("en");
  });

  it("should apply the server-configured default locale", () => {
    const original = options.DefaultLocale;

    try {
      const cfg = new Config(new StorageShim(), { siteTitle: "Test" });
      expect(options.DefaultLocale).toBe(original);
      cfg.setValues({ defaultLocale: "de" });
      expect(options.DefaultLocale).toBe("de");
    } finally {
      options.SetDefaultLocale(original);
    }
  });

  it("should test constructor with empty values", () => {
    const storage = new StorageShim();
    const values = {};
    const config = new Config(storage, values);
    expect(config.debug).toBe(true);
    expect(config.demo).toBe(false);
    expect(config.frontendUri).toBe("/library");
    expect(config.loginUri).toBe("/library/login");
    expect(config.apiUri).toBe("/api/v1");
  });

  it("derives login uri from configured frontend uri", () => {
    const storage = new StorageShim();
    const values = {
      siteTitle: "Foo",
      baseUri: "/portal",
      frontendUri: "/portal/",
    };

    const config = new Config(storage, values);
    expect(config.frontendUri).toBe("/portal");
    expect(config.loginUri).toBe("/portal/login");
  });

  it("uses base uri fallback when frontend uri is missing", () => {
    const storage = new StorageShim();
    const values = {
      siteTitle: "Foo",
      baseUri: "/portal",
    };

    const config = new Config(storage, values);
    expect(config.frontendUri).toBe("/portal/library");
    expect(config.loginUri).toBe("/portal/library/login");
  });

  it("themeAssetUri resolves a bare basename into the theme dir", () => {
    const config = new Config(new StorageShim(), { siteTitle: "Foo", baseUri: "/i/pro-1" });
    expect(config.themeAssetUri("logo.svg")).toBe("/i/pro-1/_theme/logo.svg");
    expect(config.themeAssetUri("icons/logo.svg")).toBe("/i/pro-1/_theme/icons/logo.svg");
  });

  it("themeAssetUri resolves a bare basename without a base uri", () => {
    const config = new Config(new StorageShim(), { siteTitle: "Foo" });
    expect(config.themeAssetUri("logo.svg")).toBe("/_theme/logo.svg");
  });

  it("themeAssetUri still prefixes a root-relative theme path with the base uri", () => {
    const config = new Config(new StorageShim(), { siteTitle: "Foo", baseUri: "/i/pro-1" });
    expect(config.themeAssetUri("/_theme/logo.svg")).toBe("/i/pro-1/_theme/logo.svg");
  });

  it("themeAssetUri returns the path unchanged without a base uri", () => {
    const config = new Config(new StorageShim(), { siteTitle: "Foo" });
    expect(config.themeAssetUri("/_theme/logo.svg")).toBe("/_theme/logo.svg");
  });

  it("themeAssetUri leaves absolute, protocol-relative, data, already-prefixed, and empty paths alone", () => {
    const config = new Config(new StorageShim(), { siteTitle: "Foo", baseUri: "/i/pro-1" });
    expect(config.themeAssetUri("https://cdn.example.com/logo.svg")).toBe("https://cdn.example.com/logo.svg");
    expect(config.themeAssetUri("//cdn.example.com/logo.svg")).toBe("//cdn.example.com/logo.svg");
    expect(config.themeAssetUri("data:image/svg+xml;base64,AAAA")).toBe("data:image/svg+xml;base64,AAAA");
    expect(config.themeAssetUri("/i/pro-1/_theme/logo.svg")).toBe("/i/pro-1/_theme/logo.svg");
    expect(config.themeAssetUri("")).toBe("");
  });

  it("getIcon resolves a theme-provided basename icon against the base uri", () => {
    const config = new Config(new StorageShim(), {
      siteTitle: "Foo",
      baseUri: "/i/pro-1",
      settings: { ui: { theme: "branded" } },
    });
    themes.Set("branded", { name: "branded", title: "Branded", colors: {}, variables: { icon: "logo.svg" } });
    config.setTheme("branded");
    expect(config.getIcon()).toBe("/i/pro-1/_theme/logo.svg");
  });

  it("getIcon still resolves a legacy /_theme path-style icon", () => {
    const config = new Config(new StorageShim(), {
      siteTitle: "Foo",
      baseUri: "/i/pro-1",
      settings: { ui: { theme: "legacy" } },
    });
    themes.Set("legacy", { name: "legacy", title: "Legacy", colors: {}, variables: { icon: "/_theme/logo.svg" } });
    config.setTheme("legacy");
    expect(config.getIcon()).toBe("/i/pro-1/_theme/logo.svg");
  });

  it("getIcon resolves a built-in appIcon name against the static uri", () => {
    const config = new Config(new StorageShim(), { siteTitle: "Foo", baseUri: "/i/pro-1", appIcon: "bloom" });
    expect(config.getIcon()).toBe("/i/pro-1/static/icons/bloom.svg");
  });

  it("getIcon resolves each selectable app-icon variant to its static svg", () => {
    ["app", "crisp", "mint", "bold", "square", "bloom", "flower", "ring", "glass", "neon", "rainbow"].forEach((name) => {
      const config = new Config(new StorageShim(), { siteTitle: "Foo", appIcon: name });
      expect(config.getIcon()).toBe(`/static/icons/${name}.svg`);
    });
  });

  it("getIcon falls back to the logo for an empty, logo, or unsafe app-icon name", () => {
    expect(new Config(new StorageShim(), { siteTitle: "Foo", appIcon: "logo" }).getIcon()).toBe("/static/icons/logo.svg");
    expect(new Config(new StorageShim(), { siteTitle: "Foo", appIcon: "../secret" }).getIcon()).toBe("/static/icons/logo.svg");
    expect(new Config(new StorageShim(), { siteTitle: "Foo" }).getIcon()).toBe("/static/icons/logo.svg");
  });

  it("getIcon prefers a theme-provided icon over the appIcon setting", () => {
    const config = new Config(new StorageShim(), {
      siteTitle: "Foo",
      baseUri: "/i/pro-1",
      appIcon: "bloom",
      settings: { ui: { theme: "branded-icon" } },
    });
    themes.Set("branded-icon", { name: "branded-icon", title: "Branded", colors: {}, variables: { icon: "logo.svg" } });
    config.setTheme("branded-icon");
    expect(config.getIcon()).toBe("/i/pro-1/_theme/logo.svg");
  });

  it("should store values", () => {
    const storage = new StorageShim();
    const values = { siteTitle: "Foo", country: "Germany", city: "Hamburg" };
    const config = new Config(storage, values);
    expect(config.storage["config"]).toBe(null);
    config.storeValues();
    const expected = '{"siteTitle":"Foo","country":"Germany","city":"Hamburg"}';
    expect(config.storage["config"]).toBe(expected);
  });

  it("should return the develop feature flag value", () => {
    expect(defaultConfig.featDevelop()).toBe(true);
  });

  it("should return the experimental feature flag value", () => {
    expect(defaultConfig.featExperimental()).toBe(true);
  });

  it("should return the preview feature flag value", () => {
    expect(defaultConfig.featPreview()).toBe(true);
  });

  it("should set and get single config value", () => {
    const storage = new StorageShim();
    const values = { siteTitle: "Foo", country: "Germany", city: "Hamburg" };

    const config = new Config(storage, values);
    config.set("city", "Berlin");
    const result = config.get("city");
    expect(result).toBe("Berlin");
  });

  it("should return app about", () => {
    expect(defaultConfig.getAbout()).toBe("PhotoPrism® CE");
  });

  it("honors forced themes when setting theme", () => {
    const storage = new StorageShim();
    const cfg = new Config(storage, {
      settings: {
        ui: {
          theme: "default",
        },
      },
    });

    const forcedTheme = {
      name: "portal-forced",
      title: "Portal Forced",
      force: true,
      colors: { background: "#111111" },
      variables: {},
    };

    themes.Assign([forcedTheme]);

    cfg.setTheme("default");

    expect(cfg.themeName).toBe("portal-forced");
    expect(cfg.theme.colors.background).toBe("#111111");
  });

  it("should return app edition", () => {
    expect(defaultConfig.getEdition()).toBe("ce");
  });

  it("should return settings", () => {
    const result = defaultConfig.getSettings();
    expect(result.ui.theme).toBe("default");
    expect(result.ui.language).toBe("en");
  });

  it("should return feature", () => {
    expect(defaultConfig.feature("places")).toBe(true);
    expect(defaultConfig.feature("download")).toBe(true);
  });

  it("featAppPasswords mirrors the appPasswords feature flag", () => {
    const cfg = createTestConfig();
    const settings = JSON.parse(JSON.stringify(cfg.getSettings()));
    settings.features = { ...settings.features, appPasswords: true };
    cfg.set("settings", settings);
    expect(cfg.featAppPasswords()).toBe(true);
    settings.features = { ...settings.features, appPasswords: false };
    cfg.set("settings", settings);
    expect(cfg.featAppPasswords()).toBe(false);
  });

  it("featOAuthApps follows the oauthApps value", () => {
    const cfg = createTestConfig();
    cfg.set("oauthApps", true);
    expect(cfg.featOAuthApps()).toBe(true);
    cfg.set("oauthApps", false);
    expect(cfg.featOAuthApps()).toBe(false);
  });

  describe("allowAudit", () => {
    it.each([
      [{ view: true }, true, false, true],
      [{ full_access: true }, true, false, true],
      [{ search: true }, true, false, false],
      [undefined, true, false, false],
      [{ view: true }, false, false, false],
      [{ view: true }, undefined, false, false],
      [{ view: true }, true, true, false],
    ])("with the permissions %j, feature %j, and public mode %j returns %j", (audit, feature, isPublic, expected) => {
      const cfg = createTestConfig();
      const settings = JSON.parse(JSON.stringify(cfg.getSettings()));
      settings.features = { ...settings.features, audit: feature };
      cfg.set("settings", settings);
      cfg.set("acl", { audit });
      cfg.set("public", isPublic);
      expect(cfg.allowAudit()).toBe(expected);
    });
  });

  describe("allowAlbumChanges", () => {
    const albumConfig = (features, albums) => {
      const cfg = createTestConfig();
      const settings = JSON.parse(JSON.stringify(cfg.getSettings()));
      settings.features = { ...settings.features, ...features };
      cfg.set("settings", settings);
      cfg.set("acl", { albums });
      return cfg;
    };

    it("allows changes with search and create or upload", () => {
      expect(albumConfig({ albums: true }, { search: true, create: true }).allowAlbumChanges()).toBe(true);
      expect(albumConfig({ albums: true }, { search: true, upload: true }).allowAlbumChanges()).toBe(true);
      expect(albumConfig({ albums: true }, { full_access: true }).allowAlbumChanges()).toBe(true);
    });

    it("refuses changes without the feature, search, or a change permission", () => {
      expect(albumConfig({ albums: false }, { full_access: true }).allowAlbumChanges()).toBe(false);
      expect(albumConfig({ albums: true }, { create: true, upload: true }).allowAlbumChanges()).toBe(false);
      expect(albumConfig({ albums: true }, { search: true, update: true, manage: true }).allowAlbumChanges()).toBe(false);
      expect(albumConfig({ albums: true }, undefined).allowAlbumChanges()).toBe(false);
    });
  });

  it("returns albums when library access is restricted", () => {
    const cfg = createTestConfig();
    const settings = JSON.parse(JSON.stringify(cfg.getSettings()));
    settings.features = {
      ...settings.features,
      search: true,
      albums: true,
      settings: true,
    };
    cfg.set("settings", settings);
    cfg.set("acl", {
      photos: { full_access: false, access_library: false },
      albums: { full_access: false, view: true },
      settings: { full_access: false, update: false },
    });

    expect(cfg.getDefaultRoute()).toBe("albums");
  });

  it("returns settings when library and albums are unavailable", () => {
    const cfg = createTestConfig();
    const settings = JSON.parse(JSON.stringify(cfg.getSettings()));
    settings.features = {
      ...settings.features,
      search: true,
      albums: false,
      settings: true,
    };
    cfg.set("settings", settings);
    cfg.set("acl", {
      photos: { full_access: false, access_library: false },
      albums: { full_access: false, view: false },
      settings: { full_access: false, update: false },
    });

    expect(cfg.getDefaultRoute()).toBe("settings");
  });

  it("honors settings start page when permitted", () => {
    const cfg = createTestConfig();
    const settings = JSON.parse(JSON.stringify(cfg.getSettings()));
    settings.ui = {
      ...settings.ui,
      startPage: "settings",
    };
    settings.features = {
      ...settings.features,
      search: true,
      settings: true,
    };
    cfg.set("settings", settings);
    cfg.set("acl", {
      photos: { full_access: false, access_library: true },
      settings: { full_access: false, update: true },
    });

    expect(cfg.getDefaultRoute()).toBe("settings");
  });

  it("falls back to default route when settings feature is disabled", () => {
    const cfg = createTestConfig();
    const settings = JSON.parse(JSON.stringify(cfg.getSettings()));
    settings.ui = {
      ...settings.ui,
      startPage: "settings",
    };
    settings.features = {
      ...settings.features,
      search: true,
      settings: false,
    };
    cfg.set("settings", settings);
    cfg.set("acl", {
      photos: { full_access: false, access_library: true },
      settings: { full_access: false, update: true },
    });

    expect(cfg.getDefaultRoute()).toBe("browse");
  });

  describe("getDefaultRoute with a start page", () => {
    // startPageConfig returns a config for a user who may update settings, with the start page, features, and ACL.
    const startPageConfig = (startPage, features = {}, acl = {}) => {
      const cfg = createTestConfig();
      const settings = JSON.parse(JSON.stringify(cfg.getSettings()));
      settings.ui = { ...settings.ui, startPage };
      settings.features = { ...settings.features, search: true, ...features };
      cfg.set("settings", settings);
      cfg.set("acl", {
        photos: { full_access: false, access_library: true },
        albums: { full_access: false, view: true },
        settings: { full_access: false, update: true },
        ...acl,
      });
      return cfg;
    };

    it.each([
      ["browse", {}, "browse"],
      ["albums", { albums: true }, "albums"],
      ["media", { videos: true }, "media"],
      ["videos", { videos: true }, "media"],
      ["people", { people: true }, "people"],
      ["people", { people: true, edit: false }, "people"],
      ["favorites", { favorites: true }, "favorites"],
      ["places", { places: true }, "places"],
      ["calendar", { calendar: true }, "calendar"],
      ["moments", { moments: true }, "moments"],
      ["labels", { labels: true }, "labels"],
      ["folders", { folders: true }, "folders"],
      ["settings", { settings: true }, "settings"],
    ])("opens the %s start page when its feature is enabled", (startPage, features, route) => {
      expect(startPageConfig(startPage, features).getDefaultRoute()).toBe(route);
    });

    it.each([
      ["albums", { albums: false }],
      ["media", { videos: false }],
      ["videos", { videos: false, library: true }],
      ["people", { people: false, edit: true }],
      ["favorites", { favorites: false }],
      ["places", { places: false }],
      ["calendar", { calendar: false }],
      ["moments", { moments: false }],
      ["labels", { labels: false }],
      ["folders", { folders: false }],
    ])("falls back to the default route for %s when its feature is disabled", (startPage, features) => {
      expect(startPageConfig(startPage, features).getDefaultRoute()).toBe("browse");
    });

    it("ignores the start page if the session may not update settings", () => {
      expect(startPageConfig("media", { videos: true }, { settings: { full_access: false, update: false } }).getDefaultRoute()).toBe("browse");
    });

    it("opens the start page instead of albums for a session without library access", () => {
      const acl = { photos: { full_access: false, access_library: false } };
      expect(startPageConfig("default", { videos: true, albums: true }, acl).getDefaultRoute()).toBe("albums");
      expect(startPageConfig("media", { videos: true, albums: true }, acl).getDefaultRoute()).toBe("media");
      expect(startPageConfig("browse", { search: true, albums: true }, acl).getDefaultRoute()).toBe("browse");
      expect(startPageConfig("browse", { search: false, albums: true }, acl).getDefaultRoute()).toBe("albums");
    });

    it("falls back to the default route for an unknown start page", () => {
      expect(startPageConfig("photos", { albums: true }).getDefaultRoute()).toBe("browse");
    });
  });

  it("should return language locale", () => {
    const cfg = new Config(new StorageShim(), Object.assign({}, window.__CONFIG__));
    expect(cfg.getLanguageLocale()).toBe("en");
  });

  describe("getLanguageLocale", () => {
    const localeConfig = (mode, language) => new Config(new StorageShim(), { siteTitle: "Test", mode, settings: { ui: { language } } });
    const originalUrl = window.location.href;

    afterEach(() => {
      vi.restoreAllMocks();
      window.history.replaceState({}, "", originalUrl);
    });

    it("should use and mirror the browser language", () => {
      vi.spyOn(navigator, "language", "get").mockReturnValue("en-US");
      const cfg = localeConfig("public", "de");
      expect(cfg.getLanguageLocale()).toBe("en");
      expect(cfg.values.settings.ui.language).toBe("en");
      expect(cfg.storage.getItem(cfg.storageKey + ".locale")).toBeFalsy();
    });
    it("should use and mirror the stored locale", () => {
      vi.spyOn(navigator, "language", "get").mockReturnValue("en-US");
      const cfg = localeConfig("public", "de");
      cfg.storage.setItem(cfg.storageKey + ".locale", "fr");
      expect(cfg.getLanguageLocale()).toBe("fr");
      expect(cfg.values.settings.ui.language).toBe("fr");
    });
    it("should mirror the resolved browser locale", () => {
      vi.spyOn(navigator, "language", "get").mockReturnValue("de-AT");
      const cfg = localeConfig("public", "en");
      expect(cfg.getLanguageLocale()).toBe("de");
      expect(cfg.values.settings.ui.language).toBe("de");
    });
    it("should use, store, and mirror the query locale", () => {
      vi.spyOn(navigator, "language", "get").mockReturnValue("en-US");
      window.history.replaceState({}, "", "?locale=fr");
      const cfg = localeConfig("public", "de");
      expect(cfg.getLanguageLocale()).toBe("fr");
      expect(cfg.values.settings.ui.language).toBe("fr");
      expect(cfg.storage.getItem(cfg.storageKey + ".locale")).toBe("fr");
    });
    it("should keep the user language when signed in", () => {
      vi.spyOn(navigator, "language", "get").mockReturnValue("en-US");
      const cfg = localeConfig("user", "de");
      cfg.storage.setItem(cfg.storageKey + ".locale", "fr");
      expect(cfg.getLanguageLocale()).toBe("de");
      expect(cfg.values.settings.ui.language).toBe("de");
    });
    it("should apply the query locale when signed in", () => {
      vi.spyOn(navigator, "language", "get").mockReturnValue("en-US");
      window.history.replaceState({}, "", "?locale=fr");
      const cfg = localeConfig("user", "de");
      expect(cfg.getLanguageLocale()).toBe("fr");
      expect(cfg.values.settings.ui.language).toBe("fr");
      expect(cfg.storage.getItem(cfg.storageKey + ".locale")).toBe("fr");
    });
    it("should not change the user language when signed in", () => {
      vi.spyOn(navigator, "language", "get").mockReturnValue("en-US");
      const cfg = localeConfig("user", "de-AT");
      expect(cfg.getLanguageLocale()).toBe("de");
      expect(cfg.values.settings.ui.language).toBe("de-AT");
    });
    it("should ignore other and invalid query parameters when signed in", () => {
      vi.spyOn(navigator, "language", "get").mockReturnValue("en-US");
      for (const query of ["?q=foo", "?locale=toolong"]) {
        window.history.replaceState({}, "", query);
        const cfg = localeConfig("user", "de");
        expect(cfg.getLanguageLocale()).toBe("de");
        expect(cfg.values.settings.ui.language).toBe("de");
        expect(cfg.storage.getItem(cfg.storageKey + ".locale")).toBeFalsy();
      }
    });
    it("should resolve the ku alias in the query locale", () => {
      window.history.replaceState({}, "", "?locale=ku");
      const cfg = localeConfig("public", "en");
      expect(cfg.getLanguageLocale()).toBe("ckb");
      expect(cfg.values.settings.ui.language).toBe("ckb");
      expect(cfg.storage.getItem(cfg.storageKey + ".locale")).toBe("ckb");
      expect(cfg.getLanguageCode()).toBe("ckb");
    });
    it("should store and mirror the resolved query locale", () => {
      window.history.replaceState({}, "", "?locale=pt-br");
      const cfg = localeConfig("public", "de");
      expect(cfg.getLanguageLocale()).toBe("pt_BR");
      expect(cfg.values.settings.ui.language).toBe("pt_BR");
      expect(cfg.storage.getItem(cfg.storageKey + ".locale")).toBe("pt_BR");
    });
    it("should accept a six-character query locale", () => {
      const originalLocales = window.__LOCALES__;
      window.__LOCALES__ = [
        { text: "English", value: "en" },
        { text: "کوردی", value: "ckb", rtl: true },
        { text: "کوردی (عێراق)", value: "ckb_IQ", rtl: true },
      ];
      try {
        window.history.replaceState({}, "", "?locale=ckb-iq");
        const cfg = localeConfig("public", "en");
        expect(cfg.getLanguageLocale()).toBe("ckb_IQ");
        expect(cfg.getLanguageCode()).toBe("ckb");
        expect(cfg.storage.getItem(cfg.storageKey + ".locale")).toBe("ckb_IQ");
      } finally {
        window.__LOCALES__ = originalLocales;
      }
    });
    it("should format dates in the fallback locale if the browser has no date formats for the language", () => {
      vi.spyOn(navigator, "language", "get").mockReturnValue("en-US");
      const supported = vi.spyOn(Intl.DateTimeFormat, "supportedLocalesOf").mockImplementation((locales) => locales.filter((l) => !["ckb", "ku"].includes(l)));
      expect(localeConfig("user", "ckb").getDateLocale()).toBe("ar");
      expect(localeConfig("user", "ku").getDateLocale()).toBe("ar");
      for (const [language, code] of [["en", "en"], ["de", "de"], ["ar", "ar"], ["fa", "fa"], ["pt_BR", "pt"], ["zh_TW", "zh"]]) {
        expect(localeConfig("user", language).getDateLocale()).toBe(code);
      }
      expect(supported).toHaveBeenCalledWith(["ckb"]);
    });
    it("should format dates in a language without a fallback even if the browser cannot format it", () => {
      vi.spyOn(navigator, "language", "get").mockReturnValue("en-US");
      vi.spyOn(Intl.DateTimeFormat, "supportedLocalesOf").mockReturnValue([]);
      expect(localeConfig("user", "de").getDateLocale()).toBe("de");
      expect(localeConfig("user", "pt_BR").getDateLocale()).toBe("pt");
    });
    it("should format dates in the language if the browser has date formats for it", () => {
      vi.spyOn(navigator, "language", "get").mockReturnValue("en-US");
      vi.spyOn(Intl.DateTimeFormat, "supportedLocalesOf").mockImplementation((locales) => locales);
      expect(localeConfig("user", "ckb").getDateLocale()).toBe("ckb");
    });
    it("should format dates in the language if the browser cannot check its date formats", () => {
      vi.spyOn(navigator, "language", "get").mockReturnValue("en-US");
      vi.spyOn(Intl.DateTimeFormat, "supportedLocalesOf").mockImplementation(() => {
        throw new RangeError("invalid");
      });
      expect(localeConfig("user", "ckb").getDateLocale()).toBe("ckb");
    });
    it("should return the language code of the locale", () => {
      vi.spyOn(navigator, "language", "get").mockReturnValue("en-US");
      expect(localeConfig("user", "pt_BR").getLanguageCode()).toBe("pt");
      expect(localeConfig("user", "zh_TW").getLanguageCode()).toBe("zh");
      expect(localeConfig("user", "ku").getLanguageCode()).toBe("ckb");
      expect(localeConfig("user", "ku").getLanguageLocale()).toBe("ckb");
      expect(localeConfig("user", "ku").isRtl()).toBe(true);
      expect(localeConfig("user", "fil").getLanguageCode()).toBe("en");
      const originalLocales = window.__LOCALES__;
      window.__LOCALES__ = [
        { text: "English", value: "en" },
        { text: "کوردی (عێراق)", value: "ckb_IQ", rtl: true },
      ];
      try {
        expect(localeConfig("user", "ckb_IQ").getLanguageCode()).toBe("ckb");
      } finally {
        window.__LOCALES__ = originalLocales;
      }
    });
    it("should return the browser language without settings", () => {
      vi.spyOn(navigator, "language", "get").mockReturnValue("en-US");
      const cfg = new Config(new StorageShim(), { siteTitle: "Test", mode: "public" });
      expect(cfg.getLanguageLocale()).toBe("en");
      expect(cfg.values.settings).toBeUndefined();
    });
  });

  it("should return user time zone", () => {
    const cfg = new Config(new StorageShim(), Object.assign({}, window.__CONFIG__));
    expect(cfg.getTimeZone()).toBe("Local");
  });

  it("should return supported user time zones and fall back to Local otherwise", () => {
    const cfg = new Config(new StorageShim(), Object.assign({}, window.__CONFIG__));
    const ui = cfg.values.settings.ui;
    const saved = ui.timeZone;

    try {
      for (const zone of ["Europe/Berlin", "America/New_York", "UTC", "GMT", "UTC+1", "UTC-12"]) {
        ui.timeZone = zone;
        expect(cfg.getTimeZone()).toBe(zone);
      }

      for (const zone of ["Nowhere/Zone", "Europe/Berlin\u0000", "", null, 42]) {
        ui.timeZone = zone;
        expect(cfg.getTimeZone()).toBe("Local");
      }
    } finally {
      ui.timeZone = saved;
    }
  });

  it("should return if language is rtl", () => {
    const cfg = new Config(new StorageShim(), Object.assign({}, window.__CONFIG__));
    const result = cfg.isRtl();
    expect(result).toBe(false);
    const newValues = {
      Debug: true,
      siteTitle: "Foo",
      country: "Germany",
      city: "Hamburg",
      settings: {
        ui: {
          language: "he",
        },
      },
    };
    cfg.setValues(newValues);
    const result2 = cfg.isRtl();
    expect(result2).toBe(true);
    const values2 = { siteTitle: "Foo" };
    const storage = new StorageShim();
    const config3 = new Config(storage, values2);
    const result3 = config3.isRtl();
    expect(result3).toBe(false);
    cfg.setLanguage("en");
  });

  it("should return album categories", () => {
    const cfg = new Config(new StorageShim(), Object.assign({}, window.__CONFIG__));
    const result = cfg.albumCategories();
    expect(result[0]).toBe("Animal");
    const newValues = {
      albumCategories: ["Mouse"],
    };
    cfg.setValues(newValues);
    const result2 = cfg.albumCategories();
    expect(result2[0]).toBe("Mouse");
  });

  it("should update counts", () => {
    const cfg = new Config(new StorageShim(), Object.assign({}, window.__CONFIG__));
    expect(cfg.values.count.all).toBe(133);
    expect(cfg.values.count.photos).toBe(132);
    cfg.onCount("add.photos", {
      count: 2,
    });
    expect(cfg.values.count.all).toBe(135);
    expect(cfg.values.count.photos).toBe(134);
    expect(cfg.values.count.videos).toBe(1);
    cfg.onCount("add.videos", {
      count: 1,
    });
    expect(cfg.values.count.all).toBe(136);
    expect(cfg.values.count.videos).toBe(2);
    expect(cfg.values.count.cameras).toBe(6);
    cfg.onCount("add.cameras", {
      count: 3,
    });
    expect(cfg.values.count.all).toBe(136);
    expect(cfg.values.count.cameras).toBe(9);
    expect(cfg.values.count.lenses).toBe(5);
    cfg.onCount("add.lenses", {
      count: 1,
    });
    expect(cfg.values.count.lenses).toBe(6);
    expect(cfg.values.count.countries).toBe(6);
    cfg.onCount("add.countries", {
      count: 2,
    });
    expect(cfg.values.count.countries).toBe(8);
    expect(cfg.values.count.states).toBe(8);
    cfg.onCount("add.states", {
      count: 1,
    });
    expect(cfg.values.count.states).toBe(9);
    expect(cfg.values.count.people).toBe(5);
    cfg.onCount("add.people", {
      count: 4,
    });
    expect(cfg.values.count.people).toBe(9);
    expect(cfg.values.count.places).toBe(17);
    cfg.onCount("add.places", {
      count: 1,
    });
    expect(cfg.values.count.places).toBe(18);
    expect(cfg.values.count.labels).toBe(22);
    cfg.onCount("add.labels", {
      count: 2,
    });
    expect(cfg.values.count.labels).toBe(24);
    expect(cfg.values.count.albums).toBe(2);
    cfg.onCount("add.albums", {
      count: 3,
    });
    expect(cfg.values.count.albums).toBe(5);
    expect(cfg.values.count.moments).toBe(4);
    cfg.onCount("add.moments", {
      count: 1,
    });
    expect(cfg.values.count.moments).toBe(5);
    expect(cfg.values.count.months).toBe(27);
    cfg.onCount("add.months", {
      count: 4,
    });
    expect(cfg.values.count.months).toBe(31);
    expect(cfg.values.count.folders).toBe(23);
    cfg.onCount("add.folders", {
      count: 2,
    });
    expect(cfg.values.count.folders).toBe(25);
    expect(cfg.values.count.files).toBe(136);
    cfg.onCount("add.files", {
      count: 14,
    });
    expect(cfg.values.count.files).toBe(150);
    expect(cfg.values.count.favorites).toBe(1);
    cfg.onCount("add.favorites", {
      count: 4,
    });
    expect(cfg.values.count.favorites).toBe(5);
    expect(cfg.values.count.review).toBe(22);
    cfg.onCount("add.review", {
      count: 1,
    });
    expect(cfg.values.count.all).toBe(135);
    expect(cfg.values.count.review).toBe(23);
    expect(cfg.values.count.private).toBe(0);
    cfg.onCount("add.private", {
      count: 3,
    });
    expect(cfg.values.count.private).toBe(3);
    expect(cfg.values.count.all).toBe(135);
    cfg.onCount("add.photos", {
      count: 4,
    });
    expect(cfg.values.count.all).toBe(139);
  });

  it("should return user interface direction string", async () => {
    const cfg = new Config(new StorageShim(), Object.assign({}, window.__CONFIG__));
    await cfg.setLanguage("en", true);
    expect(document.dir).toBe("ltr");
    expect(cfg.dir()).toBe("ltr");
    expect(cfg.dir(true)).toBe("rtl");
    expect(cfg.dir(false)).toBe("ltr");
    await cfg.setLanguage("he", false);
    expect(document.dir).toBe("ltr");
    await cfg.setLanguage("he", true);
    expect(cfg.dir()).toBe("rtl");
    expect(document.dir).toBe("rtl");
    expect(cfg.dir()).toBe("rtl");
    expect(cfg.dir(true)).toBe("rtl");
    expect(cfg.dir(false)).toBe("ltr");
    await cfg.setLanguage("en", true);
    expect(document.dir).toBe("ltr");
    expect(cfg.dir()).toBe("ltr");
  });

  // A10 contract: isPublic / isDemo / isPortal must return a Boolean for every
  // input shape so that bindings like `:disabled="isDemo"` never pass undefined
  // to a Vuetify Boolean prop. See #4966.
  describe("isPublic / isDemo / isPortal Boolean contract", () => {
    const make = (overrides) => new Config(new StorageShim(), { ...window.__CONFIG__, ...overrides });

    it("return Boolean false when the underlying flag is missing", () => {
      const cfg = make({ public: undefined, demo: undefined, portal: undefined });
      for (const fn of ["isPublic", "isDemo", "isPortal"]) {
        const result = cfg[fn]();
        expect(typeof result, fn).toBe("boolean");
        expect(result, fn).toBe(false);
      }
    });
    it("return Boolean true when the underlying flag is true", () => {
      const cfg = make({ public: true, demo: true, portal: true });
      for (const fn of ["isPublic", "isDemo", "isPortal"]) {
        const result = cfg[fn]();
        expect(typeof result, fn).toBe("boolean");
        expect(result, fn).toBe(true);
      }
    });
    it("return Boolean false when `values` itself is missing", () => {
      const cfg = new Config(new StorageShim(), null);
      for (const fn of ["isPublic", "isDemo", "isPortal"]) {
        const result = cfg[fn]();
        expect(typeof result, fn).toBe("boolean");
        expect(result, fn).toBe(false);
      }
    });
  });

  describe("cluster OIDC accessors", () => {
    const make = (oidc) => new Config(new StorageShim(), { ...window.__CONFIG__, ext: { oidc } });

    it("isClusterOidc reflects the ext.oidc.cluster flag as a Boolean", () => {
      expect(make({ cluster: true }).isClusterOidc()).toBe(true);
      expect(make({ cluster: false }).isClusterOidc()).toBe(false);
      expect(make(undefined).isClusterOidc()).toBe(false);
      expect(new Config(new StorageShim(), null).isClusterOidc()).toBe(false);
    });

    it("oidcLoginUri returns the ext.oidc.loginUri or an empty string", () => {
      expect(make({ loginUri: "/library/api/v1/oidc/login" }).oidcLoginUri()).toBe("/library/api/v1/oidc/login");
      expect(make({}).oidcLoginUri()).toBe("");
      expect(new Config(new StorageShim(), null).oidcLoginUri()).toBe("");
    });

    it("portalLoginUri returns the ext.oidc.portalLoginUri or an empty string", () => {
      expect(make({ portalLoginUri: "https://app.example.com/portal/login" }).portalLoginUri()).toBe("https://app.example.com/portal/login");
      expect(make({}).portalLoginUri()).toBe("");
      expect(new Config(new StorageShim(), null).portalLoginUri()).toBe("");
    });

    it("oidcLogout reflects the ext.oidc.logout flag as a Boolean", () => {
      expect(make({ logout: true }).oidcLogout()).toBe(true);
      expect(make({ logout: false }).oidcLogout()).toBe(false);
      expect(make(undefined).oidcLogout()).toBe(false);
      expect(new Config(new StorageShim(), null).oidcLogout()).toBe(false);
    });
  });

  describe("storage availability", () => {
    const make = (usage) => new Config(new StorageShim(), { ...window.__CONFIG__, usage });

    it("filesQuotaReached returns true only when the files quota is reached or exceeded", () => {
      expect(make({ filesUsedPct: 99 }).filesQuotaReached()).toBe(false);
      expect(make({ filesUsedPct: 100 }).filesQuotaReached()).toBe(true);
      expect(make({ filesUsedPct: 101 }).filesQuotaReached()).toBe(true);
    });
    it("storageLow mirrors the usage.storageLow flag as a Boolean", () => {
      expect(make({ storageLow: true }).storageLow()).toBe(true);
      expect(make({ storageLow: false }).storageLow()).toBe(false);
      expect(make({}).storageLow()).toBe(false);
    });
    it("insufficientStorage is true when either the quota is reached or storage is low", () => {
      expect(make({ filesUsedPct: 50, storageLow: false }).insufficientStorage()).toBe(false);
      expect(make({ filesUsedPct: 100, storageLow: false }).insufficientStorage()).toBe(true);
      expect(make({ filesUsedPct: 50, storageLow: true }).insufficientStorage()).toBe(true);
    });
    it("return Boolean false when usage info is missing", () => {
      const cfg = new Config(new StorageShim(), null);
      for (const fn of ["filesQuotaReached", "storageLow", "insufficientStorage"]) {
        const result = cfg[fn]();
        expect(typeof result, fn).toBe("boolean");
        expect(result, fn).toBe(false);
      }
    });
  });

  describe("setReduceMotion", () => {
    afterEach(() => {
      document.documentElement.classList.remove("reduce-motion");
    });

    it("toggles the reduce-motion class on <html> based on the argument", () => {
      const cfg = createTestConfig();
      cfg.setReduceMotion(true);
      expect(document.documentElement.classList.contains("reduce-motion")).toBe(true);
      cfg.setReduceMotion(false);
      expect(document.documentElement.classList.contains("reduce-motion")).toBe(false);
    });
    it("coerces truthy and falsy values and returns the config instance", () => {
      const cfg = createTestConfig();
      cfg.setReduceMotion("yes");
      expect(document.documentElement.classList.contains("reduce-motion")).toBe(true);
      cfg.setReduceMotion(undefined);
      expect(document.documentElement.classList.contains("reduce-motion")).toBe(false);
      expect(cfg.setReduceMotion(true)).toBe(cfg);
    });
    it("applies the class on construction when settings enable reduced motion", () => {
      const values = JSON.parse(JSON.stringify(window.__CONFIG__));
      values.settings.ui.reduceMotion = true;
      new Config(new StorageShim(), values);
      expect(document.documentElement.classList.contains("reduce-motion")).toBe(true);
    });
    it("updates the class when settings change via setSettings", () => {
      const cfg = createTestConfig();
      const settings = JSON.parse(JSON.stringify(cfg.getSettings()));
      settings.ui.reduceMotion = true;
      cfg.setSettings(settings);
      expect(document.documentElement.classList.contains("reduce-motion")).toBe(true);
      settings.ui.reduceMotion = false;
      cfg.setSettings(settings);
      expect(document.documentElement.classList.contains("reduce-motion")).toBe(false);
    });
  });
});
