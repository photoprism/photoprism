package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/ffmpeg"
	"github.com/photoprism/photoprism/internal/ffmpeg/encode"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/media/video"
)

// VideoRemuxCommand configures the command name, flags, and action.
var VideoRemuxCommand = &cli.Command{
	Name:      "remux",
	Usage:     "Remuxes AVC videos into an MP4 container",
	ArgsUsage: "[filter]...",
	Flags: []cli.Flag{
		videoCountFlag,
		OffsetFlag,
		videoForceFlag,
		DryRunFlag("prints planned remux operations without writing files"),
		YesFlag(),
	},
	Action: videoRemuxAction,
}

// videoRemuxAction remuxes matching AVC files into MP4 containers.
func videoRemuxAction(ctx *cli.Context) error {
	return CallWithDependencies(ctx, func(conf *config.Config) error {
		if conf.DisableFFmpeg() {
			return fmt.Errorf("ffmpeg is disabled")
		}

		filter := videoNormalizeFilter(ctx.Args().Slice())
		results, err := videoSearchResults(filter, ctx.Int(videoCountFlag.Name), ctx.Int(OffsetFlag.Name))
		if err != nil {
			return err
		}

		plans, preflight, skipped, err := videoBuildRemuxPlans(conf, results, ctx.Bool(videoForceFlag.Name))
		if err != nil {
			return err
		}

		if len(plans) == 0 && skipped == 0 {
			log.Infof("remux: found no matching videos")
			return nil
		}

		if !ctx.Bool("dry-run") {
			if err = videoCheckFreeSpace(preflight); err != nil {
				return err
			}
		}

		if !ctx.Bool("dry-run") && len(plans) > 0 {
			// Refused before the prompt, so the operator is not asked to confirm a run that cannot start.
			if refused := videoMigrationRefused(conf, "remux", 0); refused != nil {
				return refused
			}

			if proceed, confirmErr := ConfirmAction(ctx.Bool("yes"), fmt.Sprintf("Remux %d video files", len(plans))); confirmErr != nil {
				return confirmErr
			} else if !proceed {
				log.Info("remux: canceled")
				return nil
			}
		}

		var planned, processed, failed int
		convert := get.Convert()

		for _, plan := range plans {
			if ctx.Bool("dry-run") {
				log.Infof("remux: would remux %s to %s", clean.Log(plan.SrcPath), clean.Log(plan.DestPath))
				planned++
				continue
			}

			// Changed files are indexed again, which must not happen during a face migration, so the
			// batch stops before the next file when one holds the lock, including one started meanwhile.
			if refused := videoMigrationRefused(conf, "remux", processed+failed); refused != nil {
				log.Info(formatVideoSummary("remux", false, planned, processed, skipped, failed))
				return refused
			}

			changed := trackVideo(plan.PhotoUID, plan.Sidecar)
			err = videoRemuxFile(conf, convert, plan, ctx.Bool(videoForceFlag.Name))
			changed.Record(activity.ActionFile, 0)

			if err != nil {
				log.Errorf("remux: %s", clean.ErrorFull(err))
				failed++
				continue
			}

			processed++
		}

		log.Info(formatVideoSummary("remux", ctx.Bool("dry-run"), planned, processed, skipped, failed))

		if failed > 0 {
			return fmt.Errorf("remux: %s", formatFailedCount(failed, "file", "files"))
		}

		return nil
	})
}

// videoRemuxPlan holds a resolved remux operation for a single video file.
type videoRemuxPlan struct {
	PhotoUID  string
	IndexPath string
	SrcPath   string
	DestPath  string
	SizeBytes int64
	Sidecar   bool
}

