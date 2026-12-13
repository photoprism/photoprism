import { describe, it, expect, vi } from "vitest";
import { mount } from "@vue/test-utils";
import { createVuetify } from "vuetify";
import { VDateInput } from "vuetify/components/VDateInput";
import { en } from "vuetify/locale";
import { DateLocales, Messages, Options, VuetifyLocale } from "../../src/locales";
import { $config } from "app/session";

// Vuetify messages left in English because the UI does not render the components that use them.
const untranslatedPaths = [
  "datePicker.ariaLabel.selectDate",
  "monthPicker",
  "timePicker.hour",
  "timePicker.minute",
  "timePicker.second",
  "timePicker.notAllowed",
  "heatmap",
  "rules",
  "command",
  "hotkey",
  "media",
  "colorPicker",
  "rangeSlider",
  "splitBtn",
  "passwordInput",
];

// keyPaths returns the dot-separated paths of all leaf values in a message tree.
function keyPaths(tree, prefix = "") {
  return Object.entries(tree).flatMap(([key, value]) =>
    value && typeof value === "object" ? keyPaths(value, `${prefix}${key}.`) : [`${prefix}${key}`]
  );
}

// valueAt returns the value at a dot-separated path.
function valueAt(tree, path) {
  return path.split(".").reduce((node, key) => node?.[key], tree);
}

describe("locales Messages", () => {
  it("defines every message key of the Vuetify English locale", () => {
    expect(keyPaths(Messages((msgid) => msgid)).sort()).toEqual(keyPaths(en).sort());
  });
  it("uses the Vuetify English wording as msgid, including its placeholders", () => {
    expect(Messages((msgid) => msgid)).toEqual(en);
  });
  it("translates every message except those of components the UI does not use", () => {
    const messages = Messages((msgid) => `T:${msgid}`);
    const untranslated = keyPaths(en).filter((path) => !valueAt(messages, path).startsWith("T:"));
    const unexpected = untranslated.filter((path) => !untranslatedPaths.some((p) => path === p || path.startsWith(`${p}.`)));
    expect(unexpected).toEqual([]);
    expect(valueAt(messages, "datePicker.ariaLabel.nextMonth")).toBe("T:Next month");
    expect(valueAt(messages, "hotkey.ctrl")).toBe(en.hotkey.ctrl);
  });
});

