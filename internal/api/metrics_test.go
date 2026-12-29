package api

import (
	"net/http"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/audit"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/internal/service/cluster"
	reg "github.com/photoprism/photoprism/internal/service/cluster/registry"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestGetMetrics(t *testing.T) {
	t.Run("ExposeCountStatistics", func(t *testing.T) {
		app, router, _ := NewApiTest()

		GetMetrics(router)

		resp := PerformRequestWithStream(app, "GET", "/api/v1/metrics")

		if resp.Code != http.StatusOK {
			t.Fatal(resp.Body.String())
		}

		body := resp.Body.String()
		floatPattern := `[-+]?\d+(?:\.\d+)?(?:e[-+]?\d+)?`
		stats := []string{
			"all",
			"photos",
			"media",
			"animated",
			"live",
			"videos",
			"audio",
			"documents",
			"albums",
			"private_albums",
			"folders",
			"private_folders",
			"files",
			"hidden",
			"favorites",
			"private",
			"people",
			"labels",
			"label_max_photos",
		}

		for _, stat := range stats {
			assert.Regexp(t, regexp.MustCompile(`photoprism_statistics_media_count{stat="`+stat+`"} `+floatPattern), body)
		}
	})
	t.Run("ExposeBuildInformation", func(t *testing.T) {
		app, router, _ := NewApiTest()

		GetMetrics(router)

		resp := PerformRequestWithStream(app, "GET", "/api/v1/metrics")

		if resp.Code != http.StatusOK {
			t.Fatal(resp.Body.String())
		}

		body := resp.Body.String()

		assert.Regexp(t, regexp.MustCompile(`photoprism_build_info{edition=".+",goversion=".+",version=".+"} 1`), body)
	})
	t.Run("ExposeUsageMetrics", func(t *testing.T) {
		app, router, _ := NewApiTest()

		GetMetrics(router)

		resp := PerformRequestWithStream(app, "GET", "/api/v1/metrics")

		if resp.Code != http.StatusOK {
			t.Fatal(resp.Body.String())
		}

		body := resp.Body.String()
		floatPattern := `[-+]?\d+(?:\.\d+)?(?:e[-+]?\d+)?`

		assert.Regexp(t, regexp.MustCompile(`photoprism_usage_files_bytes{state="used"} `+floatPattern), body)
		assert.Regexp(t, regexp.MustCompile(`photoprism_usage_files_bytes{state="free"} `+floatPattern), body)
		assert.Regexp(t, regexp.MustCompile(`photoprism_usage_files_bytes{state="total"} `+floatPattern), body)
		assert.Regexp(t, regexp.MustCompile(`photoprism_usage_files_ratio{state="used"} `+floatPattern), body)
		assert.Regexp(t, regexp.MustCompile(`photoprism_usage_files_ratio{state="free"} `+floatPattern), body)
		assert.Regexp(t, regexp.MustCompile(`photoprism_usage_accounts_active{state="users"} `+floatPattern), body)
		assert.Regexp(t, regexp.MustCompile(`photoprism_usage_accounts_active{state="guests"} `+floatPattern), body)
		assert.Regexp(t, regexp.MustCompile(`photoprism_usage_accounts_ratio{state="used"} `+floatPattern), body)
		assert.Regexp(t, regexp.MustCompile(`photoprism_usage_accounts_ratio{state="free"} `+floatPattern), body)

		t.Run("RatiosSumToOne", func(t *testing.T) {
			parseValue := func(pattern string) float64 {
				m := regexp.MustCompile(pattern).FindStringSubmatch(body)
				if len(m) != 2 {
					t.Fatalf("metric not found: %s", pattern)
				}
				v, err := strconv.ParseFloat(m[1], 64)
				if err != nil {
					t.Fatalf("parse metric: %v", err)
				}
				return v
			}

			filesUsed := parseValue(`photoprism_usage_files_ratio{state="used"} (` + floatPattern + `)`)
			filesFree := parseValue(`photoprism_usage_files_ratio{state="free"} (` + floatPattern + `)`)
			assert.InEpsilon(t, 1.0, filesUsed+filesFree, 0.01)

			accountsUsed := parseValue(`photoprism_usage_accounts_ratio{state="used"} (` + floatPattern + `)`)
			accountsFree := parseValue(`photoprism_usage_accounts_ratio{state="free"} (` + floatPattern + `)`)
			assert.InEpsilon(t, 1.0, accountsUsed+accountsFree, 0.01)
		})
	})
	t.Run("ExposeClusterMetricsForPortal", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)

		GetMetrics(router)

		regy, err := reg.NewClientRegistryWithConfig(conf)
		assert.NoError(t, err)

		nodeDefs := []struct {
			name string
			role string
		}{
			{"metrics-app-1", string(cluster.RoleInstance)},
			{"metrics-service-1", string(cluster.RoleService)},
		}

		var cleanupIDs []string
		for _, def := range nodeDefs {
			n := &reg.Node{Node: cluster.Node{Name: def.name, Role: def.role, UUID: rnd.UUIDv7()}}
			assert.NoError(t, regy.Put(n))
			cleanupIDs = append(cleanupIDs, n.UUID)
		}

		t.Cleanup(func() {
			for _, uuid := range cleanupIDs {
				_ = regy.Delete(uuid)
			}
		})

		resp := PerformRequestWithStream(app, "GET", "/api/v1/metrics")

		if resp.Code != http.StatusOK {
			t.Fatal(resp.Body.String())
		}

		body := resp.Body.String()
		floatPattern := `[-+]?\d+(?:\.\d+)?(?:e[-+]?\d+)?`
		assert.Regexp(t, regexp.MustCompile(`photoprism_cluster_nodes{role="total"} `+floatPattern), body)
		assert.Regexp(t, regexp.MustCompile(`photoprism_cluster_nodes{role="instance"} `+floatPattern), body)
		assert.Regexp(t, regexp.MustCompile(`photoprism_cluster_nodes{role="service"} `+floatPattern), body)
		infoPattern := `photoprism_cluster_info\{(?:cidr="[^"]*",[^}]*uuid="[^"]*"|uuid="[^"]*",[^}]*cidr="[^"]*")\} 1`
		assert.Regexp(t, regexp.MustCompile(infoPattern), body)
	})
	t.Run("HasPrometheusExpositionFormatAsContentType", func(t *testing.T) {
		app, router, _ := NewApiTest()

		GetMetrics(router)

		resp := PerformRequestWithStream(app, "GET", "/api/v1/metrics")
		if resp.Code != http.StatusOK {
			t.Fatal(resp.Body.String())
		}
		assert.Equal(t, header.ContentTypePrometheus, resp.Result().Header.Get("Content-Type"))
	})
}

