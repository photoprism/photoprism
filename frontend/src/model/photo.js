import memoizeOne from "memoize-one";
import RestModel from "model/rest";
import ModelCache from "model/model-cache";
import File from "model/file";
import Marker from "model/marker";
import { DateTime } from "luxon";
import { $config } from "app/session";
import $api from "common/api";
import { subscribeEntityActions } from "common/event";
import $util from "common/util";
import countries from "options/countries.json";
import { $gettext } from "common/gettext";
import { PhotoClipboard } from "common/clipboard";
import download from "common/download";
import * as src from "common/src";
import * as media from "common/media";
import * as formats from "options/formats";

export const YearUnknown = -1;
export const MonthUnknown = -1;
export const DayUnknown = -1;
export const TimeZoneUTC = "UTC";
export const TimeZoneLocal = "Local";

// isTimeZoneUTC reports whether the time zone is UTC.
export function isTimeZoneUTC(zone) {
  return typeof zone === "string" && zone.toLowerCase() === TimeZoneUTC.toLowerCase();
}

// isTimeZoneLocal reports whether the time zone is Local or not set, so the wall time is all that is known.
export function isTimeZoneLocal(zone) {
  return !zone || zone === TimeZoneLocal;
}

// isInReview reports whether a picture with the quality score is in review, which hidden pictures (-1) are not.
export function isInReview(quality) {
  return quality >= 0 && quality < 3;
}

// localTimeString formats the wall time of a date as the naive UTC timestamp stored in TakenAtLocal.
function localTimeString(date) {
  return date.toISO({ suppressMilliseconds: true, includeOffset: false }) + "Z";
}

export let BatchSize = 156;

// MaxLength mirrors the backend Set*-helper clips (txt.ClipShortText / ClipText)
// so UI validation matches what the server persists; keep in sync with details.go.
export const MaxLength = Object.freeze({
  Title: 200,
  Caption: 4096,
  Subject: 1024,
  Artist: 1024,
  Copyright: 1024,
  License: 1024,
  Keywords: 2048,
  Notes: 2048,
  Exposure: 64,
});

// Photo models core metadata for images and videos shown in the UI.
export class Photo extends RestModel {
  constructor(values) {
    super(values);
  }

  getDefaults() {
    return {
      ID: "",
      UID: "",
      DocumentID: "",
      Type: media.Image,
      TypeSrc: "",
      Stack: 0,
      Favorite: false,
      Private: false,
      Scan: false,
      Panorama: false,
      Projection: "",
      Portrait: false,
      TakenAt: "",
      TakenAtLocal: "",
      TakenSrc: "",
      TimeZone: "",
      Path: "",
      Color: -1,
      Name: "",
      OriginalName: "",
      Title: "",
      TitleSrc: "",
      Caption: "",
      CaptionSrc: "",
      Resolution: 0,
      Quality: 0,
      Faces: 0,
      Lat: 0.0,
      Lng: 0.0,
      Altitude: 0,
      Iso: 0,
      FocalLength: 0,
      FNumber: 0.0,
      Exposure: "",
      Views: 0,
      Camera: {},
      CameraID: 0,
      CameraMake: "",
      CameraModel: "",
      CameraType: "",
      CameraSerial: "",
      CameraSrc: "",
      Lens: {},
      LensID: 0,
      LensMake: "",
      LensModel: "",
      // "zz" mirrors the backend UnknownCountry default; without it the
      // required country rule flashes red between dialog mount and the
      // findCached() resolve that hydrates the real value.
      Country: "zz",
      Year: YearUnknown,
      Month: MonthUnknown,
      Day: DayUnknown,
      Details: {
        Keywords: "",
        KeywordsSrc: "",
        Notes: "",
        NotesSrc: "",
        Subject: "",
        SubjectSrc: "",
        Artist: "",
        ArtistSrc: "",
        Copyright: "",
        CopyrightSrc: "",
        License: "",
        LicenseSrc: "",
        Software: "",
        SoftwareSrc: "",
      },
      Files: [],
      Labels: [],
      Keywords: [],
      Albums: [],
      Cell: {},
      CellID: "",
      CellAccuracy: 0,
      Place: {},
      PlaceID: "",
      PlaceSrc: "",
      // Additional data in result lists.
      PlaceLabel: "",
      PlaceCity: "",
      PlaceState: "",
      PlaceCountry: "",
      FileUID: "",
      FileRoot: "",
      FileName: "",
      FileError: "",
      FileType: "",
      MediaType: "",
      FPS: 0.0,
      Frames: 0,
      Hash: "",
      Width: "",
      Height: "",
      // Details.
      DetailsKeywords: "",
      DetailsSubject: "",
      DetailsArtist: "",
      DetailsCopyright: "",
      DetailsLicense: "",
      // Date fields.
      CreatedAt: "",
      UpdatedAt: "",
      EditedAt: null,
      CheckedAt: null,
      DeletedAt: null,
    };
  }

  classes() {
    return this.generateClasses(this.isPlayable(), PhotoClipboard.has(this), this.Portrait, this.Favorite, this.Private, this.isStack());
  }

  generateClasses = memoizeOne((isPlayable, isInClipboard, portrait, favorite, isPrivate, isStack) => {
    let classes = ["is-photo", "uid-" + this.UID, "type-" + this.Type];

    if (isPlayable) {
      classes.push("is-playable");
    }
    if (isInClipboard) {
      classes.push("is-selected");
    }
    if (portrait) {
      classes.push("is-portrait");
    }
    if (favorite) {
      classes.push("is-favorite");
    }
    if (isPrivate) {
      classes.push("is-private");
    }
    if (isStack) {
      classes.push("is-stack");
    }

    return classes;
  });

