package internal

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHandlerGzipCompression_when_proxying(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.FormatInt(fixtureLength("loremipsum.txt"), 10))
		_, _ = w.Write(fixtureContent("loremipsum.txt"))
	}))
	defer upstream.Close()

	h := NewHandler(handlerOptions(upstream.URL))

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	h.ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Header().Get("Content-Type"), "text/plain")
	assert.Equal(t, "gzip", w.Header().Get("Content-Encoding"))

	transferredSize, _ := strconv.ParseInt(w.Header().Get("Content-Length"), 10, 64)
	assert.Less(t, transferredSize, fixtureLength("loremipsum.txt"))
}

func TestNotHandlerGzipCompression_when_disabled(t *testing.T) {
	fixtureLength := strconv.FormatInt(fixtureLength("loremipsum.txt"), 10)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fixtureLength)
		_, _ = w.Write(fixtureContent("loremipsum.txt"))
	}))
	defer upstream.Close()

	options := handlerOptions(upstream.URL)
	options.gzipCompressionEnabled = false
	h := NewHandler(options)

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	h.ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Header().Get("Content-Type"), "text/plain")
	assert.Empty(t, w.Header().Get("Content-Encoding"))
	assert.Equal(t, fixtureLength, w.Header().Get("Content-Length"))
}

func TestHandlerZstdCompression_when_disabled(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(fixtureContent("loremipsum.txt"))
	}))
	defer upstream.Close()

	options := handlerOptions(upstream.URL)
	options.zstdCompressionEnabled = false
	h := NewHandler(options)

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept-Encoding", "gzip, zstd")
	h.ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "gzip", w.Header().Get("Content-Encoding"))
}

func TestHandlerGzipCompression_is_not_applied_when_not_requested(t *testing.T) {
	fixtureLength := strconv.FormatInt(fixtureLength("loremipsum.txt"), 10)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fixtureLength)
		_, _ = w.Write(fixtureContent("loremipsum.txt"))
	}))
	defer upstream.Close()

	h := NewHandler(handlerOptions(upstream.URL))

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	h.ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Header().Get("Content-Type"), "text/plain")
	assert.Empty(t, w.Header().Get("Content-Encoding"))
	assert.Equal(t, fixtureLength, w.Header().Get("Content-Length"))
}

func TestHandlerGzipCompression_does_not_compress_images(t *testing.T) {
	fixtureLength := strconv.FormatInt(fixtureLength("image.png"), 10)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Content-Length", fixtureLength)
		_, _ = w.Write(fixtureContent("image.png"))
	}))
	defer upstream.Close()

	h := NewHandler(handlerOptions(upstream.URL))

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	h.ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Header().Get("Content-Type"), "image/png")
	assert.NotEqual(t, "gzip", w.Header().Get("Content-Encoding"))
	assert.Equal(t, fixtureLength, w.Header().Get("Content-Length"))
}

func TestHandlerGzipCompression_when_sendfile(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "X-Sendfile", r.Header.Get("X-Sendfile-Type"))

		w.Header().Set("X-Sendfile", fixturePath("loremipsum.txt"))
	}))
	defer upstream.Close()

	h := NewHandler(handlerOptions(upstream.URL))

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	h.ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Header().Get("Content-Type"), "text/plain")
	assert.Equal(t, "gzip", w.Header().Get("Content-Encoding"))

	transferredSize, _ := strconv.ParseInt(w.Header().Get("Content-Length"), 10, 64)
	assert.Less(t, transferredSize, fixtureLength("loremipsum.txt"))
}

func TestHandlerGzipCompression_does_not_compress_sendfile_png(t *testing.T) {
	dir := t.TempDir()
	fileContent := bytes.Repeat([]byte("A"), 2000)
	filename := filepath.Join(dir, "image.png")
	if !assert.NoError(t, os.WriteFile(filename, fileContent, 0644)) {
		return
	}

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "X-Sendfile", r.Header.Get("X-Sendfile-Type"))

		w.Header().Set("X-Sendfile", filename)
	}))
	defer upstream.Close()

	h := NewHandler(handlerOptions(upstream.URL))

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	h.ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "image/png", w.Header().Get("Content-Type"))
	assert.Empty(t, w.Header().Get("Content-Encoding"))
	assert.Equal(t, strconv.Itoa(len(fileContent)), w.Header().Get("Content-Length"))
	assert.Equal(t, fileContent, w.Body.Bytes())
}

