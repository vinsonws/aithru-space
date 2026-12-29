package main

import (
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/vinsonws/aithru-space/gateway/internal/relay"
)

func TestUpgradeProbes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		done := make(chan error, 1)
		current := &relay.Link{CanUpgrade: true, ReadyAt: start, Done: done}
		// QUIC fails on minute two, so stable TCP wins at minute three.
		// QUIC is eligible again at minute five, after three new successes.
		var calls []string
		dial := func(i int, old *relay.Link, checkOnly bool) (*relay.Link, error) {
			if old == nil {
				return current, nil
			}
			if old != current {
				t.Error("probed against a retired link")
			}
			p := transportPriority[i]
			if !checkOnly {
				p += "*"
			}
			calls = append(calls, p)
			if i == 0 && time.Since(start) == 2*time.Minute {
				return nil, errors.New("UDP blocked")
			}
			if checkOnly {
				return nil, nil
			}
			done <- errors.New("retired")
			done = make(chan error, 1)
			current = &relay.Link{CanUpgrade: true, ReadyAt: time.Now(), Done: done}
			return current, nil
		}
		ended := make(chan struct{})
		lost := errors.New("active link lost")
		go func() {
			defer close(ended)
			i, at, err := maintainLink(transportPriority, 2, dial)
			if i != 0 || at != start.Add(5*time.Minute) || err != lost {
				t.Errorf("ended on %d after %s: %v", i, at.Sub(start), err)
			}
		}()
		time.Sleep(7 * time.Minute)
		synctest.Wait()
		want := []string{"quic", "tcp", "quic", "tcp", "quic", "tcp*", "quic", "quic*"}
		if !slices.Equal(calls, want) {
			t.Errorf("probes: %v, want %v", calls, want)
		}
		done <- lost
		<-ended
	})
}

func TestNoProbeForPinnedOrLegacyConnections(t *testing.T) {
	for _, tc := range []struct {
		index     int
		supported bool
	}{{0, true}, {2, false}} {
		synctest.Test(t, func(t *testing.T) {
			done := make(chan error)
			go func() { time.Sleep(10 * time.Minute); close(done) }()
			maintainLink(transportPriority, tc.index, func(i int, old *relay.Link, _ bool) (*relay.Link, error) {
				if old != nil {
					t.Fatal("unexpected probe")
				}
				return &relay.Link{CanUpgrade: tc.supported, Done: done}, nil
			})
		})
	}
}

func TestFailedUpgradeNeedsThreeFreshSuccesses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		done := make(chan error, 1)
		original := &relay.Link{CanUpgrade: true, Done: done, ReadyAt: time.Now()}
		var checks []bool
		dial := func(i int, current *relay.Link, checkOnly bool) (*relay.Link, error) {
			if current == nil {
				return original, nil
			}
			if current != original || i != 0 {
				t.Fatal("lost the current session after a failed promotion")
			}
			checks = append(checks, checkOnly)
			if checkOnly {
				return nil, nil
			}
			if len(checks) == 3 {
				return nil, errors.New("publication failed")
			}
			close(done)
			return &relay.Link{Done: done, ReadyAt: time.Now()}, nil
		}
		index, at, _ := maintainLink(transportPriority, 1, dial)
		if index != 0 || at.Sub(original.ReadyAt) != 6*time.Minute || !slices.Equal(checks, []bool{true, true, false, true, true, false}) {
			t.Fatalf("index %d after %v, checks %v", index, at.Sub(original.ReadyAt), checks)
		}
	})
}
