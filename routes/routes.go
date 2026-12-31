package routes

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/donkeyx/cluster-utils-api/handlers"
	"github.com/donkeyx/cluster-utils-api/middleware"
)

//go:embed swagger-dark.css
var darkCSS []byte

//go:embed swagger-flair.css
var flairCSS []byte

//go:embed swagger-flair.js
var flairJS []byte

var (
	openAPIMu           sync.Mutex
	openAPIBaseDesc     string
	openAPIBaseDescOnce sync.Once
)

// NewMux builds the stdlib mux, registers huma operations, and wraps middleware.
func NewMux(logger *slog.Logger, token, version string) http.Handler {
	mux := http.NewServeMux()
	api := newAPI(mux, version)
	registerOps(api)
	registerPlain(mux, api)

	var h http.Handler = specOverride(api, mux)
	h = middleware.AuthMiddleware(logger, token, h)
	h = middleware.RecoverMiddleware(logger, h)
	h = middleware.LoggerMiddleware(logger, h)
	h = handlers.MetricsMiddleware(h)
	h = traceAndRequestID(h)
	return h
}

// Handler is the test/prod entry: otel is applied by main so tests can skip it.
func Handler(logger *slog.Logger, token, version string) http.Handler {
	return NewMux(logger, token, version)
}

func newAPI(mux *http.ServeMux, version string) huma.API {
	_ = version
	config := huma.DefaultConfig("Cluster Utils API", "2.5.5")
	config.DocsPath = ""
	config.SchemasPath = ""
	config.OpenAPIPath = "/openapi"
	config.CreateHooks = nil // keep response bodies free of $schema
	config.Info.Description = "HTTP sidekick for cluster-utils — drop into a namespace and poke probes, ingress headers, env, and east-west hops.\n\n" +
		"- Authorize (top-right lock): Bearer &lt;token&gt;  e.g. local podman → Bearer dev\n" +
		"- Probes: /startupz /livez /readyz  ·  Control: GET|PUT /a/control/probes\n" +
		"- Proxy: GET /a/proxy?url=https://httpbin.org/get  (or POST JSON body)\n" +
		"- Docs / source: [https://github.com/donkeyx/cluster-utils-api](https://github.com/donkeyx/cluster-utils-api)\n" +
		"- Pair (shell toolkit): [https://github.com/donkeyx/cluster-utils](https://github.com/donkeyx/cluster-utils)"
	config.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"BearerAuth": {
			Type:        "apiKey",
			In:          "header",
			Name:        "Authorization",
			Description: "Top-right Authorize lock only. Value MUST be: Bearer <token>  e.g. Bearer dev",
		},
	}
	return humago.New(mux, config)
}

func registerPlain(mux *http.ServeMux, api huma.API) {
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/api-docs/index.html", http.StatusFound)
	})
	mux.HandleFunc("GET /api-docs", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/api-docs/", http.StatusMovedPermanently)
	})
	mux.HandleFunc("GET /api-docs/{path...}", swaggerHandler(api))
	// aliases stay off the spec, same as the old swag annotations
	mux.HandleFunc("GET /healthz", handlers.HealthzHandler)
	mux.HandleFunc("GET /health", handlers.HealthHandler)
	mux.HandleFunc("GET /ready", handlers.ReadyHandler)
	mux.HandleFunc("GET /startup", handlers.StartupHandler)
	// echo accepts every method; method-specific huma ops still win for documented verbs.
	mux.HandleFunc("/echo", handlers.EchoHandler)
}

func wrap(h http.HandlerFunc) func(context.Context, *struct{}) (*huma.StreamResponse, error) {
	return func(ctx context.Context, _ *struct{}) (*huma.StreamResponse, error) {
		return &huma.StreamResponse{Body: func(hctx huma.Context) {
			r, w := humago.Unwrap(hctx)
			h(w, r)
		}}, nil
	}
}

