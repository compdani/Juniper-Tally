package admin

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

const securityPerPage = 50

type securityRow struct {
	ID        string `json:"id"`
	Recorded  string `json:"recorded_at"`
	Event     string `json:"event"`
	Who       string `json:"who"`
	Company   string `json:"company"`
	CompanyID string `json:"company_id,omitempty"`
	IP        string `json:"ip_address"`
}

type securityDashboard struct {
	Tiles     map[string]int      `json:"tiles"`
	Trend     map[string]int      `json:"trend"`
	Anomalies []string            `json:"anomalies"`
	Logs      []securityRow       `json:"logs"`
	Total     int                 `json:"total"`
	Page      int                 `json:"page"`
	PerPage   int                 `json:"per_page"`
	Events    []string            `json:"events"`
	Companies []map[string]string `json:"companies"`
}

func (s *Service) handleSecurity(e *core.RequestEvent) error {
	if _, err := s.authorize(e); err != nil {
		return err
	}
	now := s.opts.Now().UTC()
	day := now.Add(-24 * time.Hour)
	week := now.Add(-7 * 24 * time.Hour)
	out := securityDashboard{
		Tiles:     map[string]int{},
		Trend:     map[string]int{},
		Anomalies: []string{},
		Logs:      []securityRow{},
		Events:    []string{},
		Companies: []map[string]string{},
	}
	var failedLogins int
	if err := s.app.DB().NewQuery(`SELECT COUNT(*) FROM security_events WHERE event = 'login_failed' AND recorded_at >= {:since}`).
		Bind(dbx.Params{"since": day}).Row(&failedLogins); err != nil {
		return e.InternalServerError("Couldn't count failed logins.", err)
	}
	out.Tiles["failed_logins_24h"] = failedLogins
	for key, query := range map[string]string{
		"lockouts_7d":       `SELECT COUNT(*) FROM security_events WHERE event = 'login_lockout' AND recorded_at >= {:since}`,
		"role_changes_7d":   `SELECT COUNT(*) FROM security_events WHERE event = 'company_member_role_changed' AND recorded_at >= {:since}`,
		"api_key_events_7d": `SELECT COUNT(*) FROM ll_audit_rows WHERE action IN ('api_key.created', 'api_key.revoked') AND occurred_at >= {:since}`,
	} {
		var count int
		if err := s.app.DB().NewQuery(query).Bind(dbx.Params{"since": week}).Row(&count); err != nil {
			return e.InternalServerError("Couldn't count security events.", err)
		}
		out.Tiles[key] = count
	}

	start := now.AddDate(0, 0, -13).Truncate(24 * time.Hour)
	for i := 13; i >= 0; i-- {
		out.Trend[now.AddDate(0, 0, -i).Format("2006-01-02")] = 0
	}
	var trendRows []struct {
		Recorded string `db:"recorded_at"`
	}
	if err := s.app.DB().NewQuery(`SELECT recorded_at FROM security_events WHERE event = 'login_failed' AND recorded_at >= {:since}`).
		Bind(dbx.Params{"since": start}).All(&trendRows); err != nil {
		return e.InternalServerError("Couldn't load the failed-login trend.", err)
	}
	for _, row := range trendRows {
		if len(row.Recorded) >= 10 {
			dayKey := row.Recorded[:10]
			if _, ok := out.Trend[dayKey]; ok {
				out.Trend[dayKey]++
			}
		}
	}
	anomalies, err := s.securityAnomalies(now, day)
	if err != nil {
		return e.InternalServerError("Couldn't scan security anomalies.", err)
	}
	out.Anomalies = anomalies

	q := strings.TrimSpace(e.Request.URL.Query().Get("q"))
	event := strings.TrimSpace(e.Request.URL.Query().Get("event"))
	companyID := strings.TrimSpace(e.Request.URL.Query().Get("company"))
	page, _ := strconv.Atoi(e.Request.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	where := "1 = 1"
	params := dbx.Params{}
	if event != "" {
		where += " AND s.event = {:event}"
		params["event"] = event
	}
	if companyID != "" {
		where += " AND s.company = {:company}"
		params["company"] = companyID
	}
	if q != "" {
		where += " AND (s.ip_address LIKE {:like} OR s.attempted_email LIKE {:like} OR u.email LIKE {:like})"
		params["like"] = "%" + q + "%"
	}
	if err := s.app.DB().NewQuery(`
		SELECT COUNT(*) FROM security_events s
		LEFT JOIN users u ON u.id = s.user
		WHERE ` + where).Bind(params).Row(&out.Total); err != nil {
		return e.InternalServerError("Couldn't count the security log.", err)
	}
	var rows []struct {
		ID        string `db:"id"`
		Recorded  string `db:"recorded_at"`
		Event     string `db:"event"`
		UserEmail string `db:"user_email"`
		Attempted string `db:"attempted_email"`
		Company   string `db:"company_name"`
		CompanyID string `db:"company_id"`
		IP        string `db:"ip_address"`
	}
	offset := (page - 1) * securityPerPage
	params["limit"] = securityPerPage
	params["offset"] = offset
	if err := s.app.DB().NewQuery(`
		SELECT s.id AS id, s.recorded_at AS recorded_at, s.event AS event,
		       COALESCE(u.email, '') AS user_email, s.attempted_email AS attempted_email,
		       COALESCE(c.name, '') AS company_name, COALESCE(s.company, '') AS company_id,
		       COALESCE(s.ip_address, '') AS ip_address
		FROM security_events s
		LEFT JOIN users u ON u.id = s.user
		LEFT JOIN companies c ON c.id = s.company
		WHERE ` + where + `
		ORDER BY s.recorded_at DESC, s.id DESC
		LIMIT {:limit} OFFSET {:offset}`).Bind(params).All(&rows); err != nil {
		return e.InternalServerError("Couldn't load the security log.", err)
	}
	for _, row := range rows {
		who := row.UserEmail
		if who == "" {
			who = row.Attempted
		}
		out.Logs = append(out.Logs, securityRow{
			ID: row.ID, Recorded: row.Recorded, Event: row.Event, Who: who,
			Company: row.Company, CompanyID: row.CompanyID, IP: row.IP,
		})
	}
	out.Page, out.PerPage = page, securityPerPage

	var events []struct {
		Event string `db:"event"`
	}
	if err := s.app.DB().NewQuery(`SELECT DISTINCT event FROM security_events ORDER BY event`).All(&events); err != nil {
		return e.InternalServerError("Couldn't load security event types.", err)
	}
	for _, item := range events {
		out.Events = append(out.Events, item.Event)
	}
	var companies []struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	if err := s.app.DB().NewQuery(`SELECT id, name FROM companies ORDER BY name`).All(&companies); err != nil {
		return e.InternalServerError("Couldn't load companies.", err)
	}
	for _, company := range companies {
		out.Companies = append(out.Companies, map[string]string{"id": company.ID, "name": company.Name})
	}
	return e.JSON(http.StatusOK, out)
}

func (s *Service) securityAnomalies(now, since time.Time) ([]string, error) {
	const threshold = 10
	var out []string
	var spikes []struct {
		IP   string `db:"ip_address"`
		Hits int    `db:"hits"`
	}
	if err := s.app.DB().NewQuery(`
		SELECT ip_address, COUNT(*) AS hits FROM security_events
		WHERE event = 'login_failed' AND recorded_at >= {:since} AND ip_address != ''
		GROUP BY ip_address HAVING COUNT(*) >= {:threshold}
		ORDER BY ip_address`).Bind(dbx.Params{"since": since, "threshold": threshold}).All(&spikes); err != nil {
		return nil, err
	}
	for _, spike := range spikes {
		out = append(out, fmt.Sprintf("Failed-login spike from %s: %d attempts in window.", spike.IP, spike.Hits))
	}
	var emails []struct {
		Email string `db:"email"`
		Hits  int    `db:"hits"`
		IPs   int    `db:"ips"`
	}
	if err := s.app.DB().NewQuery(`
		SELECT lower(attempted_email) AS email, COUNT(*) AS hits, COUNT(DISTINCT ip_address) AS ips
		FROM security_events
		WHERE event = 'login_failed' AND recorded_at >= {:since} AND attempted_email != ''
		GROUP BY lower(attempted_email) HAVING COUNT(*) >= {:threshold}
		ORDER BY email`).Bind(dbx.Params{"since": since, "threshold": threshold}).All(&emails); err != nil {
		return nil, err
	}
	for _, email := range emails {
		out = append(out, fmt.Sprintf("Failed-login spike for %s: %d attempts from %d IP address(es) in window.", email.Email, email.Hits, email.IPs))
	}
	var lockouts int
	if err := s.app.DB().NewQuery(`SELECT COUNT(*) FROM security_events WHERE event = 'login_lockout' AND recorded_at >= {:since}`).
		Bind(dbx.Params{"since": since}).Row(&lockouts); err != nil {
		return nil, err
	}
	if lockouts > 0 {
		out = append(out, fmt.Sprintf("%d account lockout(s) in window.", lockouts))
	}
	var revocations int
	if err := s.app.DB().NewQuery(`SELECT COUNT(*) FROM ll_audit_rows WHERE action = 'api_key.revoked' AND occurred_at >= {:since}`).
		Bind(dbx.Params{"since": since}).Row(&revocations); err != nil {
		return nil, err
	}
	if revocations >= 5 {
		out = append(out, fmt.Sprintf("API-key revocation burst: %d keys revoked in window.", revocations))
	}
	var escalations int
	if err := s.app.DB().NewQuery(`
		SELECT COUNT(*) FROM security_events
		WHERE event = 'company_member_role_changed' AND recorded_at >= {:since}
		  AND json_extract(metadata, '$.to_role') IN ('owner', 'admin')
		  AND json_extract(metadata, '$.from_role') IN ('accountant', 'custom')
	`).Bind(dbx.Params{"since": since}).Row(&escalations); err != nil {
		return nil, err
	}
	if escalations > 0 {
		out = append(out, fmt.Sprintf("%d privilege escalation(s) in window.", escalations))
	}
	_ = now
	return out, nil
}
