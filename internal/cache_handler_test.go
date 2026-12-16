package internal

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestCacheHandler_caching(t *testing.T) {
	tests := map[string]struct {
		req                 *http.Request
		cacheControl        string
		expectedResponses   []string
		expectedHits        []string
		expectedCacheLength int
	}{
		"cacheable": {
			httptest.NewRequest("GET", "http://example.com", nil),
			"public, max-age=60",
			[]string{"Hello 1", "Hello 1", "Hello 1"},
			[]string{"miss", "hit", "hit"},
			1,
		},
		"cacheable with s-maxage": {
			httptest.NewRequest("GET", "http://example.com", nil),
			"public, s-maxage=60",
			[]string{"Hello 1", "Hello 1", "Hello 1"},
			[]string{"miss", "hit", "hit"},
			1,
		},
		"uncacheable response": {
			httptest.NewRequest("GET", "http://example.com", nil),
			"private",
			[]string{"Hello 1", "Hello 2", "Hello 3"},
			[]string{"miss", "miss", "miss"},
			0,
		},
		"uncacheable response due to no-store": {
			httptest.NewRequest("GET", "http://example.com", nil),
			"public, no-store, max-age=60",
			[]string{"Hello 1", "Hello 2", "Hello 3"},
			[]string{"miss", "miss", "miss"},
			0,
		},
		"uncacheable request": {
			httptest.NewRequest("POST", "http://example.com", nil),
			"public, max-age=60",
			[]string{"Hello 1", "Hello 2", "Hello 3"},
			[]string{"bypass", "bypass", "bypass"},
			0,
		},
		"uncacheable request due to long cache key": {
			httptest.NewRequest("GET", "http://example.com/?q="+strings.Repeat("a", 9*KB), nil),
			"public, max-age=60",
			[]string{"Hello 1", "Hello 2", "Hello 3"},
			[]string{"bypass", "bypass", "bypass"},
			0,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			cache := newTestCache()
			counter := 0
			hits := []string{}

			handler := NewCacheHandler(cache, 1024, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				counter++
				w.Header().Set("Cache-Control", tc.cacheControl)
				fmt.Fprintf(w, "Hello %d", counter)
			}))

			for _, expectedResponse := range tc.expectedResponses {
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, tc.req)
				hits = append(hits, w.Result().Header.Get("X-Cache"))

				assert.Equal(t, expectedResponse, w.Body.String())
			}

			assert.Equal(t, tc.expectedHits, hits)
			assert.Equal(t, tc.expectedCacheLength, len(cache.items))
		})
	}
}

