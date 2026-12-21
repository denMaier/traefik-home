package main

import (
	"context"
	"embed"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

//go:embed web
var webFS embed.FS

func main() {
	dataDir := flag.String("data", envOr("DATA_DIR", "./data"), "directory for config.json, users.json and accounts.json")
	listenAddr := flag.String("listen", os.Getenv("LISTEN_ADDR"), "HTTP listen address (overrides config.json)")
	traefikAPI := flag.String("traefik-api", envOr("TRAEFIK_API_URL", "http://127.0.0.1:8080"), "Traefik API base URL")
	syncInterval := flag.Duration("sync-interval", envDuration("SYNC_INTERVAL", 30*time.Second), "Traefik router polling interval")
	flag.Parse()

	cfg, err := LoadConfig(*dataDir)
	if err != nil {
		log.Fatalf("[home] loading config: %v", err)
	}
	if err := seedConfigFromEnv(cfg); err != nil {
		log.Fatalf("[home] seeding config from env: %v", err)
	}

	users, err := LoadUserStore(*dataDir)
	if err != nil {
		log.Fatalf("[home] loading users: %v", err)
	}
	accounts, err := LoadAccountStore(*dataDir)
	if err != nil {
		log.Fatalf("[home] loading accounts: %v", err)
	}

	routes := NewRouteSource(*traefikAPI)
	go routes.Run(*syncInterval)

	app := &App{
		cfg:       cfg,
		users:     users,
		accounts:  accounts,
		routes:    routes,
		auth:      NewAuthenticator(cfg),
		ipLimit:   newLimiter(10, 15*time.Minute),
		userLimit: newLimiter(5, 15*time.Minute),
	}

	addr := firstNonEmpty(strings.TrimSpace(*listenAddr), cfg.Get().ListenAddr, "127.0.0.1:8099")
	homeMux := http.NewServeMux()
	app.RegisterHomepage(homeMux)
	homeSrv := &http.Server{
		Addr:              addr,
		Handler:           securityHeaders(homeMux),
		ReadHeaderTimeout: 10 * time.Second,
	}

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		log.Printf("[home] listening on %s (traefik API: %s)", homeSrv.Addr, *traefikAPI)
		if err := homeSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("[home] server failed: %v", err)
		}
	}()

	<-sig
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	homeSrv.Shutdown(ctx)
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envDuration(key string, fallback time.Duration) time.Duration {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return fallback
}

// seedConfigFromEnv populates empty bootstrap fields on first run without
// overwriting existing settings persisted in config.json.
func seedConfigFromEnv(cfg *Config) error {
	s := cfg.Get()
	pub := strings.TrimRight(strings.TrimSpace(os.Getenv("PUBLIC_URL")), "/")
	issuer := strings.TrimSpace(os.Getenv("OIDC_ISSUER"))
	clientID := strings.TrimSpace(os.Getenv("OIDC_CLIENT_ID"))
	clientSecret := strings.TrimSpace(os.Getenv("OIDC_CLIENT_SECRET"))
	adminGroup := strings.TrimSpace(os.Getenv("ADMIN_GROUP"))

	need := (s.PublicURL == "" && pub != "") ||
		(s.OIDC.Issuer == "" && issuer != "") ||
		(s.OIDC.ClientID == "" && clientID != "") ||
		(s.OIDC.ClientSecret == "" && clientSecret != "") ||
		(adminGroup != "" && s.AdminGroup == "home_admins" && !s.OIDCReady())
	if !need {
		return nil
	}
	return cfg.Update(func(s *Settings) {
		if s.PublicURL == "" && pub != "" {
			s.PublicURL = pub
		}
		if s.OIDC.Issuer == "" && issuer != "" {
			s.OIDC.Issuer = issuer
		}
		if s.OIDC.ClientID == "" && clientID != "" {
			s.OIDC.ClientID = clientID
		}
		if s.OIDC.ClientSecret == "" && clientSecret != "" {
			s.OIDC.ClientSecret = clientSecret
		}
		if adminGroup != "" && s.AdminGroup == "home_admins" {
			s.AdminGroup = adminGroup
		}
	})
}
