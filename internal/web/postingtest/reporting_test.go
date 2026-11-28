package postingtest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/ledger"
	"github.com/compdani/lineledger/internal/reporting"
	"github.com/compdani/lineledger/internal/web"
	_ "github.com/compdani/lineledger/migrations"
)

type reportTest struct {
	app     core.App
	handler http.Handler
	company *core.Record
	member  *core.Record
	token   string
}

func newReportTest(t *testing.T) reportTest {
	t.Helper()
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.ClearBootstrap() })
	app.Settings().Logs.MaxDays = 0
	if err := app.RunAppMigrations(); err != nil {
		t.Fatal(err)
	}
	policy := access.New()
	router, err := apis.NewRouter(app)
	if err != nil {
		t.Fatal(err)
	}
	web.RegisterReportingRoutes(router, policy)
	web.RegisterInventoryRoutes(router, policy, ledger.NewService(app, policy))
	handler, err := router.BuildMux()
	if err != nil {
		t.Fatal(err)
	}
	company := saveJournalRouteRecord(t, app, "companies", map[string]any{
		"name": "Report fixture", "slug": "report-fixture", "active": true, "address_country": "CA",
		"currency_code": "CAD", "timezone": "UTC", "fiscal_year_start_month": 1,
		"setup_completed_at": time.Now().UTC(),
	})
	staff := saveJournalRouteRecord(t, app, "users", map[string]any{
		"name": "Report Owner", "email": "report-owner@example.test", "password": "Example!12345",
		"verified": true, "active": true,
	})
	member := saveJournalRouteRecord(t, app, "company_members", map[string]any{
		"company": company.Id, "user": staff.Id, "role": string(auth.RoleOwner), "active": true,
	})
	for _, doc := range policy.Options().RequiredLegalDocs {
		saveJournalRouteRecord(t, app, "legal_acceptances", map[string]any{
			"user": staff.Id, "document_key": doc.Key, "version": doc.Version, "accepted_at": time.Now().UTC(),
		})
	}
	token, err := staff.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}
	return reportTest{app: app, handler: handler, company: company, member: member, token: token}
}

func (env reportTest) get(t *testing.T, path string, want int) []byte {
	t.Helper()
	return env.getCompany(t, "/reports"+path, want)
}

func (env reportTest) getCompany(t *testing.T, path string, want int) []byte {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, web.APIPrefix+"/companies/report-fixture"+path, nil)
	if env.token != "" {
		req.Header.Set("Authorization", "Bearer "+env.token)
	}
	res := httptest.NewRecorder()
	env.handler.ServeHTTP(res, req)
	if res.Code != want {
		t.Fatalf("%s: got %d want %d: %s", path, res.Code, want, res.Body)
	}
	return res.Body.Bytes()
}

func readReportOracle(t *testing.T, name string, target any) {
	t.Helper()
	content, err := os.ReadFile("../../../migration/oracles/golden/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(content, target); err != nil {
		t.Fatal(err)
	}
}

