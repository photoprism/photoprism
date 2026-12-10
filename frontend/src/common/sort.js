import { $gettext } from "common/gettext";

// photoOptions returns the sort menu entries for a photo route.
export function photoOptions(route) {
  const items = [
    { value: "newest", text: $gettext("Newest"), icon: "mdi-calendar" },
    { value: "title", text: $gettext("Title"), icon: "mdi-format-letter-case" },
    { value: "name", text: $gettext("File Name"), icon: "mdi-file-outline" },
    { value: "size", text: $gettext("File Size"), icon: "mdi-file-chart-outline" },
    { value: "duration", text: $gettext("Video Duration"), icon: "mdi-timer-outline" },
    { value: "added", text: $gettext("Recently Added"), icon: "mdi-clock-plus-outline" },
    { value: "edited", text: $gettext("Recently Edited"), icon: "mdi-clock-edit-outline" },
  ];
  if (route === "archive") {
    items.push({ value: "archived", text: $gettext("Recently Archived"), icon: "mdi-archive-outline" });
  } else if (route !== "hidden" && route !== "review") {
    items.push(
      { value: "similar", text: $gettext("Visual Similarity"), icon: "mdi-image-search-outline" },
      { value: "relevance", text: $gettext("Relevance"), icon: "mdi-bullseye-arrow" }
    );
  }
  return items;
}

// albumPhotoOptions returns the options for the order of the pictures inside an album, labeled like the sort menu.
export function albumPhotoOptions() {
  const keys = ["newest", "added", "title", "name", "size", "duration", "relevance"];
  return photoOptions("albums").filter((item) => keys.includes(item.value));
}

// albumOptions returns the sort menu entries for an album type.
export function albumOptions(type) {
  const items = [
    { value: "name", text: $gettext("Name"), icon: "mdi-format-letter-case" },
    { value: "favorites", text: $gettext("Favorites"), icon: "mdi-star-outline" },
  ];
  if (type === "moment" || type === "month" || type === "folder") {
    items.push({ value: "newest", text: $gettext("Newest"), icon: "mdi-calendar" });
  }
  items.push(
    { value: "place", text: $gettext("Location"), icon: "mdi-map-marker-outline" },
    { value: "added", text: $gettext("Recently Added"), icon: "mdi-clock-plus-outline" }
  );
  if (type === "album") {
    items.push({ value: "edited", text: $gettext("Recently Edited"), icon: "mdi-clock-edit-outline" });
  }
  return items;
}

// labelOptions returns the sort menu entries for labels.
export function labelOptions() {
  return [
    { value: "relevance", text: $gettext("Relevance"), icon: "mdi-bullseye-arrow" },
    { value: "slug", text: $gettext("Name"), icon: "mdi-format-letter-case" },
    { value: "count", text: $gettext("Photo Count"), icon: "mdi-image-multiple-outline" },
  ];
}

// descKeys lists the keys whose value sorts descending by default (largest, longest, most relevant, most pictures or favorites
// first), as in internal/entity/sortby; age keys such as newest, added and edited default to "asc", the most recent first.
const descKeys = new Set(["relevance", "duration", "size", "count", "favorites"]);

// fixedKeys lists the keys without a direction.
const fixedKeys = new Set(["", "random"]);

// aliasKeys maps legacy keys to the key and the explicit suffix they stand for.
const aliasKeys = { oldest: ["newest", "desc"], name_reverse: ["name", "desc"] };

// parseOrder splits an order string such as "newest-asc" at its last dash into the key and its direction suffix.
export function parseOrder(value) {
  let key = String(value ?? "")
    .trim()
    .toLowerCase();
  let suffix = "";
  const i = key.lastIndexOf("-");
  if (i >= 0 && (key.slice(i + 1) === "asc" || key.slice(i + 1) === "desc")) {
    suffix = key.slice(i + 1);
    key = key.slice(0, i);
  }
  if (Object.hasOwn(aliasKeys, key)) {
    suffix = suffix || aliasKeys[key][1];
    key = aliasKeys[key][0];
  }
  return { key, suffix };
}

// naturalSuffix returns the direction a key sorts in without a suffix, or "" for a key without a direction.
export function naturalSuffix(key) {
  if (fixedKeys.has(key)) {
    return "";
  }
  return descKeys.has(key) ? "desc" : "asc";
}

