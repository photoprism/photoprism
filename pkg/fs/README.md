## PhotoPrism — pkg/fs

**Last Updated:** January 1, 2027

### Overview

`pkg/fs` provides safe, cross-platform filesystem helpers used across PhotoPrism. It supplies permission constants, copy/move utilities with force-aware semantics, safe path joins, archive extraction with size limits, bounded image decode helpers, MIME and extension lookups, hashing, canonical path casing, and fast directory walking with ignore lists.

#### Goals

- Offer reusable, side-effect-safe filesystem helpers that other packages can call without importing `internal/*`.
- Enforce shared permission defaults (`ModeDir`, `ModeFile`, `ModeConfigFile`, `ModeSecretFile`, `ModeBackupFile`).
- Protect against common filesystem attacks (path traversal, overwrite of non-empty files without `force`, unsafe zip extraction).
- Provide bounded image decode helpers that do not route TIFF through generic `image.Decode()` dispatch.
- Provide consistent file-type detection (extensions/MIME), hashing, and fast walkers with skip logic for caches and `.ppstorage` markers; `InStorageFolder` checks the folders between a root and a path that starts below it the same way.

#### Non-Goals

- Database migrations or metadata parsing (handled elsewhere).
- Edition-specific behavior; all helpers are edition-agnostic.

### Package Layout (Code Map)

- Standard file/directory names: `const.go`; transfer reservations: `reserved.go`. `ConfigOptionsName`, `ConfigDefaultsName`, `ConfigSettingsName`, and `ConfigHubName` are extension-free basenames for `ConfigFilePath`. Constants can be reused without implying a transfer restriction.
- Permissions & paths: `mode.go`, `filepath.go`, `canonical.go`, `case.go`.
- Copy/Move & write helpers: `copy_move.go`, `write.go`, `cache.go`, `purge.go`.
- Archive extraction: `zip.go` (size limits, safe join), `zip_dir.go` (entry count before parsing), tests in `zip_test.go`, `zip_dir_test.go`.
- Bounded image decode helpers: `image_decode.go` (direct JPEG/PNG/GIF/BMP/TIFF/WEBP dispatch with TIFF offset validation), `image_limits.go` (`MaxImagePixels`, `MaxDecodeBytes`), `image_jpeg.go` (JPEG marker walk for scan counts, frame size, and decode memory estimates), `image_bmp.go`, `image_bmp_check.go`, `image_tiff.go`, `image_psd.go`, `image_heif.go` and `image_jxl.go` (`BmpHeaderConfig`, `TiffHeaderConfig`, `PsdHeaderConfig`, `HeifHeader`, `JxlHeaderConfig`: dimensions from the header fields of BMP for every compression, of which `CheckBmpImage` and `CheckBmpImages` do not accept JPEG and PNG, classic TIFF and BigTIFF for every encoding, PSD/PSB, the item extents of HEIC/HEIF and AVIF, and the JPEG XL size header; `HeifHeader` also records the item codings and bit depth, which route JPEG 2000, AVC, VVC and uncompressed items to an external decoder (`HeifInfo.ExternalDecode`) and size its memory estimate (`HeifInfo.DecodeBytes`)), `image_ps.go` and `image_svg.go` (`PostScriptBoundingBox`, `SvgSize`: the page size of PostScript and EPS files and the default rendering size of SVG files), `image_estimate.go` (decode memory estimates for PNG, GIF, BMP, TIFF, and WebP headers), and `image_admission.go` (`AcquireDecode`/`BeginDecode`: large decodes share `MaxDecodeBytes` and wait up to `DecodeWaitTimeout`).
- File info & types: `file_type*.go`, `mime.go`, `file_ext*.go`, `name.go`, `case_dups.go` (`CaseDuplicates`), `raw_check.go` (`CheckRawFile`, `CheckRawContent`).
- Stacking names: `stack.go` (`StackPrefix`, `StackGroup`, `KeepStacked`, `Insta360VideoPattern`, `Insta360ProxyPattern`).
- Hashing & IDs: `hash.go`, `id.go`, `file_id.go`.
- Walkers, ignore rules & storage folders: `walk.go`, `ignore.go`, `done.go`, `storage_folder.go` (`IsStorageFolder`, `InStorageFolder`, `StorageFolders`).
- Utilities: `bytes.go`, `resolve.go`, `symlink.go`, `modtime.go`, `change_time*.go` (`ChangeTime`, per platform), `readlines.go`.

### Usage & Test Guidelines

