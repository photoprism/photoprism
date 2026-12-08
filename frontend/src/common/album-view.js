import { albumPhotoOptions, normalizeSort } from "common/sort";

// albumPhotoSort resolves the URL override or the album's saved sort order.
export function albumPhotoSort(query, saved) {
  return normalizeSort(query.order || saved, query.order && query.reverse, albumPhotoOptions(), "newest");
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
function albumCoverAppearance(pixels) {
  const limit = 1.05 / 4.5 - 0.05;
  const channels = [0, 0, 0];
  // Integer weights keep the outline thresholds exact for 8-bit pixels.
  const brightnessScale = 10_000;
  let lightest = 0;
  let darkest = 255 * brightnessScale;
  if (!pixels.length) {
    return { shade: "0.54", outline: 0 };
  }
  for (let i = 0; i < pixels.length; i += 4) {
    if (pixels[i + 3] < 255) {
      return { shade: "0.54", outline: 0 };
    }
    const brightness = 2126 * pixels[i] + 7152 * pixels[i + 1] + 722 * pixels[i + 2];
    lightest = Math.max(lightest, brightness);
    darkest = Math.min(darkest, brightness);
    for (let channel = 0; channel < 3; channel++) {
      channels[channel] = Math.max(channels[channel], pixels[i + channel] / 255);
    }
  }

  const outline = lightest >= 160 * brightnessScale && lightest - darkest >= 16 * brightnessScale ? 1 : 0;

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

// albumCoverBlur is the standard deviation of the caption and toolbar backdrop blur in CSS pixels.
export const albumCoverBlur = 12;

// albumCoverBlurred returns the box averages a blurred backdrop shows, so isolated bright detail needs less shade.
// Boxes as wide as the blur deviation start every half box and at the far edges; each keeps its least opaque alpha.
export function albumCoverBlurred(pixels, width, height, size = albumCoverBlur) {
  if (!(width > 0 && height > 0 && size > 1) || pixels.length !== width * height * 4) {
    return pixels;
  }
  const box = Math.min(size, width, height);
  // starts returns the box offsets along one axis, including one aligned to its far edge.
  const starts = (length) => {
    const step = Math.max(1, Math.floor(box / 2));
    const result = [];
    for (let start = 0; start + box <= length; start += step) {
      result.push(start);
    }
    if (result.at(-1) !== length - box) {
      result.push(length - box);
    }
    return result;
  };
  const result = [];
  for (const y of starts(height)) {
    for (const x of starts(width)) {
      const sum = [0, 0, 0];
      let alpha = 255;
      for (let row = y; row < y + box; row++) {
        for (let i = (row * width + x) * 4, end = i + box * 4; i < end; i += 4) {
          sum[0] += pixels[i];
          sum[1] += pixels[i + 1];
          sum[2] += pixels[i + 2];
          alpha = Math.min(alpha, pixels[i + 3]);
        }
      }
      result.push(...sum.map((value) => Math.round(value / (box * box))), alpha);
    }
  }
  return result;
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
