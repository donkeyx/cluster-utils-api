package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/donkeyx/cluster-utils-api/handlers"
	"github.com/donkeyx/cluster-utils-api/otelsetup"
	"github.com/donkeyx/cluster-utils-api/routes"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// Set via -ldflags at build time (see Makefile).
var (
	Version = "dev"
	GitHash = "unknown"
)

var securityToken string

func main() {
	logger := setupLogger()

	handlers.SetBuildInfo(Version, GitHash)
	handlers.InitProbesFromEnv()

	ctx := context.Background()
	otelShutdown, err := otelsetup.Init(ctx, "cluster-utils-api", Version, logger)
	if err != nil {
		logger.Error("otel init failed", "error", err)
		os.Exit(1)
	}
	defer func() {
		shCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := otelShutdown(shCtx); err != nil {
			logger.Warn("otel shutdown", "error", err)
		}
	}()

	port := getEnvOrDefault("PORT", 8080)

	if t := os.Getenv("AUTH_TOKEN"); t != "" {
		securityToken = t
	} else {
		securityToken = generateRandomToken(32)
	}

	handler := routes.Handler(logger, securityToken, Version)
	handler = otelhttp.NewHandler(handler, "cluster-utils-api", otelhttp.WithFilter(otelPathFilter))

	logger.Info("App started",
		"port", port,
		"version", Version,
		"gitHash", GitHash,
	)
	logger.Info("auth token for /a/* endpoints (Authorization: Bearer <token>)",
		"token", securityToken,
		"header", "Authorization: Bearer "+securityToken,
	)
	logger.Info("example curl with auth",
		"env", getCurlCommand(port, securityToken),
		"probes", fmt.Sprintf("curl -sS -H 'Authorization: Bearer %s' http://localhost:%d/a/control/probes | jq", securityToken, port),
	)
	if h, s := os.Getenv("SWAGGER_HOST"), os.Getenv("SWAGGER_SCHEME"); h != "" || s != "" {
		logger.Info("swagger public URL override (Try-it-out)",
			"SWAGGER_HOST", h,
			"SWAGGER_SCHEME", s,
			"note", "query ?host=&scheme= still wins per request",
		)
	}

	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", port),
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func generateRandomToken(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand failed: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func getCurlCommand(port int, securityToken string) string {
	return fmt.Sprintf("curl -H 'Authorization: Bearer %s' http://localhost:%d/a/env | jq", securityToken, port)
}

func setupLogger() *slog.Logger {
	level := slog.LevelInfo
	switch strings.ToLower(strings.TrimSpace(os.Getenv("LOG_LEVEL"))) {
	case "debug":
		level = slog.LevelDebug
	case "warn", "warning":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	h := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: level,
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			switch a.Key {
			case slog.TimeKey:
				a.Key = "timestamp"
				if t, ok := a.Value.Any().(time.Time); ok {
					a.Value = slog.StringValue(t.Format(time.RFC3339Nano))
				}
			case slog.LevelKey:
				a.Value = slog.StringValue(strings.ToLower(a.Value.String()))
			case slog.MessageKey:
				a.Key = "msg"
			}
			return a
		},
	})
	logger := slog.New(h)
	slog.SetDefault(logger)
	return logger
}

func getEnvOrDefault(key string, defaultValue int) int {
	if value, exists := os.LookupEnv(key); exists {
		if intValue, err := strconv.Atoi(value); err == nil {
			return intValue
		}
	}
	return defaultValue
}

func otelPathFilter(r *http.Request) bool {
	if os.Getenv("OTEL_TRACE_PROBES") == "true" {
		return true
	}
	switch r.URL.Path {
	case "/livez", "/readyz", "/startupz",
		"/health", "/healthz", "/ready", "/startup",
		"/metrics", "/ping":
		return false
	default:
		return true
	}
}
