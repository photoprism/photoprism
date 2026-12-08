import { timeZonesNames } from "@vvo/tzdb";
import { $gettext } from "common/gettext";
import { Info } from "luxon";
import { $config } from "app/session";
import countries from "./countries.json";
import * as media from "common/media";
import * as locales from "../locales";

export const Deleted = {
  ID: -1,
  String: "deleted",
  Label: () => {
    return $gettext("deleted");
  },
  Placeholder: () => {
    return "<" + $gettext("deleted") + ">";
  },
};

export const Mixed = {
  ID: -2,
  String: "mixed",
  Label: () => {
    return $gettext("mixed");
  },
  Placeholder: () => {
    return "<" + $gettext("mixed") + ">";
  },
};

// Batch returns a copy of the supplied options array and prepends a localized
// "mixed" placeholder when `mixed` is true so form controls can display that
// state without mutating the original items.
export const Batch = (items, mixed) => {
  if (!items.length) {
    return [];
  }

  if (mixed) {
    let result;

    if (items[0].Code) {
      result = [{ Code: Mixed.ID, Name: Mixed.Placeholder() }];
    } else if (items[0].ID) {
      result = [{ ID: Mixed.ID, Name: Mixed.Placeholder() }];
    } else if (Number.isInteger(items[0].value)) {
      result = [{ value: Mixed.ID, text: Mixed.Placeholder() }];
    } else {
      result = [{ value: Mixed.String, text: Mixed.Placeholder() }];
    }

    result.unshift(...items);
    return result;
  }

  return items;
};

// Countries returns the country options, with a localized name for the "zz" code.
export const Countries = () => {
  return countries.map((c) => (c.Code === "zz" ? { ...c, Name: $gettext("Unknown") } : c));
};

export const GmtOffsets = [
  { ID: "GMT", Name: "Etc/GMT" },
  { ID: "UTC+1", Name: "UTC+01:00" },
  { ID: "UTC+2", Name: "UTC+02:00" },
  { ID: "UTC+3", Name: "UTC+03:00" },
  { ID: "UTC+4", Name: "UTC+04:00" },
  { ID: "UTC+5", Name: "UTC+05:00" },
  { ID: "UTC+6", Name: "UTC+06:00" },
  { ID: "UTC+7", Name: "UTC+07:00" },
  { ID: "UTC+8", Name: "UTC+08:00" },
  { ID: "UTC+9", Name: "UTC+09:00" },
  { ID: "UTC+10", Name: "UTC+10:00" },
  { ID: "UTC+11", Name: "UTC+11:00" },
  { ID: "UTC+12", Name: "UTC+12:00" },
  { ID: "UTC-1", Name: "UTC-01:00" },
  { ID: "UTC-2", Name: "UTC-02:00" },
  { ID: "UTC-3", Name: "UTC-03:00" },
  { ID: "UTC-4", Name: "UTC-04:00" },
  { ID: "UTC-5", Name: "UTC-05:00" },
  { ID: "UTC-6", Name: "UTC-06:00" },
  { ID: "UTC-7", Name: "UTC-07:00" },
  { ID: "UTC-8", Name: "UTC-08:00" },
  { ID: "UTC-9", Name: "UTC-09:00" },
  { ID: "UTC-10", Name: "UTC-10:00" },
  { ID: "UTC-11", Name: "UTC-11:00" },
  { ID: "UTC-12", Name: "UTC-12:00" },
];

export const TimeZones = (defaultName) =>
  [
    { ID: "Local", Name: defaultName ? defaultName : $gettext("Local") },
    { ID: "UTC", Name: "UTC" },
  ]
    .concat(timeZonesNames)
    .concat(GmtOffsets);

export const Days = () => {
  let result = [];

  for (let i = 1; i <= 31; i++) {
    result.push({ value: i, text: i.toString().padStart(2, "0") });
  }

  result.push({ value: -1, text: $gettext("Unknown") });

  return result;
};

export const Years = (start) => {
  if (!start) {
    start = 1000;
  }

  let result = [];

  const currentYear = new Date().getUTCFullYear();

  for (let i = currentYear; i >= start; i--) {
    result.push({ value: i, text: i.toString().padStart(4, "0") });
  }

  result.push({ value: -1, text: $gettext("Unknown") });

  return result;
};

