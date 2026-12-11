package authstore

import (
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func checkEmailRequestQuota(t *testing.T, pool *pgxpool.Pool) {
	t.Run("target_quota_and_concurrent_issuance", func(t *testing.T) {
		ctx := t.Context()
		store := New(pool)
		key := EmailBatchKey{EmailKey: "synthetic-request-quota", Purpose: Community}
		const concurrent = 8
		type outcome struct {
			retry time.Duration
			err   error
		}
		results := make(chan outcome, concurrent)
		start := make(chan struct{})
		var workers sync.WaitGroup
		for i := range concurrent {
			input := newChallenge(byte(40+i), Community)
			input.Key = key
			workers.Go(func() {
				<-start
				retry, err := store.RequestEmailChallenge(ctx, input)
				results <- outcome{retry: retry, err: err}
			})
		}
		close(start)
		workers.Wait()
		close(results)

		issued := 0
		for result := range results {
			mustSucceed(t, result.err)
			switch result.retry {
			case 0:
				issued++
			case time.Minute:
			default:
				t.Fatalf("unexpected retry time: %s", result.retry)
			}
		}
		if issued != 1 {
			t.Fatalf("expected one successful issuance, got %d", issued)
		}

		for i := range 7 {
			input := newChallenge(byte(49+i), Community)
			input.Key = key
			age := time.Duration(i+1) * time.Minute
			if i == 6 {
				age = time.Hour
			}
			input.CreatedAt = testTime.Add(age)
			input.ExpiresAt = input.CreatedAt.Add(15 * time.Minute)
			if i == 5 {
				input.Key.Purpose = Admin
			}
			retry, err := store.RequestEmailChallenge(ctx, input)
			mustSucceed(t, err)
			want := time.Duration(0)
			if i == 4 {
				want = 55 * time.Minute
			}
			if retry != want {
				t.Fatalf("purpose %s at %s: retry %s, want %s", input.Key.Purpose, age, retry, want)
			}
		}
		var challenges, events int
		mustSucceed(t, pool.QueryRow(ctx, `
			SELECT count(c.id), count(o.id) FROM auth_login_challenges c
			LEFT JOIN auth_email_outbox o ON o.challenge_id = c.id
			WHERE c.email_key = $1 AND c.purpose = $2`, key.EmailKey, key.Purpose,
		).Scan(&challenges, &events))
		if challenges != 6 || events != challenges {
			t.Fatalf("expected six challenge and outbox pairs, got %d challenges and %d events", challenges, events)
		}
	})
}