func TestHandler_do_not_request_compressed_responses_from_upstream_unless_client_does(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		acceptsGzip := r.Header.Get("Accept-Encoding") == "gzip"
		shouldAcceptGzip := r.URL.Path == "/compressed"

		assert.Equal(t, shouldAcceptGzip, acceptsGzip)
		if acceptsGzip {
			w.Header().Set("Content-Encoding", "gzip")
		}
	}))
	defer upstream.Close()

	h := NewHandler(handlerOptions(upstream.URL))

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/plain", nil)
	h.ServeHTTP(w, r)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Empty(t, w.Header().Get("Content-Encoding"))

	w = httptest.NewRecorder()
	r = httptest.NewRequest("GET", "/compressed", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	h.ServeHTTP(w, r)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "gzip", w.Header().Get("Content-Encoding"))
}

func TestHandlerMaxRequestBody(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer upstream.Close()

	options := handlerOptions(upstream.URL)
	options.maxRequestBody = 10
	h := NewHandler(options)

	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/", bytes.NewReader([]byte("Hello")))
	h.ServeHTTP(w, r)
	assert.Equal(t, http.StatusOK, w.Code)

	w = httptest.NewRecorder()
	r = httptest.NewRequest("POST", "/", bytes.NewReader([]byte("This one is too long")))
	h.ServeHTTP(w, r)
	assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code)

	options.maxRequestBody = 0
	h = NewHandler(options)

	w = httptest.NewRecorder()
	r = httptest.NewRequest("POST", "/", bytes.NewReader([]byte("This one is still long")))
	h.ServeHTTP(w, r)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestHandlerPreserveInboundHostHeaderWhenProxying(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "example.org", r.Host)
	}))
	defer upstream.Close()

	h := NewHandler(handlerOptions(upstream.URL))

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "http://example.org", nil)
	h.ServeHTTP(w, r)
}

func TestHandlerAppendInboundXFFHeaderWhenProxying(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "0.0.0.0, 0.0.0.1", r.Header.Get("X-Forwarded-For"))
	}))
	defer upstream.Close()

	h := NewHandler(handlerOptions(upstream.URL))

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "http://example.org", nil)
	r.RemoteAddr = "0.0.0.1:1234"
	r.Header.Set("X-Forwarded-For", "0.0.0.0")
	h.ServeHTTP(w, r)
}

func TestHandlerXForwardedHeadersWhenProxying(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "1.2.3.4", r.Header.Get("X-Forwarded-For"))
		assert.Equal(t, "example.org", r.Header.Get("X-Forwarded-Host"))
		assert.Equal(t, "https", r.Header.Get("X-Forwarded-Proto"))
	}))
	defer upstream.Close()

	h := NewHandler(handlerOptions(upstream.URL))

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "https://example.org", nil)
	r.RemoteAddr = "1.2.3.4:1234"
	h.ServeHTTP(w, r)
}

func TestHandlerXForwardedHeadersForwardsExistingHeadersWhenForwardingEnabled(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "4.3.2.1, 1.2.3.4", r.Header.Get("X-Forwarded-For"))
		assert.Equal(t, "other.example.com", r.Header.Get("X-Forwarded-Host"))
		assert.Equal(t, "https", r.Header.Get("X-Forwarded-Proto"))
	}))
	defer upstream.Close()

	h := NewHandler(handlerOptions(upstream.URL))

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "http://example.org", nil)
	r.Header.Set("X-Forwarded-For", "4.3.2.1")
	r.Header.Set("X-Forwarded-Proto", "https")
	r.Header.Set("X-Forwarded-Host", "other.example.com")
	r.RemoteAddr = "1.2.3.4:1234"
	h.ServeHTTP(w, r)
}

func TestHandlerXForwardedHeadersDropsExistingHeadersWhenForwardingNotEnabled(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "1.2.3.4", r.Header.Get("X-Forwarded-For"))
		assert.Equal(t, "example.org", r.Header.Get("X-Forwarded-Host"))
		assert.Equal(t, "http", r.Header.Get("X-Forwarded-Proto"))
	}))
	defer upstream.Close()

	options := handlerOptions(upstream.URL)
	options.forwardHeaders = false
	h := NewHandler(options)

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "http://example.org", nil)
	r.Header.Set("X-Forwarded-For", "4.3.2.1")
	r.Header.Set("X-Forwarded-Proto", "https")
	r.Header.Set("X-Forwarded-Host", "other.example.com")
	r.RemoteAddr = "1.2.3.4:1234"
	h.ServeHTTP(w, r)
}

