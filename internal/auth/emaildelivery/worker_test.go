package emaildelivery

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/url"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lgarfield/qiong/internal/auth/authstore"
	"github.com/lgarfield/qiong/internal/auth/emailcodec"
	"github.com/lgarfield/qiong/internal/platform/mail"
)

type testStore struct {
	lease      authstore.EmailLease
	pending    authstore.PendingEmail
	prepareErr error
	finished   bool
	sent       bool
	retryAt    time.Time
}

func (s *testStore) ClaimEmailDelivery(context.Context, time.Time) (authstore.EmailLease, error) {
	return s.lease, nil
}

func (s *testStore) PrepareEmailDelivery(context.Context, authstore.EmailLease, time.Time) (authstore.PendingEmail, error) {
	return s.pending, s.prepareErr
}

func (s *testStore) FinishEmailDelivery(_ context.Context, _ authstore.EmailLease, sent bool, _ time.Time) error {
	s.finished, s.sent = true, sent
	return nil
}

func (s *testStore) RescheduleEmailDelivery(_ context.Context, _ authstore.EmailLease, _, retryAt time.Time) error {
	s.retryAt = retryAt
	return nil
}

func (s *testStore) CleanEmailDeliveries(context.Context, time.Time) error { return nil }

type testSender struct {
	messages []mail.LoginMessage
	err      error
}

func (s *testSender) Send(_ context.Context, message mail.LoginMessage) error {
	s.messages = append(s.messages, message)
	return s.err
}

func TestEmailDelivery(t *testing.T) {
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	id := pgtype.UUID{Bytes: [16]byte{4}, Valid: true}
	payload := emailcodec.Payload{Address: "test@example.test", Token: base64.RawURLEncoding.EncodeToString(make([]byte, 32))}
	digest := sha256.Sum256([]byte(payload.Token))
	codec, err := emailcodec.New(bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := codec.SealPayload(id.Bytes, payload)
	if err != nil {
		t.Fatal(err)
	}
	transient := errors.New("test relay failure")
	tests := []struct {
		name        string
		prepareErr  error
		sendErr     error
		attempt     int
		lifetime    time.Duration
		alterDigest bool
		sendCalls   int
		finished    bool
		sent        bool
		retry       time.Duration
	}{
		{name: "sent", attempt: 1, lifetime: time.Minute, sendCalls: 1, finished: true, sent: true},
		{name: "invalidated", attempt: 1, lifetime: time.Minute, prepareErr: authstore.ErrNotFound, finished: true},
		{name: "expired", attempt: 1, finished: true},
		{name: "digest mismatch", attempt: 1, lifetime: time.Minute, alterDigest: true, finished: true},
		{name: "first retry", attempt: 1, lifetime: time.Minute, sendErr: transient, sendCalls: 1, retry: 15 * time.Second},
		{name: "retry beyond current lease", attempt: 3, lifetime: 10 * time.Minute, sendErr: transient, sendCalls: 1, retry: 5 * time.Minute},
		{name: "retry past expiry", attempt: 2, lifetime: 20 * time.Second, sendErr: transient, sendCalls: 1, finished: true},
		{name: "permanent", attempt: 1, lifetime: time.Minute, sendErr: mail.ErrPermanent, sendCalls: 1, finished: true},
		{name: "exhausted", attempt: 4, lifetime: time.Minute, sendErr: transient, sendCalls: 1, finished: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := &testStore{
				lease: authstore.EmailLease{ID: id, Attempts: test.attempt}, prepareErr: test.prepareErr,
				pending: authstore.PendingEmail{
					PayloadCiphertext: sealed, TokenDigest: digest[:],
					ExpiresAt: at.Add(test.lifetime), LeaseUntil: at.Add(time.Minute),
				},
			}
			if test.alterDigest {
				store.pending.TokenDigest = []byte("wrong")
			}
			sender := &testSender{err: test.sendErr}
			worker, err := New(store, sender, codec, "http://127.0.0.1:3000")
			if err != nil {
				t.Fatal(err)
			}
			worker.now = func() time.Time { return at }
			worker.jitter = func(time.Duration) time.Duration { return 0 }
			found, err := worker.deliver(t.Context())
			if err != nil || !found {
				t.Fatalf("expected delivery to be processed, got %t and %v", found, err)
			}
			if len(sender.messages) != test.sendCalls || store.finished != test.finished || store.sent != test.sent {
				t.Fatalf("unexpected send calls=%d finished=%t sent=%t", len(sender.messages), store.finished, store.sent)
			}
			if test.retry == 0 && !store.retryAt.IsZero() || test.retry != 0 && !store.retryAt.Equal(at.Add(test.retry)) {
				t.Fatalf("unexpected retry time %v", store.retryAt)
			}
			if len(sender.messages) > 0 {
				msg := sender.messages[0]
				link, err := url.Parse(msg.Link)
				if err != nil || msg.To != payload.Address || msg.ID != id.Bytes || link.RawQuery != "" ||
					link.Path != "/auth/email/confirm" || link.Fragment != "token="+payload.Token {
					t.Fatal("expected a stable message and a confirmation token in the URL fragment")
				}
			}
		})
	}
}
