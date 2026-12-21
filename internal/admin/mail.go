package admin

import (
	"errors"
	"net/http"
	"net/mail"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/mailer"

	"github.com/compdani/lineledger/internal/ops"
)

// smtpSettingFields are the ops setting keys this page can change. When an
// environment variable controls one of them the dashboard must not overwrite
// or forget it; the variable wins on the next restart anyway.
var smtpSettingFields = []string{
	ops.FieldSMTPEnabled,
	ops.FieldSMTPHost,
	ops.FieldSMTPPort,
	ops.FieldSMTPUsername,
	ops.FieldSMTPPassword,
	ops.FieldSMTPTLS,
}

// mailEnvironment returns the env-applied configuration and the fields the
// environment locks.
func (s *Service) mailEnvironment() (ops.Config, map[string]string, error) {
	base, err := ops.ConfigFromSettings(s.app)
	if err != nil {
		return ops.Config{}, nil, err
	}
	return ops.OverlayEnv(base, s.opts.LookupEnv)
}

func envLockedError(e *core.RequestEvent, locked map[string]string, fields []string) error {
	vars := make([]string, 0, len(fields))
	seen := map[string]bool{}
	for _, field := range fields {
		if name := locked[field]; name != "" && !seen[name] {
			seen[name] = true
			vars = append(vars, name)
		}
	}
	sort.Strings(vars)
	return e.JSON(http.StatusConflict, map[string]any{
		"message":  "Some mail settings are controlled by environment variables and cannot be changed here.",
		"code":     "mail_env_locked",
		"env_vars": vars,
	})
}

var errInvalidSMTPHost = errors.New("invalid SMTP host")

// normalizeSMTPHost validates an SMTP hostname or IP literal. Production
// refuses loopback, unspecified, link-local and private addresses so an
// operator console cannot be used to probe the internal network.
func normalizeSMTPHost(raw string, production bool) (string, error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	value = strings.TrimSuffix(value, ".")
	if value == "" || len(value) > 253 {
		return "", errInvalidSMTPHost
	}
	for _, r := range value {
		if r <= ' ' || r == 127 || r > 126 {
			return "", errInvalidSMTPHost
		}
	}
	if addr, err := netip.ParseAddr(strings.TrimSuffix(strings.TrimPrefix(value, "["), "]")); err == nil {
		if addr.Zone() != "" {
			return "", errInvalidSMTPHost
		}
		addr = addr.Unmap()
		if production && (addr.IsLoopback() || addr.IsUnspecified() || addr.IsLinkLocalUnicast() ||
			addr.IsLinkLocalMulticast() || addr.IsInterfaceLocalMulticast() || addr.IsMulticast() || addr.IsPrivate()) {
			return "", errInvalidSMTPHost
		}
		return addr.String(), nil
	}
	for _, label := range strings.Split(value, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", errInvalidSMTPHost
		}
		for _, r := range label {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
				continue
			}
			return "", errInvalidSMTPHost
		}
	}
	if production && (value == "localhost" || strings.HasSuffix(value, ".localhost")) {
		return "", errInvalidSMTPHost
	}
	return value, nil
}

