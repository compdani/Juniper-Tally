package ledger_test

import (
	"context"
	"errors"
	"testing"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/audit"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/ledger"
)

func TestTaxAgenciesCodesFilingAndPeriodLock(t *testing.T) {
	env := newAccountEnv(t)
	svc := ledger.NewService(env.app, env.access)
	ctx := context.Background()

	liability := env.insertAccount(t, env.company, 9302200, "2200", "GST Payable", "liability", "tax_payable", "credit", false)
	bank := env.insertAccount(t, env.company, 9301000, "1000", "Operating Bank", "asset", "bank", "debit", false)
	expense := env.insertAccount(t, env.company, 9305000, "5000", "Office", "expense", "expense", "debit", false)
	otherLiability := env.insertAccount(t, env.other, 9302201, "2200", "Other GST", "liability", "tax_payable", "credit", false)
	contact := insertTaxContact(t, env, env.company, 93001, "Tax Customer", true, false)

	if _, err := svc.SaveTaxAgency(ctx, env.salesActor, env.company.Id, ledger.TaxAgencyInput{
		Name: "CRA", LiabilityAccountID: publicID(t, liability), IsActive: true,
	}); !errors.Is(err, access.ErrSectionForbidden) {
		t.Fatalf("sales agency err = %v", err)
	}
	if _, err := svc.SaveTaxAgency(ctx, env.actor, env.company.Id, ledger.TaxAgencyInput{
		Name: "  ", LiabilityAccountID: publicID(t, liability), IsActive: true,
	}); !errors.Is(err, ledger.ErrInvalidDocument) {
		t.Fatalf("blank agency err = %v", err)
	}
	if _, err := svc.SaveTaxAgency(ctx, env.actor, env.company.Id, ledger.TaxAgencyInput{
		Name: "Foreign", LiabilityAccountID: publicID(t, otherLiability), IsActive: true,
	}); !errors.Is(err, ledger.ErrInvalidDocument) {
		t.Fatalf("foreign liability err = %v", err)
	}
	if _, err := svc.SaveTaxAgency(ctx, env.otherActor, env.company.Id, ledger.TaxAgencyInput{
		Name: "CRA", LiabilityAccountID: publicID(t, liability), IsActive: true,
	}); !errors.Is(err, access.ErrAccessDenied) {
		t.Fatalf("cross-tenant agency err = %v", err)
	}

	agency, err := svc.SaveTaxAgency(ctx, env.actor, env.company.Id, ledger.TaxAgencyInput{
		Name: "  CRA  ", RegistrationNumber: "123456789", LiabilityAccountID: publicID(t, liability), IsActive: true,
	})
	if err != nil {
		t.Fatalf("save agency: %v", err)
	}
	if agency.ID != 1 || agency.Name != "CRA" || agency.LiabilityAccountID != publicID(t, liability) || !agency.IsActive {
		t.Fatalf("agency = %+v", agency)
	}
	if _, err := svc.SaveTaxAgency(ctx, env.actor, env.company.Id, ledger.TaxAgencyInput{
		Name: "cra", LiabilityAccountID: publicID(t, liability), IsActive: true,
	}); !errors.Is(err, ledger.ErrDocumentConflict) {
		t.Fatalf("duplicate agency err = %v", err)
	}

	otherAgency, err := svc.SaveTaxAgency(ctx, env.actor, env.company.Id, ledger.TaxAgencyInput{
		Name: "Provincial", LiabilityAccountID: publicID(t, liability), IsActive: true,
	})
	if err != nil {
		t.Fatalf("second agency: %v", err)
	}

	if _, err := svc.SaveTaxCode(ctx, env.actor, env.company.Id, ledger.TaxCodeInput{
		TaxAgencyID: agency.ID, Code: "GST", Name: "GST", Rate: "-0.0500", IsRecoverable: true, IsActive: true,
	}); !errors.Is(err, ledger.ErrInvalidDecimal) {
		t.Fatalf("negative rate err = %v", err)
	}
	if _, err := svc.SaveTaxCode(ctx, env.actor, env.company.Id, ledger.TaxCodeInput{
		TaxAgencyID: 99, Code: "GST", Name: "GST", Rate: "0.0500", IsActive: true,
	}); !errors.Is(err, ledger.ErrInvalidDocument) {
		t.Fatalf("missing agency err = %v", err)
	}
	code, err := svc.SaveTaxCode(ctx, env.actor, env.company.Id, ledger.TaxCodeInput{
		TaxAgencyID: agency.ID, Code: " GST ", Name: " GST 5% ", Rate: "0.0500", IsRecoverable: true, IsActive: true,
	})
	if err != nil {
		t.Fatalf("save code: %v", err)
	}
	if code.ID != 1 || code.Code != "GST" || code.Rate != "0.0500" || code.TaxAgencyID != agency.ID || !code.IsRecoverable {
		t.Fatalf("code = %+v", code)
	}
	storedCode, err := env.app.FindFirstRecordByFilter(ledger.CollectionTaxCodes,
		"company = {:company} && public_id = {:id}",
		dbx.Params{"company": env.company.Id, "id": code.ID})
	if err != nil {
		t.Fatal(err)
	}
	if storedCode.GetString("applies_to") != "both" || storedCode.GetString("rate") != "0.0500" {
		t.Fatalf("stored staff code = applies_to %q rate %q", storedCode.GetString("applies_to"), storedCode.GetString("rate"))
	}
	if _, err := svc.SaveTaxCode(ctx, env.actor, env.company.Id, ledger.TaxCodeInput{
		TaxAgencyID: agency.ID, Code: "gst", Name: "Duplicate", Rate: "0.0500", IsActive: true,
	}); !errors.Is(err, ledger.ErrDocumentConflict) {
		t.Fatalf("duplicate code err = %v", err)
	}
	otherCode, err := svc.SaveTaxCode(ctx, env.actor, env.company.Id, ledger.TaxCodeInput{
		TaxAgencyID: otherAgency.ID, Code: "PST", Name: "PST", Rate: "0.0800", IsActive: true,
	})
	if err != nil {
		t.Fatalf("other code: %v", err)
	}

	insertTaxInvoice(t, env, env.company, contact, 93101, "INV-POSTED", "2026-02-15", "posted", 500)
	insertTaxInvoice(t, env, env.company, contact, 93102, "INV-OUT", "2026-04-01", "posted", 1000)
	insertTaxInvoice(t, env, env.company, contact, 93103, "INV-DRAFT", "2026-02-15", "draft", 800)
	insertTaxInvoice(t, env, env.company, contact, 93104, "INV-VOID", "2026-02-15", "voided", 700)
	insertTaxInvoice(t, env, env.company, contact, 93105, "INV-PARTIAL", "2026-02-15", "partial", 40)
	insertTaxInvoice(t, env, env.other, contact, 93106, "INV-OTHER", "2026-02-15", "posted", 999)
	insertTaxCreditMemo(t, env, env.company, contact, 93201, "CM-POSTED", "2026-02-20", "posted", 50)
	insertTaxCreditMemo(t, env, env.company, contact, 93202, "CM-DRAFT", "2026-02-20", "draft", 40)
	insertTaxBill(t, env, env.company, contact, 93301, "BILL-POSTED", "2026-03-01", "posted", 200)
	insertTaxBill(t, env, env.company, contact, 93302, "BILL-PARTIAL", "2026-03-01", "partial", 30)
	// Cheque tax is read from the agency's posted cheque journal lines, not
	// from cheque_lines.tax_cents. These legacy-shaped rows have no journal, so
	// they contribute nothing to the figures (a real cheque is covered by
	// TestTaxChequeAgencyJournalHomeCurrency).
	insertTaxCheque(t, env, env.company, bank, expense, 93401, "CHQ-1", "2026-01-31", "posted", 25)
	insertTaxCheque(t, env, env.company, bank, expense, 93402, "CHQ-DRAFT", "2026-01-31", "draft", 99)
	insertTaxCheque(t, env, env.company, bank, expense, 93403, "CHQ-OUT", "2026-05-01", "posted", 77)

	if _, err := svc.PrepareTaxReturn(ctx, env.actor, env.company.Id, ledger.TaxReturnInput{
		TaxAgencyID: agency.ID, PeriodStart: "2026-03-31", PeriodEnd: "2026-01-01",
	}); !errors.Is(err, ledger.ErrInvalidDocument) {
		t.Fatalf("reversed period err = %v", err)
	}

	env.company.Set("lock_date", "2026-03-31")
	env.save(env.company, "lock")
	prepared, err := svc.PrepareTaxReturn(ctx, env.actor, env.company.Id, ledger.TaxReturnInput{
		TaxAgencyID: agency.ID, PeriodStart: "2026-01-01", PeriodEnd: "2026-03-31", AdjustmentsCents: 10, Notes: "Q1",
	})
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if prepared.Status != "prepared" || prepared.SalesTaxCents != 450 || prepared.InputTaxCents != 200 || prepared.NetTaxCents != 260 || prepared.JournalEntryID != 0 {
		t.Fatalf("prepared = %+v", prepared)
	}
	beforeJournals := countCompanyRows(t, env.app, ledger.CollectionJournalEntries, env.company.Id)
	if _, err := svc.FileTaxReturn(ctx, env.actor, env.company.Id, prepared.ID, publicID(t, bank)); !errors.Is(err, ledger.ErrPeriodLocked) {
		t.Fatalf("locked file err = %v", err)
	}
	if got := countCompanyRows(t, env.app, ledger.CollectionJournalEntries, env.company.Id); got != beforeJournals {
		t.Fatalf("locked file wrote journals: %d", got)
	}
	env.company.Set("lock_date", "")
	env.save(env.company, "unlock")

	overlap, err := svc.PrepareTaxReturn(ctx, env.actor, env.company.Id, ledger.TaxReturnInput{
		TaxAgencyID: agency.ID, PeriodStart: "2026-03-01", PeriodEnd: "2026-03-31",
	})
	if err != nil {
		t.Fatalf("prepare overlap: %v", err)
	}
	filed, err := svc.FileTaxReturn(ctx, env.actor, env.company.Id, prepared.ID, publicID(t, bank))
	if err != nil {
		t.Fatalf("file: %v", err)
	}
	if filed.Status != "filed" || filed.NetTaxCents != 260 || filed.JournalEntryID == 0 || filed.FiledAt == "" {
		t.Fatalf("filed = %+v", filed)
	}
	if got := int64(env.accountByPublicID(t, env.company.Id, publicID(t, liability)).GetFloat("balance_cents")); got != -260 {
		t.Fatalf("liability balance = %d", got)
	}
	if got := int64(env.accountByPublicID(t, env.company.Id, publicID(t, bank)).GetFloat("balance_cents")); got != -260 {
		t.Fatalf("bank balance = %d", got)
	}
	if _, err := svc.FileTaxReturn(ctx, env.actor, env.company.Id, overlap.ID, publicID(t, bank)); !errors.Is(err, ledger.ErrTaxPeriodFiled) {
		t.Fatalf("overlap file err = %v", err)
	}
	if err := svc.EnsureTaxPeriodNotFiled(ctx, env.actor, env.company.Id, []int64{code.ID}, "2026-01-01"); !errors.Is(err, ledger.ErrTaxPeriodFiled) {
		t.Fatalf("boundary start err = %v", err)
	}
	if err := svc.EnsureTaxPeriodNotFiled(ctx, env.actor, env.company.Id, []int64{code.ID}, "2026-03-31"); !errors.Is(err, ledger.ErrTaxPeriodFiled) {
		t.Fatalf("boundary end err = %v", err)
	}
	if err := svc.EnsureTaxPeriodNotFiled(ctx, env.actor, env.company.Id, []int64{code.ID}, "2026-02-15"); !errors.Is(err, ledger.ErrTaxPeriodFiled) {
		t.Fatalf("inside period err = %v", err)
	}
	if err := svc.EnsureTaxPeriodNotFiled(ctx, env.actor, env.company.Id, []int64{code.ID}, "2025-12-31"); err != nil {
		t.Fatalf("before period err = %v", err)
	}
	if err := svc.EnsureTaxPeriodNotFiled(ctx, env.actor, env.company.Id, []int64{code.ID}, "2026-04-01"); err != nil {
		t.Fatalf("after period err = %v", err)
	}
	if err := svc.EnsureTaxPeriodNotFiled(ctx, env.actor, env.company.Id, []int64{otherCode.ID}, "2026-02-15"); err != nil {
		t.Fatalf("other agency code err = %v", err)
	}
	if err := svc.EnsureTaxPeriodNotFiled(ctx, env.actor, env.company.Id, nil, "2026-02-15"); err != nil {
		t.Fatalf("empty codes err = %v", err)
	}

	voided, err := svc.VoidTaxReturn(ctx, env.actor, env.company.Id, filed.ID)
	if err != nil {
		t.Fatalf("void: %v", err)
	}
	if voided.Status != "voided" {
		t.Fatalf("voided = %+v", voided)
	}
	if err := svc.EnsureTaxPeriodNotFiled(ctx, env.actor, env.company.Id, []int64{code.ID}, "2026-02-15"); err != nil {
		t.Fatalf("after void err = %v", err)
	}
	if got := int64(env.accountByPublicID(t, env.company.Id, publicID(t, liability)).GetFloat("balance_cents")); got != 0 {
		t.Fatalf("voided liability balance = %d", got)
	}
	if got := int64(env.accountByPublicID(t, env.company.Id, publicID(t, bank)).GetFloat("balance_cents")); got != 0 {
		t.Fatalf("voided bank balance = %d", got)
	}
	refiled, err := svc.FileTaxReturn(ctx, env.actor, env.company.Id, overlap.ID, publicID(t, bank))
	if err != nil {
		t.Fatalf("refile: %v", err)
	}
	if refiled.Status != "filed" || refiled.JournalEntryID == 0 {
		t.Fatalf("refiled = %+v", refiled)
	}
	if _, err := svc.VoidTaxReturn(ctx, env.actor, env.company.Id, refiled.ID); err != nil {
		t.Fatalf("void refile: %v", err)
	}

	zero, err := svc.PrepareTaxReturn(ctx, env.actor, env.company.Id, ledger.TaxReturnInput{
		TaxAgencyID: agency.ID, PeriodStart: "2026-10-01", PeriodEnd: "2026-12-31",
	})
	if err != nil {
		t.Fatalf("prepare zero: %v", err)
	}
	if zero.SalesTaxCents != 0 || zero.InputTaxCents != 0 || zero.NetTaxCents != 0 {
		t.Fatalf("zero = %+v", zero)
	}
	zeroFiled, err := svc.FileTaxReturn(ctx, env.actor, env.company.Id, zero.ID, publicID(t, bank))
	if err != nil {
		t.Fatalf("file zero: %v", err)
	}
	if zeroFiled.Status != "filed" || zeroFiled.JournalEntryID != 0 {
		t.Fatalf("zero filed = %+v", zeroFiled)
	}
	if err := svc.EnsureTaxPeriodNotFiled(ctx, env.actor, env.company.Id, []int64{code.ID}, "2026-11-01"); !errors.Is(err, ledger.ErrTaxPeriodFiled) {
		t.Fatalf("zero period lock err = %v", err)
	}
	if _, err := svc.VoidTaxReturn(ctx, env.actor, env.company.Id, zeroFiled.ID); err != nil {
		t.Fatalf("void zero: %v", err)
	}

	report, err := ledger.CheckIntegrity(ctx, env.app, env.company.Id)
	if err != nil || !report.OK {
		t.Fatalf("integrity = %+v err=%v", report, err)
	}
	auditReport, err := audit.Verify(env.app, env.company.Id)
	if err != nil || !auditReport.OK {
		t.Fatalf("audit = %+v err=%v", auditReport, err)
	}
}

