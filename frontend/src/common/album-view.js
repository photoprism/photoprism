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

// albumCoverAppearance estimates the shade that gives white text the contrast ratio and whether bright detail needs a text outline.
function albumCoverAppearance(pixels, ratio = 4.5) {
  const limit = 1.05 / ratio - 0.05;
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
export const albumCoverBlur = 8;

// albumScrimEase lists the opacity of the scrim mask at each tenth of its fade, as --album-scrim-ease in albums.css does.
export const albumScrimEase = [0, 0.03, 0.1, 0.21, 0.35, 0.5, 0.65, 0.79, 0.9, 0.97, 1];

// albumScrimWeight returns the mask opacity at a distance into a fade of the given length, 1 for an unknown fade, and 0
// for an unknown distance, which assumes the text sits on the unblurred cover.
export function albumScrimWeight(distance, fade) {
  if (!(fade > 0)) {
    return 1;
  } else if (!Number.isFinite(distance)) {
    return 0;
  }
  const position = Math.min(1, Math.max(0, distance / fade)) * 10;
  const index = Math.min(9, Math.floor(position));
  return albumScrimEase[index] + (albumScrimEase[index + 1] - albumScrimEase[index]) * (position - index);
}

// albumCoverBlurred returns the colors a Gaussian backdrop blur shows inside the inner rectangle of the region, at a
// reduced resolution, mixed with the brightest unblurred colors where the blur shows only with the given weight. The region
// should extend three deviations past the rectangle; translucent input is returned unchanged.
export function albumCoverBlurred(pixels, width, height, inner = { left: 0, top: 0, width, height }, sigma = albumCoverBlur, weight = 1) {
  if (!(width > 0 && height > 0 && sigma > 0) || pixels.length !== width * height * 4) {
    return pixels;
  }
  for (let i = 3; i < pixels.length; i += 4) {
    if (pixels[i] < 255) {
      return pixels;
    }
  }

  // Averages blocks first, which adds little blur and keeps the Gaussian passes small.
  const scale = Math.max(1, Math.round(sigma / 3));
  const w = Math.ceil(width / scale);
  const h = Math.ceil(height / scale);
  const grid = new Float32Array(w * h * 3);
  const peaks = new Float32Array(w * h * 3);
  const counts = new Float32Array(w * h);
  for (let y = 0; y < height; y++) {
    const row = Math.floor(y / scale) * w;
    for (let x = 0, i = y * width * 4; x < width; x++, i += 4) {
      const cell = row + Math.floor(x / scale);
      for (let channel = 0; channel < 3; channel++) {
        grid[cell * 3 + channel] += pixels[i + channel];
        peaks[cell * 3 + channel] = Math.max(peaks[cell * 3 + channel], pixels[i + channel]);
      }
      counts[cell]++;
    }
  }
  for (let cell = 0; cell < counts.length; cell++) {
    grid[cell * 3] /= counts[cell];
    grid[cell * 3 + 1] /= counts[cell];
    grid[cell * 3 + 2] /= counts[cell];
  }

  const deviation = sigma / scale;
  const radius = Math.ceil(deviation * 3);
  const kernel = Array.from({ length: radius * 2 + 1 }, (_, i) => Math.exp(-((i - radius) ** 2) / (2 * deviation ** 2)));
  const total = kernel.reduce((sum, value) => sum + value, 0);
  const weights = kernel.map((value) => value / total);
  const top = Math.max(0, Math.floor(inner.top / scale));
  const bottom = Math.min(h, Math.ceil((inner.top + inner.height) / scale));
  const left = Math.max(0, Math.floor(inner.left / scale));
  const right = Math.min(w, Math.ceil((inner.left + inner.width) / scale));

  // The horizontal pass covers the rows the vertical pass reads; both repeat the outermost cells past the edges.
  const rows = new Float32Array(w * h * 3);
  for (let y = Math.max(0, top - radius); y < Math.min(h, bottom + radius); y++) {
    for (let x = left; x < right; x++) {
      for (let k = -radius; k <= radius; k++) {
        const cell = (y * w + Math.min(w - 1, Math.max(0, x + k))) * 3;
        const weight = weights[k + radius];
        rows[(y * w + x) * 3] += grid[cell] * weight;
        rows[(y * w + x) * 3 + 1] += grid[cell + 1] * weight;
        rows[(y * w + x) * 3 + 2] += grid[cell + 2] * weight;
      }
    }
  }
  const result = new Array(Math.max(0, bottom - top) * Math.max(0, right - left) * 4);
  let n = 0;
  for (let y = top; y < bottom; y++) {
    for (let x = left; x < right; x++) {
      let r = 0;
      let g = 0;
      let b = 0;
      for (let k = -radius; k <= radius; k++) {
        const cell = (Math.min(h - 1, Math.max(0, y + k)) * w + x) * 3;
        const weight = weights[k + radius];
        r += rows[cell] * weight;
        g += rows[cell + 1] * weight;
        b += rows[cell + 2] * weight;
      }
      // Where the blur shows only partly, the brightest unblurred pixel of the cell shows through. Deeper rows show
      // more blur, so the larger of the blurred and the mixed value bounds every row of the text.
      const cell = (y * w + x) * 3;
      const mix = (blurred, peak) => Math.round(Math.max(blurred, blurred * weight + peak * (1 - weight)));
      result[n++] = mix(r, peaks[cell]);
      result[n++] = mix(g, peaks[cell + 1]);
      result[n++] = mix(b, peaks[cell + 2]);
      result[n++] = 255;
    }
  }
  return result;
}

// albumCoverTone styles the caption and toolbar independently for white foregrounds.
// Large text, such as a title without a description, needs a contrast ratio of 3 instead of 4.5.
export function albumCoverTone(caption = [], toolbar = caption, captionRatio = 4.5) {
  const copy = albumCoverAppearance(caption, captionRatio);
  const controls = toolbar === caption && captionRatio === 4.5 ? copy : albumCoverAppearance(toolbar);
  return {
    "--album-cover-ink": "#fff",
    "--album-cover-shade": copy.shade,
    "--album-cover-outline": copy.outline,
    "--album-toolbar-shade": controls.shade,
    "--album-toolbar-outline": controls.outline,
  };
}

// albumCollapseProgress fades the toolbar over the final visible portion of the cover. It starts once less than 170px
// are left below the toolbar, which the lowest header still has at rest, and completes at 60px.
export function albumCollapseProgress(bottom, toolbarBottom = 48) {
  return Math.max(0, Math.min(1, (toolbarBottom + 170 - bottom) / 110));
}
