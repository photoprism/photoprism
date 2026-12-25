## PhotoPrism — Core Package

**Last Updated:** December 25, 2026

### Overview

`internal/photoprism` contains the core application logic for scanning originals, extracting metadata, generating thumbnails, importing/stacking media, and orchestrating converters (FFmpeg/ImageMagick/ExifTool). It wires configuration, indexer, converters, files/photos repositories, and background workers into a single package that other layers (CLI, API, workers) call.

#### Goals

- Provide a single, tested entrypoint for indexing/importing media files (`Index`, `IndexMain`, `ImportWorker`).
- Normalize metadata (including sub-second timestamps) before persisting to entities and sidecars.
- Keep converters and thumbnails consistent across CLI, background jobs, and tests.

#### Non-Goals

- Direct HTTP handling (lives in `internal/server`).
- Database models (lives in `internal/entity`).
- UI concerns (handled by frontend/JS).

### Package Layout (Code Map)

- Indexing/import: `index.go`, `index_main.go`, `index_mediafile.go`, `index_related.go`, `index_worker.go`, `import.go`, `import_worker.go`, `import_xmp.go` (XMP sidecar pairing), `unportable.go`, `files.go`, `photos.go`.
- Media files & helpers: `mediafile*.go`, `mediafile_thumbs.go`, `mediafile_vision.go`, `convert_*.go`, `colors.go`, `label.go`.
- 360° originals: `mediafile_insta360.go` and `mediafile_projection.go` detect fisheye/dual-fisheye sources, `convert_image*.go` / `convert_video_avc.go` dewarp them to equirectangular derivatives, `index_mediafile.go` stacks late lens and proxy files by their stack name (`fs.StackPrefix`), and `index_insta360.go` merges photos that older versions created for separate lens files whenever a capture is indexed in rescan mode, keeping the lowest-ID photo's archive state. `import_worker.go` recognizes imported captures by their original names and rebuilds their combined preview after indexing.
- Faces/people: `faces_*.go` (audit, clustering, matching, consensus naming, optimize, migrate, crop source); face-marker persistence and XMP face-tag import in `index_faces.go` / `index_faces_xmp.go` (gated by `PHOTOPRISM_XMP_FACES`).
- Backups: `backup/` (database and sidecar YAML backup/restore helpers).
- Downloads: `dl/` (export and download handlers/helpers).
- Service registry: `get/` (registry lookups and helper commands).
- Tests & fixtures: `*_test.go`, `testdata/`, uses shared test config (`config.TestConfig()`).

### Label Input Preparation

`MediaFile.PrepareLabelInputs` prepares the local S2 classifier's center and capped whole-photo inputs. Squares and originals with a short side below 224 pixels use one input. Source dimensions use the configured renderer when the standard header decoder does not support the format. Source selection checks decoded cached dimensions, prefers the smallest rendition with a 224 px short side, takes the largest cached one otherwise, and uses original pixels only after cached candidates are exhausted. Candidates are ranked by actual pixel area, not preset name; preparation retries another cached source if decoding or resampling fails. Cached thumbnails are already oriented; original inputs use the media orientation. Both use the configured thumbnail color handling. No additional encoded derivative is written for the capped input. Shared preparation records the actual oriented source and crop bounds alongside the inputs for diagnostics.

`GenerateLabels` selects this path only for local S2 models using the default thumbnail size. Other ONNX models, custom resolutions, and remote engines retain their thumbnail branches.

### Related Packages & Docs

- [`internal/entity`](../entity) — persistence models and DB helpers used by the indexer.
- [`internal/server`](../server/README.md) — HTTP routing that calls into this package.
- [`internal/meta`](../meta/README.md) — metadata extraction (EXIF/JSON) feeding `MediaFile.MetaData()`.
- [`internal/ffmpeg`](../ffmpeg/README.md) — media transcoding helpers used by converters.
- [`internal/thumb`](../thumb) — thumbnail generation helpers.

### Usage & Test Guidelines