func replayReportJournal(t *testing.T, env reportTest) map[string]int64 {
	t.Helper()
	var fixture struct {
		Evidence struct {
			Accounts []struct {
				Code    string `json:"code"`
				Name    string `json:"name"`
				Type    string `json:"type"`
				Subtype string `json:"subtype"`
				Normal  string `json:"normal_balance"`
				Active  bool   `json:"is_active"`
			} `json:"accounts"`
			Contacts []struct {
				Name     string `json:"display_name"`
				Customer bool   `json:"is_customer"`
				Vendor   bool   `json:"is_vendor"`
				Employee bool   `json:"is_employee"`
				Active   bool   `json:"is_active"`
			} `json:"contacts"`
			Journal struct {
				Entries []struct {
					Date   string `json:"entry_date"`
					Number string `json:"entry_no"`
					Memo   string `json:"memo"`
					Source string `json:"source_type"`
					Posted bool   `json:"is_posted"`
					Lines  []struct {
						Code    string `json:"account_code"`
						Contact string `json:"contact"`
						Memo    string `json:"memo"`
						Debit   int64  `json:"debit_cents"`
						Credit  int64  `json:"credit_cents"`
						Order   int    `json:"line_order"`
					} `json:"lines"`
				} `json:"entries"`
			} `json:"journal"`
		} `json:"evidence"`
	}
	readReportOracle(t, "representative-ledger", &fixture)
	accounts, accountIDs, contacts := make(map[string]string), make(map[string]int64), make(map[string]string)
	for i, account := range fixture.Evidence.Accounts {
		subtype := account.Subtype
		if subtype == "owners_equity" {
			subtype = "owner_equity"
		}
		id := int64(i + 1)
		record := saveJournalRouteRecord(t, env.app, ledger.CollectionAccounts, map[string]any{
			"company": env.company.Id, "public_id": id, "code": account.Code, "name": account.Name,
			"type": account.Type, "subtype": subtype, "normal_balance": account.Normal, "is_active": account.Active,
		})
		accounts[account.Code], accountIDs[account.Code] = record.Id, id
	}
	for i, contact := range fixture.Evidence.Contacts {
		record := saveJournalRouteRecord(t, env.app, ledger.CollectionContacts, map[string]any{
			"company": env.company.Id, "public_id": i + 1, "display_name": contact.Name, "is_active": contact.Active,
			"is_customer": contact.Customer, "is_vendor": contact.Vendor, "is_employee": contact.Employee,
			"company_name": contact.Name + " Co.", "phone": "555-0100",
			"email": strings.ReplaceAll(strings.ToLower(contact.Name), " ", "-") + "@example.test",
		})
		contacts[contact.Name] = record.Id
	}
	insert := func(publicID int, number, date, memo, source string, posted bool) *core.Record {
		return saveJournalRouteRecord(t, env.app, ledger.CollectionJournalEntries, map[string]any{
			"company": env.company.Id, "public_id": publicID, "entry_no": number, "entry_date": date,
			"memo": memo, "source_kind": source, "is_posted": posted, "revision": 1,
		})
	}
	sourceKinds := map[string]string{
		"Invoice": "invoice", "Bill": "bill", "CustomerReceipt": "customer_receipt", "BillPayment": "bill_payment",
	}
	lineID := 0
	for i, entry := range fixture.Evidence.Journal.Entries {
		parts := strings.Split(entry.Source, "\\")
		record := insert(i+1, entry.Number, entry.Date, entry.Memo, sourceKinds[parts[len(parts)-1]], entry.Posted)
		for _, line := range entry.Lines {
			lineID++
			saveJournalRouteRecord(t, env.app, ledger.CollectionJournalLines, map[string]any{
				"company": env.company.Id, "public_id": lineID, "journal_entry": record.Id, "account": accounts[line.Code],
				"contact": contacts[line.Contact], "line_order": line.Order, "entry_date": entry.Date,
				"debit_cents": line.Debit, "credit_cents": line.Credit, "memo": line.Memo, "is_posted": entry.Posted,
			})
		}
	}
	draft := insert(500, "DRAFT", "2025-02-01", "Draft should be invisible", "", false)
	saveJournalRouteRecord(t, env.app, ledger.CollectionJournalLines, map[string]any{
		"company": env.company.Id, "public_id": 500, "journal_entry": draft.Id, "account": accounts["4000"],
		"entry_date": "2025-02-01", "credit_cents": 98765, "is_posted": false,
	})
	return accountIDs
}

func TestStaffReportCatalogAccess(t *testing.T) {
	env := newReportTest(t)
	anonymous := env
	anonymous.token = ""
	anonymous.get(t, "", http.StatusUnauthorized)
	body := env.get(t, "", http.StatusOK)
	if !strings.Contains(string(body), "reports.audit-log") || strings.Contains(string(body), "reports.form-1099") {
		t.Fatalf("unexpected Canadian owner catalog: %s", body)
	}
	env.member.Set("role", auth.RoleCustom)
	env.member.Set("sections", []string{string(auth.SectionReports)})
	if err := env.app.Save(env.member); err != nil {
		t.Fatal(err)
	}
	env.company.Set("address_country", "US")
	if err := env.app.Save(env.company); err != nil {
		t.Fatal(err)
	}
	body = env.get(t, "", http.StatusOK)
	if strings.Contains(string(body), "reports.audit-log") || !strings.Contains(string(body), "reports.form-1099") {
		t.Fatalf("unexpected US staff catalog: %s", body)
	}
	env.member.Set("active", false)
	if err := env.app.Save(env.member); err != nil {
		t.Fatal(err)
	}
	env.get(t, "", http.StatusNotFound)
}

