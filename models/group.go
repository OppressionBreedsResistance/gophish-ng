package models

import (
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
	"gorm.io/gorm"
)

// Group contains the fields needed for a user -> group mapping
// Groups contain 1..* Targets
type Group struct {
	Id           int64     `json:"id"`
	UserId       int64     `json:"-"`
	Name         string    `json:"name"`
	ModifiedDate time.Time `json:"modified_date"`
	Targets      []Target  `json:"targets" gorm:"-"`
}

// GroupSummaries is a struct representing the overview of Groups.
type GroupSummaries struct {
	Total  int64          `json:"total"`
	Groups []GroupSummary `json:"groups" gorm:"-"`
}

// GroupSummary represents a summary of the Group model. The only
// difference is that, instead of listing the Targets (which could be expensive
// for large groups), it lists the target count.
type GroupSummary struct {
	Id           int64     `json:"id"`
	Name         string    `json:"name"`
	ModifiedDate time.Time `json:"modified_date"`
	NumTargets   int64     `json:"num_targets"`
}

// GroupTarget is used for a many-to-many relationship between 1..* Groups and 1..* Targets
type GroupTarget struct {
	GroupId  int64 `json:"-"`
	TargetId int64 `json:"-"`
}

// Target contains the fields needed for individual targets specified by the user
// Groups contain 1..* Targets
type Target struct {
	Id int64 `json:"-"`
	BaseRecipient
}

