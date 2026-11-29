package apiv1

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/ledger"
)

const stockAdjustmentsPath = "/stock-adjustments"

func registerStockAdjustmentRoutes(v1 *router.RouterGroup[*core.RequestEvent], keys *Keys, limits *requestLimits) {
	route := func(write bool, run resourceOperation) func(*core.RequestEvent) error {
		return resourceRouteInSection(keys, limits, "stock-adjustments", auth.SectionInventory, write, run)
	}
	v1.GET(stockAdjustmentsPath, route(false, listStockAdjustments))
	v1.GET(stockAdjustmentsPath+"/{id}", route(false, showStockAdjustment))
	v1.POST(stockAdjustmentsPath, route(true, saveStockAdjustment))
	v1.PATCH(stockAdjustmentsPath+"/{id}", route(true, saveStockAdjustment))
	v1.PUT(stockAdjustmentsPath+"/{id}", route(true, saveStockAdjustment))
	v1.POST(stockAdjustmentsPath+"/{id}/post", route(true, postStockAdjustment))
	v1.DELETE(stockAdjustmentsPath+"/{id}", route(true, deleteStockAdjustment))
}

type stockAdjustmentLine struct {
	ID        int64   `json:"id"`
	ItemID    int64   `json:"item_id"`
	QtyChange string  `json:"qty_change"`
	UnitCost  int64   `json:"unit_cost_cents"`
	Notes     *string `json:"notes"`
}

type stockAdjustmentResource struct {
	ID             int64                 `json:"id"`
	AdjustmentNo   string                `json:"adjustment_no"`
	AdjustmentDate string                `json:"adjustment_date"`
	Reason         string                `json:"reason"`
	Notes          *string               `json:"notes"`
	JournalEntryID *int64                `json:"journal_entry_id"`
	PostedAt       *string               `json:"posted_at"`
	VoidedAt       *string               `json:"voided_at"`
	Lines          []stockAdjustmentLine `json:"lines"`
}

// stockAdjustmentListResource mirrors the Laravel index response, whose
// resource wraps lines in whenLoaded('lines') and the controller does not eager
// load them: the key is absent from list rows and present (possibly []) on show
// and write responses.
type stockAdjustmentListResource struct {
	ID             int64   `json:"id"`
	AdjustmentNo   string  `json:"adjustment_no"`
	AdjustmentDate string  `json:"adjustment_date"`
	Reason         string  `json:"reason"`
	Notes          *string `json:"notes"`
	JournalEntryID *int64  `json:"journal_entry_id"`
	PostedAt       *string `json:"posted_at"`
	VoidedAt       *string `json:"voided_at"`
}

func stockAdjustmentProjection(doc ledger.StockAdjustmentResult) (stockAdjustmentResource, error) {
	posted, err := formatJournalTimestamp(doc.PostedAt)
	if err != nil {
		return stockAdjustmentResource{}, err
	}
	voided, err := formatJournalTimestamp(doc.VoidedAt)
	if err != nil {
		return stockAdjustmentResource{}, err
	}
	result := stockAdjustmentResource{
		ID: doc.ID, AdjustmentNo: doc.AdjustmentNo, AdjustmentDate: doc.AdjustmentDate,
		Reason: doc.Reason, Notes: nullableText(doc.Notes), PostedAt: posted, VoidedAt: voided,
		Lines: make([]stockAdjustmentLine, len(doc.Lines)),
	}
	if doc.JournalEntryID != 0 {
		result.JournalEntryID = &doc.JournalEntryID
	}
	for i, line := range doc.Lines {
		result.Lines[i] = stockAdjustmentLine{ID: line.ID, ItemID: line.ItemID, QtyChange: line.QtyChange,
			UnitCost: line.UnitCostCents, Notes: nullableText(line.Notes)}
	}
	return result, nil
}

func stockAdjustmentRecord(e *core.RequestEvent, app core.App, tenant *access.AuthorizedTenant) (*core.Record, error) {
	id, err := bankingPublicID(e.Request.PathValue("id"))
	if err != nil {
		return nil, err
	}
	rec, err := app.FindFirstRecordByFilter(ledger.CollectionStockAdjustments, "company = {:company} && public_id = {:id}",
		dbx.Params{"company": tenant.Company.Id, "id": id})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, access.ErrCrossTenantRecord
	}
	return rec, err
}

func listStockAdjustments(e *core.RequestEvent, app core.App, tenant *access.AuthorizedTenant, _ *access.Access) (int, any, error) {
	return listNumberedCollection(e, app, tenant, numberedCollectionView{
		table: ledger.CollectionStockAdjustments, date: "adjustment_date", number: "adjustment_no", reference: "notes",
		sorts: map[string]string{"adjustment_date": "adjustment_date", "adjustment_no": "adjustment_no", "id": "public_id"},
	}, func(tx core.App, row *core.Record) (stockAdjustmentListResource, error) {
		doc, err := ledger.ReadStockAdjustment(tx, row)
		if err != nil {
			return stockAdjustmentListResource{}, err
		}
		resource, err := stockAdjustmentProjection(doc)
		if err != nil {
			return stockAdjustmentListResource{}, err
		}
		return stockAdjustmentListResource{
			ID: resource.ID, AdjustmentNo: resource.AdjustmentNo, AdjustmentDate: resource.AdjustmentDate,
			Reason: resource.Reason, Notes: resource.Notes, JournalEntryID: resource.JournalEntryID,
			PostedAt: resource.PostedAt, VoidedAt: resource.VoidedAt,
		}, nil
	})
}

