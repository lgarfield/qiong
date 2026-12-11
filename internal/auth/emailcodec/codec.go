// Package emailcodec protects stored email addresses and delivery payloads.
package emailcodec

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
)

const (
	deliveryAAD = "qiong/email-address/v1"
	outboxAAD   = "qiong/email-outbox/v1/"
)

type Codec struct {
	lookupKey []byte
	envelope  cipher.AEAD
}

type Payload struct {
	Address string `json:"address"`
	Token   string `json:"token"`
}

func New(key []byte) (*Codec, error) {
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
	return &Codec{lookupKey: lookup, envelope: envelope}, nil
}

func (codec *Codec) EmailKey(normalized string) string {
	mac := hmac.New(sha256.New, codec.lookupKey)
	mac.Write([]byte(normalized))
	return hex.EncodeToString(mac.Sum(nil))
}

func (codec *Codec) SealAddress(address string) []byte {
	return codec.envelope.Seal(nil, nil, []byte(address), []byte(deliveryAAD))
}

func (codec *Codec) OpenAddress(ciphertext []byte) (string, error) {
	address, err := codec.envelope.Open(nil, nil, ciphertext, []byte(deliveryAAD))
	return string(address), err
}

func (codec *Codec) SealPayload(id [16]byte, payload Payload) ([]byte, error) {
	plaintext, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return codec.envelope.Seal(nil, nil, plaintext, append([]byte(outboxAAD), id[:]...)), nil
}

func (codec *Codec) OpenPayload(id [16]byte, ciphertext []byte) (Payload, error) {
	var payload Payload
	plaintext, err := codec.envelope.Open(nil, nil, ciphertext, append([]byte(outboxAAD), id[:]...))
	if err != nil || json.Unmarshal(plaintext, &payload) != nil || payload.Address == "" || payload.Token == "" {
		return Payload{}, errors.New("could not read protected email payload")
	}
	return payload, nil
}
