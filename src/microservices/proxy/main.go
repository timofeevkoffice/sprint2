package main

import (
	"io"
	"log"
	"math/rand"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type config struct {
	port                  string
	monolithURL           string
	moviesServiceURL      string
	eventsServiceURL      string
	gradualMigration      bool
	moviesMigrationPercent int
}

func main() {
	rand.Seed(time.Now().UnixNano())

	cfg := loadConfig()

	monolithProxy := newReverseProxy(cfg.monolithURL)
	moviesProxy := newReverseProxy(cfg.moviesServiceURL)
	eventsProxy := newReverseProxy(cfg.eventsServiceURL)

	mux := http.NewServeMux()
	mux.HandleFunc("/health", healthHandler)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path

		switch {
		case strings.HasPrefix(path, "/api/events"):
			eventsProxy.ServeHTTP(w, r)
		case strings.HasPrefix(path, "/api/movies"):
			if shouldRouteToMovies(cfg) {
				moviesProxy.ServeHTTP(w, r)
			} else {
				monolithProxy.ServeHTTP(w, r)
			}
		default:
			monolithProxy.ServeHTTP(w, r)
		}
	})

	log.Printf("Starting Strangler Fig proxy on port %s", cfg.port)
	log.Printf("Gradual migration: %v, movies migration percent: %d", cfg.gradualMigration, cfg.moviesMigrationPercent)
	log.Fatal(http.ListenAndServe(":"+cfg.port, mux))
}

func loadConfig() config {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8000"
	}

	gradualMigration := strings.EqualFold(os.Getenv("GRADUAL_MIGRATION"), "true")
	migrationPercent := 0
	if percentStr := os.Getenv("MOVIES_MIGRATION_PERCENT"); percentStr != "" {
		if percent, err := strconv.Atoi(percentStr); err == nil {
			migrationPercent = percent
		}
	}

	return config{
		port:                   port,
		monolithURL:            envOrDefault("MONOLITH_URL", "http://localhost:8080"),
		moviesServiceURL:       envOrDefault("MOVIES_SERVICE_URL", "http://localhost:8081"),
		eventsServiceURL:       envOrDefault("EVENTS_SERVICE_URL", "http://localhost:8082"),
		gradualMigration:       gradualMigration,
		moviesMigrationPercent: migrationPercent,
	}
}

func envOrDefault(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func shouldRouteToMovies(cfg config) bool {
	if !cfg.gradualMigration {
		return false
	}
	if cfg.moviesMigrationPercent >= 100 {
		return true
	}
	if cfg.moviesMigrationPercent <= 0 {
		return false
	}
	return rand.Intn(100) < cfg.moviesMigrationPercent
}

func newReverseProxy(targetURL string) *httputil.ReverseProxy {
	target, err := url.Parse(targetURL)
	if err != nil {
		log.Fatalf("Invalid target URL %s: %v", targetURL, err)
	}

	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		log.Printf("Proxy error for %s %s: %v", r.Method, r.URL.Path, err)
		http.Error(w, "Bad Gateway", http.StatusBadGateway)
	}
	proxy.ModifyResponse = func(resp *http.Response) error {
		resp.Header.Del("Access-Control-Allow-Origin")
		return nil
	}

	originalDirector := proxy.Director
	proxy.Director = func(req *http.Request) {
		originalDirector(req)
		req.Host = target.Host
	}

	return proxy
}

func healthHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	io.WriteString(w, "Strangler Fig Proxy is healthy")
}
