package emailrequest

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lgarfield/qiong/internal/auth/authstore"
)

const (
	challengeLifetime = 15 * time.Minute
	deliveryAAD       = "qiong/email-address/v1"
	outboxAAD         = "qiong/email-outbox/v1/"
)

type challengeStore interface {
	RequestEmailChallenge(context.Context, authstore.NewEmailChallenge) (time.Duration, error)
}

type service struct {
	store     challengeStore
	lookupKey []byte
	envelope  cipher.AEAD
}

func newService(store challengeStore, key []byte) (*service, error) {
	if len(key) != 32 {
		return nil, errors.New("email authentication requires a 32-byte key")
	}
	lookup, err := hkdf.Key(sha256.New, key, nil, "qiong/email-lookup/v1", 32)
	if err != nil {
		return nil, err
	}
	encryption, err := hkdf.Key(sha256.New, key, nil, "qiong/email-encryption/v1", 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(encryption)
	if err != nil {
		return nil, err
	}
	envelope, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return &service{store: store, lookupKey: lookup, envelope: envelope}, nil
}

type emailPayload struct {
	Address string `json:"address"`
	Token   string `json:"token"`
}

func (s *service) request(ctx context.Context, address, normalized string, returnTo *string, now time.Time) (time.Duration, error) {
	var secret [32]byte
	rand.Read(secret[:])
	token := base64.RawURLEncoding.EncodeToString(secret[:])
	outboxID := newUUID()
	payload, err := json.Marshal(emailPayload{Address: address, Token: token})
	if err != nil {
		return 0, err
	}

	mac := hmac.New(sha256.New, s.lookupKey)
	mac.Write([]byte(normalized))
	return s.store.RequestEmailChallenge(ctx, authstore.NewEmailChallenge{
		ID:                 newUUID(),
		Key:                authstore.EmailBatchKey{EmailKey: hex.EncodeToString(mac.Sum(nil)), Purpose: authstore.Community},
		TokenDigest:        sha256.Sum256([]byte(token)),
		DeliveryCiphertext: s.envelope.Seal(nil, nil, []byte(address), []byte(deliveryAAD)),
		ReturnTo:           returnTo,
		CreatedAt:          now,
		ExpiresAt:          now.Add(challengeLifetime),
		OutboxID:           outboxID,
		PayloadCiphertext:  s.envelope.Seal(nil, nil, payload, append([]byte(outboxAAD), outboxID.Bytes[:]...)),
	})
}

func newUUID() pgtype.UUID {
	id := pgtype.UUID{Valid: true}
	rand.Read(id.Bytes[:])
	id.Bytes[6] = id.Bytes[6]&0x0f | 0x40
	id.Bytes[8] = id.Bytes[8]&0x3f | 0x80
	return id
}
