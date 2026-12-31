package handlers

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestIsMetadataIP(t *testing.T) {
	blocked := []string{
		"169.254.169.254",
		"169.254.0.1",
		"169.254.170.2", // ECS task metadata
		"::ffff:169.254.169.254",
		"fe80::1",
		"fe80::a9fe:a9fe",
		"fd00:ec2::254",
		"100.100.100.200",
	}
	for _, s := range blocked {
		if !isMetadataIP(netip.MustParseAddr(s)) {
			t.Errorf("%s should be blocked", s)
		}
	}
	allowed := []string{
		"127.0.0.1",
		"10.0.0.5",
		"172.16.3.4",
		"192.168.1.10",
		"100.64.0.1", // CGNAT, not the alibaba metadata ip
		"100.100.100.201",
		"8.8.8.8",
		"fd00::1", // ULA cluster ip
		"::1",
		"2001:db8::1",
	}
	for _, s := range allowed {
		if isMetadataIP(netip.MustParseAddr(s)) {
			t.Errorf("%s should be allowed", s)
		}
	}
}

func TestIsMetadataHostname(t *testing.T) {
	for _, h := range []string{"metadata.google.internal", "Metadata.Google.Internal.", "metadata", "METADATA"} {
		if !isMetadataHostname(h) {
			t.Errorf("%s should be blocked", h)
		}
	}
	for _, h := range []string{"metadata.google.internal.example.com", "my-metadata", "example.com", "169.254.169.254"} {
		if isMetadataHostname(h) {
			t.Errorf("%s should not be blocked by hostname", h)
		}
	}
}

func TestCheckDialAddress(t *testing.T) {
	t.Setenv("PROXY_ALLOW_METADATA", "")
	for _, a := range []string{"169.254.169.254:80", "[fe80::1]:443", "[fd00:ec2::254]:80", "100.100.100.200:80", "[::ffff:169.254.169.254]:80"} {
		if err := checkDialAddress("tcp", a, nil); !errors.Is(err, errMetadataBlocked) {
			t.Errorf("%s: want blocked, got %v", a, err)
		}
	}
	for _, a := range []string{"10.96.0.1:443", "192.168.0.2:80", "127.0.0.1:8080", "[fd00::10]:80"} {
		if err := checkDialAddress("tcp", a, nil); err != nil {
			t.Errorf("%s: want allowed, got %v", a, err)
		}
	}
	t.Setenv("PROXY_ALLOW_METADATA", "true")
	if err := checkDialAddress("tcp", "169.254.169.254:80", nil); err != nil {
		t.Errorf("opt-in: want allowed, got %v", err)
	}
}

func proxyRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/a/proxy", ProxyGetHandler)
	r.POST("/a/proxy", ProxyPostHandler)
	return r
}

func doGet(r *gin.Engine, target string) *httptest.ResponseRecorder {
	return doGetTimeout(r, target, "2")
}

func doGetTimeout(r *gin.Engine, target, timeout string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/a/proxy?timeoutSeconds="+timeout+"&url="+url.QueryEscape(target), nil)
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)
	return rr
}

func assertBlocked(t *testing.T, rr *httptest.ResponseRecorder) {
	t.Helper()
	if rr.Code != http.StatusForbidden {
		t.Fatalf("want 403, got %d: %s", rr.Code, rr.Body.String())
	}
	var body map[string]interface{}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("bad json: %v", err)
	}
	msg, _ := body["error"].(string)
	if msg == "" || !strings.Contains(msg, "PROXY_ALLOW_METADATA") {
		t.Fatalf("error should mention PROXY_ALLOW_METADATA, got %q", msg)
	}
}

func TestProxyBlocksMetadataTargets(t *testing.T) {
	t.Setenv("PROXY_ALLOW_METADATA", "")
	r := proxyRouter()
	for _, target := range []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://169.254.170.2/v2/credentials",
		"http://[fe80::1]/",
		"http://[fd00:ec2::254]/latest/meta-data/",
		"http://100.100.100.200/latest/meta-data/",
		"http://metadata.google.internal/computeMetadata/v1/",
		"http://metadata/",
	} {
		assertBlocked(t, doGet(r, target))
	}
}

func TestProxyAllowsNormalTargets(t *testing.T) {
	t.Setenv("PROXY_ALLOW_METADATA", "")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte("hello"))
	}))
	defer upstream.Close()

	rr := doGet(proxyRouter(), upstream.URL+"/debug")
	if rr.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestProxyBlocksRedirectToMetadata(t *testing.T) {
	t.Setenv("PROXY_ALLOW_METADATA", "")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		http.Redirect(w, req, "http://169.254.169.254/latest/meta-data/iam/", http.StatusFound)
	}))
	defer upstream.Close()

	assertBlocked(t, doGet(proxyRouter(), upstream.URL+"/redir"))
}

func TestProxyAllowMetadataOptIn(t *testing.T) {
	t.Setenv("PROXY_ALLOW_METADATA", "true")
	// dial check is skipped; use a closed local port so we fail fast with 502, not 403
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()

	rr := doGet(proxyRouter(), "http://"+addr+"/")
	if rr.Code == http.StatusForbidden {
		t.Fatalf("opt-in should not 403: %s", rr.Body.String())
	}

	// metadata ip itself is let through the dial check when opted in (no real dial here)
	if err := checkDialAddress("tcp", "169.254.169.254:80", nil); err != nil {
		t.Fatalf("opt-in should not block metadata dial: %v", err)
	}
	// through the handler: metadata ip / hostname must not come back 403 when opted in
	for _, target := range []string{"http://169.254.169.254/", "http://metadata.google.internal/"} {
		if rr := doGetTimeout(proxyRouter(), target, "0.5"); rr.Code == http.StatusForbidden {
			t.Fatalf("opt-in %s should not 403: %s", target, rr.Body.String())
		}
	}
}

func TestProxyPostBlocksMetadata(t *testing.T) {
	t.Setenv("PROXY_ALLOW_METADATA", "")
	req := httptest.NewRequest(http.MethodPost, "/a/proxy", strings.NewReader(`{"url":"http://169.254.169.254/latest/meta-data/"}`))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	proxyRouter().ServeHTTP(rr, req)
	assertBlocked(t, rr)
}
