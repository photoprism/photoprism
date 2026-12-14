package dl

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/proc"
)

// DownloadToFileWithOptions downloads media using yt-dlp into files on disk (no piping).
// It returns the list of files produced by yt-dlp, as printed via --print after_move:filepath.
func (result Metadata) DownloadToFileWithOptions(
	ctx context.Context,
	options DownloadOptions,
) ([]string, error) {
	// Test stub: allow bypassing external yt-dlp via env, useful on noexec mounts.
	if os.Getenv("YTDLP_FAKE") == "1" {
		outTpl := options.Output
		if outTpl == "" {
			return nil, fmt.Errorf("missing output template in fake mode")
		}
		out := outTpl
		out = strings.ReplaceAll(out, "%(id)s", "abc")
		out = strings.ReplaceAll(out, "%(ext)s", "mp4")
		if sanitizedOut, pathErr := sanitizeDownloadPath(out); pathErr != nil {
			return nil, pathErr
		} else {
			out = sanitizedOut
		}
		// #nosec G301 media download directory should be accessible to user
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return nil, err
		}
		content := os.Getenv("YTDLP_DUMMY_CONTENT")
		if content == "" {
			content = "dummy"
		}
		// Downloaded media files are intended to be user-readable.
		if err := fs.WriteFile(out, []byte(content), fs.ModeFile); err != nil {
			return nil, err
		}
		return []string{out}, nil
	}
	if !result.Options.noInfoDownload {
		if (result.Info.Type == "playlist" ||
			result.Info.Type == "multi_video" ||
			result.Info.Type == "channel") &&
			options.PlaylistIndex == 0 {
			return nil, fmt.Errorf(
				"can't download a playlist when the playlist index options is not set",
			)
		}
	}

	tempPath, tempErr := os.MkdirTemp("", "ydls")
	if tempErr != nil {
		return nil, tempErr
	}
	defer os.RemoveAll(tempPath)

	var jsonTempPath string
	if !result.Options.noInfoDownload {
		jsonTempPath = filepath.Join(tempPath, "info.json")
		if err := os.WriteFile(jsonTempPath, result.RawJSON, 0600); err != nil {
			_ = os.RemoveAll(tempPath)
			return nil, err
		}
	}

	cmd := ytDlpCommand(ctx, []string{
		// see comment below about ignoring errors for playlists
		"--ignore-errors",
		// TODO: deprecated in yt-dlp?
		"--no-call-home",
		// use non-fancy progress bar
		"--newline",
		// safer filenames
		"--restrict-filenames",
	})

	// Output template: caller may provide one; otherwise use a deterministic fallback in CWD
	// Note: caller should set a template rooted in the session temp dir.
	if options.Output != "" {
		cmd.Args = append(cmd.Args, "--output", options.Output)
	}

	// Print the final file paths after move/processing; also print plain filepath as a fallback
	cmd.Args = append(cmd.Args, "--print", "after_move:filepath")
	cmd.Args = append(cmd.Args, "--print", "filepath")

	if result.Options.noInfoDownload {
		cmd.Args = append(cmd.Args, "--batch-file", "-")
		cmd.Stdin = bytes.NewBufferString(result.RawURL + "\n")

		if result.Options.Type == TypePlaylist {
			cmd.Args = append(cmd.Args, "--yes-playlist")

			if result.Options.PlaylistStart > 0 {
				cmd.Args = append(cmd.Args,
					"--playlist-start", strconv.FormatUint(uint64(result.Options.PlaylistStart), 10),
				)
			}
			if result.Options.PlaylistEnd > 0 {
				cmd.Args = append(cmd.Args,
					"--playlist-end", strconv.FormatUint(uint64(result.Options.PlaylistEnd), 10),
				)
			}
			if result.Options.FlatPlaylist {
				cmd.Args = append(cmd.Args, "--flat-playlist")
			}
		} else {
			cmd.Args = append(cmd.Args,
				"--no-playlist",
			)
		}
	} else {
		cmd.Args = append(cmd.Args, "--load-info", jsonTempPath)
	}

	// force IPV4 Usage
	if result.Options.UseIPV4 {
		cmd.Args = append(cmd.Args, "-4")
	}
	// filter and playlist index
	if !result.Info.Direct && options.Filter != "" {
		cmd.Args = append(cmd.Args, "-f", options.Filter)
	}
	if options.PlaylistIndex > 0 {
		cmd.Args = append(cmd.Args, "--playlist-items", fmt.Sprint(options.PlaylistIndex))
	}
	if options.DownloadAudioOnly {
		cmd.Args = append(cmd.Args, "-x")
	}
	if options.EmbedMetadata {
		cmd.Args = append(cmd.Args, "--embed-metadata")
	}
	if options.EmbedSubs {
		cmd.Args = append(cmd.Args, "--embed-subs")
	}
	if options.ForceOverwrites {
		cmd.Args = append(cmd.Args, "--force-overwrites")
	}
	if options.DisableCaching {
		cmd.Args = append(cmd.Args, "--no-cache-dir")
	}
	if options.AudioFormats != "" {
		cmd.Args = append(cmd.Args, "--audio-format", options.AudioFormats)
	}
	if result.Options.ProxyUrl != "" {
		cmd.Args = append(cmd.Args, "--proxy", result.Options.ProxyUrl)
	}
	if result.Options.Downloader != "" {
		cmd.Args = append(cmd.Args, "--downloader", result.Options.Downloader)
	}
	if result.Options.DownloadSections != "" {
		cmd.Args = append(cmd.Args, "--download-sections", result.Options.DownloadSections)
	}
	if result.Options.CookiesFromBrowser != "" {
		cmd.Args = append(cmd.Args, "--cookies-from-browser", result.Options.CookiesFromBrowser)
	}
	if result.Options.Cookies != "" {
		cmd.Args = append(cmd.Args, "--cookies", result.Options.Cookies)
	}
	if result.Options.MergeOutputFormat != "" {
		cmd.Args = append(cmd.Args, "--merge-output-format", result.Options.MergeOutputFormat)
	}
	if result.Options.RemuxVideo != "" {
		cmd.Args = append(cmd.Args, "--remux-video", result.Options.RemuxVideo)
	}
	if result.Options.RecodeVideo != "" {
		cmd.Args = append(cmd.Args, "--recode-video", result.Options.RecodeVideo)
	}
	if result.Options.Fixup != "" {
		cmd.Args = append(cmd.Args, "--fixup", result.Options.Fixup)
	}
	if result.Options.SortingFormat != "" {
		cmd.Args = append(cmd.Args, "--format-sort", result.Options.SortingFormat)
	}
	if len(result.Options.AddHeaders) > 0 {
		for _, h := range result.Options.AddHeaders {
			if strings.TrimSpace(h) == "" {
				continue
			}
			cmd.Args = append(cmd.Args, "--add-header", h)
		}
	}

	cmd.Dir = tempPath

	if strings.TrimSpace(result.Options.FFmpegPostArgs) != "" {
		cmd.Args = append(cmd.Args, "--postprocessor-args", "ffmpeg:"+result.Options.FFmpegPostArgs)
	}

	// Capture stdout/stderr for parsing results and errors
	stdoutBuf := proc.NewHead(MaxInfoJSONBytes)
	stderrBuf := proc.NewTail(0)
	cmd.Stdout = stdoutBuf
	cmd.Stderr = stderrBuf

	log.Trace("cmd", " ", redactArgs(cmd.Args))
	err := cmd.Run()

	if stdoutBuf.Exceeded() {
		return nil, fmt.Errorf("yt-dlp: %w", proc.ErrOutputTooLarge)
	}

	// Parse printed file paths from stdout
	var files []string
	scanner := bufio.NewScanner(bytes.NewReader(stdoutBuf.Bytes()))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		downloadedPath, pathErr := sanitizeDownloadPath(line)
		if pathErr != nil {
			continue
		}

		// If relative, resolve against tempPath.
		if !filepath.IsAbs(line) {
			downloadedPath = filepath.Join(tempPath, downloadedPath)
		}

		if _, statErr := fs.Stat(downloadedPath); statErr == nil {
			files = append(files, downloadedPath)
		}
	}

	if err != nil {
		// The process error is returned with the reason yt-dlp gave for it, if any.
		if message := stderrError(stderrBuf.String()); message != "" {
			return files, fmt.Errorf("%w: %s", err, message)
		}

		return files, err
	}

	return files, nil
}

// sanitizeDownloadPath normalizes and validates a file path parsed from user/test input.
func sanitizeDownloadPath(filePath string) (string, error) {
	cleanPath := filepath.Clean(strings.TrimSpace(filePath))

	switch cleanPath {
	case "", ".", string(filepath.Separator):
		return "", fmt.Errorf("invalid download path")
	case "..":
		return "", fmt.Errorf("invalid download path")
	default:
		parentPrefix := ".." + string(filepath.Separator)
		if strings.HasPrefix(cleanPath, parentPrefix) {
			return "", fmt.Errorf("invalid download path")
		}

		return cleanPath, nil
	}
}
