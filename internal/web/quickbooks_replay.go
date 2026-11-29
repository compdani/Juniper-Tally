package web

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/filesystem"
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
//
// A commit stages the source files and enqueues the one durable replay handler;
// it never parses or posts the ledger in the request cycle. Preview stays
// synchronous because it writes nothing.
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
		names := make([]string, 0, len(fileHeaders))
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
			names = append(names, fh.Filename)
		}

		var accountTypes []byte
		var accountTypesName string
		if tf, header, err := e.Request.FormFile("account_types_file"); err == nil {
			data, readErr := io.ReadAll(io.LimitReader(tf, quickBooksChartMaxUpload))
			_ = tf.Close()
			if readErr == nil {
				accountTypes = data
				accountTypesName = header.Filename
			}
		}

		if mode == "commit" {
			run, err := service.StartOrResumeQuickBooksMigration(e.Request.Context(), tenant.Principal, tenant.Company.Id, "", "")
			if err != nil {
				return quickBooksWizardError(e, err)
			}
			uploadIDs := make([]string, 0, len(payloads))
			for i, data := range payloads {
				rec, err := stageQuickBooksReplayFile(e.App, tenant, run.ID, "general_ledger", names[i], data)
				if err != nil {
					return e.InternalServerError("Failed to persist staged upload.", err)
				}
				uploadIDs = append(uploadIDs, rec.Id)
			}
			accountTypesID := ""
			if len(accountTypes) > 0 {
				step := "general_ledger"
				if autoCreate && format != "iif" {
					step = "chart_of_accounts"
				}
				rec, err := stageQuickBooksReplayFile(e.App, tenant, run.ID, step, accountTypesName, accountTypes)
				if err != nil {
					return e.InternalServerError("Failed to persist staged account listing.", err)
				}
				accountTypesID = rec.Id
			}
			job, err := service.EnqueueQuickBooksReplayJob(e.Request.Context(), tenant.Principal, tenant.Company.Id, ledger.QuickBooksReplayJobPayload{
				UploadIDs:            uploadIDs,
				AccountTypesUploadID: accountTypesID,
				SourceFormat:         format,
				AutoCreateAccounts:   autoCreate,
				LinkContactNames:     linkContacts,
				ReconstructDocuments: reconstructDocs,
			})
			if err != nil {
				return quickBooksJobError(e, err)
			}
			return e.JSON(http.StatusAccepted, job)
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
			} else if len(accountTypes) > 0 {
				if parsedHints, err := quickbooks.ParseTypeHints(bytes.NewReader(accountTypes)); err == nil {
					hints = parsedHints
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

		result, err := service.PreviewQuickBooksReplay(e.Request.Context(), tenant.Principal, tenant.Company.Id, sources, ledger.QuickBooksReplayOptions{
			AutoCreateAccounts:   autoCreate,
			LinkContactNames:     linkContacts,
			ReconstructDocuments: reconstructDocs,
			TypeHints:            hints,
		})
		if err != nil {
			return access.ToAPIError(e, err)
		}
		return e.JSON(http.StatusOK, result)
	})
}

func stageQuickBooksReplayFile(app core.App, tenant *access.AuthorizedTenant, runID, step, filename string, data []byte) (*core.Record, error) {
	sum := sha256.Sum256(data)
	pbFile, err := filesystem.NewFileFromBytes(data, filename)
	if err != nil {
		return nil, err
	}
	col, err := app.FindCollectionByNameOrId(ledger.CollectionQuickBooksUploads)
	if err != nil {
		return nil, err
	}
	rec := core.NewRecord(col)
	rec.Set("company", tenant.Company.Id)
	rec.Set("run", runID)
	rec.Set("step", step)
	rec.Set("filename", filename)
	rec.Set("sha256", hex.EncodeToString(sum[:]))
	rec.Set("size_bytes", int64(len(data)))
	rec.Set("file", pbFile)
	if tenant.Principal.Kind == access.ActorStaff {
		rec.Set("uploaded_by", tenant.Principal.ActorID)
	}
	if err := app.Save(rec); err != nil {
		return nil, err
	}
	return rec, nil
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
