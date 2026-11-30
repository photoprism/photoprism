## PhotoPrism — VA-API Hardware Transcoding

**Last Updated:** November 30, 2026

### Overview

`internal/ffmpeg/vaapi` builds the FFmpeg command line that transcodes videos to MPEG-4 AVC (H.264) through the Video Acceleration API (VA-API). VA-API is the generic Linux hardware-acceleration interface and works with Intel (iHD/i965) and AMD (Mesa) GPUs, which makes it the most portable hardware path and the recommended choice for Intel GPUs that are too old for Quick Sync via oneVPL (see [Intel QSV](../intel/README.md)).

The single entry point is `TranscodeToAvcCmd(srcName, destName string, opt encode.Options) *exec.Cmd`.

### Command Line

The builder emits one of two pipelines. Frames stay on the GPU when `Options.Orientation` is known, `Options.Crop` is empty, and `Options.CodecCrop` crops nothing at the top or left; rotated or mirrored frames also need a `CodecCrop` that is reported and empty, while upright frames with an unreported one (`nil`) stay on the GPU. The caller determines these with `ffmpeg.ProbeDisplay`; otherwise they pass through system memory, where FFmpeg rotates and crops them automatically. The initialized device gets an explicit path only when `Options.Device` is set, otherwise FFmpeg auto-detects the default render node:

```
ffmpeg -hide_banner -y -strict -2 \
  -init_hw_device vaapi=va[:<device>] \
  -hwaccel vaapi -hwaccel_device va -hwaccel_output_format vaapi -filter_hw_device va -noautorotate \
  -i <src> \
  -c:a aac \
  -vf "format=nv12|vaapi,hwupload,scale_vaapi=w='if(gte(iw,ih), min(<size>, iw), -2)':h='if(gte(iw,ih), -2, min(<size>, ih))':format=nv12[,transpose_vaapi=dir=<dir>]" \
  -c:v h264_vaapi \
  -map 0:v:0 -map 0:a:0? -ignore_unknown \
  -qp 29 \
  -f mp4 -movflags use_metadata_tags+faststart -map_metadata 0 \
  <dest>
```

When the frames take the system-memory path, `-hwaccel_output_format vaapi` and `-noautorotate` are omitted and the filter is `scale='if(gte(iw,ih), min(<size>, iw), -2):if(gte(iw,ih), -2, min(<size>, ih))',format=nv12,hwupload`.

#### Pipeline

1. **Decode** — `-hwaccel vaapi` decodes in hardware when the driver supports the input codec and falls back to software decoding otherwise (it is best-effort). With `-hwaccel_output_format vaapi`, hardware-decoded frames stay in GPU memory as VA-API surfaces; without it, they are transferred back to system memory.
2. **Filter** — On the GPU path, `format=nv12|vaapi,hwupload` uploads frames that were decoded in software and passes VA-API surfaces through unchanged, so codecs without hardware decoding (e.g. MPEG-4 Part 2, MS-MPEG4 or Theora) still work. `scale_vaapi` then scales and converts to NV12 on the GPU, and `transpose_vaapi` rotates or mirrors the frames when `Options.Orientation` is not 1, using `encode.TransposeDir`. On the system-memory path, `scale=…` and `format=nv12` run in software and `hwupload` uploads the result to the device referenced by `-filter_hw_device`.
3. **Encode** — `h264_vaapi` encodes the surfaces.

Keeping the frames on the GPU avoids copying every frame to system memory and back and scaling it in software: on an Intel UHD 770, it roughly halved the transcoding time of 4K HEVC sources, and the output was identical to that of the system-memory path when no scaling was needed.

#### Rotation & Cropping

