package api

import (
	"io"
	"runtime"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promauto"
	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/auth/audit"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	reg "github.com/photoprism/photoprism/internal/service/cluster/registry"
	"github.com/photoprism/photoprism/pkg/http/header"
)

const (
	metricsNamespace           = "photoprism"
	metricsUsageSubsystem      = "usage"
	metricsStatisticsSubsystem = "statistics"
	metricsClusterSubsystem    = "cluster"
	metricsAuditSubsystem      = "audit"

	metricsLabelState   = "state"
	metricsLabelStat    = "stat"
	metricsLabelRole    = "role"
	metricsLabelUUID    = "uuid"
	metricsLabelCIDR    = "cidr"
	metricsLabelEdition = "edition"
	metricsLabelGoVer   = "goversion"
	metricsLabelVersion = "version"

	metricFilesBytes     = "files_bytes"
	metricFilesRatio     = "files_ratio"
	metricAccountsRatio  = "accounts_ratio"
	metricAccountsActive = "accounts_active"
	metricMediaCount     = "media_count"
	metricBuildInfo      = "build_info"
	metricClusterNodes   = "nodes"
	metricClusterInfo    = "info"

	metricAuditRecording   = "recording"
	metricAuditIntegrity   = "integrity"
	metricAuditBreaks      = "breaks"
	metricAuditLastCheck   = "last_check_timestamp_seconds"
	metricAuditFailures    = "failures_total"
	metricAuditLastWrite   = "last_write_timestamp_seconds"
	metricAuditLastFailure = "last_failure_timestamp_seconds"
	metricAuditQueueLength = "queue_length"

	metricsAccountsHelp      = "active user and guest accounts on this PhotoPrism instance"
	metricsFilesBytesHelp    = "filesystem usage in bytes for files indexed by this PhotoPrism instance"
	metricsFilesRatioHelp    = "filesystem usage for files indexed by this PhotoPrism instance"
	metricsAccountsRatioHelp = "account quota usage for this PhotoPrism instance"
	metricsMediaCountHelp    = "media statistics for this PhotoPrism instance"
	metricsBuildInfoHelp     = "information about the photoprism instance"
	metricsClusterNodesHelp  = "registered cluster nodes grouped by role"
	metricsClusterInfoHelp   = "cluster metadata for this PhotoPrism portal"

	metricsAuditRecordingHelp   = "whether audit events are recorded (1) or recording fails (0)"
	metricsAuditIntegrityHelp   = "whether no break (1) or a break (0) was found in the audit events"
	metricsAuditBreaksHelp      = "breaks in the audit events that were found or are recorded"
	metricsAuditLastCheckHelp   = "time of the last completed check of the audit events"
	metricsAuditFailuresHelp    = "audit events lost since the start of the server"
	metricsAuditLastWriteHelp   = "time when audit events were last written"
	metricsAuditLastFailureHelp = "time when audit events could last not be written"
	metricsAuditQueueLengthHelp = "audit events waiting to be written"
)

// GetMetrics provides a Prometheus-compatible metrics endpoint for monitoring the instance, including usage details, portal cluster metrics, and the status of audit events.
//
//	@Summary	a prometheus-compatible metrics endpoint for monitoring this instance
//	@Id			GetMetrics
//	@Tags		Metrics
//	@Produce	plain
//	@Success	200		{object}	[]dto.MetricFamily
//	@Failure	401,403	{object}	i18n.Response
//	@Router		/api/v1/metrics [get]
func GetMetrics(router *gin.RouterGroup) {
	router.GET("/metrics", func(c *gin.Context) {
		s := AuthAccess(c, acl.ResourceMetrics, acl.ActionView, acl.Permissions{acl.AccessAll})

		// Abort if permission is not granted.
		if s.Abort(c) {
			return
		}

		conf := get.Config()
		counts := conf.ClientUser(false).Count
		usage := conf.Usage()

		c.Header(header.ContentType, header.ContentTypePrometheus)

		c.Stream(func(w io.Writer) bool {
			registry := prometheus.NewRegistry()
			registry.MustRegister(collectors.NewGoCollector())

			factory := promauto.With(registry)

			registerCountMetrics(factory, counts)
			registerBuildInfoMetric(factory, conf.ClientPublic())
			registerUsageMetrics(factory, usage)
			registerClusterMetrics(factory, conf)
			registerAuditMetrics(factory)

			var metrics []*dto.MetricFamily
			var err error

			metrics, err = registry.Gather()

			if err != nil {
				systemErr("metrics", err)
				return false
			}

			for _, metric := range metrics {
				if _, err = expfmt.MetricFamilyToText(w, metric); err != nil {
					systemErr("metrics", err)
					return false
				}
			}

			return false
		})
	})
}

