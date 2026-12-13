package face

import (
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	onnxruntime "github.com/yalue/onnxruntime_go"

	"github.com/photoprism/photoprism/internal/ai/onnx"
	"github.com/photoprism/photoprism/pkg/fs"
)

func TestDeriveONNXLayout(t *testing.T) {
	outputs := make([]onnxruntime.InputOutputInfo, 9)
	outputs[0] = onnxruntime.InputOutputInfo{Dimensions: onnxruntime.Shape{1, 3, 3}}

	fmc, anchors, useKps, batched, err := deriveONNXLayout(outputs)
	require.NoError(t, err)
	require.Equal(t, 3, fmc)
	require.Equal(t, 2, anchors)
	require.True(t, useKps)
	require.True(t, batched)

	_, _, _, _, err = deriveONNXLayout(make([]onnxruntime.InputOutputInfo, 1))
	require.Error(t, err)
}

func TestStridesForFeatureMaps(t *testing.T) {
	require.Equal(t, []int{8, 16, 32, 64, 128}, stridesForFeatureMaps(5))
	require.Equal(t, []int{8, 16, 32}, stridesForFeatureMaps(3))
}

func TestONNXEngineAnchorCentersCaches(t *testing.T) {
	engine := &onnxEngine{centerCache: make(map[anchorCacheKey][]float32)}
	centers1 := engine.anchorCenters(2, 2, 8, 2)
	require.Len(t, centers1, 16)
	centers2 := engine.anchorCenters(2, 2, 8, 2)
	// The cache should return the same backing array.
	require.Equal(t, &centers1[0], &centers2[0])
}

func TestDetectorModel(t *testing.T) {
	t.Run("Fields", func(t *testing.T) {
		// Preprocessing cannot be read from a graph, so every registered detector has to
		// carry it: an entry that left it unset would run under another detector's channel
		// order and quietly detect worse.
		for _, d := range Detectors {
			require.NotNil(t, d.ONNX, d.Name)
			require.NotNil(t, d.ONNX.Input, d.Name)
			assert.NotEmpty(t, d.ONNX.File, d.Name)
			assert.Positive(t, d.ONNX.Input.Width, d.Name)
			assert.Positive(t, d.ONNX.Input.Height, d.Name)
			assert.True(t, d.ONNX.Input.ColorOrder.Valid(), d.Name)
			assert.NotEmpty(t, d.ONNX.License, d.Name)
		}
	})
	t.Run("InstalledArtifactsMatch", func(t *testing.T) {
		// Every detector that happens to be installed, rather than only the one that ships:
		// a stale opt-in download decodes as the registered artifact and is not detectable
		// from its detections.
		for _, d := range Detectors {
			path := d.Path(assetsModelsPath)

			if _, err := os.Stat(path); err != nil {
				continue
			}

			assert.NoError(t, d.ONNX.VerifyChecksum(path), d.Name)
		}
	})
}

func TestONNXEngineBuildBlob(t *testing.T) {
	input := FindDetector(DetectorSCRFD).ONNX.Input

	engine := &onnxEngine{
		inputWidth:  4,
		inputHeight: 4,
		colorOrder:  input.ColorOrder,
		mean:        input.Normalization.Mean,
		scales:      input.Normalization.Scales(),
	}
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})

	blob, scale, err := engine.buildBlob(img)
	require.NoError(t, err)
	require.Len(t, blob, 4*4*3)
	// Stated as literals rather than as the registered mean and standard deviation, so
	// that changing the registry changes what this test measures rather than what it
	// compares against.
	require.InDelta(t, (255-127.5)/128.0, blob[0], 1e-3)
	require.InDelta(t, (0-127.5)/128.0, blob[16], 1e-3)
	require.Equal(t, float32(4), scale)
}

// TestONNXEngineBuildBlobBGR verifies detector normalization follows tensor channel order.
func TestONNXEngineBuildBlobBGR(t *testing.T) {
	engine := &onnxEngine{
		inputWidth:  1,
		inputHeight: 1,
		colorOrder:  onnx.BGR,
		mean:        [onnx.Channels]float32{1, 2, 3},
		scales:      [onnx.Channels]float32{1, 0.5, 0.25},
	}
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.RGBA{R: 10, G: 20, B: 30, A: 255})

	blob, scale, err := engine.buildBlob(img)
	require.NoError(t, err)
	assert.Equal(t, []float32{29, 9, 1.75}, blob)
	assert.Equal(t, float32(1), scale)
}

