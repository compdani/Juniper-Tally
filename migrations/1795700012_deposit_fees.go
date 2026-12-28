package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		// Old QuickBooks reconstructions copied only credits into deposit lines.
		// Repair only unambiguous matches whose signed sum reproduces the stored
		// bank total. Leave posted journals and balances untouched.
		_, err := app.DB().NewQuery(`
 WITH candidates AS MATERIALIZED (
 SELECT l.id, l.deposit, -j.debit_cents AS fee
 FROM deposit_lines l
 JOIN deposits d ON d.id=l.deposit AND d.company=l.company
 JOIN journal_entries e ON e.id=d.journal_entry AND e.company=d.company
 JOIN journal_lines j ON j.journal_entry=e.id AND j.company=d.company AND j.account=l.account
 WHERE l.amount_cents=0 AND l.account<>'' AND l.account<>d.bank_account
 AND d.status='posted' AND d.deleted_at='' AND e.source_kind='deposit'
 AND e.source_public_id=d.public_id AND e.is_posted=1
 AND j.debit_cents>0 AND j.credit_cents=0 AND j.currency_code=''
 AND (SELECT COUNT(*) FROM deposit_lines x WHERE x.deposit=d.id AND x.account=l.account AND x.amount_cents=0)=1
 GROUP BY l.id HAVING COUNT(*)=1
 ), validated AS MATERIALIZED (
 SELECT d.id FROM deposits d
 JOIN deposit_lines l ON l.deposit=d.id AND l.company=d.company
 LEFT JOIN candidates c ON c.id=l.id
 WHERE d.id IN (SELECT deposit FROM candidates)
 GROUP BY d.id HAVING SUM(COALESCE(c.fee,l.amount_cents))=d.amount_cents
 AND SUM(CASE WHEN l.amount_cents=0 AND c.id IS NULL THEN 1 ELSE 0 END)=0
 )
 UPDATE deposit_lines SET amount_cents=c.fee FROM candidates c
 WHERE deposit_lines.id=c.id AND c.deposit IN (SELECT id FROM validated)
 `).Execute()
		return err
	}, func(core.App) error { return nil }) // Never undo a verified fee correction.
}