// resolveOrder returns the key of an order string and whether it sorts against the key's default direction.
// The legacy reverse flag applies only to a string without an explicit suffix and a key with a direction.
export function resolveOrder(value, reverse = false) {
  reverse = reverse === true || reverse === "true";
  const { key, suffix } = parseOrder(value);
  const alias = Object.hasOwn(aliasKeys, String(value ?? "").trim().toLowerCase());
  if (fixedKeys.has(key)) {
    // Only the empty default order keeps the legacy reverse flag.
    return { key, reversed: key === "" && reverse };
  } else if (!alias && suffix === "") {
    return { key, reversed: reverse };
  } else if (alias) {
    return { key, reversed: (suffix !== naturalSuffix(key)) !== reverse };
  }
  return { key, reversed: suffix !== naturalSuffix(key) };
}

// formatOrder returns the bare key for its natural direction and the key with the opposite suffix for the reverse,
// e.g. "newest" and "newest-desc", as sortby.Canonical stores them.
export function formatOrder(key, reversed = false) {
  const natural = naturalSuffix(key);
  if (!natural || !reversed) {
    return key;
  }
  return `${key}-${natural === "desc" ? "asc" : "desc"}`;
}

// canonicalOrder returns the stored form of an order string, e.g. "newest" for "newest-asc" and "newest-desc" for "oldest".
export function canonicalOrder(value, reverse = false) {
  const { key, reversed } = resolveOrder(value, reverse);
  return formatOrder(key, reversed);
}

// orderKey returns the key of an order string without its direction.
export function orderKey(value) {
  return parseOrder(value).key;
}

// normalizeSort maps stored and URL sort values to the order string of an available menu option.
export function normalizeSort(order, reverse, items, defaultOrder) {
  let { key, reversed } = resolveOrder(order, reverse);
  if (key === "newest" && !items.some((item) => item.value === "newest")) {
    key = "added";
  }
  if (!items.some((item) => item.value === key)) {
    return canonicalOrder(defaultOrder);
  }
  return formatOrder(key, reversed);
}

// selectSort toggles the active row or applies an explicit default or reversed order.
export function selectSort(current, item, reversed) {
  if (reversed === undefined) {
    reversed = orderKey(current) === item.value && !sortReversed(current);
  }
  return formatOrder(item.value, reversed);
}

// sortReversed reports whether an order string sorts in the reverse of the order its option describes.
export function sortReversed(value) {
  return resolveOrder(value).reversed;
}

// sortDescending reports whether a key in the given direction sorts its value descending, i.e. with a "-desc" suffix.
export function sortDescending(key, reversed) {
  return (naturalSuffix(key) === "desc") !== !!reversed;
}

// sortArrowIcon points down for an ascending ("-asc") and up for a descending ("-desc") sort of the key's value.
export function sortArrowIcon(key, reversed) {
  return sortDescending(key, reversed) ? "mdi-arrow-up" : "mdi-arrow-down";
}

// sortArrow returns the arrow character of sortArrowIcon for labels.
export function sortArrow(key, reversed) {
  return sortDescending(key, reversed) ? "\u2191" : "\u2193";
}

// sortLabel names the active sort option and the arrow of its direction after the translated "Sort Order" label.
// The option name stands alone, since composing it into a sentence would require inflection in some languages.
export function sortLabel(state, item) {
  if (!item) {
    return $gettext("Sort Order");
  } else if (!naturalSuffix(item.value)) {
    return `${$gettext("Sort Order")}: ${item.text}`;
  }
  return `${$gettext("Sort Order")}: ${item.text} ${sortArrow(item.value, sortReversed(state))}`;
}

// photoSortKeys preserves existing preference keys and isolates other photo routes.
export function photoSortKeys(route) {
  if (["archive", "favorites", "hidden", "review"].includes(route)) {
    return { order: `${route}.order`, reverse: `${route}.reverse` };
  }
  if (route === "browse") {
    return { order: "photos.order", reverse: "photos.reverse" };
  }
  return { order: `photos.order.${route}`, reverse: `photos.reverse.${route}`, legacy: "photos.order" };
}

// resolveSort restores and remembers a normalized per-page sort preference as an order string.
// A stored reverse flag is read only with a stored order that has no suffix, and reset once the order is saved.
export function resolveSort(query, storage, keys, items, defaultOrder) {
  const stored = storage.getItem(keys.order);
  const order = query.order || stored || (keys.legacy && storage.getItem(keys.legacy)) || defaultOrder;
  const reverse = query.order ? query.reverse : query.reverse ?? (stored ? storage.getItem(keys.reverse) : false);
  const value = normalizeSort(order, reverse, items, defaultOrder);
  storage.setItem(keys.order, value);
  storage.setItem(keys.reverse, false);
  return { order: value };
}

// sortParams removes the legacy reverse flag, since the order string carries the direction.
export function sortParams(params) {
  const result = { ...params };
  delete result.reverse;
  return result;
}
