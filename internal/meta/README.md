## PhotoPrism — Metadata Pipeline

**Last Updated:** December 27, 2026

### Overview

The `internal/meta` package extracts, normalizes, and reports metadata from images, videos, and sidecars (Exif, XMP, JSON). It produces a `meta.Data` struct that downstream components (indexer, UI, API) consume for dates, GPS, camera/lens info, keywords, and motion-photo flags. The package aims to be loss-tolerant (accepts imperfect files), deterministic (stable parsing order), and explicit about fallbacks.

### Guidelines

- Keep nanosecond precision in `meta.Data`; adjust consumers/tests instead of truncating here.
- When comparing or persisting times, be aware of second-only storage in entity and DB layers.
- For stacking or dedupe features, use second-based keys unless the DB schema is upgraded.
- When adding new parsers, ensure they fail softly and add test fixtures mirroring real-world oddities.

### Time & Precision

- Parsers preserve sub-second timestamps found in Exif/XMP/JSON (`TakenAt`, `TakenAtLocal`, `TakenNs`). Tests expect nanosecond precision where available.
- Downstream persistence truncates to whole seconds:
  - `MediaFile.TakenAt()` truncates `meta.Data` timestamps to seconds before caching.
  - Entity columns `photos.taken_at`, `photos.taken_at_local`, and `files.photo_taken_at` are `DATETIME` (no fractional seconds).
  - YAML metadata backups serialize the entity values, so they also lose sub-second precision.
- Stack/search logic remains second-based (`MapKey` uses `takenAt.Unix()`), so nanoseconds do not affect grouping or comparisons.
- If future work needs sub-second storage, columns must switch to `DATETIME(6)` (or similar) and the truncation in `MediaFile.TakenAt()` removed.

### Parsing Order & Fallbacks

- Capture time: Exif → XMP → JSON (ExifTool/GPhotos/motion) → filename → metadata modify time (`ModifiedAt`: Exif `DateTime`, ExifTool `ModifyDate`, via `Data.TakenOrModified`, source `modified`) → filesystem mtime. `TakenAt` holds capture times only. Each stage logs source and errors but continues when safe.
- Media create dates (`CreatedAt`) take precedence over `TakenAt` for audio and video containers (based on `MimeType`), and serve as a fallback for images only when `TakenAt` is zero.
- Brute-force Exif search is used when native parsers fail; errors are logged with context.
- The JPEG Exif parser keeps only the segments before the first scan in memory and checks the rest of the file for an end-of-image marker without buffering it, so it accepts and refuses the same files as a full parse, except that it stops after 65,536 segments. The PNG Exif parser reads every chunk once to check its CRC and keeps only the first chunk header and the first `eXIf` chunk, so it accepts and refuses the same files as a full parse (`TestParsePngExif`). The HEIC/AVIF parser reads boxes on demand. The TIFF parser and the brute-force search read the whole file, up to `ExifMaxFileBytes`, since the Exif block of a TIFF is the file itself.
- GPS parsing supports decimal, also with N/S and E/W letters as in a decimal `GPSPosition` (`33.8688 S, 151.2093 E`, where S and W are negative), DMS (`51 deg 15' 17.47" N`), and the 2-component Adobe XMP form (`52,30.4567N`); regexes are kept simple and precompiled.

### JSON Sidecar Reader

JSON metadata sidecars have an inclusive 1 MiB default encoded-size limit (`JSONMaxFileBytes`).
`Data.JSON` checks the opened file's size and reads through a limit of one extra byte,
so a growing file or an inaccurate size hint still stays within the read bound. Oversized
input returns `ErrJSONFileTooLarge` before ExifTool/Google Photos format dispatch and leaves
already collected metadata unchanged. The limit applies to sidecars from every source,
including WebDAV, filesystem import, and generated ExifTool cache files.

ExifTool JSON capture uses the same limit before publishing a cache file; oversized output
is refused rather than truncated into a partial JSON file. This bounds JSON input/capture,
not the total memory of the process or an external metadata tool. Transfer size limits are
separate, and the web-upload sidecar policy does not admit JSON files.

Operators can override the shared JSON byte limit with `PHOTOPRISM_JSON_LIMIT` (positive
decimal bytes, for example `4194304` for 4 MiB). Empty, invalid, zero, negative, or
out-of-range values retain the 1 MiB default; there is no unlimited setting. The override
applies to sidecar reads, ExifTool stdout capture, and the ffprobe output of the display probe
(`ffmpeg.ProbeDisplay`) and `photoprism video info`, not the 64 KiB stderr bound.

### XMP Sidecar Reader

The `.xmp` sidecar reader (`xmp.go` + `xmp_document.go`) is XPath-based on `antchfx/xmlquery` and namespace-aware via `xpath.CompileWithNS`. Each accessor declares a `chainXPath` priority list; the engine evaluates links left-to-right and returns the first non-empty match. Composition (Lat sign from `GPSLatitudeRef`, sub-second join from `SubSecTimeOriginal`, etc.) lives in the relevant accessor — never in the chain engine.

