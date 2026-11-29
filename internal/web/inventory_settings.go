package web

import (
	"net/http"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/ledger"
)

const inventorySettingsPath = APIPrefix + "/companies/{slug}/settings/inventory"

type inventorySettingsResponse struct {
	CostingMethod               string `json:"costing_method"`
	CanChangeCostingMethod      bool   `json:"can_change_costing_method"`
	DefaultInventoryAccountID   int64  `json:"default_inventory_asset_account_id"`
	DefaultInventoryAccountName string `json:"default_inventory_asset_account_name,omitempty"`
	DefaultCOGSAccountID        int64  `json:"default_cogs_account_id"`
	DefaultCOGSAccountName      string `json:"default_cogs_account_name,omitempty"`
}

func serveInventorySettings(e *core.RequestEvent, policy *access.Access) error {
	e.Response.Header().Set("Cache-Control", "no-store")
	_, err := authorizeSectionRoute(e, policy, auth.SectionSettings)
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, inventorySettingsView(e.App, e.Request.PathValue("slug")))
}

func saveInventorySettings(e *core.RequestEvent, policy *access.Access) error {
	e.Response.Header().Set("Cache-Control", "no-store")
	tenant, err := authorizeSectionRoute(e, policy, auth.SectionSettings)
	if err != nil {
		return err
	}
	var body struct {
		CostingMethod             string `json:"costing_method"`
		DefaultInventoryAccountID int64  `json:"default_inventory_asset_account_id"`
		DefaultCOGSAccountID      int64  `json:"default_cogs_account_id"`
	}
	if err := decodeStrictJSON(e, &body); err != nil {
		return err
	}
	fields := map[string][]string{}
	costing := strings.TrimSpace(body.CostingMethod)
	if costing != "fifo" && costing != "weighted_average" {
		fields["costing_method"] = []string{"Choose FIFO or weighted average."}
	}
	accounts := make(map[string]*core.Record, 2)
	for field, id := range map[string]int64{
		"default_inventory_asset_account_id": body.DefaultInventoryAccountID,
		"default_cogs_account_id":            body.DefaultCOGSAccountID,
	} {
		if id == 0 {
			continue
		}
		rec, err := e.App.FindFirstRecordByFilter("accounts",
			"company = {:company} && public_id = {:id} && deleted_at = ''",
			map[string]any{"company": tenant.Company.Id, "id": id})
		if err != nil || rec == nil {
			fields[field] = []string{"The selected account is invalid."}
			continue
		}
		accounts[field] = rec
	}
	if len(fields) > 0 {
		return e.JSON(http.StatusUnprocessableEntity, map[string]any{
			"message": "The given data was invalid.",
			"errors":  fields,
		})
	}

	err = e.App.RunInTransaction(func(txApp core.App) error {
		company, err := txApp.FindRecordById(auth.CollectionCompanies, tenant.Company.Id)
		if err != nil {
			return err
		}
		apply := func(relation string, rec *core.Record) {
			if rec == nil {
				company.Set(relation, "")
				return
			}
			company.Set(relation, rec.Id)
		}
		apply("default_inventory_asset_account", accounts["default_inventory_asset_account_id"])
		apply("default_cogs_account", accounts["default_cogs_account_id"])
		// Laravel excludes costing_method from validation and the payload once
		// stock movements exist, so a change is ignored rather than refused.
		if inventoryCostingChangeable(txApp, tenant.Company.Id) {
			company.Set("inventory_costing_method", costing)
		}
		return txApp.Save(company)
	})
	if err != nil {
		return e.InternalServerError("Couldn't save the inventory settings.", err)
	}
	return e.JSON(http.StatusOK, inventorySettingsView(e.App, e.Request.PathValue("slug")))
}

func inventoryCostingChangeable(app core.App, companyID string) bool {
	var count int
	if err := app.DB().NewQuery(
		"SELECT COUNT(*) FROM " + ledger.CollectionStockMovements + " WHERE company = {:company}",
	).Bind(map[string]any{"company": companyID}).Row(&count); err != nil {
		return false
	}
	return count == 0
}

func inventorySettingsView(app core.App, slug string) inventorySettingsResponse {
	company, err := app.FindFirstRecordByFilter(auth.CollectionCompanies, "slug = {:slug}", map[string]any{"slug": slug})
	if err != nil {
		return inventorySettingsResponse{}
	}
	out := inventorySettingsResponse{
		CostingMethod:          company.GetString("inventory_costing_method"),
		CanChangeCostingMethod: inventoryCostingChangeable(app, company.Id),
	}
	if out.CostingMethod == "" {
		out.CostingMethod = "weighted_average"
	}
	project := func(relation string) (int64, string) {
		id := company.GetString(relation)
		if id == "" {
			return 0, ""
		}
		rec, err := app.FindRecordById("accounts", id)
		if err != nil || rec.GetString("company") != company.Id {
			return 0, ""
		}
		return int64(rec.GetFloat("public_id")), rec.GetString("name")
	}
	out.DefaultInventoryAccountID, out.DefaultInventoryAccountName = project("default_inventory_asset_account")
	out.DefaultCOGSAccountID, out.DefaultCOGSAccountName = project("default_cogs_account")
	return out
}
