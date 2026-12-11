package emailrequest

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lgarfield/qiong/internal/auth/emaillink"
)

const Path = "/api/v1/auth/email/request"

type Config struct {
	Origin         string
	ReturnPaths    []string
	TrustedProxies []netip.Prefix
	SourcePerHour  int
}

type Handler struct {
	service *service
	origin  string
	paths   map[string]bool
	proxies []netip.Prefix
	sources sourceLimiter
	now     func() time.Time
}

func New(store challengeStore, key []byte, config Config) (*Handler, error) {
	origin, ok := emaillink.Origin(config.Origin)
	if !ok || config.SourcePerHour < 1 {
		return nil, errors.New("email authentication requires a community origin and a positive source quota")
	}
	paths := map[string]bool{"/": true}
	for _, value := range config.ReturnPaths {
		if parsed, ok := sitePath(value); !ok || parsed != value {
			return nil, errors.New("invalid configured email return path")
		}
		paths[value] = true
	}
	svc, err := newService(store, key)
	if err != nil {
		return nil, err
	}
	return &Handler{
		service: svc, origin: origin, paths: paths, proxies: config.TrustedProxies, now: time.Now,
		sources: sourceLimiter{bySource: make(map[netip.Addr]sourceWindow), perHour: config.SourcePerHour},
	}, nil
}

func (handler *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	requestID := rand.Text()
	w.Header().Set("X-Request-ID", requestID)

	origin, ok := emaillink.Origin(r.Header.Get("Origin"))
	if !ok || origin != handler.origin || len(r.Header.Values("Origin")) != 1 {
		writeProblem(w, http.StatusForbidden, "FORBIDDEN", "请求来源不受信任", requestID)
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeProblem(w, http.StatusBadRequest, "INVALID_REQUEST", "请提交 JSON 请求", requestID)
		return
	}
	source, ok := clientAddress(r, handler.proxies)
	if !ok {
		writeProblem(w, http.StatusForbidden, "FORBIDDEN", "无法验证请求来源", requestID)
		return
	}
	address, returnTo, err := readRequest(http.MaxBytesReader(w, r.Body, 8<<10))
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "INVALID_REQUEST", "请求格式无效", requestID)
		return
	}
	normalized, ok := normalizeEmail(address)
	if !ok || !handler.acceptReturnPath(returnTo) {
		writeProblem(w, http.StatusUnprocessableEntity, "INVALID_INPUT", "邮箱或返回地址无效", requestID)
		return
	}
	now := handler.now()
	if retry, allowed := handler.sources.reserve(source, now); !allowed {
		writeRateLimit(w, requestID, retry)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	retry, err := handler.service.request(ctx, address, normalized, returnTo, now)
	if err != nil {
		writeProblem(w, http.StatusServiceUnavailable, "EMAIL_REQUEST_UNAVAILABLE", "暂时无法受理邮件请求", requestID)
		return
	}
	if retry > 0 {
		writeRateLimit(w, requestID, retry)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (handler *Handler) acceptReturnPath(value *string) bool {
	if value == nil {
		return true
	}
	route, ok := sitePath(*value)
	return ok && utf8.RuneCountInString(*value) <= 1024 && handler.paths[route]
}

func readRequest(body io.Reader) (string, *string, error) {
	decoder := json.NewDecoder(body)
	opening, err := decoder.Token()
	if err != nil || opening != json.Delim('{') {
		return "", nil, errors.New("expected JSON object")
	}
	var email, returnTo *string
	for decoder.More() {
		name, err := decoder.Token()
		if err != nil {
			return "", nil, err
		}
		var target **string
		switch name {
		case "email":
			target = &email
		case "returnTo":
			target = &returnTo
		default:
			return "", nil, errors.New("unknown JSON field")
		}
		if *target != nil {
			return "", nil, errors.New("duplicate JSON field")
		}
		if err := decoder.Decode(target); err != nil || *target == nil {
			return "", nil, errors.New("expected a string")
		}
	}
	if _, err := decoder.Token(); err != nil {
		return "", nil, err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return "", nil, errors.New("expected one JSON object")
	}
	if email == nil {
		return "", returnTo, nil
	}
	return *email, returnTo, nil
}

func writeRateLimit(w http.ResponseWriter, requestID string, retry time.Duration) {
	seconds := retry / time.Second
	if retry%time.Second != 0 {
		seconds++
	}
	w.Header().Set("Retry-After", strconv.FormatInt(int64(max(1, seconds)), 10))
	writeProblem(w, http.StatusTooManyRequests, "RATE_LIMITED", "请求过于频繁，请稍后重试", requestID)
}

func writeProblem(w http.ResponseWriter, status int, code, title, requestID string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(struct {
		Type      string `json:"type"`
		Title     string `json:"title"`
		Status    int    `json:"status"`
		Code      string `json:"code"`
		RequestID string `json:"requestId"`
	}{"urn:qiong:problem:" + strings.ToLower(code), title, status, code, requestID})
}