- **Loader security guards.** `Load` rejects sidecars larger than 1 MiB (`ErrXmpFileTooLarge`). Before parsing, it reads the document once and rejects nesting deeper than 64 elements (`ErrXmpTooDeep`), more than 256 text, CDATA, comment or directive nodes in a row on one level, processing instructions with more than 64 attributes, more than 4 XML declarations, namespace URIs longer than 1024 bytes, prefixes longer than 64 bytes, and a namespace bound to the URI `xmlns` (`ErrXmpTooManyNodes`). Sidecars are read as UTF-8: an XML declaration, wherever it appears, may name UTF-8 or US-ASCII, and any other declared encoding makes `Load` refuse the file with an `XmpEncodingError` that names the encoding (`ErrXmpDeclaration`). `XMPWithOptions` returns an error for a sidecar that cannot be read that names the reason (e.g. `invalid xml on line 3`) and the file name, not its path; indexing the sidecar logs it as a warning and stores it as the file error, and its face regions are skipped without another warning. External entities and DTDs are not resolved (`encoding/xml` defaults); `xmp_security_test.go` and `TestCheckXmpNodes` cover these guards.
- **Element-or-attribute helper.** RDF/XML allows scalar properties to be expressed as either child elements or attributes on `rdf:Description`. The `elemOrAttr(qnames...)` helper returns a chain that reads the first match of each property's element, then of its attribute, and moves on if that value is empty. Both are required because digiKam emits `xmpMM:*`/`exif:*`/`tiff:*` as attributes while Adobe writes them as child elements. Do not combine the two forms in one union expression, since a union returns its matches in document order; region lists use `listItemExpr` with `selectAll` for the same reason. Use `plainText(qname)` for text without an `rdf:Alt` container, which keeps the predicate boolean.
- **Adding an accessor.** Declare a `chainXPath` at package init using `mustCompile` (or `elemOrAttr` for scalar fields), document the priority chain in a one-line comment, then add the accessor that calls `firstNonEmpty` (for scalars) or `queryAll` (for `rdf:Bag`/`rdf:Seq`). Wire the new field into `xmp.go` with the existing "set only when non-empty" pattern.
- **Source priority.** Sidecar values are tagged `SrcXmp` (priority 32), which outranks `SrcMeta` (priority 16) at the entity layer. Re-indexing a photo after the sidecar has been added overwrites previously-`SrcMeta` values without a database wipe.
- **Keywords vs. Subject.** `dc:subject` (Adobe's "Keywords" panel) maps to the descriptive `Details.Subject` field — never the `Details.Keywords` field — matching the embedded/ExifTool path where `data.Subject` comes from the `dc:subject`-backed `Subject` tag and `data.Keywords` from IPTC `Keywords`. The XMP path adds only the derived `flash`/`panorama`/`hdr` keywords. Face-region parsing (people Subjects) is implemented: MWG-RS, Microsoft `MP:RegionInfo`, and ACDSee regions are read from embedded XMP and `.xmp` sidecars into `meta.Data.Faces` (see `xmp_faces.go`) and imported as face markers during indexing. `meta.FaceRegions` reports whether a region container was declared and whether every declared region was read and resolved: a sidecar contributes only its outermost region items, at most 1000 per dialect and 1000 faces (`MaxFaceRegions`, also applied to embedded regions through `LimitFaces`), and a skipped or cut item marks the set partial, so callers can tell an authoritative "no faces" from a file that carries no region data or was read only in part. `Found` counts the outermost region items a source declares, including those beyond the limit and those of other types, and `Limited` reports that the reader's limit left some out; the indexer logs one info line whenever the reader or its own 1000-face limit leaves regions out. Hierarchical-label parsing (Labels) remains a planned extension tracked under epic [#2260](https://github.com/photoprism/photoprism/issues/2260).
- **Coverage.** The fixture corpus under `testdata/xmp/{adobe,darktable,digikam,synthetic}/` documents the full set of supported tags and their per-fixture provenance; face-region fixtures (MWG-RS, Microsoft `MP:RegionInfo`, and ACDSee, embedded JSON and `.xmp` sidecar) live under `testdata/faces/` (see its `README.md`).

### Motion Photos & Embedded Media

- JPEG frame counts (`FrameCount`, `AnimationFrames`) describe capture bursts such as Google Pixel HDR+ shots rather than animation, so `Exiftool` discards them when parsing; existing ExifTool JSON caches therefore stay valid. Motion Photo frames, frame rates, and durations come from the embedded video through the video probe. When a JPEG's metadata is read successfully, the indexer clears the file's stored frame count, frame rate, and duration before applying current values, so `photoprism index --force [subfolder]` repairs existing records; add `--archived` to include archived photos.
- Motion-photo JSON readers set `HasThumbEmbedded` / `HasVideoEmbedded`, `Codec`, `Duration`, and capture accurate timestamps (including ns) when present.
- Time zones from motion metadata are respected; missing zones fall back to UTC.

### Sanitization

- `SanitizeString`, `SanitizeUnicode`, and related helpers strip binary markers, quotes, invalid Unicode, and C0 controls and DEL other than tabs and line breaks (line breaks become `\n`); filenames and keywords use lower-case, dash/underscore-safe regexes.
- Lower-case regex and quote removal now use `ReplaceAll` and raw strings to avoid double escaping.
- Google Photos JSON coordinates are clamped to hard latitude/longitude bounds with `geo.ClampCoordinateBounds` before assigning `meta.Data.Lat` and `meta.Data.Lng`.

### Docs & References

- External tag references are listed in `docs.go`.
- Tests under `internal/meta/testdata` cover Exif, XMP, motion photos, and edge cases (missing headers, panoramas, time offsets).
