import { PhotoTypes } from "options/options";

// enabled recognizes affirmative search filter values.
function enabled(value) {
  return value === true || value === "true" || value === 1 || value === "1";
}

// fixedPhotoType identifies the media type implied by a fixed filter or named search.
export function fixedPhotoType(staticFilter = {}, query = "") {
  const type = staticFilter.type || ["video", "live", "animated", "audio", "vector", "document", "raw"].find((key) => enabled(staticFilter[key]));
  if (type) {
    return type;
  }
  const search = typeof query === "string" ? query.trim().toLowerCase() : "";
  if (search === "vectors") {
    return "vector";
  }
  return search === "documents" ? "document" : "";
}

// photoTypeOptions limits the shared media types to the page's search scope.
export function photoTypeOptions(staticFilter = {}, query = "") {
  const fixedSearch = typeof query === "string" ? query.trim().toLowerCase() : "";
  if (fixedPhotoType(staticFilter, query)) {
    return [];
  }
  let allowed;
  if (enabled(staticFilter.photo) || fixedSearch === "mono:true quality:3 photo:true") {
    allowed = ["image", "live", "raw"];
  } else if (enabled(staticFilter.media)) {
    allowed = ["live", "video", "audio", "animated"];
  }
  return PhotoTypes().filter((item) => !allowed || allowed.includes(item.value));
}
