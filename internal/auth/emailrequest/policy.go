package emailrequest

import (
	"net"
	"net/http"
	"net/mail"
	"net/netip"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"
)

func normalizeEmail(address string) (string, bool) {
	at := strings.LastIndexByte(address, '@')
	if len(address) > 254 || at <= 0 || at > 64 || at == len(address)-1 {
		return "", false
	}
	for _, character := range address {
		if character < 33 || character > 126 {
			return "", false
		}
	}
	parsed, err := mail.ParseAddress(address)
	if err != nil || parsed.Address != address || parsed.Name != "" {
		return "", false
	}
	domain := strings.ToLower(address[at+1:])
	for _, label := range strings.Split(domain, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return "", false
			}
		}
	}
	return address[:at+1] + domain, true
}

func parseOrigin(value string) (string, bool) {
	origin, err := url.Parse(value)
	if err != nil || origin.Hostname() == "" || origin.User != nil ||
		origin.Path != "" || origin.RawQuery != "" || origin.ForceQuery || strings.Contains(value, "#") {
		return "", false
	}
	host := strings.ToLower(origin.Hostname())
	if origin.Scheme != "https" && !(origin.Scheme == "http" && (host == "localhost" || net.ParseIP(host).IsLoopback())) {
		return "", false
	}
	port := origin.Port()
	if port != "" && !(origin.Scheme == "https" && port == "443" || origin.Scheme == "http" && port == "80") {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return origin.Scheme + "://" + host, true
}

func sitePath(value string) (string, bool) {
	rawPath, _, _ := strings.Cut(value, "?")
	if rawPath == "" || value[0] != '/' || strings.HasPrefix(value, "//") ||
		strings.ContainsAny(value, "\\#") || strings.Contains(rawPath, "%") || path.Clean(rawPath) != rawPath {
		return "", false
	}
	u, err := url.ParseRequestURI(value)
	if err != nil || u.IsAbs() || u.Host != "" || u.Path != rawPath {
		return "", false
	}
	if _, err := url.ParseQuery(u.RawQuery); err != nil {
		return "", false
	}
	return rawPath, true
}

func clientAddress(request *http.Request, proxies []netip.Prefix) (netip.Addr, bool) {
	peer, err := netip.ParseAddrPort(request.RemoteAddr)
	if err != nil {
		return netip.Addr{}, false
	}
	client := peer.Addr().Unmap()
	if !trustedProxy(client, proxies) {
		return client, true
	}
	forwarded := strings.Join(request.Header.Values("X-Forwarded-For"), ",")
	for len(forwarded) > 0 {
		last := strings.LastIndexByte(forwarded, ',')
		client, err = netip.ParseAddr(strings.TrimSpace(forwarded[last+1:]))
		if err != nil || client.Zone() != "" {
			return netip.Addr{}, false
		}
		client = client.Unmap()
		if !trustedProxy(client, proxies) {
			return client, true
		}
		if last == -1 {
			break
		}
		forwarded = forwarded[:last]
	}
	return netip.Addr{}, false
}

func trustedProxy(address netip.Addr, proxies []netip.Prefix) bool {
	for _, proxy := range proxies {
		if proxy.Contains(address) {
			return true
		}
	}
	return false
}

type sourceWindow struct {
	until time.Time
	used  int
}

type sourceLimiter struct {
	mu        sync.Mutex
	bySource  map[netip.Addr]sourceWindow
	perHour   int
	nextSweep time.Time
}

func (l *sourceLimiter) reserve(source netip.Addr, now time.Time) (time.Duration, bool) {
	const maxSources = 8192
	l.mu.Lock()
	defer l.mu.Unlock()
	if !now.Before(l.nextSweep) {
		for source, window := range l.bySource {
			if !now.Before(window.until) {
				delete(l.bySource, source)
			}
		}
		l.nextSweep = now.Add(time.Minute)
	}
	window, found := l.bySource[source]
	if !found && len(l.bySource) >= maxSources {
		return l.nextSweep.Sub(now), false
	}
	if !now.Before(window.until) {
		window = sourceWindow{until: now.Add(time.Hour)}
	}
	if window.used >= l.perHour {
		return window.until.Sub(now), false
	}
	window.used++
	l.bySource[source] = window
	return 0, true
}
