package letters

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// MaxFiles is the most the files of a letter may be together: Gmail takes 25 MB, and in a letter a file is a third longer.
const MaxFiles = 18 << 20

// DefaultServer is the one of Gmail; the connection is encrypted from its start.
const DefaultServer = "smtp.gmail.com:465"

var (
	// ErrPassword: the server does not take the address with this password.
	ErrPassword = errors.New("the mail server refused the password")
	// ErrAddress: the server, or the form of it, refused an address of the receiver.
	ErrAddress = errors.New("the address was refused")
	// ErrChanged: a file is gone, or is not what the person was shown.
	ErrChanged = errors.New("a file of the letter has changed")
	// ErrUnsure: the connection broke after all of the letter had gone out; it may have arrived.
	ErrUnsure = errors.New("it is not known whether the letter went")
)

// Mailer sends letters from one address.
type Mailer struct {
	from, password, host string
	// dial opens the connection; a test gives its own.
	dial func(ctx context.Context) (net.Conn, error)
}

// NewMailer sends from the address from through server ("host:port"). password is an app password; Google shows it in
// four groups, and the spaces are not part of it.
func NewMailer(from, password, server string) (*Mailer, error) {
	address, err := mail.ParseAddress(from)
	if err != nil {
		return nil, fmt.Errorf("the address letters are sent from is not one: %w", err)
	}
	password = strings.Join(strings.Fields(password), "")
	if password == "" {
		return nil, errors.New("the password letters are sent with is empty")
	}
	if server == "" {
		server = DefaultServer
	}
	host, _, err := net.SplitHostPort(server)
	if err != nil {
		return nil, fmt.Errorf("the mail server is not host:port: %w", err)
	}
	dialer := &tls.Dialer{NetDialer: &net.Dialer{Timeout: 15 * time.Second}, Config: &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}}
	return &Mailer{from: address.Address, password: password, host: host, dial: func(ctx context.Context) (net.Conn, error) {
		return dialer.DialContext(ctx, "tcp", server)
	}}, nil
}

// From is the address the letters are sent from.
func (m *Mailer) From() string { return m.from }

// Check signs in and out again, and sends nothing.
func (m *Mailer) Check(ctx context.Context) error {
	client, err := m.signIn(ctx)
	if err != nil {
		return err
	}
	defer client.Close()
	return client.Quit()
}

// signIn connects to the server and signs in; the time of ctx is the time of the whole connection.
func (m *Mailer) signIn(ctx context.Context) (*smtp.Client, error) {
	conn, err := m.dial(ctx)
	if err != nil {
		return nil, fmt.Errorf("connect to the mail server: %w", err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	client, err := smtp.NewClient(conn, m.host)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("greet the mail server: %w", err)
	}
	if err := client.Auth(smtp.PlainAuth("", m.from, m.password, m.host)); err != nil {
		client.Close()
		if refused(err) {
			return nil, fmt.Errorf("%w: %w", ErrPassword, err)
		}
		return nil, fmt.Errorf("sign in to the mail server: %w", err)
	}
	return client, nil
}

// refused tells whether an error is an answer of the server that will be the same next time.
func refused(err error) bool {
	var answer *textproto.Error
	return errors.As(err, &answer) && answer.Code >= 500
}

// Send sends l. After ErrUnsure it may have gone; after any other error it surely has not.
func (m *Mailer) Send(ctx context.Context, l Letter) error {
	var to []string
	for _, one := range strings.Split(l.To, ",") {
		address, err := mail.ParseAddress(strings.TrimSpace(one))
		if err != nil {
			return fmt.Errorf("%w: %w", ErrAddress, err)
		}
		to = append(to, address.Address)
	}
	text, err := m.write(l, to, time.Now())
	if err != nil {
		return err
	}
	client, err := m.signIn(ctx)
	if err != nil {
		return err
	}
	defer client.Close()
	if err := client.Mail(m.from); err != nil {
		return fmt.Errorf("begin the letter: %w", err)
	}
	for _, address := range to {
		if err := client.Rcpt(address); err != nil {
			if refused(err) {
				return fmt.Errorf("%w: %w", ErrAddress, err)
			}
			return fmt.Errorf("give the address: %w", err)
		}
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("begin the text: %w", err)
	}
	if _, err := w.Write(text); err != nil { // without its end the server throws it away
		return fmt.Errorf("send the text: %w", err)
	}
	if err := w.Close(); err != nil {
		var answer *textproto.Error
		if errors.As(err, &answer) {
			return fmt.Errorf("the server did not take the letter: %w", err)
		}
		return fmt.Errorf("%w: %w", ErrUnsure, err)
	}
	_ = client.Quit() // it is sent
	return nil
}

// kinds are the types of the files that are made here; the ones Windows knows differ from computer to computer.
var kinds = map[string]string{
	".pdf":  "application/pdf",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".odt":  "application/vnd.oasis.opendocument.text",
	".rtf":  "application/rtf",
}

// write is the letter as the server takes it, with its files read and compared with what the person was shown.
func (m *Mailer) write(l Letter, to []string, now time.Time) ([]byte, error) {
	var out bytes.Buffer
	parts := multipart.NewWriter(&out)
	subject := strings.Join(strings.Fields(l.Subject), " ") // a new line would begin another header
	fmt.Fprintf(&out, "From: <%s>\r\nTo: <%s>\r\nSubject: %s\r\nDate: %s\r\nMessage-ID: <lili-%d-%d@%s>\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=%s\r\n\r\n",
		m.from, strings.Join(to, ">, <"), mime.BEncoding.Encode("utf-8", subject), now.Format(time.RFC1123Z), l.ID, now.UnixNano(), m.host, parts.Boundary())
	body := strings.ReplaceAll(strings.ReplaceAll(l.Body, "\r\n", "\n"), "\n", "\r\n")
	if err := addPart(parts, textproto.MIMEHeader{"Content-Type": {"text/plain; charset=utf-8"}}, []byte(body)); err != nil {
		return nil, err
	}
	for _, f := range l.Files {
		data, err := os.ReadFile(f.Path)
		if err != nil || sumOf(data) != f.Sum {
			return nil, fmt.Errorf("%w: %q (%w)", ErrChanged, f.Name, errors.Join(err, errors.New("not as it was shown")))
		}
		kind := kinds[strings.ToLower(filepath.Ext(f.Name))]
		if kind == "" {
			kind = "application/octet-stream"
		}
		if err := addPart(parts, textproto.MIMEHeader{
			"Content-Type":        {kind},
			"Content-Disposition": {mime.FormatMediaType("attachment", map[string]string{"filename": f.Name})},
		}, data); err != nil {
			return nil, err
		}
	}
	if err := parts.Close(); err != nil { // writes the last line, so before the bytes are taken
		return nil, err
	}
	return out.Bytes(), nil
}

// lineBytes is how much of a part stands on one line: 76 letters of base64.
const lineBytes = 57

// addPart adds one part of a letter, in base64.
func addPart(parts *multipart.Writer, header textproto.MIMEHeader, data []byte) error {
	header.Set("Content-Transfer-Encoding", "base64")
	w, err := parts.CreatePart(header)
	if err != nil {
		return err
	}
	for len(data) > 0 {
		n := min(lineBytes, len(data))
		if _, err := io.WriteString(w, base64.StdEncoding.EncodeToString(data[:n])+"\r\n"); err != nil {
			return err
		}
		data = data[n:]
	}
	return nil
}
