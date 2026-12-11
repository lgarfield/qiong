// Package mailpit provides the local SMTP adapter for Mailpit.
package mailpit

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	outbound "github.com/lgarfield/qiong/internal/platform/mail"
)

const sender = "no-reply@qiong.test"

type Sender struct {
	address string
	host    string
}

func New(address string) (*Sender, error) {
	host, port, err := net.SplitHostPort(address)
	portNumber, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || !net.ParseIP(host).IsLoopback() || portErr != nil || portNumber == 0 {
		return nil, errors.New("Mailpit SMTP address must be a loopback IP and TCP port")
	}
	return &Sender{address: address, host: host}, nil
}

func (s *Sender) Send(ctx context.Context, message outbound.LoginMessage) error {
	recipient, err := mail.ParseAddress(message.To)
	if err != nil || recipient.Name != "" || recipient.Address != message.To ||
		strings.ContainsAny(message.To+message.Link, "\r\n") {
		return outbound.ErrPermanent
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", s.address)
	if err != nil {
		return smtpError(err)
	}
	return submit(ctx, conn, s.host, message)
}

func submit(ctx context.Context, conn net.Conn, host string, message outbound.LoginMessage) error {
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return smtpError(err)
		}
	}
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return smtpError(err)
	}
	defer client.Close()
	if err := client.Mail(sender); err != nil {
		return smtpError(err)
	}
	if err := client.Rcpt(message.To); err != nil {
		return smtpError(err)
	}
	body, err := client.Data()
	if err != nil {
		return smtpError(err)
	}
	if _, err := body.Write(render(message, time.Now())); err != nil {
		return smtpError(err)
	}
	// Closing DATA records the SMTP acceptance. QUIT cannot undo it.
	if err := body.Close(); err != nil {
		return smtpError(err)
	}
	return nil
}

func render(message outbound.LoginMessage, at time.Time) []byte {
	var output strings.Builder
	fmt.Fprintf(&output, "From: %s\r\nTo: %s\r\nDate: %s\r\nMessage-ID: <%x@qiong.test>\r\n",
		sender, message.To, at.UTC().Format(time.RFC1123Z), message.ID)
	fmt.Fprintf(&output, "Subject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n",
		mime.QEncoding.Encode("UTF-8", "登录穷社区"))
	fmt.Fprintf(&output, "打开以下链接，在确认页继续登录。链接自申请起 15 分钟内有效。\r\n\r\n%s\r\n\r\n如果这不是你发起的请求，可以忽略这封邮件。\r\n", message.Link)
	return []byte(output.String())
}

func smtpError(err error) error {
	var reply *textproto.Error
	if errors.As(err, &reply) && reply.Code >= 500 && reply.Code < 600 {
		return outbound.ErrPermanent
	}
	return errors.New("Mailpit SMTP delivery unavailable")
}
