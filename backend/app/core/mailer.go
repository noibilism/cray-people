package core

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/mail"
	"net/smtp"
	"strings"
	"sync"
)

// Message is an outgoing email.
type Message struct {
	To      string
	Subject string
	Body    string // plain text
}

// Mailer sends email. Implementations must not log message bodies in production
// (they carry one-time links).
type Mailer interface {
	Send(ctx context.Context, m Message) error
}

// LogMailer is the development mailer: it records messages in memory (tests read
// Outbox) and logs the recipient and subject only, unless MAIL_LOG_BODY=true in dev.
type LogMailer struct {
	mu      sync.Mutex
	outbox  []Message
	logBody bool
}

// NewLogMailer creates a LogMailer.
func NewLogMailer(logBody bool) *LogMailer { return &LogMailer{logBody: logBody} }

// Send implements Mailer.
func (l *LogMailer) Send(_ context.Context, m Message) error {
	l.mu.Lock()
	l.outbox = append(l.outbox, m)
	if len(l.outbox) > 500 {
		l.outbox = l.outbox[len(l.outbox)-500:]
	}
	l.mu.Unlock()
	if l.logBody {
		Log().Info("mail (dev)", "to", m.To, "subject", m.Subject, "body_dev", m.Body)
	} else {
		Log().Info("mail (dev, body not logged)", "to", m.To, "subject", m.Subject)
	}
	return nil
}

// Outbox returns the recorded messages.
func (l *LogMailer) Outbox() []Message {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]Message(nil), l.outbox...)
}

// LastTo returns the latest message sent to addr.
func (l *LogMailer) LastTo(addr string) (Message, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := len(l.outbox) - 1; i >= 0; i-- {
		if strings.EqualFold(l.outbox[i].To, addr) {
			return l.outbox[i], true
		}
	}
	return Message{}, false
}

// SMTPMailer sends through an SMTP relay (STARTTLS when offered).
type SMTPMailer struct {
	addr, user, pass, from string
}

// NewSMTPMailer creates an SMTPMailer.
func NewSMTPMailer(addr, user, pass, from string) *SMTPMailer {
	return &SMTPMailer{addr: addr, user: user, pass: pass, from: from}
}

// Send implements Mailer.
func (s *SMTPMailer) Send(_ context.Context, m Message) error {
	if strings.ContainsAny(m.To+m.Subject+s.from, "\r\n") {
		return errors.New("mail: header injection attempt")
	}
	// SEC2-006: exactly one plain address; a display name, a list or a quoted local part could add recipients or headers.
	if a, err := mail.ParseAddress(m.To); err != nil || a.Address != m.To || a.Name != "" || strings.ContainsAny(m.To, `,;<>"`) {
		return errors.New("mail: recipient must be a single plain address")
	}
	host := s.addr
	if i := strings.LastIndex(host, ":"); i > 0 {
		host = host[:i]
	}
	var auth smtp.Auth
	if s.user != "" {
		auth = smtp.PlainAuth("", s.user, s.pass, host)
	}
	subject := mime.QEncoding.Encode("utf-8", m.Subject)
	msg := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s", s.from, m.To, subject, m.Body)
	// #nosec G707 -- recipient, sender and subject are checked for CR/LF and the recipient is a single parsed address above
	return smtp.SendMail(s.addr, auth, s.from, []string{m.To}, []byte(msg))
}

var (
	mailerMu sync.RWMutex
	mailer   Mailer = NewLogMailer(false)
)

// SetMailer replaces the process mailer.
func SetMailer(m Mailer) {
	mailerMu.Lock()
	mailer = m
	mailerMu.Unlock()
}

// Mail returns the process mailer.
func Mail() Mailer {
	mailerMu.RLock()
	defer mailerMu.RUnlock()
	return mailer
}
