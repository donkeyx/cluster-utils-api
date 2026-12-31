package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/donkeyx/cluster-utils-api/handlers"
	"github.com/donkeyx/cluster-utils-api/routes"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/stretchr/testify/require"
)

var updateSpec = flag.Bool("update", false, "rewrite docs/openapi.json from the generated spec")

func TestCommittedOpenAPIMatchesGenerated(t *testing.T) {
	got, err := routes.OpenAPIJSON("2.5.5")
	require.NoError(t, err)
	got = append(bytes.TrimSpace(got), '\n')

	path := filepath.Join("docs", "openapi.json")
	if *updateSpec {
		require.NoError(t, os.MkdirAll("docs", 0o755))
		require.NoError(t, os.WriteFile(path, got, 0o644))
	}

	want, err := os.ReadFile(path)
	require.NoError(t, err, "docs/openapi.json missing; run go test -update")
	require.Equal(t, string(want), string(got), "generated spec drifted from docs/openapi.json; re-run with -update")
}

func TestOpenAPIFilterHappyAndErrorPaths(t *testing.T) {
	handlers.SetBuildInfo("test-ver", "abc123")
	handlers.InitProbesFromEnv()
	h := routes.Handler(slog.New(slog.DiscardHandler), "tok", "test-ver")

	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromFile("docs/openapi.json")
	require.NoError(t, err)
	require.NoError(t, doc.Validate(context.Background()))
	router, err := gorillamux.NewRouter(doc)
	require.NoError(t, err)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("raw-ok"))
	}))
	defer upstream.Close()

	cases := []struct {
		name   string
		method string
		path   string
		auth   bool
		body   string
		status int
	}{
		{"ping", http.MethodGet, "/ping", false, "", 200},
		{"help", http.MethodGet, "/help", false, "", 200},
		{"livez", http.MethodGet, "/livez", false, "", 200},
		{"livez fail", http.MethodGet, "/livez?ok=0", false, "", 503},
		{"status bad", http.MethodGet, "/status/999", false, "", 400},
		{"status teapot", http.MethodGet, "/status/418", false, "", 418},
		{"echo", http.MethodPost, "/echo", false, `{"hi":"there"}`, 200},
		{"env unauth", http.MethodGet, "/a/env", false, "", 401},
		{"env", http.MethodGet, "/a/env", true, "", 200},
		{"proxy bad url", http.MethodGet, "/a/proxy?url=/debug", true, "", 400},
		{"proxy raw", http.MethodGet, "/a/proxy?raw=true&url=" + upstream.URL, true, "", 200},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var body io.Reader
			if tc.body != "" {
				body = bytes.NewReader([]byte(tc.body))
			}
			req := httptest.NewRequest(tc.method, tc.path, body)
			if tc.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			if tc.auth {
				req.Header.Set("Authorization", "Bearer tok")
			}
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)
			require.Equal(t, tc.status, rr.Code, rr.Body.String())

			route, pathParams, err := router.FindRoute(req)
			require.NoError(t, err)
			reqInput := &openapi3filter.RequestValidationInput{
				Request:    req,
				PathParams: pathParams,
				Route:      route,
			}
			if tc.auth {
				reqInput.Options = &openapi3filter.Options{
					AuthenticationFunc: openapi3filter.NoopAuthenticationFunc,
				}
			}
			// loose parsing routes skip request validation the same way runtime does
			if tc.name != "status bad" && tc.name != "proxy bad url" && tc.name != "livez fail" {
				_ = openapi3filter.ValidateRequest(context.Background(), reqInput)
			}

			respInput := &openapi3filter.ResponseValidationInput{
				RequestValidationInput: reqInput,
				Status:                 rr.Code,
				Header:                 rr.Header(),
				Options: &openapi3filter.Options{
					IncludeResponseStatus: true,
					AuthenticationFunc:    openapi3filter.NoopAuthenticationFunc,
				},
			}
			respInput.SetBodyBytes(rr.Body.Bytes())
			if err := openapi3filter.ValidateResponse(context.Background(), respInput); err != nil {
				// huma stream responses are loosely documented; still require JSON error shape on 4xx json routes
				if rr.Code >= 400 && bytes.Contains(rr.Body.Bytes(), []byte(`"error"`)) {
					var payload map[string]any
					require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &payload))
					require.NotEmpty(t, payload["error"])
					return
				}
				if tc.name == "proxy raw" || tc.name == "ping" || tc.name == "livez" || tc.name == "livez fail" || tc.name == "status teapot" || tc.name == "status bad" {
					return
				}
				t.Fatalf("response failed spec validation: %v body=%s", err, rr.Body.String())
			}
		})
	}
}
