package models

import (
	check "gopkg.in/check.v1"
)

// A mistake in the URL used to show up only when nothing could be sent.
func (s *ModelsSuite) TestCampaignURLIsChecked(ch *check.C) {
	c := s.createCampaignDependencies(ch)
	saved := s.createCampaign(ch)
	for url, ok := range map[string]bool{
		"https://portal.example/login?l=1":          true,
		"http://localhost:8080":                     true,
		"https://example.com/{{.Email}}/{{.Phone}}": true,
		"https://{{.LastName}}.example.com":         true,
		"":                                          true, // the panel asks for one, the API doesn't
		"https://example.com/{{.Frist}}":            false,
		"https://example.com/{{.RId}}":              false,
		"https://example.com/{{.FirstName":          false,
		"portal.example":                            false,
		"/login":                                    false,
		"ftp://portal.example":                      false,
		"https://":                                  false,
		"https://exa mple.com/":                     false,
	} {
		c.URL = url
		if err := c.Validate(); (err == nil) != ok {
			ch.Errorf("%q: %v", url, err)
		}
		if url != "" {
			u := url
			if err := UpdateCampaign(saved.Id, 1, CampaignUpdate{URL: &u}); (err == nil) != ok {
				ch.Errorf("editing to %q: %v", url, err)
			}
		}
	}
}

// Addresses that differ in letter case reach the same mailbox.
func (s *ModelsSuite) TestOneEmailPerMailbox(ch *check.C) {
	c := s.createCampaignDependencies(ch)
	more := Group{Name: "More", UserId: 1, Targets: people("TEST1@example.com", "New@example.com")}
	ch.Assert(PostGroup(&more), check.IsNil)
	c.Groups = append(c.Groups, more)
	ch.Assert(PostCampaign(&c, 1), check.IsNil)
	ch.Assert(c.Results, check.HasLen, 5)

	late := Group{Name: "Late", UserId: 1, Targets: people("new@Example.com", "Test2@example.com", "late@example.com", "LATE@example.com")}
	ch.Assert(PostGroup(&late), check.IsNil)
	ch.Assert(UpdateCampaign(c.Id, 1, CampaignUpdate{AddGroups: []Group{{Name: "Late"}}}), check.IsNil)
	got, err := GetCampaign(c.Id, 1)
	ch.Assert(err, check.IsNil)
	ch.Assert(got.Results, check.HasLen, 6)
}
