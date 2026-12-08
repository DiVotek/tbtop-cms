package cms

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"strings"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/mail"
)

/* laravel-go v0.2.0 ships the log, resend, ses and failover mailers but no
smtp one, so MAIL_MAILER=smtp stops the app at start. Until it has one, the
cms registers an "smtp" mailer read from Laravel's own env keys:

	MAIL_MAILER=smtp
	MAIL_HOST=smtp.gmail.com
	MAIL_PORT=587           # STARTTLS; 465 (or MAIL_SCHEME=smtps) is TLS from the first byte
	MAIL_USERNAME=shop@gmail.com
	MAIL_PASSWORD=abcdefghijklmnop
	MAIL_FROM_ADDRESS=shop@gmail.com

On a plain connection it upgrades with STARTTLS whenever the server offers
it, as Laravel's (Symfony's) smtp mailer does, and it never sends the
password unencrypted to a host other than localhost. A host's own "smtp" in
laravel.Options.Mailers replaces this one. */

// smtpTimeout bounds a send whose ctx has no deadline.
const smtpTimeout = 30 * time.Second

// smtpTransport delivers an email's MIME form to an SMTP server.
type smtpTransport struct {
	host, port         string
	username, password string
	implicitTLS        bool
	// ehlo is the name the transport greets the server with; "" is localhost.
	ehlo string
	// tls is the TLS config for a host whose certificate the system does
	// not trust (tests); nil verifies against the system roots.
	tls *tls.Config
}

// newSMTPTransport reads the transport from Laravel's MAIL_* env keys.
func newSMTPTransport(env *config.Env) *smtpTransport {
	port := env.String("MAIL_PORT", "587")
	scheme := strings.ToLower(env.String("MAIL_SCHEME", ""))

	return &smtpTransport{
		host:        env.String("MAIL_HOST", "127.0.0.1"),
		port:        port,
		username:    env.String("MAIL_USERNAME", ""),
		password:    env.String("MAIL_PASSWORD", ""),
		implicitTLS: scheme == "smtps" || (scheme == "" && port == "465"),
		ehlo:        env.String("MAIL_EHLO_DOMAIN", ""),
	}
}

// Send delivers email to its To, CC and BCC addresses.
func (t *smtpTransport) Send(ctx context.Context, email *mail.Email) error {
	raw, err := email.MIME(ctx)
	if err != nil {
		return err
	}
	client, err := t.dial(ctx)
	if err != nil {
		return fmt.Errorf("smtp %s: %w", t.address(), err)
	}
	defer client.Close()
	if err := t.deliver(client, email, raw); err != nil {
		return fmt.Errorf("smtp %s: %w", t.address(), err)
	}

	return client.Quit()
}

func (t *smtpTransport) address() string { return net.JoinHostPort(t.host, t.port) }

func (t *smtpTransport) tlsConfig() *tls.Config {
	c := &tls.Config{MinVersion: tls.VersionTLS12}
	if t.tls != nil {
		c = t.tls.Clone()
	}
	c.ServerName = t.host

	return c
}

// dial connects, says hello and secures the connection.
func (t *smtpTransport) dial(ctx context.Context) (*smtp.Client, error) {
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(smtpTimeout)
	}
	dialer := &net.Dialer{Deadline: deadline}
	var conn net.Conn
	var err error
	if t.implicitTLS {
		conn, err = (&tls.Dialer{NetDialer: dialer, Config: t.tlsConfig()}).DialContext(ctx, "tcp", t.address())
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", t.address())
	}
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(deadline)
	client, err := smtp.NewClient(conn, t.host)
	if err != nil {
		conn.Close()

		return nil, err
	}
	if err := client.Hello(cmp.Or(t.ehlo, "localhost")); err != nil {
		client.Close()

		return nil, err
	}
	if ok, _ := client.Extension("STARTTLS"); ok && !t.implicitTLS {
		if err := client.StartTLS(t.tlsConfig()); err != nil {
			client.Close()

			return nil, err
		}
	}

	return client, nil
}

// deliver authenticates and sends raw to the envelope.
func (t *smtpTransport) deliver(client *smtp.Client, email *mail.Email, raw []byte) error {
	if t.username != "" {
		if ok, _ := client.Extension("AUTH"); !ok {
			return errors.New("the server offers no AUTH, but MAIL_USERNAME is set")
		}
		if err := client.Auth(smtp.PlainAuth("", t.username, t.password, t.host)); err != nil {
			return err
		}
	}
	if err := client.Mail(email.From.Email); err != nil {
		return err
	}
	for _, list := range [][]mail.Address{email.To, email.CC, email.BCC} {
		for _, to := range list {
			if err := client.Rcpt(to.Email); err != nil {
				return err
			}
		}
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(raw); err != nil {
		w.Close()

		return err
	}

	return w.Close()
}