// videoBuildRemuxPlans prepares remux operations and preflight size checks from search results.
func videoBuildRemuxPlans(conf *config.Config, results []search.Photo, force bool) ([]videoRemuxPlan, []videoOutputPlan, int, error) {
	plans := make([]videoRemuxPlan, 0, len(results))
	preflight := make([]videoOutputPlan, 0, len(results))
	skipped := 0
	inputs := make([]string, 0, len(results))

	for _, found := range results {
		videoFile, ok := videoPrimaryFile(found)
		if !ok {
			log.Warnf("remux: missing video file for %s", clean.Log(found.PhotoUID))
			skipped++
			continue
		}

		srcPath := photoprism.ConfigFileName(conf, videoFile.FileRoot, videoFile.FileName)
		sourceExists := fs.FileExistsNotEmpty(srcPath)

		if sourceExists {
			inputs = append(inputs, srcPath)
		}

		if videoFile.FileSidecar {
			log.Warnf("remux: skipping sidecar file %s", clean.Log(videoFile.FileName))
			skipped++
			continue
		}

		if videoFile.MediaType == entity.MediaLive {
			log.Warnf("remux: skipping live photo video %s", clean.Log(videoFile.FileName))
			skipped++
			continue
		}

		if !sourceExists {
			log.Warnf("remux: missing file %s", clean.Log(srcPath))
			skipped++
			continue
		}

		if !videoCodecIsAvc(videoFile.FileCodec) && !force {
			if !videoFallbackCodecAvc(srcPath) {
				log.Warnf("remux: skipping non-AVC video %s", clean.Log(videoFile.FileName))
				skipped++
				continue
			}
		}

		if matched := ffmpeg.Exclude().Match(videoFile.FileCodec, fs.FileType(srcPath).String()); matched != "" {
			log.Warnf("remux: skipping %s because format %s is on the FFmpeg exclude list", clean.Log(videoFile.FileName), clean.Log(matched))
			skipped++
			continue
		}

		destPath := fs.StripKnownExt(srcPath) + fs.ExtMp4
		useSidecar := false
		indexPath := destPath

		if conf.ReadOnly() || !fs.PathWritable(filepath.Dir(srcPath)) || !fs.Writable(srcPath) {
			if !conf.SidecarWritable() || !fs.PathWritable(conf.SidecarPath()) {
				return nil, nil, skipped, config.ErrReadOnly
			}

			sidecarBase := videoSidecarPath(srcPath, conf.OriginalsPath(), conf.SidecarPath())
			destPath = fs.StripKnownExt(sidecarBase) + fs.ExtMp4
			useSidecar = true
			indexPath = srcPath
		}

		if destPath != srcPath && fs.FileExistsNotEmpty(destPath) && !force {
			log.Warnf("remux: output already exists %s", clean.Log(destPath))
			skipped++
			continue
		}

		plans = append(plans, videoRemuxPlan{
			PhotoUID:  found.PhotoUID,
			IndexPath: indexPath,
			SrcPath:   srcPath,
			DestPath:  destPath,
			SizeBytes: videoFile.FileSize,
			Sidecar:   useSidecar,
		})

		preflight = append(preflight, videoOutputPlan{
			Destination: destPath,
			SizeBytes:   videoFile.FileSize,
		})
	}

	if err := videoValidateRemuxPlans(plans, inputs); err != nil {
		return nil, nil, skipped, err
	}

	return plans, preflight, skipped, nil
}

// videoRemuxFile runs ffmpeg remuxing and refreshes previews/thumbnails before reindexing.
func videoRemuxFile(conf *config.Config, convert *photoprism.Convert, plan videoRemuxPlan, force bool) error {
	tempPath, err := videoCreateStageFile(plan.DestPath, videoCreatesSidecarDir(conf, plan.Sidecar))
	if err != nil {
		return err
	}

	published := false
	defer func() {
		if !published {
			_ = os.Remove(tempPath)
		}
	}()

	opt := encode.NewRemuxOptions(conf.FFmpegBin(), fs.VideoMp4, true)
	opt.Force = true

	if ffmpeg.Exclude().Contains(fs.FileType(plan.SrcPath).String()) {
		return fmt.Errorf("format %s is excluded from FFmpeg processing", clean.Log(fs.FileType(plan.SrcPath).String()))
	}

	if err = ffmpeg.RemuxFile(plan.SrcPath, tempPath, opt); err != nil {
		return err
	}

	if !fs.FileExistsNotEmpty(tempPath) {
		return fmt.Errorf("remux output missing for %s", clean.Log(plan.SrcPath))
	}

	if err = videoPreserveMode(tempPath, plan.DestPath); err != nil {
		return err
	}

	// An existing output is replaced atomically, and only with force unless it is the source itself.
	replace := force || !plan.Sidecar && plan.DestPath == plan.SrcPath

	if !replace && fs.FileExists(plan.DestPath) {
		return fmt.Errorf("output already exists %s", clean.Log(plan.DestPath))
	} else if plan.DestPath != plan.SrcPath && fs.IsSymlink(plan.DestPath) {
		return fmt.Errorf("output %s is a symbolic link", clean.Log(plan.DestPath))
	}

	if err = fs.PublishFile(tempPath, plan.DestPath, replace); err != nil {
		return err
	}

	published = true

	mediaFile, err := photoprism.NewMediaFile(plan.DestPath)
	if err != nil {
		return err
	}

	if convert != nil {
		if img, imgErr := convert.ToImage(mediaFile, true); imgErr != nil {
			log.Warnf("remux: %s", clean.ErrorFull(imgErr))
		} else if img != nil {
			if thumbsErr := img.GenerateThumbnails(conf.ThumbCachePath(), true); thumbsErr != nil {
				log.Warnf("remux: %s", clean.ErrorFull(thumbsErr))
			}
		}
	}

	return videoReindexRelated(conf, plan.IndexPath)
}

// videoCodecIsAvc reports whether a codec string maps to an AVC/H.264 variant.
func videoCodecIsAvc(codec string) bool {
	value := strings.ToLower(strings.TrimSpace(codec))
	if value == "" {
		return false
	}

	if value == "h264" || value == "x264" {
		return true
	}

	switch video.Codecs[value] {
	case video.CodecAvc1, video.CodecAvc2, video.CodecAvc3, video.CodecAvc4:
		return true
	default:
		return false
	}
}

// videoFallbackCodecAvc probes codec metadata when the indexed codec is missing.
func videoFallbackCodecAvc(srcPath string) bool {
	mediaFile, err := photoprism.NewMediaFile(srcPath)
	if err != nil {
		return false
	}

	if info := mediaFile.VideoInfo(); info.VideoCodec != "" {
		return videoCodecIsAvc(info.VideoCodec)
	}

	return mediaFile.MetaData().CodecAvc()
}
