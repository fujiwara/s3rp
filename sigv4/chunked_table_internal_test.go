package sigv4

import (
	"testing"

	"github.com/fujiwara/s3rp/internal/quinttable"
)

// TestChunkTable writes the decoder's transition table out as the Quint
// module quint/ChunkedReader.qnt reads: what is model-checked there is this
// table, not a description of it.
func TestChunkTable(t *testing.T) {
	var steps []quinttable.Step
	for p := chunkStart; p < numChunkPhases; p++ {
		for e := range numChunkEvents {
			if to := chunkTransitions[p][e]; to != 0 {
				steps = append(steps, quinttable.Step{
					quinttable.F("from", p.String()), quinttable.F("event", e.String()), quinttable.F("to", to.String()),
				})
			}
		}
	}
	quinttable.Check(t, "Chunk", "./sigv4 -run TestChunkTable", steps)
}
