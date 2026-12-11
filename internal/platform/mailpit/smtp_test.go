package mailpit

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/mail"
	"net/textproto"
	"strings"
	"testing"
	"time"

	outbound "github.com/lgarfield/qiong/internal/platform/mail"
)

func TestSMTPSubmission(t *testing.T) {
	const link = "http://127.0.0.1:3000/auth/email/confirm#token=synthetic"
	message := outbound.LoginMessage{ID: [16]byte{4}, To: "test@example.test", Link: link}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	client, server := net.Pipe()
	defer server.Close()
	result := make(chan error, 1)
	go func() {
		result <- receiveSMTP(server, message)
	}()
	if err := submit(ctx, client, "127.0.0.1", message); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func receiveSMTP(conn net.Conn, message outbound.LoginMessage) error {
	server := textproto.NewConn(conn)
	defer server.Close()
	if err := server.PrintfLine("220 mailpit test server"); err != nil {
		return err
	}
	for _, exchange := range []struct{ command, response string }{
		{"EHLO ", "250 mailpit"},
		{"MAIL FROM:<" + sender + ">", "250 accepted"},
		{"RCPT TO:<" + message.To + ">", "250 accepted"},
		{"DATA", "354 end with dot"},
	} {
		command, err := server.ReadLine()
		if err != nil {
			return err
		}
		if !strings.HasPrefix(command, exchange.command) {
			return fmt.Errorf("expected SMTP command %q", exchange.command)
		}
		if err := server.PrintfLine("%s", exchange.response); err != nil {
			return err
		}
	}
	raw, err := io.ReadAll(server.DotReader())
	if err != nil {
		return err
	}
	mime, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	body, err := io.ReadAll(mime.Body)
	if err != nil {
		return err
	}
	if mime.Header.Get("Message-ID") != fmt.Sprintf("<%x@qiong.test>", message.ID) ||
		!bytes.Contains(body, []byte(message.Link)) {
		return fmt.Errorf("message must contain the stable ID and confirmation link")
	}
	return server.PrintfLine("250 accepted")
}

func TestMailpitRequiresLoopback(t *testing.T) {
	if _, err := New("127.0.0.1:11025"); err != nil {
		t.Fatal(err)
	}
	if _, err := New("192.0.2.1:25"); err == nil {
		t.Fatal("expected the local adapter to reject a non-loopback address")
	}
}