func showStockAdjustment(e *core.RequestEvent, app core.App, tenant *access.AuthorizedTenant, _ *access.Access) (int, any, error) {
	row, err := stockAdjustmentRecord(e, app, tenant)
	if err != nil {
		return 0, nil, err
	}
	document, err := ledger.ReadStockAdjustment(app, row)
	return respondStockAdjustment(http.StatusOK, document, err)
}

func saveStockAdjustment(e *core.RequestEvent, app core.App, tenant *access.AuthorizedTenant, policy *access.Access) (int, any, error) {
	status := http.StatusCreated
	var id int64
	if e.Request.PathValue("id") != "" {
		row, err := stockAdjustmentRecord(e, app, tenant)
		if err != nil {
			return 0, nil, err
		}
		id, status = row.GetInt64("public_id"), http.StatusOK
	}
	var input struct {
		Post   *bool  `json:"post"`
		No     string `json:"adjustment_no"`
		Date   string `json:"adjustment_date"`
		Reason string `json:"reason"`
		Notes  string `json:"notes"`
		Lines  []struct {
			ItemID int64           `json:"item_id"`
			Qty    json.RawMessage `json:"qty_change"`
			Cost   *int64          `json:"unit_cost_cents"`
			Notes  string          `json:"notes"`
		} `json:"lines"`
	}
	if err := decodeBody(e, &input, true); err != nil {
		return 0, nil, &validationError{map[string][]string{"body": {"Submit one valid stock adjustment."}}}
	}
	if utf8.RuneCountInString(input.Notes) > 2000 {
		return 0, nil, &validationError{map[string][]string{"notes": {"The notes field must not exceed 2000 characters."}}}
	}
	stock := ledger.StockAdjustmentInput{ID: id, AdjustmentNo: input.No, AdjustmentDate: input.Date,
		Reason: input.Reason, Notes: input.Notes, Lines: make([]ledger.StockAdjustmentLineInput, 0, len(input.Lines))}
	for _, line := range input.Lines {
		qty := strings.TrimSpace(string(line.Qty))
		if strings.HasPrefix(qty, `"`) {
			if err := json.Unmarshal(line.Qty, &qty); err != nil {
				return 0, nil, &validationError{map[string][]string{"qty_change": {"Enter a signed quantity."}}}
			}
		}
		if line.Cost != nil && (*line.Cost < 0 || *line.Cost > 999999999999) {
			return 0, nil, &validationError{map[string][]string{"unit_cost_cents": {"Enter a valid unit cost."}}}
		}
		stock.Lines = append(stock.Lines, ledger.StockAdjustmentLineInput{ItemID: line.ItemID,
			QtyChange: qty, UnitCostCents: line.Cost, Notes: line.Notes})
	}
	service := ledger.NewService(app, policy)
	result, err := service.CreateStockAdjustment(e.Request.Context(), tenant.Principal, tenant.Company.Id, stock)
	if err == nil && id == 0 && (input.Post == nil || *input.Post) {
		result, err = service.PostStockAdjustment(e.Request.Context(), tenant.Principal, tenant.Company.Id, result.ID, 0)
	}
	return respondStockAdjustment(status, result, err)
}

func postStockAdjustment(e *core.RequestEvent, app core.App, tenant *access.AuthorizedTenant, policy *access.Access) (int, any, error) {
	row, err := stockAdjustmentRecord(e, app, tenant)
	if err != nil {
		return 0, nil, err
	}
	doc, err := ledger.NewService(app, policy).PostStockAdjustment(e.Request.Context(), tenant.Principal, tenant.Company.Id, row.GetInt64("public_id"), 0)
	return respondStockAdjustment(http.StatusOK, doc, err)
}

func deleteStockAdjustment(e *core.RequestEvent, app core.App, tenant *access.AuthorizedTenant, policy *access.Access) (int, any, error) {
	row, err := stockAdjustmentRecord(e, app, tenant)
	if err != nil {
		return 0, nil, err
	}
	service := ledger.NewService(app, policy)
	id := row.GetInt64("public_id")
	if row.GetString("status") == "draft" {
		return http.StatusNoContent, nil, stockAdjustmentError(service.DeleteDraftStockAdjustment(e.Request.Context(), tenant.Principal, tenant.Company.Id, id))
	}
	doc, err := service.VoidStockAdjustment(e.Request.Context(), tenant.Principal, tenant.Company.Id, id)
	return respondStockAdjustment(http.StatusOK, doc, err)
}

func respondStockAdjustment(status int, doc ledger.StockAdjustmentResult, err error) (int, any, error) {
	if err != nil {
		return 0, nil, stockAdjustmentError(err)
	}
	result, err := stockAdjustmentProjection(doc)
	return status, envelope{Data: result}, err
}

func stockAdjustmentError(err error) error {
	switch {
	case errors.Is(err, ledger.ErrInventoryConflict):
		return &clientError{http.StatusConflict, ledgerDocumentMessage(err)}
	case errors.Is(err, ledger.ErrItemNotFound), errors.Is(err, ledger.ErrInsufficientStock), errors.Is(err, ledger.ErrInvalidInventory):
		return &validationError{map[string][]string{"lines": {ledgerDocumentMessage(err)}}}
	default:
		return mapLedgerDocumentError(err)
	}
}