func TestStaffJournalReportsMatchLaravel(t *testing.T) {
	env := newReportTest(t)
	accountIDs := replayReportJournal(t, env)
	var expected struct {
		Evidence struct {
			Period       reporting.Period `json:"range"`
			AccountCode  string           `json:"account_code"`
			General      map[string]any   `json:"general_ledger"`
			Single       map[string]any   `json:"single_account"`
			Transactions []map[string]any `json:"transactions"`
		} `json:"evidence"`
	}
	readReportOracle(t, "staff-reports", &expected)
	golden := expected.Evidence
	query := url.Values{"start": {golden.Period.Start}, "end": {golden.Period.End}}
	fetch := func(path string) reporting.Result {
		t.Helper()
		var got reporting.Result
		content := env.get(t, path+"?"+query.Encode(), http.StatusOK)
		if err := json.Unmarshal(content, &got); err != nil {
			t.Fatal(err)
		}
		if got.Tables[0].Rows[0].Drills["entry_no"].Path == "" {
			t.Fatalf("missing journal entry drill: %s", content)
		}
		return got
	}

	general := fetch("/general-ledger").Tables
	entries := make([]map[string]any, 0, len(general[0].Rows))
	for _, entry := range general[0].Rows {
		lines := make([]any, 0)
		for _, line := range general[1].Rows {
			if line.Values["entry_no"] != entry.Values["entry_no"] {
				continue
			}
			delete(line.Values, "entry_no")
			lines = append(lines, line.Values)
		}
		entry.Values["lines"] = lines
		entries = append(entries, entry.Values)
	}
	general[0].Totals["entries"] = entries
	assertReportOracle(t, "all accounts", golden.General, general[0].Totals)

	query.Set("account", strconv.FormatInt(accountIDs[golden.AccountCode], 10))
	single := fetch("/general-ledger").Tables[0]
	single.Totals["lines"] = reportRowValues(single.Rows)
	delete(single.Totals, "line_count")
	assertReportOracle(t, "single account", golden.Single, single.Totals)

	query.Del("account")
	query.Set("group", "month")
	txs := fetch("/transactions").Tables[0]
	assertReportOracle(t, "transactions", golden.Transactions, reportRowValues(txs.Rows))
	env.get(t, fmt.Sprintf("/general-ledger?start=%s&end=2025-99-01", golden.Period.Start), http.StatusBadRequest)
}

func reportRowValues(rows []reporting.Row) []map[string]any {
	result := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		result = append(result, row.Values)
	}
	return result
}

func assertReportOracle(t *testing.T, label string, want, got any) {
	t.Helper()
	normalize := func(value any) any {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		var normalized any
		if err := json.Unmarshal(data, &normalized); err != nil {
			t.Fatal(err)
		}
		return normalized
	}
	if !reflect.DeepEqual(normalize(want), normalize(got)) {
		t.Fatalf("%s differs from Laravel:\nwant %+v\n got %+v", label, want, got)
	}
}

