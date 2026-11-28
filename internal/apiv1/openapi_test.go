package apiv1

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"github.com/compdani/lineledger/internal/access"
	_ "github.com/compdani/lineledger/migrations"
	apiassets "github.com/compdani/lineledger/resources/api"
	"gopkg.in/yaml.v3"
)

// wantOpenAPIOperations is the baseline v1 machine surface mounted by
// RegisterRoutes at this migration stage. These operations must stay in the
// served document; the router equivalence check also verifies every other
// authored operation is present exactly when its route is mounted.
var wantOpenAPIOperations = map[string][]string{
	"/assets":                              {"get", "post"},
	"/assets/{asset}":                      {"delete", "get", "patch"},
	"/deposits":                            {"get", "post"},
	"/deposits/{deposit}":                  {"delete", "get", "patch"},
	"/deposits/{deposit}/post":             {"post"},
	"/cheques":                             {"get", "post"},
	"/cheques/{cheque}":                    {"delete", "get", "patch"},
	"/cheques/{cheque}/post":               {"post"},
	"/items":                               {"get", "post"},
	"/items/{item}":                        {"delete", "get", "patch"},
	"/stock-adjustments":                   {"get", "post"},
	"/stock-adjustments/{stockAdjustment}": {"get", "patch", "delete"},
	"/stock-adjustments/{stockAdjustment}/post": {"post"},
	"/vendors":                          {"get", "post"},
	"/vendors/{contact}":                {"delete", "get", "patch"},
	"/employees":                        {"get", "post"},
	"/employees/{contact}":              {"delete", "get", "patch"},
	"/customers":                        {"get", "post"},
	"/customers/{contact}":              {"delete", "get", "patch"},
	"/accounts":                         {"get", "post"},
	"/accounts/{account}":               {"delete", "get", "patch"},
	"/asset-categories":                 {"get", "post"},
	"/asset-categories/{assetCategory}": {"delete", "get", "patch"},
	"/bank-reconciliations":             {"get", "post"},
	"/bank-reconciliations/{bankReconciliation}":          {"delete", "get", "patch"},
	"/bank-reconciliations/{bankReconciliation}/complete": {"post"},
	"/journal-entries":                             {"get", "post"},
	"/journal-entries/{journalEntry}":              {"delete", "get", "patch"},
	"/journal-entries/{journalEntry}/post":         {"post"},
	"/payment-methods":                             {"get", "post"},
	"/payment-methods/{paymentMethod}":             {"delete", "get", "patch"},
	"/payment-terms":                               {"get", "post"},
	"/payment-terms/{paymentTerm}":                 {"delete", "get", "patch"},
	"/tax-agencies":                                {"get", "post"},
	"/tax-agencies/{taxAgency}":                    {"delete", "get", "patch"},
	"/tax-codes":                                   {"get", "post"},
	"/tax-codes/{taxCode}":                         {"delete", "get", "patch"},
	"/tax-returns":                                 {"get", "post"},
	"/tax-returns/{taxReturn}":                     {"get", "patch", "delete"},
	"/tax-returns/{taxReturn}/file":                {"post"},
	"/tax-returns/{taxReturn}/void":                {"post"},
	"/tax-return-payments":                         {"get", "post"},
	"/tax-return-payments/{taxReturnPayment}":      {"get", "patch", "delete"},
	"/tax-return-payments/{taxReturnPayment}/post": {"post"},
	"/credit-memos":                                {"get", "post"},
	"/credit-memos/{creditMemo}":                   {"delete", "get", "patch"},
	"/credit-memos/{creditMemo}/post":              {"post"},
	"/receipts":                                    {"get", "post"},
	"/receipts/{receipt}":                          {"delete", "get", "patch"},
	"/receipts/{receipt}/post":                     {"post"},
	"/sales-orders":                                {"get", "post"},
	"/sales-orders/{salesOrder}":                   {"delete", "get", "patch"},
	"/sales-orders/{salesOrder}/fulfill":           {"post"},
	"/sales-orders/{salesOrder}/cancel":            {"post"},
	"/bills":                                       {"get", "post"},
	"/bills/{bill}":                                {"delete", "get", "patch"},
	"/bills/{bill}/post":                           {"post"},
	"/bill-payments":                               {"get", "post"},
	"/bill-payments/{billPayment}":                 {"delete", "get", "patch"},
	"/bill-payments/{billPayment}/post":            {"post"},
	"/transfers":                                   {"get", "post"},
	"/transfers/{transfer}":                        {"delete", "get", "patch"},
	"/transfers/{transfer}/post":                   {"post"},
}

