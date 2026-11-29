package web

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/ledger"
)

const (
	itemCategoriesPath     = APIPrefix + "/companies/{slug}/item-categories"
	itemsPath              = APIPrefix + "/companies/{slug}/items"
	stockAdjustmentsPath   = APIPrefix + "/companies/{slug}/stock-adjustments"
	inventoryValuationPath = APIPrefix + "/companies/{slug}/reports/inventory-valuation"
)

// RegisterInventoryRoutes exposes item categories, items, stock adjustments,
// and the inventory valuation report. Writes are authorized again inside the
// ledger transaction.
func RegisterInventoryRoutes(r *router.Router[*core.RequestEvent], policy *access.Access, service *ledger.Service) {
	r.GET(itemCategoriesPath, func(e *core.RequestEvent) error {
		return listItemCategories(e, policy)
	})
	r.POST(itemCategoriesPath, func(e *core.RequestEvent) error {
		return createItemCategory(e, policy, service)
	})
	r.GET(itemsPath, func(e *core.RequestEvent) error {
		return listItems(e, policy)
	})
	r.POST(itemsPath, func(e *core.RequestEvent) error {
		return saveItem(e, policy, service, true)
	})
	r.GET(itemsPath+"/{id}", func(e *core.RequestEvent) error {
		return viewItem(e, policy)
	})
	r.PUT(itemsPath+"/{id}", func(e *core.RequestEvent) error {
		return saveItem(e, policy, service, false)
	})
	r.GET(stockAdjustmentsPath, func(e *core.RequestEvent) error {
		return listStockAdjustments(e, policy)
	})
	r.POST(stockAdjustmentsPath, func(e *core.RequestEvent) error {
		return createStockAdjustment(e, policy, service)
	})
	r.GET(stockAdjustmentsPath+"/{id}", func(e *core.RequestEvent) error {
		return viewStockAdjustment(e, policy)
	})
	r.POST(stockAdjustmentsPath+"/{id}/actions/post", func(e *core.RequestEvent) error {
		return postStockAdjustment(e, policy, service)
	})
	r.POST(stockAdjustmentsPath+"/{id}/actions/void", func(e *core.RequestEvent) error {
		return voidStockAdjustment(e, policy, service)
	})
	r.GET(inventoryValuationPath, func(e *core.RequestEvent) error {
		return inventoryValuation(e, policy, service)
	})
	r.GET(inventorySettingsPath, func(e *core.RequestEvent) error {
		return serveInventorySettings(e, policy)
	})
	r.PUT(inventorySettingsPath, func(e *core.RequestEvent) error {
		return saveInventorySettings(e, policy)
	})
	r.GET(APIPrefix+"/companies/{slug}/inventory/items/{id}/stock-history", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionInventory)
		if err != nil {
			return err
		}
		id, err := positivePublicID(e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("The requested item wasn't found.", nil)
		}
		query := e.Request.URL.Query()
		through := strings.TrimSpace(query.Get("through"))
		if through == "" {
			through = "9999-12-31"
		}
		rows, err := service.StockHistory(e.Request.Context(), tenant.Principal, tenant.Company.Id, id, strings.TrimSpace(query.Get("from")), through)
		if err != nil {
			return inventoryAPIError(e, err)
		}
		return e.JSON(http.StatusOK, map[string]any{"items": rows})
	})
}

func createItemCategory(e *core.RequestEvent, policy *access.Access, service *ledger.Service) error {
	tenant, err := authorizeInventoryRoute(e, policy, auth.SectionInventory)
	if err != nil {
		return err
	}
	var input ledger.ItemCategoryInput
	if err := decodeStrictJSON(e, &input); err != nil {
		return err
	}
	result, err := service.SaveItemCategory(e.Request.Context(), tenant.Principal, tenant.Company.Id, input)
	if err != nil {
		return inventoryAPIError(e, err)
	}
	return e.JSON(http.StatusCreated, result)
}

