package handlers

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// Build info injected from main (ldflags).
var (
	AppVersion = "dev"
	AppGitHash = "unknown"
)

// SetBuildInfo lets main push version/git hash from ldflags.
func SetBuildInfo(version, gitHash string) {
	if version != "" {
		AppVersion = version
	}
	if gitHash != "" {
		AppGitHash = gitHash
	}
}

func HelpHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"/":                       "redirect to swagger docs",
		"/api-docs/*":             "swagger ui",
		"/help":                   "GET this list",
		"/version":                "GET build version / git hash",
		"/livez|/healthz|/health": "GET liveness (LIVE_MODE / LIVE_DELAY)",
		"/readyz|/ready":          "GET readiness (READY_MODE / READY_DELAY)",
		"/startupz|/startup":      "GET startup latch (STARTUP_* / boot delay)",
		"/ping":                   "GET PONG",
		"/headers":                "GET request headers",
		"/debug":                  "GET hostname / ip / headers / uri",
		"/metrics":                "GET prometheus metrics",
		"/status/:code":           "GET respond with that http status",
		"/delay/:seconds":         "GET sleep then 200 (MAX_DELAY_SECONDS cap)",
		"/echo":                   "GET/POST echo method, headers, query, body",
		"/a/env":                  "GET env vars (bearer auth)",
		"/a/control/probes":       "GET/PUT probe state (bearer auth)",
		"/a/proxy":                "GET/POST east-west hop (bearer auth; SSRF-sensitive)",
	})
}

func VersionHandler(w http.ResponseWriter, r *http.Request) {
	hostname, _ := os.Hostname()
	writeJSON(w, http.StatusOK, map[string]string{
		"version":  AppVersion,
		"gitHash":  AppGitHash,
		"hostname": hostname,
	})
}

func PingHandler(w http.ResponseWriter, r *http.Request) {
	writeText(w, http.StatusOK, "PONG")
}

func HeadersHandler(w http.ResponseWriter, r *http.Request) {
	headers := make(map[string]string)
	for key, values := range r.Header {
		headers[key] = values[0]
	}
	writeJSON(w, http.StatusOK, headers)
}

func EnvHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, GetEnvironmentVariables())
}

func DebugHandler(w http.ResponseWriter, r *http.Request) {
	hostname, _ := os.Hostname()
	writeJSON(w, http.StatusOK, map[string]any{
		"Hostname":   hostname,
		"SourceIP":   getClientIP(r),
		"UserAgent":  r.Header.Get("User-Agent"),
		"Headers":    r.Header,
		"RequestURI": r.RequestURI,
		"Method":     r.Method,
	})
}

func StatusHandler(w http.ResponseWriter, r *http.Request) {
	code, err := strconv.Atoi(r.PathValue("code"))
	if err != nil || code < 100 || code > 599 {
		writeText(w, http.StatusBadRequest, "code must be an int between 100 and 599")
		return
	}
	writeText(w, code, fmt.Sprintf("status=%d", code))
}

func DelayHandler(w http.ResponseWriter, r *http.Request) {
	raw := r.PathValue("seconds")
	secs, err := strconv.ParseFloat(raw, 64)
	if err != nil || secs < 0 {
		writeText(w, http.StatusBadRequest, "seconds must be a number >= 0")
		return
	}
	requested := secs
	secs = clampDelay(secs)
	time.Sleep(time.Duration(secs * float64(time.Second)))
	writeText(w, http.StatusOK, fmt.Sprintf("delayed=%.3fs requested=%.3fs max=%.0fs", secs, requested, maxDelaySeconds()))
}

func EchoHandler(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20)) // 1MB cap
	headers := make(map[string][]string, len(r.Header))
	for k, v := range r.Header {
		headers[k] = v
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"method":  r.Method,
		"path":    r.URL.Path,
		"query":   r.URL.Query(),
		"headers": headers,
		"body":    string(body),
	})
}

// GetEnvironmentVariables returns a map of all environment variables
func GetEnvironmentVariables() map[string]string {
	envVariables := make(map[string]string)
	for _, e := range os.Environ() {
		pair := strings.SplitN(e, "=", 2)
		if len(pair) == 2 {
			envVariables[pair[0]] = pair[1]
		}
	}
	return envVariables
}

func isTruthy(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "0", "false", "no", "off", "unhealthy", "notready", "not-ready", "not ready":
		return false
	default:
		return true
	}
}

func getClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		return strings.TrimSpace(strings.Split(xff, ",")[0])
	}
	if ip, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return ip
	}
	return r.RemoteAddr
}
