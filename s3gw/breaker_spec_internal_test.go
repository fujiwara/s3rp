package s3gw

import (
	"fmt"
	"testing"
	"time"

	"github.com/ymmt2005/goint/mbt"
)

// breakerSpecState is the state of quint/Breaker.qnt.
type breakerSpecState struct {
	State    string `json:"state"`
	Failures int    `json:"failures"`
	Age      int    `json:"age"`
	Healthy  bool   `json:"healthy"`
	// what the breaker does not hold: the attempts in flight, and what the
	// specification states its properties with
	Inflight    int    `json:"inflight"`
	SinceOpened int    `json:"sinceOpened"`
	SinceGated  int    `json:"sinceGated"`
	Early       bool   `json:"early"`
	Streak      int    `json:"streak"`
	Last        string `json:"last"`
}

// TestBreakerFollowsSpec runs ConsecutiveFailures through the runs goint
// chooses from quint/Breaker.qnt, and requires Allow's answer and the
// breaker's state, failure count and cooldown to be the specification's
// after every step.
func TestBreakerFollowsSpec(t *testing.T) {
	// N and Cooldown of the specification, a tick being a second
	const (
		n        = 2
		cooldown = 2
		tick     = time.Second
	)
	for i, h := range mbt.Histories[breakerSpecState](t, mbt.Spec{File: "../quint/Breaker.qnt"}) {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			now := time.Unix(1_000_000, 0)
			b := NewConsecutiveFailures(n, cooldown*tick)
			b.now = func() time.Time { return now }
			take := func(i int) error {
				s := h.Steps[i]
				switch s.Action {
				case "Allow":
					var want bool
					if err := s.Answer(&want); err != nil {
						return err
					}
					if got := b.Allow(); got != want {
						return fmt.Errorf("Allow() = %v, want %v", got, want)
					}
				case "Report":
					b.Report(h.States[i-1].Healthy)
				case "Tick":
					now = now.Add(tick)
				case "Abandon", "Flip":
					// nothing the breaker is told
				default:
					return fmt.Errorf("there is no step %v", s)
				}
				return nil
			}
			h.Replay(t, take, func(want breakerSpecState) error {
				age := min(int(now.Sub(b.mark)/tick), cooldown)
				if b.state.String() != want.State || b.failures != want.Failures || age != want.Age {
					return fmt.Errorf("the breaker is %s with %d failures, %d ticks after its mark; want %s, %d, %d",
						b.state, b.failures, age, want.State, want.Failures, want.Age)
				}
				return nil
			})
		})
	}
}