func saveItem(e *core.RequestEvent, policy *access.Access, service *ledger.Service, create bool) error {
	tenant, err := authorizeInventoryRoute(e, policy, auth.SectionInventory)
	if err != nil {
		return err
	}
	var body struct {
		ledger.ItemInput
		DefaultTaxCodeID          *int64 `json:"default_tax_code_id"`
		DefaultSecondaryTaxCodeID *int64 `json:"default_secondary_tax_code_id"`
	}
	if err := decodeStrictJSON(e, &body); err != nil || body.ID != 0 {
		if err != nil {
			return err
		}
		return e.BadRequestError("Submit one valid item without a body ID.", nil)
	}
	input := body.ItemInput
	if body.DefaultTaxCodeID != nil {
		if *body.DefaultTaxCodeID < 0 {
			return e.BadRequestError("The selected default tax code is invalid.", nil)
		}
		input.DefaultTaxCodeSet = true
		input.DefaultTaxCodeID = *body.DefaultTaxCodeID
	}
	if body.DefaultSecondaryTaxCodeID != nil {
		if *body.DefaultSecondaryTaxCodeID < 0 {
			return e.BadRequestError("The selected secondary default tax code is invalid.", nil)
		}
		input.DefaultSecondaryTaxCodeSet = true
		input.DefaultSecondaryTaxCodeID = *body.DefaultSecondaryTaxCodeID
	}
	status := http.StatusCreated
	if !create {
		input.ID, err = positivePublicID(e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("The requested item wasn't found.", nil)
		}
		status = http.StatusOK
	}
	result, err := service.SaveItem(e.Request.Context(), tenant.Principal, tenant.Company.Id, input)
	if err != nil {
		return inventoryAPIError(e, err)
	}
	view, err := loadItemView(e.App, tenant.Company.Id, result.ID)
	if err != nil {
		return e.InternalServerError("Couldn't load the saved item.", err)
	}
	return e.JSON(status, view)
}

// itemView extends the ledger item projection with the optional staff tax
// defaults. The ledger result deliberately omits relation public IDs.
type itemView struct {
	ledger.ItemResult
	RecordID                  string `json:"record_id"`
	DefaultTaxCodeID          int64  `json:"default_tax_code_id"`
	DefaultSecondaryTaxCodeID int64  `json:"default_secondary_tax_code_id"`
}

func loadItemView(app core.App, companyID string, publicID int64) (itemView, error) {
	rows := make([]itemListRow, 0, 1)
	err := app.DB().NewQuery(itemSelectSQL + `
		WHERE item.company = {:company} AND item.deleted_at = '' AND item.public_id = {:id}
		LIMIT 1
	`).Bind(dbx.Params{"company": companyID, "id": publicID}).All(&rows)
	if err != nil {
		return itemView{}, err
	}
	if len(rows) == 0 {
		return itemView{}, sql.ErrNoRows
	}
	item := rows[0].itemView()
	if item.Type == "bundle" {
		item.Components, err = ledger.LoadItemComponents(app, companyID, item.RecordID)
	}
	return item, err
}

func createStockAdjustment(e *core.RequestEvent, policy *access.Access, service *ledger.Service) error {
	tenant, err := authorizeInventoryRoute(e, policy, auth.SectionInventory)
	if err != nil {
		return err
	}
	var input ledger.StockAdjustmentInput
	if err := decodeStrictJSON(e, &input); err != nil {
		return err
	}
	result, err := service.CreateStockAdjustment(e.Request.Context(), tenant.Principal, tenant.Company.Id, input)
	if err != nil {
		return inventoryAPIError(e, err)
	}
	return e.JSON(http.StatusCreated, result)
}

func postStockAdjustment(e *core.RequestEvent, policy *access.Access, service *ledger.Service) error {
	tenant, err := authorizeInventoryRoute(e, policy, auth.SectionInventory)
	if err != nil {
		return err
	}
	id, err := positivePublicID(e.Request.PathValue("id"))
	if err != nil {
		return e.NotFoundError("The requested stock adjustment wasn't found.", nil)
	}
	var body struct {
		OffsetAccountID int64 `json:"offset_account_id"`
	}
	if err := decodeStrictJSON(e, &body); err != nil {
		return err
	}
	result, err := service.PostStockAdjustment(e.Request.Context(), tenant.Principal, tenant.Company.Id, id, body.OffsetAccountID)
	if err != nil {
		return inventoryAPIError(e, err)
	}
	return e.JSON(http.StatusOK, result)
}

func voidStockAdjustment(e *core.RequestEvent, policy *access.Access, service *ledger.Service) error {
	tenant, err := authorizeInventoryRoute(e, policy, auth.SectionInventory)
	if err != nil {
		return err
	}
	id, err := positivePublicID(e.Request.PathValue("id"))
	if err != nil {
		return e.NotFoundError("The requested stock adjustment wasn't found.", nil)
	}
	if e.Request.ContentLength > 0 {
		var body struct{}
		if err := decodeStrictJSON(e, &body); err != nil {
			return err
		}
	}
	result, err := service.VoidStockAdjustment(e.Request.Context(), tenant.Principal, tenant.Company.Id, id)
	if err != nil {
		return inventoryAPIError(e, err)
	}
	return e.JSON(http.StatusOK, result)
}

