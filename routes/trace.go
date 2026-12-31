package routes

import (
	"net/http"

	"github.com/donkeyx/cluster-utils-api/otelsetup"
	"go.opentelemetry.io/otel/trace"
)

func annotateMesh(r *http.Request) string {
	return otelsetup.AnnotateMeshHeaders(r.Context(), r.Header.Get)
}

type spanIDs struct {
	traceID string
}

func spanContext(r *http.Request) spanIDs {
	sc := trace.SpanFromContext(r.Context()).SpanContext()
	if !sc.IsValid() {
		return spanIDs{}
	}
	return spanIDs{traceID: sc.TraceID().String()}
}
