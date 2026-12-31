package routes

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func swaggerTestRouter() http.Handler {
	return Handler(slog.New(slog.DiscardHandler), "test-token", "test-ver")
}

func TestSwaggerUIRoutes(t *testing.T) {
	r := swaggerTestRouter()

	t.Run("index.html", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api-docs/index.html", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		require.Contains(t, w.Header().Get("Content-Type"), "text/html")
		body := w.Body.String()
		require.Contains(t, body, `id="swagger-ui"`)
		require.Contains(t, body, "./swagger-ui-bundle.js")
		require.Contains(t, body, "./swagger-ui.css")
		require.Contains(t, body, "./swagger-initializer.js")
		require.Contains(t, body, "./swagger-dark.css")
		require.Contains(t, body, `content="dark"`)
		require.Contains(t, body, "./swagger-flair.css")
		require.Contains(t, body, "./swagger-flair.js")
	})

	t.Run("index.html light", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api-docs/index.html?theme=light", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code)
		require.NotContains(t, w.Body.String(), "./swagger-dark.css")
		require.Contains(t, w.Body.String(), "./swagger-flair.css")
	})

	assets := []struct {
		path        string
		contentType string
	}{
		{"/api-docs/swagger-ui.css", "text/css"},
		{"/api-docs/swagger-ui-bundle.js", "application/javascript"},
		{"/api-docs/swagger-ui-standalone-preset.js", "application/javascript"},
		{"/api-docs/swagger-initializer.js", "application/javascript"},
		{"/api-docs/swagger-dark.css", "text/css"},
		{"/api-docs/swagger-flair.css", "text/css"},
		{"/api-docs/swagger-flair.js", "application/javascript"},
	}
	for _, tc := range assets {
		t.Run(tc.path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)

			require.Equal(t, http.StatusOK, w.Code)
			require.Contains(t, w.Header().Get("Content-Type"), tc.contentType)
			body, err := io.ReadAll(w.Body)
			require.NoError(t, err)
			require.NotEmpty(t, body)
			if tc.path == "/api-docs/swagger-initializer.js" {
				require.Contains(t, string(body), "SwaggerUIBundle")
				require.Contains(t, string(body), "/openapi.json")
				require.Contains(t, string(body), "persistAuthorization: true")
			}
			if tc.path == "/api-docs/swagger-dark.css" {
				require.Contains(t, string(body), "donkeyx@cluster-utils")
				require.Contains(t, string(body), "TRACE · PING · PROXY")
			}
		})
	}

	t.Run("openapi.json", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/openapi.json", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		require.Contains(t, w.Header().Get("Content-Type"), "json")

		var spec struct {
			OpenAPI string                     `json:"openapi"`
			Paths   map[string]json.RawMessage `json:"paths"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &spec))
		require.True(t, strings.HasPrefix(spec.OpenAPI, "3.1"))
		for _, p := range []string{"/ping", "/livez", "/readyz", "/help", "/a/env"} {
			_, ok := spec.Paths[p]
			require.True(t, ok, "openapi.json missing path %s", p)
		}
	})
}

func TestSwaggerRootRedirect(t *testing.T) {
	r := swaggerTestRouter()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	require.Equal(t, http.StatusFound, w.Code)
	require.Equal(t, "/api-docs/index.html", w.Header().Get("Location"))
}