func TestCCAScheduleHalfYearRule(t *testing.T) {
	env := newAccountEnv(t)
	svc := ledger.NewService(env.app, env.access)
	ctx := context.Background()
	assetAccount := env.insertAccount(t, env.company, 9401600, "1600", "Equipment", "asset", "fixed_asset", "debit", false)

	reportsStaff := env.createStaff("cca.reports@example.test")
	env.acceptLegal(reportsStaff)
	env.addMembership(env.company, reportsStaff, auth.RoleCustom, []auth.Section{auth.SectionReports})
	reportsActor := env.principal(reportsStaff, env.company)

	if _, err := svc.UpsertCCAPool(ctx, env.salesActor, env.company.Id, 2026, "8", 100); !errors.Is(err, access.ErrSectionForbidden) {
		t.Fatalf("sales pool err = %v", err)
	}
	if _, err := svc.CCASchedule(ctx, env.salesActor, env.company.Id, 2026); !errors.Is(err, access.ErrSectionForbidden) {
		t.Fatalf("sales schedule err = %v", err)
	}
	if _, err := svc.UpsertCCAPool(ctx, env.actor, env.company.Id, 2026, "99", 100); !errors.Is(err, ledger.ErrInvalidDocument) {
		t.Fatalf("bad class err = %v", err)
	}
	if _, err := svc.CCASchedule(ctx, reportsActor, env.company.Id, 1999); !errors.Is(err, ledger.ErrInvalidDocument) {
		t.Fatalf("bad year err = %v", err)
	}

	if _, err := svc.UpsertCCAPool(ctx, env.actor, env.company.Id, 2026, "8", 50000); err != nil {
		t.Fatalf("class 8 pool: %v", err)
	}
	updated, err := svc.UpsertCCAPool(ctx, env.actor, env.company.Id, 2026, "8", 50000)
	if err != nil || updated.OpeningUCCCents != 50000 || updated.CCAClass != "8" || updated.TaxYear != 2026 {
		t.Fatalf("updated pool = %+v err=%v", updated, err)
	}
	if _, err := svc.UpsertCCAPool(ctx, env.actor, env.company.Id, 2026, "1", 13); err != nil {
		t.Fatalf("class 1 pool: %v", err)
	}
	insertTaxAsset(t, env, env.company, assetAccount, 94101, "CAT-8", "8", 94201, "A-8", "2026-06-01", 100000)
	insertTaxAsset(t, env, env.company, assetAccount, 94102, "CAT-50", "50", 94202, "A-50", "2026-03-01", 100000)
	insertTaxAsset(t, env, env.company, assetAccount, 94103, "CAT-50-OLD", "50", 94203, "A-50-OLD", "2025-03-01", 999900)
	insertTaxAsset(t, env, env.company, assetAccount, 94104, "CAT-12", "12", 94204, "A-12", "2026-07-01", 10000)

	schedule, err := svc.CCASchedule(ctx, reportsActor, env.company.Id, 2026)
	if err != nil {
		t.Fatalf("schedule: %v", err)
	}
	rows := map[string]ledger.CCAScheduleRow{}
	for _, row := range schedule.Rows {
		rows[row.Class] = row
	}
	class1 := rows["1"]
	if class1.OpeningCents != 13 || class1.AdditionsCents != 0 || class1.CCACents != 1 || class1.ClosingCents != 12 || class1.Rate != 0.04 {
		t.Fatalf("class 1 = %+v", class1)
	}
	class8 := rows["8"]
	if class8.OpeningCents != 50000 || class8.AdditionsCents != 100000 || class8.CCACents != 20000 || class8.ClosingCents != 130000 || class8.Label == "" {
		t.Fatalf("class 8 = %+v", class8)
	}
	class12 := rows["12"]
	if class12.AdditionsCents != 10000 || class12.CCACents != 5000 || class12.ClosingCents != 5000 || class12.Rate != 1 {
		t.Fatalf("class 12 = %+v", class12)
	}
	class50 := rows["50"]
	if class50.OpeningCents != 0 || class50.AdditionsCents != 100000 || class50.CCACents != 27500 || class50.ClosingCents != 72500 || class50.Rate != 0.55 {
		t.Fatalf("class 50 = %+v", class50)
	}
	if _, ok := rows["10"]; ok {
		t.Fatal("empty class 10 should be omitted")
	}
	if schedule.TotalCCACents != 1+20000+5000+27500 {
		t.Fatalf("total = %d rows=%+v", schedule.TotalCCACents, schedule.Rows)
	}
	if schedule.Rows[0].Class != "1" || schedule.Rows[1].Class != "8" || schedule.Rows[2].Class != "12" || schedule.Rows[3].Class != "50" {
		t.Fatalf("row order = %+v", schedule.Rows)
	}

	report, err := ledger.CheckIntegrity(ctx, env.app, env.company.Id)
	if err != nil || !report.OK {
		t.Fatalf("integrity = %+v err=%v", report, err)
	}
	auditReport, err := audit.Verify(env.app, env.company.Id)
	if err != nil || !auditReport.OK {
		t.Fatalf("audit = %+v err=%v", auditReport, err)
	}
}

