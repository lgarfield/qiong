package authstore

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func localComposeDatabaseURL(ctx context.Context, repo, compose string) (string, error) {
	if _, err := os.Stat(filepath.Join(repo, ".env.local")); err != nil {
		return "", errors.New("could not read .env.local; copy .env.example and set the local PostgreSQL password")
	}
	args := strings.Fields(compose)
	if len(args) == 0 {
		return "", errors.New("the Compose command is empty")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], append(args[1:], "--env-file", ".env.local", "config", "--format", "json")...)
	cmd.Dir = repo
	output, err := cmd.Output()
	if err != nil {
		return "", errors.New("could not read resolved Compose settings; check the Compose command and .env.local")
	}
	return composeDatabaseURL(output)
}

func composeDatabaseURL(output []byte) (string, error) {
	var config struct {
		Services struct {
			Postgres struct {
				Environment struct {
					User     string `json:"POSTGRES_USER"`
					Password string `json:"POSTGRES_PASSWORD"`
				}
				Ports []struct {
					HostIP    string `json:"host_ip"`
					Target    int
					Published string
					Protocol  string
				}
			}
		}
	}
	if err := json.Unmarshal(output, &config); err != nil {
		return "", errors.New("invalid resolved Compose settings")
	}
	postgres := config.Services.Postgres
	if postgres.Environment.User == "" || postgres.Environment.Password == "" {
		return "", errors.New("Compose did not resolve local PostgreSQL credentials; check .env.local")
	}
	for _, port := range postgres.Ports {
		published, err := strconv.ParseUint(port.Published, 10, 16)
		if port.Target != 5432 || port.Protocol != "tcp" ||
			!net.ParseIP(port.HostIP).IsLoopback() || err != nil || published == 0 {
			continue
		}
		connection := url.URL{
			Scheme:   "postgres",
			Host:     net.JoinHostPort(port.HostIP, strconv.FormatUint(published, 10)),
			Path:     "/postgres",
			User:     url.UserPassword(postgres.Environment.User, postgres.Environment.Password),
			RawQuery: "connect_timeout=5&sslmode=disable",
		}
		return connection.String(), nil
	}
	return "", errors.New("Compose must publish PostgreSQL on a loopback TCP port for local tests")
}

func TestComposeDatabaseURL(t *testing.T) {
	config := []byte(`{"services":{"postgres":{
		"environment":{"POSTGRES_USER":"test-user","POSTGRES_PASSWORD":"#test:@%+"},
		"ports":[{"host_ip":"127.0.0.1","target":5432,"published":"55439","protocol":"tcp"}]
	}}}`)
	connection, err := composeDatabaseURL(config)
	mustSucceed(t, err)
	parsed, err := url.Parse(connection)
	mustSucceed(t, err)
	password, _ := parsed.User.Password()
	if parsed.Host != "127.0.0.1:55439" || parsed.Path != "/postgres" ||
		parsed.User.Username() != "test-user" || password != "#test:@%+" {
		t.Fatal("expected the published port and escaped local credentials")
	}

	nonLocal := []byte(strings.ReplaceAll(string(config), "127.0.0.1", "0.0.0.0"))
	if _, err := composeDatabaseURL(nonLocal); err == nil {
		t.Fatal("expected non-loopback port to be rejected")
	}
}
