package routes

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func swaggerTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	SetupRouter(zap.NewNop(), "test-token", r)
	return r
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
	})

	assets := []struct {
		path        string
		contentType string
	}{
		{"/api-docs/swagger-ui.css", "text/css"},
		{"/api-docs/swagger-ui-bundle.js", "application/javascript"},
		{"/api-docs/swagger-ui-standalone-preset.js", "application/javascript"},
		{"/api-docs/swagger-initializer.js", "application/javascript"},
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
			}
		})
	}

	t.Run("doc.json", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api-docs/doc.json", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		require.Contains(t, w.Header().Get("Content-Type"), "application/json")

		var spec struct {
			Swagger string                     `json:"swagger"`
			Paths   map[string]json.RawMessage `json:"paths"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &spec))
		require.Equal(t, "2.0", spec.Swagger)
		for _, p := range []string{"/ping", "/livez", "/readyz", "/help", "/a/env"} {
			_, ok := spec.Paths[p]
			require.True(t, ok, "doc.json missing path %s", p)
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
