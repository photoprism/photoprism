## PhotoPrism — Thumbnails Package

**Last Updated:** January 1, 2027

### Overview

`internal/thumb` builds thumbnails with libvips, handling resize/crop options, color management, metadata stripping, and format export (JPEG/PNG, and WebP for `cover`). It also contains bounded helper paths for reading trusted cached thumbs plus lightweight stdlib/x-image helpers for already-decoded in-memory images.

### Eager & On-Demand Sizes

`Names` lists sizes generated during indexing. It includes `tile_224` for the UI and local S2 center input. `left_224` and `right_224` remain registered in `Sizes` and render on demand, but are not generated eagerly. Indexing does not remove or replace existing side-crop cache files. API generation of missing thumbnails still honors `PHOTOPRISM_THUMB_UNCACHED` and is skipped while storage is insufficient (a files quota or `PHOTOPRISM_STORAGE_FREE`), when the largest pre-generated size is served with `Cache-Control: no-store`; cached files remain servable when generation is disabled.

`cover` (`cover.go`) is the exception: a 3:1 WebP crop of at most 1500x500 centered on a focal point (`Focus`, `ResampleFillFocus`), by default half the width and a third of the height (`FocusUpperThird`), `Optional` and not in `Names`. `CoverFromFile` renders it on first request from the smallest cached fit thumbnail whose actual dimensions cover it, from the original only with `PHOTOPRISM_THUMB_UNCACHED`, or else smaller from the largest cached fit thumbnail; it never falls back to another size. `CachedCover` finds the largest cached cover of a file within the current limits, which the API serves while the original is unavailable.

`OpenInputSource` prepares oriented model sources with the configured renderer. Native inputs stay lazy until the selected region is cropped and resized; only the final input pixels are copied into Go. Enabled ICC profiles are converted to sRGB for model input, without changing thumbnail export policy.

### Constraints

- Uses libvips via govips; initialization is centralized in `VipsInit`.
- Requires libvips 8.14+ with the current govips bindings (`github.com/davidbyttow/govips/v2`).
- Works on files or in-memory buffers; writes outputs with `fs.ModeFile`.
- Generic Go `image.Decode()` / `image.DecodeConfig()` dispatch is intentionally not used for TIFF inputs.
- TIFF originals should be opened through libvips where possible; helper decode paths validate the TIFF header and first IFD offset before calling the direct TIFF decoder.
- ICC handling: if a JPEG lacks an embedded profile but sets EXIF `InteroperabilityIndex` (`R03`/Adobe RGB, `R98`/sRGB, `THM`/thumbnail), we embed an Adobe-compatible profile; otherwise we leave color untouched.
- Metadata is removed from outputs to keep thumbs small.

### Goals

- Produce consistent thumbnails for all configured sizes and resample modes.
- Preserve color fidelity when cameras signal color space through EXIF interop tags.
- Keep error paths non-fatal: invalid sizes, missing files, or absent profiles should return errors (not panics). The libvips entry points `Vips` and `vipsConvert` reduce the binding's error to a single line before returning; `Verify` deliberately does not, because its caller discards the value rather than logging it at info level.

### Non-Goals

- Serving or caching thumbnails (handled elsewhere).
- Full ICC workflow management; thumbnail export retains its profile policy while model inputs request sRGB pixels.

### Package Layout (Code Map)

- `vips.go` — main `Vips` entry: load, admission within the decode memory budget, resize/crop, strip metadata, export; `vipsErr` error reduction.
- `vips_load.go` — shared sequential and shrink-on-load helpers (`vipsLoadShrunk`, `vipsReloadShrunk`, `vipsLoadShrink`, `vipsShrunkHeader`): a JPEG or WebP fitted into a box at least four times smaller is loaded shrunk, from the same open file, after a header check; decode memory estimates for sequential and random-access loads (`vipsSequentialBytes`, `vipsRandomBytes`).
- `verify.go` — `Verify` decode probe, admitted within the decode memory budget; returns the libvips error unreduced.
- `vips_convert.go` — HEIC/HEIF/AVIF and other format conversion via libvips (`vipsConvert`), admitted within the decode memory budget without refusing an estimate above it.
- `vips_rendition.go` — `Rendition`, the small JPEG upload screening classifies: header and pixel checks first, admitted within the decode memory budget, shrink-on-load for JPEG and WebP; `CheckRendition` runs the same checks without rendering, for converter output at indexing.
- `vips_icc.go` — EXIF InteroperabilityIndex handling and ICC embedding.
- `icc.go` — lists bundled ICC filenames (`IccProfiles`) and `GetIccProfile` helper.
- `open_input.go` — oriented model-input sources, admitted within the decode memory budget until `Close` (lazy except for PNG and TIFF files of at least 64 MiB, which `vipsLoadFile` decodes while loading), bounded region resampling, and source cleanup.
- `open.go`, `open_jpeg.go` — bounded file decode helpers for non-libvips paths, including explicit JPEG color handling and TIFF-safe dispatch via `pkg/fs`; the JPEG color path is admitted to the shared decode budget through `fs.BeginDecode`.
- `vips_limits.go` — `vipsCheckPixels` and `checkJpegPixels`: pixel budget, JPEG scan count, and decode memory estimate, checked before pixels are read; `vipsLoadFile` and `vipsCheckHeader` check the compression and geometry of all images in a BMP file (`fs.CheckBmpImages`) before libvips loads it, since ImageMagick decodes BMP pixels with the header; `vipsLoadFile` loads PNG and TIFF files of at least 64 MiB from the file after their header was checked and admitted (`vipsLoadFileSource`, `vipsCheckAdmit`).
- `resample.go`, `sizes.go`, `size.go` — resample options, the predefined size catalog (`MaxSize`, `MaxRenderSize`, `InvalidSize`), and the per-size helpers (`Uncached`, `ExceedsLimit`, `Clamp`, `Limit`).
- `cover.go` — the 3:1 `cover` size (`CoverSize`, `CoverSource`, `CoverFromFile`).
- `focus.go` — focal points for fill crops (`Focus`, `FocusUpperThird`, `Focus.Origin`).
- `thin.go` — fill crops of thin images: where covering a box would enlarge an image to more than `ThinFactor` times the area of the box, only the part the crop keeps is scaled (`thinFill`, `vipsFillThin` for libvips, `fillThin` for the Go fill, `ThinCenterPart` for the short-edge center crop of AI models).
- `config.go` — package defaults for `SizeCached`, `SizeOnDemand` and `SizeFace`, assigned from the configuration by `Config.Propagate`.
- `create.go` — cache paths (`CacheName` is read-only, `FileName` creates the folder), `FromCache`, `FromFile`, `Create`.
- `thumb.go` — thumbnail URLs and the `Thumb` model (`Url`, `New`).
- Tests live alongside sources (`*_test.go`, fixtures under `testdata/`).

