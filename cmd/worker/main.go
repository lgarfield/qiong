package main

import (
	"context"
	"encoding/hex"
	"errors"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/lgarfield/qiong/internal/auth/authstore"
	"github.com/lgarfield/qiong/internal/auth/emailcodec"
	"github.com/lgarfield/qiong/internal/auth/emaildelivery"
	"github.com/lgarfield/qiong/internal/platform/health"
	"github.com/lgarfield/qiong/internal/platform/mailpit"
	"github.com/lgarfield/qiong/internal/platform/postgres"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	address := os.Getenv("QIONG_WORKER_ADDR")
	if address == "" {
		address = "127.0.0.1:8081"
	}
	if smtpAddress := os.Getenv("QIONG_MAILPIT_SMTP_ADDR"); smtpAddress != "" {
		databaseURL := os.Getenv("QIONG_WORKER_DATABASE_URL")
		if databaseURL == "" {
			return errors.New("QIONG_WORKER_DATABASE_URL is required for email delivery")
		}
		key, err := hex.DecodeString(os.Getenv("QIONG_AUTH_KEY"))
		if err != nil || len(key) != 32 {
			return errors.New("QIONG_AUTH_KEY must contain the same 32-byte hex-encoded key as the API")
		}
		codec, err := emailcodec.New(key)
		if err != nil {
			return err
		}
		sender, err := mailpit.New(smtpAddress)
		if err != nil {
			return err
		}
		pool, err := postgres.NewPool(ctx, databaseURL)
		if err != nil {
			return err
		}
		defer pool.Close()
		worker, err := emaildelivery.New(authstore.New(pool), sender, codec, os.Getenv("QIONG_COMMUNITY_ORIGIN"))
		if err != nil {
			return err
		}
		workCtx, cancel := context.WithCancel(ctx)
		stopped := make(chan struct{})
		go func() {
			defer close(stopped)
			worker.Run(workCtx)
		}()
		defer func() {
			cancel()
			<-stopped
		}()
		log.Print("community email delivery enabled")
	} else {
		log.Print("community email delivery disabled: QIONG_MAILPIT_SMTP_ADDR is unset")
	}
	return health.Serve(ctx, "worker", address, health.Handler("worker"))
}