func TestCacheHandler_keying(t *testing.T) {
	tests := map[string]struct {
		paths        []string
		methods      []string
		expectedHits []string
	}{
		"path": {
			[]string{"http://example.com/one", "http://example.com/two", "http://example.com/three", "http://example.com/three"},
			[]string{http.MethodGet, http.MethodGet, http.MethodGet, http.MethodGet},
			[]string{"miss", "miss", "miss", "hit"},
		},
		"query string": {
			[]string{"http://example.com?name=kevin", "http://example.com?name=kevin", "http://example.com?name=bob"},
			[]string{http.MethodGet, http.MethodGet, http.MethodGet},
			[]string{"miss", "hit", "miss"},
		},
		"query string ordering": {
			[]string{"http://example.com?a=1&b=2", "http://example.com?a=1&b=2", "http://example.com?b=2&a=1"},
			[]string{http.MethodGet, http.MethodGet, http.MethodGet},
			[]string{"miss", "hit", "miss"},
		},
		"query string encoding": {
			[]string{"http://example.com?a=%41", "http://example.com?a=A", "http://example.com?a=%41", "http://example.com?a", "http://example.com?a="},
			[]string{http.MethodGet, http.MethodGet, http.MethodGet, http.MethodGet, http.MethodGet},
			[]string{"miss", "miss", "hit", "miss", "miss"},
		},
		"empty query string": {
			[]string{"http://example.com/y", "http://example.com/y?", "http://example.com/y", "http://example.com/y?"},
			[]string{http.MethodGet, http.MethodGet, http.MethodGet, http.MethodGet},
			[]string{"miss", "miss", "hit", "hit"},
		},
		"query string with semicolon": {
			[]string{"http://example.com/a.js", "http://example.com/a.js?;", "http://example.com/a.js?x;y"},
			[]string{http.MethodGet, http.MethodGet, http.MethodGet},
			[]string{"miss", "miss", "miss"},
		},
		"encoded path": {
			[]string{"http://example.com/files/a%2Fb", "http://example.com/files/a/b", "http://example.com/files/a%2Fb", "http://example.com/files/a/b"},
			[]string{http.MethodGet, http.MethodGet, http.MethodGet, http.MethodGet},
			[]string{"miss", "miss", "hit", "hit"},
		},
		"encoded path with unreserved characters": {
			[]string{"http://example.com/%61bc", "http://example.com/abc"},
			[]string{http.MethodGet, http.MethodGet},
			[]string{"miss", "miss"},
		},
		"method": {
			[]string{"http://example.com/one", "http://example.com/one", "http://example.com/one"},
			[]string{http.MethodGet, http.MethodHead, http.MethodPost},
			[]string{"miss", "miss", "bypass"},
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			cache := newTestCache()
			handler := NewCacheHandler(cache, 1024, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Cache-Control", "public, max-age=60")
				_, _ = w.Write([]byte("Hello"))
			}))

			hits := []string{}

			for i, url := range tc.paths {
				w := httptest.NewRecorder()
				r := httptest.NewRequest(tc.methods[i], url, nil)
				handler.ServeHTTP(w, r)

				hits = append(hits, w.Result().Header.Get("X-Cache"))
			}

			assert.Equal(t, tc.expectedHits, hits)
		})
	}
}

func TestCacheHandler_vary_header(t *testing.T) {
	cache := newTestCache()
	handler := NewCacheHandler(cache, 1024, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		contentType := r.Header.Get("Accept")
		w.Header().Set("Vary", "Accept")
		w.Header().Set("Cache-Control", "public, max-age=600")
		w.Header().Set("Content-Type", contentType)
		_, _ = w.Write([]byte(contentType))
	}))

	doReq := func(accept string, other string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "http://example.com", nil)
		r.Header.Set("Accept", accept)
		r.Header.Set("Other", other)
		handler.ServeHTTP(w, r)
		return w
	}

	resp := doReq("application/json", "a")
	assert.Equal(t, "application/json", resp.Body.String())
	assert.Equal(t, "miss", resp.Header().Get("X-Cache"))

	resp = doReq("application/json", "b")
	assert.Equal(t, "application/json", resp.Body.String())
	assert.Equal(t, "hit", resp.Header().Get("X-Cache"))

	resp = doReq("text/plain", "a")
	assert.Equal(t, "text/plain", resp.Body.String())
	assert.Equal(t, "miss", resp.Header().Get("X-Cache"))

	resp = doReq("text/plain", "a")
	assert.Equal(t, "text/plain", resp.Body.String())
	assert.Equal(t, "hit", resp.Header().Get("X-Cache"))

	resp = doReq("application/json", "b")
	assert.Equal(t, "application/json", resp.Body.String())
	assert.Equal(t, "hit", resp.Header().Get("X-Cache"))
}

