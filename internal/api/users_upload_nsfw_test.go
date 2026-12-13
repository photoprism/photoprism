package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/ai/nsfw"
	"github.com/photoprism/photoprism/internal/ai/vision"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/media"
)

// stubNSFW installs a detector result for the duration of a test.
func stubNSFW(t *testing.T, results []nsfw.Result, err error) {
	t.Helper()

	vision.SetNSFWUploadFunc(func(vision.Files, media.Src) ([]nsfw.Result, error) {
		return results, err
	})
	previousPreview := nsfwUploadPreview
	nsfwUploadPreview = func(fileName string) ([]string, func(), error) {
		return []string{fileName}, func() {}, nil
	}

	t.Cleanup(func() {
		vision.SetNSFWUploadFunc(nil)
		nsfwUploadPreview = previousPreview
	})
}

// TestUploadScreeningPreview verifies that images are screened from a temporary rendition and sidecars
// are not sent to the image detector.
func TestUploadScreeningPreview(t *testing.T) {
	t.Run("Sidecar", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "photo.xmp")
		require.NoError(t, os.WriteFile(fileName, []byte("<x:xmpmeta/>"), fs.ModeFile))
		previews, cleanup, err := uploadScreeningPreview(fileName)
		require.NoError(t, err)
		assert.Empty(t, previews)
		require.NotNil(t, cleanup)
		cleanup()
	})
	t.Run("DecodableImage", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "photo.jpg")
		require.NoError(t, fs.Copy(filepath.Join("..", "..", "pkg", "fs", "testdata", "progressive-444.jpg"), fileName, false))
		previews, cleanup, err := uploadScreeningPreview(fileName)
		require.NoError(t, err)
		require.NotNil(t, cleanup)
		require.Len(t, previews, 1)
		assert.NotEqual(t, fileName, previews[0], "images are screened from a rendition, not the original")
		cleanup()
	})
	t.Run("Rendition", func(t *testing.T) {
		// The budget admits the 5 MiB libvips needs but not the 12 MiB of a Go decode.
		maxBytes := fs.MaxDecodeBytes
		fs.MaxDecodeBytes = 8 << 20
		t.Cleanup(func() { fs.MaxDecodeBytes = maxBytes })
		fileName := filepath.Join(t.TempDir(), "progressive.jpg")
		require.NoError(t, fs.Copy(filepath.Join("..", "..", "pkg", "fs", "testdata", "progressive-444.jpg"), fileName, false))
		previews, cleanup, err := uploadScreeningPreview(fileName)
		require.NoError(t, err)
		require.NotNil(t, cleanup)
		require.Len(t, previews, 1)
		assert.NotEqual(t, fileName, previews[0])
		cfg, _, err := fs.DecodeImageConfigFile(previews[0])
		require.NoError(t, err)
		assert.Equal(t, 720, cfg.Width)
		cleanup()
		assert.NoFileExists(t, previews[0])
		assert.FileExists(t, fileName)
	})
	t.Run("Raw", func(t *testing.T) {
		// A RAW file is screened from its developed image and the embedded preview indexing falls back to.
		conf := get.Config()
		if !conf.RawEnabled() || conf.DisableExifTool() {
			t.Skip("RAW conversion and ExifTool must be enabled")
		}

		fileName := filepath.Join(t.TempDir(), "camera.dng")
		require.NoError(t, fs.Copy(filepath.Join(conf.SamplesPath(), "canon_eos_6d.dng"), fileName, false))
		start := time.Now()
		previews, cleanup, err := uploadScreeningPreview(fileName)
		require.NoError(t, err)
		t.Logf("raw previews created in %s", time.Since(start))
		require.NotNil(t, cleanup)
		require.Len(t, previews, 2)
		cleanup()
		for _, preview := range previews {
			assert.NoFileExists(t, preview)
		}
	})
}