  localDayString() {
    if (!this.TakenAtLocal) {
      return new Date().getDate().toString().padStart(2, "0");
    }

    if (!this.Day) {
      return this.TakenAtLocal.substring(8, 10);
    } else if (this.Day <= 0) {
      return "01";
    }

    return this.Day.toString().padStart(2, "0");
  }

  localMonthString() {
    if (!this.TakenAtLocal) {
      return (new Date().getMonth() + 1).toString().padStart(2, "0");
    }

    if (!this.Month || this.Month <= 0) {
      return this.TakenAtLocal.substring(5, 7);
    }

    return this.Month.toString().padStart(2, "0");
  }

  localYearString() {
    if (!this.TakenAtLocal) {
      return new Date().getFullYear().toString().padStart(4, "0");
    }

    if (!this.Year || this.Year <= 1000) {
      return this.TakenAtLocal.substring(0, 4);
    }

    return this.Year.toString();
  }

  // localDateString combines calendar fields and wall time in the current time zone.
  localDateString(time) {
    if (!this.localYearString()) {
      return this.TakenAtLocal;
    }

    let date = this.localYearString() + "-" + this.localMonthString() + "-" + this.localDayString();

    if (!time) {
      time = this.TakenAtLocal.substring(11, 19);
    }

    return `${date}T${time}${this.currentTimeZoneUTC() ? "Z" : ""}`;
  }

  getTimeZone() {
    if (this.TimeZone) {
      return this.TimeZone;
    }

    return "";
  }

  // timeIsUTC reports whether the displayed time uses UTC.
  timeIsUTC() {
    return this.currentTimeZoneUTC();
  }

  getDateTime() {
    if (this.timeIsUTC()) {
      return DateTime.fromISO(this.TakenAt).toUTC();
    } else {
      return DateTime.fromISO(this.TakenAtLocal).toUTC();
    }
  }

  // setValues also resets the time anchor when the values carry a time or zone, since they are the known time again.
  setValues(values, scalarOnly) {
    if (values && ["TakenAt", "TakenAtLocal", "TimeZone"].some((key) => Object.hasOwn(values, key))) {
      this.__timeAnchor = null;
    }

    return super.setValues(values, scalarOnly);
  }

  // rollback also resets the time anchor to the saved values.
  rollback() {
    this.__timeAnchor = null;
    return super.rollback();
  }

  // timeAnchor returns the known time that time zone changes start from: the time entered last with
  // setLocalTime, or else the saved one, so changing the zone several times gives the same result as once.
  timeAnchor() {
    if (this.__timeAnchor) {
      return this.__timeAnchor;
    }

    return {
      fromUTC: this.originalTimeZoneUTC(),
      TakenAt: this.originalValue("TakenAt"),
      TakenAtLocal: this.originalValue("TakenAtLocal"),
    };
  }

  // setLocalTime sets the capture time from the date parts and a wall time in the current zone,
  // and makes it the known time for later zone changes. It returns the parsed local date.
  setLocalTime(time) {
    const localDate = this.localDate(time);

    if (!localDate.isValid) {
      return localDate;
    }

    this.TakenAtLocal = localTimeString(localDate);

    if (!isTimeZoneLocal(this.TimeZone)) {
      this.TakenAt = localDate.toUTC().toISO({ suppressMilliseconds: true });
    }

    this.__timeAnchor = { fromUTC: this.currentTimeZoneUTC(), TakenAt: this.TakenAt, TakenAtLocal: this.TakenAtLocal };

    return localDate;
  }

  // changeTimeZone sets a new zone without editing the time: a known UTC time is converted to the local time
  // in that zone, and a known local time is kept, see timeAnchor. Month and Year follow only while all finer
  // date parts are known, since an unknown day leaves a placeholder.
  changeTimeZone(zone) {
    if (zone === this.TimeZone) {
      return;
    }

    const anchor = this.timeAnchor();
    const toLocal = isTimeZoneLocal(zone);
    const taken =
      anchor.fromUTC && !toLocal
        ? DateTime.fromISO(anchor.TakenAt, { zone: "UTC" }).setZone(zone)
        : DateTime.fromISO(anchor.TakenAtLocal, { zone: "UTC" }).setZone(toLocal ? "UTC" : zone, { keepLocalTime: true });

    if (!taken.isValid) {
      return;
    }

    this.TimeZone = zone;
    this.TakenAtLocal = localTimeString(taken);
    this.TakenAt = taken.toUTC().toISO({ suppressMilliseconds: true });

    if (this.Day > 0) {
      this.Day = taken.day;
      if (this.Month > 0) {
        this.Month = taken.month;
        if (this.Year > 0) {
          this.Year = taken.year;
        }
      }
    }
  }

  currentTimeZoneUTC() {
    return isTimeZoneUTC(this.getTimeZone());
  }

  // originalTimeZoneUTC reports whether the saved time zone is UTC.
  originalTimeZoneUTC() {
    return isTimeZoneUTC(this.originalValue("TimeZone"));
  }

  localDate(time) {
    if (!this.TakenAtLocal) {
      return this.utcDate();
    }

    const iso = this.localDateString(time);
    const zone = this.getTimeZone();

    // A Local wall time is naive, so it is read as UTC rather than in the browser's zone.
    return DateTime.fromISO(iso, { zone: isTimeZoneLocal(zone) ? "UTC" : zone });
  }

  utcDate() {
    return this.generateUtcDate(this.TakenAt);
  }

  generateUtcDate = memoizeOne((takenAt) => {
    return DateTime.fromISO(takenAt).toUTC();
  });

  getOriginalName() {
    const file = this.originalFile();
    return this.generateOriginalName(file);
  }

  generateOriginalName = memoizeOne((file) => {
    let name = "";

    if (file) {
      if (file.OriginalName) {
        name = file.OriginalName;
      } else if (file.Name) {
        name = file.Name;
      }
    }

    if (!name) {
      if (this.OriginalName) {
        name = this.OriginalName;
      } else if (this.FileName) {
        name = this.FileName;
      } else if (this.Name) {
        name = this.Name;
      } else {
        return $gettext("Unknown");
      }
    }

    return this.fileBase(name);
  });