func TestCacheHandler_vary_header_across_lines(t *testing.T) {
	for name, vary := range map[string][]string{
		"accept first": {"Accept", "Cookie"},
		"cookie first": {"Cookie", "Accept"},
	} {
		t.Run(name, func(t *testing.T) {
			cache := newTestCache()
			handler := NewCacheHandler(cache, 1024, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header()["Vary"] = vary
				w.Header().Set("Cache-Control", "public, max-age=600")
				_, _ = w.Write([]byte(r.Header.Get("Cookie")))
			}))

			doReq := func(cookie string) *httptest.ResponseRecorder {
				w := httptest.NewRecorder()
				r := httptest.NewRequest("GET", "http://example.com", nil)
				r.Header.Set("Accept", "text/html")
				r.Header.Set("Cookie", cookie)
				handler.ServeHTTP(w, r)
				return w
			}

			resp := doReq("session=1")
			assert.Equal(t, "session=1", resp.Body.String())
			assert.Equal(t, "miss", resp.Header().Get("X-Cache"))

			resp = doReq("session=2")
			assert.Equal(t, "session=2", resp.Body.String())
			assert.Equal(t, "miss", resp.Header().Get("X-Cache"))

			resp = doReq("session=1")
			assert.Equal(t, "session=1", resp.Body.String())
			assert.Equal(t, "hit", resp.Header().Get("X-Cache"))
		})
	}
}

func TestCacheHandler_vary_header_with_duplicate_request_headers(t *testing.T) {
	cache := newTestCache()
	handler := NewCacheHandler(cache, 1024, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Vary", "Accept")
		w.Header().Set("Cache-Control", "public, max-age=600")
		_, _ = w.Write([]byte(strings.Join(r.Header.Values("Accept"), ", ")))
	}))

	doReq := func(accept ...string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "http://example.com", nil)
		r.Header["Accept"] = accept
		handler.ServeHTTP(w, r)
		return w
	}

	resp := doReq("text/html")
	assert.Equal(t, "text/html", resp.Body.String())
	assert.Equal(t, "miss", resp.Header().Get("X-Cache"))

	resp = doReq("text/html", "application/json")
	assert.Equal(t, "text/html, application/json", resp.Body.String())
	assert.Equal(t, "miss", resp.Header().Get("X-Cache"))

	resp = doReq("text/html")
	assert.Equal(t, "text/html", resp.Body.String())
	assert.Equal(t, "hit", resp.Header().Get("X-Cache"))

	resp = doReq("text/html", "application/json")
	assert.Equal(t, "text/html, application/json", resp.Body.String())
	assert.Equal(t, "hit", resp.Header().Get("X-Cache"))
}

func TestCacheHandler_vary_header_that_changes_between_responses(t *testing.T) {
	cache := newTestCache()
	handler := NewCacheHandler(cache, 1024, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=600")
		if r.Header.Get("Accept") == "application/json" {
			w.Header().Set("Vary", "Accept")
			_, _ = w.Write([]byte("json"))
		} else {
			w.Header().Set("Vary", "Cookie")
			_, _ = w.Write([]byte(r.Header.Get("Cookie")))
		}
	}))

	doReq := func(accept, cookie string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "http://example.com", nil)
		r.Header.Set("Accept", accept)
		r.Header.Set("Cookie", cookie)
		handler.ServeHTTP(w, r)
		return w
	}

	resp := doReq("application/json", "user=alice")
	assert.Equal(t, "json", resp.Body.String())
	assert.Equal(t, "miss", resp.Header().Get("X-Cache"))

	resp = doReq("text/html", "user=alice")
	assert.Equal(t, "user=alice", resp.Body.String())
	assert.Equal(t, "miss", resp.Header().Get("X-Cache"))

	resp = doReq("text/html", "user=bob")
	assert.Equal(t, "user=bob", resp.Body.String())
	assert.Equal(t, "miss", resp.Header().Get("X-Cache"))

	resp = doReq("text/html", "user=bob")
	assert.Equal(t, "user=bob", resp.Body.String())
	assert.Equal(t, "hit", resp.Header().Get("X-Cache"))
}

func TestCacheHandler_oversized_vary_key_is_not_cached(t *testing.T) {
	cache := newTestCache()
	handler := NewCacheHandler(cache, 1024, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Vary", "Accept")
		w.Header().Set("Cache-Control", "public, max-age=600")
		_, _ = w.Write([]byte("Hello"))
	}))

	doReq := func(accept string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "http://example.com", nil)
		r.Header.Set("Accept", accept)
		handler.ServeHTTP(w, r)
		return w
	}

	resp := doReq("application/json")
	assert.Equal(t, "miss", resp.Header().Get("X-Cache"))

	resp = doReq(strings.Repeat("a", 9*KB))
	assert.Equal(t, "bypass", resp.Header().Get("X-Cache"))
	assert.Equal(t, 1, len(cache.items))
}