func inventoryValuation(e *core.RequestEvent, policy *access.Access, service *ledger.Service) error {
	tenant, err := authorizeInventoryReadRoute(e, policy)
	if err != nil {
		return err
	}
	asOf := strings.TrimSpace(e.Request.URL.Query().Get("as_of"))
	report, err := service.InventoryValuation(e.Request.Context(), tenant.Principal, tenant.Company.Id, asOf)
	if err != nil {
		return inventoryAPIError(e, err)
	}
	return e.JSON(http.StatusOK, report)
}

func listItemCategories(e *core.RequestEvent, policy *access.Access) error {
	tenant, limit, after, err := inventoryPage(e, policy, auth.SectionInventory)
	if err != nil {
		return err
	}
	items := make([]ledger.ItemCategoryResult, 0)
	err = e.App.DB().NewQuery(`
		SELECT public_id AS id, name, created, updated
		FROM item_categories
		WHERE company = {:company} AND public_id > {:after}
		ORDER BY public_id
		LIMIT {:limit}
	`).Bind(dbx.Params{
		"company": tenant.Company.Id,
		"after":   after,
		"limit":   limit + 1,
	}).WithContext(e.Request.Context()).All(&items)
	if err != nil {
		return e.InternalServerError("Couldn't load item categories.", err)
	}
	next, page := inventoryNext(items, limit, func(item ledger.ItemCategoryResult) int64 { return item.ID })
	return e.JSON(http.StatusOK, struct {
		Items     []ledger.ItemCategoryResult `json:"items"`
		NextAfter *int64                      `json:"next_after"`
	}{page, next})
}

func listItems(e *core.RequestEvent, policy *access.Access) error {
	tenant, limit, after, err := inventoryPage(e, policy, auth.SectionInventory)
	if err != nil {
		return err
	}
	rows := make([]itemListRow, 0)
	err = e.App.DB().NewQuery(itemSelectSQL + `
		WHERE item.company = {:company} AND item.deleted_at = '' AND item.public_id > {:after}
		ORDER BY item.public_id
		LIMIT {:limit}
	`).Bind(dbx.Params{
		"company": tenant.Company.Id,
		"after":   after,
		"limit":   limit + 1,
	}).WithContext(e.Request.Context()).All(&rows)
	if err != nil {
		return e.InternalServerError("Couldn't load items.", err)
	}
	next, page := inventoryNext(rows, limit, func(row itemListRow) int64 { return row.ID })
	items := make([]itemView, len(page))
	for i, row := range page {
		items[i] = row.itemView()
	}
	return e.JSON(http.StatusOK, struct {
		Items     []itemView `json:"items"`
		NextAfter *int64     `json:"next_after"`
	}{items, next})
}

func viewItem(e *core.RequestEvent, policy *access.Access) error {
	tenant, err := authorizeInventoryRoute(e, policy, auth.SectionInventory)
	if err != nil {
		return err
	}
	id, err := positivePublicID(e.Request.PathValue("id"))
	if err != nil {
		return e.NotFoundError("The requested item wasn't found.", nil)
	}
	item, err := loadItemView(e.App, tenant.Company.Id, id)
	if errors.Is(err, sql.ErrNoRows) {
		return e.NotFoundError("The requested item wasn't found.", nil)
	}
	if err != nil {
		return e.InternalServerError("Couldn't load the item.", err)
	}
	return e.JSON(http.StatusOK, item)
}

func listStockAdjustments(e *core.RequestEvent, policy *access.Access) error {
	tenant, limit, after, err := inventoryPage(e, policy, auth.SectionInventory)
	if err != nil {
		return err
	}
	rows := make([]stockAdjustmentListRow, 0)
	err = e.App.DB().NewQuery(`
		SELECT adjustment.public_id AS id, adjustment.adjustment_no, adjustment.adjustment_date,
		       adjustment.reason, adjustment.notes, adjustment.status,
		       COALESCE(journal.public_id, 0) AS journal_entry_id,
		       adjustment.posted_at, adjustment.voided_at, adjustment.created, adjustment.updated
		FROM stock_adjustments AS adjustment
		LEFT JOIN journal_entries AS journal ON journal.id = adjustment.journal_entry
		WHERE adjustment.company = {:company} AND adjustment.public_id > {:after}
		ORDER BY adjustment.public_id
		LIMIT {:limit}
	`).Bind(dbx.Params{
		"company": tenant.Company.Id,
		"after":   after,
		"limit":   limit + 1,
	}).WithContext(e.Request.Context()).All(&rows)
	if err != nil {
		return e.InternalServerError("Couldn't load stock adjustments.", err)
	}
	next, page := inventoryNext(rows, limit, func(row stockAdjustmentListRow) int64 { return row.ID })
	items := make([]ledger.StockAdjustmentResult, len(page))
	for i, row := range page {
		items[i] = row.result(nil)
	}
	return e.JSON(http.StatusOK, struct {
		Items     []ledger.StockAdjustmentResult `json:"items"`
		NextAfter *int64                         `json:"next_after"`
	}{items, next})
}

