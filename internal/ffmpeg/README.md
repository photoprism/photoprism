## PhotoPrism — FFmpeg Integration

**Last Updated:** January 2, 2027

### Overview

`internal/ffmpeg` wraps the `ffmpeg` CLI to transcode videos to AVC/H.264, remux containers, extract preview frames, and dewarp fisheye 360° originals to equirectangular in a predictable, testable way. Command builders share option structs so CLI tools, workers, and tests can select software or hardware encoders without duplicating flag logic.

#### Constraints

- Relies on the system `ffmpeg` binary; defaults to `FFmpegBin` but callers may override `Options.Bin`.
- Inputs are internal filenames and option structs (not user input); exec invocations are annotated with `#nosec G204`.
- Downstream jobs may run concurrently, so `TranscodeCmd` returns a `useMutex` hint to serialize expensive work.
- Remux and extract commands honor `Force` and reuse shared map flags; metadata copying is limited to safe defaults.
- `v360` is a software-only filter, so callers that dewarp must select the software AVC encoder; the field of view comes from `entity.CameraFisheyeFov` or the `ffmpeg-fisheye-fov` option.

#### Goals

- Provide consistent command lines for software and hardware AVC encoders.
- Keep remuxing and preview extraction lightweight while preserving metadata where possible.
- Centralize quality and size clamping logic so UIs/CLI can pass user preferences safely.

#### Non-Goals

- Full coverage of every FFmpeg codec or container; the package focuses on MP4/H.264 paths required by PhotoPrism.
- Direct management of FFmpeg installation or GPU availability.

### Encoders, Containers, & Hardware

- **Software AVC:** `encode.TranscodeToAvcCmd` (x264 or default encoder).
- **Intel Quick Sync:** `internal/ffmpeg/intel` (`h264_qsv`) with optional `Options.Device`.
- **NVIDIA NVENC:** `internal/ffmpeg/nvidia` (`h264_nvenc`).
- **Apple VideoToolbox:** `internal/ffmpeg/apple` (`h264_videotoolbox`).
- **VA-API:** `internal/ffmpeg/vaapi` (`h264_vaapi`) supporting optional device paths.
- **Vulkan:** `internal/ffmpeg/vulkan` (`h264_vulkan`), requires FFmpeg 8 or later.
- **V4L2 M2M:** `internal/ffmpeg/v4l` (`h264_v4l2m2m`) for ARM/embedded targets.
- **Containers:** MP4 is the primary target (`fs.VideoMp4`); `RemuxCmd` can handle other `fs.Type` values when provided.
- **Streaming flags:** `encode.MovFlags` defaults to `use_metadata_tags+faststart` to keep outputs stream-friendly.

### Package Layout (Code Map)

- `encode/` — shared option structs, quality and preset helpers, default map/metadata flags, software AVC command builder, `InputArgs`, which every builder uses to open a source file, and `input_codecs.go`, which limits the decoders and shortens commands and error messages for the log (`LogCmd`, `CleanOutput`).
- `exclude.go` — the formats and codecs that FFmpeg should not process (`DefaultExclude`, `SetExclude`).
- `apple/`, `intel/`, `nvidia/`, `vaapi/`, `vulkan/`, `v4l/` — hardware-specific AVC command builders.
- `remux.go` — container-only transfers with metadata copy and temp-file safety.
- `transcode_cmd.go` — selects encoder, handles animated image inputs, and signals mutex usage.
- `extract_image_cmd.go` — JPEG/PNG preview frame extraction with color-space presets.
- `probe.go` — `ProbeDisplay` reads the display matrix and bitstream cropping of the first frame, decoded without cropping, and the container crop of a video stream with ffprobe, and returns them as a `Display` with an Exif orientation, the container crop, and the bitstream crop (`nil` if ffprobe does not report it). FFmpeg rotates and crops automatically only frames in system memory, so the Quick Sync builder applies the rotation and container crop to frames on the GPU, and the VA-API builder rotates them there and uses system memory for container cropping and for bitstream cropping it cannot apply on the GPU.
- `v360.go` — `v360` filter strings and dewarp commands that turn fisheye/dual-fisheye 360° sources into equirectangular JPEG or AVC derivatives, including the two lens streams of separate files (`DewarpDualFisheyePair*`) or of one file (`DewarpDualStream*`), which are stacked side by side first. These lens videos are read with the MOV/MP4 demuxer (`-f mov`).
- `test.go` & `*_test.go` — reusable command runner and smoke tests (use fixtures in `testdata/`).
- `ffmpeg.go` — package logger hook.

