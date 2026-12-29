package models

import (
	"errors"
	"net/url"
	"strings"

	"gopkg.in/check.v1"
	"gorm.io/gorm"
)

func clearReadKeys() {
	db.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&ReadKey{})
}

func newReadKey(ch *check.C, uid int64) (string, ReadKey) {
	code := NewReadCode()
	ch.Assert(UseReadCode(uid, code), check.IsNil)
	k, err := LatestReadKey(uid)
	ch.Assert(err, check.IsNil)
	return code, k
}

func (s *ModelsSuite) TestReadCode(ch *check.C) {
	defer clearReadKeys()
	_, err := LatestReadKey(1)
	ch.Assert(errors.Is(err, ErrNoReadKey), check.Equals, true)

	code, k := newReadKey(ch, 1)
	ch.Assert(code, check.Matches, `([A-Z2-7]{4}-){6}[A-Z2-7]{4}`)
	ch.Assert(k.CreatedDate.IsZero(), check.Equals, false)
	want := url.Values{"password": {`Zażółć, "gęślą"`}, "password_2": {"a", "b"}}
	sealed, err := k.seal(7, "jan@example.com", want)
	ch.Assert(err, check.IsNil)

	// However the code is typed
	for _, typed := range []string{code, strings.ToLower(code), " " + strings.ReplaceAll(code, "-", " ") + "\n", strings.ReplaceAll(code, "-", "")} {
		got, err := openSealed(typed, 7, "jan@example.com", sealed)
		ch.Assert(err, check.IsNil)
		ch.Assert(got, check.DeepEquals, want)
	}
	other, _ := newReadKey(ch, 1)
	for _, wrong := range []string{"", "x", other, code[:len(code)-1], code + "A", "ąę"} {
		_, err := openSealed(wrong, 7, "jan@example.com", sealed)
		ch.Assert(errors.Is(err, ErrReadCode), check.Equals, true, check.Commentf(wrong))
	}
}

// What is stored for one recipient can't be passed off as somebody else's.
func (s *ModelsSuite) TestSealedPasswordsBelongToARecipient(ch *check.C) {
	defer clearReadKeys()
	code, k := newReadKey(ch, 1)
	sealed, err := k.seal(7, "jan@example.com", url.Values{"password": {"tajne"}})
	ch.Assert(err, check.IsNil)
	_, err = openSealed(code, 8, "jan@example.com", sealed)
	ch.Assert(err, check.NotNil)
	_, err = openSealed(code, 7, "anna@example.com", sealed)
	ch.Assert(err, check.NotNil)
}

func (s *ModelsSuite) TestTheReadCodeIsNotStored(ch *check.C) {
	defer clearReadKeys()
	code, k := newReadKey(ch, 1)
	ch.Assert(strings.Contains(k.PublicKey, strings.ReplaceAll(code, "-", "")), check.Equals, false)
	columns := []string{}
	ch.Assert(db.Raw("select name from pragma_table_info('read_keys')").Scan(&columns).Error, check.IsNil)
	ch.Assert(columns, check.DeepEquals, []string{"id", "user_id", "public_key", "created_date"})
}

func (s *ModelsSuite) TestReadCodesBelongToUsers(ch *check.C) {
	defer clearReadKeys()
	u := User{Username: "reader", ApiKey: "reader", RoleID: 2}
	ch.Assert(PutUser(&u), check.IsNil)
	newReadKey(ch, u.Id)
	_, err := LatestReadKey(1)
	ch.Assert(errors.Is(err, ErrNoReadKey), check.Equals, true)
	ch.Assert(DeleteUser(u.Id), check.IsNil)
	_, err = LatestReadKey(u.Id)
	ch.Assert(errors.Is(err, ErrNoReadKey), check.Equals, true)
}

func (s *ModelsSuite) TestOnlyReadCodesAreUsed(ch *check.C) {
	defer clearReadKeys()
	for _, wrong := range []string{"", "abc", "haslo-haslo-haslo-haslo-0189", strings.Repeat("1", 28), strings.Repeat("ż", 28)} {
		ch.Assert(UseReadCode(1, wrong), check.Equals, ErrReadCode, check.Commentf(wrong))
	}
	NewReadCode()
	_, err := LatestReadKey(1)
	ch.Assert(errors.Is(err, ErrNoReadKey), check.Equals, true)
}
