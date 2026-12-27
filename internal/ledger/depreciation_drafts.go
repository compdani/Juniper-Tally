package ledger

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
)

const depreciationEntries = "asset_depreciation_entries"

type depreciationItem struct {
	assetID string
	amount  int64
	expense LineInput
	accum   LineInput
}

// GenerateDepreciationDrafts makes one balanced journal draft per uncovered
// ended month. Bind the service to the worker's transaction app so its
// journal writes and per-asset coverage records share the lease fence.
func (s *Service) GenerateDepreciationDrafts(ctx context.Context, actor *access.Principal, companyID string, at time.Time) error {
	return s.app.RunInTransaction(func(tx core.App) error {
		tenant, err := s.authorizer.AuthorizeInTx(tx, actor, companyID, postingAuthOptions)
		if err != nil {
			return err
		}
		zone := tenant.Company.GetString("timezone")
		loc := time.UTC
		if zone != "" {
			loc, err = time.LoadLocation(zone)
			if err != nil {
				return fmt.Errorf("invalid company timezone: %w", err)
			}
		}
		today := at.In(loc).Format(time.DateOnly)
		assets, err := tx.FindRecordsByFilter(CollectionAssets,
			"company = {:company} && is_active = true && auto_depreciate = true && deleted_at = '' && in_service_date != '' && useful_life_months > 0",
			"+public_id", 0, 0, dbx.Params{"company": companyID})
		if err != nil {
			return err
		}
		covered, err := loadDepreciationCoverage(tx, companyID, "")
		if err != nil {
			return err
		}
		due := map[string][]depreciationItem{}
		for _, asset := range assets {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := planDepreciation(tx, tenant.Company, asset, today, covered, due); err != nil {
				return err
			}
		}
		if len(due) == 0 {
			return nil
		}
		col, err := tx.FindCollectionByNameOrId(depreciationEntries)
		if err != nil {
			return err
		}
		for _, period := range slices.Sorted(maps.Keys(due)) {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := s.saveDepreciationDraft(tx, tenant, col, period, due[period]); err != nil {
				return err
			}
		}
		return nil
	})
}

// depreciationCoverage returns the depreciation recorded per asset and month
// (YYYY-MM): generated drafts, and months posted from the asset page.
type depreciationCoverage struct {
	generated, posted map[string]map[string]int64
}

func loadDepreciationCoverage(tx core.App, companyID, assetID string) (depreciationCoverage, error) {
	out := depreciationCoverage{generated: map[string]map[string]int64{}, posted: map[string]map[string]int64{}}
	var rows []struct {
		Generated bool   `db:"generated"`
		Asset     string `db:"asset"`
		Period    string `db:"period"`
		Amount    int64  `db:"amount"`
	}
	err := tx.DB().NewQuery(`
		SELECT 1 AS generated, asset, substr(period, 1, 7) AS period, CAST(amount_cents AS INTEGER) AS amount
			FROM asset_depreciation_entries WHERE company = {:company} AND ({:asset} = '' OR asset = {:asset})
		UNION ALL
		SELECT 0, substr(j.source_external_id, 11, length(j.source_external_id) - 18), substr(j.source_external_id, -7),
			CAST(COALESCE((SELECT SUM(l.debit_cents) FROM journal_lines l WHERE l.journal_entry = j.id), 0) AS INTEGER)
			FROM journal_entries j
			WHERE j.company = {:company} AND substr(j.source_external_id, 1, 10) = 'asset_dep:'
			  AND ({:asset} = '' OR j.source_external_id LIKE 'asset_dep:' || {:asset} || ':%')
	`).Bind(dbx.Params{"company": companyID, "asset": assetID}).All(&rows)
	if err != nil {
		return out, err
	}
	for _, row := range rows {
		months := out.posted
		if row.Generated {
			months = out.generated
		}
		if months[row.Asset] == nil {
			months[row.Asset] = map[string]int64{}
		}
		months[row.Asset][row.Period] = row.Amount
	}
	return out, nil
}

