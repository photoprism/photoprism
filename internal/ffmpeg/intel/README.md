## PhotoPrism — Intel Quick Sync Transcoding

**Last Updated:** November 30, 2026

### Overview

`internal/ffmpeg/intel` builds the FFmpeg command line that transcodes videos to MPEG-4 AVC (H.264) through Intel Quick Sync Video (QSV). On Linux, QSV runs on top of VA-API and keeps the whole pipeline on the GPU, as the [VA-API](../vaapi/README.md) path does when the orientation of a video is known and its cropping can be applied on the GPU. Use QSV on Intel GPUs that the oneVPL runtime supports (Broadwell / Gen8 and newer); older Intel GPUs must use the VA-API encoder instead.

The single entry point is `TranscodeToAvcCmd(srcName, destName string, opt encode.Options) *exec.Cmd`.

### Command Line

`-hwaccel_device` is added only when `Options.Device` is set; otherwise FFmpeg selects the default device. `-noautorotate`, the crop and the transpose filter depend on `Options.Orientation` and `Options.Crop`, which the caller determines with `ffmpeg.ProbeDisplay`:

```
ffmpeg -hide_banner -y -strict -2 \
  -hwaccel qsv [-hwaccel_device <device>] -hwaccel_output_format qsv [-noautorotate] \
  -i <src> \
  -c:a aac \
  -vf "[vpp_qsv=cw=iw-<left+right>:ch=ih-<top+bottom>:cx=<left>:cy=<top>,]scale_qsv=w='if(gte(iw,ih), min(<size>, iw), -1)':h='if(gte(iw,ih), -1, min(<size>, ih))':format=nv12[,vpp_qsv=transpose=<dir>]" \
  -c:v h264_qsv \
  -map 0:v:0 -map 0:a:0? -ignore_unknown \
  -preset fast -global_quality 28 \
  -f mp4 -movflags use_metadata_tags+faststart -map_metadata 0 \
  <dest>
```

#### Pipeline

1. **Decode** — `-hwaccel qsv -hwaccel_output_format qsv` decodes into QSV surfaces that stay in GPU memory. The input codec must have a QSV decoder; if it does not, FFmpeg fails and the caller falls back to the software encoder.
2. **Filter** — An optional `vpp_qsv` crop applies the container's clean aperture, `scale_qsv=…:format=nv12` scales and converts on the GPU, and a second `vpp_qsv` rotates or mirrors the frames when `Options.Orientation` is not 1. There is no `hwupload` step (and none of the filter-device requirement the VA-API path has under FFmpeg 8).
3. **Encode** — `h264_qsv` encodes the QSV surfaces directly.

#### Rotation & Cropping

FFmpeg rotates frames according to their display matrix and crops them to the container's clean aperture (e.g. on iPhone videos), but only frames in system memory. QSV surfaces would be encoded sideways and uncropped without an error, so the builder applies both with `vpp_qsv` and disables the automatic rotation with `-noautorotate`. The transpose value comes from `encode.QsvTransposeDir`, since `vpp_qsv` mirrors its diagonal rotations (values 0 and 3) horizontally where `transpose_vaapi` mirrors them vertically. QSV has no path for frames in system memory, so `Convert.TranscodeToAvcCmd` uses the software encoder when the orientation cannot be determined, e.g. for a display matrix that is not a multiple of 90 degrees, for a mapping that selects more than one video stream, or when there is no `ffprobe` binary in the same directory as the `ffmpeg` binary in use. It also uses the software encoder when the bitstream crops the frames at the top or left, which QSV surfaces do not apply; cropping at the bottom or right, such as the padding of 1080p H.264 to 1088 coded rows, is applied. If ffprobe does not report the bitstream cropping, the frames stay on the GPU. The probe reads the display matrix from the first decoded frame, so it also detects an orientation stored in the H.264/HEVC bitstream (SEI).

#### Rate Control

`-global_quality` without a bitrate selects intelligent constant quality (ICQ), so the size follows the content. `encode.GlobalQuality()` maps `PHOTOPRISM_FFMPEG_QUALITY` linearly to `-global_quality` as `(100 - quality) * 3 / 5 - 2`: 30 gives 40, the default 50 gives 28, and 80 gives 10. On an Intel UHD 770 with 4K HEVC, 4K AV1 and 1080p phone samples, this comes within one step of the values that match `libx264 -preset fast` in SSIM and XPSNR at `-crf 35`, `25` and `10` (about 39, 27 to 28, and 9); at the default, QSV writes 1.0 to 1.3 times the data of `-crf 25`.

There is no bitrate limit: `Options.MaxBitrate` is not passed, since `h264_qsv` leaves ICQ when `-maxrate` is set: without `-b:v` it switches to constant QP, which ignores the quality setting, and with `-b:v` equal to `-maxrate` to CBR. A peak limit would need the QVBR mode (`-global_quality` with `-b:v` below `-maxrate`).

