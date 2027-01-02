package sigv4

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"testing"

	"github.com/ymmt2005/goint/mbt"
)

// signerSpecState is the state of quint/SignerCache.qnt.
type signerSpecState struct {
	SlotID  string            `json:"slotId"`
	SlotKey string            `json:"slotKey"`
	PC      map[string]string `json:"pc"`
	Want    map[string]string `json:"want"`
	Got     map[string]string `json:"got"`
}

// signerSpecRequest is one get in flight: it stops in its derivation until
// the test lets it go on.
type signerSpecRequest struct {
	derive chan error
	done   chan string
}

// TestSignerCacheFollowsSpec runs one slot of the signing key cache through
// the runs goint chooses from quint/SignerCache.qnt. A request of the model
// is a goroutine in get, held in its derivation, so the model's steps
// between the two locks happen in the code in the model's order; the slot
// and what every finished request was handed must be the model's after
// every step.
func TestSignerCacheFollowsSpec(t *testing.T) {
	const none = "none"
	// a key is named by the id it is of, as in the model
	keyOf := func(id string) []byte { return bytes.Repeat([]byte(id), sha256.Size) }
	name := func(key []byte) string {
		if len(key) == 0 {
			return none
		}
		return string(key[:1])
	}
	errDerive := errors.New("no key")

	for i, h := range mbt.Histories[signerSpecState](t, mbt.Spec{File: "../quint/SignerCache.qnt"}) {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			c := newSignerCache(1)
			requests := map[string]*signerSpecRequest{}
			got := map[string]string{}

			take := func(i int) error {
				s := h.Steps[i]
				var with struct {
					R  string `json:"r"`
					ID string `json:"id,omitzero"`
					OK bool   `json:"ok,omitzero"`
				}
				if err := s.With(&with); err != nil {
					return err
				}
				r, want := with.R, h.States[i-1].Want[with.R]
				req := requests[r]
				switch s.Action {
				case "Look":
					req = &signerSpecRequest{derive: make(chan error), done: make(chan string, 1)}
					requests[r] = req
					// a request the run leaves in its derivation ends with the test
					t.Cleanup(func() { close(req.derive) })
					entered := make(chan struct{})
					go func() {
						id := signingKeyID{accessKeyID: want, derived: true}
						key, err := c.get(t.Context(), id, func(context.Context, string, string) ([]byte, error) {
							close(entered)
							if err := <-req.derive; err != nil {
								return nil, err
							}
							return keyOf(want), nil
						})
						if err != nil {
							key = nil
						}
						req.done <- name(key)
					}()
					select {
					case got[r] = <-req.done:
					case <-entered:
					}
				case "Derive":
					// a derived key is the request's own until it is stored,
					// so only a failure has anything to show
					if !with.OK {
						req.derive <- errDerive
						got[r] = <-req.done
					}
				case "Store":
					req.derive <- nil
					got[r] = <-req.done
				case "Again":
					delete(got, r)
				default:
					return fmt.Errorf("there is no step %v", s)
				}
				return nil
			}
			h.Replay(t, take, func(want signerSpecState) error {
				slot := &c.slots[0]
				slotID := none
				if slot.key.accessKeyID != "" {
					slotID = slot.key.accessKeyID
				}
				if slotKey := name(slot.signingKey); slotID != want.SlotID || slotKey != want.SlotKey {
					return fmt.Errorf("the slot holds %s with the key of %s, want %s with %s", slotID, slotKey, want.SlotID, want.SlotKey)
				}
				for r, pc := range want.PC {
					handed, finished := got[r]
					if finished != (pc == "done") {
						return fmt.Errorf("request %s has finished: %v, want it %s", r, finished, pc)
					}
					if finished && handed != want.Got[r] {
						return fmt.Errorf("request %s was handed the key of %s, want %s", r, handed, want.Got[r])
					}
				}
				return nil
			})
		})
	}
}
