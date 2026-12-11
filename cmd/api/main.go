package main

import (
	"context"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/lgarfield/qiong/internal/auth/authstore"
	"github.com/lgarfield/qiong/internal/auth/emailrequest"
	"github.com/lgarfield/qiong/internal/platform/health"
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
	address := os.Getenv("QIONG_API_ADDR")
	if address == "" {
		address = "127.0.0.1:8080"
	}
	mux := http.NewServeMux()
	mux.Handle("/", health.Handler("api"))
	databaseURL := os.Getenv("QIONG_AUTH_DATABASE_URL")
	if databaseURL != "" {
		key, err := hex.DecodeString(os.Getenv("QIONG_AUTH_KEY"))
		if err != nil || len(key) != 32 {
			return errors.New("QIONG_AUTH_KEY must contain a 32-byte hex-encoded key")
		}
		config, err := emailRequestConfig()
		if err != nil {
			return err
		}
		pool, err := postgres.NewPool(ctx, databaseURL)
		if err != nil {
			return err
		}
		defer pool.Close()
		handler, err := emailrequest.New(authstore.New(pool), key, config)
		if err != nil {
			return err
		}
		mux.Handle(http.MethodPost+" "+emailrequest.Path, handler)
		log.Print("community email request enabled")
	}
	return health.Serve(ctx, "api", address, mux)
}

func emailRequestConfig() (emailrequest.Config, error) {
	config := emailrequest.Config{Origin: os.Getenv("QIONG_COMMUNITY_ORIGIN")}
	quota, err := strconv.Atoi(os.Getenv("QIONG_AUTH_SOURCE_PER_HOUR"))
	if err != nil || quota < 1 {
		return config, errors.New("QIONG_AUTH_SOURCE_PER_HOUR must be a positive integer")
	}
	config.SourcePerHour = quota
	for _, value := range strings.Split(os.Getenv("QIONG_AUTH_TRUSTED_PROXIES"), ",") {
		if value = strings.TrimSpace(value); value != "" {
			prefix, err := netip.ParsePrefix(value)
			if err != nil {
				return config, errors.New("QIONG_AUTH_TRUSTED_PROXIES must contain comma-separated network prefixes")
			}
			config.TrustedProxies = append(config.TrustedProxies, prefix.Masked())
		}
	}
	for _, value := range strings.Split(os.Getenv("QIONG_AUTH_RETURN_PATHS"), ",") {
		if value = strings.TrimSpace(value); value != "" {
			config.ReturnPaths = append(config.ReturnPaths, value)
		}
	}
	return config, nil
}
