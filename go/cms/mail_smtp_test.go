package cms

import (
	"bufio"
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.laravel.com/mail"
)

// On port 587 the transport upgrades with STARTTLS before it logs in, so
// the password never crosses the wire in the clear.
func TestSMTPLogsInOnlyAfterSTARTTLS(t *testing.T) {
	certs := httptest.NewTLSServer(http.NotFoundHandler())
	defer certs.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	authOverTLS := make(chan bool, 1)
	go fakeSTARTTLSServer(ln, certs.TLS.Certificates[0], authOverTLS)

	_, port, _ := net.SplitHostPort(ln.Addr().String())
	transport := &smtpTransport{host: "127.0.0.1", port: port, username: "shop@example.test", password: "secret",
		tls: certs.Client().Transport.(*http.Transport).TLSClientConfig}
	email := &mail.Email{ID: "1", From: mail.Addr("shop@example.test"), To: []mail.Address{mail.Addr("buyer@example.test")}, Subject: "Hi", Text: "Hi"}
	if err := transport.Send(context.Background(), email); err != nil {
		t.Fatal(err)
	}
	if !<-authOverTLS {
		t.Fatal("AUTH was sent before STARTTLS")
	}
}

// fakeSTARTTLSServer serves one client and reports whether its AUTH came
// over TLS.
func fakeSTARTTLSServer(ln net.Listener, cert tls.Certificate, authOverTLS chan<- bool) {
	conn, err := ln.Accept()
	if err != nil {
		return
	}
	defer conn.Close()
	secure := false
	r := bufio.NewReader(conn)
	reply := func(s string) { conn.Write([]byte(s + "\r\n")) }
	reply("220 fake")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		switch verb := strings.ToUpper(strings.Fields(line)[0]); verb {
		case "EHLO":
			if secure {
				reply("250-fake\r\n250 AUTH PLAIN")
			} else {
				reply("250-fake\r\n250 STARTTLS")
			}
		case "STARTTLS":
			reply("220 go ahead")
			tlsConn := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{cert}})
			if tlsConn.Handshake() != nil {
				return
			}
			conn, r, secure = tlsConn, bufio.NewReader(tlsConn), true
		case "AUTH":
			authOverTLS <- secure
			reply("235 ok")
		case "DATA":
			reply("354 go")
			for {
				if l, err := r.ReadString('\n'); err != nil || l == ".\r\n" {
					break
				}
			}
			reply("250 queued")
		case "QUIT":
			reply("221 bye")

			return
		default:
			reply("250 ok")
		}
	}
}