// TestNsfwUploadStatus verifies that screening distinguishes unsafe and unavailable files.
func TestNsfwUploadStatus(t *testing.T) {
	t.Run("DisabledDetectorIsAdmitted", func(t *testing.T) {
		previous := vision.Config
		vision.Config = &vision.ConfigValues{Models: vision.Models{{Type: vision.ModelTypeNsfw, Disabled: true}}}
		t.Cleanup(func() { vision.Config = previous })
		assert.Equal(t, nsfw.StatusSafe, nsfwUploadStatus("unscreened.jpg"))
	})
	t.Run("SafeIsAdmitted", func(t *testing.T) {
		stubNSFW(t, []nsfw.Result{nsfw.NewResult(0.01, nsfw.DefaultThreshold)}, nil)
		assert.Equal(t, nsfw.StatusSafe, nsfwUploadStatus("holiday.jpg"))
	})
	t.Run("UnsafeIsRejected", func(t *testing.T) {
		stubNSFW(t, []nsfw.Result{nsfw.NewResult(0.99, nsfw.DefaultThreshold)}, nil)
		assert.Equal(t, nsfw.StatusUnsafe, nsfwUploadStatus("offensive.jpg"))
	})
	t.Run("DetectorErrorIsUnavailable", func(t *testing.T) {
		stubNSFW(t, nil, errors.New("inference failed"))
		assert.Equal(t, nsfw.StatusUnavailable, nsfwUploadStatus("unreadable.jpg"))
	})
	t.Run("DetectorFailureIsUnavailable", func(t *testing.T) {
		stubNSFW(t, nil, fmt.Errorf("%w: model is missing", nsfw.ErrDetectorUnavailable))
		assert.Equal(t, nsfw.StatusUnavailable, nsfwUploadStatus("unscreened.jpg"))
	})
	t.Run("NoResultIsUnavailable", func(t *testing.T) {
		stubNSFW(t, []nsfw.Result{}, nil)
		assert.Equal(t, nsfw.StatusUnavailable, nsfwUploadStatus("empty.jpg"))
	})
	t.Run("UndecidedResultIsUnavailable", func(t *testing.T) {
		stubNSFW(t, []nsfw.Result{nsfw.Unavailable("thumbnail is missing")}, nil)
		assert.Equal(t, nsfw.StatusUnavailable, nsfwUploadStatus("undecided.jpg"))
	})
	// The zero value must behave like any other undecided result.
	t.Run("ZeroResultIsUnavailable", func(t *testing.T) {
		stubNSFW(t, []nsfw.Result{{}}, nil)
		assert.Equal(t, nsfw.StatusUnavailable, nsfwUploadStatus("zero.jpg"))
	})
	// Screening that was never configured is the operator's choice, not a fault. Rejecting
	// here would delete every upload on an instance whose vision.yml disables the model.
	t.Run("NotConfiguredIsAdmitted", func(t *testing.T) {
		stubNSFW(t, nil, fmt.Errorf("%w: missing nsfw model", nsfw.ErrNotConfigured))
		assert.Equal(t, nsfw.StatusSafe, nsfwUploadStatus("unscreened.jpg"))
	})
	safe, unsafe := nsfw.NewResult(0.01, nsfw.DefaultThreshold), nsfw.NewResult(0.99, nsfw.DefaultThreshold)
	// screen stubs one preview and one result per detector call, as single-image request formats send.
	screen := func(t *testing.T, previewErr error, results map[string]nsfw.Result, names ...string) (status nsfw.Status, seen []string, cleaned int) {
		t.Helper()
		stubNSFW(t, nil, nil)
		vision.SetNSFWUploadFunc(func(images vision.Files, _ media.Src) ([]nsfw.Result, error) {
			require.Len(t, images, 1)
			seen = append(seen, images[0])
			result, ok := results[images[0]]
			if !ok {
				return nil, nil
			}
			return []nsfw.Result{result}, nil
		})
		nsfwUploadPreview = func(string) ([]string, func(), error) {
			return names, func() { cleaned++ }, previewErr
		}
		status = nsfwUploadStatus("camera.dng")
		return status, seen, cleaned
	}
	t.Run("UnsafePreviewWins", func(t *testing.T) {
		for _, order := range [][]string{{"embedded-1.jpg", "rendition.jpg"}, {"rendition.jpg", "embedded-1.jpg"}} {
			status, seen, cleaned := screen(t, nil, map[string]nsfw.Result{"embedded-1.jpg": safe, "rendition.jpg": unsafe}, order...)
			assert.Equal(t, nsfw.StatusUnsafe, status, order)
			assert.Contains(t, seen, "rendition.jpg")
			assert.Equal(t, 1, cleaned)
		}
	})
	t.Run("SafePreviewsAreAdmitted", func(t *testing.T) {
		status, seen, _ := screen(t, nil, map[string]nsfw.Result{"embedded-1.jpg": safe, "rendition.jpg": safe}, "embedded-1.jpg", "rendition.jpg")
		assert.Equal(t, nsfw.StatusSafe, status)
		assert.Equal(t, []string{"embedded-1.jpg", "rendition.jpg"}, seen)
	})
	t.Run("MissingPreviewResultIsUnavailable", func(t *testing.T) {
		status, _, _ := screen(t, nil, map[string]nsfw.Result{"embedded-1.jpg": safe}, "embedded-1.jpg", "rendition.jpg")
		assert.Equal(t, nsfw.StatusUnavailable, status)
	})
	t.Run("UnsafeWinsOverUndecided", func(t *testing.T) {
		status, _, _ := screen(t, nil, map[string]nsfw.Result{"embedded-1.jpg": nsfw.Unavailable("unreadable"), "rendition.jpg": unsafe}, "embedded-1.jpg", "rendition.jpg")
		assert.Equal(t, nsfw.StatusUnsafe, status)
	})
	t.Run("DetectorErrorEndsScreening", func(t *testing.T) {
		calls := 0
		stubNSFW(t, nil, nil)
		vision.SetNSFWUploadFunc(func(vision.Files, media.Src) ([]nsfw.Result, error) {
			calls++
			return nil, errors.New("service timeout")
		})
		nsfwUploadPreview = func(string) ([]string, func(), error) {
			return []string{"embedded-1.jpg", "rendition.jpg"}, func() {}, nil
		}
		assert.Equal(t, nsfw.StatusUnavailable, nsfwUploadStatus("camera.dng"))
		assert.Equal(t, 1, calls)
	})
	t.Run("PartialPreviewsUnsafeWins", func(t *testing.T) {
		status, _, cleaned := screen(t, errors.New("preview timeout"), map[string]nsfw.Result{"embedded-1.jpg": unsafe}, "embedded-1.jpg")
		assert.Equal(t, nsfw.StatusUnsafe, status)
		assert.Equal(t, 1, cleaned, "partial previews are removed")
	})
	t.Run("PartialPreviewsSafeIsUnavailable", func(t *testing.T) {
		status, _, cleaned := screen(t, errors.New("preview timeout"), map[string]nsfw.Result{"embedded-1.jpg": safe}, "embedded-1.jpg")
		assert.Equal(t, nsfw.StatusUnavailable, status)
		assert.Equal(t, 1, cleaned, "partial previews are removed")
	})
	t.Run("PreviewFailureIsUnavailable", func(t *testing.T) {
		stubNSFW(t, []nsfw.Result{nsfw.NewResult(0.01, nsfw.DefaultThreshold)}, nil)
		nsfwUploadPreview = func(string) ([]string, func(), error) {
			return nil, nil, errors.New("preview failed")
		}
		assert.Equal(t, nsfw.StatusUnavailable, nsfwUploadStatus("camera.raw"))
	})
}