func registerOps(api huma.API) {
	sec := []map[string][]string{{"BearerAuth": {}}}

	huma.Register(api, huma.Operation{OperationID: "help", Method: http.MethodGet, Path: "/help", Summary: "Help"}, wrap(handlers.HelpHandler))
	huma.Register(api, huma.Operation{OperationID: "version", Method: http.MethodGet, Path: "/version", Summary: "Version / build info"}, wrap(handlers.VersionHandler))
	huma.Register(api, huma.Operation{OperationID: "metrics", Method: http.MethodGet, Path: "/metrics", Summary: "Prometheus metrics"}, wrap(handlers.PrometheusMetricsHandler))
	huma.Register(api, huma.Operation{OperationID: "livez", Method: http.MethodGet, Path: "/livez", Summary: "Liveness (livez)", SkipValidateParams: true}, wrap(handlers.LiveHandler))
	huma.Register(api, huma.Operation{OperationID: "readyz", Method: http.MethodGet, Path: "/readyz", Summary: "Readiness (readyz)", SkipValidateParams: true}, wrap(handlers.ReadyzHandler))
	huma.Register(api, huma.Operation{OperationID: "startupz", Method: http.MethodGet, Path: "/startupz", Summary: "Startup (startupz)"}, wrap(handlers.StartupHandler))
	huma.Register(api, huma.Operation{OperationID: "headers", Method: http.MethodGet, Path: "/headers", Summary: "Get headers"}, wrap(handlers.HeadersHandler))
	huma.Register(api, huma.Operation{OperationID: "debug", Method: http.MethodGet, Path: "/debug", Summary: "Debug"}, wrap(handlers.DebugHandler))
	huma.Register(api, huma.Operation{OperationID: "ping", Method: http.MethodGet, Path: "/ping", Summary: "Get ping"}, wrap(handlers.PingHandler))
	huma.Register(api, huma.Operation{
		OperationID: "status", Method: http.MethodGet, Path: "/status/{code}", Summary: "Fixed status code", SkipValidateParams: true,
		Parameters: []*huma.Param{{Name: "code", In: "path", Required: true, Schema: &huma.Schema{Type: "string"}}},
	}, wrap(handlers.StatusHandler))
	huma.Register(api, huma.Operation{
		OperationID: "delay", Method: http.MethodGet, Path: "/delay/{seconds}", Summary: "Delay then OK", SkipValidateParams: true,
		Parameters: []*huma.Param{{Name: "seconds", In: "path", Required: true, Schema: &huma.Schema{Type: "string"}}},
	}, wrap(handlers.DelayHandler))

	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		huma.Register(api, huma.Operation{
			OperationID:      "echo-" + strings.ToLower(method),
			Method:           method,
			Path:             "/echo",
			Summary:          "Echo request",
			SkipValidateBody: true,
		}, wrap(handlers.EchoHandler))
	}

	huma.Register(api, huma.Operation{OperationID: "env", Method: http.MethodGet, Path: "/a/env", Summary: "Get environment variables", Security: sec}, wrap(handlers.EnvHandler))
	huma.Register(api, huma.Operation{OperationID: "getProbes", Method: http.MethodGet, Path: "/a/control/probes", Summary: "Get probe control state", Security: sec}, wrap(handlers.GetProbesHandler))
	huma.Register(api, huma.Operation{OperationID: "putProbes", Method: http.MethodPut, Path: "/a/control/probes", Summary: "Update probe control state", Security: sec, SkipValidateBody: true}, wrap(handlers.PutProbesHandler))
	huma.Register(api, huma.Operation{OperationID: "proxyGet", Method: http.MethodGet, Path: "/a/proxy", Summary: "Proxy GET hop (auth)", Security: sec, SkipValidateParams: true}, wrap(handlers.ProxyGetHandler))
	huma.Register(api, huma.Operation{OperationID: "proxyPost", Method: http.MethodPost, Path: "/a/proxy", Summary: "Proxy POST hop (auth)", Security: sec, SkipValidateBody: true}, wrap(handlers.ProxyPostHandler))
}

// OpenAPIJSON returns the generated 3.1 spec bytes (stable enough to commit).
func OpenAPIJSON(version string) ([]byte, error) {
	mux := http.NewServeMux()
	api := newAPI(mux, version)
	registerOps(api)
	return json.MarshalIndent(api.OpenAPI(), "", "  ")
}

func specOverride(api huma.API, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/openapi.json" && r.URL.Path != "/openapi-3.0.json" {
			next.ServeHTTP(w, r)
			return
		}
		applySwaggerTarget(api, r)
		next.ServeHTTP(w, r)
	})
}

func applySwaggerTarget(api huma.API, r *http.Request) {
	host, scheme, hostSource, schemeSource := swaggerTarget(r)
	if host == r.Host {
		if ref := r.Header.Get("Referer"); ref != "" {
			if u, err := http.NewRequest(http.MethodGet, ref, nil); err == nil {
				if qh := strings.TrimSpace(u.URL.Query().Get("host")); qh != "" {
					host = qh
					hostSource = "URL ?host="
				}
				if qs := strings.ToLower(strings.TrimSpace(u.URL.Query().Get("scheme"))); qs == "http" || qs == "https" {
					scheme = qs
					schemeSource = "URL ?scheme="
				}
			}
		}
	}
	openAPIMu.Lock()
	defer openAPIMu.Unlock()
	openAPIBaseDescOnce.Do(func() {
		openAPIBaseDesc = api.OpenAPI().Info.Description
	})
	api.OpenAPI().Servers = []*huma.Server{{URL: scheme + "://" + host + "/"}}
	api.OpenAPI().Info.Description = openAPIBaseDesc + fmt.Sprintf(
		"\n\n**Base URL:** `%s://%s/`\n\n---\n\n**Try-it-out target (now):** `%s://%s/`  \n"+
			"_host from %s · scheme from %s_  \n\n"+
			"Change for this tab: append query params, e.g.  \n"+
			"`/api-docs/index.html?host=my-svc.ns.svc:8080&scheme=http`  \n"+
			"Or set env `SWAGGER_HOST` / `SWAGGER_SCHEME` once at startup.  \n"+
			"Priority: **query → env → request Host**.",
		scheme, host, scheme, host, hostSource, schemeSource,
	)
}

