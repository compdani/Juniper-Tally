package postingtest

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/ledger"
	"github.com/compdani/lineledger/internal/reporting"
	"github.com/compdani/lineledger/internal/web"
	"github.com/xuri/excelize/v2"
)

func TestStaffForm1099LegacyPaymentsAreUnassigned(t *testing.T) {
	env := newReportTest(t)
	env.company.Set("currency_code", "USD")
	if err := env.app.Save(env.company); err != nil {
		t.Fatal(err)
	}
	var snapshot struct {
		Evidence struct {
			Vendors  map[string][]any
			Payments [][]any
			Reports  map[string]struct {
				Rows      []map[string]any
				Published bool `json:"threshold_published"`
			}
		}
	}
	readReportOracle(t, "us-1099", &snapshot)
	fixture := snapshot.Evidence
	vendors := make(map[string]*core.Record, len(fixture.Vendors))
	for i, name := range []string{"At threshold", "Below threshold", "Over threshold", "Unflagged", "Non-vendor", "Zero payments"} {
		values := fixture.Vendors[name]
		vendors[name] = saveJournalRouteRecord(t, env.app, ledger.CollectionContacts, map[string]any{
			"company": env.company.Id, "public_id": i + 1, "display_name": name,
			"is_vendor": values[0], "track_1099": values[1], "tax_number": values[2],
		})
	}
	bank := saveJournalRouteRecord(t, env.app, ledger.CollectionAccounts, map[string]any{
		"company": env.company.Id, "public_id": 1, "code": "1000", "name": "Bank", "type": "asset",
		"subtype": "bank", "normal_balance": "debit", "is_active": true,
	})
	card := saveJournalRouteRecord(t, env.app, ledger.CollectionAccounts, map[string]any{
		"company": env.company.Id, "public_id": 2, "code": "2000", "name": "Credit Card", "type": "liability",
		"subtype": "credit_card", "normal_balance": "credit", "is_active": true,
	})
	app := saveJournalRouteRecord(t, env.app, "payment_methods", map[string]any{
		"company": env.company.Id, "public_id": 1, "name": "Oracle Pay App", "is_active": true, "is_card": true,
	})
	// PocketBase excludes deleted payments and checks in addition to expenses.
	payments := append(fixture.Payments,
		[]any{"Below threshold", "bill", "2026-05-01", 12345, "bank", nil, "deleted"},
		[]any{"Below threshold", "cheque", "2026-05-01", 12345, "bank", nil, "deleted"})
	for i, payment := range payments {
		name, source, date := payment[0].(string), payment[1].(string), payment[2].(string)
		vendor := vendors[name]
		number := fmt.Sprintf("ORACLE-%d", i+1)
		values := map[string]any{"company": env.company.Id, "public_id": i + 1, "amount_cents": payment[3], "status": "posted"}
		funding := bank.Id
		if len(payment) > 4 {
			switch payment[4] {
			case "card":
				funding = card.Id
			case "app":
				values["payment_method"] = app.Id
			}
		}
		if len(payment) > 5 && payment[5] != nil {
			values["has_home_amount_cents"], values["home_amount_cents"] = true, payment[5]
		}
		if len(payment) > 6 {
			if payment[6] == "deleted" {
				values["deleted_at"] = "2026-05-02 00:00:00.000Z"
			} else if payment[6] == "void" {
				values["status"] = "voided"
			} else {
				values["status"] = payment[6]
			}
		}
		switch source {
		case "bill":
			values["contact"], values["paid_from_account"], values["payment_type"] = vendor.Id, funding, "vendor"
			values["payment_date"], values["payment_no"] = date, number
			saveJournalRouteRecord(t, env.app, "bill_payments", values)
		case "cheque":
			values["payee_contact"], values["bank_account"] = vendor.Id, funding
			values["cheque_date"], values["cheque_no"] = date, number
			saveJournalRouteRecord(t, env.app, "cheques", values)
		case "expense":
			values["payee_contact"], values["payment_account"], values["payee_name"] = vendor.Id, funding, name
			values["expense_date"] = date
			saveJournalRouteRecord(t, env.app, "expenses", values)
		}
	}
	for year, expected := range fixture.Reports {
		t.Run(year, func(t *testing.T) {
			read := func(suffix string) reporting.Table {
				t.Helper()
				var result reporting.Result
				path := "/1099-summary?year=" + year + suffix
				if err := json.Unmarshal(env.get(t, path, http.StatusOK), &result); err != nil {
					t.Fatal(err)
				}
				return result.Tables[0]
			}
			filtered := read("")
			if len(filtered.Rows) != 0 {
				t.Fatalf("unassigned payments qualified for filing: %+v", filtered.Rows)
			}
			all := read("&all=1&accounts=all")
			var total float64
			for _, want := range expected.Rows {
				want["files_1099_nec"], want["files_1099_misc"] = want["meets_threshold"], false
				delete(want, "meets_threshold")
				want["unassigned"] = want["total_cents"]
				total += want["total_cents"].(float64)
				for _, box := range []string{"nec_1", "misc_1", "misc_2", "misc_3", "misc_6", "misc_10"} {
					want[box] = float64(0)
				}
			}
			for _, row := range all.Rows {
				if row.Values["contact_id"] == nil {
					t.Fatalf("missing contact ID: %+v", row)
				}
				delete(row.Values, "contact_id")
			}
			assertReportOracle(t, year, expected.Rows, reportRowValues(all.Rows))
			if all.Totals["total_cents"] != total || all.Totals["unassigned"] != total ||
				all.Totals["threshold_published"] != expected.Published || filtered.Totals["has_unassigned"] != (total != 0) ||
				all.Totals["has_unassigned"] != (total != 0) {
				t.Fatalf("unexpected totals: filtered=%v all=%v", filtered.Totals, all.Totals)
			}
		})
	}
	env.get(t, "/1099-summary?year=-1", http.StatusBadRequest)
	env.company.Set("address_country", "CA")
	if err := env.app.Save(env.company); err != nil {
		t.Fatal(err)
	}
	env.get(t, "/1099-summary?year=2026", http.StatusForbidden)
}