func TestONNXEngineDetectLandmarks(t *testing.T) {
	prev := UseEngine(nil)
	t.Cleanup(func() {
		if current := UseEngine(prev); current != nil {
			_ = current.Close()
		}
	})

	err := ConfigureEngine(EngineSettings{
		Name: EngineONNX,
		ONNX: ONNXOptions{ModelPath: detectorModelPath, Threads: 1},
	})
	if err != nil {
		t.Skipf("faces: skipping detector-dependent test: %s", err)
	}

	fileName := filepath.Join("testdata", "1.jpg")
	faces, err := Detect(fileName, 20)
	require.NoError(t, err)
	require.NotEmpty(t, faces)

	f := &faces[0]

	t.Run("EyesAndLandmarks", func(t *testing.T) {
		require.Len(t, f.Eyes, 2)
		require.Len(t, f.Landmarks, NumLandmarks-2)
		assert.Equal(t, "eye_l", f.Eyes[0].Name)
		assert.Equal(t, "nose", f.Landmarks[0].Name)
	})
	t.Run("WithinImage", func(t *testing.T) {
		for _, areas := range []Areas{f.Eyes, f.Landmarks} {
			for _, a := range areas {
				assert.GreaterOrEqual(t, a.Col, 0)
				assert.GreaterOrEqual(t, a.Row, 0)
				assert.Less(t, a.Col, f.Cols)
				assert.Less(t, a.Row, f.Rows)
			}
		}
	})
	t.Run("EyesAboveMouth", func(t *testing.T) {
		// A frontal portrait must place both eyes above both mouth corners.
		assert.Less(t, f.Eyes[0].Row, f.Landmarks[1].Row)
		assert.Less(t, f.Eyes[1].Row, f.Landmarks[2].Row)
	})
	t.Run("LeftEyeLeftOfRightEye", func(t *testing.T) {
		assert.Less(t, f.Eyes[0].Col, f.Eyes[1].Col)
	})
	t.Run("AlignedCrop", func(t *testing.T) {
		img, _, imgErr := fs.DecodeImageFile(fileName)
		require.NoError(t, imgErr)

		out, cropErr := AlignedCrop(img, f, ArcFaceTemplateSize, ArcFaceTemplateSize)
		require.NoError(t, cropErr)
		assert.Equal(t, ArcFaceTemplateSize, out.Bounds().Dx())
		assert.Equal(t, ArcFaceTemplateSize, out.Bounds().Dy())
	})
}

// detectorRecallScore is the cutoff the pinned table below was measured at, which is the knee
// YuNet's own calibration found. The shipped default is deliberately lower - a migration keeps a
// curated marker only if the detector finds its face again - so the pin names the cutoff rather
// than following Detector.MinScore, or a threshold change would silently rewrite the measurement.
const detectorRecallScore = 65

