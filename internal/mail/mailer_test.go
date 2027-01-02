package mail

import (
	"bufio"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeSMTPServer speaks just enough SMTP to capture one message body.
func fakeSMTPServer(t *testing.T) (port int, received *string, stored chan struct{}) {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	var data string
	received = &data
	stored = make(chan struct{})

	go func() {
		defer ln.Close()

		conn, err := ln.Accept()
		if err != nil {
			return
		}

		defer conn.Close()

		r := bufio.NewReader(conn)
		w := bufio.NewWriter(conn)
		reply := func(s string) {
			_, _ = w.WriteString(s + "\r\n")
			_ = w.Flush()
		}

		reply("220 fake ESMTP")

		inData := false
		var body strings.Builder

		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}

			trimmed := strings.TrimRight(line, "\r\n")

			if inData {
				if trimmed == "." {
					data = body.String()
					close(stored)
					reply("250 OK")
					inData = false
					continue
				}

				body.WriteString(line)
				continue
			}

			upper := strings.ToUpper(trimmed)

			switch {
			case strings.HasPrefix(upper, "EHLO"),
				strings.HasPrefix(upper, "HELO"):
				reply("250-fake")
				reply("250 HELP")
			case strings.HasPrefix(upper, "MAIL FROM"),
				strings.HasPrefix(upper, "RCPT TO"):
				reply("250 OK")
			case upper == "DATA":
				reply("354 End data")
				inData = true
			case upper == "QUIT":
				reply("221 Bye")
				return
			case upper == "RSET":
				reply("250 OK")
			default:
				reply("502 unimplemented")
			}
		}
	}()

	t.Cleanup(func() { ln.Close() })

	return ln.Addr().(*net.TCPAddr).Port, received, stored
}

func TestMailerDisabled(t *testing.T) {
	m := NewMailer(Config{Enabled: false})
	require.NotNil(t, m)
	assert.ErrorIs(t,
		m.Send(Mail{To: "a@b.c", Subject: "s", TextBody: "b"}), ErrDisabled)
}

func TestMailerRequiresRecipient(t *testing.T) {
	m := NewMailer(Config{Enabled: true, Host: "127.0.0.1", Port: 1,
		From: "noreply@example.com"})
	assert.Error(t, m.Send(Mail{Subject: "s", TextBody: "b"}))
}

func TestSMTPMailerSends(t *testing.T) {
	port, received, stored := fakeSMTPServer(t)

	m := NewMailer(Config{Enabled: true, Host: "127.0.0.1", Port: port,
		From: "noreply@example.com"})
	require.NoError(t, m.Send(Mail{To: "guest@example.com",
		Subject: "Invite", TextBody: "hello token"}))

	select {
	case <-stored:
	case <-time.After(10 * time.Second):
		t.Fatal("no mail received")
	}

	assert.Contains(t, *received, "Subject: Invite")
	assert.Contains(t, *received, "hello token")
	assert.Contains(t, *received, "guest@example.com")
}

func TestSMTPMailerTLSMismatchFails(t *testing.T) {
	port, _, _ := fakeSMTPServer(t)

	m := NewMailer(Config{Enabled: true, Host: "127.0.0.1", Port: port,
		From: "noreply@example.com", UseTLS: true})
	assert.Error(t, m.Send(Mail{To: "guest@example.com",
		Subject: "Invite", TextBody: "hello"}))
}
