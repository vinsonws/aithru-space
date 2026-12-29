package main

import (
	"log"
	"time"

	"github.com/vinsonws/aithru-space/gateway/internal/relay"
)

const (
	probeInterval  = time.Minute
	probeThreshold = 3
)

type dialLink func(index int, current *relay.Link, checkOnly bool) (*relay.Link, error)

// Probe each higher-priority endpoint independently. The third successful
// handshake itself becomes the replacement, with no fourth dial.
func maintainLink(order []string, index int, dial dialLink) (int, time.Time, error) {
	link, err := dial(index, nil, false)
	if err != nil {
		return index, time.Time{}, err
	}
	if index == 0 || !link.CanUpgrade {
		return index, link.ReadyAt, <-link.Done
	}
	ticker := time.NewTicker(probeInterval)
	defer ticker.Stop()
	successes := make([]int, index)
	for index > 0 {
		select {
		case err := <-link.Done:
			return index, link.ReadyAt, err
		case <-ticker.C:
			for i, protocol := range order[:index] {
				checkOnly := successes[i]+1 < probeThreshold
				next, err := dial(i, link, checkOnly)
				if err != nil {
					successes[i] = 0
					devLogf("Cloud probe failed transport=%s error=%v", protocol, err)
					continue
				}
				if checkOnly {
					successes[i]++
					devLogf("Cloud probe succeeded transport=%s count=%d", protocol, successes[i])
					continue
				}
				log.Printf("Cloud tunnel upgraded from=%s to=%s", order[index], protocol)
				link, index = next, i
				break
			}
		}
	}
	return index, link.ReadyAt, <-link.Done
}
