package commands

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/ffmpeg/encode"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/proc"
)

// VideoTrimCommand configures the command name, flags, and action.
var VideoTrimCommand = &cli.Command{
	Name:      "trim",
	Usage:     "Trims a duration from the start (positive) or end (negative) of matching videos",
	ArgsUsage: "[filter]... <duration>",
	Description: "Streams are copied without re-encoding, so the cut starts at a keyframe near the requested position " +
		"rather than at the exact frame. This keeps video and audio starting together.",
	Flags: []cli.Flag{
		videoCountFlag,
		OffsetFlag,
		DryRunFlag("prints planned trim operations without writing files"),
		YesFlag(),
	},
	Action: videoTrimAction,
}

// videoTrimAction trims matching video files in-place or to sidecar outputs when originals are read-only.
func videoTrimAction(ctx *cli.Context) error {
	return CallWithDependencies(ctx, func(conf *config.Config) error {
		if conf.DisableFFmpeg() {
			return fmt.Errorf("ffmpeg is disabled")
		}

		filterArgs, durationArg, err := videoSplitTrimArgs(ctx.Args().Slice())
		if err != nil {
			return cli.Exit(err.Error(), 2)
		}

		trimDuration, err := videoParseTrimDuration(durationArg)
		if err != nil {
			return cli.Exit(err.Error(), 2)
		}

		filter := videoNormalizeFilter(filterArgs)
		results, err := videoSearchResults(filter, ctx.Int(videoCountFlag.Name), ctx.Int(OffsetFlag.Name))
		if err != nil {
			return err
		}

		plans, preflight, err := videoBuildTrimPlans(conf, results, trimDuration)
		if err != nil {
			return err
		}

		if len(plans) == 0 {
			log.Infof("trim: found no matching videos")
			return nil
		}

		if !ctx.Bool("dry-run") {
			if err = videoCheckFreeSpace(preflight); err != nil {
				return err
			}
		}

		if !ctx.Bool("dry-run") {
			// Refused before the prompt, so the operator is not asked to confirm a run that cannot start.
			if refused := videoMigrationRefused(conf, "trim", 0); refused != nil {
				return refused
			}

			if proceed, confirmErr := ConfirmAction(ctx.Bool("yes"), fmt.Sprintf("Trim %d video files", len(plans))); confirmErr != nil {
				return confirmErr
			} else if !proceed {
				log.Info("trim: canceled")
				return nil
			}
		}

		var planned, processed, skipped, failed int
		convert := get.Convert()

		for _, plan := range plans {
			if ctx.Bool("dry-run") {
				log.Infof("trim: would trim %s by %s", clean.Log(plan.IndexPath), trimDuration.String())
				planned++
				continue
			}

			// Changed files are indexed again, which must not happen during a face migration, so the
			// batch stops before the next file when one holds the lock, including one started meanwhile.
			if refused := videoMigrationRefused(conf, "trim", processed+failed); refused != nil {
				log.Info(formatVideoSummary("trim", false, planned, processed, skipped, failed))
				return refused
			}

			changed := trackVideo(plan.PhotoUID, plan.Sidecar)
			err = videoTrimFile(conf, convert, plan, trimDuration, true)
			changed.Record(activity.ActionFile, 0)

			if err != nil {
				log.Errorf("trim: %s", clean.ErrorFull(err))
				failed++
				continue
			}

			processed++
		}

		log.Info(formatVideoSummary("trim", ctx.Bool("dry-run"), planned, processed, skipped, failed))

		if failed > 0 {
			return fmt.Errorf("trim: %s", formatFailedCount(failed, "file", "files"))
		}

		return nil
	})
}

// videoTrimPlan holds a resolved trim operation for a single video file.
type videoTrimPlan struct {
	PhotoUID  string
	IndexPath string
	SrcPath   string
	DestPath  string
	Duration  time.Duration
	SizeBytes int64
	Sidecar   bool
}

// videoBuildTrimPlans prepares trim operations and preflight size checks from search results.
func videoBuildTrimPlans(conf *config.Config, results []search.Photo, trimDuration time.Duration) ([]videoTrimPlan, []videoOutputPlan, error) {
	plans := make([]videoTrimPlan, 0, len(results))
	preflight := make([]videoOutputPlan, 0, len(results))

	absTrim := trimDuration
	if absTrim < 0 {
		absTrim = -absTrim
	}

	for _, found := range results {
		videoFile, ok := videoPrimaryFile(found)
		if !ok {
			log.Warnf("trim: missing video file for %s", clean.Log(found.PhotoUID))
			continue
		}

		if videoFile.FileSidecar {
			log.Warnf("trim: skipping sidecar file %s", clean.Log(videoFile.FileName))
			continue
		}

		if videoFile.MediaType == entity.MediaLive {
			log.Warnf("trim: skipping live photo video %s", clean.Log(videoFile.FileName))
			continue
		}

		if videoFile.FileDuration <= 0 {
			log.Warnf("trim: missing duration for %s", clean.Log(videoFile.FileName))
			continue
		}

		remaining := videoFile.FileDuration - absTrim
		if remaining < time.Second {
			log.Errorf("trim: duration exceeds available length for %s", clean.Log(videoFile.FileName))
			continue
		}

		srcPath := photoprism.FileName(videoFile.FileRoot, videoFile.FileName)
		if !fs.FileExistsNotEmpty(srcPath) {
			log.Warnf("trim: missing file %s", clean.Log(srcPath))
			continue
		}

		destPath := srcPath
		useSidecar := false

		if conf.ReadOnly() || !fs.PathWritable(filepath.Dir(srcPath)) || !fs.Writable(srcPath) {
			if !conf.SidecarWritable() || !fs.PathWritable(conf.SidecarPath()) {
				return nil, nil, config.ErrReadOnly
			}

			destPath = videoSidecarPath(srcPath, conf.OriginalsPath(), conf.SidecarPath())
			useSidecar = true
		}

		if useSidecar && fs.FileExistsNotEmpty(destPath) {
			log.Warnf("trim: output already exists %s", clean.Log(destPath))
			continue
		}

		plans = append(plans, videoTrimPlan{
			PhotoUID:  found.PhotoUID,
			IndexPath: srcPath,
			SrcPath:   srcPath,
			DestPath:  destPath,
			Duration:  videoFile.FileDuration,
			SizeBytes: videoFile.FileSize,
			Sidecar:   useSidecar,
		})

		preflight = append(preflight, videoOutputPlan{
			Destination: destPath,
			SizeBytes:   videoFile.FileSize,
		})
	}

	return plans, preflight, nil
}