export const IndexedYears = () => {
  let result = [];

  if ($config.values.years) {
    for (let i = 0; i < $config.values.years.length; i++) {
      result.push({
        value: parseInt($config.values.years[i]),
        text: $config.values.years[i].toString(),
      });
    }
  }

  result.push({ value: -1, text: $gettext("Unknown") });

  return result;
};

export const Months = () => {
  let result = [];

  const months = Info.months("long");

  for (let i = 0; i < months.length; i++) {
    result.push({ value: i + 1, text: months[i] });
  }

  result.push({ value: -1, text: $gettext("Unknown") });

  return result;
};

export const MonthsShort = () => {
  let result = [];

  for (let i = 1; i <= 12; i++) {
    result.push({ value: i, text: i.toString().padStart(2, "0") });
  }

  result.push({ value: -1, text: $gettext("Unknown") });

  return result;
};

// Specifies the default language locale.
export let DefaultLocale = "en";

// Change the default language locale.
export const SetDefaultLocale = (locale) => {
  if (!locale || locale === DefaultLocale) {
    return;
  }

  // Clears the previous default, so a locale that is not offered resolves to the first offered one.
  DefaultLocale = "";
  DefaultLocale = FindLocale(locale);
};

// Available locales sorted by region and alphabet.
export const Languages = () => (window.__LOCALES__ ? window.__LOCALES__ : locales.Options);

// Returns the language name (text) and locale (value) to use when no other choice is available.
export const FallbackLanguage = () => {
  if (locales?.Options?.length > 0) {
    return locales.Options[0];
  }

  return { text: "English", value: "en" };
};

// LocaleRegExp matches a primary language subtag of 2-3 ASCII letters and, if the next subtag has exactly 2 letters, a region.
// Subtags are separated by any ASCII character other than a letter or digit.
const LocaleRegExp = /^([a-z]{2,3})(?:$|[^a-z0-9\u0080-\uffff](?:([a-z]{2})(?![a-z0-9\u0080-\uffff]))?)/i;

// ParseLocale returns the lowercase language and uppercase region of a locale, or null without a leading language subtag.
// Further subtags, such as scripts or numeric regions, are ignored, so "es-419" and "zh-Hant-TW" keep their language.
export const ParseLocale = (locale) => {
  const m = typeof locale === "string" ? LocaleRegExp.exec(locale) : null;

  if (!m) {
    return null;
  }

  return { language: m[1].toLowerCase(), region: m[2] ? m[2].toUpperCase() : "" };
};

// LocaleAliases maps language subtags kept for existing settings to the code of the language they select.
const LocaleAliases = new Map([["ku", "ckb"]]);

// Finds the best matching language by locale, or else the default language if offered, or else the first one.
// Reads DefaultLocale directly, since SetDefaultLocale resolves its value through this function.
export const FindLanguage = (locale) => {
  const parsed = ParseLocale(locale || DefaultLocale);
  const languages = Languages();

  let found;

  if (parsed) {
    const language = LocaleAliases.get(parsed.language) ?? parsed.language;
    const exact = parsed.region ? `${language}_${parsed.region}` : language;
    found = languages.findLast((l) => l.value === exact || l.value === language);
  }

  if (found) {
    return found;
  } else if (languages.length > 0) {
    return languages.find((l) => l.value === DefaultLocale) ?? languages[0];
  } else {
    return locales.Options[0];
  }
};

// Returns the fallback locale to use when no other choice is available.
export const FallbackLocale = () => {
  return FallbackLanguage().value;
};

// Finds the best matching language locale based on the specified locale;
export const FindLocale = (locale) => {
  if (!locale) {
    return DefaultLocale;
  }

  const language = FindLanguage(locale);

  if (language) {
    return language.value;
  }

  return FallbackLocale();
};

export const ItemsPerPage = () => [
  { text: "10", title: "10", value: 10 },
  { text: "20", title: "20", value: 20 },
  { text: "50", title: "50", value: 50 },
  { text: "100", title: "100", value: 100 },
];