func newOpenAPITestRouter(t *testing.T) *router.Router[*core.RequestEvent] {
	t.Helper()

	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.ClearBootstrap() })
	if err := app.RunAppMigrations(); err != nil {
		t.Fatal(err)
	}

	r, err := apis.NewRouter(app)
	if err != nil {
		t.Fatal(err)
	}
	RegisterRoutes(r, access.New())
	return r
}

func serveOpenAPI(t *testing.T, r *router.Router[*core.RequestEvent], req *http.Request) *httptest.ResponseRecorder {
	t.Helper()

	mux, err := r.BuildMux()
	if err != nil {
		t.Fatal(err)
	}
	res := httptest.NewRecorder()
	mux.ServeHTTP(res, req)
	return res
}

func TestOpenAPIServesOnlyMountedV1Operations(t *testing.T) {
	r := newOpenAPITestRouter(t)

	req := httptest.NewRequest(http.MethodGet, OpenAPIPath, nil)
	// The endpoint is public: a malformed caller credential must not turn it
	// into an auth failure, and the host must never leak into the document.
	req.Host = "untrusted.example"
	req.Header.Set("Authorization", "Bearer not-a-real-key")
	req.Header.Set("X-Api-Key", "not-a-real-key")
	res := serveOpenAPI(t, r, req)

	if res.Code != http.StatusOK {
		t.Fatalf("GET %s returned %d, want 200: %s", OpenAPIPath, res.Code, res.Body.String())
	}
	if got := res.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", got)
	}
	if strings.Contains(res.Body.String(), "untrusted.example") {
		t.Fatal("response contains the request-derived host")
	}
	if !strings.Contains(res.Body.String(), "#/components/") || strings.Contains(res.Body.String(), `\/`) {
		t.Fatal("response does not preserve the legacy unescaped-slash JSON shape")
	}

	var spec map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &spec); err != nil {
		t.Fatal(err)
	}

	if spec["openapi"] != "3.1.0" {
		t.Fatalf("openapi = %v, want 3.1.0", spec["openapi"])
	}
	info, _ := spec["info"].(map[string]any)
	if info["title"] != "LineLedger REST API" {
		t.Fatalf("info.title = %v, want LineLedger REST API", info["title"])
	}

	servers, _ := spec["servers"].([]any)
	if len(servers) != 1 {
		t.Fatalf("servers = %#v, want one relative server", spec["servers"])
	}
	server, _ := servers[0].(map[string]any)
	if server["url"] != "/api/v1" {
		t.Fatalf("servers[0].url = %v, want /api/v1", server["url"])
	}

	paths, ok := spec["paths"].(map[string]any)
	if !ok {
		t.Fatal("document has no paths object")
	}
	documented := make(map[string][]string, len(paths))
	for path, rawItem := range paths {
		item, ok := rawItem.(map[string]any)
		if !ok {
			t.Fatalf("paths[%q] is not an object", path)
		}
		methods := make([]string, 0, len(openAPIOperationMethods))
		for _, method := range openAPIOperationMethods {
			if _, ok := item[method]; ok {
				methods = append(methods, method)
			}
		}
		sort.Strings(methods)
		documented[path] = methods
	}
	// The authored contract can gain resources before this migration stage
	// mounts them; require the current stage's operations to remain present
	// and let the router equivalence check below police every other path.
	for path, methods := range wantOpenAPIOperations {
		for _, method := range methods {
			if !hasOpenAPIMethod(documented[path], method) {
				t.Errorf("%s %s missing from served document", strings.ToUpper(method), path)
			}
		}
	}
	assertOpenAPIContractMatchesRouter(t, r, documented)

	components, ok := spec["components"].(map[string]any)
	if !ok {
		t.Fatal("document has no components object")
	}
	if _, ok := components["x-ops"]; ok {
		t.Fatal("components.x-ops was not removed after inlining")
	}

	for path, rawItem := range paths {
		item, _ := rawItem.(map[string]any)
		for _, method := range openAPIOperationMethods {
			operation, ok := item[method].(map[string]any)
			if !ok {
				continue
			}
			if _, ok := operation["$ref"]; ok {
				t.Errorf("%s %s still contains an operation $ref", strings.ToUpper(method), path)
			}
		}
	}

	// Sibling fields override the shared delete fragment; fragment responses
	// and headers survive the inline.
	deleteOp, _ := paths["/asset-categories/{assetCategory}"].(map[string]any)["delete"].(map[string]any)
	if deleteOp["summary"] != "Delete an asset category" {
		t.Fatalf("inlined delete summary = %v, want the sibling summary", deleteOp["summary"])
	}
	responses, _ := deleteOp["responses"].(map[string]any)
	if _, ok := responses["423"]; !ok {
		t.Fatal("inlined delete operation lost the shared 423 response")
	}

	assertOpenAPIRefsResolve(t, spec)
}

