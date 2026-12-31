package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// hop-by-hop headers we never copy outbound
var skipForwardHeaders = map[string]bool{
	"connection":          true,
	"keep-alive":          true,
	"proxy-authenticate":  true,
	"proxy-authorization": true,
	"te":                  true,
	"trailers":            true,
	"transfer-encoding":   true,
	"upgrade":             true,
	"content-length":      true,
	"host":                true,
}

// credentials / session material — not forwarded unless forwardSensitiveHeaders=true
var sensitiveForwardHeaders = map[string]bool{
	"authorization":       true,
	"proxy-authorization": true,
	"cookie":              true,
	"set-cookie":          true,
}

// ProxyRequest is the JSON body for POST /a/proxy.
// North-south hits this pod; we call another URL east-west (auth required — open proxy is SSRF).
type ProxyRequest struct {
	// Absolute URL to call (demo: httpbin echoes method/headers back as JSON)
	// example: https://httpbin.org/get
	URL string `json:"url" example:"https://httpbin.org/get"`
	// HTTP method (default GET)
	// example: GET
	Method string `json:"method,omitempty" example:"GET"`
	// Extra headers to set/override on the outbound request
	// example: {"X-Demo":"from-swagger"}
	Headers map[string]string `json:"headers,omitempty" example:"X-Demo:from-swagger"`
	// Optional body (string; use for JSON text, form, etc.)
	// example: {"hello":"cluster"}
	Body string `json:"body,omitempty" example:"{\"hello\":\"cluster\"}"`
	// Timeout for the outbound call (default 10; capped by MAX_DELAY_SECONDS)
	// example: 15
	TimeoutSeconds float64 `json:"timeoutSeconds,omitempty" example:"15"`
	// When true (default), copy inbound request headers onto the outbound call
	// (minus hop-by-hop). Tracing headers like X-Request-Id ride along.
	// example: true
	ForwardIncomingHeaders *bool `json:"forwardIncomingHeaders,omitempty" example:"true"`
	// When true, also forward Authorization / Cookie from the inbound request.
	// Default false so your bearer token for *this* api is not sent east-west by accident.
	// example: false
	ForwardSensitiveHeaders bool `json:"forwardSensitiveHeaders,omitempty" example:"false"`
	// When true, return the upstream body as the raw HTTP response (status + headers from upstream).
	// Default false → JSON wrap with request/response/meta (includes upstream headers + body).
	// example: false
	Raw bool `json:"raw,omitempty" example:"false"`
}

func ProxyGetHandler(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	req := ProxyRequest{
		URL:    q.Get("url"),
		Method: q.Get("method"),
	}
	if req.Method == "" {
		req.Method = http.MethodGet
	}
	if t := q.Get("timeoutSeconds"); t != "" {
		if f, err := strconv.ParseFloat(t, 64); err == nil {
			req.TimeoutSeconds = f
		}
	}
	if q.Get("forwardIncomingHeaders") == "0" || q.Get("forwardIncomingHeaders") == "false" {
		f := false
		req.ForwardIncomingHeaders = &f
	}
	if q.Get("forwardSensitiveHeaders") == "1" || q.Get("forwardSensitiveHeaders") == "true" {
		req.ForwardSensitiveHeaders = true
	}
	if q.Get("raw") == "1" || q.Get("raw") == "true" {
		req.Raw = true
	}
	// swagger default url if empty
	if strings.TrimSpace(req.URL) == "" {
		req.URL = "https://httpbin.org/get"
	}
	doProxy(w, r, req)
}

func ProxyPostHandler(w http.ResponseWriter, r *http.Request) {
	var req ProxyRequest
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json: " + err.Error()})
		return
	}
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json: " + err.Error()})
		return
	}
	doProxy(w, r, req)
}

// ProxyHandler kept for tests / any external refs — dispatches by method.
func ProxyHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		ProxyGetHandler(w, r)
		return
	}
	ProxyPostHandler(w, r)
}

