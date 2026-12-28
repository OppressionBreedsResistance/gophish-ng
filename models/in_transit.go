package models

import (
	"errors"
	"sync"
)

// ErrCampaignStopping is returned when an email would be queued again while
// its first copy is still on its way to the mail server.
var ErrCampaignStopping = errors.New("An email of this campaign is being sent right now. Try again in a moment, so that nobody gets it twice") //nolint:staticcheck // shown to the user as it is

// inTransit holds the result IDs of the emails that are being handed to a mail
// server. Completing a campaign can't call these back, so it is not known yet
// whether they are delivered.
var inTransit = struct {
	sync.Mutex
	rids map[string]bool
}{rids: map[string]bool{}}

func setInTransit(rid string, sending bool) {
	inTransit.Lock()
	defer inTransit.Unlock()
	if sending {
		inTransit.rids[rid] = true
	} else {
		delete(inTransit.rids, rid)
	}
}

func isInTransit(rid string) bool {
	inTransit.Lock()
	defer inTransit.Unlock()
	return inTransit.rids[rid]
}