func TestHandlerAddsXRequestStartHeader(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("X-Request-Start")
		assert.NotEmpty(t, header, "X-Request-Start header should be present")
		assert.Regexp(t, `^t=\d+$`, header, "X-Request-Start header should be in format t=msec")
	}))
	defer upstream.Close()

	h := NewHandler(handlerOptions(upstream.URL))

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	h.ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)
}

func TestHandlerAddsXRequestIDHeader(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("X-Request-ID")
		assert.NotEmpty(t, header, "X-Request-ID header should be present")
		_, err := uuid.Parse(header)
		assert.NoError(t, err, "X-Request-ID header should be a UUID")
	}))
	defer upstream.Close()

	h := NewHandler(handlerOptions(upstream.URL))

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	h.ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)
}

func TestHandlerForwardsExistingXRequestIDHeaderWhenForwardingEnabled(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "id-from-downstream", r.Header.Get("X-Request-ID"))
	}))
	defer upstream.Close()

	h := NewHandler(handlerOptions(upstream.URL))

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("X-Request-ID", "id-from-downstream")
	h.ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)
}

func TestHandlerReplacesExistingXRequestIDHeaderWhenForwardingNotEnabled(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("X-Request-ID")
		assert.NotEqual(t, "id-from-client", header)
		_, err := uuid.Parse(header)
		assert.NoError(t, err, "X-Request-ID header should be a UUID")
	}))
	defer upstream.Close()

	options := handlerOptions(upstream.URL)
	options.forwardHeaders = false
	h := NewHandler(options)

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("X-Request-ID", "id-from-client")
	h.ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)
}

func TestHandlerSetsXRequestIDResponseHeaderIgnoringUpstreamEcho(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-ID", "id-from-upstream")
	}))
	defer upstream.Close()

	h := NewHandler(handlerOptions(upstream.URL))

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	h.ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)

	values := w.Header().Values("X-Request-ID")
	assert.Len(t, values, 1)
	_, err := uuid.Parse(values[0])
	assert.NoError(t, err)
}

func TestHandlerSetsFreshXRequestIDOnCachedResponses(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=60")
		w.Header().Set("X-Request-ID", r.Header.Get("X-Request-ID"))
		_, _ = w.Write([]byte("cacheable response"))
	}))
	defer upstream.Close()

	h := NewHandler(handlerOptions(upstream.URL))

	serveRequest := func() (string, string) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/", nil)
		h.ServeHTTP(w, r)

		assert.Equal(t, http.StatusOK, w.Code)
		return w.Header().Get("X-Cache"), w.Header().Get("X-Request-ID")
	}

	firstCache, firstID := serveRequest()
	secondCache, secondID := serveRequest()

	assert.Equal(t, "miss", firstCache)
	assert.Equal(t, "hit", secondCache)
	assert.NotEmpty(t, firstID)
	assert.NotEmpty(t, secondID)
	assert.NotEqual(t, firstID, secondID)
}

func TestHandlerRestoresItsHeadersNamedInConnectionHeader(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.NotEmpty(t, r.Header.Get("X-Request-ID"), "X-Request-ID header should be present")
		assert.NotEmpty(t, r.Header.Get("X-Request-Start"), "X-Request-Start header should be present")
	}))
	defer upstream.Close()

	h := NewHandler(handlerOptions(upstream.URL))

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Connection", "X-Request-ID, X-Request-Start")
	h.ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)
}

func TestHandlerAllowsFlushingTheResponseBody(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: event\n\n")
		w.(http.Flusher).Flush()

	}))
	defer upstream.Close()

	h := NewHandler(handlerOptions(upstream.URL))

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	h.ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "text/event-stream", w.Header().Get("Content-Type"))
	assert.True(t, w.Flushed)
}

func TestHandlerDoesNotCachePartialResponsesToRangeRequestsSplitAcrossLines(t *testing.T) {
	// Like Puma and Rack, join every Range line together and serve the range.
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=60")
		if strings.Contains(strings.Join(r.Header.Values("Range"), ", "), "bytes=0-4") {
			w.Header().Set("Content-Range", "bytes 0-4/10")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte("01234"))
		} else {
			_, _ = w.Write([]byte("0123456789"))
		}
	}))
	defer upstream.Close()

	server := httptest.NewServer(NewHandler(handlerOptions(upstream.URL)))
	defer server.Close()

	resp, body := rawRequest(t, server, "GET /asset.txt HTTP/1.1", "Range: ", "Range: bytes=0-4")
	assert.Equal(t, http.StatusPartialContent, resp.StatusCode)
	assert.Equal(t, "01234", body)
	assert.Equal(t, "bypass", resp.Header.Get("X-Cache"))

	for _, expectedHit := range []string{"miss", "hit"} {
		resp, body = rawRequest(t, server, "GET /asset.txt HTTP/1.1")
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "0123456789", body)
		assert.Equal(t, expectedHit, resp.Header.Get("X-Cache"))
	}
}

