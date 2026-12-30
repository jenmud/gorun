package ui

import (
	"context"
	"slices"
)

// navPage is a link to a page: in the header, or a tab under it for a page that groups others.
type navPage struct {
	Key, Href, Label, Icon string
	Tabs                   []navPage // the pages it groups, shown as tabs under the header
}

// on reports whether active is this page or one it groups.
func (p navPage) on(active string) bool {
	return active != "" && p.Key == active || slices.ContainsFunc(p.Tabs, func(t navPage) bool { return t.Key == active })
}

// storedTab lists the Gorunfiles kept in the database; it is there only when gorun keeps some.
var storedTab = navPage{Key: "gorunfiles", Href: "/gorunfiles", Label: "All Gorunfiles", Icon: "files"}

var (
	livePageLink = navPage{Key: "live", Href: "/", Label: "Live", Icon: "live"}
	runLink      = navPage{Key: "run", Href: "/run", Label: "Run", Icon: "run"}
	historyLink  = navPage{Key: "history", Href: "/history", Label: "History", Icon: "history"}
	statsLink    = navPage{Key: "stats", Href: "/stats", Label: "Stats", Icon: "stats"}
	mapLink      = navPage{Key: "map", Href: "/map", Label: "Map", Icon: "map"}
	setupLink    = navPage{Href: "/config", Label: "Set up", Icon: "setup", Tabs: []navPage{
		{Key: "setup", Href: "/setup", Label: "Get started", Icon: "start"},
		{Key: "config", Href: "/config", Label: "Servers", Icon: "servers"},
		{Key: "tasks", Href: "/tasks", Label: "Tasks", Icon: "tasks"},
		{Key: "bundles", Href: "/bundles", Label: "Bundles", Icon: "bundles"},
		{Key: "schedules", Href: "/schedules", Label: "Schedules", Icon: "schedules"},
		{Key: "catalog", Href: "/catalog", Label: "Library", Icon: "library"},
		{Key: "secrets", Href: "/secrets", Label: "Secrets", Icon: "secrets"},
		{Key: "settings", Href: "/config/settings", Label: "Settings", Icon: "settings"},
		storedTab,
	}}
	checkLink = navPage{Href: "/doctor", Label: "Check", Icon: "check", Tabs: []navPage{
		{Key: "doctor", Href: "/doctor", Label: "Your servers", Icon: "servers"},
		{Key: "lint", Href: "/lint", Label: "Your Gorunfile", Icon: "tasks"},
	}}
	assistantLink = navPage{Key: "assistant", Href: "/assistant", Label: "Assistant", Icon: "assistant"}
	helpPageLink  = navPage{Key: "help", Href: "/help", Label: "Help", Icon: "help"}
)

// pages are the header's links. Without a Gorunfile there is nothing to run, set up or check.
func pages(ctx context.Context) []navPage {
	if noGorunfile(ctx) {
		return []navPage{livePageLink, historyLink, statsLink, assistantLink, helpPageLink}
	}
	return []navPage{livePageLink, runLink, mapLink, historyLink, statsLink, setupLink, checkLink, assistantLink, helpPageLink}
}

// dockPages are the links in a phone's bottom bar, beside its Menu button.
func dockPages(ctx context.Context) []navPage {
	if noGorunfile(ctx) {
		return []navPage{livePageLink, historyLink, statsLink, assistantLink}
	}
	return []navPage{livePageLink, runLink, historyLink, assistantLink}
}

// sectionTabs is the row of tabs to show under the header on page active, if any.
func sectionTabs(ctx context.Context, active string) []navPage {
	for _, p := range pages(ctx) {
		if len(p.Tabs) == 0 || !p.on(active) {
			continue
		}
		if _, ok := storedName(ctx); !ok {
			return slices.DeleteFunc(slices.Clone(p.Tabs), func(t navPage) bool { return t.Key == storedTab.Key })
		}
		return p.Tabs
	}
	return nil
}