func TestStaffVendor1099TrackingContactAPI(t *testing.T) {
	env := newReportTest(t)
	path := web.APIPrefix + "/companies/report-fixture/contacts"
	send := func(method, path, body string, status int) ledger.ContactResult {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+env.token)
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		env.handler.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, res.Code, status, res.Body)
		}
		var contact ledger.ContactResult
		if err := json.Unmarshal(res.Body.Bytes(), &contact); err != nil {
			t.Fatal(err)
		}
		return contact
	}
	created := send(http.MethodPost, path, `{"display_name":"Tracked Vendor","is_vendor":true,"track_1099":true,"active":true}`, http.StatusCreated)
	if !created.Track1099 {
		t.Fatal("create lost track_1099")
	}
	entry := fmt.Sprintf("%s/%d", path, created.ID)
	if !send(http.MethodGet, entry, "", http.StatusOK).Track1099 {
		t.Fatal("get lost track_1099")
	}
	updated := send(http.MethodPut, entry, fmt.Sprintf(`{"display_name":"Renamed Vendor","is_vendor":true,"active":true,"expected_updated":%q}`, created.Updated), http.StatusOK)
	if !updated.Track1099 {
		t.Fatal("an older client cleared the flag")
	}
	cleared := send(http.MethodPut, entry, fmt.Sprintf(`{"display_name":"Renamed Vendor","is_vendor":true,"active":true,"track_1099":false,"expected_updated":%q}`, updated.Updated), http.StatusOK)
	if cleared.Track1099 {
		t.Fatal("update did not clear the flag")
	}
}

