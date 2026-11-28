package ledger

import (
	"errors"
	"fmt"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// ErrInventoryTrackedSale is returned when an invoice or credit memo line
// names an item that tracks inventory. Laravel posts cost of goods sold from
// the item's cost layers at the same time as the sale. The inventory service
// can move stock for adjustments, but it does not return a sale-issue cost,
// so the line is refused instead of posting a zero cost.
var ErrInventoryTrackedSale = errors.New("inventory-tracked items cannot be sold until cost layers supply a cost of goods sold")

type salesLineExtra struct {
	itemRecordID    string
	taxRecordID     string
	secondaryRecord string
	primary         Cents
	secondary       Cents
}

func trackedSaleError(publicID int64, name string) error {
	label := strings.TrimSpace(name)
	if label == "" {
		label = "item"
	}
	return fmt.Errorf("%w: %w: item %d (%s) is inventory-tracked and cannot be sold until cost layers supply a cost of goods sold", ErrInvalidDocument, ErrInventoryTrackedSale, publicID, label)
}

// prepareSalesDocumentLines applies catalog defaults and calculates primary
// and secondary tax on the same pre-tax subtotal. Secondary tax is not
// compounded onto the primary tax. A priced line keeps its price and its tax
// codes; a blank price adopts the item's price and usable sales tax codes.
// The returned inputs carry the combined tax in LineTaxCents so the existing
// validators see the total the poster will store.
func prepareSalesDocumentLines(txApp core.App, companyID string, inputs []DocumentLineInput, creditMemo bool) ([]DocumentLineInput, []salesLineExtra, error) {
	prepared := make([]DocumentLineInput, len(inputs))
	copy(prepared, inputs)
	extras := make([]salesLineExtra, len(inputs))
	for i := range prepared {
		ln := &prepared[i]
		extra := &extras[i]
		hadPrice := ln.UnitPriceCents != 0
		hadTax := ln.TaxCodeID != 0 || ln.SecondaryTaxCodeID != 0
		if ln.ItemID != 0 {
			item, err := findCompanyItem(txApp, companyID, ln.ItemID)
			if err != nil {
				return nil, nil, err
			}
			if item == nil {
				return nil, nil, fmt.Errorf("%w: item_id %d was not found", ErrInvalidDocument, ln.ItemID)
			}
			if err := validateSalesInventorySupport(txApp, item); err != nil {
				return nil, nil, err
			}
			extra.itemRecordID = item.Id
			if ln.AccountID == 0 {
				accountID := lookupRecordPublicID(txApp, CollectionAccounts, item.GetString("income_account"))
				if accountID == 0 {
					return nil, nil, fmt.Errorf("%w: item %d has no income account", ErrInvalidDocument, ln.ItemID)
				}
				ln.AccountID = accountID
			}
			if strings.TrimSpace(ln.Description) == "" {
				desc := strings.TrimSpace(item.GetString("description"))
				if desc == "" {
					desc = strings.TrimSpace(item.GetString("name"))
				}
				ln.Description = desc
			}
			if !hadPrice && !hadTax {
				price := int64(item.GetFloat("default_price_cents"))
				if price != 0 {
					ln.UnitPriceCents = Cents(price)
				}
				primary, secondary := usableSalesDefaultIDs(txApp, companyID, item.GetString("default_tax_code"), item.GetString("default_secondary_tax_code"))
				ln.TaxCodeID = primary
				ln.SecondaryTaxCodeID = secondary
			}
		}
		if ln.TaxCodeID != 0 && ln.TaxCodeID == ln.SecondaryTaxCodeID {
			return nil, nil, fmt.Errorf("%w: a line cannot use the same tax code twice", ErrInvalidDocument)
		}
		var primaryCode, secondaryCode *core.Record
		if ln.TaxCodeID != 0 {
			code, err := requireSalesTaxCode(txApp, companyID, ln.TaxCodeID)
			if err != nil {
				return nil, nil, err
			}
			primaryCode = code
			extra.taxRecordID = code.Id
		}
		if ln.SecondaryTaxCodeID != 0 {
			code, err := requireSalesTaxCode(txApp, companyID, ln.SecondaryTaxCodeID)
			if err != nil {
				return nil, nil, err
			}
			secondaryCode = code
			extra.secondaryRecord = code.Id
		}
		if primaryCode == nil && secondaryCode == nil {
			extra.primary = ln.LineTaxCents
			continue
		}
		sub, err := salesLineSubtotal(*ln, creditMemo)
		if err != nil {
			// The line validator reports the quantity or range error.
			extra.primary = ln.LineTaxCents
			extra.taxRecordID = ""
			extra.secondaryRecord = ""
			continue
		}
		primary, err := taxForCode(sub, primaryCode)
		if err != nil {
			return nil, nil, fmt.Errorf("%w: line %d tax: %v", ErrInvalidDocument, i+1, err)
		}
		secondary, err := taxForCode(sub, secondaryCode)
		if err != nil {
			return nil, nil, fmt.Errorf("%w: line %d secondary tax: %v", ErrInvalidDocument, i+1, err)
		}
		combined, err := primary.Add(secondary)
		if err != nil {
			return nil, nil, fmt.Errorf("%w: line %d tax overflow", ErrInvalidDocument, i+1)
		}
		ln.LineTaxCents = combined
		extra.primary = primary
		extra.secondary = secondary
	}
	return prepared, extras, nil
}

func applySalesLineExtras(vlines []validatedDocLine, extras []salesLineExtra) {
	for i := range vlines {
		if i >= len(extras) {
			return
		}
		extra := extras[i]
		vlines[i].lineTax = extra.primary
		vlines[i].secondaryTax = extra.secondary
		vlines[i].itemRecordID = extra.itemRecordID
		vlines[i].taxCodeRecordID = extra.taxRecordID
		vlines[i].secondaryTaxRecord = extra.secondaryRecord
	}
}

func salesLineSubtotal(ln DocumentLineInput, creditMemo bool) (Cents, error) {
	if creditMemo {
		canonical, code := CreditMemoQuantity(ln.Quantity, false)
		if code != "" {
			return 0, fmt.Errorf("%w: invalid quantity", ErrInvalidDocument)
		}
		micros, err := creditMemoQuantityMicros(canonical)
		if err != nil {
			return 0, err
		}
		cents, err := creditMemoLineSubtotal(micros, int64(ln.UnitPriceCents))
		if err != nil {
			return 0, err
		}
		return Cents(cents), nil
	}
	qty := strings.TrimSpace(ln.Quantity)
	if qty == "" {
		qty = "1.0000"
	}
	return ln.UnitPriceCents.MultiplyDecimal(qty, RoundHalfAwayFromZero)
}

func requireSalesTaxCode(txApp core.App, companyID string, publicID int64) (*core.Record, error) {
	code, err := resolveTaxCodeRecord(txApp, companyID, publicID)
	if err != nil || code == nil {
		return nil, fmt.Errorf("%w: tax_code_id %d was not found", ErrInvalidDocument, publicID)
	}
	if !salesTaxUsable(code) {
		return nil, fmt.Errorf("%w: tax code %d cannot be used on a sale", ErrInvalidDocument, publicID)
	}
	return code, nil
}

func salesTaxUsable(code *core.Record) bool {
	if code == nil || !code.GetBool("is_active") {
		return false
	}
	switch strings.TrimSpace(code.GetString("applies_to")) {
	case "", "both", "sale_only":
		return true
	default:
		return false
	}
}

func usableSalesDefaultIDs(txApp core.App, companyID, primaryRecordID, secondaryRecordID string) (int64, int64) {
	kept := make([]int64, 0, 2)
	for _, recordID := range []string{primaryRecordID, secondaryRecordID} {
		recordID = strings.TrimSpace(recordID)
		if recordID == "" {
			continue
		}
		code, err := txApp.FindRecordById(CollectionTaxCodes, recordID)
		if err != nil || code == nil || code.GetString("company") != companyID || !salesTaxUsable(code) {
			continue
		}
		kept = append(kept, int64(code.GetFloat("public_id")))
	}
	var primary, secondary int64
	if len(kept) > 0 {
		primary = kept[0]
	}
	if len(kept) > 1 {
		secondary = kept[1]
	}
	return primary, secondary
}

func refuseTrackedSaleLines(txApp core.App, companyID string, lines []*core.Record) error {
	for _, line := range lines {
		itemID := strings.TrimSpace(line.GetString("item"))
		if itemID == "" {
			continue
		}
		item, err := txApp.FindRecordById(CollectionItems, itemID)
		if err != nil || item == nil || item.GetString("company") != companyID {
			continue
		}
		if err := validateSalesInventorySupport(txApp, item); err != nil {
			return err
		}
	}
	return nil
}

func refuseTrackedSaleRecords(txApp core.App, companyID string, itemRecordIDs []string) error {
	for _, itemID := range itemRecordIDs {
		itemID = strings.TrimSpace(itemID)
		if itemID == "" {
			continue
		}
		item, err := txApp.FindRecordById(CollectionItems, itemID)
		if err != nil || item == nil || item.GetString("company") != companyID {
			continue
		}
		if err := validateSalesInventorySupport(txApp, item); err != nil {
			return err
		}
	}
	return nil
}

// salesTaxLegs posts each line's primary and secondary tax to that code's
// agency payable account. Tax with no code stays on the system tax payable
// account. A non-zero coded tax with no agency payable is refused so the
// entry cannot drop the tax and still balance.
func salesTaxLegs(txApp core.App, book *accountBook, lines []*core.Record, creditMemo bool) ([]subledgerJournalLine, error) {
	type group struct {
		account *core.Record
		cents   int64
	}
	var groups []group
	index := map[string]int{}
	var uncoded int64
	add := func(codeID string, cents int64) error {
		codeID = strings.TrimSpace(codeID)
		if codeID == "" {
			uncoded += cents
			return nil
		}
		if cents == 0 {
			return nil
		}
		code, err := txApp.FindRecordById(CollectionTaxCodes, codeID)
		if err != nil || code == nil {
			return fmt.Errorf("%w: tax code for posting was not found", ErrInvalidDocument)
		}
		agencyID := strings.TrimSpace(code.GetString("tax_agency"))
		if agencyID == "" {
			return fmt.Errorf("%w: tax code %s has no agency payable account", ErrInvalidDocument, code.GetString("code"))
		}
		agency, err := txApp.FindRecordById(CollectionTaxAgencies, agencyID)
		if err != nil || agency == nil || agency.GetString("company") != code.GetString("company") {
			return fmt.Errorf("%w: tax code %s has no agency payable account", ErrInvalidDocument, code.GetString("code"))
		}
		payableID := strings.TrimSpace(agency.GetString("liability_account"))
		acc := book.byID[payableID]
		if acc == nil {
			return fmt.Errorf("%w: tax code %s has no agency payable account", ErrInvalidDocument, code.GetString("code"))
		}
		at, ok := index[acc.Id]
		if !ok {
			at = len(groups)
			index[acc.Id] = at
			groups = append(groups, group{account: acc})
		}
		groups[at].cents += cents
		return nil
	}
	for _, line := range lines {
		primary := int64(line.GetFloat("line_tax_cents"))
		secondary := int64(line.GetFloat("secondary_tax_cents"))
		if err := add(line.GetString("tax_code"), primary); err != nil {
			return nil, err
		}
		if strings.TrimSpace(line.GetString("secondary_tax_code")) == "" {
			if secondary != 0 {
				uncoded += secondary
			}
			continue
		}
		if err := add(line.GetString("secondary_tax_code"), secondary); err != nil {
			return nil, err
		}
	}
	legs := make([]subledgerJournalLine, 0, len(groups)+1)
	for _, row := range groups {
		if row.cents == 0 {
			continue
		}
		legs = append(legs, signedSalesTaxLeg(row.account, row.cents, creditMemo, true))
	}
	if uncoded != 0 {
		taxAcc := book.systemBySubtype("tax_payable")
		if taxAcc == nil {
			return nil, fmt.Errorf("%w: missing system tax_payable account", ErrInvalidDocument)
		}
		legs = append(legs, signedSalesTaxLeg(taxAcc, uncoded, creditMemo, false))
	}
	return legs, nil
}

func signedSalesTaxLeg(account *core.Record, cents int64, creditMemo, agency bool) subledgerJournalLine {
	memo := "Invoice tax"
	if agency {
		memo = "Sales tax"
	}
	if creditMemo {
		memo = "Credit memo tax"
		if agency {
			memo = "Sales tax reversal"
		}
	}
	leg := subledgerJournalLine{account: account, memo: memo, tax: true}
	mag := cents
	if mag < 0 {
		mag = -mag
	}
	// An invoice credits tax payable. A credit memo debits it. A negative
	// line tax (a negative-quantity credit, or a negative invoice line) flips
	// that side, matching InvoicePoster and CreditMemoPoster.
	creditSide := !creditMemo
	if cents < 0 {
		creditSide = !creditSide
	}
	if creditSide {
		leg.credit = mag
	} else {
		leg.debit = mag
	}
	return leg
}
