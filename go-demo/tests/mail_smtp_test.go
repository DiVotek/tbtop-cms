package tests

import (
	"bufio"
	"encoding/base64"
	"net"
	"strconv"
	"strings"
	"testing"

	"demo/bootstrap"
	"go.laravel.com/mail"
)

// smtpServer is a plain SMTP server on 127.0.0.1 that keeps what one
// client sent: the AUTH PLAIN credentials, the envelope and the data.
type smtpServer struct {
	addr     *net.TCPAddr
	auth     string
	from     string
	rcpt     []string
	data     string
	finished chan struct{}
}

func startSMTP(t *testing.T) *smtpServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	s := &smtpServer{addr: ln.Addr().(*net.TCPAddr), finished: make(chan struct{})}
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		defer close(s.finished)
		r, w := bufio.NewReader(conn), conn
		reply := func(lines ...string) { w.Write([]byte(strings.Join(lines, "\r\n") + "\r\n")) }
		reply("220 fake ESMTP")
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			verb := strings.ToUpper(strings.SplitN(line, " ", 2)[0])
			switch {
			case verb == "EHLO":
				reply("250-fake", "250 AUTH PLAIN")
			case strings.HasPrefix(line, "AUTH PLAIN "):
				raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(line, "AUTH PLAIN "))
				s.auth = string(raw)
				reply("235 ok")
			case verb == "MAIL":
				s.from = line
				reply("250 ok")
			case verb == "RCPT":
				s.rcpt = append(s.rcpt, line)
				reply("250 ok")
			case verb == "DATA":
				reply("354 go")
				var b strings.Builder
				for {
					l, err := r.ReadString('\n')
					if err != nil || l == ".\r\n" {
						break
					}
					b.WriteString(l)
				}
				s.data = b.String()
				reply("250 queued")
			case verb == "QUIT":
				reply("221 bye")

				return
			default:
				reply("250 ok")
			}
		}
	}()

	return s
}

// MAIL_MAILER=smtp, which laravel-go has no mailer for, sends through the
// cms's: Laravel's MAIL_* keys pick the server and the login, every
// address is in the envelope and the BCC is not in the headers.
func TestMailGoesThroughTheSMTPMailer(t *testing.T) {
	server := startSMTP(t)
	client := newTestClient(t, bootstrap.OptionsWith(nil, nil), testEnv(t,
		"MAIL_MAILER", "smtp", "MAIL_HOST", "127.0.0.1", "MAIL_PORT", strconv.Itoa(server.addr.Port),
		"MAIL_USERNAME", "shop@example.test", "MAIL_PASSWORD", "app-password",
		"MAIL_FROM_ADDRESS", "shop@example.test",
	))

	err := mail.To(mail.Addr("buyer@example.test")).BCC(mail.Addr("ops@example.test")).
		Send(client.Context(), mail.Message{Subject: "Order 42", Text: "Thanks for your order."})
	if err != nil {
		t.Fatal(err)
	}
	<-server.finished

	if server.auth != "\x00shop@example.test\x00app-password" {
		t.Errorf("auth = %q", server.auth)
	}
	if server.from != "MAIL FROM:<shop@example.test>" {
		t.Errorf("from = %q", server.from)
	}
	if got := strings.Join(server.rcpt, ", "); got != "RCPT TO:<buyer@example.test>, RCPT TO:<ops@example.test>" {
		t.Errorf("rcpt = %s", got)
	}
	for _, want := range []string{"Subject: Order 42", "To: buyer@example.test", "Thanks for your order."} {
		if !strings.Contains(server.data, want) {
			t.Errorf("data lacks %q:\n%s", want, server.data)
		}
	}
	if strings.Contains(server.data, "ops@example.test") {
		t.Errorf("the BCC address is in the data:\n%s", server.data)
	}
}
