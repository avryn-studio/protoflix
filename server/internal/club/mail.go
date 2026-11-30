package club

import (
	"fmt"
	"io"
	"mime"
	"net"
	"net/smtp"
	"strings"
	"sync"
	"time"
)

// SMTP sends messages through an authenticated mail server: Klarvi's, on the same
// machine (ADR 0039, decision 2), with an account of the service's own. It only
// sends; it reads nothing of the mail server.
type SMTP struct {
	Addr     string // host:port, with STARTTLS
	User     string
	Password string
	From     string // the sender's address
}

// Send sends one plain-text message.
func (m SMTP) Send(to, subject, body string) error {
	host, _, err := net.SplitHostPort(m.Addr)
	if err != nil {
		return err
	}
	if strings.ContainsAny(to+subject+m.From, "\r\n") {
		return fmt.Errorf("club: a header with a line break")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "From: ProtoFlix <%s>\r\n", m.From)
	fmt.Fprintf(&b, "To: <%s>\r\n", to)
	fmt.Fprintf(&b, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", subject))
	fmt.Fprintf(&b, "Date: %s\r\n", time.Now().Format(time.RFC1123Z))
	b.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n")
	b.WriteString(strings.ReplaceAll(body, "\n", "\r\n"))
	var auth smtp.Auth
	if m.User != "" {
		auth = smtp.PlainAuth("", m.User, m.Password, host)
	}
	return smtp.SendMail(m.Addr, auth, m.From, []string{to}, []byte(b.String()))
}

// Console writes every message to a writer instead of sending it: the dev mode's
// mailer, whose links are followed by hand.
type Console struct {
	W  io.Writer
	mu sync.Mutex
}

// Send writes the message.
func (c *Console) Send(to, subject, body string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err := fmt.Fprintf(c.W, "\n===== mail to %s\nSubject: %s\n\n%s\n=====\n\n", to, subject, body)
	return err
}