func hasOpenAPIMethod(methods []string, method string) bool {
	for _, candidate := range methods {
		if candidate == method {
			return true
		}
	}
	return false
}

// assertOpenAPIContractMatchesRouter proves the served document is exactly the
// intersection of the authored contract and the live router: an operation is
// advertised if and only if RegisterRoutes mounted it. This keeps a later
// resource registration from silently drifting out of (or into) the document.
func assertOpenAPIContractMatchesRouter(t *testing.T, r *router.Router[*core.RequestEvent], documented map[string][]string) {
	t.Helper()

	var source map[string]any
	if err := yaml.Unmarshal(apiassets.OpenAPIYAML, &source); err != nil {
		t.Fatal(err)
	}
	inlineOpenAPIXOps(source)

	paths, _ := source["paths"].(map[string]any)
	for path, rawItem := range paths {
		item, _ := rawItem.(map[string]any)
		for _, method := range openAPIOperationMethods {
			if _, ok := item[method]; !ok {
				continue
			}
			mounted := openAPIOperationMounted(r, method, path)
			advertised := hasOpenAPIMethod(documented[path], method)
			if mounted != advertised {
				t.Errorf("%s %s advertised=%t mounted=%t", strings.ToUpper(method), path, advertised, mounted)
			}
		}
	}
}

func TestOpenAPIPathMatchingNormalizesPathParameters(t *testing.T) {
	r := newOpenAPITestRouter(t)

	tests := []struct {
		method string
		path   string
		want   bool
	}{
		{"get", "/accounts/{account}", true},
		{"patch", "/accounts/{account}", true},
		{"post", "/accounts/{account}", false},
		{"post", "/journal-entries/{journalEntry}/post", true},
		{"get", "/journal-entries/{journalEntry}/post", false},
		{"get", "/bank-reconciliations/{bankReconciliation}", true},
		{"post", "/bank-reconciliations/{bankReconciliation}/complete", true},
		{"get", "/customers/{contact}", true},
	}
	for _, test := range tests {
		if got := openAPIOperationMounted(r, test.method, test.path); got != test.want {
			t.Errorf("openAPIOperationMounted(%q, %q) = %t, want %t", test.method, test.path, got, test.want)
		}
	}
}