// TestNsfwUploadStatusUsesUploadDetector verifies upload screening uses its own detector path.
func TestNsfwUploadStatusUsesUploadDetector(t *testing.T) {
	stubNSFW(t, []nsfw.Result{nsfw.NewResult(0.9, 0.5)}, nil)
	vision.SetNSFWFunc(func(vision.Files, media.Src) ([]nsfw.Result, error) {
		return []nsfw.Result{nsfw.NewResult(0.1, 0.5)}, nil
	})
	t.Cleanup(func() { vision.SetNSFWFunc(nil) })

	assert.Equal(t, nsfw.StatusUnsafe, nsfwUploadStatus("upload.jpg"))
}

// TestUploadUserFilesAdmitsUnavailableScreening verifies undecided uploads remain staged and are
// reported in the audit log only.
func TestUploadUserFilesAdmitsUnavailableScreening(t *testing.T) {
	logged, audited := uploadUnavailableScreening(t)
	assert.NotContains(t, logged, "screening decision")
	assert.Contains(t, audited, "upload files › admitted without a screening decision")
}

// uploadUnavailableScreening uploads a file without a screening decision and returns the messages of
// the general and system logs, which share one, and of the audit log.
func uploadUnavailableScreening(t *testing.T) (logged, audited string) {
	t.Helper()

	logger, logHook := logtest.NewNullLogger()
	logger.SetLevel(logrus.TraceLevel)
	auditLogger, auditHook := logtest.NewNullLogger()
	auditLogger.SetLevel(logrus.TraceLevel)
	prevLog, prevAudit, prevSystem := log, event.AuditLog, event.SystemLog
	t.Cleanup(func() { log, event.AuditLog, event.SystemLog = prevLog, prevAudit, prevSystem })
	log = logger
	event.SystemLog = logger
	event.AuditLog = auditLogger

	app, router, conf := NewApiTest()
	options := *conf.Options()
	t.Cleanup(func() { *conf.Options() = options })
	conf.Options().StoragePath = t.TempDir()
	SetTestUploadAllow(t, "jpg")
	conf.Options().UploadNSFW = false
	UploadUserFiles(router)
	authToken := AuthenticateAdmin(t, app, router)
	stubNSFW(t, []nsfw.Result{nsfw.Unavailable("model is missing")}, nil)

	data, err := os.ReadFile(filepath.Clean("../../pkg/fs/testdata/directory/example.jpg"))
	require.NoError(t, err)
	body, contentType, err := buildMultipart(map[string][]byte{"example.jpg": data})
	require.NoError(t, err)

	const uploadToken = "nsfw-unavailable"
	req := httptest.NewRequest(http.MethodPost, "/api/v1/users/"+entity.Admin.UserUID+"/upload/"+uploadToken, body)
	req.Header.Set("Content-Type", contentType)
	header.SetAuthorization(req, authToken)
	out := httptest.NewRecorder()
	app.ServeHTTP(out, req)

	require.Equal(t, http.StatusOK, out.Code, out.Body.String())
	uploadBase := filepath.Join(conf.UserStoragePath(entity.Admin.UserUID), "upload")
	assert.NotEmpty(t, findUploadedFilesForToken(t, uploadBase, uploadToken))

	for _, entry := range logHook.AllEntries() {
		logged += entry.Message + "\n"
	}

	for _, entry := range auditHook.AllEntries() {
		audited += entry.Message + "\n"
	}

	return logged, audited
}