// TestDetectorRecall pins how many faces the detector finds per test image at the calibrated
// cutoff, so a preprocessing change cannot pass unnoticed: a wrong channel order still returns
// plausible detections, and nothing else here would fail. Images pinned to zero are negatives,
// so the table guards against new false positives - 19.jpg holds flowers - as well as lost recall.
func TestDetectorRecall(t *testing.T) {
	pinned := []struct {
		fileName string
		faces    int
	}{
		{"1.jpg", 2},
		{"2.jpg", 1},
		{"3.jpg", 1},
		{"4.jpg", 1},
		{"5.jpg", 1},
		{"6.jpg", 1},
		{"7.jpg", 0},
		{"8.jpg", 0},
		{"9.jpg", 0},
		{"10.jpg", 0},
		{"11.jpg", 0},
		{"12.jpg", 1},
		{"13.jpg", 0},
		{"14.jpg", 0},
		{"15.jpg", 0},
		{"16.jpg", 2},
		{"17.jpg", 2},
		{"18.jpg", 2},
		{"19.jpg", 0},
	}

	prev := UseEngine(nil)
	t.Cleanup(func() {
		if current := UseEngine(prev); current != nil {
			_ = current.Close()
		}
	})

	if err := ConfigureEngine(EngineSettings{
		Name: EngineONNX,
		ONNX: ONNXOptions{ModelPath: detectorModelPath, Threads: 1, ScoreThreshold: float32(detectorRecallScore) / 100},
	}); err != nil {
		if _, statErr := os.Stat(detectorModelPath); statErr != nil {
			t.Skipf("faces: skipping detector-dependent test, %s is not available", filepath.Base(detectorModelPath))
		}

		t.Fatalf("faces: failed to initialize detector: %s", err)
	}

	for _, c := range pinned {
		t.Run(c.fileName, func(t *testing.T) {
			faces, err := Detect(filepath.Join("testdata", c.fileName), 20)
			require.NoError(t, err)
			assert.Len(t, faces, c.faces)
		})
	}
}

// TestDetectorRecallAtDefaultScore checks that the shipped cutoff, which is below the calibrated
// one, costs no recall on the images the table above pins a face in. It deliberately asserts a
// lower bound rather than a count: admitting weaker detections is what the lower cutoff is for,
// and pinning how many would turn every threshold decision into a test edit.
func TestDetectorRecallAtDefaultScore(t *testing.T) {
	positives := []string{"1.jpg", "2.jpg", "3.jpg", "4.jpg", "5.jpg", "6.jpg", "12.jpg", "16.jpg", "17.jpg", "18.jpg"}

	prev := UseEngine(nil)
	t.Cleanup(func() {
		if current := UseEngine(prev); current != nil {
			_ = current.Close()
		}
	})

	if err := ConfigureEngine(EngineSettings{
		Name: EngineONNX,
		ONNX: ONNXOptions{ModelPath: detectorModelPath, Threads: 1},
	}); err != nil {
		if _, statErr := os.Stat(detectorModelPath); statErr != nil {
			t.Skipf("faces: skipping detector-dependent test, %s is not available", filepath.Base(detectorModelPath))
		}

		t.Fatalf("faces: failed to initialize detector: %s", err)
	}

	for _, fileName := range positives {
		t.Run(fileName, func(t *testing.T) {
			faces, err := Detect(filepath.Join("testdata", fileName), 20)
			require.NoError(t, err)
			assert.NotEmpty(t, faces)
		})
	}
}

func TestONNXEngineDetect(t *testing.T) {
	t.Run("MalformedTiffIfdOffset", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "evil.tiff")
		require.NoError(t, os.WriteFile(fileName, []byte{0x49, 0x49, 0x2a, 0x00, 0xff, 0xff, 0xff, 0xff}, fs.ModeFile))

		faces, err := (&onnxEngine{}).Detect(fileName, 20)

		assert.Empty(t, faces)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid TIFF: IFD offset")
	})
	t.Run("ClosedSession", func(t *testing.T) {
		// Reconfiguring the detector closes the session while workers may still hold it,
		// so a detection that arrives afterwards has to report it rather than use it.
		fileName, err := filepath.Abs("testdata/1.jpg")
		require.NoError(t, err)

		// The input tensor is created before the session check, which needs the runtime.
		if err = onnx.EnsureRuntime(""); err != nil {
			t.Skipf("faces: skipping, %s", err)
		}

		engine := &onnxEngine{inputWidth: 640, inputHeight: 640}
		require.NoError(t, engine.Close())

		faces, err := engine.Detect(fileName, 20)

		assert.Empty(t, faces)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "closed while detecting")
	})
}

func TestONNXEngineClose(t *testing.T) {
	t.Run("Idempotent", func(t *testing.T) {
		engine := &onnxEngine{}
		require.NoError(t, engine.Close())
		require.NoError(t, engine.Close())
	})
}

