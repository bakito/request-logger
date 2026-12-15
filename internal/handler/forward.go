package handler

import (
	"bytes"
	"crypto/tls"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/bakito/request-logger/internal/common"
)

var skippedHeaders = map[string]bool{
	// skip encoding
	"Accept-Encoding": true,
}

// forwardClient is shared by all requests, so that upstream connections are reused.
var forwardClient = &http.Client{
	Transport: &http.Transport{
		// #nosec G402 we allow insecure
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		IdleConnTimeout: 90 * time.Second,
	},
	// pass redirects to the client instead of following them
	CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

// ForwardFor forward and log request and response.
func ForwardFor(target string, disableLogger, withTLS bool) func(w http.ResponseWriter, req *http.Request) {
	return func(w http.ResponseWriter, req *http.Request) {
		// we need to buffer the body if we want to read it here and send it
		// in the request.
		body, err := io.ReadAll(req.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		// you can reassign the body if you need to parse it as multipart
		req.Body = io.NopCloser(bytes.NewReader(body))

		forwardURL := targetURL(target, req.URL)
		// #nosec G704 the host is defined by the target, requests can only change path and query
		proxyReq, err := http.NewRequestWithContext(req.Context(), req.Method, forwardURL, bytes.NewReader(body))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}

		proxyReq.Header = req.Header.Clone()
		for h := range skippedHeaders {
			proxyReq.Header.Del(h)
		}
		if withTLS {
			proxyReq.Header.Set("X-Forwarded-Proto", "https")
		} else {
			proxyReq.Header.Set("X-Forwarded-Proto", "http")
		}

		proxyReq.Header.Set("X-Forwarded-For", readUserIP(req))
		proxyReq.Header.Add("X-Forwarded-Host", req.Host)

		// #nosec G704 the host is defined by the target, requests can only change path and query
		resp, err := forwardClient.Do(proxyReq)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer func() {
			_ = resp.Body.Close()
		}()

		cookies := responseCookies(proxyReq, resp, req)
		for i, c := range cookies {
			if i == 0 {
				resp.Header.Set("Set-Cookie", c.String())
			} else {
				resp.Header.Add("Set-Cookie", c.String())
			}
		}

		if !disableLogger {
			// #nosec G706 the purpose is to log the unmodified response
			log.Printf(
				"%s (Response): %s\n%s\n",
				common.HeaderReqNo,
				w.Header().Get(common.HeaderReqNo),
				common.DumpResponse(resp),
			)
		}

		if location, ok := proxyLocation(target, resp); ok {
			resp.Header.Set("Location", location)
		}

		for k, vs := range resp.Header {
			for i, v := range vs {
				if i == 0 {
					w.Header().Set(k, v)
				} else {
					w.Header().Add(k, v)
				}
			}
		}

		respBody, err := io.ReadAll(resp.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		// the status must be written before the body, otherwise it is always 200
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(respBody)
	}
}

func responseCookies(fromReq *http.Request, fromResp *http.Response, to *http.Request) []*http.Cookie {
	// cookie domains never contain a port
	host := (&url.URL{Host: to.Host}).Hostname()
	upstream := fromReq.URL.Hostname()
	cookies := fromResp.Cookies()
	for i := range cookies {
		if strings.EqualFold(upstream, strings.TrimPrefix(cookies[i].Domain, ".")) {
			// #nosec G124 the attributes are defined by the upstream server
			cookies[i].Domain = host
		}
	}
	return cookies
}

func readUserIP(r *http.Request) string {
	ipAddress := r.Header.Get("X-Real-IP")
	if ipAddress == "" {
		ipAddress = r.Header.Get("X-Forwarded-For")
	}
	if ipAddress == "" {
		ipAddress = r.RemoteAddr
		if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
			ipAddress = host
		}
	}
	return ipAddress
}

// proxyLocation translates a redirect within the target to a path on this server, so that the client does not bypass it.
// Redirects to anywhere else are not translated.
func proxyLocation(target string, resp *http.Response) (string, bool) {
	// resolves relative locations against the request URL
	location, err := resp.Location()
	if err != nil {
		return "", false
	}
	base, err := url.Parse(target)
	if err != nil || location.Scheme != base.Scheme || !strings.EqualFold(location.Host, base.Host) {
		return "", false
	}

	path, ok := strings.CutPrefix(location.EscapedPath(), strings.TrimRight(base.EscapedPath(), "/"))
	if !ok || (path != "" && path[0] != '/') {
		return "", false
	}

	// exactly one leading slash, as //foo would be a redirect to the host foo
	result := "/" + strings.TrimLeft(path, "/")
	if location.RawQuery != "" {
		result += "?" + location.RawQuery
	}
	if location.Fragment != "" {
		result += "#" + location.EscapedFragment()
	}
	return result, true
}

// targetURL appends path and query of the request to the target, keeping the original encoding.
func targetURL(target string, u *url.URL) string {
	result := strings.TrimRight(target, "/") + "/" + strings.TrimLeft(u.EscapedPath(), "/")
	if u.RawQuery != "" {
		result += "?" + u.RawQuery
	}
	return result
}