func TestStaffForm1099InventoryChecks(t *testing.T) {
	env := newReportTest(t)
	actor, service := reportPrincipal(t, env)
	input := ledger.AccountInput{Code: "121", Name: "Inventory", Subtype: "inventory", Active: true}
	account, err := service.SaveAccount(t.Context(), actor, env.company.Id, input)
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := env.app.FindFirstRecordByData(ledger.CollectionAccounts, "code", input.Code)
	if err != nil {
		t.Fatal(err)
	}
	save := func(collection string, fields map[string]any) *core.Record {
		t.Helper()
		fields["company"] = env.company.Id
		return saveJournalRouteRecord(t, env.app, collection, fields)
	}
	bank := save("accounts", map[string]any{
		"public_id": 101, "code": "100", "name": "Bank", "type": "asset", "subtype": "bank", "normal_balance": "debit",
	})
	const name = "Tom's A/C Service"
	vendor := save("contacts", map[string]any{
		"public_id": 1, "display_name": name, "is_vendor": true, "track_1099": true,
	})
	for i, amount := range []int{250000, 100000} {
		check := save("cheques", map[string]any{
			"public_id": i + 1, "payee_contact": vendor.Id, "bank_account": bank.Id,
			"cheque_no": fmt.Sprint(i + 1), "cheque_date": fmt.Sprintf("2025-02-0%d", i+1),
			"status": "posted", "amount_cents": amount,
		})
		save("cheque_lines", map[string]any{
			"public_id": i + 1, "cheque": check.Id, "line_order": 1, "account": inventory.Id, "amount_cents": amount,
		})
	}
	const query = "year=2025&vendors=tracked&thresholds=use"
	read := func(filters string) reporting.Table {
		t.Helper()
		var result reporting.Result
		if err := json.Unmarshal(env.get(t, "/1099-summary?"+query+filters, http.StatusOK), &result); err != nil {
			t.Fatal(err)
		}
		return result.Tables[0]
	}
	all := read("&accounts=all&form=all")
	if len(all.Rows) != 1 || all.Totals["count"] != float64(1) || all.Totals["unassigned"] != float64(350000) {
		t.Fatalf("all accounts: %+v", all)
	}
	if row := all.Rows[0].Values; row["name"] != name || row["unassigned"] != float64(350000) ||
		row["total_cents"] != float64(350000) || row["nec_1"] != float64(0) ||
		row["files_1099_nec"] != true || row["files_1099_misc"] != false {
		t.Fatalf("unmapped check payments: %v", row)
	}
	for _, filters := range []string{"&accounts=allowed&form=all", "&accounts=all&form=misc"} {
		if table := read(filters); len(table.Rows) != 0 || table.Totals["has_unassigned"] != true {
			t.Fatalf("expected unmapped payments to be filtered with %s: %+v", filters, table)
		}
	}
	pdf := env.get(t, "/print/reports.form-1099?"+query+"&accounts=all&form=all", http.StatusOK)
	if printed := form1099PDFText(t, pdf); !strings.Contains(printed, "Payments without a 1099 box count toward the 1099-NEC threshold") {
		t.Fatal("All accounts PDF is missing the 1099-NEC notice")
	}

	box := ledger.Form1099NEC1
	input.ID, input.ExpectedUpdated, input.Form1099Box = account.ID, account.Updated, &box
	if saved, err := service.SaveAccount(t.Context(), actor, env.company.Id, input); err != nil || saved.Form1099Box != box {
		t.Fatalf("map inventory to NEC Box 1: %+v, %v", saved, err)
	}
	mapped := read("&accounts=allowed&form=all")
	if len(mapped.Rows) != 1 || mapped.Totals["has_unassigned"] != false || mapped.Totals["nec_1"] != float64(350000) {
		t.Fatalf("allowed accounts after mapping: %+v", mapped)
	}
	if row := mapped.Rows[0].Values; row["name"] != name || row["nec_1"] != float64(350000) || row["files_1099_nec"] != true {
		t.Fatalf("mapped check payments: %v", row)
	}
}