func viewStockAdjustment(e *core.RequestEvent, policy *access.Access) error {
	tenant, err := authorizeInventoryRoute(e, policy, auth.SectionInventory)
	if err != nil {
		return err
	}
	id, err := positivePublicID(e.Request.PathValue("id"))
	if err != nil {
		return e.NotFoundError("The requested stock adjustment wasn't found.", nil)
	}
	rows := make([]stockAdjustmentListRow, 0, 1)
	err = e.App.DB().NewQuery(`
		SELECT adjustment.public_id AS id, adjustment.adjustment_no, adjustment.adjustment_date,
		       adjustment.reason, adjustment.notes, adjustment.status,
		       COALESCE(journal.public_id, 0) AS journal_entry_id,
		       adjustment.posted_at, adjustment.voided_at, adjustment.created, adjustment.updated,
		       adjustment.id AS record_id
		FROM stock_adjustments AS adjustment
		LEFT JOIN journal_entries AS journal ON journal.id = adjustment.journal_entry
		WHERE adjustment.company = {:company} AND adjustment.public_id = {:id}
		LIMIT 1
	`).Bind(dbx.Params{"company": tenant.Company.Id, "id": id}).WithContext(e.Request.Context()).All(&rows)
	if err != nil {
		return e.InternalServerError("Couldn't load the stock adjustment.", err)
	}
	if len(rows) == 0 {
		return e.NotFoundError("The requested stock adjustment wasn't found.", nil)
	}
	lines := make([]stockAdjustmentLineRow, 0)
	err = e.App.DB().NewQuery(`
		SELECT line.public_id AS id, item.public_id AS item_id, line.qty_change,
		       line.unit_cost_cents, line.value_cents, line.line_order
		FROM stock_adjustment_lines AS line
		INNER JOIN items AS item ON item.id = line.item
		WHERE line.company = {:company} AND line.stock_adjustment = {:adjustment}
		ORDER BY line.line_order, line.public_id
	`).Bind(dbx.Params{"company": tenant.Company.Id, "adjustment": rows[0].RecordID}).WithContext(e.Request.Context()).All(&lines)
	if err != nil {
		return e.InternalServerError("Couldn't load the stock adjustment lines.", err)
	}
	mapped := make([]ledger.StockAdjustmentLineResult, len(lines))
	for i, line := range lines {
		mapped[i] = line.result()
	}
	return e.JSON(http.StatusOK, rows[0].result(mapped))
}

func inventoryPage(e *core.RequestEvent, policy *access.Access, section auth.Section) (*access.AuthorizedTenant, int64, int64, error) {
	tenant, err := authorizeInventoryRoute(e, policy, section)
	if err != nil {
		return nil, 0, 0, err
	}
	limit := int64(50)
	if raw := e.Request.URL.Query().Get("limit"); raw != "" {
		limit, err = positivePublicID(raw)
		if err != nil || limit > 100 {
			return nil, 0, 0, e.BadRequestError("The limit must be between 1 and 100.", nil)
		}
	}
	var after int64
	if raw := e.Request.URL.Query().Get("after"); raw != "" {
		after, err = positivePublicID(raw)
		if err != nil {
			return nil, 0, 0, e.BadRequestError("Use a valid ID as the cursor.", nil)
		}
	}
	return tenant, limit, after, nil
}

func inventoryNext[T any](items []T, limit int64, id func(T) int64) (*int64, []T) {
	if int64(len(items)) <= limit {
		return nil, items
	}
	items = items[:limit]
	next := id(items[len(items)-1])
	return &next, items
}

