package web

import (
	"net/http"
	"strings"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/editlock"
	"github.com/compdani/lineledger/internal/ledger"
)

// RegisterBankingAssetsReportsRoutes mounts Work Items 35 (Banking deposits,
// cheques, account register), 36 (Fixed Assets register, depreciation,
// disposal), and 39 (Profit & Loss and Balance Sheet statements).
func RegisterBankingAssetsReportsRoutes(r *router.Router[*core.RequestEvent], policy *access.Access, service *ledger.Service) {
	base := APIPrefix + "/companies/{slug}"

	// Deposits
	r.GET(base+"/deposits/undeposited-sales-receipts", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionBanking)
		if err != nil {
			return err
		}
		items, err := ledger.UndepositedSalesReceipts(e.App, tenant.Company.Id)
		if err != nil {
			return documentAPIError(e, err)
		}
		return e.JSON(http.StatusOK, map[string]any{"items": items})
	})
	r.GET(base+"/deposits", func(e *core.RequestEvent) error {
		return listSubledgerDocs(e, policy, auth.SectionBanking, ledger.CollectionDeposits, "deposit_no,deposit_date,amount_cents,status,memo,updated")
	})
	r.POST(base+"/deposits", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionBanking)
		if err != nil {
			return err
		}
		var input ledger.DepositInput
		if err := decodeStrictJSON(e, &input); err != nil {
			return err
		}
		res, err := service.SaveDeposit(e.Request.Context(), tenant.Principal, tenant.Company.Id, input)
		if err != nil {
			return documentAPIError(e, err)
		}
		return e.JSON(http.StatusCreated, res)
	})
	r.POST(base+"/deposits/{id}/actions/{action}", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionBanking)
		if err != nil {
			return err
		}
		id, err := positivePublicID(e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("The requested deposit wasn't found.", nil)
		}
		switch e.Request.PathValue("action") {
		case "post":
			return runStaffLedgerAction(e, policy, tenant, editlock.ResourceDeposits, id, func(txService *ledger.Service) (ledger.DepositResult, error) {
				return txService.PostDeposit(e.Request.Context(), tenant.Principal, tenant.Company.Id, id)
			})
		case "void":
			return runStaffLedgerAction(e, policy, tenant, editlock.ResourceDeposits, id, func(txService *ledger.Service) (ledger.DepositResult, error) {
				return txService.VoidDeposit(e.Request.Context(), tenant.Principal, tenant.Company.Id, id)
			})
		default:
			return e.NotFoundError("The requested deposit action wasn't found.", nil)
		}
	})

	// Cheques
	r.GET(base+"/cheques", func(e *core.RequestEvent) error {
		return listSubledgerDocs(e, policy, auth.SectionBanking, ledger.CollectionCheques, "cheque_no,cheque_date,payee_name,amount_cents,status,memo,updated")
	})
	r.POST(base+"/cheques", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionBanking)
		if err != nil {
			return err
		}
		var input ledger.ChequeInput
		if err := decodeStrictJSON(e, &input); err != nil {
			return err
		}
		res, err := service.SaveCheque(e.Request.Context(), tenant.Principal, tenant.Company.Id, input)
		if err != nil {
			return documentAPIError(e, err)
		}
		return e.JSON(http.StatusCreated, res)
	})
	r.POST(base+"/cheques/{id}/actions/{action}", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionBanking)
		if err != nil {
			return err
		}
		id, err := positivePublicID(e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("The requested cheque wasn't found.", nil)
		}
		switch e.Request.PathValue("action") {
		case "post":
			return runStaffLedgerAction(e, policy, tenant, editlock.ResourceCheques, id, func(txService *ledger.Service) (ledger.ChequeResult, error) {
				return txService.PostCheque(e.Request.Context(), tenant.Principal, tenant.Company.Id, id)
			})
		case "void":
			return runStaffLedgerAction(e, policy, tenant, editlock.ResourceCheques, id, func(txService *ledger.Service) (ledger.ChequeResult, error) {
				return txService.VoidCheque(e.Request.Context(), tenant.Principal, tenant.Company.Id, id)
			})
		default:
			return e.NotFoundError("The requested cheque action wasn't found.", nil)
		}
	})

	// Transfers.
	r.GET(base+"/transfers", func(e *core.RequestEvent) error {
		return listTransfers(e, policy)
	})
	r.POST(base+"/transfers", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionBanking)
		if err != nil {
			return err
		}
		var input ledger.TransferInput
		if err := decodeStrictJSON(e, &input); err != nil || input.ID != 0 {
			if err != nil {
				return err
			}
			return e.BadRequestError("Submit one valid transfer without a body ID.", nil)
		}
		res, err := service.SaveTransfer(e.Request.Context(), tenant.Principal, tenant.Company.Id, input)
		if err != nil {
			return documentAPIError(e, err)
		}
		return e.JSON(http.StatusCreated, res)
	})
	r.PUT(base+"/transfers/{id}", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionBanking)
		if err != nil {
			return err
		}
		id, err := positivePublicID(e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("The requested transfer wasn't found.", nil)
		}
		var input ledger.TransferInput
		if err := decodeStrictJSON(e, &input); err != nil || input.ID != 0 {
			if err != nil {
				return err
			}
			return e.BadRequestError("Submit one valid transfer without a body ID.", nil)
		}
		input.ID = id
		res, err := service.SaveTransfer(e.Request.Context(), tenant.Principal, tenant.Company.Id, input)
		if err != nil {
			return documentAPIError(e, err)
		}
		return e.JSON(http.StatusOK, res)
	})
	r.POST(base+"/transfers/{id}/actions/{action}", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionBanking)
		if err != nil {
			return err
		}
		id, err := positivePublicID(e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("The requested transfer wasn't found.", nil)
		}
		switch e.Request.PathValue("action") {
		case "post":
			res, err := service.PostTransfer(e.Request.Context(), tenant.Principal, tenant.Company.Id, id)
			if err != nil {
				return documentAPIError(e, err)
			}
			return e.JSON(http.StatusOK, res)
		case "void":
			res, err := service.VoidTransfer(e.Request.Context(), tenant.Principal, tenant.Company.Id, id)
			if err != nil {
				return documentAPIError(e, err)
			}
			return e.JSON(http.StatusOK, res)
		default:
			return e.NotFoundError("The requested transfer action wasn't found.", nil)
		}
	})
	r.DELETE(base+"/transfers/{id}", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionBanking)
		if err != nil {
			return err
		}
		id, err := positivePublicID(e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("The requested transfer wasn't found.", nil)
		}
		if err := service.DeleteDraftTransfer(e.Request.Context(), tenant.Principal, tenant.Company.Id, id); err != nil {
			return documentAPIError(e, err)
		}
		return e.NoContent(http.StatusNoContent)
	})

	// Account Register
	r.GET(base+"/accounts/{id}/register", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionAccounting)
		if err != nil {
			return err
		}
		id, err := positivePublicID(e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("The requested account wasn't found.", nil)
		}
		reg, err := service.AccountRegister(
			e.Request.Context(),
			tenant.Principal,
			tenant.Company.Id,
			id,
			strings.TrimSpace(e.Request.URL.Query().Get("from")),
			strings.TrimSpace(e.Request.URL.Query().Get("to")),
			strings.TrimSpace(e.Request.URL.Query().Get("source")),
		)
		if err != nil {
			return documentAPIError(e, err)
		}
		return e.JSON(http.StatusOK, reg)
	})

	// Fixed Assets
	r.POST(base+"/asset-categories", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionAccounting)
		if err != nil {
			return err
		}
		var input ledger.AssetCategoryInput
		if err := decodeStrictJSON(e, &input); err != nil {
			return err
		}
		res, err := service.SaveAssetCategory(e.Request.Context(), tenant.Principal, tenant.Company.Id, input)
		if err != nil {
			return documentAPIError(e, err)
		}
		return e.JSON(http.StatusCreated, res)
	})
	r.GET(base+"/assets", func(e *core.RequestEvent) error {
		return listSubledgerDocs(e, policy, auth.SectionAccounting, ledger.CollectionAssets, "asset_no,name,acquired_date,in_service_date,cost_cents,salvage_value_cents,useful_life_months,accumulated_depreciation_cents,status,updated")
	})
	r.POST(base+"/assets", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionAccounting)
		if err != nil {
			return err
		}
		var input ledger.AssetInput
		if err := decodeStrictJSON(e, &input); err != nil {
			return err
		}
		res, err := service.SaveAsset(e.Request.Context(), tenant.Principal, tenant.Company.Id, input)
		if err != nil {
			return documentAPIError(e, err)
		}
		return e.JSON(http.StatusCreated, res)
	})
	r.POST(base+"/assets/{id}/actions/depreciate", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionAccounting)
		if err != nil {
			return err
		}
		id, err := positivePublicID(e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("The requested asset wasn't found.", nil)
		}
		var body struct {
			Period string `json:"period"`
		}
		if err := decodeStrictJSON(e, &body); err != nil {
			return err
		}
		return runStaffLedgerAction(e, policy, tenant, editlock.ResourceAssets, id, func(txService *ledger.Service) (ledger.AssetDepreciationResult, error) {
			return txService.PostAssetDepreciation(e.Request.Context(), tenant.Principal, tenant.Company.Id, id, body.Period)
		})
	})
	r.POST(base+"/assets/{id}/actions/dispose", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionAccounting)
		if err != nil {
			return err
		}
		id, err := positivePublicID(e.Request.PathValue("id"))
		if err != nil {
			return e.NotFoundError("The requested asset wasn't found.", nil)
		}
		var input ledger.AssetDisposalInput
		if err := decodeStrictJSON(e, &input); err != nil {
			return err
		}
		return runStaffLedgerAction(e, policy, tenant, editlock.ResourceAssets, id, func(txService *ledger.Service) (ledger.AssetDisposalResult, error) {
			return txService.DisposeAsset(e.Request.Context(), tenant.Principal, tenant.Company.Id, id, input)
		})
	})

	// Financial Statements (P&L and Balance Sheet)
	r.GET(base+"/reports/profit-and-loss", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionReports)
		if err != nil {
			return err
		}
		report, err := service.CompareProfitAndLoss(
			e.Request.Context(),
			tenant.Principal,
			tenant.Company.Id,
			strings.TrimSpace(e.Request.URL.Query().Get("from")),
			strings.TrimSpace(e.Request.URL.Query().Get("to")),
			e.Request.URL.Query().Get("compare"),
			e.Request.URL.Query().Get("preset"),
		)
		if err != nil {
			return documentAPIError(e, err)
		}
		return e.JSON(http.StatusOK, report)
	})
	r.GET(base+"/reports/balance-sheet", func(e *core.RequestEvent) error {
		tenant, err := authorizeSectionRoute(e, policy, auth.SectionReports)
		if err != nil {
			return err
		}
		report, err := service.CompareBalanceSheet(
			e.Request.Context(),
			tenant.Principal,
			tenant.Company.Id,
			strings.TrimSpace(e.Request.URL.Query().Get("as_of")),
			e.Request.URL.Query().Get("compare"),
			e.Request.URL.Query().Get("period_start"),
		)
		if err != nil {
			return documentAPIError(e, err)
		}
		return e.JSON(http.StatusOK, report)
	})
}