func TestStaffForm1099BoxAllocation(t *testing.T) {
	env := newReportTest(t)
	ids := make(map[string]int)
	save := func(collection string, fields map[string]any) *core.Record {
		t.Helper()
		ids[collection]++
		fields["company"], fields["public_id"] = env.company.Id, ids[collection]
		return saveJournalRouteRecord(t, env.app, collection, fields)
	}
	vendor := func(name string) string {
		return save("contacts", map[string]any{
			"display_name": name, "is_vendor": true, "track_1099": true, "tax_number": "12-3456789",
		}).Id
	}
	account := func(code, subtype, kind, box string) string {
		return save("accounts", map[string]any{
			"code": code, "name": code, "type": kind, "subtype": subtype, "normal_balance": "debit",
			"is_active": true, "form1099_box": box,
		}).Id
	}
	bank := account("1000", "bank", "asset", "")
	card := account("2100", "credit_card", "liability", "")
	nec := account("6000", "expense", "expense", ledger.Form1099NEC1)
	rents := account("1250", "current_asset", "asset", ledger.Form1099MISC1)
	royalties := account("6002", "other_expense", "expense", ledger.Form1099MISC2)
	unassigned := account("6003", "expense", "expense", "")
	payee := vendor("Split payments")
	bill := save("bills", map[string]any{
		"contact": payee, "bill_type": "vendor", "bill_no": "B1", "bill_date": "2025-12-20",
		"due_date": "2026-01-20", "status": "paid", "total_cents": 202,
	})
	item := save("items", map[string]any{"name": "Rent", "type": "service", "expense_account": rents})
	for i, id := range []string{nec, rents} {
		line := map[string]any{
			"bill": bill.Id, "account": id, "line_order": i + 1, "quantity": "1",
			"unit_price_cents": 101, "line_subtotal_cents": 101, "line_total_cents": 101,
		}
		if id == rents {
			line["item"] = item.Id
		}
		record := save("bill_lines", line)
		if id == rents {
			// Imported item lines can lack the account required by current writes.
			record.Set("account", "")
			if err := env.app.SaveNoValidate(record); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, day := range []string{"2026-01-10", "2026-01-20"} {
		payment := save("bill_payments", map[string]any{
			"contact": payee, "payment_type": "vendor", "payment_no": day, "payment_date": day,
			"paid_from_account": bank, "status": "posted", "amount_cents": 101,
		})
		save("bill_payment_applications", map[string]any{"bill_payment": payment.Id, "bill": bill.Id, "amount_cents": 101})
	}
	// A foreign-currency payment also has an unapplied cash portion.
	payment := save("bill_payments", map[string]any{
		"contact": payee, "payment_type": "vendor", "payment_no": "FX", "payment_date": "2026-01-21",
		"paid_from_account": bank, "status": "posted", "amount_cents": 100,
		"has_home_amount_cents": true, "home_amount_cents": 201,
	})
	save("bill_payment_applications", map[string]any{"bill_payment": payment.Id, "bill": bill.Id, "amount_cents": 50})

	expense := func(payee, funding, date string, amount int, accounts []string, weights ...int) {
		t.Helper()
		rec := save("expenses", map[string]any{
			"payee_contact": payee, "payee_name": "Vendor", "payment_account": funding, "expense_date": date,
			"status": "posted", "amount_cents": amount,
		})
		for i, id := range accounts {
			save("expense_lines", map[string]any{"expense": rec.Id, "line_order": i + 1, "account": id, "amount_cents": weights[i]})
		}
	}
	expense(payee, bank, "2026-02-01", 100, []string{nec, rents}, 1, 2)
	expense(payee, card, "2026-02-01", 200000, []string{nec}, 200000)
	check := save("cheques", map[string]any{
		"payee_contact": payee, "bank_account": bank, "cheque_no": "1001",
		"cheque_date": "2026-03-01", "status": "posted", "amount_cents": 101,
	})
	for i, id := range []string{nec, rents} {
		save("cheque_lines", map[string]any{"cheque": check.Id, "line_order": i + 1, "account": id, "amount_cents": 2 - i})
	}
	expense(vendor("Unassigned only"), bank, "2026-02-02", 250000, []string{unassigned}, 250000)
	expense(vendor("Royalty at threshold"), bank, "2026-02-02", 1000, []string{royalties}, 1000)
	expense(vendor("Royalty below threshold"), bank, "2026-02-02", 999, []string{royalties}, 999)
	contractor := vendor("NEC threshold by year")
	expense(contractor, bank, "2025-12-31", 60000, []string{nec}, 60000)
	expense(contractor, bank, "2026-01-01", 60000, []string{nec}, 60000)
	expense(vendor("2026 NEC threshold"), bank, "2026-01-01", 200000, []string{nec}, 200000)

	for _, spec := range []struct {
		name    string
		options map[string]any
	}{
		{"Untracked paid", map[string]any{}},
		{"Untracked unpaid", map[string]any{}},
		{"NEC-only active", map[string]any{}},
		{"Below MISC threshold", map[string]any{}},
		{"Inactive paid", map[string]any{"is_active": false}},
		{"Deleted paid", map[string]any{"deleted_at": "2026-03-01 00:00:00.000Z"}},
		{"Non-vendor paid", map[string]any{"is_vendor": false}},
	} {
		fields := map[string]any{"display_name": spec.name, "is_active": true, "is_vendor": true}
		for key, value := range spec.options {
			fields[key] = value
		}
		contact := save("contacts", fields)
		switch spec.name {
		case "Untracked unpaid":
		case "NEC-only active":
			expense(contact.Id, bank, "2026-02-02", 100, []string{nec}, 100)
		case "Below MISC threshold":
			expense(contact.Id, bank, "2026-02-02", 20, []string{royalties}, 20)
		default:
			expense(contact.Id, bank, "2026-02-02", 1100, []string{royalties}, 1100)
		}
	}
	mixed := save("contacts", map[string]any{
		"display_name": "Two MISC boxes", "is_vendor": true, "track_1099": true, "is_active": true,
	}).Id
	expense(mixed, bank, "2026-02-02", 1123, []string{rents, royalties}, 123, 1000)

	read := func(query string) reporting.Table {
		t.Helper()
		var result reporting.Result
		if err := json.Unmarshal(env.get(t, "/1099-summary?"+query, http.StatusOK), &result); err != nil {
			t.Fatal(err)
		}
		return result.Tables[0]
	}
	table := read("year=2026&all=1&accounts=all")
	rows := make(map[string]map[string]any)
	for _, row := range table.Rows {
		rows[row.Values["name"].(string)] = row.Values
	}
	assertFields := func(name string, want map[string]any) {
		t.Helper()
		for key, value := range want {
			if got := rows[name][key]; got != value {
				t.Errorf("%s %s = %v, want %v", name, key, got, value)
			}
		}
	}
	assertFields("Split payments", map[string]any{
		"nec_1": float64(253), "misc_1": float64(251), "unassigned": float64(100), "total_cents": float64(604),
		"files_1099_nec": false, "files_1099_misc": false,
	})
	assertFields("Unassigned only", map[string]any{"unassigned": float64(250000), "files_1099_nec": true, "files_1099_misc": false})
	assertFields("Royalty at threshold", map[string]any{"misc_2": float64(1000), "files_1099_misc": true})
	assertFields("Royalty below threshold", map[string]any{"misc_2": float64(999), "files_1099_misc": false})
	assertFields("NEC threshold by year", map[string]any{"nec_1": float64(60000), "files_1099_nec": false})
	assertFields("2026 NEC threshold", map[string]any{"nec_1": float64(200000), "files_1099_nec": true})

	filtered := read("year=2026")
	if len(filtered.Rows) != 3 || filtered.Totals["nec_1"] != float64(200000) || filtered.Totals["misc_2"] != float64(2000) ||
		filtered.Totals["unassigned"] != nil || filtered.Totals["has_unassigned"] != true {
		t.Fatalf("filtered 2026 totals: rows=%+v totals=%v", filtered.Rows, filtered.Totals)
	}
	allowed := read("year=2026&thresholds=ignore")
	if len(allowed.Rows) != len(table.Rows) || allowed.Totals["total_cents"] != float64(263626) ||
		table.Totals["total_cents"] != float64(513726) || allowed.Totals["unassigned"] != nil ||
		allowed.Totals["has_unassigned"] != true || table.Totals["has_unassigned"] != true {
		t.Fatalf("allowed totals=%v, all accounts totals=%v", allowed.Totals, table.Totals)
	}
	explicit := read("year=2026&all=1&thresholds=use")
	if len(explicit.Rows) != len(filtered.Rows) {
		t.Fatalf("explicit thresholds must override the legacy alias: %+v", explicit.Rows)
	}
	prior := read("year=2025")
	if len(prior.Rows) != 1 || prior.Rows[0].Values["files_1099_nec"] != true || prior.Totals["nec_1"] != float64(60000) {
		t.Fatalf("2025 NEC threshold: %+v", prior)
	}

	for _, option := range []string{"vendors", "accounts", "thresholds", "form"} {
		env.get(t, "/1099-summary?year=2026&"+option+"=invalid", http.StatusBadRequest)
	}
	necOnly := read("year=2026&form=nec")
	miscOnly := read("year=2026&form=misc&vendors=all")
	both := read("year=2026&form=all")
	columnKeys := func(table reporting.Table) []string {
		var keys []string
		for _, column := range table.Columns {
			keys = append(keys, column.Key)
		}
		return keys
	}
	for _, check := range []struct {
		table reporting.Table
		boxes []string
		files []string
	}{
		{necOnly, []string{"nec_1"}, []string{"files_1099_nec"}},
		{miscOnly, []string{"misc_1", "misc_2", "misc_3", "misc_6", "misc_10"}, []string{"files_1099_misc"}},
		{both, []string{"nec_1", "misc_1", "misc_2", "misc_3", "misc_6", "misc_10"}, []string{"files_1099_nec", "files_1099_misc"}},
	} {
		want := append([]string{"name", "tax_number"}, check.boxes...)
		want = append(append(want, "total_cents"), check.files...)
		if got := columnKeys(check.table); !slices.Equal(got, want) {
			t.Fatalf("columns = %v, want %v", got, want)
		}
	}
	if len(necOnly.Rows) != 1 || necOnly.Totals["total_cents"] != float64(200000) ||
		len(miscOnly.Rows) != 4 || miscOnly.Rows[0].Values["name"] != "Inactive paid" ||
		miscOnly.Rows[3].Values["name"] != "Untracked paid" || miscOnly.Totals["total_cents"] != float64(4323) || len(both.Rows) != 3 {
		t.Fatalf("unexpected forms: NEC=%+v MISC=%+v both=%+v", necOnly, miscOnly, both)
	}
	// All vendors includes inactive vendors: a vendor paid during the year
	// still needs a 1099 after it is made inactive.
	trackedMisc := read("year=2026&form=misc")
	if len(trackedMisc.Rows) != 2 || trackedMisc.Rows[1].Values["misc_1"] != float64(123) ||
		trackedMisc.Totals["total_cents"] != float64(2123) {
		t.Fatalf("below-threshold rent should remain visible: %+v", trackedMisc)
	}
	ignoredMisc := read("year=2026&form=misc&vendors=all&thresholds=ignore")
	if len(ignoredMisc.Rows) != 7 || ignoredMisc.Totals["total_cents"] != float64(5593) {
		t.Fatalf("unexpected all-vendor scope: %+v", ignoredMisc)
	}

	query := "year=2026&form=misc&vendors=all&accounts=allowed&thresholds=ignore"
	header := []string{"Vendor", "Tax ID", "MISC Box 1", "MISC Box 2", "MISC Box 3", "MISC Box 6", "MISC Box 10", "Total Paid", "Files 1099-MISC"}
	csvBody := env.get(t, "/1099-summary/export/csv?"+query, http.StatusOK)
	reader := csv.NewReader(bytes.NewReader(csvBody))
	reader.FieldsPerRecord = -1 // Summary metadata follows the rectangular table.
	csvRows, err := reader.ReadAll()
	if err != nil || len(csvRows) < 9 || !slices.Equal(csvRows[0], header) || csvRows[8][7] != "55.93" ||
		!strings.Contains(string(csvBody), "Untracked paid") || strings.Contains(string(csvBody), "Unassigned only") {
		t.Fatalf("unexpected CSV export: %s", csvBody)
	}
	xlsx := env.get(t, "/1099-summary/export/xlsx?"+query, http.StatusOK)
	workbook, err := excelize.OpenReader(bytes.NewReader(xlsx))
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	sheet, err := workbook.GetRows(workbook.GetSheetList()[0])
	if err != nil || len(sheet) < 9 || !slices.Equal(sheet[0], header) || sheet[7][3] != "11.00" || sheet[8][7] != "55.93" {
		t.Fatalf("unexpected XLSX export: %v, %v", sheet, err)
	}
	pdf := env.get(t, "/print/reports.form-1099?"+query, http.StatusOK)
	printed := form1099PDFText(t, pdf)
	if !strings.Contains(printed, "1099-MISC") || !strings.Contains(printed, "Untracked paid") ||
		strings.Contains(printed, "1099-NEC") || strings.Contains(printed, "UNASSIGNED") ||
		!strings.Contains(printed, "Payments without a 1099 box are excluded.") {
		t.Fatal("PDF did not honor the selected filters")
	}
}

func form1099PDFText(t *testing.T, pdf []byte) string {
	t.Helper()
	var content []byte
	for _, chunk := range bytes.Split(pdf, []byte("\nstream\n"))[1:] {
		stream, _, _ := bytes.Cut(chunk, []byte("\nendstream"))
		reader, err := zlib.NewReader(bytes.NewReader(stream))
		if err != nil {
			continue
		}
		data, err := io.ReadAll(reader)
		reader.Close()
		if err != nil {
			t.Fatal(err)
		}
		content = append(content, data...)
	}
	return string(bytes.ReplaceAll(content, []byte{0}, nil))
}

func TestStaffForm1099SavedFilters(t *testing.T) {
	env := newReportTest(t)
	const base = "/companies/report-fixture/reports"
	const key = "reports.form-1099"
	for _, tc := range []struct {
		name     string
		settings map[string][]string
		form     string
	}{
		{"Legacy", map[string][]string{"all": {"1"}}, "all"},
		{"New", map[string][]string{"thresholds": {"ignore"}, "form": {"nec"}, "vendors": {"all"}, "accounts": {"all"}}, "nec"},
	} {
		check := func(result reporting.Result) {
			t.Helper()
			p := result.Parameters
			if p.Thresholds != "ignore" || p.Form != tc.form ||
				tc.name == "New" && (p.Vendors != "all" || p.Accounts != "all") {
				t.Fatalf("incorrect filters in %s report: %+v", tc.name, p)
			}
		}
		var saved struct{ ID string }
		env.request(t, http.MethodPost, base+"/memorized", map[string]any{
			"name": tc.name, "report_key": key, "settings": tc.settings,
		}, http.StatusCreated, &saved)
		var run reporting.Result
		env.request(t, http.MethodGet, base+"/memorized/"+saved.ID+"/run", nil, http.StatusOK, &run)
		check(run)

		env.request(t, http.MethodPost, base+"/management", map[string]any{
			"name": tc.name, "settings": map[string]any{
				"period_preset": "last_month", "items": []map[string]any{{"report_key": key, "query": tc.settings}},
			},
		}, http.StatusCreated, &saved)
		var bundle struct{ Items []reporting.Result }
		env.request(t, http.MethodGet, base+"/management/"+saved.ID+"/run", nil, http.StatusOK, &bundle)
		if len(bundle.Items) != 1 {
			t.Fatalf("expected one report in %s package: %+v", tc.name, bundle)
		}
		check(bundle.Items[0])
	}
}

// TestStaffForm1099HomeCentsReimbursementsAndInventory proves a foreign cheque
// reports its posted home cents, an employee reimbursement paid to a
// dual-role vendor is excluded, and a tracked inventory bill line follows its
// inventory asset account rather than the line's expense account.
func TestStaffForm1099HomeCentsReimbursementsAndInventory(t *testing.T) {
	env := newReportTest(t)
	ids := make(map[string]int)
	save := func(collection string, fields map[string]any) *core.Record {
		t.Helper()
		ids[collection]++
		fields["company"], fields["public_id"] = env.company.Id, ids[collection]
		return saveJournalRouteRecord(t, env.app, collection, fields)
	}
	account := func(code, subtype, kind, box, currency string) string {
		return save("accounts", map[string]any{
			"code": code, "name": code, "type": kind, "subtype": subtype, "normal_balance": "debit",
			"is_active": true, "form1099_box": box, "currency_code": currency,
		}).Id
	}
	bank := account("1000", "bank", "asset", "", "")
	eurBank := account("1010", "bank", "asset", "", "EUR")
	inventory := account("1300", "inventory", "asset", "", "")
	nec := account("6000", "expense", "expense", ledger.Form1099NEC1, "")
	payee := save("contacts", map[string]any{
		"display_name": "Dual role", "is_vendor": true, "is_employee": true, "track_1099": true, "tax_number": "12-3456789",
	}).Id

	// Foreign cheque: 1,000.00 EUR posted as 1,500.00 home out of the bank.
	entry := save("journal_entries", map[string]any{"entry_no": "JE-1", "entry_date": "2026-03-01", "is_posted": true, "memo": "Cheque", "revision": 1})
	check := save("cheques", map[string]any{
		"payee_contact": payee, "bank_account": eurBank, "cheque_no": "1001", "journal_entry": entry.Id,
		"cheque_date": "2026-03-01", "status": "posted", "amount_cents": 100000,
	})
	save("cheque_lines", map[string]any{"cheque": check.Id, "line_order": 1, "account": nec, "amount_cents": 100000})
	save("journal_lines", map[string]any{"journal_entry": entry.Id, "account": nec, "entry_date": "2026-03-01", "debit_cents": 150000, "is_posted": true, "line_order": 1})
	save("journal_lines", map[string]any{"journal_entry": entry.Id, "account": eurBank, "entry_date": "2026-03-01", "credit_cents": 150000, "is_posted": true, "line_order": 2})

	// Employee reimbursement paid to the same contact.
	reimbursement := save("bills", map[string]any{
		"contact": payee, "bill_type": "employee_reimbursement", "bill_no": "R1", "bill_date": "2026-02-01",
		"due_date": "2026-02-01", "status": "paid", "total_cents": 70000,
	})
	save("bill_lines", map[string]any{"bill": reimbursement.Id, "account": nec, "line_order": 1, "quantity": "1",
		"unit_price_cents": 70000, "line_subtotal_cents": 70000, "line_total_cents": 70000})
	reimbursed := save("bill_payments", map[string]any{
		"contact": payee, "payment_type": "employee_reimbursement", "payment_no": "RP1", "payment_date": "2026-02-02",
		"paid_from_account": bank, "status": "posted", "amount_cents": 70000,
	})
	save("bill_payment_applications", map[string]any{"bill_payment": reimbursed.Id, "bill": reimbursement.Id, "amount_cents": 70000})

	// Tracked inventory bought on a vendor bill whose line names the NEC account.
	item := save("items", map[string]any{"name": "Widget", "type": "inventory", "track_inventory": true,
		"inventory_asset_account": inventory, "expense_account": nec})
	stock := save("bills", map[string]any{
		"contact": payee, "bill_type": "vendor", "bill_no": "B1", "bill_date": "2026-04-01",
		"due_date": "2026-04-01", "status": "paid", "total_cents": 90000,
	})
	save("bill_lines", map[string]any{"bill": stock.Id, "account": nec, "item": item.Id, "line_order": 1, "quantity": "1",
		"unit_price_cents": 90000, "line_subtotal_cents": 90000, "line_total_cents": 90000})
	paid := save("bill_payments", map[string]any{
		"contact": payee, "payment_type": "vendor", "payment_no": "P1", "payment_date": "2026-04-02",
		"paid_from_account": bank, "status": "posted", "amount_cents": 90000,
	})
	save("bill_payment_applications", map[string]any{"bill_payment": paid.Id, "bill": stock.Id, "amount_cents": 90000})

	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	rows, err := reporting.Form1099Calculator(context.Background(), env.app, env.company.Id, start, end)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("1099 rows = %+v", rows)
	}
	if got := rows[0].Boxes[ledger.Form1099NEC1]; got != 150000 {
		t.Fatalf("NEC box = %d, want 150000 (home cheque only): %+v", got, rows[0])
	}
}
