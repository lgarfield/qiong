package postgres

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
	"time"
)

// ComposeDatabaseURL reads a loopback connection from the local Compose configuration.
// Leave database empty to use the database configured for the application.
func ComposeDatabaseURL(ctx context.Context, repo, compose, database string) (string, error) {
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
	return composeDatabaseURL(output, database)
}

func composeDatabaseURL(output []byte, database string) (string, error) {
	var config struct {
		Services struct {
			Postgres struct {
				Environment struct {
					User     string `json:"POSTGRES_USER"`
					Password string `json:"POSTGRES_PASSWORD"`
					Database string `json:"POSTGRES_DB"`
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
	if database == "" {
		database = postgres.Environment.Database
	}
	if database == "" {
		return "", errors.New("Compose did not resolve the local PostgreSQL database name")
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
			Path:     "/" + database,
			RawPath:  "/" + url.PathEscape(database),
			User:     url.UserPassword(postgres.Environment.User, postgres.Environment.Password),
			RawQuery: "connect_timeout=5&sslmode=disable",
		}
		return connection.String(), nil
	}
	return "", errors.New("Compose must publish PostgreSQL on a loopback TCP port")
}