export const StartPages = (features, isPortal) => {
  if (isPortal) {
    return [{ value: "default", text: $gettext("Default"), visible: true }];
  }
  return [
    { value: "default", text: $gettext("Default"), visible: true },
    { value: "browse", text: $gettext("Search"), props: { disabled: !features?.search } },
    { value: "albums", text: $gettext("Albums"), props: { disabled: !features?.albums } },
    { value: "media", text: $gettext("Media"), props: { disabled: !features?.videos } },
    { value: "people", text: $gettext("People"), props: { disabled: !features?.people } },
    { value: "favorites", text: $gettext("Favorites"), props: { disabled: !features?.favorites } },
    { value: "places", text: $gettext("Places"), props: { disabled: !features?.places } },
    { value: "calendar", text: $gettext("Calendar"), props: { disabled: !features?.calendar } },
    { value: "moments", text: $gettext("Moments"), props: { disabled: !features?.moments } },
    { value: "labels", text: $gettext("Labels"), props: { disabled: !features?.labels } },
    { value: "folders", text: $gettext("Folders"), props: { disabled: !features?.folders } },
    { value: "settings", text: $gettext("Settings"), props: { disabled: !features?.settings } },
  ];
};

export const MapsAnimate = () => [
  {
    text: $gettext("None"),
    value: 0,
  },
  {
    text: $gettext("Fast"),
    value: 2500,
  },
  {
    text: $gettext("Medium"),
    value: 6250,
  },
  {
    text: $gettext("Slow"),
    value: 10000,
  },
];

// MapsStyle returns the selectable map styles.
// Styles that require a MapTiler API key are omitted unless mapKey is true.
export const MapsStyle = (experimental, mapKey = true) => {
  const styles = [
    {
      title: $gettext("Default"),
      value: "default",
      style: "default",
    },
    {
      title: $gettext("Streets"),
      value: "streets",
      style: "streets-v2",
      sponsor: true,
    },
    {
      title: $gettext("Hybrid"),
      value: "hybrid",
      style: "414c531c-926d-4164-a057-455a215c0eee",
      sponsor: true,
    },
    {
      title: $gettext("Satellite"),
      value: "satellite",
      style: "0195eda5-6f09-7acd-8520-ab103fc75810",
      sponsor: true,
    },
    {
      title: $gettext("Outdoor"),
      value: "outdoor",
      style: "outdoor-v2",
      sponsor: true,
    },
    {
      title: $gettext("Terrain"),
      value: "topographique",
      style: "topo-v2",
      sponsor: true,
    },
  ];

  if (experimental) {
    styles.push({
      title: $gettext("Offline"),
      value: "low-resolution",
      style: "low-resolution",
    });
  }

  return mapKey ? styles : styles.filter((s) => !s.sponsor);
};

export const PhotoTypes = () => [
  {
    text: $gettext("Image"),
    value: media.Image,
  },
  {
    text: $gettext("Raw"),
    value: media.Raw,
  },
  {
    text: $gettext("Live"),
    value: media.Live,
  },
  {
    text: $gettext("Video"),
    value: media.Video,
  },
  {
    text: $gettext("Audio"),
    value: media.Audio,
  },
  {
    text: $gettext("Animated"),
    value: media.Animated,
  },
  {
    text: $gettext("Vector"),
    value: media.Vector,
  },
  {
    text: $gettext("Document"),
    value: media.Document,
  },
];

export const Timeouts = () => [
  {
    text: $gettext("Default"),
    value: "",
  },
  {
    text: $gettext("High"),
    value: "high",
  },
  {
    text: $gettext("Low"),
    value: "low",
  },
  {
    text: $gettext("None"),
    value: "none",
  },
];

export const RetryLimits = () => [
  {
    text: "None",
    value: -1,
  },
  {
    text: "1",
    value: 1,
  },
  {
    text: "2",
    value: 2,
  },
  {
    text: "3",
    value: 3,
  },
  {
    text: "4",
    value: 4,
  },
  {
    text: "5",
    value: 5,
  },
];

export const Intervals = () => [
  { value: 0, text: $gettext("Never") },
  { value: 3600, text: $gettext("1 hour") },
  { value: 3600 * 4, text: $gettext("4 hours") },
  { value: 3600 * 12, text: $gettext("12 hours") },
  { value: 86400, text: $gettext("Daily") },
  { value: 86400 * 2, text: $gettext("Every two days") },
  { value: 86400 * 7, text: $gettext("Once a week") },
];

export const Expires = () => [
  { value: 0, text: $gettext("Never") },
  { value: 86400, text: $gettext("After 1 day") },
  { value: 86400 * 3, text: $gettext("After 3 days") },
  { value: 86400 * 7, text: $gettext("After 7 days") },
  { value: 86400 * 14, text: $gettext("After two weeks") },
  { value: 86400 * 31, text: $gettext("After one month") },
  { value: 86400 * 60, text: $gettext("After two months") },
  { value: 86400 * 365, text: $gettext("After one year") },
];

