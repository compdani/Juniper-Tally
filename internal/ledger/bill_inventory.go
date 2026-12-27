package ledger

import (
	"fmt"
	"math/big"
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

type billReceipt struct {
	item             *core.Record
	qty, unit, value int64
	line             string
	unchanged        bool // the same purchase was on the bill before this edit
}

// billStockLines lists the tracked-item lines of a bill, matching Laravel
// BillPoster::writeStockReceipts: the value received is line subtotal +
// non-recoverable tax, in home cents at the bill's locked rate.
func billStockLines(txApp core.App, company *core.Record, book *accountBook, lineRecs []*core.Record, plan billPostingPlan) ([]billReceipt, error) {
	var out []billReceipt
	for _, lr := range lineRecs {
		itemID := lr.GetString("item")
		if itemID == "" {
			continue
		}
		item, err := txApp.FindRecordById(CollectionItems, itemID)
		if err != nil || item.GetString("company") != company.Id {
			return nil, fmt.Errorf("%w: bill item is unavailable", ErrInvalidDocument)
		}
		if !item.GetBool("track_inventory") {
			continue
		}
		qty, err := parseQtyMicros(lr.GetString("quantity"))
		if err != nil || qty <= 0 {
			continue
		}
		value := lr.GetInt64("line_subtotal_cents")
		grossUp, _, err := billLineTaxLegs(txApp, book, company, lr)
		if err != nil {
			return nil, err
		}
		value += int64(grossUp)
		if plan.isForeign {
			converted, err := Cents(value).MultiplyDecimal(plan.fxRate, RoundHalfAwayFromZero)
			if err != nil {
				return nil, fmt.Errorf("%w: bill stock cost conversion: %v", ErrAmountRange, err)
			}
			value = int64(converted)
		}
		unit, err := roundDivHalfAway(new(big.Int).Mul(big.NewInt(value), big.NewInt(inventoryQtyScale)), qty)
		if err != nil {
			return nil, err
		}
		out = append(out, billReceipt{item: item, qty: qty, unit: unit, value: value, line: lr.Id})
	}
	return out, nil
}

// syncBillStockInTx makes the bill's stock match its lines. A line whose item,
// quantity and cost didn't change keeps the layer it already has, so a memo
// edit works after some of it is sold. previous is the lines before the edit.
func syncBillStockInTx(
	txApp core.App,
	company *core.Record,
	book *accountBook,
	bill *core.Record,
	lineRecs, previous []*core.Record,
	plan billPostingPlan,
	journalID string,
) error {
	method, err := companyCostingMethod(company)
	if err != nil {
		return err
	}
	receipts, err := billStockLines(txApp, company, book, lineRecs, plan)
	if err != nil {
		return err
	}
	live, err := liveStockMovements(txApp, company.Id, BillSourceKind, bill.Id)
	if err != nil {
		return err
	}
	if len(live) > 0 {
		before, err := billStockLines(txApp, company, book, previous, plan)
		if err != nil {
			return err
		}
		for i := range receipts {
			for _, old := range before {
				if old.item.Id == receipts[i].item.Id && old.qty == receipts[i].qty && old.value == receipts[i].value {
					receipts[i].unchanged = true
				}
			}
		}
	}
	date, notes := bill.GetString("bill_date"), "Bill "+bill.GetString("bill_no")
	var gone []*core.Record
	redated := map[string]*core.Record{}
	for _, movement := range live {
		index := -1
		for i, receipt := range receipts {
			same, err := receipt.matches(movement)
			if err != nil {
				return err
			}
			if same {
				index = i
				break
			}
		}
		if index >= 0 {
			ok, err := stockCanMoveTo(txApp, movement, date)
			if err != nil {
				return err
			}
			if !ok {
				index = -1
			}
		}
		if index < 0 {
			gone = append(gone, movement)
			continue
		}
		moved, err := keepStockMovement(txApp, movement, date, receipts[index].line, notes)
		if err != nil {
			return err
		}
		if moved {
			redated[receipts[index].item.Id] = receipts[index].item
		}
		receipts = slices.Delete(receipts, index, index+1)
	}
	if err := reverseStockMovements(txApp, company.Id, method, BillSourceKind, bill.Id, "", "", gone); err != nil {
		return err
	}
	for _, item := range redated {
		if err := recomputeItemStock(txApp, company.Id, item, method); err != nil {
			return err
		}
	}
	for _, receipt := range receipts {
		item, err := txApp.FindRecordById(CollectionItems, receipt.item.Id)
		if err != nil {
			return err
		}
		if err := applyInboundStockValue(
			txApp, company.Id, item, method, date, BillSourceKind, bill.Id, receipt.qty, receipt.unit, receipt.value,
			stockMovementDetails{line: receipt.line, journal: journalID, notes: notes},
		); err != nil {
			return err
		}
	}
	return nil
}

func (r billReceipt) matches(movement *core.Record) (bool, error) {
	if movement.GetString("item") != r.item.Id || movement.GetString("movement_type") != movementIn {
		return false, nil
	}
	qty, err := parseQtyMicros(movement.GetString("qty_change"))
	if err != nil || qty != r.qty {
		return false, err
	}
	value := movement.GetInt64("value_cents")
	if value == r.value || !r.unchanged {
		return value == r.value, nil
	}
	// Bills posted before the line total was kept hold quantity x unit cost.
	rounded, err := qtyValueCents(r.qty, r.unit)
	return value == rounded, err
}

// reverseBillStockInTx reverses every live stock movement the bill created.
// It uses the same source marker the receipt wrote.
func reverseBillStockInTx(txApp core.App, company *core.Record, bill *core.Record) error {
	method, err := companyCostingMethod(company)
	if err != nil {
		return err
	}
	return reverseStockForSource(txApp, company.Id, method, BillSourceKind, bill.Id, "", "")
}
