package ledger

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

const (
	IssuePaymentCacheMismatch IssueCode = "payment_cache_mismatch"
	IssuePaymentOverApplied   IssueCode = "payment_over_applied"
)

// paymentCacheMismatch is one document whose cached paid amount disagrees with
// the live posted applications. Expected is capped at the document total, as
// Laravel's recompute helpers do.
type paymentCacheMismatch struct {
	Collection string
	ID         string
	PublicID   int64
	Number     string
	Status     string
	Total      int64
	Cached     int64
	Live       int64
}

func paymentCacheIssues(ctx context.Context, tx core.App, company string) ([]IntegrityIssue, error) {
	var issues []IntegrityIssue
	for _, domain := range []struct {
		collection, number, date, sourceTable, sourceField, linkTable, linkField string
	}{
		{"invoices", "invoice_no", "invoice_date", "customer_receipts", "customer_receipt", CollectionReceiptApplications, "invoice"},
		{"bills", "bill_no", "bill_date", "bill_payments", "bill_payment", CollectionBillPaymentApplications, "bill"},
	} {
		query := fmt.Sprintf(`
			SELECT d.id, d.public_id, d.%[2]s, d.status, d.total_cents, d.amount_paid_cents,
			       COALESCE((
			         SELECT SUM(CAST(a.amount_cents AS INTEGER))
			         FROM %[6]s a
			         JOIN %[4]s src ON src.id = a.%[5]s AND src.company = a.company
			         WHERE a.company = d.company AND a.%[7]s = d.id
			           AND src.status = 'posted' AND COALESCE(src.deleted_at, '') = ''
			       ), 0) AS live
			FROM %[1]s d
			WHERE d.company = {:company} AND COALESCE(d.deleted_at, '') = ''
			  AND d.status IN ('posted', 'partial', 'paid')
			ORDER BY d.public_id`, domain.collection, domain.number, domain.date, domain.sourceTable,
			domain.sourceField, domain.linkTable, domain.linkField)
		err := queryRows(ctx, tx, query, dbx.Params{"company": company}, func(rows *sql.Rows) error {
			var row paymentCacheMismatch
			if err := rows.Scan(&row.ID, &row.PublicID, &row.Number, &row.Status, &row.Total, &row.Cached, &row.Live); err != nil {
				return err
			}
			expected := int64(0)
			if row.Live > 0 {
				expected = row.Live
			}
			if expected > row.Total {
				expected = row.Total
			}
			record := RecordRef{Collection: domain.collection, ID: row.ID, PublicID: row.PublicID}
			if row.Live > row.Total {
				issues = append(issues, IntegrityIssue{
					Code: IssuePaymentOverApplied, Records: []RecordRef{record},
					Message: fmt.Sprintf("%s %s has %d applied against a total of %d — an over-application that only editing the payment can resolve",
						strings.TrimSuffix(domain.collection, "s"), row.Number, row.Live, row.Total),
					ActualCents: int64Ptr(row.Live), ExpectedCents: int64Ptr(row.Total),
				})
			}
			if row.Cached != expected {
				issues = append(issues, IntegrityIssue{
					Code: IssuePaymentCacheMismatch, Records: []RecordRef{record},
					Message: fmt.Sprintf("%s %s paid cache is %d but its live applications sum to %d (capped at the %d total: %d)",
						strings.TrimSuffix(domain.collection, "s"), row.Number, row.Cached, row.Live, row.Total, expected),
					ActualCents: int64Ptr(row.Cached), ExpectedCents: int64Ptr(expected),
				})
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return issues, nil
}

// RepairPaidCache stores the live paid amount and the status that follows from
// it, by the same rule postings use.
func RepairPaidCache(tx core.App, document *core.Record, paid int64) error {
	document.Set("amount_paid_cents", paid)
	updateSettlementStatus(document)
	return tx.Save(document)
}
