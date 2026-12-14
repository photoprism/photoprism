import { isAvc } from "common/export-media";
import * as media from "common/media";

// supportsViewerShare checks whether the browser exposes file sharing.
export function supportsViewerShare() {
  return window.isSecureContext && typeof navigator.share === "function" && typeof navigator.canShare === "function";
}

// canShareViewerFile checks whether the browser accepts this single-file payload.
export function canShareViewerFile(file) {
  try {
    return supportsViewerShare() && navigator.canShare({ files: [file] });
  } catch {
    return false;
  }
}

// viewerShareMedia describes a Share rendition using the loaded Photo and client config.
export function viewerShareMedia(photo, { config, shortVideoDuration }) {
  if (!photo || [media.Document, media.Audio].includes(photo.Type)) {
    return null;
  }

  const animated = photo.Type === media.Animated;
  const video = photo.Type === media.Video;
  const file = video ? photo.videoFile() : animated ? photo.animatedFile() : photo.primaryFile();
  if (!file?.Hash || file.Missing || file.Error) {
    return null;
  }

  const name = photo.shareFileName();
  if (video || animated) {
    const format = animated || !isAvc(file.Codec) ? "&format=avc" : "";
    return {
      name,
      type: "video/mp4",
      url: `${config.apiUri}/dl/${file.Hash}?t=${encodeURIComponent(config.downloadToken)}${format}`,
      preload: animated && file.Duration > 0 && file.Duration <= shortVideoDuration * 1e9,
    };
  }

  // TODO: Share the original Android Motion Photo JPEG if messenger testing confirms motion is kept.
  const limit = Math.min(config.values.thumbLimit ?? 1920, 1920);
  let size = "fit_720";
  let largest = 0;
  for (const thumb of config.values.thumbs || []) {
    const fit = /^fit_(\d+)$/.exec(thumb.size);
    if (fit && thumb.w <= limit && thumb.h <= limit && Number(fit[1]) > largest) {
      size = thumb.size;
      largest = Number(fit[1]);
    }
  }

  return {
    name,
    type: "image/jpeg",
    url: `${config.apiUri}/t/${file.Hash}/${config.previewToken}/${size}`,
    preload: true,
  };
}

// loadViewerShareFile fetches and validates the rendition before building its share payload.
export async function loadViewerShareFile(rendition, signal) {
  const response = await fetch(rendition.url, { signal });
  if (!response.ok || response.headers.get("content-type")?.split(";")[0].trim().toLowerCase() !== rendition.type) {
    throw new Error("Invalid share rendition");
  }
  const blob = await response.blob();
  if (!blob.size) {
    throw new Error("Empty share rendition");
  }
  return new File([blob], rendition.name, { type: rendition.type });
}