// recordedDepreciation splits what an asset has already been charged into the
// known months and an opening amount brought in from earlier books.
func (c depreciationCoverage) recordedDepreciation(asset *core.Record) (months map[string]int64, opening int64) {
	months = maps.Clone(c.generated[asset.Id])
	if months == nil {
		months = map[string]int64{}
	}
	opening = int64(asset.GetFloat("accumulated_depreciation_cents"))
	for month, amount := range c.posted[asset.Id] {
		months[month] = amount
		opening -= amount
	}
	return months, max(0, opening)
}

func planDepreciation(tx core.App, company, asset *core.Record, today string, coverage depreciationCoverage, due map[string][]depreciationItem) error {
	net := int64(asset.GetFloat("cost_cents")) - int64(asset.GetFloat("salvage_value_cents"))
	expenseID := asset.GetString("depreciation_expense_account")
	accumID := asset.GetString("accum_depreciation_account")
	if net <= 0 || expenseID == "" || accumID == "" {
		return nil
	}
	inService, err := time.Parse(time.DateOnly, asset.GetString("in_service_date"))
	if err != nil {
		return err
	}
	expense, err := tx.FindRecordById(CollectionAccounts, expenseID)
	if err != nil {
		return err
	}
	accum, err := tx.FindRecordById(CollectionAccounts, accumID)
	if err != nil {
		return err
	}
	first := time.Date(inService.Year(), inService.Month(), 1, 0, 0, 0, 0, time.UTC)
	disposed := asset.GetString("disposed_at")
	life := int64(asset.GetInt("useful_life_months"))
	base := net / life
	scheduled := func(month int64) int64 {
		if month == life-1 {
			return net - base*(life-1)
		}
		return base
	}
	lock := company.GetString("lock_date")
	memo := asset.GetString("asset_no") + " — " + asset.GetString("name")
	recorded, opening := coverage.recordedDepreciation(asset)
	monthAt := func(month int64) (period, end string) {
		start := first.AddDate(0, int(month), 0)
		return start.Format(time.DateOnly), start.AddDate(0, 1, -1).Format(time.DateOnly)
	}

	// Settle the months already charged against today's cost, salvage and life.
	// Months locked before this asset had any drafts count as charged on schedule.
	settled, left, onSchedule, seen := opening, int64(0), opening == 0, 0
	for _, amount := range recorded {
		settled += amount
	}
	for month := int64(0); month < life; month++ {
		period, end := monthAt(month)
		if amount, ok := recorded[period[:7]]; ok {
			seen++
			onSchedule = onSchedule && amount == scheduled(month)
		} else if end > lock {
			left++
		} else if opening == 0 {
			settled += scheduled(month)
		}
	}
	onSchedule = onSchedule && seen == len(recorded)

	uncovered := 0
	charge := func(period string, amount int64) {
		uncovered++
		due[period] = append(due[period], depreciationItem{asset.Id, amount,
			LineInput{AccountID: int64(expense.GetFloat("public_id")), DebitCents: Cents(amount), Memo: memo},
			LineInput{AccountID: int64(accum.GetFloat("public_id")), CreditCents: Cents(amount), Memo: memo}})
	}
	// An edit can leave value to charge after the last month of a shorter life.
	// It goes in the first open month.
	catchUp := left == 0 && len(recorded) > 0 && opening == 0 && !onSchedule
	for month := int64(0); month < life || catchUp; month++ {
		period, end := monthAt(month)
		if end >= today || (disposed != "" && period[:7] >= disposed[:7]) {
			break
		}
		if _, ok := recorded[period[:7]]; ok || end <= lock {
			continue
		}
		amount := scheduled(month)
		if !onSchedule {
			amount = net - settled
			if left > 1 {
				amount /= left
			}
		}
		if amount <= 0 {
			if left <= 1 {
				break
			}
			left--
			continue
		}
		if uncovered == 60 {
			break
		}
		charge(period, amount)
		settled += amount
		if catchUp {
			break
		}
		left--
	}
	return nil
}