describe("locales DateLocales", () => {
  // dateAdapter returns the Vuetify date adapter created for the specified UI locale.
  const dateAdapter = (locale, date) => createVuetify({ locale: { locale, fallback: locale }, date }).date.instance;
  const day = new Date(2026, 11, 3);

  it("should map regional locales to BCP 47 tags", () => {
    expect(DateLocales("pt_BR")).toEqual({ pt_BR: "pt-BR" });
    expect(DateLocales("zh_TW")).toEqual({ zh_TW: "zh-TW" });
    expect(DateLocales("ckb_IQ")).toEqual({ ckb_IQ: "ckb-IQ" });
  });
  it("should map a locale to its date locale in another language", () => {
    expect(DateLocales("ckb", "ar")).toEqual({ ckb: "ar" });
    expect(DateLocales("ckb_IQ", "ar")).toEqual({ ckb_IQ: "ar" });
    expect(DateLocales("pt_BR", "pt")).toEqual({ pt_BR: "pt-BR" });
    expect(DateLocales("de", "de")).toEqual({});
    expect(DateLocales("ckb", "ckb")).toEqual({});
    expect(dateAdapter("ckb", { locale: DateLocales("ckb", "ar") }).locale).toBe("ar");
  });
  it("should keep the Vuetify defaults for other locales", () => {
    for (const locale of ["en", "de", "ar", "ckb", "ku", "zh", "", undefined, null, 12, "__proto__", "constructor"]) {
      expect(DateLocales(locale)).toEqual({});
      expect(Object.getPrototypeOf(DateLocales(locale))).toBe(Object.prototype);
    }
  });
  it("should format dates for every locale", () => {
    for (const locale of ["en", "de", "ar", "pt_BR", "zh_TW", "ckb", "ckb_IQ"]) {
      const adapter = dateAdapter(locale, { locale: DateLocales(locale) });
      expect(() => adapter.format(day, "fullDate")).not.toThrow();
      expect(adapter.getWeekdays()).toHaveLength(7);
    }
    expect(dateAdapter("pt_BR", { locale: DateLocales("pt_BR") }).locale).toBe("pt-BR");
    expect(dateAdapter("pt_BR", { locale: DateLocales("pt_BR") }).format(day, "fullDate")).toBe("3 de dez. de 2026");
  });
  it("should match the adapter locales without a mapping", () => {
    for (const locale of ["en", "de", "ar"]) {
      expect(dateAdapter(locale, { locale: DateLocales(locale) }).locale).toBe(dateAdapter(locale).locale);
    }
    expect(dateAdapter("en").locale).toBe("en-US");
    expect(dateAdapter("ckb", { locale: DateLocales("ckb") }).locale).toBe("ckb-IQ");
    expect(() => dateAdapter("pt_BR").format(day, "fullDate")).toThrow(RangeError);
  });
  it("should render a date input for regional locales", () => {
    for (const [locale, text] of [
      ["pt_BR", "03/12/2026"],
      ["zh_TW", "2026/12/03"],
      ["en", "12/03/2026"],
    ]) {
      const vuetify = createVuetify({ locale: { locale, fallback: locale }, date: { locale: DateLocales(locale) } });
      const wrapper = mount(VDateInput, { props: { modelValue: day }, global: { plugins: [vuetify] } });
      expect(wrapper.find("input").element.value).toBe(text);
      wrapper.unmount();
    }
  });
  it("should keep or map the date locale of every offered language", () => {
    for (const { value } of Options) {
      const adapter = dateAdapter(value, { locale: DateLocales(value) });
      expect(() => adapter.format(day, "fullDate")).not.toThrow();
      if (value.includes("_")) {
        expect(adapter.locale).toBe(value.replace("_", "-"));
      } else {
        expect(adapter.locale).toBe(dateAdapter(value).locale);
      }
    }
  });
  it("should start the week on the regional first day", () => {
    expect(dateAdapter("pt_BR", { locale: DateLocales("pt_BR") }).startOfWeek(day).getDay()).toBe(0);
    expect(dateAdapter("zh_TW", { locale: DateLocales("zh_TW") }).startOfWeek(day).getDay()).toBe(0);
    expect(dateAdapter("de", { locale: DateLocales("de") }).startOfWeek(day).getDay()).toBe(1);
  });
  it("should use the current locale and its date locale by default", () => {
    const language = vi.spyOn($config, "getLanguageLocale").mockReturnValue("ckb");
    const date = vi.spyOn($config, "getDateLocale").mockReturnValue("ar");
    try {
      const options = VuetifyLocale();
      expect(options.locale.locale).toBe("ckb");
      expect(options.date).toEqual({ locale: { ckb: "ar" } });
      expect(createVuetify(options).date.instance.locale).toBe("ar");
    } finally {
      language.mockRestore();
      date.mockRestore();
    }
  });
  it("should build the Vuetify locale and date options from one locale", () => {
    const options = VuetifyLocale("pt_BR");
    expect(options.locale.locale).toBe("pt_BR");
    expect(options.locale.fallback).toBe("pt_BR");
    expect(Object.keys(options.locale.messages)).toEqual(["pt_BR"]);
    expect(options.date).toEqual({ locale: { pt_BR: "pt-BR" } });
    expect(VuetifyLocale("ar").locale.rtl).toEqual({ ar: true });
    expect(VuetifyLocale("ar").date).toEqual({ locale: {} });
    expect(VuetifyLocale("en").date).toEqual({ locale: {} });
    const adapter = createVuetify(VuetifyLocale("zh_TW")).date.instance;
    expect(adapter.locale).toBe("zh-TW");
    expect(() => adapter.getWeekdays()).not.toThrow();
  });
});
