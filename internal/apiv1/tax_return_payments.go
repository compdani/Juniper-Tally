package apiv1

import (
	"net/http"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/ledger"
)

const taxPaymentsPath = "/tax-return-payments"

func registerTaxPaymentRoutes(v1 *router.RouterGroup[*core.RequestEvent], keys *Keys, limits *requestLimits) {
	const resource = "tax-return-payments"
	v1.GET(taxPaymentsPath, resourceRoute(keys, limits, resource, false, listTaxPayments))
	v1.GET(taxPaymentsPath+"/{id}", resourceRoute(keys, limits, resource, false, showTaxPayment))
	v1.POST(taxPaymentsPath, resourceRoute(keys, limits, resource, true, saveTaxPayment))
	v1.PUT(taxPaymentsPath+"/{id}", resourceRoute(keys, limits, resource, true, saveTaxPayment))
	v1.PATCH(taxPaymentsPath+"/{id}", resourceRoute(keys, limits, resource, true, saveTaxPayment))
	v1.DELETE(taxPaymentsPath+"/{id}", resourceRoute(keys, limits, resource, true, deleteTaxPayment))
	v1.POST(taxPaymentsPath+"/{id}/post", resourceRoute(keys, limits, resource, true, postTaxPayment))
}

func listTaxPayments(e *core.RequestEvent, app core.App, tenant *access.AuthorizedTenant, _ *access.Access) (int, any, error) {
	return listNumberedCollection(e, app, tenant, numberedCollectionView{
		table: ledger.CollectionTaxReturnPayments, date: "payment_date", number: "payment_no", reference: "reference",
		draftStatus: "draft", sorts: map[string]string{"payment_date": "payment_date", "payment_no": "payment_no", "total_cents": "total_cents", "id": "public_id"},
	}, func(tx core.App, rec *core.Record) (ledger.TaxPayment, error) {
		return ledger.ReadTaxPayment(tx, rec), nil
	})
}

func showTaxPayment(e *core.RequestEvent, app core.App, tenant *access.AuthorizedTenant, _ *access.Access) (int, any, error) {
	id, err := bankingPublicID(e.Request.PathValue("id"))
	if err != nil {
		return 0, nil, err
	}
	record, err := taxRecord(app, ledger.CollectionTaxReturnPayments, tenant.Company.Id, id)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, envelope{Data: ledger.ReadTaxPayment(app, record)}, nil
}

func saveTaxPayment(e *core.RequestEvent, app core.App, tenant *access.AuthorizedTenant, policy *access.Access) (int, any, error) {
	status, id := http.StatusCreated, int64(0)
	if e.Request.PathValue("id") != "" {
		var err error
		id, err = bankingPublicID(e.Request.PathValue("id"))
		if err != nil {
			return 0, nil, err
		}
		status = http.StatusOK
	}
	var input struct {
		ledger.TaxPaymentInput
		Post *bool `json:"post"`
	}
	if err := decodeBody(e, &input, true); err != nil {
		return 0, nil, &validationError{map[string][]string{"body": {"Submit one valid tax return payment."}}}
	}
	post := id == 0 && (input.Post == nil || *input.Post)
	result, err := ledger.NewService(app, policy).SaveTaxPayment(e.Request.Context(), tenant.Principal, tenant.Company.Id, id, input.TaxPaymentInput, post)
	return status, envelope{Data: result}, taxFilingError(err)
}

func postTaxPayment(e *core.RequestEvent, app core.App, tenant *access.AuthorizedTenant, policy *access.Access) (int, any, error) {
	id, err := bankingPublicID(e.Request.PathValue("id"))
	if err != nil {
		return 0, nil, err
	}
	result, err := ledger.NewService(app, policy).PostTaxPayment(e.Request.Context(), tenant.Principal, tenant.Company.Id, id)
	return http.StatusOK, envelope{Data: result}, taxFilingError(err)
}

func deleteTaxPayment(e *core.RequestEvent, app core.App, tenant *access.AuthorizedTenant, policy *access.Access) (int, any, error) {
	id, err := bankingPublicID(e.Request.PathValue("id"))
	if err != nil {
		return 0, nil, err
	}
	result, err := ledger.NewService(app, policy).DeleteTaxPayment(e.Request.Context(), tenant.Principal, tenant.Company.Id, id)
	if err != nil {
		return 0, nil, taxFilingError(err)
	}
	if result.ID == 0 {
		return http.StatusNoContent, nil, nil
	}
	return http.StatusOK, envelope{Data: result}, nil
}
