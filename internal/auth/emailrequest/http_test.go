package emailrequest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lgarfield/qiong/internal/auth/authstore"
)

const origin = "https://qiong.example"

type recorder struct {
	requests []authstore.NewEmailChallenge
	retry    time.Duration
	err      error
}

func (store *recorder) RequestEmailChallenge(_ context.Context, input authstore.NewEmailChallenge) (time.Duration, error) {
	store.requests = append(store.requests, input)
	return store.retry, store.err
}

func request(handler *Handler, body, originHeader, contentType, peer, forwarded string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, Path, strings.NewReader(body))
	req.RemoteAddr = peer
	req.Header.Set("Origin", originHeader)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("X-Forwarded-For", forwarded)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	return response
}

func testHandler(t *testing.T, store *recorder, quota int) *Handler {
	t.Helper()
	key := bytes.Repeat([]byte{1}, 32)
	handler, err := New(store, key, Config{
		Origin: origin, SourcePerHour: quota, ReturnPaths: []string{"/posts/allowed"},
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("192.0.2.10/32")},
	})
	if err != nil {
		t.Fatal(err)
	}
	handler.now = func() time.Time { return time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC) }
	return handler
}

func TestEmailRequestValidation(t *testing.T) {
	const valid = `{"email":"person@example.test"}`
	tests := []struct {
		name, body, origin, mediaType string
		status                        int
	}{
		{"wrong origin", valid, "https://admin.qiong.example", "application/json", 403},
		{"missing origin", valid, "", "application/json", 403},
		{"wrong media type", valid, origin, "text/plain", 400},
		{"invalid JSON", `{"email":`, origin, "application/json", 400},
		{"extra field", `{"email":"person@example.test","role":"admin"}`, origin, "application/json", 400},
		{"duplicate field", `{"email":"person@example.test","email":"other@example.test"}`, origin, "application/json", 400},
		{"multiple bodies", valid + valid, origin, "application/json", 400},
		{"null path", `{"email":"person@example.test","returnTo":null}`, origin, "application/json", 400},
		{"missing email", `{}`, origin, "application/json", 422},
		{"bad email", `{"email":"Person <person@example.test>"}`, origin, "application/json", 422},
		{"external path", `{"email":"person@example.test","returnTo":"//other.example"}`, origin, "application/json", 422},
		{"encoded path", `{"email":"person@example.test","returnTo":"/%2Fother.example"}`, origin, "application/json", 422},
		{"unconfigured path", `{"email":"person@example.test","returnTo":"/unknown"}`, origin, "application/json", 422},
		{"valid path", `{"email":"person@example.test","returnTo":"/posts/allowed?tab=recent"}`, origin, "application/json", 202},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := &recorder{}
			handler := testHandler(t, store, 1)
			response := request(handler, test.body, test.origin, test.mediaType, "192.0.2.1:1234", "")
			if response.Code != test.status {
				t.Fatalf("got %d, want %d, body %s", response.Code, test.status, response.Body.String())
			}
			if test.status == 202 {
				if len(store.requests) != 1 || store.requests[0].ReturnTo == nil ||
					*store.requests[0].ReturnTo != "/posts/allowed?tab=recent" || response.Body.Len() != 0 {
					t.Fatal("expected one write with the allowed path and an empty response")
				}
				return
			}
			if len(store.requests) != 0 || response.Header().Get("Content-Type") != "application/problem+json" {
				t.Fatal("expected a problem response without a database write")
			}
		})
	}
}

func TestEmailRequestEncryptsAndCanonicalizes(t *testing.T) {
	store := &recorder{}
	handler := testHandler(t, store, 3)
	for _, address := range []string{"P.erson+tag@EXAMPLE.test", "P.erson+tag@example.test", "p.erson+tag@example.test"} {
		response := request(handler, `{"email":"`+address+`"}`, origin, "application/json", "192.0.2.1:1234", "")
		if response.Code != 202 || response.Body.Len() != 0 {
			t.Fatalf("got %d and body %s", response.Code, response.Body.String())
		}
	}
	first, second, third := store.requests[0], store.requests[1], store.requests[2]
	if first.Key != second.Key || second.Key == third.Key || first.Key.Purpose != authstore.Community ||
		strings.Contains(first.Key.EmailKey, "erson") || first.TokenDigest == second.TokenDigest ||
		first.ExpiresAt.Sub(first.CreatedAt) != 15*time.Minute {
		t.Fatal("unexpected keys, source purpose, token, or lifetime")
	}
	delivery, err := handler.service.envelope.Open(nil, nil, first.DeliveryCiphertext, []byte(deliveryAAD))
	if err != nil || string(delivery) != "P.erson+tag@EXAMPLE.test" {
		t.Fatal("expected encrypted original delivery address")
	}
	data, err := handler.service.envelope.Open(nil, nil, first.PayloadCiphertext, append([]byte(outboxAAD), first.OutboxID.Bytes[:]...))
	var payload emailPayload
	if err != nil || json.Unmarshal(data, &payload) != nil || payload.Address != string(delivery) ||
		payload.Token == "" || sha256.Sum256([]byte(payload.Token)) != first.TokenDigest {
		t.Fatal("outbox ciphertext must contain the token whose digest was persisted")
	}
}

func TestEmailRequestRateLimitsAndDependencyFailure(t *testing.T) {
	const body = `{"email":"person@example.test"}`
	store := &recorder{}
	handler := testHandler(t, store, 1)

	first := request(handler, body, origin, "application/json", "192.0.2.1:1000", "203.0.113.98")
	second := request(handler, body, origin, "application/json", "192.0.2.1:1001", "203.0.113.99")
	if first.Code != 202 || second.Code != 429 || second.Header().Get("Retry-After") != "3600" || len(store.requests) != 1 {
		t.Fatal("untrusted forwarding header must not bypass the source quota")
	}
	store.retry = 1350 * time.Millisecond
	third := request(handler, body, origin, "application/json", "192.0.2.10:1001", "203.0.113.100, 203.0.113.101")
	if third.Code != 429 || third.Header().Get("Retry-After") != "2" || len(store.requests) != 2 {
		t.Fatal("independent proxy source must still obey the email target quota")
	}
	missing := request(handler, body, origin, "application/json", "192.0.2.10:1001", "")
	if missing.Code != 403 || len(store.requests) != 2 {
		t.Fatal("configured proxy without a client address must fail closed")
	}
	store.err = errors.New("synthetic database error with person@example.test")
	unavailable := request(handler, body, origin, "application/json", "192.0.2.2:1001", "")
	if unavailable.Code != 503 || strings.Contains(unavailable.Body.String(), "person@example.test") {
		t.Fatal("database failure must return a generic service error")
	}
}

func TestSourceQuotaDoesNotOvershootConcurrently(t *testing.T) {
	source := netip.MustParseAddr("192.0.2.20")
	limiter := sourceLimiter{bySource: make(map[netip.Addr]sourceWindow), perHour: 3}
	now := time.Now()
	const requests = 12
	start := make(chan struct{})
	results := make(chan bool, requests)
	var workers sync.WaitGroup
	for range requests {
		workers.Go(func() {
			<-start
			_, allowed := limiter.reserve(source, now)
			results <- allowed
		})
	}
	close(start)
	workers.Wait()
	close(results)
	accepted := 0
	for allowed := range results {
		if allowed {
			accepted++
		}
	}
	if accepted != 3 {
		t.Fatalf("accepted %d requests, want 3", accepted)
	}
	if _, ok := limiter.reserve(source, now.Add(time.Hour)); !ok {
		t.Fatal("source quota did not reset after an hour")
	}
}
