package ledger

import (
	"context"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
)

func (s *Service) PayRunDetail(ctx context.Context, actor *access.Principal, companyID string, id int64) (PayRunResult, error) {
	var result PayRunResult
	err := s.app.RunInTransaction(func(app core.App) error {
		if _, err := s.authorizer.AuthorizeInTx(app, actor, companyID, payrollFilingReadOptions); err != nil {
			return err
		}
		run, err := findCompanyRecordByPublicID(app, CollectionPayRuns, companyID, id)
		if err != nil {
			return err
		}
		result, err = payrollRunResult(app, run)
		return err
	})
	return result, err
}

func payrollRunResult(app core.App, run *core.Record) (PayRunResult, error) {
	items, err := payrollRunItems(app, run)
	if err != nil {
		return PayRunResult{}, err
	}
	result := PayRunResult{
		ID: run.GetInt64("public_id"), PayRunNo: run.GetString("pay_run_no"), PayFrequency: run.GetString("pay_frequency"),
		PeriodStart: run.GetString("period_start"), PeriodEnd: run.GetString("period_end"), PayDate: run.GetString("pay_date"),
		Status: run.GetString("status"), GrossCents: Cents(run.GetInt64("gross_cents")),
		EmployeeDeductionsCents: Cents(run.GetInt64("employee_deductions_cents")),
		NetCents:                Cents(run.GetInt64("net_cents")), EmployerContributionsCents: Cents(run.GetInt64("employer_contributions_cents")),
		JournalEntryID: lookupRecordPublicID(app, CollectionJournalEntries, run.GetString("journal_entry")),
		Items:          make([]PayRunItemResult, 0, len(items)),
	}
	for _, i := range items {
		var earnings []PayrollManualEarning
		if err := i.UnmarshalJSONField("manual_earnings", &earnings); err != nil {
			return PayRunResult{}, err
		}
		var recurring []PayrollManualEarning
		var deductions, contributions []PayrollRecurringAmount
		if err := i.UnmarshalJSONField("recurring_earnings", &recurring); err != nil {
			return PayRunResult{}, err
		}
		if err := i.UnmarshalJSONField("recurring_deductions", &deductions); err != nil {
			return PayRunResult{}, err
		}
		if err := i.UnmarshalJSONField("recurring_contributions", &contributions); err != nil {
			return PayRunResult{}, err
		}
		result.Items = append(result.Items, PayRunItemResult{
			ID: i.GetInt64("public_id"), ContactID: lookupRecordPublicID(app, CollectionContacts, i.GetString("contact")),
			Province: i.GetString("province"), Hours: i.GetString("hours"),
			RegularPayCents: Cents(i.GetInt64("regular_pay_cents")), VacationPayCents: Cents(i.GetInt64("vacation_pay_cents")),
			VacationAccruedCents: Cents(i.GetInt64("vacation_accrued_cents")), AdditionalTaxCents: Cents(i.GetInt64("additional_tax_cents")),
			GrossCents: Cents(i.GetInt64("gross_cents")), CPPCents: Cents(i.GetInt64("cpp_cents")), CPP2Cents: Cents(i.GetInt64("cpp2_cents")),
			QPPCents: Cents(i.GetInt64("qpp_cents")), QPP2Cents: Cents(i.GetInt64("qpp2_cents")),
			EICents: Cents(i.GetInt64("ei_cents")), QPIPCents: Cents(i.GetInt64("qpip_cents")),
			FederalTaxCents: Cents(i.GetInt64("federal_tax_cents")), ProvincialTaxCents: Cents(i.GetInt64("provincial_tax_cents")),
			QuebecTaxCents: Cents(i.GetInt64("quebec_tax_cents")), NetPayCents: Cents(i.GetInt64("net_pay_cents")),
			EmployerCPPCents: Cents(i.GetInt64("employer_cpp_cents")), EmployerCPP2Cents: Cents(i.GetInt64("employer_cpp2_cents")),
			EmployerQPPCents: Cents(i.GetInt64("employer_qpp_cents")), EmployerQPP2Cents: Cents(i.GetInt64("employer_qpp2_cents")),
			EmployerEICents: Cents(i.GetInt64("employer_ei_cents")), EmployerQPIPCents: Cents(i.GetInt64("employer_qpip_cents")),
			EmployerQHSFCents: Cents(i.GetInt64("employer_qhsf_cents")), EmployerCNESSTCents: Cents(i.GetInt64("employer_cnesst_cents")),
			EmployerWorkersCompCents: Cents(i.GetInt64("employer_wc_cents")),
			ManualEarnings:           earnings,
			RecurringEarnings:        recurring,
			RecurringDeductions:      deductions,
			RecurringContributions:   contributions,
		})
	}
	return result, nil
}
