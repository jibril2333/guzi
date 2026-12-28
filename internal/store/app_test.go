package store

import (
	"path/filepath"
	"testing"
	"time"
)

func TestLinks(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "guzi.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := t.Context()
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	want := func(what, page, link, web string) {
		t.Helper()
		if l, w := s.Links(ctx, now, page); l != link || w != web {
			t.Errorf("%s: %q, %q, want %q, %q", what, l, w, link, web)
		}
	}
	tell := func(until time.Time) {
		t.Helper()
		if err := s.SetAppUntil(ctx, until); err != nil {
			t.Fatal(err)
		}
	}

	want("nothing known", "t/7", "", "")
	set := s.Settings(ctx)
	set.SiteURL = "https://guzi.example.com"
	if err := s.SaveSettings(ctx, set); err != nil {
		t.Fatal(err)
	}
	want("without the app", "t/7", "https://guzi.example.com/#/t/7", "")
	want("the site itself", "", "https://guzi.example.com", "")

	tell(now.Add(48 * time.Hour))
	tell(now.Add(-time.Hour)) // an older copy on another phone
	want("with the app", "t/7", "guzi://t/7", "https://guzi.example.com/#/t/7")
	want("the app itself", "", "guzi://", "https://guzi.example.com")
	now = now.Add(48 * time.Hour)
	want("signature expired", "t/7", "https://guzi.example.com/#/t/7", "")
}