func swaggerHandler(api huma.API) http.HandlerFunc {
	ui := swaggerUI()
	return func(w http.ResponseWriter, r *http.Request) {
		path := r.PathValue("path")
		if path == "" {
			// master injected the dark css into gin's 404 for /api-docs/
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`<link rel="stylesheet" type="text/css" href="./swagger-dark.css"><meta name="color-scheme" content="dark">Not Found`))
			return
		}
		if path == "swagger-dark.css" || strings.HasSuffix(path, "swagger-dark.css") {
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(darkCSS)
			return
		}
		if path == "swagger-flair.css" || strings.HasSuffix(path, "swagger-flair.css") {
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(flairCSS)
			return
		}
		if path == "swagger-flair.js" || strings.HasSuffix(path, "swagger-flair.js") {
			w.Header().Set("Content-Type", "application/javascript")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(flairJS)
			return
		}

		light := strings.EqualFold(r.URL.Query().Get("theme"), "light")
		applySwaggerTarget(api, r)
		openAPIMu.Lock()
		defer openAPIMu.Unlock()

		if isSwaggerIndex(path) {
			buf := &bytes.Buffer{}
			rec := &captureWriter{ResponseWriter: w, body: buf, status: http.StatusOK}
			ui(rec, r)
			html := buf.String()
			inject := `<link rel="stylesheet" type="text/css" href="./swagger-flair.css">` +
				`<script src="./swagger-flair.js"></script>`
			if !light {
				inject = `<link rel="stylesheet" type="text/css" href="./swagger-dark.css">` +
					`<meta name="color-scheme" content="dark">` + inject
			} else {
				inject = `<meta name="color-scheme" content="light">` + inject
			}
			if strings.Contains(html, "</head>") {
				html = strings.Replace(html, "</head>", inject+"</head>", 1)
			} else {
				html = inject + html
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(rec.status)
			_, _ = w.Write([]byte(html))
			return
		}
		ui(w, r)
	}
}

func swaggerTarget(r *http.Request) (host, scheme, hostSource, schemeSource string) {
	hostSource = "request Host"
	host = strings.TrimSpace(r.URL.Query().Get("host"))
	if host != "" {
		hostSource = "URL ?host="
	} else {
		host = strings.TrimSpace(os.Getenv("SWAGGER_HOST"))
		if host != "" {
			hostSource = "SWAGGER_HOST env"
		} else {
			host = r.Host
		}
	}

	schemeSource = "request / X-Forwarded-Proto"
	scheme = strings.ToLower(strings.TrimSpace(r.URL.Query().Get("scheme")))
	if scheme == "http" || scheme == "https" {
		schemeSource = "URL ?scheme="
	} else {
		scheme = strings.ToLower(strings.TrimSpace(os.Getenv("SWAGGER_SCHEME")))
		if scheme == "http" || scheme == "https" {
			schemeSource = "SWAGGER_SCHEME env"
		} else if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			scheme = "https"
		} else {
			scheme = "http"
		}
	}
	return host, scheme, hostSource, schemeSource
}

func isSwaggerIndex(path string) bool {
	path = strings.TrimPrefix(path, "/")
	return path == "" || path == "index.html" || strings.HasSuffix(path, "/index.html")
}

type captureWriter struct {
	http.ResponseWriter
	body   *bytes.Buffer
	status int
}

func (w *captureWriter) Write(b []byte) (int, error) { return w.body.Write(b) }
func (w *captureWriter) WriteHeader(status int)      { w.status = status }

func traceAndRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqID := annotateMesh(r)
		sc := spanContext(r)
		rec := &headerCapture{ResponseWriter: w, traceID: sc.traceID, requestID: reqID}
		if rec.requestID == "" {
			rec.requestID = r.Header.Get("X-Request-Id")
		}
		next.ServeHTTP(rec, r)
	})
}

type headerCapture struct {
	http.ResponseWriter
	traceID   string
	requestID string
	wrote     bool
}

func (w *headerCapture) WriteHeader(status int) {
	if !w.wrote {
		if w.traceID != "" {
			w.Header().Set("X-Trace-Id", w.traceID)
		}
		if w.requestID != "" {
			w.Header().Set("X-Request-Id", w.requestID)
		}
		w.wrote = true
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *headerCapture) Write(b []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

// annotateMesh / spanContext live in trace.go to keep routes.go smaller.