func (s *Service) saveDepreciationDraft(tx core.App, tenant *access.AuthorizedTenant, col *core.Collection, period string, items []depreciationItem) error {
	start, err := time.Parse(time.DateOnly, period)
	if err != nil {
		return err
	}
	lines := make([]LineInput, 0, 2*len(items))
	for _, item := range items {
		lines = append(lines, item.expense, item.accum)
	}
	draft, err := s.handleCreateDraft(tx, tenant, Command{
		Action: ActionCreateDraft, Date: start.AddDate(0, 1, -1).Format(time.DateOnly),
		Memo: "Monthly depreciation — " + start.Format("January 2006"), Lines: lines,
	}, time.Now().UTC())
	if err != nil {
		return err
	}
	entry, err := findCompanyRecordByPublicID(tx, CollectionJournalEntries, tenant.Company.Id, draft.EntryID)
	if err != nil {
		return err
	}
	for _, item := range items {
		rec := core.NewRecord(col)
		rec.Set("company", tenant.Company.Id)
		rec.Set("asset", item.assetID)
		rec.Set("journal_entry", entry.Id)
		rec.Set("period", period)
		rec.Set("amount_cents", item.amount)
		if err := tx.Save(rec); err != nil {
			return err
		}
	}
	return nil
}

func generatedDepreciationEntry(tx core.App, companyID string, assetID, period string) (*core.Record, error) {
	return tx.FindFirstRecordByFilter(depreciationEntries,
		"company = {:company} && asset = {:asset} && period = {:period}",
		dbx.Params{"company": companyID, "asset": assetID, "period": strings.TrimSpace(period) + "-01"})
}

// PostedGeneratedDepreciation sums the generated monthly depreciation that is
// in the ledger, per asset record. The asset's own accumulated depreciation
// covers only imported amounts and months posted from the asset page. An empty
// asset returns every asset.
func PostedGeneratedDepreciation(app core.App, companyID, assetID string) (map[string]int64, error) {
	var rows []struct {
		Asset string `db:"asset"`
		Cents int64  `db:"cents"`
	}
	err := app.DB().NewQuery(`
		SELECT d.asset, CAST(SUM(d.amount_cents) AS INTEGER) AS cents
		FROM asset_depreciation_entries d
		JOIN journal_entries j ON j.id = d.journal_entry AND j.company = d.company
		WHERE d.company = {:company} AND ({:asset} = '' OR d.asset = {:asset})
		  AND j.is_posted = 1 AND j.voided_at = '' AND j.reversed_by_entry = ''
		GROUP BY d.asset
	`).Bind(dbx.Params{"company": companyID, "asset": assetID}).All(&rows)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(rows))
	for _, row := range rows {
		out[row.Asset] = row.Cents
	}
	return out, nil
}

// refuseUnpostedDepreciation stops a disposal while a draft still holds this
// asset's depreciation. Posting that draft later would charge an asset that is
// already written off.
func refuseUnpostedDepreciation(tx core.App, asset *core.Record, disposalDate string) error {
	var months []string
	err := tx.DB().NewQuery(`
		SELECT DISTINCT substr(d.period, 1, 7) AS month
		FROM asset_depreciation_entries d
		JOIN journal_entries j ON j.id = d.journal_entry AND j.company = d.company
		WHERE d.company = {:company} AND d.asset = {:asset} AND j.is_posted = 0
		ORDER BY month
	`).Bind(dbx.Params{"company": asset.GetString("company"), "asset": asset.Id}).Column(&months)
	if err != nil || len(months) == 0 {
		return err
	}
	split := slices.IndexFunc(months, func(month string) bool { return month >= disposalDate[:7] })
	if split < 0 {
		split = len(months)
	}
	var steps []string
	if split > 0 {
		steps = append(steps, "Post the depreciation drafts for "+strings.Join(months[:split], ", ")+" first.")
	}
	if split < len(months) {
		steps = append(steps, "Delete the depreciation drafts for "+strings.Join(months[split:], ", ")+
			" first. They are made again without this asset.")
	}
	return fmt.Errorf("%w: %s", ErrDocumentConflict, strings.Join(steps, " "))
}