FFmpeg rotates frames according to their display matrix and crops them to the container's clean aperture (e.g. on iPhone videos), but only frames in system memory. Frames on the GPU would be encoded sideways without an error, and the rotation metadata is dropped from the output, so the GPU path is used only when `ffmpeg.ProbeDisplay` could determine the orientation. It also disables the automatic rotation with `-noautorotate`, since frames decoded in software would otherwise be rotated twice. `transpose_vaapi` reproduces all eight Exif orientations; the `crop` filter, however, does not crop VA-API surfaces correctly, so files with a container crop keep the system-memory path. The probe reads the display matrix from the first decoded frame, so it also detects an orientation stored in the H.264/HEVC bitstream (SEI), and it reports an unknown orientation when the mapping selects more than one video stream. It needs an `ffprobe` binary in the same directory as the `ffmpeg` binary in use.

The bitstream can also crop the coded frames: H.264 codes 1080 rows as 1088, for example, and crops 8 rows at the bottom. Decoded VA-API surfaces keep the coded size, and FFmpeg can only drop the cropping at the bottom and right, by reducing the frame size. When `scale_vaapi` does not change that size, it passes the surface through, so `transpose_vaapi` reads it with the padding and relies on the driver to rotate only the frame's region; Intel's iHD driver does, while Mesa's radeonsi driver was measured to shift or distort the result (when `scale_vaapi` does scale, both drivers rotated correctly). `ffmpeg.ProbeDisplay` therefore decodes the first frame without cropping (`-apply_cropping 0`) and reports the bitstream cropping as `Display.CodecCrop`, or `nil` if ffprobe does not report it, which the caller passes on as `Options.CodecCrop`. Rotated or mirrored frames with any bitstream cropping or an unreported one, and frames cropped at the top or left, which the encoder read from the surface's corner on iHD, keep the system-memory path, which covers most rotated 1080p phone videos. Upright frames that are only cropped at the bottom or right, which includes most 1080p H.264 videos, stay on the GPU. So do upright frames whose cropping ffprobe does not report, where a top or left crop would not be applied.

#### FFmpeg 8 Requirement

FFmpeg 8 no longer derives a filter device from `-hwaccel vaapi` alone, so the `hwupload` filter aborts with `A hardware device reference is required to upload frames to.` unless a filter device is provided explicitly. The builder therefore creates a named device with `-init_hw_device vaapi=va[:<device>]` and points both the decoder (`-hwaccel_device va`) and the filter graph (`-filter_hw_device va`) at it. The legacy `-vaapi_device <path>` shorthand also works but is decoder-agnostic; the named-device form keeps hardware decode and filtering on the same device.

#### Rate Control

`-qp` selects constant QP (CQP), so the size follows the content. `encode.VaapiQuality()` maps `PHOTOPRISM_FFMPEG_QUALITY` to `(100 - quality) / 2 + 4`, 4 above the CRF scale of the software encoder: 30 gives 39, the default 50 gives 29, and 80 gives 14. On an Intel UHD 770 with 4K HEVC, 4K AV1 and 1080p phone samples, these come within one step of matching `libx264 -preset fast` in SSIM and XPSNR at `-crf 35`, `25` and `10`, although the encoder spends more bits than `libx264` for the same quality: about 1.4 times at the default.

There is no bitrate limit: `Options.MaxBitrate` is not passed, since CQP ignores `-maxrate`. A peak limit would need the QVBR mode (`-rc_mode QVBR` with `-global_quality`, `-b:v` and `-maxrate`), which the iHD driver supports.

### Flags

| Flag                          | Value                             | Purpose                                                                       |
|-------------------------------|-----------------------------------|-------------------------------------------------------------------------------|
| `-init_hw_device`             | `vaapi=va` or `vaapi=va:<device>` | Creates the named VA-API device `va`; auto-detects when no path set.          |
| `-hwaccel`                    | `vaapi`                           | Best-effort hardware decode.                                                  |
| `-hwaccel_device`             | `va`                              | Binds the decoder to the named device.                                        |
| `-hwaccel_output_format`      | `vaapi` (GPU path)                | Keeps hardware-decoded frames as VA-API surfaces.                             |
| `-filter_hw_device`           | `va`                              | Supplies the device that `hwupload` uploads to.                               |
| `-noautorotate`               | (GPU path)                        | Leaves rotation to `transpose_vaapi`, so it is not applied twice.             |
| `-vf format=nv12\|vaapi,…`    | from `encode.FormatVAAPI`         | Upload if needed, scale on the GPU, then transpose for `Options.Orientation`. |
| `-vf … ,format=nv12,hwupload` | from `encode.FormatNV12`          | Software scale, NV12 conversion, then upload to a VA-API surface.             |
| `-c:v`                        | `h264_vaapi`                      | VA-API H.264 encoder.                                                         |
| `-qp`                         | `29` (`DefaultQuality` 50)        | Constant-QP quality, via `Options.VaapiQuality()`.                            |

