package migrations

import (
	"database/sql"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// Phase 4 v1 banking columns the Laravel deposit and cheque resources expose
// and the phase-5 subledger collections did not store: receipt-source deposit
// lines, cheque payee snapshots, cheque source links, and split cheque tax.
func init() {
	m.Register(func(txApp core.App) error {
		deposits, err := txApp.FindCollectionByNameOrId("deposits")
		if err != nil {
			return fmt.Errorf("find deposits collection: %w", err)
		}
		amount, ok := deposits.Fields.GetByName("amount_cents").(*core.NumberField)
		if !ok || amount == nil {
			return fmt.Errorf("deposits.amount_cents is not a number field")
		}
		amount.Min = numberLimit(-maxSafeNumber)
		if err := txApp.Save(deposits); err != nil {
			return fmt.Errorf("allow negative deposit totals: %w", err)
		}

		depositLines, err := txApp.FindCollectionByNameOrId("deposit_lines")
		if err != nil {
			return fmt.Errorf("find deposit_lines collection: %w", err)
		}
		receipts, err := txApp.FindCollectionByNameOrId("customer_receipts")
		if err != nil {
			return fmt.Errorf("find customer_receipts collection: %w", err)
		}
		if rel, ok := depositLines.Fields.GetByName("account").(*core.RelationField); ok && rel != nil {
			rel.Required = false
		}
		if depositLines.Fields.GetByName("customer_receipt") == nil {
			depositLines.Fields.Add(singleRelation("customer_receipt", receipts.Id, false))
		}
		if !collectionIndexContains(depositLines, "idx_deposit_lines_company_customer_receipt") {
			depositLines.AddIndex("idx_deposit_lines_company_customer_receipt", false, "`company`, `customer_receipt`", "`customer_receipt` != ''")
		}
		if err := txApp.Save(depositLines); err != nil {
			return fmt.Errorf("add deposit line v1 receipt link: %w", err)
		}

		cheques, err := txApp.FindCollectionByNameOrId("cheques")
		if err != nil {
			return fmt.Errorf("find cheques collection: %w", err)
		}
		creditMemos, err := txApp.FindCollectionByNameOrId("credit_memos")
		if err != nil {
			return fmt.Errorf("find credit_memos collection: %w", err)
		}
		invoices, err := txApp.FindCollectionByNameOrId("invoices")
		if err != nil {
			return fmt.Errorf("find invoices collection: %w", err)
		}
		for _, name := range []string{"payee_line1", "payee_line2", "payee_city", "payee_region", "payee_postal_code"} {
			if cheques.Fields.GetByName(name) == nil {
				cheques.Fields.Add(&core.TextField{Name: name, Max: 255})
			}
		}
		if cheques.Fields.GetByName("payee_country") == nil {
			cheques.Fields.Add(&core.TextField{Name: "payee_country", Max: 2})
		}
		if cheques.Fields.GetByName("credit_memo") == nil {
			cheques.Fields.Add(singleRelation("credit_memo", creditMemos.Id, false))
		}
		if cheques.Fields.GetByName("refunded_receipt") == nil {
			cheques.Fields.Add(singleRelation("refunded_receipt", receipts.Id, false))
		}
		if cheques.Fields.GetByName("from_invoice") == nil {
			cheques.Fields.Add(singleRelation("from_invoice", invoices.Id, false))
		}
		if err := txApp.Save(cheques); err != nil {
			return fmt.Errorf("add cheque v1 payee and source fields: %w", err)
		}

		chequeLines, err := txApp.FindCollectionByNameOrId("cheque_lines")
		if err != nil {
			return fmt.Errorf("find cheque_lines collection: %w", err)
		}
		taxCodes, err := txApp.FindCollectionByNameOrId("tax_codes")
		if err != nil {
			return fmt.Errorf("find tax_codes collection: %w", err)
		}
		if chequeLines.Fields.GetByName("tax_code") == nil {
			chequeLines.Fields.Add(singleRelation("tax_code", taxCodes.Id, false))
		}
		if chequeLines.Fields.GetByName("secondary_tax_code") == nil {
			chequeLines.Fields.Add(singleRelation("secondary_tax_code", taxCodes.Id, false))
		}
		if chequeLines.Fields.GetByName("secondary_tax_cents") == nil {
			chequeLines.Fields.Add(centsField("secondary_tax_cents", true))
		}
		if !collectionIndexContains(chequeLines, "idx_cheque_lines_company_tax_code") {
			chequeLines.AddIndex("idx_cheque_lines_company_tax_code", false, "`company`, `tax_code`", "`tax_code` != ''")
		}
		if err := txApp.Save(chequeLines); err != nil {
			return fmt.Errorf("add cheque line v1 tax fields: %w", err)
		}
		return nil
	}, func(txApp core.App) error {
		var negative int
		if err := txApp.DB().NewQuery(`SELECT COUNT(*) FROM deposits WHERE amount_cents < 0`).Row(&negative); err != nil {
			return fmt.Errorf("count negative deposits: %w", err)
		}
		if negative > 0 {
			return fmt.Errorf("cannot drop signed deposit totals while %d negative deposit(s) exist", negative)
		}
		deposits, err := txApp.FindCollectionByNameOrId("deposits")
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("find deposits collection: %w", err)
		}
		if amount, ok := deposits.Fields.GetByName("amount_cents").(*core.NumberField); ok && amount != nil {
			amount.Min = numberLimit(0)
			if err := txApp.Save(deposits); err != nil {
				return fmt.Errorf("restore unsigned deposit totals: %w", err)
			}
		}

		depositLines, err := txApp.FindCollectionByNameOrId("deposit_lines")
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("find deposit_lines collection: %w", err)
		}
		if err == nil {
			var linked int
			if err := txApp.DB().NewQuery(`SELECT COUNT(*) FROM deposit_lines WHERE customer_receipt != ''`).Row(&linked); err != nil {
				return fmt.Errorf("count receipt deposit lines: %w", err)
			}
			if linked > 0 {
				return fmt.Errorf("cannot drop customer_receipt while %d deposit line(s) reference a receipt", linked)
			}
			depositLines.RemoveIndex("idx_deposit_lines_company_customer_receipt")
			depositLines.Fields.RemoveByName("customer_receipt")
			if rel, ok := depositLines.Fields.GetByName("account").(*core.RelationField); ok && rel != nil {
				rel.Required = true
			}
			if err := txApp.Save(depositLines); err != nil {
				return fmt.Errorf("drop deposit line v1 receipt link: %w", err)
			}
		}

		cheques, err := txApp.FindCollectionByNameOrId("cheques")
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("find cheques collection: %w", err)
		}
		if err == nil {
			var sourced int
			if err := txApp.DB().NewQuery(`
				SELECT COUNT(*) FROM cheques
				WHERE credit_memo != '' OR refunded_receipt != '' OR from_invoice != ''
			`).Row(&sourced); err != nil {
				return fmt.Errorf("count sourced cheques: %w", err)
			}
			if sourced > 0 {
				return fmt.Errorf("cannot drop cheque source links while %d cheque(s) still reference one", sourced)
			}
			for _, name := range []string{"payee_line1", "payee_line2", "payee_city", "payee_region", "payee_postal_code", "payee_country", "credit_memo", "refunded_receipt", "from_invoice"} {
				cheques.Fields.RemoveByName(name)
			}
			if err := txApp.Save(cheques); err != nil {
				return fmt.Errorf("drop cheque v1 payee and source fields: %w", err)
			}
		}

		chequeLines, err := txApp.FindCollectionByNameOrId("cheque_lines")
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("find cheque_lines collection: %w", err)
		}
		if err == nil {
			chequeLines.RemoveIndex("idx_cheque_lines_company_tax_code")
			for _, name := range []string{"tax_code", "secondary_tax_code", "secondary_tax_cents"} {
				chequeLines.Fields.RemoveByName(name)
			}
			if err := txApp.Save(chequeLines); err != nil {
				return fmt.Errorf("drop cheque line v1 tax fields: %w", err)
			}
		}
		return nil
	})
}
