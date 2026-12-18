package photoprism

import (
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/ai/face"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// benchmarkAuditClusters is the number of clusters the audit benchmark adds to the fixtures;
// libraries of ~125k photos have been reported with ~1.7k clusters.
const benchmarkAuditClusters = 1500

// BenchmarkFaces_Audit measures a report-only audit, whose collision pass compares every pair of clusters. The
// clusters it adds belong to different subjects and have random embeddings, which are far apart and add no conflicts.
func BenchmarkFaces_Audit(b *testing.B) {
	oldConfig := Config()
	oldLevel := log.GetLevel()
	conf := config.NewMinimalTestConfigWithDb("facesauditbench", b.TempDir())
	ids := make([]string, 0, benchmarkAuditClusters)
	b.Cleanup(func() {
		for i := 0; i < len(ids); i += query.BatchSize() {
			assert.NoError(b, entity.UnscopedDb().Delete(&entity.Face{}, "id IN (?)", ids[i:min(i+query.BatchSize(), len(ids))]).Error)
		}
		assert.NoError(b, conf.CloseDb())
		if oldConfig != nil {
			oldConfig.RegisterDb()
		}
		log.SetLevel(oldLevel)
	})

	// Initializing the config sets the log level, so it is lowered afterwards.
	log.SetLevel(logrus.ErrorLevel)

	// Settles the collisions the fixtures hold, so the clusters added below can be checked against them.
	baseline := -1

	for range 5 {
		c, _, err := query.ResolveFaceCollisions()
		require.NoError(b, err)

		if c == baseline {
			break
		}

		baseline = c
	}

	for range benchmarkAuditClusters {
		f := entity.NewFace(rnd.GenerateUID(entity.SubjectUID), entity.SrcManual, face.Embeddings{face.RandomEmbedding()}, face.EmbeddingModelName())
		require.NoError(b, f.Create())
		ids = append(ids, f.ID)
	}

	conflicts, _, err := query.ResolveFaceCollisions()
	require.NoError(b, err)
	require.Equal(b, baseline, conflicts, "the benchmark clusters must not collide")

	w := NewFaces(conf)

	b.ReportAllocs()

	for b.Loop() {
		if err = w.Audit(false, ""); err != nil {
			b.Fatal(err)
		}
	}
}
