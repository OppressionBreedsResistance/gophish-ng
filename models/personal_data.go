package models

import (
	"errors"
	"math/rand/v2"
	"strings"
	"time"

	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
	"gorm.io/gorm"
)

// ErrPersonalDataRemoved is returned for what needs the recipients of a
// campaign after their data was removed.
var ErrPersonalDataRemoved = errors.New("The personal data of this campaign was removed, so this is no longer possible") //nolint:staticcheck // shown to the user as it is

// ErrPersonalDataInUse is returned when removing the personal data of a
// campaign that is not completed.
var ErrPersonalDataInUse = errors.New("Complete the campaign before removing its personal data") //nolint:staticcheck // shown to the user as it is

// ErrCampaignSending is returned while the last emails of a completed campaign
// are still being handed to the mail server.
var ErrCampaignSending = errors.New("An email of this campaign is being sent right now. Try again in a moment") //nolint:staticcheck // shown to the user as it is

// RemovePersonalData deletes for good who the recipients of a completed
// campaign were and what they typed, and the given groups. What remains is how
// many people did what.
func RemovePersonalData(id, uid int64, groups []int64) error {
	defer cleanFile()
	campaignChanges.Lock()
	defer campaignChanges.Unlock()
	c := Campaign{}
	if err := db.Where("id=? and user_id=?", id, uid).First(&c).Error; err != nil {
		return err
	}
	if c.PersonalDataRemoved != nil {
		return ErrPersonalDataRemoved
	}
	if c.Status != CampaignComplete {
		return ErrPersonalDataInUse
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := removeRecipients(tx, id); err != nil {
			return err
		}
		// Also without an address, the time would tell who it was: the emails are
		// sent in the order of the group, so whatever happened before the second
		// one was sent was done by the first recipient
		if err := tx.Where("campaign_id=?", id).Delete(&Event{}).Error; err != nil {
			return err
		}
		if err := tx.Where("campaign_id=?", id).Delete(&MailLog{}).Error; err != nil {
			return err
		}
		// All of them, because it isn't known which templates it had before
		if err := deleteTestEmails(tx, "user_id=?", uid); err != nil {
			return err
		}
		for _, gid := range groups {
			g := Group{}
			if err := tx.Where("id=? and user_id=?", gid, uid).First(&g).Error; err != nil {
				return notFoundAs(err, ErrGroupNotFound)
			}
			if err := deleteGroup(tx, &g); err != nil {
				return err
			}
		}
		if err := tx.Model(&Campaign{}).Where("id=?", id).Update("personal_data_removed", time.Now().UTC()).Error; err != nil {
			return err
		}
		if err := markDeleted(tx); err != nil {
			return err
		}
		// Last, because files don't come back if the transaction fails
		return deleteHostedAttachments(id)
	})
	if err != nil {
		return err
	}
	log.Infof("the personal data of campaign %d was removed by the user %d", id, uid)
	return nil
}

// removeRecipients replaces the results of a campaign with ones that only have
// the outcome. They are stored in random order and without dates, because the
// recipients are in the order of their group, which somebody may have as a list.
func removeRecipients(tx *gorm.DB, id int64) error {
	results := []Result{}
	if err := tx.Where("campaign_id=?", id).Find(&results).Error; err != nil {
		return err
	}
	for _, r := range results {
		if isInTransit(r.RId) {
			return ErrCampaignSending
		}
	}
	if err := tx.Where("campaign_id=?", id).Delete(&Result{}).Error; err != nil {
		return err
	}
	rand.Shuffle(len(results), func(i, j int) { results[i], results[j] = results[j], results[i] })
	for _, r := range results {
		outcome := Result{CampaignId: id, UserId: r.UserId, Status: r.Status, Reported: r.Reported, AttachmentOpened: r.AttachmentOpened}
		if err := outcome.GenerateId(tx); err != nil {
			return err
		}
		if err := tx.Omit("send_date", "modified_date").Create(&outcome).Error; err != nil {
			return err
		}
	}
	return nil
}

// CampaignGroup is a group that has people of a campaign.
type CampaignGroup struct {
	Id         int64  `json:"id"`
	Name       string `json:"name"`
	NumTargets int    `json:"num_targets"`
	InCampaign int    `json:"in_campaign"`
}

// GetCampaignGroups returns the user's groups that have people of the campaign.
// They are compared by address, because campaigns only know what their groups
// were called, and those of earlier versions not even that.
func GetCampaignGroups(id, uid int64) ([]CampaignGroup, error) {
	found := []CampaignGroup{}
	if err := db.Select("id").Where("id=? and user_id=?", id, uid).First(&Campaign{}).Error; err != nil {
		return found, err
	}
	var emails []string
	if err := db.Model(&Result{}).Where("campaign_id=?", id).Pluck("email", &emails).Error; err != nil {
		return found, err
	}
	people := map[string]bool{}
	for _, email := range emails {
		people[strings.ToLower(email)] = true
	}
	delete(people, "")
	groups, err := GetGroups(uid)
	if err != nil {
		return found, err
	}
	for _, g := range groups {
		in := 0
		for _, t := range g.Targets {
			if people[strings.ToLower(t.Email)] {
				in++
			}
		}
		if in > 0 {
			found = append(found, CampaignGroup{Id: g.Id, Name: g.Name, NumTargets: len(g.Targets), InCampaign: in})
		}
	}
	return found, nil
}
