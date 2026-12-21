package internal

import (
	"errors"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
)

func NewProxyHandler(targetUrl *url.URL, badGatewayPage string, forwardHeaders bool) http.Handler {
	return &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(targetUrl)
			r.Out.Host = r.In.Host

			setXForwarded(r, forwardHeaders)
			restoreOwnedHeaders(r)
		},
		ModifyResponse: func(r *http.Response) error {
			r.Header.Del("X-Request-ID") // We set our own in NewRequestIDHandler
			return nil
		},
		ErrorHandler: ProxyErrorHandler(badGatewayPage),
		Transport:    createProxyTransport(),
	}
}

func ProxyErrorHandler(badGatewayPage string) func(w http.ResponseWriter, r *http.Request, err error) {
	content, err := os.ReadFile(badGatewayPage)
	if err != nil {
		slog.Debug("No custom 502 page found", "path", badGatewayPage)
		content = nil
	}

	return func(w http.ResponseWriter, r *http.Request, err error) {
		slog.Info("Unable to proxy request", "request_id", loggableRequestID(r), "path", r.URL.Path, "error", err)

		if isRequestEntityTooLarge(err) {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}

		if content != nil {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write(content)
		} else {
			w.WriteHeader(http.StatusBadGateway)
		}
	}
}

func setXForwarded(r *httputil.ProxyRequest, forwardHeaders bool) {
	if forwardHeaders {
		r.Out.Header["X-Forwarded-For"] = r.In.Header["X-Forwarded-For"]
	}

	r.SetXForwarded()

	if forwardHeaders {
		// Preserve original headers if we had them
		transferHeader(r, "X-Forwarded-Host")
		transferHeader(r, "X-Forwarded-Proto")
	}
}

// ReverseProxy strips any header the client names in its Connection header,
// as hop-by-hop. That's correct for the client's own headers, but not for the
// ones we set ourselves, so restore those.
func restoreOwnedHeaders(r *httputil.ProxyRequest) {
	transferHeader(r, "X-Request-ID")
	transferHeader(r, "X-Request-Start")
}

func transferHeader(r *httputil.ProxyRequest, name string) {
	if value := r.In.Header.Get(name); value != "" {
		r.Out.Header.Set(name, value)
	}
}

func isRequestEntityTooLarge(err error) bool {
	var maxBytesError *http.MaxBytesError
	return errors.As(err, &maxBytesError)
}

func createProxyTransport() *http.Transport {
	// The default transport requests compressed responses even if the client
	// didn't. If it receives a compressed response but the client wants
	// uncompressed, the transport decompresses the response transparently.
	//
	// Although that seems helpful, it doesn't play well with X-Sendfile
	// responses, as it may result in us being handed a reference to a file on
	// disk that is already compressed, and we'd have to similarly decompress it
	// before serving it to the client. This is wasteful, especially since there
	// was probably an uncompressed version of it on disk already. It's also a bit
	// fiddly to do on the fly without the ability to seek around in the
	// uncompressed content.
	//
	// Compression between us and the upstream server is likely to be of limited
	// use anyway, since we're only proxying from localhost. Given that fact --
	// and the fact that most clients *will* request compressed responses anyway,
	// which makes all of this moot -- our best option is to disable this
	// on-the-fly compression.

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DisableCompression = true

	// We only ever proxy to a single upstream host, so the default limit of 2
	// idle connections per host causes unnecessary reconnects whenever more
	// than two connections become idle. Allow the upstream to use the whole
	// idle pool instead.
	transport.MaxIdleConnsPerHost = transport.MaxIdleConns

	return transport
}