func insertTaxContact(t *testing.T, env *accountEnv, company *core.Record, publicID int64, name string, customer, employee bool) *core.Record {
	t.Helper()
	record := core.NewRecord(env.collection(ledger.CollectionContacts))
	record.Set("public_id", publicID)
	record.Set("company", company.Id)
	record.Set("display_name", name)
	record.Set("is_customer", customer)
	record.Set("is_employee", employee)
	record.Set("is_active", true)
	env.save(record, name)
	return record
}

func insertTaxInvoice(t *testing.T, env *accountEnv, company, contact *core.Record, id int64, number, date, status string, tax int64) {
	t.Helper()
	record := core.NewRecord(env.collection(ledger.CollectionInvoices))
	record.Set("public_id", id)
	record.Set("company", company.Id)
	record.Set("contact", contact.Id)
	record.Set("invoice_no", number)
	record.Set("invoice_date", date)
	record.Set("due_date", date)
	record.Set("status", status)
	record.Set("subtotal_cents", 1000)
	record.Set("tax_cents", tax)
	record.Set("total_cents", 1000+tax)
	env.save(record, number)
}

func insertTaxCreditMemo(t *testing.T, env *accountEnv, company, contact *core.Record, id int64, number, date, status string, tax int64) {
	t.Helper()
	record := core.NewRecord(env.collection(ledger.CollectionCreditMemos))
	record.Set("public_id", id)
	record.Set("company", company.Id)
	record.Set("contact", contact.Id)
	record.Set("credit_memo_no", number)
	record.Set("credit_memo_date", date)
	record.Set("status", status)
	record.Set("subtotal_cents", 1000)
	record.Set("tax_cents", tax)
	record.Set("total_cents", 1000+tax)
	env.save(record, number)
}

