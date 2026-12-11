// Command devauth supplies local database and key settings to scripts/dev.sh.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/lgarfield/qiong/internal/platform/postgres"
)

func main() {
	connection, err := postgres.ComposeDatabaseURL(context.Background(), ".", os.Getenv("QIONG_DEV_COMPOSE"), "")
	if err != nil {
		log.Fatal(err)
	}
	key, err := localKey(".local", os.Getenv("QIONG_AUTH_KEY"))
	if err != nil {
		log.Fatal(err)
	}
	if _, err := fmt.Fprintf(os.Stdout, "%s%c%s%c", connection, 0, key, 0); err != nil {
		log.Fatal(err)
	}
}

func localKey(directory, configured string) (string, error) {
	if configured != "" {
		return checkedKey(configured)
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		return "", err
	}
	filename := filepath.Join(directory, "auth-key")
	raw, err := os.ReadFile(filename)
	if err == nil {
		return checkedKey(string(raw))
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	temp, err := os.CreateTemp(directory, "auth-key-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(temp.Name())
	var key [32]byte
	rand.Read(key[:])
	_, writeErr := temp.WriteString(hex.EncodeToString(key[:]))
	closeErr := temp.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return "", err
	}
	if err := os.Link(temp.Name(), filename); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	raw, err = os.ReadFile(filename)
	if err != nil {
		return "", err
	}
	return checkedKey(string(raw))
}

func checkedKey(key string) (string, error) {
	decoded, err := hex.DecodeString(key)
	if err != nil || len(decoded) != 32 {
		return "", errors.New("local email authentication key must be 32 bytes encoded as hex")
	}
	return key, nil
}