#### Presets

Quick Sync accepts the x264 preset names from `veryfast` to `veryslow`. `Preset()` passes those through, maps `ultrafast` and `superfast` to `veryfast`, and uses `fast` for any other value.

### Flags

| Flag                     | Value                      | Purpose                                                                 |
|--------------------------|----------------------------|-------------------------------------------------------------------------|
| `-hwaccel`               | `qsv`                      | Quick Sync hardware decode.                                             |
| `-hwaccel_device`        | `<device>` (when set)      | Selects the render node for decode and encode.                          |
| `-hwaccel_output_format` | `qsv`                      | Keeps decoded frames as on-GPU QSV surfaces.                            |
| `-noautorotate`          | (orientation known)        | Leaves rotation to `vpp_qsv`, so it is not applied twice.               |
| `-vf scale_qsv=…`        | from `encode.FormatQSV`    | On-GPU scale and NV12 conversion (computes the auto axis with `-1`).    |
| `-vf …,vpp_qsv=…`        | from `encode.FormatQSV`    | On-GPU crop and transpose for `Options.Crop` and `Options.Orientation`. |
| `-c:v`                   | `h264_qsv`                 | Quick Sync H.264 encoder.                                               |
| `-preset`                | `fast`                     | Encoder speed/quality trade-off, via `Preset(Options.Preset)`.          |
| `-global_quality`        | `28` (`DefaultQuality` 50) | Quality-based rate-control target, via `Options.GlobalQuality()`.       |

### Encoders & Decoders

- **Encoders**: `h264_qsv`, `hevc_qsv`, `av1_qsv`, `vp9_qsv`, `mpeg2_qsv`, `mjpeg_qsv`. PhotoPrism uses `h264_qsv`.
- **Decoders**: `h264_qsv`, `hevc_qsv`, `vp9_qsv`, and the other `*_qsv` decoders the runtime exposes.

### Device Paths

- DRM render node, conventionally `/dev/dri/renderD128`.
- `Options.Device` accepts a full path or a numeric index; empty lets FFmpeg pick the default device.
- The process user needs render-node access (`render`/`video` group membership).

### Supported Input & Output Formats

- **Input**: containers whose video codec has a matching `*_qsv` hardware decoder (e.g. H.264, HEVC, VP9). Unlike VA-API there is no software-decode fallback inside this command because the pipeline requires QSV surfaces.
- **Output**: H.264 in an MP4 container with `use_metadata_tags+faststart`.

### Required System Packages & Libraries

- The oneVPL dispatcher `libvpl.so.2` (`libvpl2`); FFmpeg here is built with `--enable-libvpl --disable-libmfx`, so QSV is served by oneVPL, not the legacy Media SDK.
- The oneVPL GPU runtime for the device: `libmfx-gen` / `onevpl-intel-gpu` (`libmfx-gen.so`), which supports Broadwell (Gen8) and newer.
- The Intel media VA driver (`intel-media-va-driver`, `iHD_drv_video.so`) plus `libva` and `libdrm` — QSV sits on top of VA-API on Linux.
- Confirm support with `ffmpeg -hwaccels` (lists `qsv`) and `ffmpeg -encoders | grep qsv`.
- Without the GPU runtime, FFmpeg fails with `Error creating a MFX session: -9`; without the VA driver, with `Failed to initialise VAAPI connection`; without the non-free media driver (`intel-media-va-driver-non-free`), the encoder reports `Selected ratecontrol mode is unsupported`; and without an accessible device, e.g. because `/dev/dri` is not shared with the container, with `Device creation failed`. In each case, PhotoPrism transcodes with `libx264` and logs once per process that the encoder could not be started, that its drivers or runtime libraries may be missing, or that the device may not be accessible.

> **Hardware caveat:** the oneVPL GPU runtime does not support pre-Broadwell GPUs (e.g. Haswell). On those systems `h264_qsv` will not initialize and the VA-API encoder (`h264_vaapi`) should be used instead.

### Verification

Confirmed on this environment with FFmpeg 8.1.2, Intel iHD driver 26.2.4, encoding `/dev/dri/renderD128`: the `30fps.mov` fixture (HEVC) transcodes to H.264 1500×844 and `25fps.vp9` (VP9) to H.264 320×240, and rotated or mirrored copies of `25fps.vp9` produce the same frames as FFmpeg's automatic rotation in all eight orientations, as do 1080p H.264 videos coded with 1088 rows. iPhone videos with a clean aperture match the size and content of the software encoder's output. Run the real hardware path with:

```
PHOTOPRISM_FFMPEG_TEST_ENCODER=intel go test ./internal/ffmpeg -run 'TestTranscodeCmd/(IntelHvc|IntelVp9)|TestTranscodeCmd_Orientation' -count=1 -v
```

Without the opt-in variable the tests only assert the generated command strings.