func TestDetectorInputSize(t *testing.T) {
	detector := DefaultDetector()
	defaultWidth, defaultHeight := detector.ONNX.InputSize()

	t.Run("DeclaredGeometry", func(t *testing.T) {
		w, h, err := detectorInputSize(detector, defaultWidth, defaultHeight)
		require.NoError(t, err)
		assert.Equal(t, defaultWidth, w)
		assert.Equal(t, defaultHeight, h)
	})
	t.Run("DynamicAxes", func(t *testing.T) {
		// A dynamic axis reports zero, so the registered size stands in for it.
		w, h, err := detectorInputSize(detector, 0, 0)
		require.NoError(t, err)
		assert.Equal(t, defaultWidth, w)
		assert.Equal(t, defaultHeight, h)
	})
	t.Run("DynamicWidthOnly", func(t *testing.T) {
		w, h, err := detectorInputSize(detector, 0, 480)
		require.NoError(t, err)
		assert.Equal(t, defaultWidth, w)
		assert.Equal(t, 480, h)
	})
	t.Run("AtLimit", func(t *testing.T) {
		w, h, err := detectorInputSize(detector, maxDetectorInputSize, maxDetectorInputSize)
		require.NoError(t, err)
		assert.Equal(t, maxDetectorInputSize, w)
		assert.Equal(t, maxDetectorInputSize, h)
	})
	t.Run("WidthTooLarge", func(t *testing.T) {
		// The blob is sized from these values, so an axis this wide is not an export that
		// can be run.
		_, _, err := detectorInputSize(detector, maxDetectorInputSize+1, defaultHeight)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "exceeds")
	})
	t.Run("HeightTooLarge", func(t *testing.T) {
		_, _, err := detectorInputSize(detector, defaultWidth, 65536)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "exceeds")
	})
}

// newTestONNXEngine loads the default detector, or skips the test when it is not installed.
func newTestONNXEngine(t *testing.T, threads int) *onnxEngine {
	t.Helper()

	engine, err := NewONNXEngine(ONNXOptions{ModelPath: detectorModelPath, Threads: threads})
	if err != nil {
		t.Skipf("faces: skipping detector-dependent test: %s", err)
	}

	t.Cleanup(func() { _ = engine.Close() })

	return engine.(*onnxEngine)
}