// BaseRecipient contains the fields for a single recipient. This is the base
// struct used in members of groups and campaign results.
type BaseRecipient struct {
	Email     string `json:"email"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Position  string `json:"position"`
	Phone     string `json:"phone"`
}

// FormatAddress returns the email address to use in the "To" header of the email
func (r *BaseRecipient) FormatAddress() string {
	addr := r.Email
	if r.FirstName != "" && r.LastName != "" {
		a := &mail.Address{
			Name:    fmt.Sprintf("%s %s", r.FirstName, r.LastName),
			Address: r.Email,
		}
		addr = a.String()
	}
	return addr
}

// FormatAddress returns the email address to use in the "To" header of the email
func (t *Target) FormatAddress() string {
	addr := t.Email
	if t.FirstName != "" && t.LastName != "" {
		a := &mail.Address{
			Name:    fmt.Sprintf("%s %s", t.FirstName, t.LastName),
			Address: t.Email,
		}
		addr = a.String()
	}
	return addr
}

// ErrEmailNotSpecified is thrown when no email is specified for the Target
var ErrEmailNotSpecified = errors.New("No email address specified")

// ErrGroupNameNotSpecified is thrown when a group name is not specified
var ErrGroupNameNotSpecified = errors.New("Group name not specified")

// ErrNoTargetsSpecified is thrown when no targets are specified by the user
var ErrNoTargetsSpecified = errors.New("No targets specified")

// Validate performs validation on a group given by the user
func (g *Group) Validate() error {
	switch {
	case g.Name == "":
		return ErrGroupNameNotSpecified
	case len(g.Targets) == 0:
		return ErrNoTargetsSpecified
	}
	for _, t := range g.Targets {
		if _, err := mail.ParseAddress(t.Email); err != nil {
			return fmt.Errorf("%q is not a valid email address", t.Email)
		}
	}
	return nil
}

// GetGroups returns the groups owned by the given user.
func GetGroups(uid int64) ([]Group, error) {
	gs := []Group{}
	err := db.Where("user_id=?", uid).Find(&gs).Error
	if err != nil {
		log.Error(err)
		return gs, err
	}
	for i := range gs {
		gs[i].Targets, err = GetTargets(gs[i].Id)
		if err != nil {
			log.Error(err)
		}
	}
	return gs, nil
}

// GetGroupSummaries returns the summaries for the groups
// created by the given uid.
func GetGroupSummaries(uid int64) (GroupSummaries, error) {
	gs := GroupSummaries{}
	query := db.Table("groups").Where("user_id=?", uid)
	err := query.Select("id, name, modified_date").Scan(&gs.Groups).Error
	if err != nil {
		log.Error(err)
		return gs, err
	}
	for i := range gs.Groups {
		query = db.Table("group_targets").Where("group_id=?", gs.Groups[i].Id)
		err = query.Count(&gs.Groups[i].NumTargets).Error
		if err != nil {
			return gs, err
		}
	}
	gs.Total = int64(len(gs.Groups))
	return gs, nil
}

// GetGroup returns the group, if it exists, specified by the given id and user_id.
func GetGroup(id int64, uid int64) (Group, error) {
	g := Group{}
	err := db.Where("user_id=? and id=?", uid, id).First(&g).Error
	if err != nil {
		log.Error(err)
		return g, err
	}
	g.Targets, err = GetTargets(g.Id)
	if err != nil {
		log.Error(err)
	}
	return g, nil
}

// GetGroupSummary returns the summary for the requested group
func GetGroupSummary(id int64, uid int64) (GroupSummary, error) {
	g := GroupSummary{}
	query := db.Table("groups").Where("user_id=? and id=?", uid, id)
	// Take (not Scan) so a missing group is reported as ErrRecordNotFound.
	err := query.Select("id, name, modified_date").Take(&g).Error
	if err != nil {
		log.Error(err)
		return g, err
	}
	query = db.Table("group_targets").Where("group_id=?", id)
	err = query.Count(&g.NumTargets).Error
	if err != nil {
		return g, err
	}
	return g, nil
}

// GetGroupByName returns the group, if it exists, specified by the given name and user_id.
func GetGroupByName(n string, uid int64) (Group, error) {
	g := Group{}
	// Names are not unique in the database. GORM v1 Find scanned every
	// matching row into the struct, so the last row (highest id) won; Last
	// keeps that.
	err := db.Where("user_id=? and name=?", uid, n).Last(&g).Error
	if err != nil {
		log.Error(err)
		return g, err
	}
	g.Targets, err = GetTargets(g.Id)
	if err != nil {
		log.Error(err)
	}
	return g, err
}

// PostGroup creates a new group in the database.
func PostGroup(g *Group) error {
	g.Id = 0
	return saveGroup(g)
}

// PutGroup updates the given group if found in the database.
func PutGroup(g *Group) error {
	return saveGroup(g)
}

// saveGroup writes the group and replaces its members.
func saveGroup(g *Group) error {
	if err := g.Validate(); err != nil {
		return err
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := checkName(tx, "groups", "Group", g.UserId, g.Id, g.Name); err != nil {
			return err
		}
		if g.Id != 0 {
			if err := removeTargets(tx, g.Id); err != nil {
				return err
			}
		}
		if err := tx.Save(g).Error; err != nil {
			return err
		}
		return addTargets(tx, g.Id, g.Targets)
	})
	if err != nil {
		log.Error(err)
	}
	return err
}

// DeleteGroup deletes a given group by group ID and user ID
func DeleteGroup(g *Group) error {
	defer cleanFile()
	err := db.Transaction(func(tx *gorm.DB) error { return deleteGroup(tx, g) })
	if err != nil {
		log.Error(err)
	}
	return err
}

func deleteGroup(tx *gorm.DB, g *Group) error {
	if err := removeTargets(tx, g.Id); err != nil {
		return err
	}
	return tx.Delete(g).Error
}

// removeTargets empties a group. In databases from older versions one target
// may be a member of several groups: it is kept for the others.
func removeTargets(tx *gorm.DB, gid int64) error {
	err := tx.Where(`id in (select target_id from group_targets where group_id=?)
		and id not in (select target_id from group_targets where group_id<>? and target_id is not null)`, gid, gid).
		Delete(&Target{}).Error
	if err != nil {
		return err
	}
	if err := tx.Where("group_id=?", gid).Delete(&GroupTarget{}).Error; err != nil {
		return err
	}
	return markDeleted(tx)
}

// addTargets adds people to a group. Every group has its own rows, so that
// changing a person in one doesn't change them in another.
func addTargets(tx *gorm.DB, gid int64, targets []Target) error {
	if len(targets) == 0 {
		return nil
	}
	ts := make([]Target, len(targets))
	for i, t := range targets {
		ts[i] = Target{BaseRecipient: t.BaseRecipient}
		// Turn "Anna Nowak <anna@example.com>" into the bare address
		if strings.Contains(t.Email, "<") {
			a, err := mail.ParseAddress(t.Email)
			if err != nil {
				return err
			}
			ts[i].Email = a.Address
		}
	}
	if err := tx.CreateInBatches(&ts, 500).Error; err != nil {
		return err
	}
	members := make([]GroupTarget, len(ts))
	for i, t := range ts {
		members[i] = GroupTarget{GroupId: gid, TargetId: t.Id}
	}
	return tx.CreateInBatches(&members, 500).Error
}

// GetTargets performs a many-to-many select to get all the Targets for a Group
func GetTargets(gid int64) ([]Target, error) {
	ts := []Target{}
	err := db.Table("targets").Select("targets.id, targets.email, targets.first_name, targets.last_name, targets.position, targets.phone").Joins("left join group_targets gt ON targets.id = gt.target_id").Where("gt.group_id=?", gid).Order("targets.id").Scan(&ts).Error
	return ts, err
}