func authorizeInventoryRoute(e *core.RequestEvent, policy *access.Access, section auth.Section) (*access.AuthorizedTenant, error) {
	e.Response.Header().Set("Cache-Control", "no-store")
	if policy == nil {
		return nil, e.InternalServerError("Inventory routes are not configured.", nil)
	}
	return authorizeSectionRoute(e, policy, section)
}

func authorizeInventoryReadRoute(e *core.RequestEvent, policy *access.Access) (*access.AuthorizedTenant, error) {
	e.Response.Header().Set("Cache-Control", "no-store")
	if policy == nil {
		return nil, e.InternalServerError("Inventory routes are not configured.", nil)
	}
	actor, err := policy.AuthenticateRequest(e.App, e)
	if err != nil {
		return nil, access.ToAPIError(e, err)
	}
	tenant, err := policy.AuthorizeSection(e.App, actor, e.Request.PathValue("slug"), auth.SectionInventory)
	if err == nil {
		return tenant, nil
	}
	if inventoryAuthStop(err) {
		return nil, access.ToAPIError(e, err)
	}
	tenant, err = policy.AuthorizeSection(e.App, actor, e.Request.PathValue("slug"), auth.SectionReports)
	if err != nil {
		return nil, access.ToAPIError(e, err)
	}
	return tenant, nil
}

func inventoryAuthStop(err error) bool {
	return errors.Is(err, access.ErrAccessDenied) ||
		errors.Is(err, access.ErrUnauthenticated) ||
		errors.Is(err, access.ErrAccountIneligible) ||
		errors.Is(err, access.ErrAudienceForbidden) ||
		errors.Is(err, access.ErrLegalAcceptanceRequired) ||
		errors.Is(err, access.ErrCompanySetupIncomplete) ||
		errors.Is(err, access.ErrMaintenanceMode) ||
		errors.Is(err, access.ErrInvalidActor)
}

func inventoryAPIError(e *core.RequestEvent, err error) error {
	switch {
	case errors.Is(err, ledger.ErrInvalidInventory),
		errors.Is(err, ledger.ErrInvalidDate),
		errors.Is(err, ledger.ErrInvalidDecimal),
		errors.Is(err, ledger.ErrAmountRange),
		errors.Is(err, ledger.ErrUnbalanced):
		return e.BadRequestError("The inventory request contains invalid fields.", nil)
	case errors.Is(err, ledger.ErrItemNotFound):
		return e.NotFoundError("The requested inventory record wasn't found.", nil)
	case errors.Is(err, ledger.ErrInventoryConflict):
		return e.Error(http.StatusConflict, "The inventory record changed or conflicts with an existing record.", nil)
	case errors.Is(err, ledger.ErrInsufficientStock):
		return e.Error(http.StatusUnprocessableEntity, "There isn't enough stock on hand for this adjustment.", nil)
	case errors.Is(err, ledger.ErrPeriodLocked):
		return e.Error(http.StatusLocked, "The selected posting period is locked.", nil)
	default:
		return access.ToAPIError(e, err)
	}
}

const itemSelectSQL = `
	SELECT item.public_id AS id, item.id AS record_id, item.sku, item.name, item.description, item.type,
	       item.track_inventory, item.default_price_cents, item.reorder_point,
	       item.qty_on_hand, item.avg_cost_cents, item.is_active AS active,
	       item.created, item.updated,
	       COALESCE(category.public_id, 0) AS item_category_id,
	       COALESCE(income.public_id, 0) AS income_account_id,
	       COALESCE(expense.public_id, 0) AS expense_account_id,
	       COALESCE(asset.public_id, 0) AS inventory_asset_account_id,
	       COALESCE(cogs.public_id, 0) AS cogs_account_id,
	       COALESCE(tax.public_id, 0) AS default_tax_code_id,
	       COALESCE(secondary.public_id, 0) AS default_secondary_tax_code_id
	FROM items AS item
	LEFT JOIN item_categories AS category ON category.id = item.item_category
	LEFT JOIN accounts AS income ON income.id = item.income_account
	LEFT JOIN accounts AS expense ON expense.id = item.expense_account
	LEFT JOIN accounts AS asset ON asset.id = item.inventory_asset_account
	LEFT JOIN accounts AS cogs ON cogs.id = item.cogs_account
	LEFT JOIN tax_codes AS tax ON tax.id = item.default_tax_code AND tax.company = item.company
	LEFT JOIN tax_codes AS secondary ON secondary.id = item.default_secondary_tax_code
	  AND secondary.company = item.company
`