func TestHandlerDoesNotCachePartialResponsesToOtherRangeSpellings(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=60")
		if strings.Contains(strings.Join(r.Header.Values("Range"), ", "), "bytes=0-4") {
			w.Header().Set("Content-Range", "bytes 0-4/10")
			w.Header().Set("Content-Length", "5")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte("01234"))
		} else {
			w.Header().Set("Content-Length", "10")
			_, _ = w.Write([]byte("0123456789"))
		}
	}))
	defer upstream.Close()

	tests := map[string]struct {
		method string
		lines  []string
	}{
		"lowercase header":     {"GET", []string{"range: bytes=0-4"}},
		"HEAD":                 {"HEAD", []string{"Range: bytes=0-4"}},
		"HEAD split":           {"HEAD", []string{"Range: ", "Range: bytes=0-4"}},
		"lowercase split HEAD": {"HEAD", []string{"range: ", "range: bytes=0-4"}},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(NewHandler(handlerOptions(upstream.URL)))
			defer server.Close()

			resp, _ := rawRequest(t, server, append([]string{tc.method + " /asset.txt HTTP/1.1"}, tc.lines...)...)
			assert.Equal(t, http.StatusPartialContent, resp.StatusCode)
			assert.Equal(t, "bypass", resp.Header.Get("X-Cache"))

			for _, expectedHit := range []string{"miss", "hit"} {
				resp, _ = rawRequest(t, server, tc.method+" /asset.txt HTTP/1.1")
				assert.Equal(t, http.StatusOK, resp.StatusCode)
				assert.Equal(t, "10", resp.Header.Get("Content-Length"))
				assert.Empty(t, resp.Header.Get("Content-Range"))
				assert.Equal(t, expectedHit, resp.Header.Get("X-Cache"))
			}
		})
	}
}

func TestHandlerKeysCacheOnTheForwardedQuery(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=60")
		_, _ = w.Write([]byte(r.RequestURI))
	}))
	defer upstream.Close()

	server := httptest.NewServer(NewHandler(handlerOptions(upstream.URL)))
	defer server.Close()

	_, body := rawRequest(t, server, "GET /y? HTTP/1.1")
	assert.Equal(t, "/y?", body)

	resp, body := rawRequest(t, server, "GET /y HTTP/1.1")
	assert.Equal(t, "/y", body)
	assert.Equal(t, "miss", resp.Header.Get("X-Cache"))
}

func TestHandlerKeysCacheOnTheForwardedPath(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=60")
		_, _ = w.Write([]byte(r.URL.EscapedPath()))
	}))
	defer upstream.Close()

	server := httptest.NewServer(NewHandler(handlerOptions(upstream.URL)))
	defer server.Close()

	_, body := rawRequest(t, server, "GET /files/a%2Fb HTTP/1.1")
	assert.Equal(t, "/files/a%2Fb", body)

	resp, body := rawRequest(t, server, "GET /files/a/b HTTP/1.1")
	assert.Equal(t, "/files/a/b", body)
	assert.Equal(t, "miss", resp.Header.Get("X-Cache"))
}

func TestHandlerDoesNotCacheRequestsWithoutAPath(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=60")
		_, _ = w.Write([]byte(r.RequestURI))
	}))
	defer upstream.Close()

	server := httptest.NewServer(NewHandler(handlerOptions(upstream.URL)))
	defer server.Close()

	resp, body := rawRequest(t, server, "GET a:b:one HTTP/1.1")
	assert.Equal(t, "b:one", body)
	assert.Equal(t, "bypass", resp.Header.Get("X-Cache"))

	resp, body = rawRequest(t, server, "GET a:b:two HTTP/1.1")
	assert.Equal(t, "b:two", body)
	assert.Equal(t, "bypass", resp.Header.Get("X-Cache"))
}