// TestGetMetrics_Audit checks the metrics about the status of audit events.
func TestGetMetrics_Audit(t *testing.T) {
	app, router, _ := NewApiTest()

	GetMetrics(router)

	// metrics returns the audit metrics by name.
	metrics := func(t *testing.T) map[string]float64 {
		t.Helper()

		resp := PerformRequestWithStream(app, "GET", "/api/v1/metrics")
		require.Equal(t, http.StatusOK, resp.Code)

		result := make(map[string]float64)

		for _, m := range regexp.MustCompile(`(?m)^photoprism_audit_(\w+) (\S+)$`).FindAllStringSubmatch(resp.Body.String(), -1) {
			value, err := strconv.ParseFloat(m[2], 64)
			require.NoError(t, err)
			result[m[1]] = value
		}

		if len(result) == 0 {
			assert.NotContains(t, resp.Body.String(), "photoprism_audit")
		} else {
			assert.Contains(t, resp.Body.String(), "# TYPE photoprism_audit_failures_total counter")
			assert.Contains(t, resp.Body.String(), "# TYPE photoprism_audit_recording gauge")
		}

		return result
	}

	t.Run("Off", func(t *testing.T) {
		require.False(t, audit.Enabled())
		assert.Empty(t, metrics(t))
	})
	t.Run("OtherRecorder", func(t *testing.T) {
		activity.SetRecorder(func(activity.Event) {})
		t.Cleanup(func() { activity.SetRecorder(nil) })
		assert.Empty(t, metrics(t))
	})
	t.Run("BeforeCheck", func(t *testing.T) {
		activitytest.Start(t)
		assert.Equal(t, map[string]float64{"recording": 1, "queue_length": 0, "failures_total": 0}, metrics(t))
		activity.Record(activity.Entry{Channel: activity.ChannelDelete, Action: activity.ActionDelete})
		assert.Contains(t, metrics(t), "last_write_timestamp_seconds")
		assert.NotContains(t, metrics(t), "last_check_timestamp_seconds")
	})
	t.Run("Checked", func(t *testing.T) {
		activitytest.Start(t)
		activity.Record(activity.Entry{Channel: activity.ChannelDelete, Action: activity.ActionDelete})
		_, err := audit.Check(t.Context())
		require.NoError(t, err)

		m := metrics(t)
		now := float64(time.Now().Unix())

		assert.InDelta(t, now, m["last_write_timestamp_seconds"], 30)
		assert.InDelta(t, now, m["last_check_timestamp_seconds"], 30)
		delete(m, "last_write_timestamp_seconds")
		delete(m, "last_check_timestamp_seconds")
		assert.Equal(t, map[string]float64{"recording": 1, "integrity": 1, "breaks": 0, "queue_length": 0, "failures_total": 0}, m)
	})
	t.Run("Break", func(t *testing.T) {
		// A break does not change the recording status.
		activitytest.Start(t)
		activity.Record(activity.Entry{Channel: activity.ChannelDelete, Action: activity.ActionDelete})
		require.NoError(t, entity.UnscopedDb().Model(&entity.AuditEvent{}).Where("id = 1").UpdateColumn("path", "changed").Error)
		_, err := audit.Check(t.Context())
		require.NoError(t, err)

		m := metrics(t)

		assert.Equal(t, []float64{1, 0, 1}, []float64{m["recording"], m["integrity"], m["breaks"]})
	})
	t.Run("Failing", func(t *testing.T) {
		// Without the signing key, nothing can be written.
		activitytest.Start(t)
		audit.Configure(audit.Options{KeysPath: t.TempDir()})
		assert.Zero(t, metrics(t)["recording"], "this is noticed before an action is recorded")
		activity.Record(activity.Entry{Channel: activity.ChannelDelete, Action: activity.ActionDelete})

		m := metrics(t)

		assert.InDelta(t, float64(time.Now().Unix()), m["last_failure_timestamp_seconds"], 30)
		assert.Equal(t, []float64{0, 1}, []float64{m["recording"], m["failures_total"]})
		assert.NotContains(t, m, "integrity")
	})
}

func TestBoolValue(t *testing.T) {
	assert.EqualValues(t, 1, boolValue(true))
	assert.EqualValues(t, 0, boolValue(false))
}