func insertTaxBill(t *testing.T, env *accountEnv, company, contact *core.Record, id int64, number, date, status string, tax int64) {
	t.Helper()
	record := core.NewRecord(env.collection(ledger.CollectionBills))
	record.Set("public_id", id)
	record.Set("company", company.Id)
	record.Set("contact", contact.Id)
	record.Set("bill_type", "vendor")
	record.Set("bill_no", number)
	record.Set("bill_date", date)
	record.Set("due_date", date)
	record.Set("status", status)
	record.Set("subtotal_cents", 1000)
	record.Set("tax_cents", tax)
	record.Set("total_cents", 1000+tax)
	env.save(record, number)
}

func insertTaxCheque(t *testing.T, env *accountEnv, company, bank, expense *core.Record, id int64, number, date, status string, tax int64) {
	t.Helper()
	record := core.NewRecord(env.collection(ledger.CollectionCheques))
	record.Set("public_id", id)
	record.Set("company", company.Id)
	record.Set("bank_account", bank.Id)
	record.Set("cheque_no", number)
	record.Set("cheque_date", date)
	record.Set("amount_cents", 1000+tax)
	record.Set("status", status)
	env.save(record, number)
	line := core.NewRecord(env.collection(ledger.CollectionChequeLines))
	line.Set("public_id", id)
	line.Set("company", company.Id)
	line.Set("cheque", record.Id)
	line.Set("account", expense.Id)
	line.Set("amount_cents", 1000)
	line.Set("tax_cents", tax)
	line.Set("line_order", 0)
	env.save(line, number+" line")
}

func insertTaxAsset(t *testing.T, env *accountEnv, company, assetAccount *core.Record, categoryID int64, categoryName, class string, assetID int64, assetNo, inService string, cost int64) {
	t.Helper()
	category := core.NewRecord(env.collection(ledger.CollectionAssetCategories))
	category.Set("public_id", categoryID)
	category.Set("company", company.Id)
	category.Set("name", categoryName)
	category.Set("cca_class", class)
	env.save(category, categoryName)
	asset := core.NewRecord(env.collection(ledger.CollectionAssets))
	asset.Set("public_id", assetID)
	asset.Set("company", company.Id)
	asset.Set("asset_category", category.Id)
	asset.Set("asset_no", assetNo)
	asset.Set("name", assetNo)
	asset.Set("asset_account", assetAccount.Id)
	asset.Set("acquired_date", inService)
	asset.Set("in_service_date", inService)
	asset.Set("cost_cents", cost)
	asset.Set("status", "active")
	env.save(asset, assetNo)
}
