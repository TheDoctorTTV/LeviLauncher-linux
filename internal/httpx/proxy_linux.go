//go:build linux

package httpx

import (
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"golang.org/x/net/http/httpproxy"
)

// On Linux there is no single system proxy store to query (macOS uses scutil,
// Windows uses WinINet), so proxies come only from the standard environment
// variables: HTTP_PROXY, HTTPS_PROXY, ALL_PROXY and NO_PROXY (and their
// lowercase forms). With none set, connections go direct.

func newBaseTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = proxyFromLinuxEnvironment
	return t
}
func newBlockingBaseTransport() *http.Transport { return newBaseTransport() }

// NewDirectClient is used only as a fallback for native Xbox token exchanges.
// It retains the normal certificate checks and headers, and has its own pool.
func NewDirectClient(timeout time.Duration) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &http.Client{Transport: &defaultHeaderTransport{base: transport}, Timeout: timeout}
}

// UsesSystemProxy reports whether a request is routed by an automatic system
// proxy. On Linux every proxy is set explicitly through the environment, and a
// caller must never bypass an explicit proxy, so this is always false.
func UsesSystemProxy(*http.Request) bool { return false }

// ProxyForRequest reports the same effective proxy used by the Linux transport.
func ProxyForRequest(req *http.Request) (*url.URL, error) {
	return proxyFromLinuxEnvironment(req)
}

func proxyFromLinuxEnvironment(req *http.Request) (*url.URL, error) {
	if isImplicitDirectHost(strings.ToLower(req.URL.Hostname())) {
		return nil, nil
	}
	if err := req.Context().Err(); err != nil {
		return nil, err
	}
	return linuxProxyConfig().ProxyFunc()(req.URL)
}

// linuxProxyConfig reads the environment proxy settings and, unlike
// httpproxy.FromEnvironment alone, also honours ALL_PROXY as the fallback for
// both schemes, as curl and most desktop tools do.
func linuxProxyConfig() *httpproxy.Config {
	cfg := httpproxy.FromEnvironment()
	all := os.Getenv("ALL_PROXY")
	if all == "" {
		all = os.Getenv("all_proxy")
	}
	if cfg.HTTPProxy == "" {
		cfg.HTTPProxy = all
	}
	if cfg.HTTPSProxy == "" {
		cfg.HTTPSProxy = all
	}
	return cfg
}