func replayReportDocuments(t *testing.T, env reportTest, repName, repInvoice string) int64 {
	t.Helper()
	type line struct {
		Account  string `json:"account_code"`
		Memo     string `json:"description"`
		Quantity string `json:"quantity"`
		Price    int64  `json:"unit_price_cents"`
		Subtotal int64  `json:"line_subtotal_cents"`
		Tax      int64  `json:"line_tax_cents"`
		Total    int64  `json:"line_total_cents"`
	}
	type document struct {
		InvoiceNo   string `json:"invoice_no"`
		BillNo      string `json:"bill_no"`
		InvoiceDate string `json:"invoice_date"`
		BillDate    string `json:"bill_date"`
		DueDate     string `json:"due_date"`
		Contact     string `json:"contact"`
		Status      string `json:"status"`
		Subtotal    int64  `json:"subtotal_cents"`
		Tax         int64  `json:"tax_cents"`
		Total       int64  `json:"total_cents"`
		Paid        int64  `json:"amount_paid_cents"`
		Lines       []line `json:"lines"`
	}
	type payment struct {
		ReceiptNo   string `json:"receipt_no"`
		PaymentNo   string `json:"payment_no"`
		ReceiptDate string `json:"receipt_date"`
		PaymentDate string `json:"payment_date"`
		BankIn      string `json:"deposit_to_account"`
		BankOut     string `json:"paid_from_account"`
		Contact     string `json:"contact"`
		Status      string `json:"status"`
		Amount      int64  `json:"amount_cents"`
	}
	type application struct {
		ReceiptNo string `json:"receipt_no"`
		PaymentNo string `json:"payment_no"`
		InvoiceNo string `json:"invoice_no"`
		BillNo    string `json:"bill_no"`
		Amount    int64  `json:"amount_cents"`
	}
	var fixture struct {
		Evidence struct {
			Documents struct {
				Invoices []document `json:"invoices"`
				Bills    []document `json:"bills"`
				Receipts []payment  `json:"customer_receipts"`
				Payments []payment  `json:"bill_payments"`
			} `json:"documents"`
			Applications struct {
				Receipts []application `json:"receipt_applications"`
				Payments []application `json:"bill_payment_applications"`
			} `json:"applications"`
		} `json:"evidence"`
	}
	readReportOracle(t, "representative-ledger", &fixture)
	load := func(collection, field string) map[string]*core.Record {
		t.Helper()
		all, err := env.app.FindRecordsByFilter(collection, "company = {:company}", "", 0, 0, map[string]any{"company": env.company.Id})
		if err != nil {
			t.Fatal(err)
		}
		result := make(map[string]*core.Record)
		for _, rec := range all {
			result[rec.GetString(field)] = rec
		}
		return result
	}
	contacts := load(ledger.CollectionContacts, "display_name")
	accounts := load(ledger.CollectionAccounts, "code")
	journals := load(ledger.CollectionJournalEntries, "memo")
	rep := contacts[repName]
	documents := fixture.Evidence.Documents
	docIDs := make(map[string]string)
	for _, resource := range []struct {
		table, foreignKey, date, number, sourceLabel string
		documents                                    []document
	}{
		{"invoices", "invoice", "invoice_date", "invoice_no", "Invoice", documents.Invoices},
		{"bills", "bill", "bill_date", "bill_no", "Bill", documents.Bills},
	} {
		lineID := 0
		insert := func(id int, doc document, deleted bool) {
			number, date := doc.InvoiceNo, doc.InvoiceDate
			if resource.table == "bills" {
				number, date = doc.BillNo, doc.BillDate
			}
			fields := map[string]any{
				"company": env.company.Id, "public_id": id, "contact": contacts[doc.Contact].Id,
				resource.date: date, resource.number: number, "due_date": doc.DueDate, "bill_type": "vendor",
				"status": doc.Status, "subtotal_cents": doc.Subtotal, "tax_cents": doc.Tax, "total_cents": doc.Total,
				"amount_paid_cents": doc.Paid,
			}
			if journal := journals[resource.sourceLabel+" "+number+" — "+doc.Contact]; journal != nil {
				fields["journal_entry"] = journal.Id
			}
			if number == repInvoice {
				fields["sales_rep"] = rep.Id
			}
			if deleted {
				fields["deleted_at"] = time.Now().UTC()
			}
			parent := saveJournalRouteRecord(t, env.app, resource.table, fields)
			docIDs[number] = parent.Id
			for i, line := range doc.Lines {
				lineID++
				saveJournalRouteRecord(t, env.app, resource.foreignKey+"_lines", map[string]any{
					"company": env.company.Id, "public_id": lineID, resource.foreignKey: parent.Id, "account": accounts[line.Account].Id,
					"description": line.Memo, "quantity": line.Quantity, "unit_price_cents": line.Price, "line_order": i,
					"line_subtotal_cents": line.Subtotal, "line_tax_cents": line.Tax, "line_total_cents": line.Total,
				})
			}
		}
		for i, doc := range resource.documents {
			insert(i+1, doc, false)
		}
		draft := resource.documents[0]
		draft.InvoiceNo, draft.BillNo, draft.InvoiceDate, draft.BillDate = "DRAFT", "DRAFT", "2025-02-01", "2025-02-01"
		draft.Status = "draft"
		insert(500, draft, true)
	}
	for _, resource := range []struct {
		table, foreignKey, date, number, bank, application, doc string
		payments                                                []payment
		applications                                            []application
	}{
		{"customer_receipts", "customer_receipt", "receipt_date", "receipt_no", "deposit_to_account", "receipt_applications", "invoice", documents.Receipts, fixture.Evidence.Applications.Receipts},
		{"bill_payments", "bill_payment", "payment_date", "payment_no", "paid_from_account", "bill_payment_applications", "bill", documents.Payments, fixture.Evidence.Applications.Payments},
	} {
		paymentIDs := make(map[string]string)
		for i, payment := range resource.payments {
			number, date, bank := payment.ReceiptNo, payment.ReceiptDate, payment.BankIn
			if resource.doc == "bill" {
				number, date, bank = payment.PaymentNo, payment.PaymentDate, payment.BankOut
			}
			rec := saveJournalRouteRecord(t, env.app, resource.table, map[string]any{
				"company": env.company.Id, "public_id": i + 1, "contact": contacts[payment.Contact].Id,
				resource.number: number, resource.date: date, resource.bank: accounts[bank].Id,
				"payment_type": "vendor", "status": payment.Status, "amount_cents": payment.Amount,
			})
			paymentIDs[number] = rec.Id
		}
		for i, application := range resource.applications {
			payment, document := application.ReceiptNo, application.InvoiceNo
			if resource.doc == "bill" {
				payment, document = application.PaymentNo, application.BillNo
			}
			saveJournalRouteRecord(t, env.app, resource.application, map[string]any{
				"company": env.company.Id, "public_id": i + 1, "amount_cents": application.Amount,
				resource.foreignKey: paymentIDs[payment], resource.doc: docIDs[document],
			})
		}
	}
	return rep.GetInt64("public_id")
}