func TestONNXEngineDetectConcurrent(t *testing.T) {
	t.Run("SameResults", func(t *testing.T) {
		engine := newTestONNXEngine(t, 2)
		fileNames, err := filepath.Glob(filepath.Join("testdata", "*.jpg"))
		require.NoError(t, err)
		require.NotEmpty(t, fileNames)

		expected := make(map[string]Faces, len(fileNames))
		for _, fileName := range fileNames {
			faces, detectErr := engine.Detect(fileName, 20)
			require.NoError(t, detectErr, fileName)
			expected[fileName] = faces
		}

		var wg sync.WaitGroup
		results := make(chan error, len(fileNames)*2)
		for pass := 0; pass < 2; pass++ {
			for _, fileName := range fileNames {
				wg.Add(1)
				go func(fileName string) {
					defer wg.Done()
					faces, detectErr := engine.Detect(fileName, 20)
					switch {
					case detectErr != nil:
						results <- fmt.Errorf("%s: %w", fileName, detectErr)
					case !reflect.DeepEqual(expected[fileName], faces):
						results <- fmt.Errorf("%s: concurrent result differs", fileName)
					}
				}(fileName)
			}
		}
		wg.Wait()
		close(results)

		for detectErr := range results {
			assert.NoError(t, detectErr)
		}
	})
	t.Run("SharedLock", func(t *testing.T) {
		// A detection does not wait for another one, so it completes while a reader holds the lock.
		engine := newTestONNXEngine(t, 1)
		fileName := filepath.Join("testdata", "1.jpg")

		engine.sessionMu.RLock()
		done := make(chan error, 1)
		go func() {
			_, detectErr := engine.Detect(fileName, 20)
			done <- detectErr
		}()

		select {
		case detectErr := <-done:
			engine.sessionMu.RUnlock()
			assert.NoError(t, detectErr)
		case <-time.After(30 * time.Second):
			engine.sessionMu.RUnlock()
			<-done
			t.Fatal("detection waited for another reader")
		}
	})
	t.Run("GPURunsLimited", func(t *testing.T) {
		// A run on a GPU waits while the test holds every run slot of the session.
		engine := newTestONNXEngine(t, 1)
		fileName := filepath.Join("testdata", "1.jpg")
		require.Equal(t, onnx.ProviderCPU, engine.provider)
		// A run on the CPU, timed first, sets how long a run that does not wait would take.
		started := time.Now()
		require.NoError(t, func() error { _, detectErr := engine.Detect(fileName, 20); return detectErr }())
		grace := max(200*time.Millisecond, 5*time.Since(started))

		engine.provider = onnx.ProviderCUDA

		release := holdGPURuns(&engine.runLimit)
		done := make(chan error, 1)
		go func() { done <- func() error { _, detectErr := engine.Detect(fileName, 20); return detectErr }() }()

		select {
		case runErr := <-done:
			release()
			t.Fatalf("run did not wait for a free run slot: %v", runErr)
		case <-time.After(grace):
		}

		release()

		select {
		case runErr := <-done:
			assert.NoError(t, runErr)
		case <-time.After(30 * time.Second):
			t.Fatal("run did not start once the run slots were released")
		}

		// The run gave its slot back, so every slot can be taken again.
		reacquired := make(chan struct{})
		go func() {
			holdGPURuns(&engine.runLimit)()
			close(reacquired)
		}()

		select {
		case <-reacquired:
		case <-time.After(10 * time.Second):
			t.Fatal("run did not release its slot")
		}
	})
	t.Run("CPURunsUnlimited", func(t *testing.T) {
		// A run on the CPU does not wait for the GPU run slots.
		engine := newTestONNXEngine(t, 1)
		fileName := filepath.Join("testdata", "1.jpg")
		require.Equal(t, onnx.ProviderCPU, engine.provider)
		release := holdGPURuns(&engine.runLimit)
		done := make(chan error, 1)
		go func() { done <- func() error { _, detectErr := engine.Detect(fileName, 20); return detectErr }() }()

		select {
		case runErr := <-done:
			release()
			assert.NoError(t, runErr)
		case <-time.After(30 * time.Second):
			release()
			<-done
			t.Fatal("cpu run waited for the gpu run slots")
		}
	})
	t.Run("CloseWaitsForRuns", func(t *testing.T) {
		// A run in progress holds the read lock, so Close must not destroy the session before it ends.
		engine := newTestONNXEngine(t, 1)

		engine.sessionMu.RLock()
		closed := make(chan error, 1)
		go func() { closed <- engine.Close() }()

		// TryRLock fails only once a writer waits, so this proves Close is blocked behind the held run.
		deadline := time.Now().Add(10 * time.Second)
		for engine.sessionMu.TryRLock() {
			engine.sessionMu.RUnlock()
			if time.Now().After(deadline) {
				engine.sessionMu.RUnlock()
				<-closed
				t.Fatal("close did not wait for the run in progress")
			}
			runtime.Gosched()
		}

		engine.sessionMu.RUnlock()
		require.NoError(t, <-closed)

		_, err := engine.Detect(filepath.Join("testdata", "1.jpg"), 20)
		assert.ErrorContains(t, err, "closed while detecting")
	})
	t.Run("CloseWhileDetecting", func(t *testing.T) {
		engine := newTestONNXEngine(t, 1)
		fileName := filepath.Join("testdata", "1.jpg")

		var wg sync.WaitGroup
		started := make(chan struct{}, 4)
		errs := make(chan error, 64)
		for i := 0; i < 4; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for j := 0; j < 8; j++ {
					_, detectErr := engine.Detect(fileName, 20)
					if j == 0 {
						started <- struct{}{}
					}
					if detectErr != nil {
						errs <- detectErr
						return
					}
				}
			}()
		}

		for i := 0; i < 4; i++ {
			<-started
		}

		require.NoError(t, engine.Close())
		wg.Wait()
		close(errs)

		for detectErr := range errs {
			assert.ErrorContains(t, detectErr, "closed while detecting")
		}

		_, err := engine.Detect(fileName, 20)
		assert.ErrorContains(t, err, "closed while detecting")
	})
}