### ICC & Interop Handling

- EXIF `InteroperabilityIndex` codes we honor (per EXIF TagNames and regex.info):
  - `R03` → Adobe RGB (1998) compatible (`a98.icc`, etc.)
  - `R98` → sRGB (assumed default; no embed)
  - `THM` → Thumbnail (treated as sRGB; no embed)
- If an ICC profile already exists, we skip embedding.
- Exiftool name differs (libvips expects `exif-ifd4-InteroperabilityIndex`):
  ```
  exiftool -InteropIndex -InteropVersion -icc_profile:all -G -s file.jpg
  ```
- Test Files:
  - `testdata/interop_index.jpg` — R03 interop tag, no ICC (expects Adobe profile embed).
  - `testdata/interop_index_srgb_icc.jpg` — R03 tag with embedded ICC (must remain unchanged).
  - `testdata/interop_index_r98.jpg` — R98 interop tag, no ICC (should stay sRGB without embedding).
  - `testdata/interop_index_thm.jpg` — THM interop tag, no ICC (thumbnail; should remain unchanged).
- References:
  - [EXIF TagNames (InteroperabilityIndex)](https://unpkg.com/exiftool-vendored.pl@10.50.0/bin/html/TagNames/EXIF.html)
  - [Digital-Image Color Spaces: Recommendations and Links](https://regex.info/blog/photo-tech/color-spaces-page7)

### Tests

- Fast scoped: `go test ./internal/thumb -run 'Icc|Vips' -count=1`
- Full: `go test ./internal/thumb -count=1`

### Lint & Formatting

- Format: `make fmt-go`
- Lint: `make lint-go` or `golangci-lint run ./internal/thumb/...`

### Notes

- When adding ICC files, place them in `assets/profiles/icc/` and append to `IccProfiles`.
- Comments for exported identifiers must start with the identifier name (Go style).

### Format Handling

- Cached thumbnails are written as JPEG or PNG, and `cover` as WebP (libvips only; `Save` refuses WebP), and may be reopened through bounded helper paths for crop, preview, and AI follow-up work.
- TIFF is intentionally excluded from generic Go decoder registration in this package and related callers so future code paths cannot reach the unsafe generic TIFF dispatch by accident.
- `Jpeg` and `Png` convert through `vipsConvert` and return the `image.Config` of the exported file, read from its header; callers that need pixels open the file.
- Already-decoded `image.Image` values are resized, cropped, rotated, and saved through stdlib plus `golang.org/x/image/draw` helpers rather than through a third-party imaging library.
- `Save` writes JPEG/PNG data through `fs.OpenStageFile` and renames the completed sibling into place. Creation permissions follow `fs.ModeFile` filtered by the process umask; the writer closes and cleans up its own temporary file on failure.
- HEIC/HEIF and AVIF originals are converted through `vipsConvert`, which uses libvips (via libheif) to load and export the image. Because libheif always applies ISOBMFF `irot`/`imir` container transforms during decode and the HEIF spec treats EXIF orientation as informational only (see `strukturag/libheif#227`), `vipsConvert` skips explicit EXIF-based rotation entirely for images loaded through `heifload`. Older Apple HEIC files without `irot` (e.g. iPhone 7) that carry EXIF orientation are non-conformant per the spec and are not auto-rotated by this path.

### Go 1.26 JPEG Notes

Go `1.26.0` replaced the standard `image/jpeg` encoder and decoder. This package primarily relies on libvips for thumbnail generation, but helper paths and tests that decode or encode JPEGs through Go libraries can observe behavior changes after toolchain upgrades.

Observed impact during internal comparison runs (Go `1.25.4` vs `1.26.0`):

- **Compatibility** — No decode failures for 55/55 JPEG fixtures in `assets/samples` on either version.
- **Decoded Pixels** — All scanned JPEG fixtures produced different decoded pixel hashes across versions, even though dimensions were unchanged.
- **Re-Encode Size** — Re-encoded JPEG sizes changed slightly in both directions; aggregate deltas were small (about `+0.014%` at default quality, about `+0.017%` at quality 95 in our fixture scan).
- **Throughput** — Micro-benchmark runs showed modest improvements in decode and decode+encode throughput in Go `1.26.0`.

Testing guidance:

- Do not rely on bit-for-bit JPEG output across Go toolchain upgrades.
- Prefer assertions on image dimensions, error-free processing, and perceptual/tolerance metrics where appropriate.
