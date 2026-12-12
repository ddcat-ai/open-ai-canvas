package app

import (
	"testing"
	"yingce/backend/internal/model"
)

func TestKeyProxyIndependence(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	svc, _ := newChannelModelTestService(t)
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	def := "socks5h://127.0.0.1:1080"
	other := "http://127.0.0.1:9000"
	req := ChannelWebsiteRequest{Name: "fixture", BaseURL: "http://127.0.0.1:18486/v1", APIFormat: "openai", ProxyURL: def}
	site, err := svc.SaveAdminChannelWebsite(admin, "", req)
	check(err)
	create := func(n string) string {
		c, e := svc.CreateSystemChannel(admin, ChannelRequest{WebsiteID: site.ID, Name: n, APIKey: "fixture-" + n})
		check(e)
		return c.ID
	}
	a, b, c := create("A"), create("B"), create("C")
	get := func(id string) *model.ModelChannel { x, e := svc.adminSystemChannel(id); check(e); return x }
	verify := func(id, proxy, key string) {
		t.Helper()
		x := get(id)
		if x.WebsiteID != site.ID || x.ProxyURL != proxy || x.APIKey != "fixture-"+key {
			t.Fatal("membership, proxy or credential changed", id)
		}
	}
	edit := func(id, p string) {
		t.Helper()
		_, e := svc.UpdateSystemChannel(admin, id, ChannelRequest{ExpectedUpdatedAt: get(id).UpdatedAt, ProxyURL: &p})
		check(e)
	}
	verify(a, def, "A")
	stale := get(a).UpdatedAt
	edit(a, "")
	edit(b, other)
	verify(a, "", "A")
	verify(b, other, "B")
	verify(c, def, "C")
	if _, e := svc.UpdateSystemChannel(admin, a, ChannelRequest{ExpectedUpdatedAt: stale, ProxyURL: &def}); e == nil {
		t.Fatal("accepted stale edit")
	}

	edit(a, other)
	verify(a, other, "A")
	edit(a, "")
	verify(a, "", "A")
	verify(b, other, "B")
	verify(c, def, "C")
	sites, e := svc.AdminChannelWebsites(admin)
	check(e)
	if len(sites) != 1 || sites[0].KeyCount != 3 {
		t.Fatal("unexpected split")
	}
}