// videoTrimFile executes the trim operation and refreshes previews/thumbnails before reindexing.
func videoTrimFile(conf *config.Config, convert *photoprism.Convert, plan videoTrimPlan, trimDuration time.Duration, noBackup bool) error {
	start := time.Duration(0)
	absTrim := trimDuration
	if absTrim < 0 {
		absTrim = -absTrim
	}

	if trimDuration > 0 {
		start = absTrim
	}

	remaining := plan.Duration - absTrim
	if remaining < time.Second {
		return fmt.Errorf("remaining duration too short for %s", clean.Log(plan.SrcPath))
	}

	ext := filepath.Ext(plan.DestPath)
	if ext == "" {
		ext = filepath.Ext(plan.SrcPath)
	}
	if ext == "" {
		ext = ".tmp"
	}

	tempDest := plan.DestPath
	if filepath.Ext(tempDest) == "" {
		tempDest += ext
	}

	tempPath, err := videoCreateStageFile(tempDest, videoCreatesSidecarDir(conf, plan.Sidecar))
	if err != nil {
		return err
	}

	published := false
	defer func() {
		if !published {
			_ = os.Remove(tempPath)
		}
	}()

	cmd := videoTrimCmd(conf.FFmpegBin(), plan.SrcPath, tempPath, start, remaining)
	cmd.Env = append(cmd.Env, fmt.Sprintf("HOME=%s", conf.CmdCachePath()))

	log.Debugf("ffmpeg: %s", clean.Log(encode.LogCmd(cmd)))

	stderr := proc.NewTail(0)
	cmd.Stderr = stderr

	if err = proc.Run(cmd, 0); err != nil {
		return fmt.Errorf("ffmpeg failed for %s: %s", clean.Log(plan.SrcPath), strings.TrimSpace(encode.CleanOutput(stderr.String())))
	}

	if !fs.FileExistsNotEmpty(tempPath) {
		return fmt.Errorf("trim output missing for %s", clean.Log(plan.SrcPath))
	}

	if err = videoPreserveMode(tempPath, plan.DestPath); err != nil {
		return err
	}

	// A sidecar output never replaces a file, and a trimmed original replaces the original atomically.
	if plan.Sidecar {
		if fs.FileExists(plan.DestPath) {
			return fmt.Errorf("output already exists %s", clean.Log(plan.DestPath))
		}

		if err = fs.PublishFile(tempPath, plan.DestPath, false); err != nil {
			return err
		}
	} else {
		if !noBackup {
			backupPath := plan.DestPath + ".backup"
			if fs.FileExists(backupPath) {
				_ = os.Remove(backupPath)
			}
			if err = os.Rename(plan.DestPath, backupPath); err != nil {
				return err
			}
			_ = os.Chmod(backupPath, fs.ModeBackupFile)
		}

		if err = fs.PublishFile(tempPath, plan.DestPath, true); err != nil {
			return err
		}
	}

	published = true

	mediaFile, err := photoprism.NewMediaFile(plan.DestPath)
	if err != nil {
		return err
	}

	if convert != nil {
		if img, imgErr := convert.ToImage(mediaFile, true); imgErr != nil {
			log.Warnf("trim: %s", clean.ErrorFull(imgErr))
		} else if img != nil {
			if thumbsErr := img.GenerateThumbnails(conf.ThumbCachePath(), true); thumbsErr != nil {
				log.Warnf("trim: %s", clean.ErrorFull(thumbsErr))
			}
		}
	}

	return videoReindexRelated(conf, plan.IndexPath)
}

// videoTrimCmd builds an ffmpeg command that trims a source file with stream copy.
func videoTrimCmd(ffmpegBin, srcName, destName string, start, duration time.Duration) *exec.Cmd {
	args := []string{
		"-hide_banner",
		"-y",
	}

	if start > 0 {
		args = append(args, "-ss", videoFFmpegSeconds(start))
	}

	args = append(args, encode.InputArgs(srcName)...)

	args = append(args,
		"-t", videoFFmpegSeconds(duration),
		"-map", "0",
		"-dn",
		"-ignore_unknown",
		"-codec", "copy",
		"-avoid_negative_ts", "make_zero",
	)

	if videoTrimFastStart(destName) {
		args = append(args, "-movflags", "+faststart")
	}

	args = append(args, destName)

	// #nosec G204 -- arguments are built from validated inputs and config.
	return exec.Command(ffmpegBin, args...)
}

// videoTrimFastStart reports whether the trim output should enable faststart for MP4/MOV containers.
func videoTrimFastStart(destName string) bool {
	switch fs.LowerExt(destName) {
	case fs.ExtMp4, fs.ExtMov, fs.ExtQT, ".m4v":
		return true
	default:
		return false
	}
}
