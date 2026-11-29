package insights

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
	"github.com/compdani/lineledger/internal/jobs"
	"github.com/spf13/cobra"
)

const (
	prefix       = "/api/lineledger"
	generateKind = "insights.generate"
	companyKind  = "insights.generate-for-company"
	insightsHour = 5
)

func envValue(key string) string {
	return os.Getenv(key)
}

// Handlers are the durable insight workers. The application has one worker pool,
// so they are given to the service that binds it.
func (s *Service) Handlers() []jobs.Handler {
	return []jobs.Handler{
		{Queue: jobs.Job, Serial: true, Kind: generateKind, Run: s.fanOut},
		{Queue: jobs.Job, Serial: true, Kind: companyKind, Run: s.generateForCompany},
	}
}

// RegisterSchedule installs the daily 05:00 UTC catch-up schedule.
func RegisterSchedule(app core.App) error {
	return jobs.Schedule{Kind: generateKind, Hour: insightsHour}.Register(app)
}

type dailyPayload struct {
	Date string `json:"date"`
}

func (s *Service) fanOut(ctx context.Context, lease *jobs.Lease) error {
	window, err := lease.Work().Window()
	if err != nil {
		return err
	}
	companies, err := s.app.FindRecordsByFilter("companies",
		"active = true && deleted_at = ''", "id", 0, 0)
	if err != nil {
		return err
	}
	return lease.Transaction(func(tx core.App) error {
		for _, company := range companies {
			if err := ctx.Err(); err != nil {
				return err
			}
			today := companyToday(company, window.Start)
			key := companyKind + ":" + company.Id + ":" + today.Format(time.DateOnly)
			if _, err := jobs.Enqueue(tx, jobs.Job, jobs.Intent{
				CompanyID: company.Id, Kind: companyKind, DedupeKey: key,
				Payload: dailyPayload{Date: today.Format(time.DateOnly)},
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) generateForCompany(ctx context.Context, lease *jobs.Lease) error {
	company, err := s.app.FindRecordById("companies", lease.Work().CompanyID)
	if err != nil {
		return nil // archived between dispatch and execution
	}
	if !company.GetBool("active") || company.GetString("deleted_at") != "" {
		return nil
	}
	at := time.Now()
	var payload dailyPayload
	if json.Unmarshal(lease.Work().Payload, &payload) == nil && payload.Date != "" {
		if parsed, err := time.Parse(time.DateOnly, payload.Date); err == nil {
			// Noon UTC keeps the intended company-local calendar date in every
			// US timezone even when a durable job runs late.
			at = time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 12, 0, 0, 0, time.UTC)
		}
	}
	_, err = s.Generate(ctx, company, at)
	return err
}

// RegisterCLI adds `insights-generate [company] [--sync]`.
func RegisterCLI(app *pocketbase.PocketBase) {
	if app == nil || app.RootCmd == nil {
		return
	}
	var sync bool
	command := &cobra.Command{
		Use:          "insights:generate [company]",
		Aliases:      []string{"insights-generate"},
		Short:        "Compute and store each company's daily \"Did you know?\" insight",
		Args:         cobra.MaximumNArgs(1),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runGenerateCommand(cmd, app, args, sync)
		},
	}
	command.Flags().BoolVar(&sync, "sync", false, "Generate inline instead of queueing a durable job per company")
	app.RootCmd.AddCommand(command)
}

func runGenerateCommand(command *cobra.Command, app core.App, args []string, sync bool) error {
	filter := "active = true && deleted_at = ''"
	params := dbx.Params{}
	if len(args) == 1 {
		filter += " && (id = {:company} || slug = {:company})"
		params["company"] = strings.TrimSpace(args[0])
	}
	companies, err := app.FindRecordsByFilter("companies", filter, "id", 0, 0, params)
	if err != nil {
		return err
	}
	if len(companies) == 0 {
		return errors.New("No matching company.")
	}
	now := time.Now()
	service := New(app)
	if sync {
		var failures []error
		for _, company := range companies {
			insight, err := service.Generate(command.Context(), company, now)
			if err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", company.GetString("slug"), err))
				continue
			}
			if insight == nil {
				fmt.Fprintf(command.OutOrStdout(), "%s — no insight today.\n", company.GetString("slug"))
				continue
			}
			fmt.Fprintf(command.OutOrStdout(), "%s — %s (%s).\n", company.GetString("slug"), insight.GetString("headline"), insight.GetString("source"))
		}
		return errors.Join(failures...)
	}
	err = app.RunInTransaction(func(tx core.App) error {
		for _, company := range companies {
			today := companyToday(company, now)
			key := companyKind + ":" + company.Id + ":" + today.Format(time.DateOnly)
			if _, err := jobs.Enqueue(tx, jobs.Job, jobs.Intent{
				CompanyID: company.Id, Kind: companyKind, DedupeKey: key,
				Payload: dailyPayload{Date: today.Format(time.DateOnly)},
			}); err != nil {
				return err
			}
			fmt.Fprintf(command.OutOrStdout(), "%s — queued.\n", company.GetString("slug"))
		}
		return nil
	})
	return err
}

// RegisterRoutes mounts the staff insight history and dashboard preference.
func RegisterRoutes(r *router.Router[*core.RequestEvent], policy *access.Access, service *Service) {
	if service == nil {
		service = New(nil)
	}
	r.GET(prefix+"/companies/{slug}/insights", func(e *core.RequestEvent) error {
		tenant, err := insightTenant(e, policy)
		if err != nil {
			return err
		}
		page, _ := strconv.Atoi(e.Request.URL.Query().Get("page"))
		insights, total, err := service.History(tenant.Company, page, 30)
		if err != nil {
			return e.InternalServerError("Couldn't load insights.", err)
		}
		if page < 1 {
			page = 1
		}
		user, err := e.App.FindRecordById(auth.CollectionUsers, tenant.Principal.ActorID)
		if err != nil {
			return e.InternalServerError("Couldn't load the insight preference.", err)
		}
		health, err := financialHealth(e.App, tenant.Company, companyToday(tenant.Company, time.Now()))
		if err != nil {
			return e.InternalServerError("Couldn't load financial health.", err)
		}
		return e.JSON(http.StatusOK, map[string]any{
			"insights": insights, "total": total, "page": page, "per_page": 30,
			"has_more": page*30 < total, "show_on_dashboard": ShowOnDashboard(user),
			"ai_narration":           companyNarrationEnabled(tenant.Company),
			"ai_narration_available": service.aiUsable,
			"dismiss_keys":           dismissKeys(tenant.Company),
			"health":                 health,
		})
	})
	r.PUT(prefix+"/companies/{slug}/insights/preference", func(e *core.RequestEvent) error {
		tenant, err := insightTenant(e, policy)
		if err != nil {
			return err
		}
		var form struct {
			ShowOnDashboard *bool `json:"show_on_dashboard"`
		}
		e.Request.Body = http.MaxBytesReader(e.Response, e.Request.Body, 4096)
		decoder := json.NewDecoder(e.Request.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&form); err != nil || form.ShowOnDashboard == nil {
			return e.BadRequestError("Choose whether insights show on your dashboard.", nil)
		}
		user, err := e.App.FindRecordById(auth.CollectionUsers, tenant.Principal.ActorID)
		if err != nil {
			return e.InternalServerError("Couldn't load the insight preference.", err)
		}
		if err := SetShowOnDashboard(e.App, user, *form.ShowOnDashboard); err != nil {
			return e.InternalServerError("Couldn't save the insight preference.", err)
		}
		return e.JSON(http.StatusOK, map[string]any{"show_on_dashboard": *form.ShowOnDashboard})
	})
	r.PUT(prefix+"/companies/{slug}/insights/ai-narration", func(e *core.RequestEvent) error {
		actor, err := policy.AuthenticateRequest(e.App, e)
		if err != nil {
			return access.ToAPIError(e, err)
		}
		tenant, err := policy.AuthorizeCompanyBySlug(e.App, actor, e.Request.PathValue("slug"), access.CompanyAuthOptions{
			AllowedAudiences: []access.ActorKind{access.ActorStaff},
			MinRole:          auth.RoleOwner,
		})
		if err != nil {
			return access.ToAPIError(e, err)
		}
		if !service.aiUsable {
			return e.ForbiddenError("AI insight narration is not enabled on this server.", nil)
		}
		var form struct {
			AINarration *bool `json:"ai_narration"`
		}
		e.Request.Body = http.MaxBytesReader(e.Response, e.Request.Body, 4096)
		decoder := json.NewDecoder(e.Request.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&form); err != nil || form.AINarration == nil {
			return e.BadRequestError("Choose whether AI may narrate your insights.", nil)
		}
		if err := setInsightNarration(e.App, tenant.Company, *form.AINarration); err != nil {
			return e.InternalServerError("Couldn't save the insight preference.", err)
		}
		return e.JSON(http.StatusOK, map[string]any{"ai_narration": *form.AINarration})
	})
	r.GET(prefix+"/companies/{slug}/insights/today", func(e *core.RequestEvent) error {
		tenant, err := insightTenant(e, policy)
		if err != nil {
			return err
		}
		user, err := e.App.FindRecordById(auth.CollectionUsers, tenant.Principal.ActorID)
		if err != nil {
			return e.InternalServerError("Couldn't load the insight preference.", err)
		}
		if !ShowOnDashboard(user) {
			return e.JSON(http.StatusOK, map[string]any{"insight": nil, "enabled": false})
		}
		insight, err := service.Today(tenant.Company, time.Now())
		if err != nil {
			return e.InternalServerError("Couldn't load today's insight.", err)
		}
		return e.JSON(http.StatusOK, map[string]any{
			"insight": insight, "enabled": true, "dismiss_keys": dismissKeys(tenant.Company),
		})
	})
}

func insightTenant(e *core.RequestEvent, policy *access.Access) (*access.AuthorizedTenant, error) {
	actor, err := policy.AuthenticateRequest(e.App, e)
	if err != nil {
		return nil, access.ToAPIError(e, err)
	}
	tenant, err := policy.AuthorizeCompanyBySlug(e.App, actor, e.Request.PathValue("slug"), access.CompanyAuthOptions{
		AllowedAudiences: []access.ActorKind{access.ActorStaff},
	})
	if err != nil {
		return nil, access.ToAPIError(e, err)
	}
	return tenant, nil
}

func setInsightNarration(app core.App, company *core.Record, enabled bool) error {
	return app.RunInTransaction(func(tx core.App) error {
		live, err := tx.FindRecordById(auth.CollectionCompanies, company.Id)
		if err != nil {
			return err
		}
		return saveInsightNarration(tx, live, enabled)
	})
}

// saveInsightNarration changes the switch on the row as it is now, so a company
// setting saved meanwhile elsewhere is kept.
func saveInsightNarration(app core.App, company *core.Record, enabled bool) error {
	settings := map[string]any{}
	_ = company.UnmarshalJSONField("settings", &settings)
	if settings == nil {
		settings = map[string]any{}
	}
	insightSettings, _ := settings["insights"].(map[string]any)
	if insightSettings == nil {
		insightSettings = map[string]any{}
	}
	insightSettings["ai_narration"] = enabled
	settings["insights"] = insightSettings
	encoded, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	company.Set("settings", json.RawMessage(encoded))
	return app.Save(company)
}

func dismissKeys(company *core.Record) []string {
	today := companyToday(company, time.Now())
	return []string{
		"insight-dismissed-" + company.Id + "-" + today.Format(time.DateOnly),
		"insight-dismissed-" + company.Id + "-" + today.AddDate(0, 0, -1).Format(time.DateOnly),
	}
}

type healthValue struct {
	Cents   int64  `json:"cents"`
	Display string `json:"display"`
}

type ratioValue struct {
	Value   any    `json:"value"`
	Display string `json:"display"`
}

type financialHealthView struct {
	Period  map[string]healthValue `json:"period"`
	Ratios  map[string]ratioValue  `json:"ratios"`
	HasData bool                   `json:"has_data"`
}

func financialHealth(app core.App, company *core.Record, today time.Time) (financialHealthView, error) {
	start := companyFiscalYearStart(company, today)
	revenue, err := accountTypeTotal(app, company, "income", start, today)
	if err != nil {
		return financialHealthView{}, err
	}
	expense, err := accountTypeTotal(app, company, "expense", start, today)
	if err != nil {
		return financialHealthView{}, err
	}
	cogs, err := accountSubtypeTotal(app, company, "cost_of_goods_sold", start, today)
	if err != nil {
		return financialHealthView{}, err
	}
	cash, err := accountSubtypeCumulative(app, company, []string{"bank", "undeposited_funds"}, today)
	if err != nil {
		return financialHealthView{}, err
	}
	currentAssets, err := accountTypeCumulativeExcluding(app, company, "asset", []string{"fixed_asset"}, today)
	if err != nil {
		return financialHealthView{}, err
	}
	currentLiabilities, err := accountTypeCumulative(app, company, "liability", today)
	if err != nil {
		return financialHealthView{}, err
	}
	var arBalance int64
	if err := app.DB().NewQuery(`
		SELECT COALESCE(SUM(total_cents - amount_paid_cents - COALESCE(reconciled_cents, 0)), 0)
		FROM invoices
		WHERE company = {:company} AND deleted_at = '' AND status IN ('posted', 'partial')
	`).Bind(bind(company)).Row(&arBalance); err != nil {
		return financialHealthView{}, err
	}
	netIncome := revenue - expense
	period := map[string]healthValue{
		"revenue_cents":             {revenue, formatWhole(company, revenue)},
		"net_income_cents":          {netIncome, formatWhole(company, netIncome)},
		"cash_cents":                {cash, formatWhole(company, cash)},
		"current_assets_cents":      {currentAssets, formatWhole(company, currentAssets)},
		"current_liabilities_cents": {currentLiabilities, formatWhole(company, currentLiabilities)},
	}
	gross := revenue - cogs
	grossMargin := ratio(gross, revenue)
	netMargin := ratio(netIncome, revenue)
	currentRatio := 0.0
	if currentLiabilities > 0 {
		currentRatio = float64(currentAssets) / float64(currentLiabilities)
	}
	monthlyExpense := int64(0)
	for i := 0; i < 3; i++ {
		monthEnd := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, today.Location()).AddDate(0, -i, 0).AddDate(0, 0, -1)
		monthStart := time.Date(monthEnd.Year(), monthEnd.Month(), 1, 0, 0, 0, 0, today.Location())
		value, err := accountTypeTotal(app, company, "expense", monthStart, monthEnd)
		if err != nil {
			return financialHealthView{}, err
		}
		monthlyExpense += value
	}
	monthlyExpense /= 3
	runway := 0.0
	if monthlyExpense > 0 && cash > 0 {
		runway = float64(cash) / float64(monthlyExpense)
	}
	dso := 0.0
	daysElapsed := math.Max(1, today.Sub(start).Hours()/24)
	if revenue > 0 {
		dso = float64(arBalance) / float64(revenue) * daysElapsed
	}
	ratios := map[string]ratioValue{
		"gross_margin":       {Value: grossMargin, Display: percentDisplay(grossMargin)},
		"net_margin":         {Value: netMargin, Display: percentDisplay(netMargin)},
		"current_ratio":      {Value: currentRatio, Display: fmt.Sprintf("%.2f", currentRatio)},
		"cash_runway_months": {Value: runway, Display: fmt.Sprintf("%.1f", runway)},
		"dso_days":           {Value: dso, Display: fmt.Sprintf("%.0f days", dso)},
	}
	return financialHealthView{
		Period: period, Ratios: ratios,
		HasData: revenue != 0 || cash != 0 || currentAssets != 0 || currentLiabilities != 0,
	}, nil
}

func ratio(numerator, denominator int64) float64 {
	if denominator == 0 {
		return 0
	}
	return float64(numerator) / float64(denominator)
}

func percentDisplay(value float64) string {
	return fmt.Sprintf("%.1f%%", value*100)
}

func accountTypeTotal(app core.App, company *core.Record, accountType string, start, end time.Time) (int64, error) {
	var total int64
	err := app.DB().NewQuery(`
		SELECT COALESCE(SUM(CASE WHEN accounts.normal_balance = 'debit'
			THEN journal_lines.debit_cents - journal_lines.credit_cents
			ELSE journal_lines.credit_cents - journal_lines.debit_cents END), 0)
		FROM journal_lines
		JOIN journal_entries ON journal_entries.id = journal_lines.journal_entry
		JOIN accounts ON accounts.id = journal_lines.account
		WHERE journal_lines.company = {:company} AND journal_lines.is_posted = 1
		  AND journal_entries.is_posted = 1
		  AND accounts.type = {:type}
		  AND journal_lines.entry_date >= {:start} AND journal_lines.entry_date <= {:end}
	`).Bind(dbx.Params{
		"company": company.Id, "type": accountType,
		"start": start.Format(time.DateOnly), "end": end.Format(time.DateOnly),
	}).Row(&total)
	return total, err
}

func accountSubtypeTotal(app core.App, company *core.Record, subtype string, start, end time.Time) (int64, error) {
	var total int64
	err := app.DB().NewQuery(`
		SELECT COALESCE(SUM(CASE WHEN accounts.normal_balance = 'debit'
			THEN journal_lines.debit_cents - journal_lines.credit_cents
			ELSE journal_lines.credit_cents - journal_lines.debit_cents END), 0)
		FROM journal_lines
		JOIN journal_entries ON journal_entries.id = journal_lines.journal_entry
		JOIN accounts ON accounts.id = journal_lines.account
		WHERE journal_lines.company = {:company} AND journal_lines.is_posted = 1
		  AND journal_entries.is_posted = 1
		  AND accounts.subtype = {:subtype}
		  AND journal_lines.entry_date >= {:start} AND journal_lines.entry_date <= {:end}
	`).Bind(dbx.Params{
		"company": company.Id, "subtype": subtype,
		"start": start.Format(time.DateOnly), "end": end.Format(time.DateOnly),
	}).Row(&total)
	return total, err
}

func accountSubtypeCumulative(app core.App, company *core.Record, subtypes []string, asOf time.Time) (int64, error) {
	placeholders := make([]string, len(subtypes))
	params := dbx.Params{"company": company.Id, "as_of": asOf.Format(time.DateOnly)}
	for index, subtype := range subtypes {
		key := fmt.Sprintf("subtype%d", index)
		placeholders[index] = "{:" + key + "}"
		params[key] = subtype
	}
	var total int64
	err := app.DB().NewQuery(`
		SELECT COALESCE(SUM(journal_lines.debit_cents - journal_lines.credit_cents), 0)
		FROM journal_lines
		JOIN journal_entries ON journal_entries.id = journal_lines.journal_entry
		JOIN accounts ON accounts.id = journal_lines.account
		WHERE journal_lines.company = {:company} AND journal_lines.is_posted = 1
		  AND journal_entries.is_posted = 1
		  AND accounts.subtype IN (` + strings.Join(placeholders, ",") + `)
		  AND journal_lines.entry_date <= {:as_of}
	`).Bind(params).Row(&total)
	return total, err
}

func accountTypeCumulative(app core.App, company *core.Record, accountType string, asOf time.Time) (int64, error) {
	var total int64
	err := app.DB().NewQuery(`
		SELECT COALESCE(SUM(CASE WHEN accounts.normal_balance = 'debit'
			THEN journal_lines.debit_cents - journal_lines.credit_cents
			ELSE journal_lines.credit_cents - journal_lines.debit_cents END), 0)
		FROM journal_lines
		JOIN journal_entries ON journal_entries.id = journal_lines.journal_entry
		JOIN accounts ON accounts.id = journal_lines.account
		WHERE journal_lines.company = {:company} AND journal_lines.is_posted = 1
		  AND journal_entries.is_posted = 1
		  AND accounts.type = {:type} AND journal_lines.entry_date <= {:as_of}
	`).Bind(dbx.Params{"company": company.Id, "type": accountType, "as_of": asOf.Format(time.DateOnly)}).Row(&total)
	return total, err
}

func accountTypeCumulativeExcluding(app core.App, company *core.Record, accountType string, excludedSubtypes []string, asOf time.Time) (int64, error) {
	placeholders := make([]string, len(excludedSubtypes))
	params := dbx.Params{"company": company.Id, "type": accountType, "as_of": asOf.Format(time.DateOnly)}
	for index, subtype := range excludedSubtypes {
		key := fmt.Sprintf("excluded%d", index)
		placeholders[index] = "{:" + key + "}"
		params[key] = subtype
	}
	clause := ""
	if len(placeholders) > 0 {
		clause = " AND accounts.subtype NOT IN (" + strings.Join(placeholders, ",") + ")"
	}
	var total int64
	err := app.DB().NewQuery(`
		SELECT COALESCE(SUM(CASE WHEN accounts.normal_balance = 'debit'
			THEN journal_lines.debit_cents - journal_lines.credit_cents
			ELSE journal_lines.credit_cents - journal_lines.debit_cents END), 0)
		FROM journal_lines
		JOIN journal_entries ON journal_entries.id = journal_lines.journal_entry
		JOIN accounts ON accounts.id = journal_lines.account
		WHERE journal_lines.company = {:company} AND journal_lines.is_posted = 1
		  AND journal_entries.is_posted = 1
		  AND accounts.type = {:type} AND journal_lines.entry_date <= {:as_of}` + clause,
	).Bind(params).Row(&total)
	return total, err
}
