package conformance

import (
	"bytes"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"astraia-todo/pkg/server"
)

// FaultServer wraps server.Handler with programmable fault injection for
// black-box conformance verification (weak-network drop-after-commit, clock skew, etc.).
type FaultServer struct {
	Store   *server.SQLiteStore
	Handler *server.Handler

	dropNextPushAfterCommit atomic.Bool
	mu                      sync.Mutex
	nowOffset               time.Duration
}

// NewFaultServer creates an in-memory FaultServer ready to be mounted on httptest.Server or http.Server.
func NewFaultServer(authToken string, baseNow func() time.Time) (*FaultServer, error) {
	store, err := server.NewSQLiteStore(":memory:")
	if err != nil {
		return nil, err
	}
	fs := &FaultServer{Store: store}
	if baseNow == nil {
		baseNow = func() time.Time { return time.Now().UTC() }
	}
	fs.Handler = server.NewHandler(store, server.Config{
		AuthToken: authToken,
		Now: func() time.Time {
			fs.mu.Lock()
			off := fs.nowOffset
			fs.mu.Unlock()
			return baseNow().Add(off)
		},
	})
	return fs, nil
}

// Close closes the backing SQLite store.
func (fs *FaultServer) Close() error {
	return fs.Store.Close()
}

// DropNextPushAfterCommit arms a one-shot fault that lets the next POST /v1/sync/deltas
// commit on the server and then immediately severs the TCP connection before responding.
func (fs *FaultServer) DropNextPushAfterCommit() {
	fs.dropNextPushAfterCommit.Store(true)
}

// SetClockOffset shifts the server's clock relative to baseNow (for testing 422 CLOCK_DRIFT).
func (fs *FaultServer) SetClockOffset(d time.Duration) {
	fs.mu.Lock()
	fs.nowOffset = d
	fs.mu.Unlock()
}

type discardResponseWriter struct {
	header http.Header
	status int
	buf    bytes.Buffer
}

func newDiscardResponseWriter() *discardResponseWriter {
	return &discardResponseWriter{header: make(http.Header)}
}

func (w *discardResponseWriter) Header() http.Header        { return w.header }
func (w *discardResponseWriter) WriteHeader(code int)     { w.status = code }
func (w *discardResponseWriter) Write(p []byte) (int, error) { return w.buf.Write(p) }

func (fs *FaultServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && r.URL.Path == "/v1/sync/deltas" && fs.dropNextPushAfterCommit.Swap(false) {
		bodyBytes, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(bodyBytes))

		// Let the real handler validate and commit to SQLiteStore.
		dw := newDiscardResponseWriter()
		fs.Handler.ServeHTTP(dw, r)

		// Hijack and drop the TCP connection without writing the HTTP response.
		if hj, ok := w.(http.Hijacker); ok {
			conn, _, err := hj.Hijack()
			if err == nil {
				_ = conn.Close()
				return
			}
		}
		http.Error(w, "simulated drop", http.StatusServiceUnavailable)
		return
	}
	fs.Handler.ServeHTTP(w, r)
}
