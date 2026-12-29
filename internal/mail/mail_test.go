package mail

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"math/big"
	"mime"
	"net"
	"strings"
	"testing"
	"time"
)

func selfSigned(t *testing.T, host string) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: host}, DNSNames: []string{host},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pool
}

// fakeSMTP is a minimal STARTTLS SMTP server that records one message.
type fakeSMTP struct {
	user, pass, from, to, data string
	startTLSOffered            bool
}

func (f *fakeSMTP) serve(t *testing.T, ln net.Listener, cert tls.Certificate) {
	t.Helper()
	conn, err := ln.Accept()
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	r := bufio.NewReader(conn)
	write := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
	multi := func(lines ...string) {
		for _, s := range lines {
			write(s)
		}
	}
	write("220 fake ESMTP")
	tlsOn := false
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		upper := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(upper, "EHLO"):
			if !tlsOn && f.startTLSOffered {
				multi("250-fake", "250-STARTTLS", "250 AUTH PLAIN")
			} else {
				multi("250-fake", "250 AUTH PLAIN")
			}
		case upper == "STARTTLS":
			write("220 go ahead")
			tconn := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{cert}})
			if err := tconn.Handshake(); err != nil {
				return
			}
			conn = tconn
			r = bufio.NewReader(conn)
			tlsOn = true
		case strings.HasPrefix(upper, "AUTH PLAIN "):
			raw, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(line[len("AUTH PLAIN "):]))
			parts := strings.Split(string(raw), "\x00")
			if len(parts) == 3 {
				f.user, f.pass = parts[1], parts[2]
			}
			write("235 ok")
		case strings.HasPrefix(upper, "MAIL FROM:"):
			f.from = strings.Trim(line[len("MAIL FROM:"):], "<> ")
			write("250 ok")
		case strings.HasPrefix(upper, "RCPT TO:"):
			f.to = strings.Trim(line[len("RCPT TO:"):], "<> ")
			write("250 ok")
		case upper == "DATA":
			write("354 go")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			f.data = b.String()
			write("250 queued")
		case upper == "QUIT":
			write("221 bye")
			return
		default:
			write("250 ok")
		}
	}
}

func TestSendOverStartTLS(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	addr := ln.Addr().(*net.TCPAddr)
	cert, pool := selfSigned(t, "smtp.test")
	fake := &fakeSMTP{startTLSOffered: true}
	go fake.serve(t, ln, cert)

	m := New(Config{Host: "127.0.0.1", Port: addr.Port, TLSName: "smtp.test", User: "u", Password: "p", From: "Blog <no-reply@example.com>"})
	m.tlsConfig = &tls.Config{RootCAs: pool, ServerName: "smtp.test"}
	err = m.Send(context.Background(), "Ann <ann@example.com>", "Тема письма", "Привет!\nВторая строка.")
	if err != nil {
		t.Fatal(err)
	}
	if fake.user != "u" || fake.pass != "p" {
		t.Errorf("auth = %q %q", fake.user, fake.pass)
	}
	if fake.from != "no-reply@example.com" || fake.to != "ann@example.com" {
		t.Errorf("envelope = %q -> %q", fake.from, fake.to)
	}
	if !strings.Contains(fake.data, "From: Blog <no-reply@example.com>\r\n") || !strings.Contains(fake.data, "To: ann@example.com\r\n") ||
		!strings.Contains(fake.data, "Auto-Submitted: auto-generated\r\n") || !strings.Contains(fake.data, "Content-Type: text/plain; charset=utf-8\r\n") {
		t.Errorf("headers missing:\n%s", fake.data)
	}
	if !strings.Contains(fake.data, "\r\n\r\nПривет!\r\nВторая строка.\r\n") {
		t.Errorf("body:\n%s", fake.data)
	}
	subj := ""
	for _, l := range strings.Split(fake.data, "\r\n") {
		if s, ok := strings.CutPrefix(l, "Subject: "); ok {
			dec, err := (&mime.WordDecoder{}).DecodeHeader(s)
			if err != nil {
				t.Fatal(err)
			}
			subj = dec
		}
	}
	if subj != "Тема письма" {
		t.Errorf("subject = %q", subj)
	}
}

func TestNoStartTLSRefused(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	addr := ln.Addr().(*net.TCPAddr)
	fake := &fakeSMTP{startTLSOffered: false}
	go fake.serve(t, ln, tls.Certificate{})
	m := New(Config{Host: "127.0.0.1", Port: addr.Port, TLSName: "smtp.test", User: "u", Password: "p", From: "no-reply@example.com"})
	if err := m.Send(context.Background(), "ann@example.com", "s", "b"); err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("err = %v, want STARTTLS refusal", err)
	}
}

func TestBadRecipient(t *testing.T) {
	m := New(Config{Host: "127.0.0.1", Port: 1, From: "no-reply@example.com"})
	if err := m.Send(context.Background(), "not an address", "s", "b"); err == nil {
		t.Fatal("bad recipient accepted")
	}
}
