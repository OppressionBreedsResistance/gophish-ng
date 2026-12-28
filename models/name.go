package models

import (
	"gorm.io/gorm"
)

// NameInUseError is returned when something is given a name that another one
// of the same kind has. Campaigns refer to them by name, so the wrong one
// could be used.
type NameInUseError struct {
	kind string
}

func (e NameInUseError) Error() string {
	return e.kind + " name already in use"
}

// checkName returns a NameInUseError if another row of the user has the name.
// Rows that share a name since before this was checked can still be saved. It
// has to run in the transaction that saves the row.
func checkName(tx *gorm.DB, table, kind string, uid, id int64, name string) error {
	if id != 0 {
		var same int64
		if err := tx.Table(table).Where("id=? and name=?", id, name).Count(&same).Error; err != nil {
			return err
		}
		if same > 0 {
			return nil
		}
	}
	var others int64
	if err := tx.Table(table).Where("user_id=? and name=? and id<>?", uid, name, id).Count(&others).Error; err != nil {
		return err
	}
	if others > 0 {
		return NameInUseError{kind}
	}
	return nil
}
