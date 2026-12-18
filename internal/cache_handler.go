package internal

import (
	"log/slog"
	"net/http"
	"strings"
	"time"
)

const (
	maxCacheableKeySize = 8 * KB
	maxVariantLookups   = 2
)

type RequestKey struct {
	Method string
	Host   string
	Path   string
	Query  string
	Vary   string
}

func (k RequestKey) size() int {
	return len(k.Method) + len(k.Host) + len(k.Path) + len(k.Query) + len(k.Vary)
}

func (k RequestKey) isCacheable() bool {
	return k.size() <= maxCacheableKeySize
}

type Cache interface {
	Get(key RequestKey) ([]byte, bool)
	Set(key RequestKey, value []byte, expiresAt time.Time)
}

type CacheHandler struct {
	cache       Cache
	next        http.Handler
	maxBodySize int
}

func NewCacheHandler(cache Cache, maxBodySize int, next http.Handler) *CacheHandler {
	return &CacheHandler{
		cache:       cache,
		next:        next,
		maxBodySize: maxBodySize,
	}
}

func (h *CacheHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !h.shouldCacheRequest(r) {
		h.bypassCache(w, r)
		return
	}

	variant := NewVariant(r)
	response, key, found := h.fetchFromCache(r, variant)

	for attempt := 0; found; attempt++ {
		variant.SetResponseHeader(response.HttpHeader)
		if variant.Matches(response.VariantHeader) {
			response.WriteCachedResponse(w, r)
			return
		}

		if attempt >= maxVariantLookups {
			found = false
		} else {
			response, key, found = h.fetchFromCache(r, variant)
		}
	}

	if !key.isCacheable() {
		h.bypassCache(w, r)
		return
	}

	cr := NewCacheableResponse(w, h.maxBodySize)
	h.next.ServeHTTP(cr, r)

	cacheable, expires := cr.CacheStatus()
	if cacheable {
		variant.SetResponseHeader(cr.HttpHeader)
		if !variant.CacheKey().isCacheable() {
			return
		}
		cr.VariantHeader = variant.VariantHeader()

		encoded, err := cr.ToBuffer()
		if err != nil {
			slog.Error("Failed to encode response for caching", "request_id", loggableRequestID(r), "path", r.URL.Path, "error", err)
		} else {
			h.cache.Set(key, encoded, expires)
			slog.Debug("Added response to cache", "request_id", loggableRequestID(r), "path", r.URL.Path, "expires", expires, "size", len(encoded))
		}
	}
}

// Private

func (h *CacheHandler) bypassCache(w http.ResponseWriter, r *http.Request) {
	slog.Debug("Bypassing cache for request", "request_id", loggableRequestID(r), "path", r.URL.Path, "method", r.Method)
	w.Header().Set("X-Cache", "bypass")
	h.next.ServeHTTP(w, r)
}

func (h *CacheHandler) fetchFromCache(r *http.Request, variant *Variant) (CacheableResponse, RequestKey, bool) {
	key := variant.CacheKey()
	if !key.isCacheable() {
		return CacheableResponse{}, key, false
	}

	cached, found := h.cache.Get(key)

	if found {
		response, err := CacheableResponseFromBuffer(cached)
		if err != nil {
			slog.Error("Failed to decode cached response", "request_id", loggableRequestID(r), "path", r.URL.Path, "error", err)
			return CacheableResponse{}, key, false
		}

		return response, key, true
	}

	return CacheableResponse{}, key, false
}

func (h *CacheHandler) shouldCacheRequest(r *http.Request) bool {
	allowedMethod := r.Method == http.MethodGet || r.Method == http.MethodHead
	// Check for the presence of these headers rather than their first value:
	// an empty first line would hide later ones that the upstream server may
	// still join together and act on.
	_, isUpgrade := r.Header["Upgrade"]
	_, isRange := r.Header["Range"]
	hasBody := r.ContentLength != 0

	// A request-URI like `a:b` has no path, and the part we'd forward isn't
	// in the cache key. No real client sends one, so don't cache it.
	isOpaque := r.URL.Opaque != ""

	return allowedMethod && !isUpgrade && !isRange && !hasBody && !isOpaque &&
		!h.connectionNamesOtherHeaders(r) && !h.hasUnderscoreHeaderName(r)
}

// Puma treats `X_Foo` as another spelling of `X-Foo` when it turns header
// names into CGI-style variables, but to us they are different headers, and
// only one of them is in the cache key. Rather than guess which spelling the
// upstream server will act on, don't cache any request that spells a header
// name with an underscore, whatever its value and whatever else it carries.
func (h *CacheHandler) hasUnderscoreHeaderName(r *http.Request) bool {
	for name := range r.Header {
		if strings.Contains(name, "_") {
			return true
		}
	}
	return false
}

func (h *CacheHandler) connectionNamesOtherHeaders(r *http.Request) bool {
	for _, line := range r.Header.Values("Connection") {
		for option := range strings.SplitSeq(line, ",") {
			switch strings.ToLower(strings.TrimSpace(option)) {
			case "", "close", "keep-alive":
			default:
				return true
			}
		}
	}
	return false
}
