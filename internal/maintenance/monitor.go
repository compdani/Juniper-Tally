package maintenance

import (
	"context"
	"errors"
	"fmt"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"
	"github.com/compdani/lineledger/internal/jobs"
)

type Alert struct {
	Recipient string `json:"recipient"`
	Subject   string `json:"subject"`
	Text      string `json:"text"`
}

func (s *Service) alert(lease *jobs.Lease, payload Alert) error {
	s.app.Logger().Warn(payload.Subject, "detail", payload.Text)
	if payload.Recipient != "" {
		err := lease.Transaction(func(tx core.App) error {
			_, err := jobs.Enqueue(tx, jobs.Outbox, jobs.Intent{
				Kind: OperatorMailKind, DedupeKey: lease.Work().DedupeKey + ":email", Payload: payload,
			})
			return err
		})
		if err != nil && !errors.Is(err, jobs.ErrDedupeConflict) {
			return err
		}
	}
	return jobs.ErrPermanent
}

func (s *Service) checkRates(ctx context.Context, lease *jobs.Lease) error {
	if _, err := lease.Work().Window(); err != nil {
		return err
	}
	report, err := s.RateHealth(ctx, time.Now())
	if err != nil || report.Healthy {
		return err
	}
	return s.alert(lease, Alert{s.FXAlertEmail, "Exchange rate health check failed", report.Reason})
}

func (s *Service) scanFailedJobs(ctx context.Context, lease *jobs.Lease) error {
	window, err := lease.Work().Window()
	if err != nil {
		return err
	}
	var total int
	err = s.app.DB().NewQuery(`
		SELECT (
			SELECT COUNT(*) FROM ll_jobs WHERE status = 'failed'
				AND kind NOT IN ('ops.monitor-failed-jobs', 'security.monitor', 'rates.health')
				AND (CASE WHEN terminal_at = '' THEN updated ELSE terminal_at END) >= {:from}
				AND (CASE WHEN terminal_at = '' THEN updated ELSE terminal_at END) < {:until}
		) + (
			SELECT COUNT(*) FROM ll_outbox WHERE state = 'failed' AND kind != 'ops.alert-email'
				AND terminal_at >= {:from} AND terminal_at < {:until}
		)`).WithContext(ctx).Bind(windowParams(window, s.FailedJobsWindow)).Row(&total)
	if err != nil || total == 0 {
		return err
	}
	return s.alert(lease, Alert{s.OpsAlertEmail, "Failed queued jobs detected",
		fmt.Sprintf("%d jobs or outbound deliveries reached terminal failure in the window ending %s.", total, window.Start.Format(time.RFC3339))})
}

func (s *Service) scanSecurity(ctx context.Context, lease *jobs.Lease) error {
	window, err := lease.Work().Window()
	if err != nil {
		return err
	}
	params := windowParams(window, s.SecurityWindow)
	params["threshold"] = s.SecurityFailedLogins
	var result struct {
		IPSpikes    int `db:"ip_spikes"`
		EmailSpikes int `db:"email_spikes"`
		Lockouts    int `db:"lockouts"`
		Revocations int `db:"revocations"`
		Escalations int `db:"escalations"`
	}
	err = s.app.DB().NewQuery(`
		WITH events AS (
			SELECT event, ip_address, attempted_email,
				CASE json_extract(metadata, '$.from_role')
					WHEN 'owner' THEN 4 WHEN 'admin' THEN 3 WHEN 'accountant' THEN 2 WHEN 'custom' THEN 1
				END AS from_level,
				CASE json_extract(metadata, '$.to_role')
					WHEN 'owner' THEN 4 WHEN 'admin' THEN 3 WHEN 'accountant' THEN 2 WHEN 'custom' THEN 1
				END AS to_level
			FROM security_events WHERE recorded_at >= {:from} AND recorded_at < {:until}
		)
		SELECT
			(SELECT COUNT(*) FROM (
				SELECT ip_address FROM events WHERE event = 'login_failed' AND ip_address != ''
				GROUP BY ip_address HAVING COUNT(*) >= {:threshold}
			)) AS ip_spikes,
			(SELECT COUNT(*) FROM (
				SELECT lower(attempted_email) FROM events WHERE event = 'login_failed' AND attempted_email != ''
				GROUP BY lower(attempted_email) HAVING COUNT(*) >= {:threshold}
			)) AS email_spikes,
			(SELECT COUNT(*) FROM events WHERE event = 'login_lockout') AS lockouts,
			(SELECT COUNT(*) FROM ll_audit_rows WHERE action = 'api_key.revoked'
				AND occurred_at >= {:from} AND occurred_at < {:until}) AS revocations,
			(SELECT COUNT(*) FROM events WHERE event = 'company_member_role_changed' AND to_level > from_level) AS escalations
	`).WithContext(ctx).Bind(params).One(&result)
	if err != nil {
		return err
	}
	if result.IPSpikes+result.EmailSpikes+result.Lockouts+result.Escalations == 0 &&
		result.Revocations < s.SecurityKeyRevocations {
		return nil
	}
	return s.alert(lease, Alert{s.SecurityAlertEmail, "Security anomalies detected", fmt.Sprintf(
		"Window ending %s. Failed-login IP groups %d, attempted-address groups %d, lockouts %d, key revocations %d, role escalations %d.",
		window.Start.Format(time.RFC3339), result.IPSpikes, result.EmailSpikes, result.Lockouts, result.Revocations, result.Escalations)})
}

func windowParams(window jobs.Window, lookback time.Duration) dbx.Params {
	return dbx.Params{
		"from":  window.Start.Add(-lookback).UTC().Format(types.DefaultDateLayout),
		"until": window.Start.UTC().Format(types.DefaultDateLayout),
	}
}