func TestHandlerDoesNotCacheRequestsWithUnderscoresInHeaderNames(t *testing.T) {
	// Like a Rails app behind Puma: the XHR branch renders without its layout,
	// and Puma reads `X_Requested_With` as `X-Requested-With` when the request
	// has no dashed spelling.
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Vary", "Accept, X-Requested-With")
		w.Header().Set("Cache-Control", "public, max-age=600")
		if pumaHeader(r, "X-Requested-With") == "XMLHttpRequest" {
			_, _ = w.Write([]byte("fragment"))
		} else {
			_, _ = w.Write([]byte("page"))
		}
	}))
	defer upstream.Close()

	tests := map[string][]string{
		"underscore spelling":            {"X_Requested_With: XMLHttpRequest"},
		"lower-case underscore spelling": {"x_requested_with: XMLHttpRequest"},
		"mixed spelling":                 {"X-Requested_With: XMLHttpRequest"},
	}

	for name, lines := range tests {
		t.Run(name+", before the page is cached", func(t *testing.T) {
			server := httptest.NewServer(NewHandler(handlerOptions(upstream.URL)))
			defer server.Close()

			resp, body := rawRequest(t, server, append([]string{"GET /page HTTP/1.1", "Accept: text/html"}, lines...)...)
			assert.Equal(t, "fragment", body)
			assert.Equal(t, "bypass", resp.Header.Get("X-Cache"))

			for _, expectedHit := range []string{"miss", "hit"} {
				resp, body = rawRequest(t, server, "GET /page HTTP/1.1", "Accept: text/html")
				assert.Equal(t, "page", body)
				assert.Equal(t, expectedHit, resp.Header.Get("X-Cache"))
			}
		})

		t.Run(name+", after the page is cached", func(t *testing.T) {
			server := httptest.NewServer(NewHandler(handlerOptions(upstream.URL)))
			defer server.Close()

			resp, body := rawRequest(t, server, "GET /page HTTP/1.1", "Accept: text/html")
			assert.Equal(t, "page", body)
			assert.Equal(t, "miss", resp.Header.Get("X-Cache"))

			resp, body = rawRequest(t, server, append([]string{"GET /page HTTP/1.1", "Accept: text/html"}, lines...)...)
			assert.Equal(t, "fragment", body)
			assert.Equal(t, "bypass", resp.Header.Get("X-Cache"))
		})
	}

	t.Run("the dashed spelling is still cached as its own variant", func(t *testing.T) {
		server := httptest.NewServer(NewHandler(handlerOptions(upstream.URL)))
		defer server.Close()

		for _, step := range []struct {
			lines       []string
			body, cache string
		}{
			{[]string{"X-Requested-With: XMLHttpRequest"}, "fragment", "miss"},
			{nil, "page", "miss"},
			{[]string{"X-Requested-With: XMLHttpRequest"}, "fragment", "hit"},
			{nil, "page", "hit"},
		} {
			resp, body := rawRequest(t, server, append([]string{"GET /page HTTP/1.1", "Accept: text/html"}, step.lines...)...)
			assert.Equal(t, step.body, body)
			assert.Equal(t, step.cache, resp.Header.Get("X-Cache"))
		}
	})
}

// Helpers

// rawRequest writes the request lines exactly as given, so that tests can
// send things a client would normally tidy up, such as repeated or empty
// headers, or escapes in the path.
func rawRequest(t *testing.T, server *httptest.Server, lines ...string) (*http.Response, string) {
	t.Helper()

	conn, err := net.Dial("tcp", server.Listener.Addr().String())
	require.NoError(t, err)
	defer conn.Close()

	lines = append(lines, "Host: example.com", "Connection: close")
	_, err = conn.Write([]byte(strings.Join(lines, "\r\n") + "\r\n\r\n"))
	require.NoError(t, err)

	method, _, _ := strings.Cut(lines[0], " ")
	resp, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: method})
	require.NoError(t, err)
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	return resp, string(body)
}

func handlerOptions(targetUrl string) HandlerOptions {
	url, _ := url.Parse(targetUrl)

	return HandlerOptions{
		cache:                    NewMemoryCache(defaultCacheSize, defaultMaxCacheItemSizeBytes),
		targetUrl:                url,
		xSendfileEnabled:         true,
		gzipCompressionEnabled:   true,
		zstdCompressionEnabled:   true,
		maxCacheableResponseBody: 1024,
		badGatewayPage:           "",
		forwardHeaders:           true,
		logRequests:              true,
	}
}
