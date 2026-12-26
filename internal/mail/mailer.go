// Package mail sends plain-text mails through a configurable SMTP relay.
package mail

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net/smtp"
	"strings"
)

// ErrDisabled is returned when the mailer is disabled.
var ErrDisabled = errors.New("mail: mailer disabled")

// Mail is a plain-text message to a single recipient.
type Mail struct {
	To       string
	Subject  string
	TextBody string
}

// Configures the SMTP relay.
type Config struct {
	Enabled  bool
	Host     string
	Port     int
	Username string
	Password string
	From     string
	UseTLS   bool
}

// Mailer sends mails.
type Mailer interface {
	Send(Mail) error
}

type smtpMailer struct {
	cfg Config
}

// NewMailer returns a Mailer for cfg (disabled unless Enabled).
func NewMailer(cfg Config) Mailer {
	return &smtpMailer{cfg: cfg}
}

// Send delivers msg or returns ErrDisabled when the mailer is off.
func (m *smtpMailer) Send(msg Mail) error {
	if !m.cfg.Enabled {
		return ErrDisabled
	}

	to := strings.TrimSpace(msg.To)

	if to == "" {
		return errors.New("mail: recipient required")
	}

	from := strings.TrimSpace(m.cfg.From)

	if from == "" {
		return errors.New("mail: sender required")
	}

	body := "From: " + from + "\r\nTo: " + to + "\r\nSubject: " + msg.Subject + "\r\n\r\n" + msg.TextBody
	addr := fmt.Sprintf("%s:%d", m.cfg.Host, m.cfg.Port)

	if m.cfg.UseTLS {
		return m.sendTLS(addr, from, []string{to}, []byte(body))
	}

	var auth smtp.Auth

	if m.cfg.Username != "" {
		auth = smtp.PlainAuth("", m.cfg.Username, m.cfg.Password, m.cfg.Host)
	}

	return smtp.SendMail(addr, auth, from, []string{to}, []byte(body))
}

// sendTLS delivers msg over an implicit-TLS connection.
func (m *smtpMailer) sendTLS(addr, from string, to []string, msg []byte) error {
	conn, err := tls.Dial("tcp", addr, &tls.Config{ServerName: m.cfg.Host})

	if err != nil {
		return err
	}

	client, err := smtp.NewClient(conn, m.cfg.Host)

	if err != nil {
		conn.Close()
		return err
	}

	if err := client.Mail(from); err != nil {
		client.Close()
		return err
	}

	for _, rcpt := range to {
		if err := client.Rcpt(rcpt); err != nil {
			client.Close()
			return err
		}
	}

	w, err := client.Data()

	if err != nil {
		client.Close()
		return err
	}

	if _, err := w.Write(msg); err != nil {
		w.Close()
		client.Close()
		return err
	}

	if err := w.Close(); err != nil {
		client.Close()
		return err
	}

	return client.Quit()
}