func TestStaffSalesAndPurchasesReportsMatchLaravel(t *testing.T) {
	env := newReportTest(t)
	replayReportJournal(t, env)
	var snapshot struct {
		Evidence map[string]json.RawMessage `json:"evidence"`
	}
	readReportOracle(t, "staff-reports", &snapshot)
	evidence := snapshot.Evidence
	var period reporting.Period
	var fixture struct {
		Name    string `json:"name"`
		Invoice string `json:"invoice"`
	}
	if err := json.Unmarshal(evidence["range"], &period); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(evidence["sales_rep_fixture"], &fixture); err != nil {
		t.Fatal(err)
	}
	rep := replayReportDocuments(t, env, fixture.Name, fixture.Invoice)
	query := url.Values{"start": {period.Start}, "end": {period.End}}
	for _, report := range []struct {
		path, oracle, localID string
	}{
		{"/sales-by-customer", "sales_by_customer", "key"},
		{"/sales-by-item", "sales_by_item", "key"},
		{"/sales-by-rep", "sales_by_rep", "key"},
		{"/sales-by-customer-detail", "sales_by_customer_detail", "contact_id"},
		{"/sales-by-rep/" + strconv.FormatInt(rep, 10), "sales_by_rep_detail", ""},
		{"/purchases-by-vendor", "purchases_by_vendor", "key"},
		{"/purchases-by-item", "purchases_by_item", "key"},
	} {
		t.Run(report.oracle, func(t *testing.T) {
			var want []map[string]any
			if err := json.Unmarshal(evidence[report.oracle], &want); err != nil {
				t.Fatal(err)
			}
			var result reporting.Result
			if err := json.Unmarshal(env.get(t, report.path+"?"+query.Encode(), http.StatusOK), &result); err != nil {
				t.Fatal(err)
			}
			rows := reportRowValues(result.Tables[0].Rows)
			for _, row := range rows {
				delete(row, report.localID)
			}
			assertReportOracle(t, report.oracle, want, rows)
		})
	}
}

func TestStaffFinancialReportsMatchLaravel(t *testing.T) {
	env := newReportTest(t)
	replayReportJournal(t, env)
	replayReportDocuments(t, env, "Customer 1", "")
	var snapshot struct {
		Evidence map[string]json.RawMessage `json:"evidence"`
	}
	readReportOracle(t, "staff-reports", &snapshot)
	evidence := snapshot.Evidence
	var period reporting.Period
	if err := json.Unmarshal(evidence["range"], &period); err != nil {
		t.Fatal(err)
	}
	query := url.Values{"start": {period.Start}, "end": {period.End}, "compare": {"prior_year"}}
	for _, report := range []struct {
		path, oracle, basis string
	}{
		{"/income-statement", "income_accrual", "accrual"},
		{"/income-statement", "income_cash", "cash"},
		{"/cash-flow", "cash_flow", ""},
	} {
		t.Run(report.oracle, func(t *testing.T) {
			query.Set("basis", report.basis)
			var result reporting.Result
			if err := json.Unmarshal(env.get(t, report.path+"?"+query.Encode(), http.StatusOK), &result); err != nil {
				t.Fatal(err)
			}
			got := make(map[string]any)
			for _, table := range result.Tables {
				if table.Key == "summary" {
					for _, row := range table.Rows {
						metric := row.Values["metric"].(string)
						got[metric], got["prior_"+metric] = row.Values["current"], row.Values["prior"]
					}
					for key, value := range table.Totals {
						got[key] = value
					}
					continue
				}
				for _, row := range table.Rows {
					delete(row.Values, "change")
				}
				got[table.Key] = reportRowValues(table.Rows)
			}
			var want map[string]any
			if err := json.Unmarshal(evidence[report.oracle], &want); err != nil {
				t.Fatal(err)
			}
			assertReportOracle(t, report.oracle, want, got)
		})
	}
	t.Run("cash_on_hand", func(t *testing.T) {
		var result reporting.Result
		if err := json.Unmarshal(env.get(t, "/cash-on-hand?as_of="+period.End, http.StatusOK), &result); err != nil {
			t.Fatal(err)
		}
		var want []map[string]any
		if err := json.Unmarshal(evidence["cash_on_hand"], &want); err != nil {
			t.Fatal(err)
		}
		assertReportOracle(t, "cash_on_hand", want, reportRowValues(result.Tables[0].Rows))
	})
}