func TestCacheHandler_oversized_vary_key_is_not_cached_on_a_cold_cache(t *testing.T) {
	cache := newTestCache()
	handler := NewCacheHandler(cache, 16*KB, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Vary", "Accept")
		w.Header().Set("Cache-Control", "public, max-age=600")
		_, _ = w.Write([]byte("Hello"))
	}))

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "http://example.com", nil)
	r.Header.Set("Accept", strings.Repeat("a", 9*KB))
	handler.ServeHTTP(w, r)

	assert.Equal(t, "miss", w.Header().Get("X-Cache"))
	assert.Equal(t, 0, len(cache.items))
}

func TestCacheHandler_different_hosts(t *testing.T) {
	cache := newTestCache()
	handler := NewCacheHandler(cache, 1024, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Header.Get("Host")
		w.Header().Set("Cache-Control", "public, max-age=600")
		_, _ = w.Write([]byte(host))
	}))

	doReq := func(url string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", url, nil)
		host := strings.Split(url, "://")[1]
		r.Header.Set("Host", host)
		handler.ServeHTTP(w, r)
		return w
	}

	resp := doReq("https://example.com")
	assert.Equal(t, "example.com", resp.Body.String())
	assert.Equal(t, "miss", resp.Header().Get("X-Cache"))

	resp = doReq("https://example.com")
	assert.Equal(t, "example.com", resp.Body.String())
	assert.Equal(t, "hit", resp.Header().Get("X-Cache"))

	resp = doReq("https://another.com")
	assert.Equal(t, "another.com", resp.Body.String())
	assert.Equal(t, "miss", resp.Header().Get("X-Cache"))

	resp = doReq("https://another.com")
	assert.Equal(t, "another.com", resp.Body.String())
	assert.Equal(t, "hit", resp.Header().Get("X-Cache"))

	resp = doReq("https://example.com/test")
	assert.Equal(t, "example.com/test", resp.Body.String())
	assert.Equal(t, "miss", resp.Header().Get("X-Cache"))

	resp = doReq("https://another.com/test")
	assert.Equal(t, "another.com/test", resp.Body.String())
	assert.Equal(t, "miss", resp.Header().Get("X-Cache"))

	resp = doReq("https://another.com/test")
	assert.Equal(t, "another.com/test", resp.Body.String())
	assert.Equal(t, "hit", resp.Header().Get("X-Cache"))
}

func TestCacheHandler_range_requests_are_not_cached(t *testing.T) {
	cache := newTestCache()

	handler := NewCacheHandler(cache, 1024, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=60")
		http.ServeFile(w, r, fixturePath("image.jpg"))
	}))

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	handler.ServeHTTP(w, r)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "miss", w.Header().Get("X-Cache"))
	assert.Equal(t, 1, len(cache.items))

	w = httptest.NewRecorder()
	r = httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Range", "bytes=0-1")
	handler.ServeHTTP(w, r)

	assert.Equal(t, http.StatusPartialContent, w.Code)
	assert.Equal(t, "2", w.Header().Get("Content-Length"))
	assert.Equal(t, fixtureContent("image.jpg")[:2], w.Body.Bytes())
	assert.Equal(t, "bypass", w.Header().Get("X-Cache"))

	w = httptest.NewRecorder()
	r = httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Range", "bytes=2-5")
	handler.ServeHTTP(w, r)

	assert.Equal(t, http.StatusPartialContent, w.Code)
	assert.Equal(t, "4", w.Header().Get("Content-Length"))
	assert.Equal(t, fixtureContent("image.jpg")[2:6], w.Body.Bytes())
	assert.Equal(t, "bypass", w.Header().Get("X-Cache"))
}

