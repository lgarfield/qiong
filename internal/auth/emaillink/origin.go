package emaillink

import (
	"net"
	"net/url"
	"strings"
)

func Origin(value string) (string, bool) {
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

func Confirmation(origin, token string) string {
	return origin + "/auth/email/confirm#token=" + url.QueryEscape(token)
}
