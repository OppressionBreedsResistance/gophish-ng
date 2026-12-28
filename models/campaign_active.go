package models

import (
	"slices"
	"time"

	"gorm.io/gorm"
)

// ActiveCampaign tells which objects a campaign that is not completed uses
// and how much it still has to send.
type ActiveCampaign struct {
	Id           int64     `json:"id"`
	Name         string    `json:"name"`
	Status       string    `json:"status"`
	CampaignType string    `json:"campaign_type"`
	LaunchDate   time.Time `json:"launch_date"`
	TemplateId   int64     `json:"template_id"`
	PageId       int64     `json:"page_id"`
	SMTPId       int64     `json:"smtp_id" gorm:"column:smtp_id"`
	// Waiting counts the emails in the queue.
	Waiting int64 `json:"waiting" gorm:"-"`
	// Unsent counts the recipients who have neither got the email nor are
	// in the queue.
	Unsent int64 `json:"unsent" gorm:"-"`
	Failed int64 `json:"failed" gorm:"-"`
	// Missing names the deleted objects the campaign still needs: "template",
	// "page" or "smtp".
	Missing []string `json:"missing" gorm:"-"`
}

// GetActiveCampaigns returns the campaigns of a user that are not completed.
func GetActiveCampaigns(uid int64) ([]ActiveCampaign, error) {
	cs := []ActiveCampaign{}
	err := db.Table("campaigns").Where("user_id=? and status<>?", uid, CampaignComplete).
		Select("id, name, status, campaign_type, launch_date, template_id, page_id, smtp_id").
		Order("id desc").Scan(&cs).Error
	if err != nil || len(cs) == 0 {
		return cs, err
	}
	ids := make([]int64, len(cs))
	for i := range cs {
		ids[i] = cs[i].Id
	}
	type count struct {
		CampaignId int64
		Status     string
		N          int64
	}
	queued, results := []count{}, []count{}
	// In one transaction, or emails sent meanwhile would look like left out.
	err = db.Transaction(func(tx *gorm.DB) error {
		err := tx.Model(&MailLog{}).Where("campaign_id in ?", ids).
			Select("campaign_id, count(*) as n").Group("campaign_id").Scan(&queued).Error
		if err != nil {
			return err
		}
		return tx.Model(&Result{}).Where("campaign_id in ?", ids).
			Select("campaign_id, status, count(*) as n").Group("campaign_id, status").Scan(&results).Error
	})
	if err != nil {
		return cs, err
	}
	existing := map[string][]int64{}
	for _, table := range []string{"templates", "pages", "smtp"} {
		found := []int64{}
		if err := db.Table(table).Where("user_id=?", uid).Pluck("id", &found).Error; err != nil {
			return cs, err
		}
		existing[table] = found
	}
	for i := range cs {
		c := &cs[i]
		c.Missing = []string{}
		if !slices.Contains(existing["pages"], c.PageId) {
			c.Missing = append(c.Missing, "page")
		}
		if c.CampaignType == CampaignTypeSMS {
			continue
		}
		for _, q := range queued {
			if q.CampaignId == c.Id {
				c.Waiting = q.N
			}
		}
		for _, r := range results {
			switch {
			case r.CampaignId != c.Id:
			case r.Status == Error:
				c.Failed += r.N
			case isUnsent(r.Status):
				c.Unsent += r.N
			}
		}
		// Everyone in the queue is unsent too, and is counted as waiting.
		c.Unsent = max(0, c.Unsent-c.Waiting)
		if !slices.Contains(existing["templates"], c.TemplateId) {
			c.Missing = append(c.Missing, "template")
		}
		if !slices.Contains(existing["smtp"], c.SMTPId) {
			c.Missing = append(c.Missing, "smtp")
		}
	}
	return cs, nil
}