func TestCacheHandler_range_requests_split_across_lines_are_not_cached(t *testing.T) {
	cache := newTestCache()

	// Like Puma and Rack, act on every Range line, joined together.
	handler := NewCacheHandler(cache, 1024, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=60")
		if strings.Contains(strings.Join(r.Header.Values("Range"), ", "), "bytes=0-4") {
			w.Header().Set("Content-Range", "bytes 0-4/10")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte("01234"))
		} else {
			_, _ = w.Write([]byte("0123456789"))
		}
	}))

	for _, lines := range [][]string{{"", "bytes=0-4"}, {""}} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/", nil)
		r.Header["Range"] = lines
		handler.ServeHTTP(w, r)

		assert.Equal(t, "bypass", w.Header().Get("X-Cache"))
	}
	assert.Equal(t, 0, len(cache.items))

	for _, expectedHit := range []string{"miss", "hit"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/", nil)
		handler.ServeHTTP(w, r)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "0123456789", w.Body.String())
		assert.Equal(t, expectedHit, w.Header().Get("X-Cache"))
	}
}

func TestCacheHandler_partial_responses_are_not_cached(t *testing.T) {
	tests := map[string]struct {
		status       int
		contentRange string
	}{
		"206":               {http.StatusPartialContent, "bytes 0-4/10"},
		"206 without range": {http.StatusPartialContent, ""},
		"200 with range":    {http.StatusOK, "bytes 0-4/10"},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			cache := newTestCache()

			handler := NewCacheHandler(cache, 1024, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Cache-Control", "public, max-age=60")
				if tc.contentRange != "" {
					w.Header().Set("Content-Range", tc.contentRange)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte("01234"))
			}))

			for range 2 {
				w := httptest.NewRecorder()
				r := httptest.NewRequest("GET", "/", nil)
				handler.ServeHTTP(w, r)

				assert.Equal(t, tc.status, w.Code)
				assert.Equal(t, "miss", w.Header().Get("X-Cache"))
			}
			assert.Equal(t, 0, len(cache.items))
		})
	}
}

func TestCacheHandler_encoded_paths_do_not_share_entries_with_decoded_ones(t *testing.T) {
	cache := newTestCache()

	handler := NewCacheHandler(cache, 1024, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=60")
		_, _ = w.Write([]byte(r.URL.EscapedPath()))
	}))

	doReq := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", path, nil)
		handler.ServeHTTP(w, r)
		return w
	}

	assert.Equal(t, "/files/a%2Fb", doReq("/files/a%2Fb").Body.String())
	assert.Equal(t, "/files/a/b", doReq("/files/a/b").Body.String())
	assert.Equal(t, "/files/a%2Fb", doReq("/files/a%2Fb").Body.String())
	assert.Equal(t, "/files/a/b", doReq("/files/a/b").Body.String())
	assert.Equal(t, 2, len(cache.items))
}

func TestCacheHandler_upgrade_requests_bypass_the_cache(t *testing.T) {
	cache := newTestCache()

	handler := NewCacheHandler(cache, 1024, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=60")
		_, _ = w.Write([]byte("Hello"))
	}))

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	handler.ServeHTTP(w, r)

	assert.Equal(t, "miss", w.Header().Get("X-Cache"))
	assert.Equal(t, 1, len(cache.items))

	w = httptest.NewRecorder()
	r = httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Connection", "Upgrade")
	r.Header.Set("Upgrade", "websocket")
	handler.ServeHTTP(w, r)

	assert.Equal(t, "bypass", w.Header().Get("X-Cache"))

	w = httptest.NewRecorder()
	r = httptest.NewRequest("GET", "/", nil)
	r.Header["Upgrade"] = []string{"", "websocket"}
	handler.ServeHTTP(w, r)

	assert.Equal(t, "bypass", w.Header().Get("X-Cache"))
}

