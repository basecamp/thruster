package internal

import (
	"net/http"
	"slices"
	"strings"
)

type Variant struct {
	r           *http.Request
	headerNames []string
}

func NewVariant(r *http.Request) *Variant {
	return &Variant{r: r}
}

func (v *Variant) SetResponseHeader(header http.Header) {
	v.headerNames = v.parseVaryHeader(header)
}

// CacheKey keys on the path and query as they are forwarded upstream, rather
// than their decoded forms, so that requests the upstream server can tell
// apart (such as `/a%2Fb` and `/a/b`) never share a cache entry.
func (v *Variant) CacheKey() RequestKey {
	vary := make([]string, len(v.headerNames))
	for i, name := range v.headerNames {
		values, present := v.r.Header[name]
		if present {
			vary[i] = name + "=" + strings.Join(values, "\x00")
		} else {
			vary[i] = name
		}
	}

	return RequestKey{
		Method: strings.Clone(v.r.Method),
		Host:   strings.Clone(v.r.Host),
		Path:   strings.Clone(v.r.URL.EscapedPath()),
		Query:  v.query(),
		Vary:   strings.Join(vary, "\n"),
	}
}

func (v *Variant) Matches(responseHeader http.Header) bool {
	for _, name := range v.headerNames {
		responseValues, responsePresent := responseHeader[name]
		requestValues, requestPresent := v.r.Header[name]

		if responsePresent != requestPresent || !slices.Equal(responseValues, requestValues) {
			return false
		}
	}
	return true
}

func (v *Variant) VariantHeader() http.Header {
	requestHeader := http.Header{}
	for _, name := range v.headerNames {
		if values, present := v.r.Header[name]; present {
			requestHeader[name] = slices.Clone(values)
		}
	}
	return requestHeader
}

// Private

// query includes the `?` when the request had one, even with an empty query,
// since `/a?` and `/a` are forwarded as different request lines.
func (v *Variant) query() string {
	if v.r.URL.ForceQuery || v.r.URL.RawQuery != "" {
		return "?" + v.r.URL.RawQuery
	}
	return ""
}

func (v *Variant) parseVaryHeader(responseHeader http.Header) []string {
	names := varyNames(responseHeader)
	slices.Sort(names)
	return slices.Compact(names)
}

func varyNames(header http.Header) []string {
	names := []string{}
	for _, line := range header.Values("Vary") {
		for name := range strings.SplitSeq(line, ",") {
			name = strings.TrimSpace(name)
			if name != "" {
				names = append(names, varyName(name))
			}
		}
	}
	return names
}

// varyName gives the request header a response varies on, spelling `_` as
// `-`, since an upstream server that treats them alike may name either.
// Requests carrying underscore names are never cached, so the dashed name is
// the only spelling a cached request can have.
func varyName(name string) string {
	return http.CanonicalHeaderKey(strings.ReplaceAll(name, "_", "-"))
}
