package main

import "testing"

func TestPersonNameFromLocal(t *testing.T) {
	cases := map[string]string{
		"jane.doe":       "Jane Doe",
		"john-smith":     "John Smith",
		"jean_martin":    "Jean Martin",
		"marie.laurent":  "Marie Laurent",
		"info":           "",
		"j.doe":          "",
		"sales.team":     "",
		"jane":           "",
		"jane.doe+promo": "Jane Doe",
	}
	for local, want := range cases {
		if got := personNameFromLocal(local); got != want {
			t.Errorf("personNameFromLocal(%q) = %q, want %q", local, got, want)
		}
	}
	if got := personNameFromEmail("Jane.Doe@Acme.example"); got != "Jane Doe" {
		t.Errorf("personNameFromEmail = %q", got)
	}
}

func TestLocalMatchesName(t *testing.T) {
	for _, tc := range []struct {
		local, name string
		want        bool
	}{
		{"jane.doe", "Jane Doe", true},
		{"janedoe", "Jane Doe", true},
		{"jdoe", "Jane Doe", true},
		{"jdoe", "Jane Marie Doe", true},
		{"jane", "Jane Doe", true},
		{"jane.doe", "John Smith", false},
		{"info", "Jane Doe", false},
	} {
		if got := localMatchesName(tc.local, tc.name); got != tc.want {
			t.Errorf("localMatchesName(%q, %q) = %v, want %v", tc.local, tc.name, got, tc.want)
		}
	}
}

func TestPatternHintsLearnDomainConvention(t *testing.T) {
	leads := []*Lead{{
		Email: "jane.doe@acme.com", Local: "jane.doe", Domain: "acme.com",
		IsPersonal: true, PersonName: "Jane Doe",
	}}
	hints := patternHintsFromLeads(leads)
	if len(hints["acme.com"]) == 0 || hints["acme.com"][0] != "first.last" {
		t.Fatalf("did not learn first.last: %v", hints)
	}
	ordered := generateEmailPatternsPreferred("John Smith", "acme.com", hints["acme.com"])
	if len(ordered) == 0 || ordered[0] != "john.smith@acme.com" {
		t.Fatalf("learned pattern not preferred: %v", ordered)
	}

	leads = []*Lead{{
		Email: "jsmith@acme.com", Local: "jsmith", Domain: "acme.com",
		IsPersonal: true, PersonName: "John Smith",
	}}
	hints = patternHintsFromLeads(leads)
	ordered = generateEmailPatternsPreferred("Jane Doe", "acme.com", hints["acme.com"])
	if len(ordered) == 0 || ordered[0] != "jdoe@acme.com" {
		t.Fatalf("learned flast pattern not preferred: %v", ordered)
	}
}

func TestAttachPeopleToLeads(t *testing.T) {
	leads := []*Lead{
		{Email: "jane.doe@acme.com", Local: "jane.doe", IsPersonal: true},
		{Email: "bob@acme.com", Local: "bob", IsPersonal: true},
	}
	people := []PersonCandidate{
		{Name: "Jane Doe", Role: "Owner"},
		{Name: "Robert Jones", Role: "Sales"},
	}
	if n := attachPeopleToLeads(people, leads); n != 1 {
		t.Fatalf("attached %d leads, want 1", n)
	}
	if leads[0].PersonName != "Jane Doe" || leads[0].PersonRole != "Owner" {
		t.Fatalf("wrong attachment: %+v", leads[0])
	}
	if leads[1].PersonName != "" {
		t.Fatalf("misattributed name: %+v", leads[1])
	}
}
