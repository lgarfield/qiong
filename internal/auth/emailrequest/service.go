package emailrequest

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lgarfield/qiong/internal/auth/authstore"
	"github.com/lgarfield/qiong/internal/auth/emailcodec"
)

const challengeLifetime = 15 * time.Minute

type challengeStore interface {
	RequestEmailChallenge(context.Context, authstore.NewEmailChallenge) (time.Duration, error)
}

type service struct {
	store challengeStore
	codec *emailcodec.Codec
}

func newService(store challengeStore, key []byte) (*service, error) {
	codec, err := emailcodec.New(key)
	if err != nil {
		return nil, err
	}
	return &service{store: store, codec: codec}, nil
}

func (s *service) request(ctx context.Context, address, normalized string, returnTo *string, now time.Time) (time.Duration, error) {
	var secret [32]byte
	rand.Read(secret[:])
	token := base64.RawURLEncoding.EncodeToString(secret[:])
	outboxID := newUUID()
	payload, err := s.codec.SealPayload(outboxID.Bytes, emailcodec.Payload{Address: address, Token: token})
	if err != nil {
		return 0, err
	}

	return s.store.RequestEmailChallenge(ctx, authstore.NewEmailChallenge{
		ID:                 newUUID(),
		Key:                authstore.EmailBatchKey{EmailKey: s.codec.EmailKey(normalized), Purpose: authstore.Community},
		TokenDigest:        sha256.Sum256([]byte(token)),
		DeliveryCiphertext: s.codec.SealAddress(address),
		ReturnTo:           returnTo,
		CreatedAt:          now,
		ExpiresAt:          now.Add(challengeLifetime),
		OutboxID:           outboxID,
		PayloadCiphertext:  payload,
	})
}

func newUUID() pgtype.UUID {
	id := pgtype.UUID{Valid: true}
	rand.Read(id.Bytes[:])
	id.Bytes[6] = id.Bytes[6]&0x0f | 0x40
	id.Bytes[8] = id.Bytes[8]&0x3f | 0x80
	return id
}