### Related Packages & Entry Points

- `internal/thumb` calls these builders for video previews and thumbnails.
- `internal/commands` and workers select encoders based on configuration options and reuse `encode.Options`.
- `pkg/fs` supplies path helpers, existence checks, and file-mode constants referenced by remux/extract logic.

### Configuration & Safety Notes

- Clamp size and quality via `NewVideoOptions` to `[1, 15360]` pixels and the defined quality bounds.
- Remuxing respects `Options.Force`; without it existing outputs are preserved.
- Input formats: `encode.InputArgs` reads JPEG and `.insp` sources as JPEG (`-f jpeg_pipe`), `.insv` and `.lrv` sources as MOV/MP4 (`-f mov`), and limits every other source to the demuxers in `encode.InputFormats` (`-format_whitelist`); `.mjpg` and `.mjpeg` sources may also be read as a JPEG stream (`jpeg_pipe`). `encode.InputFormatArgs` returns the same options without `-i` for ffprobe. A supported file type whose container is not in that list needs an entry there.
- Excluded formats and codecs: `PHOTOPRISM_FFMPEG_EXCLUDE` is a comma-separated list of file types and codecs that FFmpeg should not process. The default is `apac, asf, cfhd, cook, magy, rasc, vfw, wmv`, where `cfhd` is CineForm, `magy` MagicYUV, and `vfw` the Video for Windows wrapper in Matroska files. Setting the option replaces the whole list, so leave out a name to allow it again, or set it to an empty value to allow all of them.
  - PhotoPrism skips files whose type, or whose video codec in the metadata, is in the list. FFmpeg itself also refuses them: `encode.InputFormatArgs` leaves excluded containers out of `-format_whitelist` and adds `-codec_whitelist` with the names of all decoders except those for excluded codecs (`encode.InputCodecArgs`). Names that are neither a container nor a codec known to FFmpeg have no effect there.
  - The decoder names are read from the configured binary (`ffmpeg -decoders`, set with `encode.SetInputBin`) when the first command is created, so custom builds and hardware decoders are covered. All decoders of an excluded codec are left out. An excluded decoder name, e.g. `h264_qsv`, only leaves out that decoder, and FFmpeg does not use another one if it would have chosen it. Names that only PhotoPrism knows, e.g. `hev1`, `jpeg`, or `xvid`, are not checked by FFmpeg, while `hvc1` and `hevc` exclude all HEVC videos. If the names cannot be read, a warning is logged and FFmpeg runs without `-codec_whitelist`; it is tried again after a minute.
  - A video with an excluded audio codec gets a preview, but is not transcoded. Apple's spatial audio, which MOV and MP4 files also label `apac`, is not affected by the entry of this name.
  - Excluding `mjpeg` also keeps FFmpeg from reading JPEG files, e.g. to dewarp Insta360 photos.
- Commands that write one image pass `-update 1`, so the output name is used as given.
- Metadata copying uses `-map_metadata` and `clean` sanitizers; only safe string fields (title, description, comment, author, creation_time) are added when set.
- Hardware helpers expect the matching FFmpeg build and devices; callers select one at runtime with `PHOTOPRISM_FFMPEG_ENCODER`.

### Testing

- Run unit tests: `go test ./internal/ffmpeg/...`
- By default the transcode tests only assert the generated command strings. To additionally run a real hardware transcode, set `PHOTOPRISM_FFMPEG_TEST_ENCODER` to the encoder under test (e.g. `vaapi`, `intel`, or `nvidia`) on a host with the matching device. The runtime `PHOTOPRISM_FFMPEG_ENCODER` is intentionally ignored so a development-environment value can't trigger hardware runs by accident.
- Hardware-specific tests assume the encoder is available; keep runs gated via this opt-in variable when adding new cases.
- `TestTranscodeCmd_Orientation` runs with `PHOTOPRISM_FFMPEG_TEST_ENCODER=vaapi` or `intel` and compares the output for all eight display orientations with FFmpeg's automatic rotation of the source.

### Operational Tips

- Prefer `TranscodeCmd` over manual `exec.Command` to keep logging, metadata, and mutex hints consistent.
- Use `RemuxFile` to convert containers without re-encoding; it creates a temp file and swaps atomically.
- For preview frames, pass `encode.Options` with `SeekOffset` and `TimeOffset` computed from video duration (see `NewPreviewImageOptions`).
