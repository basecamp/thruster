package internal

import (
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompressionHandler(t *testing.T) {
	largeBody := strings.Repeat("A", 2000)

	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, err := w.Write([]byte(largeBody))
		require.NoError(t, err)
	})

	t.Run("compresses responses", func(t *testing.T) {
		handler := NewCompressionHandler(0, false, true, upstream)

		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rr := httptest.NewRecorder()

		handler.ServeHTTP(rr, req)

		assert.Equal(t, "gzip", rr.Header().Get("Content-Encoding"))

		reader, err := gzip.NewReader(rr.Body)
		require.NoError(t, err)
		defer reader.Close()
		body, err := io.ReadAll(reader)
		require.NoError(t, err)
		assert.Equal(t, largeBody, string(body))
	})

	for _, tt := range []struct {
		name            string
		zstdEnabled     bool
		acceptEncoding  string
		contentEncoding string
	}{
		{"prefers zstd when enabled", true, "gzip, zstd", "zstd"},
		{"uses gzip when zstd is disabled", false, "gzip, zstd", "gzip"},
		{"does not compress zstd-only requests when zstd is disabled", false, "zstd", ""},
	} {
		for _, jitter := range []int{0, 32} {
			t.Run(fmt.Sprintf("%s with jitter %d", tt.name, jitter), func(t *testing.T) {
				handler := NewCompressionHandler(jitter, false, tt.zstdEnabled, upstream)

				req := httptest.NewRequest("GET", "/", nil)
				req.Header.Set("Accept-Encoding", tt.acceptEncoding)
				rr := httptest.NewRecorder()

				handler.ServeHTTP(rr, req)

				assert.Equal(t, tt.contentEncoding, rr.Header().Get("Content-Encoding"))
				if tt.contentEncoding == "" {
					assert.Equal(t, largeBody, rr.Body.String())
				}
			})
		}
	}

	t.Run("applies jitter when configured", func(t *testing.T) {
		handler := NewCompressionHandler(32, false, true, upstream)

		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rr := httptest.NewRecorder()

		handler.ServeHTTP(rr, req)

		require.Equal(t, "gzip", rr.Header().Get("Content-Encoding"))

		// Check for GZIP header with FCOMMENT flag (0x10)
		bodyBytes := rr.Body.Bytes()
		require.Greater(t, len(bodyBytes), 10)
		hasComment := (bodyBytes[3] & 0x10) != 0
		assert.True(t, hasComment, "Expected FCOMMENT flag due to jitter")
	})

	t.Run("wraps with guard when disableOnAuth is true", func(t *testing.T) {
		handler := NewCompressionHandler(0, true, true, upstream)

		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		req.Header.Set("Cookie", "session=secret")
		rr := httptest.NewRecorder()

		handler.ServeHTTP(rr, req)

		// Should NOT be compressed due to Cookie header
		assert.Empty(t, rr.Header().Get("Content-Encoding"))
		assert.Equal(t, largeBody, rr.Body.String())
	})

	t.Run("compresses authenticated requests when disableOnAuth is false", func(t *testing.T) {
		handler := NewCompressionHandler(0, false, true, upstream)

		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		req.Header.Set("Cookie", "session=secret")
		rr := httptest.NewRecorder()

		handler.ServeHTTP(rr, req)

		assert.Equal(t, "gzip", rr.Header().Get("Content-Encoding"))
	})
}

func TestCompressionHandler_contentTypeFilter(t *testing.T) {
	largeBody := strings.Repeat("A", 2000)

	upstreamWithType := func(contentType string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", contentType)
			_, err := w.Write([]byte(largeBody))
			require.NoError(t, err)
		})
	}

	request := func() *http.Request {
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		return req
	}

	compressedContentTypes := []string{
		"image/bmp",
		"image/svg+xml",
		"image/tiff",
		"text/plain",
	}

	excludedContentTypes := []string{
		"IMAGE/PNG",
		"image/apng",
		"image/avif",
		"image/avif-sequence",
		"image/gif",
		"image/heic",
		"image/heic-sequence",
		"image/heif",
		"image/heif-sequence",
		"image/jpeg",
		"image/jpg",
		"image/jxl",
		"image/png",
		"image/png; charset=utf-8",
		"image/webp",
	}

	for _, contentType := range compressedContentTypes {
		t.Run("still compresses "+contentType, func(t *testing.T) {
			handler := NewCompressionHandler(0, false, true, upstreamWithType(contentType))

			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, request())

			assert.Equal(t, "gzip", rr.Header().Get("Content-Encoding"))
		})
	}

	for _, contentType := range excludedContentTypes {
		t.Run("does not compress "+contentType, func(t *testing.T) {
			handler := NewCompressionHandler(0, false, true, upstreamWithType(contentType))

			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, request())

			assert.Empty(t, rr.Header().Get("Content-Encoding"))
			assert.Equal(t, largeBody, rr.Body.String())
		})
	}
}
