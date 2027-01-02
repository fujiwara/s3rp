package s3gw

import (
	"testing"

	"github.com/fujiwara/s3rp/internal/quinttable"
)

// The transition tables are written out as Quint modules, which the
// specifications in quint/ read: what is model-checked there is these
// tables, not a description of them.

func TestBreakerTable(t *testing.T) {
	var steps []quinttable.Step
	for s := range numBreakerStates {
		for e := range numBreakerEvents {
			st := breakerTransitions[s][e]
			steps = append(steps, quinttable.Step{
				quinttable.F("from", s.String()), quinttable.F("event", e.String()), quinttable.F("to", st.to.String()),
				quinttable.F("admit", st.admit), quinttable.F("count", st.count), quinttable.F("stamp", st.stamp),
			})
		}
	}
	quinttable.Check(t, "Breaker", "./s3gw -run TestBreakerTable", steps)
}

func TestPayloadTable(t *testing.T) {
	var steps []quinttable.Step
	for p := payloadReading; p < numPayloadPhases; p++ {
		for e := range numPayloadEvents {
			if to := payloadTransitions[p][e]; to != 0 {
				steps = append(steps, quinttable.Step{
					quinttable.F("from", p.String()), quinttable.F("event", e.String()), quinttable.F("to", to.String()),
				})
			}
		}
	}
	quinttable.Check(t, "Payload", "./s3gw -run TestPayloadTable", steps)
}

func TestReportTable(t *testing.T) {
	var steps []quinttable.Step
	for o := range numHandlerOutcomes {
		for p := range numResponsePhases {
			st := reportTransitions[o][p]
			steps = append(steps, quinttable.Step{
				quinttable.F("outcome", o.String()), quinttable.F("response", p.String()),
				quinttable.F("document", st.document), quinttable.F("observe", st.observe), quinttable.F("abort", st.abort),
			})
		}
	}
	quinttable.Check(t, "Report", "./s3gw -run TestReportTable", steps)
}