func TestStaffAgingAndOpenDocumentsMatchLaravel(t *testing.T) {
	env := newReportTest(t)
	replayReportJournal(t, env)
	replayReportDocuments(t, env, "Customer 1", "")
	var snapshot struct {
		Evidence struct {
			Period reporting.Period `json:"range"`
			Open   map[string]any   `json:"open_documents"`
			Aging  map[string]struct {
				Summary any `json:"summary"`
				Detail  any `json:"detail"`
			} `json:"aging"`
		} `json:"evidence"`
	}
	readReportOracle(t, "staff-reports", &snapshot)
	filter := "?as_of=" + snapshot.Evidence.Period.End
	fetch := func(t *testing.T, path string) []reporting.Table {
		t.Helper()
		var result reporting.Result
		if err := json.Unmarshal(env.get(t, path, http.StatusOK), &result); err != nil {
			t.Fatal(err)
		}
		for _, table := range result.Tables {
			for _, row := range table.Rows {
				delete(row.Values, "contact_id")
				delete(row.Values, "id")
				delete(row.Values, "doc_id")
			}
		}
		return result.Tables
	}
	for key, oracle := range snapshot.Evidence.Open {
		t.Run(key, func(t *testing.T) {
			table := fetch(t, "/"+key+filter)[0]
			assertReportOracle(t, key, oracle, map[string]any{"rows": reportRowValues(table.Rows), "totals": table.Totals})
		})
	}
	for kind, oracle := range snapshot.Evidence.Aging {
		t.Run(kind, func(t *testing.T) {
			path := "/" + kind + "-aging" + filter + "&open_only=0"
			summary := fetch(t, path)[0]
			assertReportOracle(t, "aging summary", oracle.Summary, map[string]any{"rows": reportRowValues(summary.Rows), "totals": summary.Totals})

			detail := fetch(t, path+"&view=detail")
			adjustments := detail[len(detail)-1]
			buckets := make(map[string]any)
			for _, table := range detail[:len(detail)-1] {
				buckets[table.Key] = map[string]any{"label": table.Label, "rows": reportRowValues(table.Rows), "subtotal": table.Totals["subtotal"]}
			}
			assertReportOracle(t, "aging detail", oracle.Detail, map[string]any{
				"buckets": buckets, "adjustments": reportRowValues(adjustments.Rows),
				"adjustments_total": adjustments.Totals["subtotal"], "grand_total": adjustments.Totals["grand_total"],
			})
		})
	}
}

