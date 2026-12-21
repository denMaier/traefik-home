package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// Route is the subset of a Traefik HTTP router the homepage cares about
type Route struct {
	Domain   string   `json:"domain"`
	Aliases  []string `json:"aliases,omitempty"`
	Upstream string   `json:"upstream,omitempty"`
	Router   string   `json:"router,omitempty"`
	Provider string   `json:"provider,omitempty"`
	Disabled bool     `json:"disabled,omitempty"`
}

// traefikRouter mirrors the fields read from /api/http/routers
type traefikRouter struct {
	Name        string   `json:"name"`
	Rule        string   `json:"rule"`
	Service     string   `json:"service"`
	Provider    string   `json:"provider"`
	Status      string   `json:"status"`
	EntryPoints []string `json:"entryPoints"`
	TLS         any      `json:"tls"`
}

type RouteSource struct {
	apiURL string
	client *http.Client

	mu       sync.RWMutex
	routes   []Route
	lastSync time.Time
	lastErr  error
}

func NewRouteSource(apiURL string) *RouteSource {
	return &RouteSource{
		apiURL: strings.TrimRight(strings.TrimSpace(apiURL), "/"),
		client: &http.Client{Timeout: 10 * time.Second},
	}
}

// Run polls Traefik until the process exits
func (s *RouteSource) Run(interval time.Duration) {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	for {
		if err := s.Sync(); err != nil {
			log.Printf("[home] route sync failed: %v", err)
		}
		time.Sleep(interval)
	}
}

func (s *RouteSource) Sync() error {
	routes, err := s.fetch()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastErr = err
	if err != nil {
		return err
	}
	s.routes = routes
	s.lastSync = time.Now()
	return nil
}

func (s *RouteSource) fetch() ([]Route, error) {
	if s.apiURL == "" {
		return nil, fmt.Errorf("traefik API URL is not configured")
	}
	var all []traefikRouter
	page := "1"
	for range 100 {
		endpoint := fmt.Sprintf("%s/api/http/routers?per_page=100&page=%s", s.apiURL, url.QueryEscape(page))
		req, err := http.NewRequest(http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		resp, err := s.client.Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return nil, fmt.Errorf("traefik returned %s", resp.Status)
		}
		var batch []traefikRouter
		err = json.NewDecoder(resp.Body).Decode(&batch)
		nextPage := strings.TrimSpace(resp.Header.Get("X-Next-Page"))
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("decoding routers: %w", err)
		}
		all = append(all, batch...)
		if nextPage == "" || nextPage == page || len(batch) == 0 {
			break
		}
		page = nextPage
	}
	return parseTraefikRouters(all), nil
}

func parseTraefikRouters(routers []traefikRouter) []Route {
	type candidate struct {
		route Route
		score int
	}
	byDomain := map[string]candidate{}

	for _, tr := range routers {
		if isInternalRouter(tr) || strings.EqualFold(tr.Status, "disabled") {
			continue
		}
		var hosts []string
		seenHost := map[string]bool{}
		for _, h := range extractHosts(tr.Rule) {
			h = strings.ToLower(strings.TrimSpace(h))
			if !isLinkableDomain(h) || seenHost[h] {
				continue
			}
			seenHost[h] = true
			hosts = append(hosts, h)
		}
		if len(hosts) == 0 {
			continue
		}

		domain := hosts[0]
		var aliases []string
		if len(hosts) > 1 {
			aliases = hosts[1:]
		}
		score := routerScore(tr)

		r := Route{
			Domain:   domain,
			Aliases:  aliases,
			Upstream: tr.Service,
			Router:   tr.Name,
			Provider: tr.Provider,
		}
		if prev, ok := byDomain[domain]; ok {
			mergedAliases := mergeStrings(prev.route.Aliases, r.Aliases)
			if score > prev.score {
				r.Aliases = mergedAliases
				byDomain[domain] = candidate{route: r, score: score}
			} else {
				prev.route.Aliases = mergedAliases
				byDomain[domain] = prev
			}
			continue
		}
		byDomain[domain] = candidate{route: r, score: score}
	}

	routes := make([]Route, 0, len(byDomain))
	for _, c := range byDomain {
		routes = append(routes, c.route)
	}
	sort.Slice(routes, func(i, j int) bool { return routes[i].Domain < routes[j].Domain })
	return routes
}

func isInternalRouter(r traefikRouter) bool {
	return strings.EqualFold(r.Provider, "internal") || strings.HasSuffix(strings.ToLower(r.Name), "@internal")
}

// routerScore prefers TLS routers without PathPrefix sub-matching when multiple
// routers share the same Host(...) domain (e.g. HTTP redirect + HTTPS router).
func routerScore(r traefikRouter) int {
	score := 0
	if r.TLS != nil {
		score += 4
	}
	if !strings.Contains(r.Rule, "PathPrefix(") && !strings.Contains(r.Rule, "Path(") && !strings.Contains(r.Rule, "PathRegexp(") {
		score += 2
	}
	if strings.EqualFold(r.Status, "enabled") {
		score++
	}
	return score
}

func mergeStrings(a, b []string) []string {
	if len(a) == 0 && len(b) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, list := range [][]string{a, b} {
		for _, v := range list {
			if v != "" && !seen[v] {
				seen[v] = true
				out = append(out, v)
			}
		}
	}
	return out
}

// extractHosts returns all non-negated Host(...) domain arguments from a Traefik rule.
// Supports Traefik v3 `Host(`a`) || Host(`b`)` and v2 `Host(`a`, `b`)` syntax,
// while ignoring `!Host(...)` and `HostRegexp(...)`.
func extractHosts(rule string) []string {
	var hosts []string
	n := len(rule)
	for i := 0; i < n; {
		// Skip quoted strings outside Host(...) so literal text cannot match
		if rule[i] == '`' || rule[i] == '"' {
			q := rule[i]
			i++
			for i < n && rule[i] != q {
				if q == '"' && rule[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				i++
			}
			if i < n {
				i++
			}
			continue
		}
		if i+5 <= n && strings.EqualFold(rule[i:i+4], "Host") && rule[i+4] == '(' {
			// Ensure Host is not part of a longer identifier like MyHost(
			if i > 0 && isIdentChar(rule[i-1]) {
				i++
				continue
			}
			// Check for preceding negation `!`
			j := i - 1
			for j >= 0 && (rule[j] == ' ' || rule[j] == '\t') {
				j--
			}
			negated := j >= 0 && rule[j] == '!'

			// Parse arguments until matching ')'
			i += 5
			for i < n && rule[i] != ')' {
				if rule[i] == '`' || rule[i] == '"' {
					q := rule[i]
					i++
					start := i
					for i < n && rule[i] != q {
						if q == '"' && rule[i] == '\\' && i+1 < n {
							i += 2
							continue
						}
						i++
					}
					if !negated && i > start {
						hosts = append(hosts, rule[start:i])
					}
					if i < n {
						i++
					}
					continue
				}
				i++
			}
			if i < n {
				i++ // consume ')'
			}
			continue
		}
		i++
	}
	return hosts
}

func isIdentChar(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '_'
}

// isLinkableDomain filters out rules a browser cannot open directly, like wildcards
func isLinkableDomain(d string) bool {
	if d == "" || strings.ContainsAny(d, "*/ ") {
		return false
	}
	host := d
	if h, _, err := net.SplitHostPort(d); err == nil {
		host = h
	}
	return net.ParseIP(host) == nil
}

func (s *RouteSource) Routes() []Route {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]Route(nil), s.routes...)
}

func (s *RouteSource) Status() (time.Time, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lastSync, s.lastErr
}