- Indexing: use `IndexMain` / `IndexRelated`; prefer `IndexOptions` factories.
- Import: run via `ImportWorker` with `ImportOptions`; files imported together are stacked as one related set, files from separate batches only through a shared document ID or matching capture metadata.
- Converters: use `Convert.ToImage` / `Convert.ToAvc` / `Convert.ToJson` / `Convert.TempPreviews`; options come from `config.Config`. HEIC/HEIF and AVIF files that use JPEG 2000, AVC, VVC or uncompressed items are decoded by `heif-dec` rather than libvips (`MediaFile.HeifExternalDecode`, `convert_heif.go`, `mediafile_header.go`); `heif-dec` runs with an address-space limit of twice its estimate, at least 2 GiB and at most twice the decode memory budget, or the budget itself where an out-of-memory kill ends every process of PhotoPrism's control group (`memory.oom.group`, `env.MemoryOOMGroup`), and a raised OOM score (`proc.Limit`, `heifDecodeLimits`), is admitted within the decode memory budget (`ConvertCmd.WithDecodeEstimate`), and of the files it writes for several top-level images the one of the primary image is kept. On Linux, the other converters that `proc.Run` starts, and yt-dlp, run with the highest OOM score (`proc.ConverterLimits`) and no address-space limit, so that the kernel ends them before PhotoPrism when memory runs out; a converter that ends by a SIGKILL that `proc.Run` did not send is logged as a warning at most once per minute and at debug level otherwise (`proc.Killed`, `convert_killed.go`).
- Vision: thumbnails for vision models are selected in `mediafile_vision.go`; ensure models exist in `internal/ai/vision`.
- NSFW: `index_mediafile.go` flags new photos as `PhotoPrivate` when `PHOTOPRISM_DETECT_NSFW=true` and the selected NSFW source reports unsafe content. `PHOTOPRISM_NSFW_MODEL=labels` uses only LLM labels; `auto` uses the dedicated detector, whose `m.DetectNSFW()` returns an `nsfw.Result`; a new photo whose main file is not a JPEG or PNG is checked through its preview image (`detectNsfwOnIndex`). `none` disables both sources. Label NSFW fields are ignored outside `labels` mode. Full call-graph + flag matrix in [`internal/ai/nsfw/README.md`](../ai/nsfw/README.md).
- Tests: targeted runs keep iteration fast, e.g.  
  - `go test ./internal/photoprism -run TestMediaFile_ -count=1`  
  - `go test ./internal/photoprism -run TestIndex_MediaFile -count=1`  
  Full suite: `go test ./internal/photoprism/...` (heavy; migrates fixtures).
  `-short` skips the tests that run the indexer or importer on fixture media.
- Fixtures live under `storage/testdata`; tests expect initialized config (`config.TestConfig()` / `config.NewMinimalTestConfigWithDb`).
- `internal/photoprism` tests use `config.NewTestConfig("photoprism")` in `TestMain`, which creates its own `test-photoprism-*` folder under the storage path, so `go test` processes running at the same time do not clash; tests that need their own SQLite database call `useTestDb`. `TestMain` shuts libvips down last (`thumb.Shutdown`), so govips removes its temporary ICC profile folder.
- Stateful tests that import/index media files should prefer isolated helpers like `config.NewMinimalTestConfigWithDb("<name>", filepath.Join(t.TempDir(), "storage"))` instead of shared `config.TestConfig()`.

### Transport-Stream Coordination

Transport-stream conversions share compatible in-flight work by output destination across `Convert`
instances in the same process. Coordination includes remuxing and any fallback transcode. Requests
with different source versions, configuration objects, FFmpeg exclusion snapshots, encoders or
force/mutex settings queue for that destination and recheck the output; unrelated destinations retain
their existing scheduling. Each caller receives its own media object. Completed operations are
released for later retries; overlapping compatible callers share failures.
This is not a cross-process lock and does not alter animated-WebP or encoder mutex behavior.

### Animated WebP Conversion

Animated WebP uses ImageMagick to decode and coalesce frames before its FFmpeg delegate
encodes an H.264 MP4 sidecar. Transparent pixels are composited onto black; odd raw canvas
dimensions are padded on the right or bottom to the next even number, without resizing or
cropping. The output pixel format is explicitly `yuv420p`. Canvas dimensions come from the
WebP header, not orientation-adjusted metadata; unreadable dimensions stop conversion.
ImageMagick exclusions, conversion deadlines, sidecar reuse, and force rules still apply.
Other image and video formats do not use this normalization.

ImageMagick is a fallback converter and is not run for a file whose path contains `%` or whose
base name contains one of `*?[]{}`, since it reads such names as patterns. Other converters still
apply where they support the format; an animated WebP with such a name gets no video. It is also
not run for a file whose content starts with markup or is gzip- or bzip2-compressed, and never for
SVG, which is rendered with rsvg-convert only. rsvg-convert reads the SVG on standard input, so
pictures and style sheets have to be embedded in the file.

### Operational Notes

