## PhotoPrism — Download Helpers

**Last Updated:** December 14, 2026

### Overview

This package provides thin wrappers around `yt-dlp`, which the `photoprism dl` command uses for metadata discovery and downloading.

It currently supports two invocation methods:
  - Pipe: stream to stdout, PhotoPrism writes a file and remuxes with ffmpeg to ensure MP4 + embedded metadata.
  - File: `yt-dlp` writes files to disk using `--output`; PhotoPrism captures final paths via `--print after_move:filepath` and may remux when needed.

### Auth & Headers

- Supports `--cookies`, `--cookies-from-browser BROWSER[:PROFILE]`, and repeatable `--add-header` for both metadata and download flows.  
  - Container note: The `photoprism dl` CLI runs in a container by default and therefore does not expose a `--cookies-from-browser` flag (no access to local browser profiles). Use `--cookies <path>` with a Netscape cookies.txt file.
- Secrets are never logged; header values are redacted in trace logs.

### Key APIs

- `NewMetadata(ctx, url, Options)` → discovers formats and info (via `--dump-single-json`).
- `Metadata.DownloadWithOptions(ctx, DownloadOptions)` → pipe method (`stdout`); `DownloadResult.Close()` returns the yt-dlp error if the stream ended early.
- `Metadata.DownloadToFileWithOptions(ctx, DownloadOptions)` → file method (`--output` + `--print`).
- `RemuxOptionsFromInfo(ffmpegBin, fs.VideoMp4, Info, sourceURL)` → builds ffmpeg options to embed title/description/author/comment/created.

### yt-dlp CLI

- **Format selection**
  - Both CLI methods request `dl.FormatBest` (`bv*+ba/b`): the best video and audio streams merged by yt-dlp, or the best single file when nothing can be merged. YouTube rarely offers pre-merged formats, so a plain `best` (`b`) selection fails there.
  - Force a specific selection with `--format <expr>`; filter examples:
    - `bestvideo[ext=mp4]+bestaudio[ext=m4a]/best[ext=mp4]` – prefer MP4-compatible DASH.
    - `bv*[height<=1080]+ba/best[height<=1080]` – cap resolution.
- **Sorting**
  - `--format-sort <keys>` reorders candidates before the selection step. Keys can include `res`, `fps`, `size`, `br`, `vcodec`, etc.
  - Our CLI exposes this as `photoprism dl --sort` (alias `-s`). When omitted, pipe mode uses `lang,quality,res,fps,codec:avc:m4a,channels,size,br,asr,proto,ext,hasaud,source,id`; file mode leaves sorting to yt-dlp defaults.
- **Metadata & Post-processing**
  - `--embed-metadata` writes tags (title, artist, comment) via ffmpeg/mutagen.
  - `--postprocessor-args "ffmpeg:-metadata creation_time=<RFC3339>"` lets us inject timestamps when skipping local remux; PhotoPrism sets this when `CreatedFromInfo` yields a value.
  - `--merge-output-format mp4` and `--remux-video mp4` keep downloads MP4-friendly when yt-dlp has to join streams.
- **Other frequently used knobs**
  - `--download-sections`, `--add-header`, `--cookies`, `--proxy`, `--impersonate` – passed through via `dl.Options` when callers need them.

### Testing

- Tests stub `yt-dlp` with a tiny shell script that echoes JSON or creates a dummy file and prints its path. This avoids external network calls and brittle extractor behavior.
- Logging redaction is covered; argument construction is verified for cookies/headers.

### Notes

- When the pipe method has to merge separate audio/video streams, yt-dlp hands the source URLs to FFmpeg, which writes MPEG-TS (MP4 streams), WebM, or Matroska to stdout; `DownloadWithOptions` passes FFmpeg reconnect options (`--downloader-args ffmpeg_i:...`) so a dropped connection does not truncate a stream. FFmpeg rejects these options for non-HTTP sources such as RTMP or RTSP, so use the file method for those. The CLI removes a pipe download that ended with an error instead of importing it. The file method uses yt-dlp's own downloader and is the more robust choice for such sources.
- When the CLI’s `--remux auto` (default) is used with `--method file`, the final ffmpeg remux is skipped for MP4 outputs that already include metadata.
- Keep `yt-dlp` updated. Releases older than `2025.09.23` are known to miss YouTube video formats (SABR gating); the CLI now logs a warning when it detects an outdated build.
- yt-dlp needs a JavaScript runtime to extract YouTube video formats and only uses Deno by default. `scripts/dist/install-yt-dlp.sh` therefore also installs Deno via `scripts/dist/install-deno.sh` (pass `--no-deno` to skip it); in containers, `make -C /scripts deno` installs or updates it separately. Without Deno, yt-dlp warns that "some formats may be missing".
- If a YouTube change breaks stable releases, you can install the latest nightly build using `scripts/dist/install-yt-dlp.sh --nightly` (or set `PHOTOPRISM_YTDLP_CHANNEL=nightly` before running the script).
- If you need the master build, use `scripts/dist/install-yt-dlp.sh --master` (or set `PHOTOPRISM_YTDLP_CHANNEL=master` before running the script).
- yt-dlp stdout for info requests and printed file paths is capped at `MaxInfoJSONBytes` (64 MiB); larger output fails with "command output exceeds the size limit", which a playlist of many hundred entries can reach. Stderr keeps its last 64 KiB, and a failed info request or file-method download reports the last `ERROR: ` line yt-dlp printed.
- Users who favor one approach can set `PHOTOPRISM_DL_METHOD=file` (or `pipe`) in the environment to change the default without touching CLI flags.
