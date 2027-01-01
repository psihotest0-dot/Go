package letters

import (
	"bufio"
	"context"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// postOffice is a mail server of a test for one connection; answers gives another answer to a command, "" hangs up.
type postOffice struct {
	answers  map[string]string
	commands []string
	text     string
	done     chan struct{}
}

func (p *postOffice) mailer(t *testing.T) *Mailer {
	t.Helper()
	m, err := NewMailer("lili@example.com", "abcd efgh ijkl mnop", "")
	require.NoError(t, err)
	m.host = "localhost" // the password goes without TLS only there
	p.done = make(chan struct{})
	m.dial = func(context.Context) (net.Conn, error) {
		ours, theirs := net.Pipe()
		go p.serve(theirs)
		return ours, nil
	}
	return m
}

func (p *postOffice) serve(conn net.Conn) {
	defer close(p.done)
	defer conn.Close()
	in := bufio.NewReader(conn)
	_, _ = io.WriteString(conn, "220 localhost\r\n")
	usual := map[string]string{"EHLO": "250-localhost\r\n250 AUTH PLAIN", "AUTH": "235 in", "MAIL": "250 ok", "RCPT": "250 ok", "DATA": "354 go", ".": "250 taken", "QUIT": "221 bye"}
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimSpace(line)
		p.commands = append(p.commands, line)
		word, _, _ := strings.Cut(line, " ")
		if word == "DATA" && p.answers["DATA"] == "" {
			_, _ = io.WriteString(conn, "354 go\r\n")
			for {
				line, err := in.ReadString('\n')
				if err != nil {
					return
				}
				if line == ".\r\n" {
					break
				}
				p.text += line
			}
			word = "."
		}
		answer, other := p.answers[word]
		if !other {
			answer = usual[word]
		}
		if answer == "" {
			return
		}
		_, _ = io.WriteString(conn, answer+"\r\n")
	}
}

func soon(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestALetterArrivesAsItWasShown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "11.pdf")
	require.NoError(t, os.WriteFile(path, []byte(strings.Repeat("страница ", 300)), 0o600))
	file, err := FileAt("Договор за наем.pdf", path)
	require.NoError(t, err)
	office := &postOffice{}
	m := office.mailer(t)
	require.NoError(t, m.Send(soon(t), Letter{ID: 7, To: "ivan@example.com, maria@example.com", Subject: "Договорът\r\nBcc: x@example.com", Body: "Здравейте,\n.\nпращам го.", Files: []File{file}}))
	<-office.done

	assert.Contains(t, office.commands, "RCPT TO:<ivan@example.com>")
	assert.Contains(t, office.commands, "RCPT TO:<maria@example.com>")
	assert.Equal(t, "AUTH PLAIN "+base64.StdEncoding.EncodeToString([]byte("\x00lili@example.com\x00abcdefghijklmnop")), office.commands[1])

	got, err := mail.ReadMessage(strings.NewReader(office.text))
	require.NoError(t, err)
	subject, err := new(mime.WordDecoder).DecodeHeader(got.Header.Get("Subject"))
	require.NoError(t, err)
	assert.Equal(t, "Договорът Bcc: x@example.com", subject, "no header of its own")
	assert.Empty(t, got.Header.Get("Bcc"))
	_, params, err := mime.ParseMediaType(got.Header.Get("Content-Type"))
	require.NoError(t, err)
	parts := multipart.NewReader(got.Body, params["boundary"])
	text, err := parts.NextPart()
	require.NoError(t, err)
	body, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, text))
	require.NoError(t, err)
	assert.Equal(t, "Здравейте,\r\n.\r\nпращам го.", string(body))
	attached, err := parts.NextPart()
	require.NoError(t, err)
	assert.Equal(t, "Договор за наем.pdf", attached.FileName())
	assert.Equal(t, "application/pdf", attached.Header.Get("Content-Type"))
	data, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, attached))
	require.NoError(t, err)
	assert.Equal(t, strings.Repeat("страница ", 300), string(data))
}

func TestWhatIsKnownOfALetterThatDidNotGo(t *testing.T) {
	letter := Letter{To: "ivan@example.com", Body: "а"}
	for name, c := range map[string]struct {
		answers map[string]string
		want    error
	}{
		"password":              {map[string]string{"AUTH": "535 no"}, ErrPassword},
		"address":               {map[string]string{"RCPT": "550 nobody"}, ErrAddress},
		"broken at the end":     {map[string]string{".": ""}, ErrUnsure},
		"refused at the end":    {map[string]string{".": "552 too big"}, nil},
		"busy":                  {map[string]string{"RCPT": "450 later"}, nil},
		"broken before the end": {map[string]string{"MAIL": ""}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			office := &postOffice{answers: c.answers}
			err := office.mailer(t).Send(soon(t), letter)
			require.Error(t, err)
			for _, known := range []error{ErrPassword, ErrAddress, ErrUnsure, ErrChanged} {
				assert.Equal(t, known == c.want, strings.Contains(err.Error(), known.Error()), "%v: %v", known, err)
			}
		})
	}
}

func TestAFileThatIsNotTheOneShownIsNotSent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.pdf")
	require.NoError(t, os.WriteFile(path, []byte("one"), 0o600))
	file, err := FileAt("a.pdf", path)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, []byte("two"), 0o600))
	office := &postOffice{}
	m := office.mailer(t)
	require.ErrorIs(t, m.Send(soon(t), Letter{To: "ivan@example.com", Files: []File{file}}), ErrChanged)
	require.NoError(t, os.Remove(path))
	require.ErrorIs(t, m.Send(soon(t), Letter{To: "ivan@example.com", Files: []File{file}}), ErrChanged)
	require.ErrorIs(t, m.Send(soon(t), Letter{To: "ivan"}), ErrAddress)
	assert.Empty(t, office.commands, "the server was not even asked")

	require.NoError(t, m.Check(soon(t)))
	<-office.done
	assert.Len(t, office.commands, 3, "in and out again: %v", office.commands)
}

func TestAMailerNeedsAnAddressAndAPassword(t *testing.T) {
	for _, c := range [][3]string{{"", "x", ""}, {"lili", "x", ""}, {"lili@example.com", "  ", ""}, {"lili@example.com", "x", "smtp"}} {
		_, err := NewMailer(c[0], c[1], c[2])
		assert.Error(t, err, "%v", c[0])
	}
}
