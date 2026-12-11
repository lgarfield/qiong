package emaildelivery

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log"
	"math/rand/v2"
	"time"

	"github.com/lgarfield/qiong/internal/auth/authstore"
	"github.com/lgarfield/qiong/internal/auth/emailcodec"
	"github.com/lgarfield/qiong/internal/auth/emaillink"
	"github.com/lgarfield/qiong/internal/platform/mail"
)

const (
	storeTimeout = 3 * time.Second
	sendTimeout  = 10 * time.Second
)

var retryDelays = [authstore.EmailDeliveryMaxAttempts - 1]time.Duration{
	15 * time.Second, time.Minute, 5 * time.Minute,
}

type deliveryStore interface {
	ClaimEmailDelivery(context.Context, time.Time) (authstore.EmailLease, error)
	PrepareEmailDelivery(context.Context, authstore.EmailLease, time.Time) (authstore.PendingEmail, error)
	FinishEmailDelivery(context.Context, authstore.EmailLease, bool, time.Time) error
	RescheduleEmailDelivery(context.Context, authstore.EmailLease, time.Time, time.Time) error
	CleanEmailDeliveries(context.Context, time.Time) error
}

type sender interface {
	Send(context.Context, mail.LoginMessage) error
}

type Worker struct {
	store  deliveryStore
	sender sender
	codec  *emailcodec.Codec
	origin string
	now    func() time.Time
	jitter func(time.Duration) time.Duration
}

func New(store deliveryStore, sender sender, codec *emailcodec.Codec, communityOrigin string) (*Worker, error) {
	origin, ok := emaillink.Origin(communityOrigin)
	if !ok {
		return nil, errors.New("email worker requires a valid community origin")
	}
	return &Worker{
		store: store, sender: sender, codec: codec, origin: origin, now: time.Now,
		jitter: func(base time.Duration) time.Duration { return time.Duration(rand.Int64N(int64(base / 5))) },
	}, nil
}

func (worker *Worker) Run(ctx context.Context) {
	poll := time.NewTicker(time.Second)
	defer poll.Stop()
	for ctx.Err() == nil {
		worker.drain(ctx)
		select {
		case <-ctx.Done():
			return
		case <-poll.C:
		}
	}
}

func (worker *Worker) drain(ctx context.Context) {
	cleanup, done := context.WithTimeout(ctx, storeTimeout)
	err := worker.store.CleanEmailDeliveries(cleanup, worker.now())
	done()
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("email delivery cleanup: %v", err)
		}
		return
	}
	for range 16 {
		found, err := worker.deliver(ctx)
		if err != nil && ctx.Err() == nil {
			log.Printf("email delivery queue: %v", err)
		}
		if !found || err != nil || ctx.Err() != nil {
			break
		}
	}
}

func (worker *Worker) deliver(ctx context.Context) (bool, error) {
	query, done := context.WithTimeout(ctx, storeTimeout)
	defer done()
	lease, err := worker.store.ClaimEmailDelivery(query, worker.now())
	if errors.Is(err, authstore.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	pending, err := worker.store.PrepareEmailDelivery(query, lease, worker.now())
	done()
	if errors.Is(err, authstore.ErrNotFound) {
		return true, worker.finish(ctx, lease, false, "invalidated")
	}
	if err != nil {
		return true, err
	}
	payload, err := worker.codec.OpenPayload(lease.ID.Bytes, pending.PayloadCiphertext)
	if err != nil {
		return true, worker.handleFailure(ctx, lease, pending.ExpiresAt, err)
	}
	digest := sha256.Sum256([]byte(payload.Token))
	decoded, err := base64.RawURLEncoding.DecodeString(payload.Token)
	if err != nil || len(decoded) != 32 || !bytes.Equal(digest[:], pending.TokenDigest) {
		return true, worker.finish(ctx, lease, false, "invalid_payload")
	}

	at := worker.now()
	if !pending.LeaseUntil.After(at) {
		return true, nil
	}
	if !pending.ExpiresAt.After(at) {
		return true, worker.finish(ctx, lease, false, "expired")
	}
	timeout := min(sendTimeout, pending.LeaseUntil.Sub(at), pending.ExpiresAt.Sub(at))
	sending, cancel := context.WithTimeout(ctx, timeout)
	err = worker.sender.Send(sending, mail.LoginMessage{
		ID: lease.ID.Bytes, To: payload.Address, Link: emaillink.Confirmation(worker.origin, payload.Token),
	})
	cancel()
	if err != nil {
		return true, worker.handleFailure(ctx, lease, pending.ExpiresAt, err)
	}
	// An SMTP acceptance can still be recorded during graceful shutdown.
	return true, worker.finish(context.WithoutCancel(ctx), lease, true, "sent")
}

func (worker *Worker) handleFailure(ctx context.Context, lease authstore.EmailLease, expiresAt time.Time, cause error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(cause, mail.ErrPermanent) || lease.Attempts > len(retryDelays) {
		return worker.finish(ctx, lease, false, "delivery_failed")
	}
	delay := retryDelays[lease.Attempts-1]
	at := worker.now()
	next := at.Add(delay + worker.jitter(delay))
	if !next.Before(expiresAt) {
		return worker.finish(ctx, lease, false, "expired")
	}
	update, done := context.WithTimeout(ctx, storeTimeout)
	defer done()
	err := worker.store.RescheduleEmailDelivery(update, lease, at, next)
	if errors.Is(err, authstore.ErrNotFound) {
		return nil
	}
	if err == nil {
		log.Printf("email_delivery event=%x attempt=%d outcome=retry", lease.ID.Bytes, lease.Attempts)
	}
	return err
}

func (worker *Worker) finish(ctx context.Context, lease authstore.EmailLease, sent bool, outcome string) error {
	update, done := context.WithTimeout(ctx, storeTimeout)
	defer done()
	err := worker.store.FinishEmailDelivery(update, lease, sent, worker.now())
	if errors.Is(err, authstore.ErrNotFound) {
		return nil
	}
	if err == nil {
		log.Printf("email_delivery event=%x attempt=%d outcome=%s", lease.ID.Bytes, lease.Attempts, outcome)
	}
	return err
}