### Encoders & Decoders

- **Encoders** (driver-dependent): `h264_vaapi`, `hevc_vaapi`, `av1_vaapi`, `vp8_vaapi`, `vp9_vaapi`, `mpeg2_vaapi`, `mjpeg_vaapi`. PhotoPrism uses `h264_vaapi`.
- **Decoders**: the `vaapi` hwaccel decodes whatever the VA driver advertises (commonly MPEG-2, H.264, HEVC, VP8/VP9, AV1). Use `vainfo` to list the entry points for a given device.

### Device Paths

- DRM render node, conventionally `/dev/dri/renderD128` (a second GPU is `renderD129`, and so on).
- `Options.Device` accepts either a full path or a numeric index; an empty value lets FFmpeg pick the default render node.
- The process user needs access to the node (typically membership in the `render` and/or `video` groups).

### Supported Input & Output Formats

- **Input**: any container/codec FFmpeg can demux and decode; hardware decode is opportunistic with a software fallback, so unsupported codecs still transcode.
- **Output**: H.264 in an MP4 container with `use_metadata_tags+faststart` for streaming.

### Required System Packages & Libraries

- `libva` with the DRM backend (`libva.so.2`, `libva-drm.so.2`) and `libdrm.so.2`.
- A VA driver that matches the GPU, installed under `…/dri/`:
  - Intel Gen8+ → `intel-media-va-driver` (`iHD_drv_video.so`).
  - Older Intel (pre-Gen8) → `i965-va-driver` (`i965_drv_video.so`).
  - AMD → `mesa-va-drivers` (`radeonsi_drv_video.so`, `r600_drv_video.so`).
- FFmpeg built with VA-API support — confirm with `ffmpeg -hwaccels` (lists `vaapi`).
- If the VA driver or the configured device is missing, FFmpeg fails with `Failed to initialise VAAPI connection` or `No VA display found`; if no device is accessible at all, e.g. because `/dev/dri` is not shared with the container, with `Device creation failed`. PhotoPrism then transcodes with `libx264` and logs once per process that the encoder could not be started.
- Optional: `vainfo` (`libva-utils`) for diagnostics; `LIBVA_DRIVER_NAME` to force a driver for `vainfo` or FFmpeg run by hand, since PhotoPrism runs FFmpeg with only `HOME` in its environment.

### Verification

Confirmed on this environment with FFmpeg 8.1.2, Intel iHD driver 26.2.4, encoding `/dev/dri/renderD128`: the `25fps.vp9` fixture (VP9) transcodes to H.264 320×240, and rotated or mirrored copies of it and of an MPEG-4 Part 2 version, which the GPU cannot decode, produce the same frames as FFmpeg's automatic rotation in all eight orientations, as do 1080p H.264 videos coded with 1088 rows and with additional cropping at the top and left. If the GPU command fails, e.g. because an older driver does not support `transpose_vaapi`, or because FFmpeg rebuilds the filter graph when a display matrix appears only in the frames (SEI), `Convert.ToAvc` retries with frames in system memory before it falls back to the software encoder. Run the real hardware path with:

```
PHOTOPRISM_FFMPEG_TEST_ENCODER=vaapi go test ./internal/ffmpeg -run 'TestTranscodeCmd/Vaapi|TestTranscodeCmd_Orientation' -count=1 -v
```

Without the opt-in variable the tests only assert the generated command strings.