- Overwrite semantics: pass `force=true` only when the caller explicitly confirmed replacement; empty files may be replaced without `force`.
- Name length: `NameMaxLen` (255 bytes) is the longest file or folder name common file systems accept; `NameTooLong` reports a slash-separated path that contains a longer one, and the staging helpers clamp names to it.
- Permissions: use provided mode constants; do not mix with stdlib `io/fs` bits. `ModeFile` (`0666`) and `ModeDir` (`0777`) are creation defaults filtered by the process umask, not final modes for `Chmod`. Explicit permission changes use the intended final mode.
- Staging: `OpenStageFile` returns an exclusively created temporary file beside its destination, with `ModeFile` filtered by the process umask. `OpenStageFileMode` does the same with a caller-supplied mode, such as `ModeBackupFile` for a file holding secrets. The caller closes the handle and removes or publishes its pathname. `CreateStageFile` closes the reservation and returns its path for subprocess writers. All three preserve the destination extension and require an existing parent directory; none uses a global temporary directory or copies data across mounts.
- Reserved names: `ReservedPathNames` returns a sorted copy of the exact administrative-name set, including PhotoPrism storage markers/credential files and `.gitconfig`. `ReservedPathPatterns` returns the additional component patterns: `.env.*`, `.*ignore`, `.*_history`, `.bash_history-*.tmp`, and `.*.cnf`. `ReservedPathSuffixes` returns the reserved component suffixes, currently `.rclonelink`, a storage-driver link representation. The default transfer policy excludes every matching ignore name. Local DAV uses `ReservedPathPolicy{AllowIgnoreNames: true}` for visibility and separately requires managed-file write authority. Use `HasReservedComponent` for policy decisions, not the catalogs alone.
- Reserved path components: `HasReservedComponent` matches the reserved names, patterns, and suffixes case-insensitively, using slash or backslash separators. Callers supply paths relative to their own root; the component helper neither resolves links nor decodes URLs. `HasReservedTarget` is a standalone resolved-target inspection utility, not used by upload, archive, WebDAV, or sync name-policy enforcement. Operator-created filesystem links are trusted configuration.
- ZIP entry filters: optional `Unzip` name/directory predicates are combined as requirements and run before extracting entries. A rejected entry is reported in `skipped` without writing or replacing its destination. Reserved components, symbolic-link entries and names `SafeJoin` refuses (absolute, network-share, drive, empty) are always skipped, so later entries are still extracted. Direct `UnzipFile` refuses symbolic-link entries before any destination write. Predicates receive the directory flag even when its entry name has no trailing slash; nil or omitted filters add no constraints beyond the built-in extraction policy.
- Lookups: `ExtensionList` fixes the search order, with the default extension of each type first. `Type.FindEach` stops at the first file an accept func takes; `FindFirst` and `FindAll` use it. `FindGenerated` checks only generated names (the full name and `BasePrefix` with the default extension) outside the file's own folder. `InDir` and `RelName` match a folder only at a path separator. `FilePath` and `findEach` keep a file that already lies in an absolute sidecar folder outside the base folder next to itself.
- File identity: `FileID` returns the device and inode number a file system reports. `MaybeSameFile` reports two files on different devices with the same size and inode number and modification times at most two seconds apart, as one file on a network share mounted twice over SMB appears, which only means something for two files known to hold the same content; FUSE mounts, CIFS mounts with `noserverino`, and CIFS mounts on which the client switched off server inode numbers at runtime report other inode numbers per mount and are not detected, so the check is best effort.
- Case modes: a folder in case-insensitive mode is searched with the generated names and lowercase extensions only, in the same order. `SetIgnoreCase` sets the mode for all folders, and `SetCaseScopes` overrides it for folders and everything below them, the most specific first; case-insensitive scopes match with `InDir`, case-sensitive ones in any letter case, since a case-insensitive parent may list a mount point under another spelling. `MountPoints` lists the file systems mounted below a folder from `/proc/self/mountinfo`, as paths below it even if it is a link; lines are parsed by the dependency-free `fs/mountinfo` package, which `pkg/env` uses for cgroup mounts and `fs/duf` for the free space of a mount as well. With automatic detection, the config makes each of them case-sensitive, so the originals probe skips them; the `originals-case` and `storage-case` options set the modes without any probe. `CaseInsensitive` probes a writable folder. `CaseInsensitiveDir` probes without writing: it looks up one regular file name with its ASCII case swapped, reading a few folders on the same device without following links below the root, and never opens the paths passed to skip. It does not look up folder names, as a CIFS client stops using server inode numbers for the whole mount when it finds a folder under a second spelling. When it cannot tell, it returns an error naming the reason, without the path. Tests restore the modes with `GetCaseMode` and `RestoreCaseMode`.
- Stacking vs. file names: `StackPrefix` returns the name under which a file is stacked with a photo. It maps the lens, proxy, and derived sidecar files of an Insta360 separate-lens capture (`VID|LRV_…insv`), and the `LRV_…_01_….lrv` proxy of a video that stores both lenses in one file, to the name of the `_00` file, whether or not sequences are stripped. For any other name it equals `BasePrefix`, except that with sequences stripped, a base that starts with a sequence form or reduces to a dot name (`NoBaseName`) gets an empty stack name. Use `BasePrefix`, `AbsPrefix`, and `RelPrefix` wherever a file's own name is needed, e.g. to find or rename its sidecars.
- Zip extraction: extracted files get `ModeFile` and directories `ModeDir`. Always set `fileSizeLimit` / `totalSizeLimit` in `Unzip` for untrusted inputs; ensure tests cover path traversal and size caps (see `zip_test.go`).
- Image decode helpers: use `DecodeImageFile`, `DecodeImageConfigFile`, `DecodeImageData`, or `DecodeImageConfigData` instead of generic `image.Decode()` / `image.DecodeConfig()` for user media. TIFF headers are validated against the bounded reader size before decode. Before pixel data is read, the geometry is checked against `MaxImagePixels` and the memory the decode is estimated to need, read from the format's header, against `MaxDecodeBytes`; both refusals wrap `ErrImageTooLarge`. Decodes estimated above `MinDecodeAdmitBytes` (32 MiB) wait until their estimate fits next to the decodes already running and return `ErrDecodeBusy` after `DecodeWaitTimeout`, so a caller must not treat that error as a broken file.
- Focused tests: `go test ./pkg/fs -run 'Copy|Move|Unzip|Write' -count=1` keeps feedback quick; full package: `go test ./pkg/fs -count=1`.

