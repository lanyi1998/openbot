package main

import (
	"errors"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"
)

// Only the group-turn exec receives a credential. The proxy forwards it to one fixed endpoint.
func startGroupDAV(boot bootstrap, addr string) (*http.Server, error) {
	target, err := url.Parse(boot.URL)
	if err != nil || target.Host == "" || !strings.HasSuffix(target.Path, "/execute") {
		return nil, errors.New("invalid group endpoint")
	}
	base := strings.TrimSuffix(target.Path, "/execute") + "/files"
	proxy := &httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			p.Out.URL = &url.URL{Scheme: target.Scheme, Host: target.Host, Path: base + p.In.URL.Path}
			p.Out.Host = target.Host
			p.Out.Header = make(http.Header)
			for _, key := range []string{"Depth", "If-Match", "If-None-Match", "Content-Type", "Range", "If-Range"} {
				if values := p.In.Header.Values(key); len(values) > 0 {
					p.Out.Header[key] = values
				}
			}
			p.Out.Header.Set("Authorization", "Bearer "+boot.FileToken)
		},
		Transport: &http.Transport{ResponseHeaderTimeout: 2 * time.Minute, DisableKeepAlives: true},
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	server := &http.Server{Addr: listener.Addr().String(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Host != listener.Addr().String() || r.Header.Get("Origin") != "" || r.URL.IsAbs() {
				http.Error(w, "Local requests only", http.StatusForbidden)
				return
			}
			proxy.ServeHTTP(w, r)
		}),
	}
	go func() { _ = server.Serve(listener) }()
	return server, nil
}