// registerCountMetrics registers media count metrics exposed via /api/v1/metrics.
func registerCountMetrics(factory promauto.Factory, counts config.ClientCounts) {
	metric := factory.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: metricsNamespace,
			Subsystem: metricsStatisticsSubsystem,
			Name:      metricMediaCount,
			Help:      metricsMediaCountHelp,
		}, []string{metricsLabelStat},
	)

	stats := []struct {
		label string
		value int
	}{
		{"all", counts.All},
		{"photos", counts.Photos},
		{"media", counts.Media},
		{"animated", counts.Animated},
		{"live", counts.Live},
		{"audio", counts.Audio},
		{"videos", counts.Videos},
		{"documents", counts.Documents},
		{"cameras", counts.Cameras},
		{"lenses", counts.Lenses},
		{"countries", counts.Countries},
		{"hidden", counts.Hidden},
		{"archived", counts.Archived},
		{"favorites", counts.Favorites},
		{"review", counts.Review},
		{"stories", counts.Stories},
		{"private", counts.Private},
		{"albums", counts.Albums},
		{"private_albums", counts.PrivateAlbums},
		{"moments", counts.Moments},
		{"private_moments", counts.PrivateMoments},
		{"months", counts.Months},
		{"private_months", counts.PrivateMonths},
		{"states", counts.States},
		{"private_states", counts.PrivateStates},
		{"folders", counts.Folders},
		{"private_folders", counts.PrivateFolders},
		{"files", counts.Files},
		{"people", counts.People},
		{"places", counts.Places},
		{"labels", counts.Labels},
		{"label_max_photos", counts.LabelMaxPhotos},
	}

	for _, stat := range stats {
		metric.With(prometheus.Labels{metricsLabelStat: stat.label}).Set(float64(stat.value))
	}
}

// registerBuildInfoMetric registers a metric that provides build information.
func registerBuildInfoMetric(factory promauto.Factory, conf *config.ClientConfig) {
	factory.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: metricsNamespace,
			Name:      metricBuildInfo,
			Help:      metricsBuildInfoHelp,
		}, []string{metricsLabelEdition, metricsLabelGoVer, metricsLabelVersion},
	).With(prometheus.Labels{
		metricsLabelEdition: conf.Edition,
		metricsLabelGoVer:   runtime.Version(),
		metricsLabelVersion: conf.Version,
	}).Set(1.0)
}

// registerUsageMetrics registers filesystem and account usage metrics derived from the active configuration.
// Ratios follow Prometheus best practices (0..1) instead of percentages.
func registerUsageMetrics(factory promauto.Factory, usage config.Usage) {
	filesBytes := factory.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: metricsNamespace,
			Subsystem: metricsUsageSubsystem,
			Name:      metricFilesBytes,
			Help:      metricsFilesBytesHelp,
		}, []string{metricsLabelState},
	)

	filesBytes.With(prometheus.Labels{metricsLabelState: "used"}).Set(float64(usage.FilesUsed))
	filesBytes.With(prometheus.Labels{metricsLabelState: "free"}).Set(float64(usage.FilesFree))
	filesBytes.With(prometheus.Labels{metricsLabelState: "total"}).Set(float64(usage.FilesTotal))

	filesRatio := factory.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: metricsNamespace,
			Subsystem: metricsUsageSubsystem,
			Name:      metricFilesRatio,
			Help:      metricsFilesRatioHelp,
		}, []string{metricsLabelState},
	)

	filesUsed := usage.FilesUsedRatio()
	filesRatio.With(prometheus.Labels{metricsLabelState: "used"}).Set(filesUsed)
	filesRatio.With(prometheus.Labels{metricsLabelState: "free"}).Set(1 - filesUsed)

	accountsActive := factory.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: metricsNamespace,
			Subsystem: metricsUsageSubsystem,
			Name:      metricAccountsActive,
			Help:      metricsAccountsHelp,
		}, []string{metricsLabelState},
	)

	accountsActive.With(prometheus.Labels{metricsLabelState: "users"}).Set(float64(usage.UsersActive))
	accountsActive.With(prometheus.Labels{metricsLabelState: "guests"}).Set(float64(usage.GuestsActive))

	accountsRatio := factory.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: metricsNamespace,
			Subsystem: metricsUsageSubsystem,
			Name:      metricAccountsRatio,
			Help:      metricsAccountsRatioHelp,
		}, []string{metricsLabelState},
	)

	accountsUsed := usage.UsersUsedRatio()
	accountsRatio.With(prometheus.Labels{metricsLabelState: "used"}).Set(accountsUsed)
	accountsRatio.With(prometheus.Labels{metricsLabelState: "free"}).Set(1 - accountsUsed)
}

