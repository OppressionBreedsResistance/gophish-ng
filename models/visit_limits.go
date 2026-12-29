package models

import (
	"encoding/json"
	"sync"
	"time"

	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
)

// Anybody who has the link of a recipient can visit it as often as they like
// and send data each time. These limits, for each recipient, keep them from
// filling the database.
const (
	maxVisits       = 1000
	maxVisitDetails = 1 << 20
)

type visitCount struct {
	events, size int
}

// visitCounter counts the events stored since the server was started.
type visitCounter struct {
	sync.Mutex
	recipients map[string]visitCount
}

var visits = visitCounter{recipients: map[string]visitCount{}}

// add reports whether another event with details of the given size can be
// stored for the recipient, and whether the submitted data can be with it.
func (v *visitCounter) add(rid string, size int) (event, payload bool) {
	v.Lock()
	defer v.Unlock()
	count := v.recipients[rid]
	if count.events >= maxVisits {
		return false, false
	}
	count.events++
	if count.events == maxVisits {
		log.Warnf("%d events are stored for the recipient %s. Further ones only change the status", maxVisits, rid)
	}
	if count.size+size <= maxVisitDetails {
		count.size += size
		payload = true
	}
	v.recipients[rid] = count
	return true, payload
}

// createVisit creates the event for something the recipient did. Beyond the
// limits it isn't stored, but still returned to change the status.
func (r *Result) createVisit(status string, details EventDetails) (*Event, error) {
	r.protect(&details)
	b, err := json.Marshal(details)
	if err != nil {
		return nil, err
	}
	event, payload := visits.add(r.RId, len(b))
	if !event {
		return &Event{CampaignId: r.CampaignId, Email: r.Email, Message: status, Time: time.Now().UTC()}, nil
	}
	if !payload {
		details.Payload, details.Sealed = nil, nil
	}
	return r.createEvent(status, details)
}