// TestRemoveScreenedUploads verifies rejected batches are removed before returning an error.
func TestRemoveScreenedUploads(t *testing.T) {
	first := filepath.Join(t.TempDir(), "first.jpg")
	second := filepath.Join(t.TempDir(), "second.jpg")
	require.NoError(t, os.WriteFile(first, []byte("first"), fs.ModeFile))
	require.NoError(t, os.WriteFile(second, []byte("second"), fs.ModeFile))

	removeScreenedUploads([]string{first, second})
	assert.NoFileExists(t, first)
	assert.NoFileExists(t, second)
}

// TestAggregateNSFWStatus verifies unsafe results outrank unavailable results in any order.
func TestAggregateNSFWStatus(t *testing.T) {
	t.Run("UnsafeThenUnavailable", func(t *testing.T) {
		result := aggregateNSFWStatus(nsfw.StatusUnsafe, nsfw.StatusUnavailable)
		assert.Equal(t, nsfw.StatusUnsafe, result)
	})
	t.Run("UnavailableThenUnsafe", func(t *testing.T) {
		result := aggregateNSFWStatus(nsfw.StatusUnavailable, nsfw.StatusUnsafe)
		assert.Equal(t, nsfw.StatusUnsafe, result)
	})
	t.Run("SafeThenUnavailable", func(t *testing.T) {
		result := aggregateNSFWStatus(nsfw.StatusSafe, nsfw.StatusUnavailable)
		assert.Equal(t, nsfw.StatusUnavailable, result)
	})
	t.Run("SafeThenSafe", func(t *testing.T) {
		result := aggregateNSFWStatus(nsfw.StatusSafe, nsfw.StatusSafe)
		assert.Equal(t, nsfw.StatusSafe, result)
	})
}