type itemListRow struct {
	ID                      int64  `db:"id"`
	RecordID                string `db:"record_id"`
	ItemCategoryID          int64  `db:"item_category_id"`
	SKU                     string `db:"sku"`
	Name                    string `db:"name"`
	Description             string `db:"description"`
	Type                    string `db:"type"`
	TrackInventory          bool   `db:"track_inventory"`
	IncomeAccountID         int64  `db:"income_account_id"`
	ExpenseAccountID        int64  `db:"expense_account_id"`
	InventoryAssetAccountID int64  `db:"inventory_asset_account_id"`
	COGSAccountID           int64  `db:"cogs_account_id"`
	DefaultPriceCents       int64  `db:"default_price_cents"`
	ReorderPoint            string `db:"reorder_point"`
	QtyOnHand               string `db:"qty_on_hand"`
	AvgCostCents            int64  `db:"avg_cost_cents"`
	Active                  bool   `db:"active"`
	DefaultTaxCodeID        int64  `db:"default_tax_code_id"`
	DefaultSecondaryTaxID   int64  `db:"default_secondary_tax_code_id"`
	Created                 string `db:"created"`
	Updated                 string `db:"updated"`
}

func (row itemListRow) itemView() itemView {
	return itemView{
		ItemResult:                row.itemResult(),
		RecordID:                  row.RecordID,
		DefaultTaxCodeID:          row.DefaultTaxCodeID,
		DefaultSecondaryTaxCodeID: row.DefaultSecondaryTaxID,
	}
}

func (row itemListRow) itemResult() ledger.ItemResult {
	qty := row.QtyOnHand
	if qty == "" {
		qty = "0"
	}
	return ledger.ItemResult{
		ID:                      row.ID,
		ItemCategoryID:          row.ItemCategoryID,
		SKU:                     row.SKU,
		Name:                    row.Name,
		Description:             row.Description,
		Type:                    row.Type,
		TrackInventory:          row.TrackInventory,
		IncomeAccountID:         row.IncomeAccountID,
		ExpenseAccountID:        row.ExpenseAccountID,
		InventoryAssetAccountID: row.InventoryAssetAccountID,
		COGSAccountID:           row.COGSAccountID,
		DefaultPriceCents:       row.DefaultPriceCents,
		ReorderPoint:            row.ReorderPoint,
		QtyOnHand:               qty,
		AvgCostCents:            row.AvgCostCents,
		Active:                  row.Active,
		Created:                 row.Created,
		Updated:                 row.Updated,
	}
}

type stockAdjustmentListRow struct {
	ID             int64  `db:"id"`
	RecordID       string `db:"record_id"`
	AdjustmentNo   string `db:"adjustment_no"`
	AdjustmentDate string `db:"adjustment_date"`
	Reason         string `db:"reason"`
	Notes          string `db:"notes"`
	Status         string `db:"status"`
	JournalEntryID int64  `db:"journal_entry_id"`
	PostedAt       string `db:"posted_at"`
	VoidedAt       string `db:"voided_at"`
	Created        string `db:"created"`
	Updated        string `db:"updated"`
}

func (row stockAdjustmentListRow) result(lines []ledger.StockAdjustmentLineResult) ledger.StockAdjustmentResult {
	if lines == nil {
		lines = []ledger.StockAdjustmentLineResult{}
	}
	status := row.Status
	if status == "" {
		status = "draft"
	}
	return ledger.StockAdjustmentResult{
		ID:             row.ID,
		AdjustmentNo:   row.AdjustmentNo,
		AdjustmentDate: row.AdjustmentDate,
		Reason:         row.Reason,
		Notes:          row.Notes,
		Status:         status,
		JournalEntryID: row.JournalEntryID,
		PostedAt:       row.PostedAt,
		VoidedAt:       row.VoidedAt,
		Lines:          lines,
		Created:        row.Created,
		Updated:        row.Updated,
	}
}

type stockAdjustmentLineRow struct {
	ID            int64  `db:"id"`
	ItemID        int64  `db:"item_id"`
	QtyChange     string `db:"qty_change"`
	UnitCostCents int64  `db:"unit_cost_cents"`
	ValueCents    int64  `db:"value_cents"`
	LineOrder     int    `db:"line_order"`
}

func (row stockAdjustmentLineRow) result() ledger.StockAdjustmentLineResult {
	return ledger.StockAdjustmentLineResult{
		ID:            row.ID,
		ItemID:        row.ItemID,
		QtyChange:     row.QtyChange,
		UnitCostCents: row.UnitCostCents,
		ValueCents:    row.ValueCents,
		LineOrder:     row.LineOrder,
	}
}
