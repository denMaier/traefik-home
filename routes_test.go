package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	homecore "github.com/denMaier/home-core"
)

func TestExtractHosts(t *testing.T) {
	cases := []struct {
		rule string
		want []string
	}{
		{"Host(`jellyfin.example.com`)", []string{"jellyfin.example.com"}},
		{"Host(`a.example.com`) || Host(`b.example.com`)", []string{"a.example.com", "b.example.com"}},
		{"Host(`a.example.com`, `b.example.com`)", []string{"a.example.com", "b.example.com"}},
		{"(Host(`app.example.com`) && PathPrefix(`/api`))", []string{"app.example.com"}},
		{"!Host(`skip.example.com`) && Host(`keep.example.com`)", []string{"keep.example.com"}},
		{"HostRegexp(`{sub:[a-z]+}.example.com`)", nil},
		{"PathPrefix(`/health`)", nil},
		{"Host(`first.example.com`) && ! Host(`nope.example.com`)", []string{"first.example.com"}},
	}
	for _, tc := range cases {
		got := extractHosts(tc.rule)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("extractHosts(%q) = %v, want %v", tc.rule, got, tc.want)
		}
	}
}

func TestParseTraefikRouters(t *testing.T) {
	in := []traefikRouter{
		{Name: "api@internal", Rule: "Host(`traefik.example.com`)", Provider: "internal", Status: "enabled"},
		{Name: "off@file", Rule: "Host(`off.example.com`)", Provider: "file", Status: "disabled"},
		{Name: "jellyfin-http@file", Rule: "Host(`jellyfin.example.com`)", Service: "noop@internal", Provider: "file", Status: "enabled"},
		{Name: "jellyfin@file", Rule: "Host(`jellyfin.example.com`) || Host(`media.example.com`)", Service: "jellyfin@file", Provider: "file", Status: "enabled", TLS: map[string]any{}},
		{Name: "jellyfin-api@file", Rule: "Host(`jellyfin.example.com`) && PathPrefix(`/api`)", Service: "jellyfin-api@file", Provider: "file", Status: "enabled", TLS: map[string]any{}},
		{Name: "sonarr-media@plugin-traefik-provider", Rule: "Host(`sonarr.example.com`)", Service: "sonarr-media@plugin-traefik-provider", Provider: "plugin-traefik-provider", Status: "enabled", TLS: map[string]any{}},
		{Name: "wildcard@file", Rule: "Host(`*.example.com`)", Service: "wild@file", Provider: "file", Status: "enabled"},
		{Name: "ip@file", Rule: "Host(`10.0.0.5`)", Service: "ip@file", Provider: "file", Status: "enabled"},
	}

	got := parseTraefikRouters(in)
	want := []homecore.Route{
		{
			Domain:   "jellyfin.example.com",
			Aliases:  []string{"media.example.com"},
			Upstream: "jellyfin@file",
			Router:   "jellyfin@file",
			Provider: "file",
		},
		{
			Domain:   "sonarr.example.com",
			Upstream: "sonarr-media@plugin-traefik-provider",
			Router:   "sonarr-media@plugin-traefik-provider",
			Provider: "plugin-traefik-provider",
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseTraefikRouters =\n%#v\nwant\n%#v", got, want)
	}
}

func TestRouteSourcePagination(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/http/routers" {
			http.NotFound(w, r)
			return
		}
		switch r.URL.Query().Get("page") {
		case "", "1":
			w.Header().Set("X-Next-Page", "2")
			json.NewEncoder(w).Encode([]traefikRouter{
				{Name: "a@file", Rule: "Host(`a.example.com`)", Service: "a@file", Provider: "file", Status: "enabled"},
			})
		case "2":
			json.NewEncoder(w).Encode([]traefikRouter{
				{Name: "b@plugin-traefik-provider", Rule: "Host(`b.example.com`)", Service: "b@plugin-traefik-provider", Provider: "plugin-traefik-provider", Status: "enabled"},
			})
		default:
			http.Error(w, "unexpected page", http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	src := NewTraefikRouteSource(srv.URL)
	if err := src.Sync(); err != nil {
		t.Fatalf("Sync: %v", err)
	}
	routes := src.Routes()
	if len(routes) != 2 || routes[0].Domain != "a.example.com" || routes[1].Domain != "b.example.com" {
		t.Fatalf("routes = %+v", routes)
	}
}
