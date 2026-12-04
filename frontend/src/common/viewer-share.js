import * as media from "common/media";
import Util from "common/util";

// canShareViewerFile checks whether the browser accepts this single-file payload.
export function canShareViewerFile(file) {
  try {
    return window.isSecureContext
      && typeof navigator.share === "function"
      && typeof navigator.canShare === "function"
      && navigator.canShare({ files: [file] });
  } catch {
    return false;
  }
}

// viewerShareMedia describes a Share rendition using only the indexed slide and client config.
export function viewerShareMedia(slide, { config, shortVideoDuration }) {
  const name = Util.stripBidiControls((slide.OriginalName || "").split(/[\\/]/).pop()).trim();
  const dot = name.lastIndexOf(".");
  const basename = (dot > 0 ? name.slice(0, dot) : name) || "photo";
  const animated = slide.Type === media.Animated;

  if (slide.Type === media.Video || animated) {
    const gif = /\.gif$/i.test(name) || slide.Mime === "image/gif";
    const url = Util.videoFormatUrl(slide.Hash, media.FormatAvc);
    // Keep the fetch on the application origin when playback is served through a CDN.
    const path = config.videoUri && url.startsWith(config.videoUri + "/") ? config.apiUri + url.slice(config.videoUri.length) : url;
    return {
      name: basename + ".mp4",
      type: "video/mp4",
      url: path,
      preload: animated && (gif || (slide.Duration > 0 && slide.Duration <= shortVideoDuration * 1e9)),
    };
  }

  // TODO: Share the original Android Motion Photo JPEG if messenger testing confirms motion is kept.
  const limit = Math.min(config.values.thumbPrecacheLimit || 720, 1920);
  let size = { size: "fit_720", w: 0 };
  for (const thumb of config.values.thumbs || []) {
    if (/^fit_\d+$/.test(thumb.size) && thumb.w <= limit && thumb.h <= limit && thumb.w > size.w) {
      size = thumb;
    }
  }

  return {
    name: basename + ".jpg",
    type: "image/jpeg",
    url: `${config.apiUri}/t/${slide.PreviewHash || slide.Hash}/${config.previewToken}/${size.size}?filename=1`,
    preload: true,
  };
}

// jpegAttachmentName reads the thumbnail server's attachment name and returns a safe JPEG basename.
function jpegAttachmentName(disposition) {
  if (!disposition) {
    return "";
  }

  const encoded = disposition.match(/^attachment;\s*filename\*=UTF-8''([^;\s]+)$/i)?.[1];
  let name = disposition.match(/^attachment;\s*filename="([^"]*)"$/i)?.[1] || "";
  if (encoded) {
    try {
      // Gin encodes UTF-8 filenames with Go's QueryEscape.
      name = decodeURIComponent(encoded.replace(/\+/g, " "));
    } catch {
      return "";
    }
  }

  const basename = Util.stripBidiControls(name.split(/[\\/]/).pop()).replace(/[:*?"<>|]/g, "_").trim();
  const stem = basename.replace(/\.[^.]*$/, "").replace(/^[.\s]+|[.\s]+$/g, "");
  return stem ? stem + ".jpg" : "";
}

// loadViewerShareFile fetches and validates the rendition before building its share payload.
export async function loadViewerShareFile(rendition, signal) {
  const response = await fetch(rendition.url, { signal });
  if (!response.ok || response.headers.has("X-Photoprism-Placeholder") || response.headers.get("content-type")?.split(";")[0].trim().toLowerCase() !== rendition.type) {
    throw new Error("Invalid share rendition");
  }
  const blob = await response.blob();
  if (!blob.size) {
    throw new Error("Empty share rendition");
  }
  const name = rendition.type === "image/jpeg" ? jpegAttachmentName(response.headers.get("content-disposition")) : "";
  return new File([blob], name || rendition.name, { type: rendition.type });
}
