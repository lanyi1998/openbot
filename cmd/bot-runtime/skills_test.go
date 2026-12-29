package main

import (
	"slices"
	"testing"

	"project/internal/skills"
)

func TestUserSkillPrecedence(t *testing.T) {
	private, user, shared := privateSkills, userSkills, sharedSkills
	t.Cleanup(func() {
		privateSkills, userSkills, sharedSkills = private, user, shared
	})
	privateSkills = skills.Store{Path: t.TempDir()}
	userSkills = skills.Store{Path: t.TempDir()}
	sharedSkills = skills.Store{Path: t.TempDir()}

	for _, entry := range []struct {
		store skills.Store
		name  string
		text  string
	}{
		{privateSkills, "report", "private report"},
		{userSkills, "report", "user report"},
		{sharedSkills, "format", "shared format"},
		{sharedSkills, "search", "shared search"},
	} {
		if err := entry.store.Save(entry.name, entry.text); err != nil {
			t.Fatal(err)
		}
	}
	if err := saveSkill("shared", "format", "override"); err != skills.ErrInvalid {
		t.Fatalf("unexpected shared write result: %v", err)
	}
	if err := saveSkill("user", "format", "user format"); err != nil {
		t.Fatal(err)
	}
	want := []string{"report (private):\nprivate report", "format (user):\nuser format", "search (shared):\nshared search"}
	if got := loadSkills(); !slices.Equal(got, want) {
		t.Fatalf("unexpected Skills: %q", got)
	}
}