type mailSettingsResponse struct {
	Configured  bool   `json:"configured"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Username    string `json:"username"`
	HasPassword bool   `json:"has_password"`
	FromAddress string `json:"from_address"`
	FromName    string `json:"from_name"`
	TLS         bool   `json:"tls"`
	Status      string `json:"status"`
}

func (s *Service) mailSettings() mailSettingsResponse {
	settings := s.app.Settings()
	out := mailSettingsResponse{
		Host:        settings.SMTP.Host,
		Port:        settings.SMTP.Port,
		Username:    settings.SMTP.Username,
		HasPassword: settings.SMTP.Password != "",
		FromAddress: settings.Meta.SenderAddress,
		FromName:    settings.Meta.SenderName,
		TLS:         settings.SMTP.TLS,
	}
	out.Configured = out.Host != "" && settings.SMTP.Enabled && validAddress(out.FromAddress)
	switch {
	case out.Configured:
		out.Status = "saved"
	case out.Host != "":
		out.Status = "disabled"
	default:
		out.Status = "unconfigured"
	}
	return out
}

func (s *Service) mailConfigured() bool { return s.mailSettings().Configured }

func validAddress(value string) bool {
	value = strings.TrimSpace(value)
	parsed, err := mail.ParseAddress(value)
	return err == nil && parsed.Address == value && utf8.RuneCountInString(value) <= 255
}

func (s *Service) handleGetMail(e *core.RequestEvent) error {
	if _, err := s.authorize(e); err != nil {
		return err
	}
	return e.JSON(http.StatusOK, s.mailSettings())
}

func (s *Service) handleSaveMail(e *core.RequestEvent) error {
	call, err := s.authorize(e)
	if err != nil {
		return err
	}
	var body struct {
		Host        string `json:"host"`
		Port        any    `json:"port"`
		Username    string `json:"username"`
		Password    string `json:"password"`
		FromAddress string `json:"from_address"`
		FromName    string `json:"from_name"`
		TLS         *bool  `json:"tls"`
	}
	if err := decodeStrictJSON(e, &body); err != nil {
		return err
	}
	envCfg, locked, err := s.mailEnvironment()
	if err != nil {
		return e.InternalServerError("Couldn't read the mail settings.", err)
	}
	production := envCfg.Environment == ops.EnvironmentProduction
	fields := map[string][]string{}
	host, ok := textField(body.Host, 255, true)
	if !ok || hasControl(host) {
		fields["host"] = []string{"The SMTP server is required."}
	} else if normalized, hostErr := normalizeSMTPHost(host, production); hostErr != nil {
		if production {
			fields["host"] = []string{"Enter a valid public SMTP server hostname."}
		} else {
			fields["host"] = []string{"Enter a valid SMTP server hostname."}
		}
	} else {
		host = normalized
	}
	port := 0
	switch value := body.Port.(type) {
	case float64:
		if value >= 1 && value <= 65535 && value == float64(int(value)) {
			port = int(value)
		}
	case string:
		port, _ = strconv.Atoi(strings.TrimSpace(value))
	default:
		port = 0
	}
	if port < 1 || port > 65535 {
		fields["port"] = []string{"The port must be between 1 and 65535."}
	}
	fromAddress := strings.TrimSpace(body.FromAddress)
	if !validAddress(fromAddress) {
		fields["from_address"] = []string{"The send-from address must be a valid email address."}
	}
	username, ok := textField(body.Username, 255, false)
	if !ok || hasControl(username) {
		fields["username"] = []string{"The username may not contain control characters."}
	}
	if utf8.RuneCountInString(body.Password) > 255 || strings.ContainsAny(body.Password, "\r\n") {
		fields["password"] = []string{"Use at most 255 characters and no line breaks."}
	}
	fromName, ok := textField(body.FromName, 255, true)
	if !ok || hasControl(fromName) {
		fields["from_name"] = []string{"The send-from name is required."}
	}
	if len(fields) != 0 {
		return validationError(e, fields)
	}
	settings, err := s.app.Settings().Clone()
	if err != nil {
		return e.InternalServerError("Couldn't read the mail settings.", err)
	}
	newTLS := settings.SMTP.TLS
	if body.TLS != nil {
		newTLS = *body.TLS
	}
	// Reject changes to env-locked fields. Resubmitting the env-provided
	// value unchanged is allowed so the form can save the unlocked fields.
	var conflicts []string
	if locked[ops.FieldSMTPEnabled] != "" && !envCfg.SMTP.Enabled {
		conflicts = append(conflicts, ops.FieldSMTPEnabled)
	}
	if locked[ops.FieldSMTPHost] != "" && !strings.EqualFold(strings.TrimSuffix(strings.TrimSpace(envCfg.SMTP.Host), "."), host) {
		conflicts = append(conflicts, ops.FieldSMTPHost)
	}
	if locked[ops.FieldSMTPPort] != "" && envCfg.SMTP.Port != port {
		conflicts = append(conflicts, ops.FieldSMTPPort)
	}
	if locked[ops.FieldSMTPUsername] != "" && envCfg.SMTP.Username != username {
		conflicts = append(conflicts, ops.FieldSMTPUsername)
	}
	if locked[ops.FieldSMTPPassword] != "" && body.Password != "" {
		conflicts = append(conflicts, ops.FieldSMTPPassword)
	}
	if locked[ops.FieldSMTPTLS] != "" && envCfg.SMTP.TLS != newTLS {
		conflicts = append(conflicts, ops.FieldSMTPTLS)
	}
	if len(conflicts) != 0 {
		return envLockedError(e, locked, conflicts)
	}
	// A saved password belongs to one relay login. Moving it to another
	// server, port, TLS mode or username would hand the secret to a
	// destination the operator never entered it for.
	destinationChanged := !strings.EqualFold(settings.SMTP.Host, host) ||
		settings.SMTP.Port != port ||
		settings.SMTP.TLS != newTLS ||
		settings.SMTP.Username != username
	if (destinationChanged || username == "") && locked[ops.FieldSMTPPassword] == "" {
		settings.SMTP.Password = ""
	}
	settings.SMTP.Enabled = true
	settings.SMTP.Host = host
	settings.SMTP.Port = port
	settings.SMTP.Username = username
	if body.Password != "" {
		settings.SMTP.Password = body.Password
	}
	settings.SMTP.TLS = newTLS
	settings.Meta.SenderAddress = fromAddress
	settings.Meta.SenderName = fromName
	if err := s.app.Save(settings); err != nil {
		return e.InternalServerError("Couldn't save the mail settings.", err)
	}
	if err := s.recordAdminEvent(e, "mail_settings_updated", "", "", call.user.Email(), map[string]any{
		"actor":        call.user.Email(),
		"host":         host,
		"port":         port,
		"from_address": fromAddress,
	}); err != nil {
		return e.InternalServerError("Mail settings were saved but the audit event could not be written.", err)
	}
	return e.JSON(http.StatusOK, s.mailSettings())
}

func (s *Service) handleTestMail(e *core.RequestEvent) error {
	call, err := s.authorize(e)
	if err != nil {
		return err
	}
	if !s.mailConfigured() {
		return e.JSON(http.StatusUnprocessableEntity, map[string]any{
			"message": "Email isn't set up yet, so a test message cannot be delivered.",
			"code":    "mail_unconfigured",
		})
	}
	settings := s.app.Settings()
	if err := s.app.NewMailClient().Send(&mailer.Message{
		From:    mail.Address{Name: settings.Meta.SenderName, Address: settings.Meta.SenderAddress},
		To:      []mail.Address{{Address: call.user.Email()}},
		Subject: "Juniper Tally test email",
		Text:    "This is a test message from Juniper Tally. If you can read it, outgoing email works.",
	}); err != nil {
		s.app.Logger().Warn("admin test email failed", "error", err)
		return e.JSON(http.StatusBadGateway, map[string]any{
			"message": "The test email could not be sent.",
			"code":    "mail_send_failed",
		})
	}
	return e.JSON(http.StatusOK, map[string]any{"sent": true, "to": call.user.Email()})
}

func (s *Service) handleForgetMail(e *core.RequestEvent) error {
	call, err := s.authorize(e)
	if err != nil {
		return err
	}
	_, locked, err := s.mailEnvironment()
	if err != nil {
		return e.InternalServerError("Couldn't read the mail settings.", err)
	}
	var conflicts []string
	for _, field := range smtpSettingFields {
		if locked[field] != "" {
			conflicts = append(conflicts, field)
		}
	}
	if len(conflicts) != 0 {
		return envLockedError(e, locked, conflicts)
	}
	settings, err := s.app.Settings().Clone()
	if err != nil {
		return e.InternalServerError("Couldn't read the mail settings.", err)
	}
	settings.SMTP.Enabled = false
	settings.SMTP.Host = ""
	settings.SMTP.Port = 0
	settings.SMTP.Username = ""
	settings.SMTP.Password = ""
	if err := s.app.Save(settings); err != nil {
		return e.InternalServerError("Couldn't remove the mail settings.", err)
	}
	if err := s.recordAdminEvent(e, "mail_settings_updated", "", "", call.user.Email(), map[string]any{
		"actor":  call.user.Email(),
		"action": "forgotten",
	}); err != nil {
		return e.InternalServerError("Mail settings were removed but the audit event could not be written.", err)
	}
	return e.JSON(http.StatusOK, s.mailSettings())
}