// TestRejectNSFWUpload verifies only an unsafe decision rejects the upload batch.
func TestRejectNSFWUpload(t *testing.T) {
	assert.True(t, rejectNSFWUpload(nsfw.StatusUnsafe))
	assert.False(t, rejectNSFWUpload(nsfw.StatusUnavailable))
	assert.False(t, rejectNSFWUpload(nsfw.StatusSafe))
}

// TestNsfwUploadStatusSystemLog verifies undecided screening is written to the system log only.
func TestNsfwUploadStatusSystemLog(t *testing.T) {
	t.Run("Undecided", func(t *testing.T) {
		stubNSFW(t, []nsfw.Result{nsfw.Unavailable("model is missing")}, nil)
		hook := captureLog(t)
		systemHook := captureSystemLog(t)

		assert.Equal(t, nsfw.StatusUnavailable, nsfwUploadStatus("/tmp/upload/undecided.jpg"))
		assert.Empty(t, hook.AllEntries())
		require.Len(t, systemHook.AllEntries(), 1)
		assert.Equal(t, "nsfw: upload › could not check undecided.jpg › model is missing", systemHook.LastEntry().Message)
	})
	t.Run("PreviewFailure", func(t *testing.T) {
		stubNSFW(t, []nsfw.Result{nsfw.NewResult(0.01, nsfw.DefaultThreshold)}, nil)
		nsfwUploadPreview = func(string) ([]string, func(), error) {
			return nil, nil, errors.New("preview failed")
		}
		hook := captureLog(t)
		systemHook := captureSystemLog(t)

		assert.Equal(t, nsfw.StatusUnavailable, nsfwUploadStatus("/tmp/upload/broken.heic"))
		assert.Empty(t, hook.AllEntries())
		require.Len(t, systemHook.AllEntries(), 1)
		assert.Equal(t, "nsfw: upload › could not check broken.heic › preview failed", systemHook.LastEntry().Message)
	})
}

// TestNsfwUploadStatusSystemLogPreviews verifies that a file with several undecided previews is logged once.
func TestNsfwUploadStatusSystemLogPreviews(t *testing.T) {
	for name, previewErr := range map[string]error{"Undecided": nil, "Partial": errors.New("preview timeout")} {
		t.Run(name, func(t *testing.T) {
			stubNSFW(t, []nsfw.Result{nsfw.Unavailable("model is missing")}, nil)
			nsfwUploadPreview = func(string) ([]string, func(), error) {
				return []string{"embedded-1.jpg", "rendition.jpg"}, func() {}, previewErr
			}
			hook := captureLog(t)
			systemHook := captureSystemLog(t)

			assert.Equal(t, nsfw.StatusUnavailable, nsfwUploadStatus("/tmp/upload/camera.dng"))
			assert.Empty(t, hook.AllEntries())
			require.Len(t, systemHook.AllEntries(), 1)
			assert.Contains(t, systemHook.LastEntry().Message, "could not check camera.dng")
		})
	}
	t.Run("PartialUnsafe", func(t *testing.T) {
		stubNSFW(t, []nsfw.Result{nsfw.NewResult(0.99, nsfw.DefaultThreshold)}, nil)
		nsfwUploadPreview = func(string) ([]string, func(), error) {
			return []string{"embedded-1.jpg"}, func() {}, errors.New("preview timeout")
		}
		systemHook := captureSystemLog(t)
		assert.Equal(t, nsfw.StatusUnsafe, nsfwUploadStatus("/tmp/upload/camera.dng"))
		assert.Empty(t, systemHook.AllEntries(), "an unsafe file is not reported as unchecked")
	})
}

// TestUploadNSFWModes verifies mode overrides skip dedicated screening without initializing it.
func TestUploadNSFWModes(t *testing.T) {
	for _, mode := range []string{"auto", "none", "labels"} {
		t.Run(mode, func(t *testing.T) {
			previous := vision.Config
			vision.Config = vision.NewConfig()
			t.Cleanup(func() { vision.Config = previous })
			conf := config.NewMinimalTestConfig(t.TempDir())
			conf.Options().NsfwModel = mode
			conf.Options().UploadNSFW = false
			conf.LoadVisionConfig()
			stubNSFW(t, nil, nil)
			calls := 0
			vision.SetNSFWUploadFunc(func(vision.Files, media.Src) ([]nsfw.Result, error) {
				calls++
				return []nsfw.Result{nsfw.NewResult(0.99, nsfw.DefaultThreshold)}, nil
			})
			result := nsfwUploadStatus("custom.jpg")
			if mode == "auto" {
				assert.Equal(t, nsfw.StatusUnsafe, result)
				assert.Equal(t, 1, calls)
			} else {
				assert.Equal(t, nsfw.StatusSafe, result)
				assert.Zero(t, calls)
			}
		})
	}
}

