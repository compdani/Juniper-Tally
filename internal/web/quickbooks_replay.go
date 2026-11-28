package web

import (
	"bytes"
	"io"
	"net/http"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/ledger"
	"github.com/compdani/lineledger/internal/quickbooks"
)

const (
	quickBooksReplayMaxTotalBytes = 50 << 20
	quickBooksReplayPath          = APIPrefix + "/companies/{slug}/import-from-quickbooks/general-ledger/{mode}"
)

// RegisterQuickBooksReplay mounts the full-history General Ledger replay preview
// and commit routes accepting one or more QuickBooks Journal CSV or native IIF
// files plus an optional Account Listing CSV for type hints.
func RegisterQuickBooksReplay(r *router.Router[*core.RequestEvent], policy *access.Access, service *ledger.Service) {
	r.POST(quickBooksReplayPath, func(e *core.RequestEvent) error {
		mode := e.Request.PathValue("mode")
		if mode != "preview" && mode != "commit" {
			return e.NotFoundError("The requested import action wasn't found.", nil)
		}
		e.Response.Header().Set("Cache-Control", "no-store")
		tenant, err := authorizeQuickBooksRoute(e, policy)
		if err != nil {
			return err
		}

		e.Request.Body = http.MaxBytesReader(e.Response, e.Request.Body, quickBooksReplayMaxTotalBytes+(1<<16))
		if err := e.Request.ParseMultipartForm(8 << 20); err != nil {
			return e.BadRequestError("Upload one or more QuickBooks Journal CSV or IIF files up to 50 MB total.", nil)
		}

		format := strings.ToLower(strings.TrimSpace(e.Request.FormValue("source_format")))
		if format == "" {
			format = "csv"
		}
		if format != "csv" && format != "iif" {
			return e.BadRequestError("Unsupported source_format; use 'csv' or 'iif'.", nil)
		}

		autoCreate := parseFormBoolDefault(e.Request.FormValue("auto_create_accounts"), false)
		linkContacts := parseFormBoolDefault(e.Request.FormValue("link_contact_names"), true)
		reconstructDocs := parseFormBoolDefault(e.Request.FormValue("reconstruct_documents"), false)

		fileHeaders := e.Request.MultipartForm.File["files"]
		if len(fileHeaders) == 0 {
			fileHeaders = e.Request.MultipartForm.File["file"]
		}
		if len(fileHeaders) == 0 {
			return e.BadRequestError("Upload at least one QuickBooks export file in 'files' or 'file'.", nil)
		}

		var totalRead int64
		payloads := make([][]byte, 0, len(fileHeaders))
		for _, fh := range fileHeaders {
			f, err := fh.Open()
			if err != nil {
				return e.BadRequestError("Could not open uploaded file.", nil)
			}
			data, readErr := io.ReadAll(io.LimitReader(f, quickBooksReplayMaxTotalBytes-totalRead+1))
			_ = f.Close()
			if readErr != nil {
				return e.BadRequestError("Could not read uploaded file.", nil)
			}
			totalRead += int64(len(data))
			if totalRead > quickBooksReplayMaxTotalBytes {
				return e.BadRequestError("Combined upload size exceeds 50 MB.", nil)
			}
			payloads = append(payloads, data)
		}

		hints := quickbooks.TypeHints{
			ByCode: make(map[string]quickbooks.Subtype),
			ByName: make(map[string]quickbooks.Subtype),
		}
		if autoCreate {
			if format == "iif" {
				for _, data := range payloads {
					if iifTypes, err := quickbooks.ParseIIFAccountTypes(bytes.NewReader(data)); err == nil {
						for k, v := range iifTypes {
							if _, exists := hints.ByName[k]; !exists {
								hints.ByName[k] = v
							}
						}
					}
				}
			} else if tf, _, err := e.Request.FormFile("account_types_file"); err == nil {
				data, readErr := io.ReadAll(io.LimitReader(tf, quickBooksChartMaxUpload))
				_ = tf.Close()
				if readErr == nil {
					if parsedHints, err := quickbooks.ParseTypeHints(bytes.NewReader(data)); err == nil {
						hints = parsedHints
					}
				}
			}
		}

		sources := make([]ledger.QuickBooksReplaySource, 0, len(payloads))
		for _, data := range payloads {
			buf := data
			if format == "iif" {
				sources = append(sources, func() (ledger.QuickBooksTransactionStream, error) {
					return quickbooks.NewIIFReader(bytes.NewReader(buf))
				})
			} else {
				sources = append(sources, func() (ledger.QuickBooksTransactionStream, error) {
					return quickbooks.NewJournalCSVReader(bytes.NewReader(buf))
				})
			}
		}

		opts := ledger.QuickBooksReplayOptions{
			AutoCreateAccounts:   autoCreate,
			LinkContactNames:     linkContacts,
			ReconstructDocuments: reconstructDocs,
			TypeHints:            hints,
		}

		var result ledger.QuickBooksReplayResult
		if mode == "preview" {
			result, err = service.PreviewQuickBooksReplay(e.Request.Context(), tenant.Principal, tenant.Company.Id, sources, opts)
		} else {
			result, err = service.CommitQuickBooksReplay(e.Request.Context(), tenant.Principal, tenant.Company.Id, sources, opts)
		}
		if err != nil {
			return access.ToAPIError(e, err)
		}
		return e.JSON(http.StatusOK, result)
	})
}

func parseFormBoolDefault(raw string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return fallback
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}
