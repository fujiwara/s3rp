package s3gw

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/fujiwara/s3rp/store"
	"github.com/ymmt2005/goint/mbt"
)

// clientCacheSpecState is the state of quint/ClientCache.qnt.
type clientCacheSpecState struct {
	Cached int               `json:"cached"`
	PC     map[string]string `json:"pc"`
	Mine   map[string]int    `json:"mine"`
	Got    map[string]int    `json:"got"`
	Built  int               `json:"built"`
}

// numberedClient is a client of the model: the n-th one built.
type numberedClient struct {
	BackendClient
	n int
}

// clientCacheSpecRequest is one backendClient in flight: it stops where it
// builds its client until the test hands it one, or an error.
type clientCacheSpecRequest struct {
	mine  *numberedClient
	build chan *numberedClient
	done  chan int
}

// TestClientCacheFollowsSpec runs the backend client cache through the runs
// goint chooses from quint/ClientCache.qnt. A request of the model is a
// goroutine in backendClient, held where it builds its client, so the
// model's steps around the cache happen in the code in the model's order;
// the cached client and the one every finished request goes on with must be
// the model's after every step.
func TestClientCacheFollowsSpec(t *testing.T) {
	number := func(c BackendClient) int {
		if c == nil {
			return 0
		}
		return c.(*numberedClient).n
	}
	for i, h := range mbt.Histories[clientCacheSpecState](t, mbt.Spec{File: "../quint/ClientCache.qnt"}) {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			g := New(nil)
			backend := &store.Backend{Endpoint: "http://backend.example"}
			backend.SetDefaults("bucket")
			key := newClientCacheKey(backend)
			requests := map[string]*clientCacheSpecRequest{}
			got := map[string]int{}

			take := func(i int) error {
				s := h.Steps[i]
				var with struct {
					R  string `json:"r,omitzero"`
					OK bool   `json:"ok,omitzero"`
				}
				if err := s.With(&with); err != nil {
					return err
				}
				r := with.R
				req := requests[r]
				switch s.Action {
				case "Look":
					req = &clientCacheSpecRequest{build: make(chan *numberedClient), done: make(chan int, 1)}
					requests[r] = req
					// a request the run leaves building ends with the test
					t.Cleanup(func() { close(req.build) })
					entered := make(chan struct{})
					// one request builds at a time here, since each Look
					// returns only when its goroutine is in the hook or done
					g.newClient = func(context.Context, *store.Backend) (BackendClient, error) {
						close(entered)
						if c := <-req.build; c != nil {
							return c, nil
						}
						return nil, errors.New("no client")
					}
					go func() {
						c, err := g.backendClient(t.Context(), backend)
						if err != nil {
							c = nil
						}
						req.done <- number(c)
					}()
					select {
					case got[r] = <-req.done:
					case <-entered:
					}
				case "Build":
					// a built client is the request's own until it is added,
					// so only a failure has anything to show
					if with.OK {
						req.mine = &numberedClient{n: h.States[i-1].Built + 1}
					} else {
						req.build <- nil
						got[r] = <-req.done
					}
				case "Add":
					req.build <- req.mine
					got[r] = <-req.done
				case "Evict":
					g.clients.Remove(key)
				case "Again":
					delete(got, r)
				default:
					return fmt.Errorf("there is no step %v", s)
				}
				return nil
			}
			h.Replay(t, take, func(want clientCacheSpecState) error {
				cached, _ := g.clients.Peek(key)
				if number(cached) != want.Cached {
					return fmt.Errorf("the cache holds client %d, want %d", number(cached), want.Cached)
				}
				for r, pc := range want.PC {
					n, finished := got[r]
					if finished != (pc == "done") {
						return fmt.Errorf("request %s has finished: %v, want it %s", r, finished, pc)
					}
					if finished && n != want.Got[r] {
						return fmt.Errorf("request %s goes on with client %d, want %d", r, n, want.Got[r])
					}
				}
				return nil
			})
		})
	}
}