export const Colors = () => [
  { Example: "#AB47BC", Name: $gettext("Purple"), Slug: "purple" },
  { Example: "#FF00FF", Name: $gettext("Magenta"), Slug: "magenta" },
  { Example: "#EC407A", Name: $gettext("Pink"), Slug: "pink" },
  { Example: "#EF5350", Name: $gettext("Red"), Slug: "red" },
  { Example: "#FFA726", Name: $gettext("Orange"), Slug: "orange" },
  { Example: "#D4AF37", Name: $gettext("Gold"), Slug: "gold" },
  { Example: "#FDD835", Name: $gettext("Yellow"), Slug: "yellow" },
  { Example: "#CDDC39", Name: $gettext("Lime"), Slug: "lime" },
  { Example: "#66BB6A", Name: $gettext("Green"), Slug: "green" },
  { Example: "#009688", Name: $gettext("Teal"), Slug: "teal" },
  { Example: "#00BCD4", Name: $gettext("Cyan"), Slug: "cyan" },
  { Example: "#2196F3", Name: $gettext("Blue"), Slug: "blue" },
  { Example: "#A1887F", Name: $gettext("Brown"), Slug: "brown" },
  { Example: "#F5F5F5", Name: $gettext("White"), Slug: "white" },
  { Example: "#9E9E9E", Name: $gettext("Grey"), Slug: "grey" },
  { Example: "#212121", Name: $gettext("Black"), Slug: "black" },
];

export const FeedbackCategories = () => [
  { value: "feedback", text: $gettext("Product Feedback") },
  { value: "feature", text: $gettext("Feature Request") },
  { value: "bug", text: $gettext("Bug Report") },
  { value: "other", text: $gettext("Other") },
];

export const Thumbs = () => {
  return $config.values.thumbs;
};

export const ThumbSizes = () => {
  const thumbs = Thumbs();
  const result = [{ text: $gettext("Originals"), value: "" }];

  for (let i = 0; i < thumbs.length; i++) {
    let t = thumbs[i];

    result.push({ text: t.w + " × " + t.h, value: t.size });
  }

  return result;
};

export const Gender = () => [
  { value: "male", text: $gettext("Male") },
  { value: "female", text: $gettext("Female") },
  { value: "other", text: $gettext("Other") },
];

export const Orientations = () => [
  { value: 1, text: "0°" },
  { value: 6, text: "90°" },
  { value: 3, text: "180°" },
  { value: 8, text: "270°" },
];

export const AccountTypes = () => [{ value: "webdav", text: $gettext("WebDAV") }];

export const DownloadName = () => [
  { value: "file", text: $gettext("Current Name") },
  { value: "original", text: $gettext("Original Name") },
  { value: "share", text: $gettext("Share Friendly") },
];

// SortOrderLabels maps the picture sort-order keys to their translated display labels.
const SortOrderLabels = () => ({
  newest: $gettext("Newest First"),
  oldest: $gettext("Oldest First"),
  added: $gettext("Recently Added"),
  archived: $gettext("Recently Archived"),
  edited: $gettext("Recently Edited"),
  title: $gettext("Picture Title"),
  name: $gettext("File Name"),
  size: $gettext("File Size"),
  duration: $gettext("Video Duration"),
  similar: $gettext("Visual Similarity"),
  relevance: $gettext("Most Relevant"),
});

// SortOrderOptions builds sort-order select items for the given keys, in the order provided.
export const SortOrderOptions = (keys) => {
  const labels = SortOrderLabels();
  return keys.filter((key) => key in labels).map((key) => ({ value: key, text: labels[key] }));
};

// ViewOptions returns the photo views and their icons; the list view is optional.
export const ViewOptions = (listView) => {
  const views = [{ value: "cards", text: $gettext("Cards"), icon: "mdi-view-column" }];
  if (listView) {
    views.push({ value: "list", text: $gettext("List"), icon: "mdi-view-list" });
  }
  views.push({ value: "mosaic", text: $gettext("Mosaic"), icon: "mdi-view-comfy" });
  return views;
};

// AlbumSortOrder returns the sort-order options offered for albums and collections.
export const AlbumSortOrder = () => SortOrderOptions(["newest", "oldest", "added", "title", "name", "size", "duration", "relevance"]);
