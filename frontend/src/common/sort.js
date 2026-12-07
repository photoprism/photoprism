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
      { value: "relevance", text: $gettext("Most Relevant"), icon: "mdi-bullseye-arrow" }
    );
  }
  return items;
}

// albumPhotoOptions returns the sort menu entries for the pictures of an album, matching the album sort orders.
export function albumPhotoOptions() {
  const orders = ["newest", "title", "name", "size", "duration", "added", "relevance"];
  return photoOptions("album").filter((item) => orders.includes(item.value));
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
    { value: "relevance", text: $gettext("Most Relevant"), icon: "mdi-bullseye-arrow" },
    { value: "slug", text: $gettext("Name"), icon: "mdi-format-letter-case" },
    { value: "count", text: $gettext("Photo Count"), icon: "mdi-image-multiple-outline" },
  ];
}

// normalizeSort maps stored and URL sort values to an available menu option.
export function normalizeSort(order, reverse, items, defaultOrder) {
  reverse = reverse === true || reverse === "true";
  if ((order === "newest" || order === "oldest") && !items.some((item) => item.value === "newest")) {
    reverse = (order === "oldest") !== reverse;
    order = "added";
  } else if (order === "oldest" || order === "newest") {
    order = (order === "oldest") !== reverse ? "oldest" : "newest";
    reverse = false;
  }
  const item = items.find((entry) => entry.value === (order === "oldest" ? "newest" : order));
  if (!item) {
    return { order: defaultOrder, reverse: false };
  }
  return { order, reverse };
}

// selectSort toggles the active row or applies an explicit default or reversed order.
export function selectSort(current, item, reversed) {
  if (reversed === undefined) {
    const active = current.order === item.value || (item.value === "newest" && current.order === "oldest");
    reversed = active && !sortReversed(current);
  }
  return item.value === "newest" ? { order: reversed ? "oldest" : "newest", reverse: false } : { order: item.value, reverse: reversed };
}

// sortReversed reports whether a sort is in the reverse of the order its option describes.
export function sortReversed(state) {
  return state.order === "oldest" || !!state.reverse;
}

// sortLabel names the active sort option and the arrow of its direction after the translated "Sort Order" label.
// The option name stands alone, since composing it into a sentence would require inflection in some languages.
export function sortLabel(state, item) {
  if (!item) {
    return $gettext("Sort Order");
  }
  return `${$gettext("Sort Order")}: ${item.text} ${sortReversed(state) ? "\u2191" : "\u2193"}`;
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

// resolveSort restores and remembers a normalized per-page sort preference.
export function resolveSort(query, storage, keys, items, defaultOrder) {
  const stored = storage.getItem(keys.order);
  const order = query.order || stored || (keys.legacy && storage.getItem(keys.legacy)) || defaultOrder;
  const reverse = query.order ? query.reverse : query.reverse ?? (stored ? storage.getItem(keys.reverse) : false);
  const state = normalizeSort(order, reverse, items, defaultOrder);
  storage.setItem(keys.order, state.order);
  storage.setItem(keys.reverse, state.reverse);
  return state;
}

// sortParams omits reverse unless the selected option needs it.
export function sortParams(params) {
  const result = { ...params };
  if (!result.reverse || result.order === "newest" || result.order === "oldest") {
    delete result.reverse;
  }
  return result;
}