### Recent Changes & Improvements

- Shared `SafeJoin` (`join.go`): normalize `\\`/`/`, use `filepath.Rel` to reject paths escaping `baseDir`, and keep volume/absolute checks. Reused by `Unzip`, the WebDAV sync client, and the server upload handler.
- `RelInside` (`name.go`) returns a name relative to a folder with `filepath.Rel` and whether it stays inside, the folder itself included. It compares the names lexically, without `SafeJoin`'s separator and volume rewrites, for two paths that are both local, such as the `--path` filename of the database commands, the reset sidecar check and the import folder lookup. Names from archives, requests or remote systems go through `SafeJoin`.
- `Unzip` refuses an archive with more than `MaxUnzipEntries` entries with `ErrZipEntryLimit` before the central directory is parsed (`zip_dir.go`). A negative `totalSizeLimit` is unlimited, `0` leaves no budget, and a positive value is the remaining budget; each file must leave at least one byte of it, and once one does not fit, no later file entry is extracted.
- Added pool copy buffers (128–256 KiB) that use `io.CopyBuffer` in `Copy`, `Hash`, `Checksum`, `Sha256`, `WriteFileFromReader` to cut allocations/GC.

#### Pool Copy Buffers

- Read/write iterations per 4 GiB file:
  - Before: ~131,072 iterations (4 GiB / 32 KiB).
  - After: 16,384 iterations (4 GiB / 256 KiB).
  - ~8× fewer syscalls and loop bookkeeping.
- Latency saved (order-of-magnitude):
  - If each read+write pair costs ~2 µs of syscall/loop overhead, skipping ~115k iterations saves ≈0.23 s on a 4 GiB stream.
  - On SSD/NVMe where disk I/O dominates, expect ~5–10% throughput gain; on spinning disks or network mounts with higher syscall cost, closer to 10–20% is realistic.
  - CPU-bound hashing (SHA-1) sees mostly overhead reduction; the hash itself stays the dominant cost, but you still avoid ~8× buffer boundary checks and syscalls, so a few percent improvement is typical.
- Allocation/GC savings:
  - Before: each call allocated a fresh 32 KiB buffer; hashing and copy both did this per invocation.
  - After: pooled 256 KiB buffer reused; effectively zero steady-state allocations for these paths, which is most noticeable when hashing or copying many files in a batch (less GC pressure, fewer pauses).
- Net effect on large video files (several GB):
  - Wall-clock improvement: modest but measurable (sub‑second on SSDs; up to a couple of seconds on slower media per 4 GiB).
  - CPU usage: a few percentage points lower due to fewer syscalls and eliminated buffer allocations.
  - GC: reduced minor-GC churn during bulk imports/hashes.
