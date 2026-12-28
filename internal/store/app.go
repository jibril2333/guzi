package store

import (
	"context"
	"strconv"
	"time"
)

// appLink opens the iOS app. What follows is the path of a page, as after the
// #/ in the address of the site.
const appLink = "guzi://"

const appUntilKey = "app_until"

// SetAppUntil notes until when the app can be opened. Of several phones the one
// where it is the longest counts.
func (s *Store) SetAppUntil(ctx context.Context, until time.Time) error {
	if !until.After(s.appUntil(ctx)) {
		return nil
	}
	return s.SetMeta(ctx, appUntilKey, strconv.FormatInt(until.Unix(), 10))
}

func (s *Store) appUntil(ctx context.Context) time.Time {
	n, _ := strconv.ParseInt(s.Meta(ctx, appUntilKey), 10, 64)
	return time.Unix(n, 0)
}

// Links returns what a notification opens for a page of the site, such as "t/7".
// Nobody can tell the sender whether the phone has the app, so the app tells the
// site: while it can be opened the link leads into it, and web is the page for
// where it is not. Otherwise the link is the page and web is empty.
func (s *Store) Links(ctx context.Context, now time.Time, page string) (link, web string) {
	return s.LinksFrom(ctx, now, s.Settings(ctx).SiteURL, page)
}

// LinksFrom is Links for a site address that is not stored.
func (s *Store) LinksFrom(ctx context.Context, now time.Time, site, page string) (link, web string) {
	if site != "" && page != "" {
		site += "/#/" + page
	}
	if now.Before(s.appUntil(ctx)) {
		return appLink + page, site
	}
	return site, ""
}