func TestInlineOpenAPIXOpsPreservesLegacyMergeSemantics(t *testing.T) {
	const fixture = `
openapi: 3.1.0
info: {title: Fixture, version: "1"}
paths:
  /things/{thing}:
    parameters:
      - { $ref: '#/components/parameters/thing' }
    delete:
      $ref: '#/components/x-ops/remove'
      summary: Delete a thing
      tags: [Settings]
  /untouched:
    get:
      $ref: '#/components/schemas/NotAnOperation'
  /missing:
    get:
      $ref: '#/components/x-ops/absent'
      summary: Keep siblings
components:
  parameters:
    thing: { name: thing, in: path, required: true, schema: { type: string } }
  schemas:
    NotAnOperation: { type: object }
  x-ops:
    remove:
      summary: Delete the resource
      responses:
        '204': { description: Deleted. }
`

	var spec map[string]any
	if err := yaml.Unmarshal([]byte(fixture), &spec); err != nil {
		t.Fatal(err)
	}
	inlineOpenAPIXOps(spec)

	paths, _ := spec["paths"].(map[string]any)
	deleteOp, _ := paths["/things/{thing}"].(map[string]any)["delete"].(map[string]any)
	if deleteOp["summary"] != "Delete a thing" {
		t.Fatalf("summary = %v, want sibling override", deleteOp["summary"])
	}
	tags, _ := deleteOp["tags"].([]any)
	if !reflect.DeepEqual(tags, []any{"Settings"}) {
		t.Fatalf("tags = %#v, want sibling tags", deleteOp["tags"])
	}
	responses, _ := deleteOp["responses"].(map[string]any)
	if _, ok := responses["204"]; !ok {
		t.Fatal("fragment responses were not merged")
	}
	if _, ok := deleteOp["$ref"]; ok {
		t.Fatal("inlined operation still has $ref")
	}

	// A non-x-ops operation reference is left alone, matching the PHP
	// controller, which only resolves #/components/x-ops/.
	untouched, _ := paths["/untouched"].(map[string]any)["get"].(map[string]any)
	if untouched["$ref"] != "#/components/schemas/NotAnOperation" {
		t.Fatalf("untouched $ref = %v", untouched["$ref"])
	}

	// A missing fragment resolves to its siblings, as PHP's null-coalescing
	// merge did, instead of leaving an unresolvable operation ref.
	missing, _ := paths["/missing"].(map[string]any)["get"].(map[string]any)
	if missing["summary"] != "Keep siblings" {
		t.Fatalf("missing fragment summary = %v", missing["summary"])
	}
	if _, ok := missing["$ref"]; ok {
		t.Fatal("missing fragment left an unresolved $ref")
	}

	components, _ := spec["components"].(map[string]any)
	if _, ok := components["x-ops"]; ok {
		t.Fatal("components.x-ops was not removed")
	}
}

func assertOpenAPIRefsResolve(t *testing.T, spec map[string]any) {
	t.Helper()

	refs := make(map[string]struct{})
	var walk func(any)
	walk = func(node any) {
		switch value := node.(type) {
		case map[string]any:
			for key, child := range value {
				if key == "$ref" {
					if ref, ok := child.(string); ok {
						refs[ref] = struct{}{}
					}
					continue
				}
				walk(child)
			}
		case []any:
			for _, child := range value {
				walk(child)
			}
		}
	}
	walk(spec)

	for ref := range refs {
		if !strings.HasPrefix(ref, "#/") {
			t.Errorf("external $ref %q would depend on request or deployment context", ref)
			continue
		}
		var cursor any = spec
		for _, segment := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
			segment = strings.ReplaceAll(strings.ReplaceAll(segment, "~1", "/"), "~0", "~")
			object, ok := cursor.(map[string]any)
			if !ok {
				t.Errorf("unresolved $ref %q", ref)
				break
			}
			cursor, ok = object[segment]
			if !ok {
				t.Errorf("unresolved $ref %q", ref)
				break
			}
		}
	}
}
