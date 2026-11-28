package maintenance

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/jobs"
)

func (s *Service) sendAlert(ctx context.Context, lease *jobs.Lease) error {
	var alert Alert
	if err := json.Unmarshal(lease.Work().Payload, &alert); err != nil {
		return jobs.ErrPermanent
	}
	return s.sendMail(ctx, lease, alert)
}

func (s *Service) sendMail(ctx context.Context, lease *jobs.Lease, alert Alert) error {
	if alert.Subject == "" || strings.ContainsAny(alert.Subject, "\r\n") {
		return jobs.ErrPermanent
	}
	settings := s.app.Settings()
	if !settings.SMTP.Enabled {
		return errors.New("SMTP is disabled")
	}
	from, err := mail.ParseAddress(settings.Meta.SenderAddress)
	if err != nil {
		return jobs.ErrPermanent
	}
	to, err := mail.ParseAddress(alert.Recipient)
	if err != nil {
		return jobs.ErrPermanent
	}
	from.Name = settings.Meta.SenderName
	message := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n%s\r\n",
		from.String(), to.String(), mime.QEncoding.Encode("utf-8", alert.Subject), alert.Text)

	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	client, closeClient, err := connectSMTP(ctx, settings.SMTP)
	if err != nil {
		return err
	}
	defer closeClient()
	if err := client.Mail(from.Address); err != nil {
		return err
	}
	if err := client.Rcpt(to.Address); err != nil {
		return err
	}
	data, err := client.Data()
	if err != nil {
		return err
	}
	// Persist the attempt before writing the message. If acknowledgement
	// is lost after DATA, the receiver may already have accepted it.
	if err := lease.BeginDelivery(); err != nil {
		return err
	}
	if _, err := data.Write([]byte(message)); err != nil {
		return err
	}
	if err := data.Close(); err != nil {
		return err
	}
	return lease.RecordDelivery("smtp-accepted")
}

func connectSMTP(ctx context.Context, cfg core.SMTPConfig) (*smtp.Client, func(), error) {
	address := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	dialer := &net.Dialer{}
	var conn net.Conn
	var err error
	tlsConfig := &tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12}
	if cfg.TLS {
		conn, err = (&tls.Dialer{NetDialer: dialer, Config: tlsConfig}).DialContext(ctx, "tcp", address)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", address)
	}
	if err != nil {
		return nil, nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	closeConn := func() {
		stop()
		_ = conn.Close()
	}
	client, err := smtp.NewClient(conn, cfg.Host)
	if err != nil {
		closeConn()
		return nil, nil, err
	}
	if err := configureSMTP(client, cfg, tlsConfig); err != nil {
		closeConn()
		return nil, nil, err
	}
	return client, closeConn, nil
}

func configureSMTP(client *smtp.Client, cfg core.SMTPConfig, tlsConfig *tls.Config) error {
	if cfg.LocalName != "" {
		if err := client.Hello(cfg.LocalName); err != nil {
			return err
		}
	}
	if offered, _ := client.Extension("STARTTLS"); !cfg.TLS && offered {
		if err := client.StartTLS(tlsConfig); err != nil {
			return err
		}
	}
	if cfg.Username == "" && cfg.Password == "" {
		return nil
	}
	var auth smtp.Auth = smtp.PlainAuth("", cfg.Username, cfg.Password, cfg.Host)
	if cfg.AuthMethod == "LOGIN" {
		auth = smtpLogin{cfg.Username, cfg.Password}
	}
	return client.Auth(auth)
}

type smtpLogin struct {
	username, password string
}

func (a smtpLogin) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if !server.TLS {
		return "", nil, errors.New("SMTP LOGIN requires TLS")
	}
	return "LOGIN", nil, nil
}

func (a smtpLogin) Next(challenge []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	switch strings.ToLower(strings.TrimSpace(string(challenge))) {
	case "username:":
		return []byte(a.username), nil
	case "password:":
		return []byte(a.password), nil
	default:
		return nil, errors.New("unexpected SMTP LOGIN challenge")
	}
}