- Sub-second EXIF timestamps are preserved through metadata parsing and visible in `MediaFile.MetaData()`; database columns remain second-precision.
- File I/O permissions must use `pkg/fs` modes; overwrite requires explicit `force` flags.
- Exec calls to external tools are parameterized by config paths/binaries (`config.Config`).
- A video that fails to transcode with a hardware encoder is retried with the software encoder (`libx264`), for every file unless the disk is full. Only the first such failure since the encoder last succeeded is logged as a warning and later ones at debug level, so a GPU that cannot be used does not log a warning for each video; software failures are always warnings. If FFmpeg's output shows that the encoder could not be initialized (missing drivers or runtime libraries, or for Quick Sync and VA-API no accessible device), a warning that the encoder could not be started is also logged once per encoder and process. Animated images, dewarped Insta360 videos, and Quick Sync transcodes of videos whose display orientation cannot be determined, or whose bitstream is cropped at the top or left, use the software encoder from the start, so their failures are logged as software failures and not retried.
- Stacking: a new file joins the photo in its folder named after its stack name (`fs.StackPrefix`); `StackSequences`, `StackUUID`, and `StackMeta` add matching by sequence-stripped name, shared document ID, and exact capture time, place, and camera serial.
- Forced rescans (`IndexOptions.Rescan=true`) run folder album reconciliation at the end of indexing via `entity.ReconcileOriginalsFolderAlbums(...)`; normal incremental runs skip this pass.
- Updated or newly added XMP sidecars next to originals are re-read on normal incremental passes. The filesystem walk compares each sidecar's modification time with `files.mod_time`, resolves its main media file from the Files cache, and queues deduplicated main-file jobs only after a successful walk; on forced rescans this detection is skipped because every main file is reindexed and re-reads its sidecar anyway. External XMP edits merge with `SrcXmp` priority, while `SrcManual` values are preserved. A sidecar that fails to parse records the error and advances its `mod_time`, so it is retried only after another edit instead of on every pass. Incremental sidecar deletion is not supported, and automatic removal of stale XMP-derived metadata is not guaranteed by a forced rescan: fields such as `UUID`, `CameraSerial`, and primary `InstanceID` do not retain enough source information for complete reconciliation.
- Folder create/index conflict lookup uses unscoped folder reads in `internal/entity/folder.go` so soft-deleted rows are detectable for troubleshooting instead of causing repeated create/find mismatches.

### JSON Metadata Output

ExifTool JSON output is captured with the shared `meta.JSONFileLimit()` limit (1 MiB by default).
Output beyond that limit returns `meta.ErrJSONFileTooLarge` without publishing a partial
cache file. Diagnostic output keeps its last 64 KiB (`proc.Tail`), starting with `[...] ` when earlier output was discarded;
normal conversion timeouts and process cleanup remain in effect. Cached/external sidecars
are independently bounded by the [metadata JSON reader](../meta/README.md#json-sidecar-reader).
A cached export is reused only when it is a regular file enclosed in `[`...`]`; an empty or truncated
cache is exported again, output that is not a JSON array is refused and not cached, and the cache is
written through a staged sibling.

Operators can override the shared JSON byte limit with `PHOTOPRISM_JSON_LIMIT` (positive
decimal bytes, for example `4194304` for 4 MiB). Empty, invalid, zero, negative, or
out-of-range values retain the 1 MiB default; there is no unlimited setting. The override
applies to sidecar reads, ExifTool stdout capture, and the ffprobe output of the display probe
(`ffmpeg.ProbeDisplay`) and `photoprism video info`, not the 64 KiB stderr bound.

### Test Coverage

The default backend targets retain fast Insta360 parsing, grouping, capture-state and media-file tests. The synthetic-media stack/import matrix and database reconciliation matrix require the `integration` build tag, including the preview-replacement regression that uses the capture fixture. Run this coverage when changing stacking, reconciliation, import naming, proxy selection, preview replacement or dewarping:

```sh
make test-integration
make test-mariadb GOTEST_TAGS=slow,develop,integration
```

For a focused SQLite run, use `go test -count=1 -tags=slow,develop,integration -run 'Insta360|TestIndexMain_ReplacedPreview' ./internal/photoprism`. Existing short-mode guards still apply. The tag does not gate import/index integration tests outside these matrices.

#### Large Face-Library Equivalence

The opt-in `TestFaces_MatchLibraryEquivalence` integration test generates 60,000
SFace markers across 600 clusters. It compares normal and forced matching from
copies of the same correction input, including cluster assignments and subject
links. The fixture includes 63% faceless markers, named clusters, a narrowing,
and a new cluster built from released members. An overlapping tight cluster
provides a marker that the narrowed cluster accepts but does not improve.
Pure narrowing preserves markers held by other clusters; the new cluster must
receive at least one released marker in the same run. Both runs must advance
eligible markers' match stamps.

```sh
PHOTOPRISM_TEST_FACE_LIBRARY=1 go test -tags=integration ./internal/photoprism -run '^TestFaces_MatchLibraryEquivalence$' -count=1 -v -timeout=30m
```

Use the standard `PHOTOPRISM_TEST_DRIVER=mysql` and `PHOTOPRISM_TEST_DSN`
test settings for MariaDB. Run serially with other database tests. Input rows
and snapshot tables are generated at runtime, and package fixtures are restored
afterward. Timings cover `Faces.Match`, excluding seeding and snapshot copies;
they are diagnostic measurements, not wall-clock assertions or QA measurements.