  // shareFileName names the JPEG or AVC rendition using the configured download naming policy.
  shareFileName(type = $config.getSettings()?.download?.name) {
    const original = this.originalFile();
    const name = type === "original" ? original?.OriginalName || original?.Name : original?.Name;
    const ext = [media.Video, media.Animated].includes(this.Type) ? ".mp4" : ".jpg";
    const base = this.fileBase((name || "").replaceAll("\\", "/")).replace(/\.[^.]+$/, "").replace(/[:*?"<>|]/g, "_").trim();

    if (type === "share") {
      const title = $util.slugifyLabelTitle(this.Title);
      const taken = DateTime.fromISO(this.TakenAtLocal || this.TakenAt, { zone: "UTC" });
      if (title && taken.isValid && taken.year > 1) {
        return (taken.toFormat("yyyyLLdd-HHmmss") + "-" + title).slice(0, 120).replace(/-+$/, "") + ext;
      }
    }

    return (Array.from(base).slice(0, 120).join("").trimEnd() || "photo") + ext;
  }

  baseName(truncate) {
    let result = this.fileBase(this.FileName ? this.FileName : this.primaryFile().Name);

    if (truncate) {
      result = $util.truncate(result, truncate, "…");
    }

    return result;
  }

  // fileBase returns the last element of a file path, without bidi and other control characters.
  fileBase(name) {
    let result = name;
    const slash = result.lastIndexOf("/");

    if (slash >= 0) {
      result = name.substring(slash + 1);
    }

    return $util.stripBidiControls(result);
  }

  getEntityName() {
    return this.Title;
  }

  getHiddenReason = () => {
    return this.generateHiddenReason(this.FileError, this.Files);
  };

  generateHiddenReason = memoizeOne((fileError, files) => {
    if (fileError && typeof fileError === "string" && fileError.trim()) {
      return fileError.trim();
    }

    if (!Array.isArray(files) || files.length < 1) {
      return "";
    }

    let file = files.find((f) => !!f.Primary && f.Error);
    if (!file) {
      file = files.find((f) => !!f.Error);
    }

    if (!file || !file.Error) {
      return "";
    }

    return String(file.Error).trim();
  });

  getTitle() {
    return this.Title;
  }

  getGoogleMapsLink() {
    return "https://www.google.com/maps/place/" + this.Lat + "," + this.Lng;
  }

  refreshFileAttr() {
    const file = this.primaryFile();

    if (!file || !file.Hash) {
      return;
    }

    this.Hash = file.Hash;
    this.Width = file.Width;
    this.Height = file.Height;
  }

  isPlayable() {
    return this.generateIsPlayable(this.Type, this.Files);
  }

  generateIsPlayable = memoizeOne((type, files) => {
    if (type === media.Animated || type === media.Audio) {
      return true;
    } else if (!files) {
      return false;
    }

    return files.some((f) => f.Video);
  });

  isStack() {
    return this.generateIsStack(this.Type, this.Files);
  }

  generateIsStack = memoizeOne((type, files) => {
    if (type !== media.Image) {
      return false;
    } else if (!files) {
      return false;
    } else if (files.length < 2) {
      return false;
    }

    let jpegs = 0;

    this.Files.forEach((f) => {
      if (f && f.FileType === media.FormatJpeg) {
        jpegs++;
      }
    });

    return jpegs > 1;
  });

  videoParams() {
    const uri = this.videoUrl();

    if (!uri) {
      return { error: "no video selected" };
    }

    let main = this.primaryFile();
    let file = this.videoFile();

    if (!file) {
      file = main;
    }

    const vw = Math.max(document.documentElement.clientWidth, window.innerWidth || 0);
    const vh = Math.max(document.documentElement.clientHeight, window.innerHeight || 0);

    let actualWidth = 640;
    let actualHeight = 480;

    if (file.Width > 0) {
      actualWidth = file.Width;
    } else if (main && main.Width > 0) {
      actualWidth = main.Width;
    }

    if (file.Height > 0) {
      actualHeight = file.Height;
    } else if (main && main.Height > 0) {
      actualHeight = main.Height;
    }

    let width = actualWidth;
    let height = actualHeight;

    if (vw < width + 90) {
      let newWidth = vw - 100;
      height = Math.ceil(newWidth * (actualHeight / actualWidth));
      width = newWidth;
    }

    if (vh < height + 90) {
      let newHeight = vh - 100;
      width = Math.ceil(newHeight * (actualWidth / actualHeight));
      height = newHeight;
    }

    const loop = this.Type === media.Animated || (file.Duration >= 0 && file.Duration <= 5000000000);
    const poster = this.thumbnailUrl("fit_720");
    const error = false;

    return { width, height, loop, poster, uri, error };
  }

  videoFile() {
    return this.getVideoFileFromFiles(this.Files);
  }

  getVideoFileFromFiles = memoizeOne((files) => {
    if (!files) {
      return false;
    }

    let file = files.find((f) => f.Codec === media.CodecAvc1);

    if (!file) {
      file = files.find((f) => f.FileType === media.FormatMp4);
    }

    if (!file) {
      file = files.find((f) => !!f.Video);
    }

    if (!file) {
      file = this.animatedFile();
    }

    return file;
  });

  animatedFile() {
    if (!this.Files) {
      return false;
    }

    return this.Files.find((f) => f.FileType === media.FormatGif || !!f.Frames || !!f.Duration);
  }

  videoContentType() {
    const file = this.videoFile();

    if (file) {
      return $util.videoContentType(file?.Codec, file?.Mime);
    } else {
      return media.ContentTypeMp4AvcMain;
    }
  }

  videoCodec() {
    const file = this.videoFile();

    if (file) {
      return file?.Codec;
    } else {
      return "";
    }
  }

  videoUrl() {
    const file = this.videoFile();

    return $util.videoUrl(file ? file.Hash : this.Hash, file?.Codec, file?.Mime);
  }

  primaryFile() {
    return this.generatePrimaryFile(this.Files);
  }

  generatePrimaryFile = memoizeOne((files) => {
    if (!files) {
      return this;
    }

    // Return the primary image, if found.
    let file = files.find((f) => !!f.Primary);

    // Found?
    if (file) {
      return file;
    }

    // Find and return the first JPEG or PNG image otherwise.
    file = files.find((f) => f.FileType === media.FormatJpeg || f.FileType === media.FormatPng);

    // Found?
    if (file) {
      return file;
    }

    return files.find((f) => !f.Sidecar);
  });

  originalFile() {
    // Default to main file if there is only one.
    if (this.Files?.length < 2) {
      return this.primaryFile();
    }

    // If there are multiple files, find the first one with
    // a format other than JPEG, e.g. RAW or Live.
    return this.generateOriginalFile(this.Files);
  }

  generateOriginalFile = memoizeOne((files) => {
    if (!files) {
      return this;
    }

    // Skip files flagged as missing, as they can be neither shown nor downloaded; the primary file stays the fallback.
    const present = files.filter((f) => !f.Missing);
    let file;

    // Find file with matching media type.
    switch (this.Type) {
      case media.Animated:
        file = present.find((f) => f.MediaType === media.Image && f.Root === "/");
        break;
      case media.Live:
        file = present.find((f) => (f.MediaType === media.Video || f.MediaType === media.Live || f.Video) && f.Root === "/");
        break;
      case media.Video:
        file = present.find((f) => (f.MediaType === media.Video || f.Video) && f.Root === "/");
        break;
      case media.Raw:
      case media.Vector:
        file = present.find((f) => f.MediaType === this.Type && f.Root === "/");
        break;
    }

    // Found?
    if (file) {
      return file;
    }

    // Find first original media file with a format other than JPEG.
    file = present.find((f) => !f.Sidecar && f.FileType !== media.FormatJpeg && f.Root === "/");

    // Found?
    if (file) {
      return file;
    }

    // Find and return the primary JPEG or PNG otherwise.
    return this.generatePrimaryFile(files);
  });

  jpegFiles() {
    if (!this.Files) {
      return [this];
    }

    return this.Files.filter((f) => f.FileType === media.FormatJpeg || f.FileType === media.FormatPng);
  }

  // Returns the primary file hash if it exists,
  // otherwise the best matching non-sidecar file hash.
  fileHash() {
    return this.generateFileHash(this.Files, this.Hash);
  }

  generateFileHash = memoizeOne((files, hash) => {
    // Get hash from file properties if a list of files exists and is not empty.
    if (files && files.length > 0) {
      // Use primary file hash, if exists.
      let file = files.find((f) => !!f.Primary && f.Hash);
      if (file) {
        return file.Hash;
      }

      // Use first JPEG or PNG file hash, if exists.
      file = files.find((f) => (f.FileType === media.FormatJpeg || f.FileType === media.FormatPng) && !f.Missing && f.Hash);
      if (file) {
        return file.Hash;
      }

      // Use first video file hash, if exists.
      file = files.find((f) => !!f.Video && !f.Missing && f.Hash);
      if (file) {
        return file.Hash;
      }

      // Use first non sidecar file hash, if exists.
      file = files.find((f) => !f.Sidecar && !f.Missing && f.Hash);
      if (file) {
        return file.Hash;
      }
    }

    // Return an empty string if hash is not a string.
    if (typeof hash !== "string") {
      return "";
    }

    // Default to the photo's hash property (can be empty).
    return hash;
  });

  fileModels() {
    let result = [];

    if (!this.Files) {
      return result;
    }

    this.Files.forEach((f) => {
      result.push(new File(f));
    });

    // Get main file UID so it can be sorted first.
    const mainUID = this.originalFile()?.UID;

    result.sort((a, b) => {
      if (mainUID) {
        // Ensure that the main file is sorted first.
        if (mainUID === a.UID) {
          return -1;
        } else if (mainUID === b.UID) {
          return 1;
        }
      }

      if (a.Primary > b.Primary) {
        return -1;
      } else if (a.Primary < b.Primary) {
        return 1;
      }

      return a.Name.localeCompare(b.Name);
    });

    return result;
  }

  // Returns the thumbnail URL of the primary file,
  // or otherwise the best matching non-sidecar file.
  thumbnailUrl(size) {
    return this.generateThumbnailUrl(this.fileHash(), $config.staticUri, $config.contentUri, $config.previewToken, size);
  }

  generateThumbnailUrl = memoizeOne((fileHash, staticUri, contentUri, previewToken, size) => {
    if (!fileHash) {
      return `${staticUri}/img/404.jpg`;
    }

    return `${contentUri}/t/${fileHash}/${previewToken}/${size}`;
  });

  // Returns the download URL for the primary file if it is set in Files
  // or if there is no list of files (otherwise the best matching image
  // or video file).
  getDownloadUrl() {
    return `${$config.apiUri}/dl/${this.fileHash()}?t=${$config.downloadToken}`;
  }

  // isVideoFileKept checks if a file of a video is a video, a live photo part, or a metadata sidecar.
  isVideoFileKept(file) {
    return file.MediaType === media.Video || file.MediaType === media.Live || file.MediaType === media.Sidecar || !!file.Video || !!file.Sidecar;
  }

  // Downloads all related files if they exist and depending on the settings.
  // Returns { downloaded, skipped } so callers can report the outcome.
  downloadAll() {
    const s = $config.getSettings();

    if (!s || !s.features || !s.download || !s.features.download || s.download.disabled) {
      console.log("download: disabled in settings", s.features, s.download);
      return { downloaded: 0, skipped: 0 };
    }

    const token = $config.downloadToken;

    if (!this.Files) {
      // Download primary file if no list of Files is specified.
      const hash = this.fileHash();

      if (hash) {
        download(`${$config.apiUri}/dl/${hash}?t=${token}`, this.baseName(false));
        return { downloaded: 1, skipped: 0 };
      } else if ($config.debug) {
        console.log("download: failed, empty file hash", this);
      }

      return { downloaded: 0, skipped: 0 };
    }

    let downloaded = 0;
    let skipped = 0;

    let files = this.Files;

    // Start the video files of a video first, since some browsers keep only the first of several downloads.
    if (this.Type === media.Video) {
      const isVideo = (file) => !!file && (file.MediaType === media.Video || !!file.Video);
      files = [...files.filter(isVideo), ...files.filter((file) => !isVideo(file))];
    }

    files.forEach((file) => {
      if (!file || !file.Hash) {
        return;
      }

      // Skip files the server has flagged as missing, since their download would fail.
      if (file.Missing) {
        if ($config.debug) {
          console.log(`download: skipped missing file ${file.Name}`);
        }
        skipped++;
        return;
      }

      // Originals only?
      if (s.download.originals && file.Root !== "/") {
        // Don't download broken files and sidecars.
        if ($config.debug) {
          console.log(`download: skipped ${file.Root} file ${file.Name}`);
        }
        skipped++;
        return;
      }

      // Skip metadata sidecar files?
      if (!s.download.mediaSidecar && (file.MediaType === media.Sidecar || file.Sidecar)) {
        // Don't download broken files and sidecars.
        if ($config.debug) {
          console.log(`download: skipped sidecar file ${file.Name}`);
        }
        skipped++;
        return;
      }

      // Skip RAW images?
      if (!s.download.mediaRaw && (file.MediaType === media.Raw || file.FileType === media.Raw)) {
        if ($config.debug) {
          console.log(`download: skipped raw file ${file.Name}`);
        }
        skipped++;
        return;
      }

      // Skip generated still images of videos, i.e. files outside the originals folder that
      // are neither a video, a live photo part, nor a metadata sidecar.
      if (this.Type === media.Video && typeof file.Root === "string" && file.Root !== "/" && !this.isVideoFileKept(file)) {
        if ($config.debug) {
          console.log(`download: skipped video still ${file.Name}`);
        }
        skipped++;
        return;
      }

      download(`${$config.apiUri}/dl/${file.Hash}?t=${token}`, this.fileBase(file.Name));
      downloaded++;
    });

    return { downloaded, skipped };
  }

  calculateSize(width, height) {
    if (width >= this.Width && height >= this.Height) {
      // Smaller
      return { width: this.Width, height: this.Height };
    }

    const srcAspectRatio = this.Width / this.Height;
    const maxAspectRatio = width / height;

    let newW, newH;

    if (srcAspectRatio > maxAspectRatio) {
      newW = width;
      newH = Math.ceil(newW / srcAspectRatio);
    } else {
      newH = height;
      newW = Math.ceil(newH * srcAspectRatio);
    }

    return { width: newW, height: newH };
  }

  getDateString(showTimeZone) {
    return this.generateDateString(showTimeZone, this.TakenAt, this.Year, this.Month, this.Day, this.TimeZone);
  }

  generateDateString = memoizeOne((showTimeZone, takenAt, year, month, day, timeZone) => {
    if (!takenAt || year === YearUnknown) {
      return $gettext("Unknown");
    } else if (month === MonthUnknown) {
      return this.localYearString();
    } else if (day === DayUnknown) {
      return this.localDate().toLocaleString({
        month: formats.long,
        year: formats.num,
      });
    } else if (timeZone && timeZone !== TimeZoneLocal) {
      if (showTimeZone) {
        return this.localDate().toLocaleString(formats.DATETIME_LONG_TZ);
      } else {
        return this.localDate().toLocaleString(formats.DATETIME_LONG);
      }
    }

    return this.localDate().toLocaleString(DateTime.DATE_HUGE);
  });

  shortDateString = () => {
    return this.generateShortDateString(this.TakenAt, this.Year, this.Month, this.Day);
  };

  generateShortDateString = memoizeOne((takenAt, year, month, day) => {
    if (!takenAt || year === YearUnknown) {
      return $gettext("Unknown");
    } else if (month === MonthUnknown) {
      return this.localYearString();
    } else if (day === DayUnknown) {
      return this.localDate().toLocaleString({ month: "long", year: "numeric" });
    }

    return this.localDate().toLocaleString({ day: "numeric", month: "numeric", year: "numeric" });
  });

  hasLocation() {
    return this.Lat !== 0 || this.Lng !== 0;
  }

  countryName() {
    if (this.Country !== "zz") {
      const country = countries.find((c) => c.Code === this.Country);

      if (country) {
        return country.Name;
      }
    }

    return $gettext("Unknown");
  }

  // Localized location label with the "Unknown" fallback — for views
  // that render the placeholder as an edit prompt (cards, list, edit
  // dialog). Read-only renderers should use `placeName()`.
  locationInfo() {
    return this.placeName() || $gettext("Unknown");
  }

  // Returns the place label, or "" when the photo has no real
  // geocoding data. Read-only callers gate row visibility on this.
  placeName() {
    return this.generatePlaceName(this.PlaceID, this.Country, this.Place, this.PlaceLabel);
  }

  generatePlaceName = memoizeOne((placeId, countryCode, place, placeLabel) => {
    let label = "";

    if (placeId === "zz" && countryCode && countryCode !== "zz") {
      const country = countries.find((c) => c.Code === countryCode);
      if (country) {
        return country.Name;
      }
    } else if (place && place.Label) {
      label = place.Label;
    }

    if (!label) {
      label = placeLabel || "";
    }

    // Strip the DB literal from UnknownPlace (`internal/entity/place.go`).
    // Backend-set, not translated — safe to compare.
    return label === "Unknown" ? "" : label;
  });

  addSizeInfo(file, info) {
    if (!file) {
      return;
    }

    if (file?.Pages > 0) {
      info.push(file.Pages + " " + $gettext("Pages"));
    }

    if (file?.MediaType !== media.Document) {
      if (file.Width && file.Height) {
        info.push(file.Width + " × " + file.Height);
      } else if (!file.Primary) {
        let primary = this.primaryFile();
        if (primary && primary.Width && primary.Height) {
          info.push(primary.Width + " × " + primary.Height);
        }
      }
    }

    if (!file.Size) {
      return;
    }

    info.push($util.formatBytes(file.Size));
  }

  vectorFile() {
    if (!this.Files) {
      return this;
    }

    return this.Files.find((f) => f.MediaType === media.Document || f.MediaType === media.Vector || f.FileType === media.FormatSVG);
  }

  getVectorInfo = () => {
    let file = this.vectorFile() || this.primaryFile();
    return this.generateVectorInfo(file);
  };

  generateVectorInfo = memoizeOne((file) => {
    if (!file) {
      return $gettext("Unknown");
    }

    const info = [];

    if (file.MediaType === media.Vector || file.MediaType === media.Document) {
      info.push($util.fileType(file.FileType));
    } else {
      info.push($gettext("Unknown"));
    }

    this.addSizeInfo(file, info);

    return info.join(", ");
  });

  // Example: 1:03:46, HEVC, 1440 × 1920, 4.2 MB
  getVideoInfo = () => {
    let file = this.videoFile() || this.primaryFile();
    return this.generateVideoInfo(this.Camera, this.CameraID, this.CameraMake, this.CameraModel, file);
  };

  generateVideoInfo = memoizeOne((camera, cameraId, cameraMake, cameraModel, file) => {
    if (!file) {
      return $gettext("Video");
    }

    const info = [];

    if (file.Duration > 0) {
      info.push($util.formatDuration(file.Duration));
    }

    if (file.Codec) {
      info.push($util.formatCodec(file.Codec));
    } else if (file.FileType) {
      info.push($util.formatCodec(file.FileType));
    }

    this.addSizeInfo(file, info);

    if (!info.length) {
      return $gettext("Video");
    }

    return info.join(", ");
  });

  // Example: 1:03:46
  getDurationInfo = () => {
    let file = this.videoFile() || this.primaryFile();
    return this.generateDurationInfo(file);
  };

  generateDurationInfo = memoizeOne((file) => {
    if (!file) {
      return "▶";
    } else if (file.Duration && file.Duration > 0) {
      return $util.formatDuration(file.Duration);
    }

    if (file.Codec) {
      return $util.formatCodec(file.Codec);
    } else if (file.FileType) {
      return $util.formatCodec(file.FileType);
    }

    return "▶";
  });

  // Example: Apple iPhone 12 Pro Max, DNG, 4032 × 3024, 32.9 MB
  getCameraInfo() {
    return this.generateCameraInfo(this.Camera, this.CameraID, this.CameraMake, this.CameraModel, this.Iso, this.Exposure);
  }

  generateCameraInfo = memoizeOne((camera, cameraId, cameraMake, cameraModel, iso, exposure) => {
    let info = [];

    // Return only the complete camera name if the original is or contains a video.
    info.push($util.formatCamera(camera, cameraId, cameraMake, cameraModel, true));

    if (iso) {
      info.push("ISO " + iso);
    }

    if (exposure) {
      info.push(exposure);
    }

    if (!info.length) {
      return $gettext("Unknown");
    }

    return info.join(", ");
  });

  // Example: DNG, 4032 × 3024, 32.9 MB
  getImageInfo = () => {
    let file = this.originalFile() || this.videoFile();
    return this.generateImageInfo(file);
  };

  generateImageInfo = memoizeOne((file) => {
    let info = [];

    if (file && file.Width && file.Codec) {
      info.push($util.formatCodec(file.Codec));
    }

    this.addSizeInfo(file, info);

    if (!info.length) {
      return $gettext("Unknown");
    }

    return info.join(", ");
  });

  // Example: iPhone 12 Pro Max 5.1mm ƒ/1.6, 26mm, ISO32, 1/4525
  getLensInfo() {
    return this.generateLensInfo(this.Lens, this.LensID, this.LensMake, this.LensModel, this.CameraModel, this.FNumber, this.FocalLength);
  }

  generateLensInfo = memoizeOne((lens, lensId, lensMake, lensModel, cameraModel, fNumber, focalLength) => {
    let info = [];
    const id = lensId ? lensId : lens && lens.ID ? lens.ID : 1;
    const make = lensMake ? lensMake : lens && lens.Make ? lens.Make : "";
    const model = (lensModel ? lensModel : lens && lens.Model ? lens.Model : "").replace("f/", "ƒ/");

    // Example: EF-S18-55mm f/3.5-5.6 IS STM
    if (id > 1) {
      if (!model && !!make) {
        info.push(make);
      } else if (model.length > 45) {
        return model;
      } else if (model) {
        info.push(model);
      }
    }

    if (focalLength) {
      info.push(focalLength + "mm");
    }

    if (fNumber && (!model || !model.endsWith(fNumber.toString()))) {
      info.push("ƒ/" + fNumber);
    }

    if (!info.length) {
      return $gettext("Unknown");
    }

    return info.join(", ");
  });

  getExifInfo() {
    const parts = [];
    if (this.FocalLength) {
      parts.push(this.FocalLength + "mm");
    }
    if (this.FNumber) {
      parts.push("\u0192/" + this.FNumber);
    }
    if (this.Iso) {
      parts.push("ISO " + this.Iso);
    }
    if (this.Exposure) {
      parts.push(this.Exposure);
    }
    return parts.join(" \u2022 ");
  }

  getCamera() {
    if (this.Camera) {
      return this.Camera.Make + " " + this.Camera.Model;
    } else if (this.CameraModel) {
      return this.CameraMake + " " + this.CameraModel;
    }

    return $gettext("Unknown");
  }

  // archive moves the photo to the archive (soft delete). No local flag flip:
  // Photo consumers don't read .Archived (Thumb carries that state); the grid
  // refreshes via the photos.archived WS handler.
  archive() {
    return $api.post("batch/photos/archive", { photos: [this.getId()] });
  }

  approve() {
    return $api.post(this.getEntityResource() + "/approve");
  }

  toggleLike() {
    const favorite = !this.Favorite;
    const elements = document.querySelectorAll(`.uid-${this.UID}`);

    if (favorite) {
      elements.forEach((el) => el.classList.add("is-favorite"));
      return $api.post(this.getEntityResource() + "/like");
    } else {
      elements.forEach((el) => el.classList.remove("is-favorite"));
      return $api.delete(this.getEntityResource() + "/like");
    }
  }

  togglePrivate() {
    this.Private = !this.Private;

    return $api.put(this.getEntityResource(), { Private: this.Private });
  }

  setPrimaryFile(fileUID) {
    return $api.post(`${this.getEntityResource()}/files/${fileUID}/primary`).then((r) => Promise.resolve(this.setValues(r.data)));
  }

  unstackFile(fileUID) {
    return $api.post(`${this.getEntityResource()}/files/${fileUID}/unstack`).then((r) => Promise.resolve(this.setValues(r.data)));
  }

  deleteFile(fileUID) {
    return $api.delete(`${this.getEntityResource()}/files/${fileUID}`).then((r) => Promise.resolve(this.setValues(r.data)));
  }

  changeFileOrientation(file) {
    // Return if no file was provided.
    if (!file) {
      return Promise.resolve(this);
    }

    // Get updated values.
    const values = file.getValues(true);

    // Return if no values were changed.
    if (Object.keys(values).length === 0) {
      return Promise.resolve(this);
    }

    // Change file orientation.
    return $api.put(`${this.getEntityResource()}/files/${file.UID}/orientation`, values).then((r) => Promise.resolve(this.setValues(r.data)));
  }

  like() {
    this.Favorite = true;
    return $api.post(this.getEntityResource() + "/like");
  }

  unlike() {
    this.Favorite = false;
    return $api.delete(this.getEntityResource() + "/like");
  }

  addLabel(name) {
    return $api.post(this.getEntityResource() + "/label", { Name: name, Priority: 10 }).then((r) => Promise.resolve(this.setValues(r.data)));
  }

  activateLabel(id) {
    return $api.put(this.getEntityResource() + "/label/" + id, { Uncertainty: 0 }).then((r) => Promise.resolve(this.setValues(r.data)));
  }

  renameLabel(id, name) {
    return $api.put(this.getEntityResource() + "/label/" + id, { Label: { Name: name } }).then((r) => Promise.resolve(this.setValues(r.data)));
  }

  removeLabel(id) {
    return $api.delete(this.getEntityResource() + "/label/" + id).then((r) => Promise.resolve(this.setValues(r.data)));
  }

  // addToAlbum adds this photo to the album, then evicts and refetches so
  // this.Albums reflects the saved state without waiting on a WS round-trip.
  // Distinct from Thumb.addToAlbum (grid layer, Removed flag); both contracts
  // are pinned in tests.
  addToAlbum(albumUID) {
    if (!albumUID) {
      return Promise.resolve(this);
    }
    return $api
      .post(`albums/${albumUID}/photos`, { photos: [this.UID] })
      .then(() => {
        Photo.evictCache(this.UID);
        return this.find(this.UID);
      })
      .then((photo) => Promise.resolve(this.setValues(photo.getValues())));
  }

  // removeFromAlbum mirrors addToAlbum's evict + refind pattern.
  removeFromAlbum(albumUID) {
    if (!albumUID) {
      return Promise.resolve(this);
    }
    return $api
      .delete(`albums/${albumUID}/photos`, { data: { photos: [this.UID] } })
      .then(() => {
        Photo.evictCache(this.UID);
        return this.find(this.UID);
      })
      .then((photo) => Promise.resolve(this.setValues(photo.getValues())));
  }

  getMarkers(valid) {
    let result = [];

    let file = this.Files.find((f) => !!f.Primary);

    if (!file || !file.Markers) {
      return result;
    }

    file.Markers.forEach((m) => {
      if (valid && m.Invalid) {
        return;
      }

      result.push(new Marker(m));
    });

    return result;
  }

  // trimInputs strips whitespace from MaxLength fields; Subject/Artist/etc. live under Details.
  trimInputs() {
    for (const key of Object.keys(MaxLength)) {
      if (typeof this[key] === "string") {
        this[key] = this[key].trim();
        continue;
      }
      if (this.Details && typeof this.Details[key] === "string") {
        this.Details[key] = this.Details[key].trim();
      }
    }
  }

  // mergeUnchanged copies the editable text fields and their sources from values into fields without
  // unsaved edits and records them as saved, so a refresh from the server never discards local edits.
  mergeUnchanged(values) {
    if (!values) {
      return;
    }

    const changes = {};

    for (const key of ["Title", "Caption"]) {
      if (this[key] === this.originalValue(key)) {
        for (const field of [key, `${key}Src`]) {
          if (values[field] !== undefined) {
            changes[field] = values[field];
          }
        }
      }
    }

    this.setValues(changes, true);

    const details = this.Details;
    const saved = this.__originalValues.Details;

    if (!details || !saved || !values.Details) {
      return;
    }

    for (const key of ["Subject", "Artist", "Copyright", "License", "Keywords", "Notes"]) {
      if (details[key] === saved[key]) {
        for (const field of [key, `${key}Src`]) {
          if (values.Details[field] !== undefined) {
            details[field] = saved[field] = values.Details[field];
          }
        }
      }
    }
  }

  update() {
    this.trimInputs();
    const values = this.getValues(true);

    if (typeof values.Title === "string") {
      values.TitleSrc = src.Manual;
    }

    if (values.Type) {
      values.TypeSrc = src.Manual;
    }

    if (typeof values.Caption === "string") {
      values.CaptionSrc = src.Manual;
    }

    if (values.Lat || values.Lng || values.Country) {
      values.PlaceSrc = src.Manual;
    }

    if (values.TakenAt || values.TakenAtLocal || values.TimeZone || values.Day || values.Month || values.Year) {
      values.TakenSrc = src.Manual;
    }

    if (values.CameraID || values.LensID || values.FocalLength || values.FNumber || values.Iso || values.Exposure) {
      values.CameraSrc = src.Manual;
    }

    // Update details source if needed.
    if (values.Details) {
      if (values.Details.Keywords !== this.__originalValues.Details.Keywords) {
        values.Details.KeywordsSrc = src.Manual;
      }

      if (values.Details.Notes !== this.__originalValues.Details.Notes) {
        values.Details.NotesSrc = src.Manual;
      }

      if (values.Details.Subject !== this.__originalValues.Details.Subject) {
        values.Details.SubjectSrc = src.Manual;
      }

      if (values.Details.Artist !== this.__originalValues.Details.Artist) {
        values.Details.ArtistSrc = src.Manual;
      }

      if (values.Details.Copyright !== this.__originalValues.Details.Copyright) {
        values.Details.CopyrightSrc = src.Manual;
      }

      if (values.Details.License !== this.__originalValues.Details.License) {
        values.Details.LicenseSrc = src.Manual;
      }
    }

    return $api.put(this.getEntityResource(), values).then((resp) => {
      if (values.Type || values.Lat) {
        $config.update();
      }

      return Promise.resolve(this.setValues(resp.data));
    });
  }

  static batchSize() {
    return BatchSize;
  }

  static setBatchSize(count) {
    const s = parseInt(count);
    if (!isNaN(s) && s >= 24) {
      BatchSize = s;
    }
  }

  static getCollectionResource() {
    return "photos";
  }

  static getModelName() {
    return $gettext("Photo");
  }

  // Module-level Photo cache. Per-subclass scoping (rather than a shared
  // static on Rest) keeps Photo's size budget and invalidation surface
  // independent from other model caches. Snapshot via getValues so type
  // coercion through getDefaults() is applied; hydrate by constructing
  // a fresh Photo from the cached values.
  static _cache = new ModelCache({
    max: 50,
    ttl: 0,
    snapshot: (photo) => (photo instanceof Photo ? photo.getValues(false) : photo),
    hydrate: (values) => new Photo(values),
  });

  // getCache exposes the ModelCache so the inherited Rest.findCached and
  // Rest.prefetch helpers can route through it. Subclasses that don't want
  // caching simply don't override Rest.getCache() (default: null).
  static getCache() {
    return Photo._cache;
  }

  // evictCache drops a photo from the LRU. Mutating methods rely on the
  // photos.* WS subscriptions below; this stays as an escape hatch for flows
  // that mutate a photo without a matching event (e.g. album-membership).
  static evictCache(uid) {
    if (uid) {
      Photo._cache.evict(uid);
    }
  }

  // clearCache drops every cached photo and rejects in-flight fetches via the
  // session-epoch gate so metadata fetched under one role cannot reach another.
  static clearCache() {
    Photo._cache.clear();
  }

  // Warms the cache for the slides around `index` so the next/previous
  // sidebar open hits a cached entity. Defaults match the lightbox's
  // current policy (one slide forward, none back). Each prefetch is
  // fire-and-forget; rejections are absorbed via Promise.allSettled.
  static prefetchAround(models, index, { before = 0, after = 1 } = {}) {
    if (!Array.isArray(models) || typeof index !== "number" || index < 0) {
      return Promise.resolve([]);
    }
    const tasks = [];
    const start = Math.max(0, index - before);
    const end = Math.min(models.length - 1, index + after);
    for (let i = start; i <= end; i++) {
      if (i === index) {
        continue;
      }
      const uid = models[i]?.UID;
      if (uid) {
        tasks.push(Photo.prefetch(uid));
      }
    }
    return Promise.allSettled(tasks);
  }

  static mergeResponse(results, response) {
    if (response.offset === 0 || results.length === 0) {
      return response.models;
    }

    if (response.models.length > 0) {
      let i = results.length - 1;

      if (results[i].UID === response.models[0].UID) {
        const first = response.models.shift();
        results[i].Files = results[i].Files.concat(first.Files);
      }
    }

    return results.concat(response.models);
  }
}

// evictCachedFromEntities drops cached entries from a WS payload, accepting
// both bare-UID arrays and legacy entity-object payloads. Events are
// evict-only signals; the next read goes back through /photos/:uid for the
// full record.
function evictCachedFromEntities(data) {
  if (!data || !Array.isArray(data.entities)) {
    return;
  }
  data.entities.forEach((entity) => {
    if (typeof entity === "string" && entity) {
      Photo._cache.evict(entity);
    } else if (entity && typeof entity === "object" && entity.UID) {
      Photo._cache.evict(entity.UID);
    }
  });
}

// Evict cache entries on any standard mutation verb in the photos namespace.
subscribeEntityActions("photos", (_ev, data) => evictCachedFromEntities(data));

export default Photo;
