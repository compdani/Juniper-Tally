package maintenance

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/jobs"
	"github.com/compdani/lineledger/internal/ledger"
	"github.com/compdani/lineledger/internal/reporting"
	"github.com/compdani/lineledger/internal/stripe"
)

const (
	RatesFetchKind   = "rates.fetch"
	RatesHealthKind  = "rates.health"
	SecurityKind     = "security.monitor"
	FailedJobsKind   = "ops.monitor-failed-jobs"
	OperatorMailKind = "ops.alert-email"
)

type Settings struct {
	Stripe                 *stripe.Service
	RateProvider           RateProvider
	FXMaxAgeHours          int
	FXAlertEmail           string
	OpsAlertEmail          string
	SecurityAlertEmail     string
	SecurityFailedLogins   int
	SecurityKeyRevocations int
	SecurityWindow         time.Duration
	FailedJobsWindow       time.Duration
}

type Service struct {
	Settings
	app          core.App
	reportAccess *access.Access
	reportEngine *reporting.Engine
}

func New(app core.App, config Settings) *Service {
	if config.RateProvider == nil {
		config.RateProvider = Frankfurter{}
	}
	if config.FXMaxAgeHours == 0 {
		config.FXMaxAgeHours = 26
	}
	config.FXMaxAgeHours = max(1, config.FXMaxAgeHours)
	if config.SecurityFailedLogins < 1 {
		config.SecurityFailedLogins = 10
	}
	if config.SecurityKeyRevocations < 1 {
		config.SecurityKeyRevocations = 5
	}
	if config.SecurityWindow <= 0 {
		config.SecurityWindow = time.Hour
	}
	if config.FailedJobsWindow <= 0 {
		config.FailedJobsWindow = time.Hour
	}
	if config.OpsAlertEmail == "" {
		config.OpsAlertEmail = config.FXAlertEmail
	}
	if config.SecurityAlertEmail == "" {
		config.SecurityAlertEmail = config.FXAlertEmail
	}
	policy := access.New()
	return &Service{app: app, Settings: config, reportAccess: policy, reportEngine: reporting.NewEngine(policy, reporting.StaffBuilders(policy))}
}

func (s *Service) Bind(additional ...jobs.Handler) error {
	s.app.OnServe().BindFunc(func(e *core.ServeEvent) error {
		for _, schedule := range []jobs.Schedule{
			{Kind: RatesFetchKind, Hour: 6},
			{Kind: RecurringKind, Hour: 2},
			{Kind: ReminderKind, Hour: 7, Minute: 30},
			reportEmailSchedule,
			{Kind: DepreciationKind, Hour: 2, Minute: 30},
			{Kind: TimeOffKind, Hour: 1},
			{Kind: RatesHealthKind, Hour: 8, Minute: 30},
			{Kind: SecurityKind, Hourly: true, Lookback: 24},
			{Kind: FailedJobsKind, Hourly: true, Lookback: 24},
		} {
			if err := schedule.Register(e.App); err != nil {
				return fmt.Errorf("register %s: %w", schedule.Kind, err)
			}
		}
		return e.Next()
	})
	handlers := []jobs.Handler{
		jobs.Handler{Queue: jobs.Job, Kind: stripe.ApplyKind, Run: s.applyStripeEvent},
		jobs.Handler{Queue: jobs.Outbox, Kind: stripe.BrokenMailKind, Run: s.sendStripeBroken},
		jobs.Handler{Queue: jobs.Outbox, Kind: stripe.ReceiptMailKind, Run: s.sendStripeReceipt},
		jobs.Handler{Queue: jobs.Job, Serial: true, Kind: RatesFetchKind, Run: s.fetchRates},
		jobs.Handler{Queue: jobs.Job, Serial: true, Kind: RecurringKind, Run: s.fanOutRecurring},
		jobs.Handler{Queue: jobs.Job, Serial: true, Kind: RecurringCompanyKind, Run: s.recurringForCompany},
		jobs.Handler{Queue: jobs.Job, Serial: true, Kind: ReminderKind, Run: s.fanOutReminders},
		jobs.Handler{Queue: jobs.Job, Serial: true, Kind: ReminderCompanyKind, Run: s.remindersForCompany},
		jobs.Handler{Queue: jobs.Job, Serial: true, Kind: DepreciationKind, Run: s.fanOutDepreciation},
		jobs.Handler{Queue: jobs.Job, Serial: true, Kind: DepreciationCompanyKind, Run: s.depreciationForCompany},
		jobs.Handler{Queue: jobs.Job, Serial: true, Kind: TimeOffKind, Run: s.fanOutTimeOff},
		jobs.Handler{Queue: jobs.Job, Serial: true, Kind: TimeOffCompanyKind, Run: s.timeOffForCompany},
		jobs.Handler{Queue: jobs.Job, Serial: true, Kind: RatesHealthKind, Run: s.checkRates},
		jobs.Handler{Queue: jobs.Job, Serial: true, Kind: SecurityKind, Run: s.scanSecurity},
		jobs.Handler{Queue: jobs.Job, Serial: true, Kind: FailedJobsKind, Run: s.scanFailedJobs},
		jobs.Handler{Queue: jobs.Outbox, Kind: OperatorMailKind, Run: s.sendAlert},
		jobs.Handler{Queue: jobs.Outbox, Kind: ReminderEmailKind, Run: s.sendReminder},
		jobs.Handler{Queue: jobs.Outbox, Kind: InvoiceEmailKind, Run: s.sendRecurringInvoice},
		jobs.Handler{Queue: jobs.Outbox, Kind: ledger.TimeOffSubmittedOutboxKind, Run: s.sendTimeOffSubmitted},
		jobs.Handler{Queue: jobs.Outbox, Kind: ledger.TimeOffAwaitingOutboxKind, Run: s.sendTimeOffAwaitingConfirmation},
		jobs.Handler{Queue: jobs.Outbox, Kind: ledger.TimeOffDecidedOutboxKind, Run: s.sendTimeOffDecided},
		jobs.Handler{Queue: jobs.Job, Serial: true, Kind: ReportEmailsKind, Run: s.fanOutReportEmails},
		jobs.Handler{Queue: jobs.Job, Serial: true, Kind: ReportEmailsCompanyKind, Run: s.reportEmailsForCompany},
		jobs.Handler{Queue: jobs.Outbox, Serial: true, Kind: ReportEmailKind, Run: s.sendScheduledReport},
	}
	return jobs.Bind(s.app, 2, append(handlers, additional...)...)
}

func (s *Service) RegisterRoutes(r *router.Router[*core.RequestEvent]) {
	r.GET("/health/fx", func(e *core.RequestEvent) error {
		e.Response.Header().Set("Cache-Control", "no-store")
		ctx, cancel := context.WithTimeout(e.Request.Context(), 2*time.Second)
		defer cancel()
		status, err := s.RateHealth(ctx, time.Now())
		if err != nil {
			return e.JSON(http.StatusServiceUnavailable, map[string]any{"status": "unavailable", "healthy": false})
		}
		code := http.StatusOK
		if !status.Healthy {
			code = http.StatusServiceUnavailable
		}
		return e.JSON(code, status)
	}).Bind(apis.SkipSuccessActivityLog())
}