// TestUploadUserFilesScreensRawPreviews verifies that a RAW upload is developed with the sidecar uploaded
// with it and refused when one of the previews indexing may show is unsafe.
func TestUploadUserFilesScreensRawPreviews(t *testing.T) {
	app, router, conf := NewApiTest()
	if !conf.RawEnabled() || conf.DisableExifTool() {
		t.Skip("RAW conversion and ExifTool must be enabled")
	}

	options := *conf.Options()
	t.Cleanup(func() { *conf.Options() = options })
	conf.Options().StoragePath = t.TempDir()
	conf.Options().UploadAllow = ""
	conf.Options().UploadNSFW = false
	UploadUserFiles(router)
	authToken := AuthenticateAdmin(t, app, router)

	// Darktable is replaced by a program that records its arguments and writes a JPEG.
	argsLog := filepath.Join(t.TempDir(), "args.log")
	jpegName, err := filepath.Abs(filepath.Join("..", "photoprism", "testdata", "flash.jpg"))
	require.NoError(t, err)
	developer := filepath.Join(t.TempDir(), "darktable-cli")
	script := "#!/bin/sh\necho \"$@\" >> '" + argsLog + "'\nfor a; do case \"$a\" in *.jpg) cp '" + jpegName + "' \"$a\"; exit 0;; esac; done\nexit 1\n"
	require.NoError(t, os.WriteFile(developer, []byte(script), 0o700)) //nolint:gosec // test script
	conf.Options().DarktableBin, conf.Options().DisableDarktable = developer, false

	raw, err := os.ReadFile(filepath.Join(conf.SamplesPath(), "canon_eos_6d.dng"))
	require.NoError(t, err)
	const xmp = `<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description/></rdf:RDF></x:xmpmeta>`

	// send uploads the files in one request and returns the status and the base names of the screened previews.
	send := func(t *testing.T, token, unsafeName string, files map[string][]byte) (int, []string, string) {
		t.Helper()
		var screened []string
		stubNSFW(t, nil, nil)
		nsfwUploadPreview = uploadScreeningPreview
		vision.SetNSFWUploadFunc(func(images vision.Files, _ media.Src) ([]nsfw.Result, error) {
			results := make([]nsfw.Result, len(images))
			for i, image := range images {
				screened = append(screened, filepath.Base(image))
				results[i] = nsfw.NewResult(0.01, nsfw.DefaultThreshold)
				if unsafeName != "" && strings.HasPrefix(filepath.Base(image), unsafeName) {
					results[i] = nsfw.NewResult(0.99, nsfw.DefaultThreshold)
				}
			}
			return results, nil
		})
		require.NoError(t, os.WriteFile(argsLog, nil, 0o600))
		body, contentType, err := buildMultipart(files)
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/users/"+entity.Admin.UserUID+"/upload/"+token, body)
		req.Header.Set("Content-Type", contentType)
		header.SetAuthorization(req, authToken)
		out := httptest.NewRecorder()
		start := time.Now()
		app.ServeHTTP(out, req)
		t.Logf("raw upload screened in %s", time.Since(start))
		args, err := os.ReadFile(argsLog) //nolint:gosec // test log in a temporary directory
		require.NoError(t, err)
		return out.Code, screened, string(args)
	}
	upload := func(t *testing.T, token, unsafeName, xmpName string, applied bool) (int, []string) {
		t.Helper()
		code, screened, args := send(t, token, unsafeName, map[string][]byte{"camera.dng": raw, xmpName: []byte(xmp)})
		if applied {
			assert.Contains(t, args, xmpName, "the RAW file is developed with the sidecar indexing applies")
		} else {
			assert.NotContains(t, args, xmpName, "a sidecar the import does not group with the RAW file is not applied")
		}
		return code, screened
	}
	uploadBase := filepath.Join(conf.UserStoragePath(entity.Admin.UserUID), "upload")

	t.Run("Admitted", func(t *testing.T) {
		code, screened := upload(t, "rawpreviews1", "", "camera.xmp", true)
		assert.Equal(t, http.StatusOK, code)
		require.Len(t, screened, 3)
		assert.Contains(t, screened, "rendition.jpg")
		assert.Contains(t, screened, "rendition-default.jpg")
		assert.NotEmpty(t, findUploadedFilesForToken(t, uploadBase, "rawpreviews1"))
	})
	t.Run("DarktableSidecarName", func(t *testing.T) {
		code, _ := upload(t, "rawpreviews3", "", "camera.dng.xmp", true)
		assert.Equal(t, http.StatusOK, code)
	})
	t.Run("UnrelatedSidecarName", func(t *testing.T) {
		code, _ := upload(t, "rawpreviews4", "", "CAMERA.xmp", false)
		assert.Equal(t, http.StatusOK, code)
	})
	// The import can develop a RAW file of these groups without the sidecar, so both renders are classified.
	shapes := []struct {
		name        string
		files       []string
		withSidecar int
	}{
		{"SameExtension", []string{"camera.dng", "camera.DNG", "camera.xmp"}, 2},
		{"EditedVersion", []string{"IMG_1234.DNG", "IMG_E1234.DNG", "IMG_E1234.xmp"}, 1},
	}
	for _, shape := range shapes {
		payload := make(map[string][]byte, len(shape.files))
		for _, fileName := range shape.files {
			if strings.HasSuffix(fileName, ".xmp") {
				payload[fileName] = []byte(xmp)
			} else {
				payload[fileName] = raw
			}
		}
		token := strings.ToLower(shape.name)
		t.Run(shape.name+"Admitted", func(t *testing.T) {
			code, screened, args := send(t, "rawgroup1"+token, "", payload)
			assert.Equal(t, http.StatusOK, code)
			assert.Equal(t, shape.withSidecar, strings.Count(args, shape.files[2]))
			assert.Equal(t, 2, strings.Count(strings.Join(screened, " "), "rendition.jpg"))
			assert.Equal(t, shape.withSidecar, strings.Count(strings.Join(screened, " "), "rendition-default.jpg"))
		})
		t.Run(shape.name+"UnsafeDefaultRender", func(t *testing.T) {
			code, _, _ := send(t, "rawgroup2"+token, "rendition-default", payload)
			assert.Equal(t, http.StatusForbidden, code)
			assert.Empty(t, findUploadedFilesForToken(t, uploadBase, "rawgroup2"+token))
		})
	}
	// The import can pair either sidecar of this group with either RAW file, so each is developed with both.
	t.Run("TwoSidecars", func(t *testing.T) {
		payload := map[string][]byte{"camera.DNG": raw, "camera.dng": raw, "camera.xmp": []byte(xmp), "camera.dng.xmp": []byte(xmp)}
		code, screened, args := send(t, "rawsidecars1", "", payload)
		assert.Equal(t, http.StatusOK, code)
		assert.Equal(t, 2, strings.Count(args, "camera.xmp "))
		assert.Equal(t, 2, strings.Count(args, "camera.dng.xmp"))
		assert.Equal(t, 2, strings.Count(strings.Join(screened, " "), "rendition-2.jpg"))
		code, _, _ = send(t, "rawsidecars2", "rendition-2", payload)
		assert.Equal(t, http.StatusForbidden, code)
		assert.Empty(t, findUploadedFilesForToken(t, uploadBase, "rawsidecars2"))
	})
	t.Run("UnsafeEmbeddedPreview", func(t *testing.T) {
		code, screened := upload(t, "rawpreviews2", "embedded-", "camera.xmp", true)
		assert.Equal(t, http.StatusForbidden, code)
		require.NotEmpty(t, screened)
		assert.Regexp(t, `^embedded-\d\.jpg$`, screened[len(screened)-1])
		assert.Empty(t, findUploadedFilesForToken(t, uploadBase, "rawpreviews2"))
	})
}
