package internal

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProxyHandler_reuses_upstream_connections_under_concurrency(t *testing.T) {
	const concurrency = 10

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)

	// Each upstream request waits until the test releases it, so we can be
	// sure that every request in a round is in flight at the same time.
	arrived := make(chan struct{}, concurrency)
	release := make(chan struct{})

	var connections atomic.Int32
	upstream := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case arrived <- struct{}{}:
		case <-r.Context().Done():
			return
		case <-ctx.Done():
			return
		}

		select {
		case <-release:
		case <-r.Context().Done():
			return
		case <-ctx.Done():
			return
		}

		_, _ = w.Write([]byte("ok"))
	}))
	upstream.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			connections.Add(1)
		}
	}
	upstream.Start()
	// Register upstream.Close before cancel so LIFO cleanup cancels blocked
	// handlers before closing the test server.
	t.Cleanup(upstream.Close)
	t.Cleanup(cancel)

	targetUrl, err := url.Parse(upstream.URL)
	require.NoError(t, err)
	h := NewProxyHandler(targetUrl, "", false)

	sendConcurrentRequests := func() {
		roundCtx, roundCancel := context.WithTimeout(ctx, 5*time.Second)
		var wg sync.WaitGroup
		defer func() {
			roundCancel()
			wg.Wait()
		}()

		for range concurrency {
			wg.Go(func() {
				w := httptest.NewRecorder()
				h.ServeHTTP(w, httptest.NewRequestWithContext(roundCtx, "GET", "/", nil))
				assert.Equal(t, http.StatusOK, w.Code)
			})
		}

		for range concurrency {
			select {
			case <-arrived:
			case <-roundCtx.Done():
				require.Failf(t, "timed out waiting for upstream requests", "%v", roundCtx.Err())
			}
		}
		for range concurrency {
			select {
			case release <- struct{}{}:
			case <-roundCtx.Done():
				require.Failf(t, "timed out releasing upstream requests", "%v", roundCtx.Err())
			}
		}
		wg.Wait()
	}

	sendConcurrentRequests()
	require.Equal(t, int32(concurrency), connections.Load())

	// The connections from the first round should all have been kept for
	// reuse, so the second round shouldn't need to open any new ones.
	sendConcurrentRequests()
	assert.Equal(t, int32(concurrency), connections.Load())
}
