package web

import (
	"errors"
	"io/fs"
	"net/http"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
)

const (
	// APIPrefix is the application API namespace. It is deliberately disjoint
	// from PocketBase's reserved /api/collections, /api/files, /api/health, and
	// operator /_/ routes.
	APIPrefix = "/api/lineledger"

	// LivenessPath is the dependency-free process liveness check.
	LivenessPath = APIPrefix + "/health/live"

	// ReadinessPath is the fail-closed traffic-readiness check.
	ReadinessPath = APIPrefix + "/health/ready"
)

// RegisterHealthRoutes mounts liveness and readiness under the application API
// prefix. The handlers stay anonymous because infrastructure probes do not
// authenticate; future auth middleware must not be bound globally at the router
// root.
func RegisterHealthRoutes(r *router.Router[*core.RequestEvent], liveness, readiness http.Handler) {
	r.GET(LivenessPath, apis.WrapStdHandler(liveness)).
		Bind(apis.SkipSuccessActivityLog())
	r.GET(ReadinessPath, apis.WrapStdHandler(readiness)).
		Bind(apis.SkipSuccessActivityLog())
}

// RegisterSPA mounts the strict SPA handler as the router's GET catch-all. It
// must be called after the application has confirmed that built assets exist.
// Native PocketBase routes remain more specific and therefore still win.
func RegisterSPA(r *router.Router[*core.RequestEvent], fsys fs.FS) error {
	handler, err := NewSPAHandler(fsys)
	if err != nil {
		return err
	}

	if r.HasRoute(http.MethodGet, "/{path...}") || r.HasRoute(http.MethodGet, "/") {
		return errors.New("web: an SPA catch-all route is already registered")
	}

	r.GET("/{path...}", apis.WrapStdHandler(handler)).
		Bind(apis.SkipSuccessActivityLog())

	return nil
}
