package commands

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/ai/vision"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/pkg/clean"
)

// VisionPullCommand configures the command name, flags, and action.
var VisionPullCommand = &cli.Command{
	Name:  "pull",
	Usage: "Downloads the configured computer vision models",
	Flags: []cli.Flag{
		&cli.StringFlag{
			Name:    "models",
			Aliases: []string{"m"},
			Usage:   "only pull the specified `MODELS` (comma-separated), e.g. caption or gemma4:latest",
		},
		&cli.BoolFlag{
			Name:    "json",
			Aliases: []string{"j"},
			Usage:   "print machine-readable JSON",
		},
		DryRunFlag("print the planned pulls without downloading any models"),
		&cli.IntFlag{
			Name:  "parallel",
			Usage: "maximum number of concurrent downloads",
			Value: vision.DefaultPullParallel,
		},
		&cli.DurationFlag{
			Name:  "timeout",
			Usage: "timeout per model, e.g. 5m or 30m",
			Value: vision.DefaultPullTimeout,
		},
		&cli.IntFlag{
			Name:  "retries",
			Usage: "number of retries after a transient failure",
			Value: vision.DefaultPullRetries,
		},
		&cli.StringFlag{
			Name:  "ollama-uri",
			Usage: "override the Ollama base `URL` from vision.yml or OLLAMA_BASE_URL",
		},
		&cli.StringFlag{
			Name:  "tf-repo",
			Usage: "base `URL` for TensorFlow model archives without a direct URL",
			Value: vision.DefaultTFRepo,
		},
		&cli.StringFlag{
			Name:  "onnx-repo",
			Usage: "base `URL` for ONNX model downloads",
			Value: vision.DefaultONNXRepo,
		},
		&cli.StringFlag{
			Name:  "checksum",
			Usage: "SHA-256 checksum override for a single local model download",
		},
		ForceFlag("downloads models again even if they are already installed"),
	},
	Action: visionPullAction,
}

// visionPullAction downloads the configured computer vision models from their providers.
func visionPullAction(ctx *cli.Context) error {
	parallel := ctx.Int("parallel")

	if parallel < 1 {
		return cli.Exit("vision: --parallel must be at least 1", 2)
	}

	retries := ctx.Int("retries")

	if retries < 0 {
		return cli.Exit("vision: --retries must not be negative", 2)
	}

	timeout := ctx.Duration("timeout")

	if timeout <= 0 {
		return cli.Exit("vision: --timeout must be greater than zero", 2)
	}

	jsonOutput := ctx.Bool("json")
	dryRun := ctx.Bool("dry-run")

	return CallWithDependencies(ctx, func(conf *config.Config) error {
		opts := vision.PullOptions{
			ModelsPath: conf.ModelsPath(),
			OllamaURI:  ctx.String("ollama-uri"),
			TFRepo:     ctx.String("tf-repo"),
			ONNXRepo:   ctx.String("onnx-repo"),
			Force:      ctx.Bool("force"),
			DryRun:     dryRun,
			Parallel:   parallel,
			Timeout:    timeout,
			Retries:    retries,
			Checksum:   ctx.String("checksum"),
			Selected:   vision.ParsePullModels(ctx.String("models")),
		}

		if !jsonOutput {
			opts.Logf = log.Infof
		}

		var models vision.Models

		if vision.Config != nil {
			models = vision.Config.Models
		}

		targets, err := vision.ResolvePullTargets(models, opts)

		if err != nil {
			return cli.Exit(err.Error(), 1)
		}

		results := vision.PullModels(context.Background(), targets, opts)

		if jsonOutput {
			if err = printVisionPullJSON(results); err != nil {
				return cli.Exit(err.Error(), 1)
			}
		} else {
			printVisionPullResults(targets, results, dryRun)
		}

		if failed := visionPullFailed(results); failed > 0 && !dryRun {
			return cli.Exit(fmt.Sprintf("vision: %d of %d models failed to pull", failed, len(results)), 1)
		}

		return nil
	})
}

// printVisionPullJSON prints the pull results as a JSON array.
func printVisionPullJSON(results []vision.PullResult) error {
	if results == nil {
		results = make([]vision.PullResult, 0)
	}

	data, err := json.MarshalIndent(results, "", "  ")

	if err != nil {
		return err
	}

	fmt.Println(string(data))

	return nil
}

// visionPullFailed returns the number of results with an error status.
func visionPullFailed(results []vision.PullResult) int {
	failed := 0

	for _, result := range results {
		if result.Status == vision.PullStatusError {
			failed++
		}
	}

	return failed
}

// visionPullLocation returns a redacted URL for display in dry-run output.
func visionPullLocation(raw string) string {
	if raw == "" {
		return "?"
	}

	if redacted := clean.UriRedacted(clean.Uri(raw)); redacted != "" {
		return redacted
	}

	return "?"
}

// printVisionPullResults logs one line per model and a compact summary.
func printVisionPullResults(targets []*vision.PullTarget, results []vision.PullResult, dryRun bool) {
	pulled, downloaded, skipped, failed := 0, 0, 0, 0

	for i, result := range results {
		var target *vision.PullTarget

		if i < len(targets) {
			target = targets[i]
		}

		switch result.Status {
		case vision.PullStatusError:
			failed++
			log.Errorf("vision: failed to pull %s model %s: %s", result.Provider, result.Model, result.Error)
		case vision.PullStatusSkipped:
			skipped++
			log.Infof("vision: skipped %s model %s: %s", result.Provider, result.Model, result.Message)
		case vision.PullStatusDryRun:
			switch result.Action {
			case vision.PullActionSkipped:
				skipped++
				log.Infof("dry-run: would skip %s model %s: %s", result.Provider, result.Model, result.Message)
			case vision.PullActionPulled:
				pulled++
				log.Infof("dry-run: would pull %s model %s from %s", result.Provider, result.Model, visionPullLocation(visionPullEndpoint(target)))
			default:
				downloaded++
				log.Infof("dry-run: would download %s model %s from %s", result.Provider, result.Model, visionPullLocation(visionPullURL(target)))
			}
		case vision.PullStatusOk:
			if result.Action == vision.PullActionPulled {
				pulled++
				log.Infof("vision: pulled %s model %s", result.Provider, result.Model)
			} else {
				downloaded++

				if result.Message != "" {
					log.Infof("vision: downloaded %s model %s: %s", result.Provider, result.Model, result.Message)
				} else {
					log.Infof("vision: downloaded %s model %s", result.Provider, result.Model)
				}
			}
		}
	}

	if dryRun {
		log.Infof("dry-run: %d to pull, %d to download, %d skipped", pulled, downloaded, skipped)
	} else {
		log.Infof("vision: %d pulled, %d downloaded, %d skipped, %d failed", pulled, downloaded, skipped, failed)
	}
}

// visionPullEndpoint returns the endpoint of a pull target, if any.
func visionPullEndpoint(target *vision.PullTarget) string {
	if target == nil {
		return ""
	}

	return target.Endpoint
}

// visionPullURL returns the download URL of a pull target, if any.
func visionPullURL(target *vision.PullTarget) string {
	if target == nil {
		return ""
	}

	return target.URL
}
