package query

import (
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/ai/face"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// benchmarkCollisionClusters is the number of named clusters the collision benchmark compares pairwise;
// libraries of ~125k photos have been reported with ~1.7k clusters.
const benchmarkCollisionClusters = 1500

// BenchmarkResolveFaceCollisions measures the pairwise collision pass over many named clusters of different
// subjects, whose random embeddings are far apart, so the conflicts of the fixtures are all it finds.
func BenchmarkResolveFaceCollisions(b *testing.B) {
	oldLevel := log.GetLevel()
	log.SetLevel(logrus.ErrorLevel)
	b.Cleanup(func() { log.SetLevel(oldLevel) })

	// Settles the collisions the fixtures hold, so the passes below only compare.
	baseline := -1

	for range 5 {
		c, _, err := ResolveFaceCollisions()
		require.NoError(b, err)

		if c == baseline {
			break
		}

		baseline = c
	}

	ids := make([]string, 0, benchmarkCollisionClusters)

	b.Cleanup(func() {
		for i := 0; i < len(ids); i += BatchSize() {
			assert.NoError(b, entity.UnscopedDb().Delete(&entity.Face{}, "id IN (?)", ids[i:min(i+BatchSize(), len(ids))]).Error)
		}
	})

	for range benchmarkCollisionClusters {
		f := entity.NewFace(rnd.GenerateUID(entity.SubjectUID), entity.SrcManual, face.Embeddings{face.RandomEmbedding()}, face.EmbeddingModelName())
		require.NoError(b, f.Create())
		ids = append(ids, f.ID)
	}

	conflicts, _, err := ResolveFaceCollisions()
	require.NoError(b, err)
	require.Equal(b, baseline, conflicts, "the benchmark clusters must not collide")

	b.ReportAllocs()

	for b.Loop() {
		if _, _, err = ResolveFaceCollisions(); err != nil {
			b.Fatal(err)
		}
	}
}