func listTransfers(e *core.RequestEvent, policy *access.Access) error {
	tenant, err := authorizeSectionRoute(e, policy, auth.SectionBanking)
	if err != nil {
		return err
	}
	records, err := e.App.FindRecordsByFilter(
		ledger.CollectionTransfers,
		"company = {:company}",
		"-public_id",
		100,
		0,
		dbx.Params{"company": tenant.Company.Id},
	)
	if err != nil {
		return e.InternalServerError("Couldn't load transfers.", err)
	}
	items := make([]map[string]any, 0, len(records))
	for _, rec := range records {
		if rec.GetString("deleted_at") != "" {
			continue
		}
		items = append(items, map[string]any{
			"id":                int64(rec.GetFloat("public_id")),
			"record_id":         rec.Id,
			"transfer_no":       rec.GetString("transfer_no"),
			"from_account_id":   accountPublicID(e.App, tenant.Company.Id, rec.GetString("from_account")),
			"to_account_id":     accountPublicID(e.App, tenant.Company.Id, rec.GetString("to_account")),
			"transfer_date":     rec.GetString("transfer_date"),
			"memo":              rec.GetString("memo"),
			"from_amount_cents": int64(rec.GetFloat("from_amount_cents")),
			"to_amount_cents":   int64(rec.GetFloat("to_amount_cents")),
			"status":            rec.GetString("status"),
			"updated":           rec.GetString("updated"),
		})
	}
	return e.JSON(http.StatusOK, map[string]any{"items": items})
}

func accountPublicID(app core.App, companyID, recordID string) int64 {
	recordID = strings.TrimSpace(recordID)
	if recordID == "" {
		return 0
	}
	rec, err := app.FindRecordById(ledger.CollectionAccounts, recordID)
	if err != nil || rec == nil || rec.GetString("company") != companyID {
		return 0
	}
	return int64(rec.GetFloat("public_id"))
}