func TestCacheHandler_requests_naming_headers_in_connection_bypass_the_cache(t *testing.T) {
	cache := newTestCache()

	handler := NewCacheHandler(cache, 1024, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=60")
		w.Header().Set("Vary", "User-Agent")
		_, _ = w.Write([]byte(r.Header.Get("User-Agent")))
	}))

	doReq := func(connection ...string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("User-Agent", "CommonBrowser")
		r.Header["Connection"] = connection
		handler.ServeHTTP(w, r)
		return w
	}

	assert.Equal(t, "bypass", doReq("User-Agent").Header().Get("X-Cache"))
	assert.Equal(t, "bypass", doReq("keep-alive, user-agent").Header().Get("X-Cache"))
	assert.Equal(t, "bypass", doReq("keep-alive", "User-Agent").Header().Get("X-Cache"))
	assert.Equal(t, 0, len(cache.items))

	assert.Equal(t, "miss", doReq("keep-alive").Header().Get("X-Cache"))
	assert.Equal(t, "hit", doReq("close").Header().Get("X-Cache"))
	assert.Equal(t, "hit", doReq().Header().Get("X-Cache"))
}

func TestCacheHandler_requests_with_a_body_bypass_the_cache(t *testing.T) {
	cache := newTestCache()

	handler := NewCacheHandler(cache, 1024, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=60")
		body, _ := io.ReadAll(r.Body)
		_, _ = w.Write(body)
	}))

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/", strings.NewReader("poison")))
	assert.Equal(t, "poison", w.Body.String())
	assert.Equal(t, "bypass", w.Header().Get("X-Cache"))
	assert.Equal(t, 0, len(cache.items))

	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	assert.Equal(t, "", w.Body.String())
	assert.Equal(t, "miss", w.Header().Get("X-Cache"))
}

func TestCacheHandler_requests_with_underscores_in_header_names_bypass_the_cache(t *testing.T) {
	for name, header := range map[string]string{
		"underscore spelling of a varied header": "X_Requested_With",
		"lower-case underscore spelling":         "x_requested_with",
		"mixed dashes and underscores":           "X-Requested_With",
		"another varied header":                  "Accept_Language",
		"a header the response doesn't vary on":  "X_Other",
	} {
		t.Run(name, func(t *testing.T) {
			cache := newTestCache()
			handler := NewCacheHandler(cache, 1024, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Vary", "Accept, Accept-Language, X-Requested-With")
				w.Header().Set("Cache-Control", "public, max-age=600")
				_, _ = w.Write([]byte(pumaHeader(r, "X-Requested-With") + "|" + pumaHeader(r, "Accept-Language") + "|" + pumaHeader(r, "X-Other")))
			}))

			w := httptest.NewRecorder()
			r := httptest.NewRequest("GET", "/", nil)
			r.Header[header] = []string{"poison"}
			handler.ServeHTTP(w, r)
			assert.Equal(t, "bypass", w.Header().Get("X-Cache"))
			assert.Equal(t, 0, len(cache.items))

			for _, expectedHit := range []string{"miss", "hit"} {
				w = httptest.NewRecorder()
				handler.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
				assert.Equal(t, "||", w.Body.String())
				assert.Equal(t, expectedHit, w.Header().Get("X-Cache"))
			}

			w = httptest.NewRecorder()
			r = httptest.NewRequest("GET", "/", nil)
			r.Header[header] = []string{"poison"}
			handler.ServeHTTP(w, r)
			assert.Equal(t, "bypass", w.Header().Get("X-Cache"))
			assert.NotEqual(t, "||", w.Body.String(), "the request still reaches the upstream with its header")
		})
	}
}

func TestCacheHandler_underscore_header_names_bypass_whatever_their_values(t *testing.T) {
	for name, header := range map[string]http.Header{
		"alongside the dashed spelling": {"X-Requested-With": {"XMLHttpRequest"}, "X_requested_with": {"poison"}},
		"with an empty value":           {"X_requested_with": {""}},
	} {
		t.Run(name, func(t *testing.T) {
			cache := newTestCache()
			handler := NewCacheHandler(cache, 1024, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Vary", "X-Requested-With")
				w.Header().Set("Cache-Control", "public, max-age=600")
				_, _ = w.Write([]byte(pumaHeader(r, "X-Requested-With")))
			}))

			w := httptest.NewRecorder()
			r := httptest.NewRequest("GET", "/", nil)
			r.Header = header.Clone()
			handler.ServeHTTP(w, r)
			assert.Equal(t, "bypass", w.Header().Get("X-Cache"))
			assert.Equal(t, 0, len(cache.items))
		})
	}
}