func TestStaffInventoryReportsMatchLaravel(t *testing.T) {
	env := newReportTest(t)
	var snapshot struct {
		Evidence struct {
			Period    reporting.Period `json:"range"`
			Inventory struct {
				Stock     any `json:"stock"`
				Valuation any `json:"valuation"`
			} `json:"inventory_reports"`
		} `json:"evidence"`
	}
	readReportOracle(t, "staff-reports", &snapshot)
	date := snapshot.Evidence.Period.End
	item := saveJournalRouteRecord(t, env.app, ledger.CollectionItems, map[string]any{
		"company": env.company.Id, "public_id": 1, "name": "Oracle Widget", "sku": "WIDGET",
		"type": "inventory", "track_inventory": true, "is_active": true,
		"qty_on_hand": "6", "reorder_point": "10", "avg_cost_cents": 267,
	})
	for i, values := range [][2]int{{4, 250}, {2, 300}} {
		qty, cost := values[0], values[1]
		layer := saveJournalRouteRecord(t, env.app, ledger.CollectionStockLayers, map[string]any{
			"company": env.company.Id, "public_id": i + 1, "item": item.Id, "layer_date": date,
			"source_kind": "stock_adjustment", "source_id": "fixture", "qty_initial": strconv.Itoa(qty),
			"qty_remaining": strconv.Itoa(qty), "unit_cost_cents": cost, "sequence_order": i + 1,
		})
		saveJournalRouteRecord(t, env.app, ledger.CollectionStockMovements, map[string]any{
			"company": env.company.Id, "public_id": i + 1, "item": item.Id, "stock_layer": layer.Id, "movement_date": date,
			"movement_type": "adjustment", "source_kind": "stock_adjustment", "source_id": "fixture",
			"qty_change": strconv.Itoa(qty), "unit_cost_cents": cost, "value_cents": qty * cost, "sequence_order": i + 1,
		})
	}

	var stock reporting.Result
	if err := json.Unmarshal(env.get(t, "/inventory-stock-status", http.StatusOK), &stock); err != nil {
		t.Fatal(err)
	}
	for _, row := range stock.Tables[0].Rows {
		delete(row.Values, "item_id")
	}
	assertReportOracle(t, "stock", snapshot.Evidence.Inventory.Stock, reportRowValues(stock.Tables[0].Rows))

	var valuation ledger.InventoryValuationReport
	if err := json.Unmarshal(env.get(t, "/inventory-valuation?as_of="+date, http.StatusOK), &valuation); err != nil {
		t.Fatal(err)
	}
	rows := make([]map[string]any, 0, len(valuation.Items))
	for _, item := range valuation.Items {
		qty, err := strconv.ParseFloat(item.QtyOnHand, 64)
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, map[string]any{"name": item.Name, "sku": item.SKU, "qty": qty,
			"avg_cost_cents": item.AvgCostCents, "value_cents": item.TotalValueCents})
	}
	assertReportOracle(t, "valuation", snapshot.Evidence.Inventory.Valuation,
		map[string]any{"rows": rows, "total_value_cents": valuation.TotalValuationCents})
}

func TestStaffPayrollRegisterMatchesLaravel(t *testing.T) {
	env := newReportTest(t)
	var snapshot struct {
		Evidence struct {
			Period   reporting.Period `json:"range"`
			Register any              `json:"payroll_register"`
		} `json:"evidence"`
	}
	readReportOracle(t, "staff-reports", &snapshot)
	employee := saveJournalRouteRecord(t, env.app, ledger.CollectionContacts, map[string]any{
		"company": env.company.Id, "public_id": 1, "display_name": "Oracle Employee", "is_active": true, "is_employee": true,
	})
	for i, status := range []string{"posted", "paid", "draft"} {
		run := saveJournalRouteRecord(t, env.app, ledger.CollectionPayRuns, map[string]any{
			"company": env.company.Id, "public_id": i + 1, "pay_run_no": fmt.Sprintf("ORACLE-%d", i+1), "status": status,
			"period_start": "2025-06-01", "period_end": "2025-06-14", "pay_frequency": "biweekly",
			"pay_date": fmt.Sprintf("2025-06-%d", 20+i),
		})
		saveJournalRouteRecord(t, env.app, ledger.CollectionPayRunItems, map[string]any{
			"company": env.company.Id, "public_id": i + 1, "pay_run": run.Id, "contact": employee.Id,
			"province": "QC", "gross_cents": 123456, "net_pay_cents": 97560,
			"qpp_cents": 7000, "qpp2_cents": 550, "employer_qpp_cents": 7000, "employer_qpp2_cents": 550,
			"ei_cents": 1250, "employer_ei_cents": 1750, "qpip_cents": 600, "employer_qpip_cents": 840,
			"employer_qhsf_cents": 200, "employer_cnesst_cents": 100, "employer_wc_cents": 190,
			"federal_tax_cents": 8000, "quebec_tax_cents": 8200, "additional_tax_cents": 173,
			"recurring_deductions": []ledger.PayrollRecurringAmount{{Code: "union", Name: "Union", AmountCents: 123}},
		})
	}
	path := "/payroll/reports/register?from=" + snapshot.Evidence.Period.Start + "&to=" + snapshot.Evidence.Period.End
	var result reporting.Result
	if err := json.Unmarshal(env.getCompany(t, path, http.StatusOK), &result); err != nil {
		t.Fatal(err)
	}
	table := result.Tables[0]
	assertReportOracle(t, "payroll register", snapshot.Evidence.Register,
		map[string]any{"rows": reportRowValues(table.Rows), "totals": table.Totals})

	env.member.Set("role", auth.RoleCustom)
	env.member.Set("sections", []string{string(auth.SectionReports)})
	if err := env.app.Save(env.member); err != nil {
		t.Fatal(err)
	}
	env.getCompany(t, path, http.StatusForbidden)
}

