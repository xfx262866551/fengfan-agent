package qdrant

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestStageAQdrantDeterministicPointID(t *testing.T) {
	id1 := qdrantDeterministicPointID(0, "src-chunk-1", "chunk-1")
	id2 := qdrantDeterministicPointID(0, "src-chunk-1", "chunk-1")
	idOtherType := qdrantDeterministicPointID(1, "src-chunk-1", "chunk-1")
	idOtherSource := qdrantDeterministicPointID(0, "src-chunk-2", "chunk-2")

	assert.Equal(t, id1, id2, "retries on the same (source_type, source_id) must produce identical UUIDv5")
	assert.NotEqual(t, id1, idOtherType)
	assert.NotEqual(t, id1, idOtherSource)
}