// registerClusterMetrics exports cluster-specific metrics when running as a portal instance.
func registerClusterMetrics(factory promauto.Factory, conf *config.Config) {
	if !conf.Portal() {
		return
	}

	counts, err := clusterNodeCounts(conf)
	if err != nil {
		systemErr("metrics", err)
		return
	}

	nodeMetric := factory.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: metricsNamespace,
			Subsystem: metricsClusterSubsystem,
			Name:      metricClusterNodes,
			Help:      metricsClusterNodesHelp,
		}, []string{metricsLabelRole},
	)

	for role, value := range counts {
		nodeMetric.With(prometheus.Labels{metricsLabelRole: role}).Set(float64(value))
	}

	infoMetric := factory.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: metricsNamespace,
			Subsystem: metricsClusterSubsystem,
			Name:      metricClusterInfo,
			Help:      metricsClusterInfoHelp,
		}, []string{metricsLabelUUID, metricsLabelCIDR},
	)

	infoMetric.With(prometheus.Labels{
		metricsLabelUUID: conf.ClusterUUID(),
		metricsLabelCIDR: conf.ClusterCIDR(),
	}).Set(1.0)
}

// clusterNodeCounts returns cluster node counts keyed by role plus a total entry.
func clusterNodeCounts(conf *config.Config) (map[string]int, error) {
	regy, err := reg.NewClientRegistryWithConfig(conf)
	if err != nil {
		return nil, err
	}

	nodes, err := regy.List()
	if err != nil {
		return nil, err
	}

	counts := map[string]int{"total": len(nodes)}
	for _, node := range nodes {
		role := node.Role
		if role == "" {
			role = "unknown"
		}
		counts[role]++
	}

	return counts, nil
}

// auditProbeTimeout limits how long a request for the metrics waits to find out whether audit events can be written.
const auditProbeTimeout = 2 * time.Second

// registerAuditMetrics registers the recording status of audit events. There are none if recording is off, so that the
// monitoring notices this as missing data.
func registerAuditMetrics(factory promauto.Factory) {
	if !audit.Enabled() {
		return
	}

	// If nothing was recorded recently, this finds out whether it is possible.
	audit.Probe(auditProbeTimeout)

	current := audit.CurrentStatus()

	gauge := func(name, help string, value float64) {
		factory.NewGauge(prometheus.GaugeOpts{Namespace: metricsNamespace, Subsystem: metricsAuditSubsystem, Name: name, Help: help}).Set(value)
	}

	// A time that is not known is omitted.
	timestamp := func(name, help string, t time.Time) {
		if !t.IsZero() {
			gauge(name, help, float64(t.Unix()))
		}
	}

	gauge(metricAuditRecording, metricsAuditRecordingHelp, boolValue(current.Recording))
	gauge(metricAuditQueueLength, metricsAuditQueueLengthHelp, float64(current.Queued))
	timestamp(metricAuditLastWrite, metricsAuditLastWriteHelp, current.LastWrite)
	timestamp(metricAuditLastFailure, metricsAuditLastFailureHelp, current.LastFailure)
	timestamp(metricAuditLastCheck, metricsAuditLastCheckHelp, current.LastCheck)

	factory.NewCounter(prometheus.CounterOpts{
		Namespace: metricsNamespace,
		Subsystem: metricsAuditSubsystem,
		Name:      metricAuditFailures,
		Help:      metricsAuditFailuresHelp,
	}).Add(float64(current.Failures))

	// The breaks that are recorded already are known after the first check, which must not look like an increase.
	if current.Checked {
		gauge(metricAuditIntegrity, metricsAuditIntegrityHelp, boolValue(current.Integrity))
		gauge(metricAuditBreaks, metricsAuditBreaksHelp, float64(current.Breaks))
	}
}

// boolValue returns 1 if the condition is met, and 0 otherwise.
func boolValue(ok bool) float64 {
	if ok {
		return 1
	}

	return 0
}