func TestCacheHandler_dashed_varied_headers_are_still_cached(t *testing.T) {
	cache := newTestCache()
	handler := NewCacheHandler(cache, 1024, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Vary", "Accept, X-Requested-With")
		w.Header().Set("Cache-Control", "public, max-age=600")
		_, _ = w.Write([]byte(r.Header.Get("X-Requested-With")))
	}))

	doReq := func(xrw string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/", nil)
		if xrw != "" {
			r.Header.Set("X-Requested-With", xrw)
		}
		handler.ServeHTTP(w, r)
		return w
	}

	for _, step := range []struct{ xrw, body, cache string }{
		{"XMLHttpRequest", "XMLHttpRequest", "miss"},
		{"", "", "miss"},
		{"XMLHttpRequest", "XMLHttpRequest", "hit"},
		{"", "", "hit"},
	} {
		resp := doReq(step.xrw)
		assert.Equal(t, step.body, resp.Body.String())
		assert.Equal(t, step.cache, resp.Header().Get("X-Cache"))
	}
}

func TestCacheHandler_vary_names_spelled_with_underscores_key_on_the_dashed_header(t *testing.T) {
	cache := newTestCache()
	handler := NewCacheHandler(cache, 1024, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Vary", "X_Requested_With")
		w.Header().Set("Cache-Control", "public, max-age=600")
		_, _ = w.Write([]byte(pumaHeader(r, "X-Requested-With")))
	}))

	doReq := func(xrw string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/", nil)
		if xrw != "" {
			r.Header.Set("X-Requested-With", xrw)
		}
		handler.ServeHTTP(w, r)
		return w
	}

	resp := doReq("XMLHttpRequest")
	assert.Equal(t, "XMLHttpRequest", resp.Body.String())
	assert.Equal(t, "miss", resp.Header().Get("X-Cache"))

	resp = doReq("")
	assert.Equal(t, "", resp.Body.String())
	assert.Equal(t, "miss", resp.Header().Get("X-Cache"))

	resp = doReq("XMLHttpRequest")
	assert.Equal(t, "XMLHttpRequest", resp.Body.String())
	assert.Equal(t, "hit", resp.Header().Get("X-Cache"))
}

func BenchmarkCacheHandler_retrieving(b *testing.B) {
	cache := NewMemoryCache(1*MB, 1*MB)

	handler := NewCacheHandler(cache, 1024, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=600")
		_, _ = w.Write([]byte("Hello"))
	}))

	for b.Loop() {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/", nil)
		handler.ServeHTTP(w, r)
	}
}

// Mocks

type testCache struct {
	items map[RequestKey][]byte
}

func newTestCache() *testCache {
	return &testCache{items: make(map[RequestKey][]byte)}
}

func (t *testCache) Get(key RequestKey) ([]byte, bool) {
	item, found := t.items[key]
	return item, found
}

func (t *testCache) Set(key RequestKey, value []byte, expiresAt time.Time) {
	t.items[key] = value
}

// pumaHeader returns the value Puma would give the app for a header: from its
// dashed spelling if the request has one, or else from any spelling that
// uses underscores in place of dashes.
func pumaHeader(r *http.Request, name string) string {
	if values, ok := r.Header[http.CanonicalHeaderKey(name)]; ok {
		return strings.Join(values, ", ")
	}
	want := strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
	for key, values := range r.Header {
		if strings.ToUpper(strings.ReplaceAll(key, "-", "_")) == want {
			return strings.Join(values, ", ")
		}
	}
	return ""
}
