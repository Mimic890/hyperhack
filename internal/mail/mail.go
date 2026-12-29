// Package mail sends transactional email over SMTP with STARTTLS (or TLS on port 465).
package mail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

// Config describes the outgoing SMTP server. From is the From header,
// e.g. "Blog <no-reply@example.com>".
type Config struct {
	Host     string
	Port     int
	TLSName  string // certificate and EHLO name; empty means Host
	User     string
	Password string
	From     string
}

// Mailer sends plain-text UTF-8 messages. It is safe for concurrent use.
type Mailer struct {
	cfg       Config
	tlsConfig *tls.Config // tests only; nil means a default TLS config
	timeout   time.Duration
}

// New returns a Mailer for cfg.
func New(cfg Config) *Mailer { return &Mailer{cfg: cfg, timeout: 30 * time.Second} }

// Send delivers one plain-text message. The whole exchange must finish within ctx.
func (m *Mailer) Send(ctx context.Context, to, subject, body string) error {
	rcpt, err := mail.ParseAddress(to)
	if err != nil {
		return fmt.Errorf("mail: bad recipient: %w", err)
	}
	from, err := mail.ParseAddress(m.cfg.From)
	if err != nil {
		return fmt.Errorf("mail: bad sender: %w", err)
	}
	msg := buildMessage(m.cfg.From, rcpt.Address, subject, body, time.Now(), messageID(from.Address))
	if err := m.deliver(ctx, from.Address, rcpt.Address, msg); err != nil {
		return fmt.Errorf("mail: %w", err)
	}
	return nil
}

// buildMessage lays out the headers and the CRLF body of a plain-text message.
func buildMessage(from, to, subject, body string, date time.Time, msgID string) []byte {
	var b bytes.Buffer
	b.WriteString("From: " + from + "\r\n")
	b.WriteString("To: " + to + "\r\n")
	b.WriteString("Subject: " + mime.QEncoding.Encode("UTF-8", subject) + "\r\n")
	b.WriteString("Date: " + date.UTC().Format("Mon, 02 Jan 2006 15:04:05 +0000") + "\r\n")
	b.WriteString("Message-ID: <" + msgID + ">\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\r\n")
	b.WriteString("Auto-Submitted: auto-generated\r\n")
	b.WriteString("\r\n")
	body = strings.ReplaceAll(body, "\r\n", "\n")
	for _, line := range strings.Split(body, "\n") {
		b.WriteString(line)
		b.WriteString("\r\n")
	}
	return b.Bytes()
}

func messageID(from string) string {
	domain := "localhost"
	if i := strings.LastIndexByte(from, '@'); i >= 0 && i+1 < len(from) {
		domain = from[i+1:]
	}
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b) + "." + strconv.FormatInt(time.Now().UnixNano(), 36) + "@" + domain
}

func (m *Mailer) deliver(ctx context.Context, from, to string, msg []byte) error {
	name := m.cfg.TLSName
	if name == "" {
		name = m.cfg.Host
	}
	tlsCfg := m.tlsConfig
	if tlsCfg == nil {
		tlsCfg = &tls.Config{ServerName: name, MinVersion: tls.VersionTLS12}
	}
	addr := net.JoinHostPort(m.cfg.Host, strconv.Itoa(m.cfg.Port))
	d := &net.Dialer{Timeout: 10 * time.Second}
	var conn net.Conn
	var err error
	if m.cfg.Port == 465 { // implicit TLS
		conn, err = tls.DialWithDialer(d, "tcp", addr, tlsCfg)
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	deadline := time.Now().Add(m.timeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = conn.SetDeadline(deadline)
	c, err := smtp.NewClient(conn, name)
	if err != nil {
		_ = conn.Close()
		return err
	}
	defer func() { _ = c.Close() }()
	if m.cfg.Port != 465 {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return errors.New("smtp server does not offer STARTTLS")
		}
		if err := c.StartTLS(tlsCfg); err != nil {
			return err
		}
	}
	if m.cfg.User != "" {
		if err := c.Auth(smtp.PlainAuth("", m.cfg.User, m.cfg.Password, name)); err != nil {
			return err
		}
	}
	if err := c.Mail(from); err != nil {
		return err
	}
	if err := c.Rcpt(to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}