func doProxy(w http.ResponseWriter, r *http.Request, req ProxyRequest) {
	if strings.TrimSpace(req.URL) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "url is required"})
		return
	}
	u, err := url.Parse(req.URL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "url must be absolute, e.g. https://httpbin.org/get or http://other-svc:8080/debug"})
		return
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "url scheme must be http or https"})
		return
	}

	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = http.MethodGet
	}

	timeout := req.TimeoutSeconds
	if timeout <= 0 {
		timeout = 10
	}
	timeout = clampProxyTimeout(timeout)

	forward := true
	if req.ForwardIncomingHeaders != nil {
		forward = *req.ForwardIncomingHeaders
	}

	var bodyReader io.Reader
	if req.Body != "" {
		bodyReader = strings.NewReader(req.Body)
	}

	outReq, err := http.NewRequestWithContext(r.Context(), method, req.URL, bodyReader)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	if forward {
		for k, vals := range r.Header {
			lk := strings.ToLower(k)
			if skipForwardHeaders[lk] {
				continue
			}
			if sensitiveForwardHeaders[lk] && !req.ForwardSensitiveHeaders {
				continue
			}
			for _, v := range vals {
				outReq.Header.Add(k, v)
			}
		}
	}

	for k, v := range req.Headers {
		outReq.Header.Set(k, v)
	}

	if outReq.Header.Get("X-Forwarded-By") == "" {
		outReq.Header.Set("X-Forwarded-By", "cluster-utils-api")
	}
	hostname, _ := os.Hostname()
	outReq.Header.Add("X-Cu-Proxy-Hop", hostname)

	client := &http.Client{
		Timeout:   time.Duration(timeout * float64(time.Second)),
		Transport: otelhttp.NewTransport(newProxyTransport()),
	}
	start := time.Now()
	resp, err := client.Do(outReq)
	elapsed := time.Since(start)
	if err != nil {
		if errors.Is(err, errMetadataBlocked) {
			writeJSON(w, http.StatusForbidden, map[string]any{
				"error":      "proxy target is a cloud metadata or link-local address, blocked by default; set PROXY_ALLOW_METADATA=true to allow it",
				"url":        req.URL,
				"method":     method,
				"durationMs": elapsed.Milliseconds(),
			})
			return
		}
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"error":          err.Error(),
			"url":            req.URL,
			"method":         method,
			"durationMs":     elapsed.Milliseconds(),
			"timeoutSeconds": timeout,
		})
		return
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	respHeaders := map[string][]string{}
	for k, v := range resp.Header {
		respHeaders[k] = v
	}

	if req.Raw {
		for k, vals := range resp.Header {
			for _, v := range vals {
				w.Header().Add(k, v)
			}
		}
		ct := resp.Header.Get("Content-Type")
		if ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(respBody)
		return
	}

	sentHeaders := map[string][]string{}
	for k, v := range outReq.Header {
		sentHeaders[k] = v
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"request": map[string]any{
			"url":     req.URL,
			"method":  method,
			"headers": sentHeaders,
			"body":    req.Body,
		},
		"response": map[string]any{
			"status":  resp.StatusCode,
			"headers": respHeaders,
			"body":    string(respBody),
		},
		"meta": map[string]any{
			"durationMs":                elapsed.Milliseconds(),
			"timeoutSeconds":            timeout,
			"forwardIncomingHeaders":    forward,
			"forwardSensitiveHeaders":   req.ForwardSensitiveHeaders,
			"proxyHostname":             hostname,
			"inboundClientIP":           getClientIP(r),
			"responseBodyTruncatedAtMB": 2,
		},
	})
}

func clampProxyTimeout(seconds float64) float64 {
	max := maxDelaySeconds()
	if seconds > max {
		return max
	}
	if seconds < 0.1 {
		return 0.1
	}
	return seconds
}