func TestStaffSalesTaxMatchesLaravel(t *testing.T) {
	env := newReportTest(t)
	var snapshot struct {
		Evidence struct {
			Period   reporting.Period `json:"range"`
			SalesTax struct {
				Summary map[string]any `json:"summary"`
				Drill   any            `json:"drill"`
			} `json:"sales_tax"`
		} `json:"evidence"`
	}
	readReportOracle(t, "staff-reports", &snapshot)
	fixture := snapshot.Evidence
	accountLabel := fixture.SalesTax.Summary["payable_account"].(string)
	code, name, _ := strings.Cut(accountLabel, " — ")
	accounts := make([]*core.Record, 0, 4)
	for i, account := range []struct{ code, name, kind, subtype, normal string }{
		{code, name, "liability", "tax_payable", "credit"},
		{"4000", "Sales", "income", "income", "credit"},
		{"6000", "Advertising", "expense", "expense", "debit"},
		{"1000", "Chequing", "asset", "bank", "debit"},
	} {
		accounts = append(accounts, saveJournalRouteRecord(t, env.app, ledger.CollectionAccounts, map[string]any{
			"company": env.company.Id, "public_id": i + 1, "code": account.code, "name": account.name,
			"type": account.kind, "subtype": account.subtype, "normal_balance": account.normal, "is_active": true,
		}))
	}
	saveJournalRouteRecord(t, env.app, ledger.CollectionTaxAgencies, map[string]any{
		"company": env.company.Id, "public_id": 1, "name": "Oracle GST", "liability_account": accounts[0].Id, "is_active": true,
	})
	for i, amount := range []int{1203, -401, -202, 999} {
		posted := i < 3
		entry := saveJournalRouteRecord(t, env.app, ledger.CollectionJournalEntries, map[string]any{
			"company": env.company.Id, "public_id": i + 1, "entry_no": fmt.Sprintf("TAX-%d", i+1),
			"entry_date": fixture.Period.End, "is_posted": posted, "revision": 1,
		})
		for j, leg := range []struct {
			account int
			amount  int
		}{{0, amount}, {i%3 + 1, -amount}} {
			saveJournalRouteRecord(t, env.app, ledger.CollectionJournalLines, map[string]any{
				"company": env.company.Id, "public_id": i*2 + j + 1, "journal_entry": entry.Id,
				"account": accounts[leg.account].Id, "line_order": j, "entry_date": fixture.Period.End,
				"debit_cents": max(0, -leg.amount), "credit_cents": max(0, leg.amount), "is_posted": posted,
			})
		}
	}
	query := url.Values{"start": {fixture.Period.Start}, "end": {fixture.Period.End}, "agency": {"1"}, "bucket": {"collected"}}
	var result reporting.Result
	if err := json.Unmarshal(env.get(t, "/sales-tax?"+query.Encode(), http.StatusOK), &result); err != nil {
		t.Fatal(err)
	}
	agency := result.Tables[0].Rows[0].Values
	delete(agency, "agency_id")
	assertReportOracle(t, "sales tax summary", fixture.SalesTax.Summary, agency)
	assertReportOracle(t, "sales tax drill", fixture.SalesTax.Drill, reportRowValues(result.Tables[1].Rows))
}

func TestStaffListReportsMatchLaravel(t *testing.T) {
	env := newReportTest(t)
	replayReportJournal(t, env)
	var snapshot struct {
		Evidence struct {
			Period reporting.Period `json:"range"`
			Lists  map[string]any   `json:"lists"`
		} `json:"evidence"`
	}
	readReportOracle(t, "staff-reports", &snapshot)
	for _, report := range []string{"account-list", "customer-contact-list", "vendor-contact-list"} {
		t.Run(report, func(t *testing.T) {
			path := "/" + report
			if report == "account-list" {
				path += "?as_of=" + snapshot.Evidence.Period.End
			}
			var result reporting.Result
			if err := json.Unmarshal(env.get(t, path, http.StatusOK), &result); err != nil {
				t.Fatal(err)
			}
			rows := reportRowValues(result.Tables[0].Rows)
			for _, row := range rows {
				delete(row, "id")
			}
			assertReportOracle(t, report, snapshot.Evidence.Lists[report], rows)
		})
	}
}
