// AlbumSortOptions defines temporary album ordering independently of saved album settings.
export const AlbumSortOptions = [
  { value: "newest", label: "Date Taken", reversible: true, descending: true },
  { value: "title", label: "Title", reversible: true, descending: false },
  { value: "name", label: "File Name", reversible: true, descending: false },
  { value: "size", label: "File Size", reversible: true, descending: true },
  { value: "duration", label: "Video Duration", reversible: true, descending: true },
  { value: "added", label: "Recently Added" },
  { value: "edited", label: "Recently Edited" },
  { value: "relevance", label: "Most Relevant" },
];

// albumOrder normalizes URL ordering while keeping the saved order as the default.
export function albumOrder(query, saved = "newest") {
  const candidate = query.order || saved || "newest";
  const order = candidate === "oldest" || AlbumSortOptions.some((item) => item.value === candidate) ? candidate : "newest";
  const option = AlbumSortOptions.find((item) => item.value === order);
  return { order, reverse: order !== "newest" && !!option?.reversible && query.reverse === "true" };
}

// nextAlbumOrder selects an order or reverses its active direction.
export function nextAlbumOrder(value, current) {
  if (value === "newest") {
    return { order: current.order === "newest" ? "oldest" : "newest", reverse: false };
  }
  const option = AlbumSortOptions.find((item) => item.value === value);
  return { order: value, reverse: !!option?.reversible && current.order === value && !current.reverse };
}

// albumCoverFrame returns the centered cover crop used when sampling the header.
export function albumCoverFrame(width, height, imageWidth, imageHeight) {
  if (!(width > 0 && height > 0 && imageWidth > 0 && imageHeight > 0)) {
    return { width: 0, height: 0, left: 0, top: 0 };
  }
  const scale = Math.max(width / imageWidth, height / imageHeight);
  const w = imageWidth * scale;
  const h = imageHeight * scale;
  return { width: w, height: h, left: (width - w) / 2, top: (height - h) / 2 };
}

// albumCoverLuminance returns the relative luminance of an sRGB color.
function albumCoverLuminance(r, g, b) {
  // linear converts one sRGB channel to linear light.
  const linear = (value) => value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4;
  return 0.2126 * linear(r) + 0.7152 * linear(g) + 0.0722 * linear(b);
}

// albumCoverAppearance estimates the shade and whether bright detail needs a text outline.
// The stylesheet scales the shade down for a subtle tint over the cover.
function albumCoverAppearance(pixels) {
  const limit = 1.05 / 4.5 - 0.05;
  const channels = [0, 0, 0];
  let lightest = 0;
  let darkest = 255;
  if (!pixels.length) {
    return { shade: "0.54", outline: 0 };
  }
  for (let i = 0; i < pixels.length; i += 4) {
    if (pixels[i + 3] < 255) {
      return { shade: "0.54", outline: 0 };
    }
    const brightness = 0.2126 * pixels[i] + 0.7152 * pixels[i + 1] + 0.0722 * pixels[i + 2];
    lightest = Math.max(lightest, brightness);
    darkest = Math.min(darkest, brightness);
    for (let channel = 0; channel < 3; channel++) {
      channels[channel] = Math.max(channels[channel], pixels[i + channel] / 255);
    }
  }

  const outline = lightest >= 160 && lightest - darkest >= 16 ? 1 : 0;

  // readable checks the brightest possible pixel after applying black shading.
  const readable = (opacity) => albumCoverLuminance(...channels.map((value) => value * (1 - opacity))) <= limit;
  if (readable(0)) {
    return { shade: "0", outline };
  }
  let min = 0;
  let max = 100;
  while (max - min > 1) {
    const mid = Math.floor((min + max) / 2);
    if (readable(mid / 100)) {
      max = mid;
    } else {
      min = mid;
    }
  }
  return { shade: String(max / 100), outline };
}

// albumCoverTone styles the caption and toolbar independently for white foregrounds.
export function albumCoverTone(caption = [], toolbar = caption) {
  const copy = albumCoverAppearance(caption);
  const controls = toolbar === caption ? copy : albumCoverAppearance(toolbar);
  return {
    "--album-cover-ink": "#fff",
    "--album-cover-shade": copy.shade,
    "--album-cover-outline": copy.outline,
    "--album-toolbar-shade": controls.shade,
    "--album-toolbar-outline": controls.outline,
  };
}

// albumCollapseProgress fades the toolbar over the final visible portion of the cover.
export function albumCollapseProgress(bottom, toolbarBottom = 48) {
  return Math.max(0, Math.min(1, (toolbarBottom + 240 - bottom) / 180));
}
