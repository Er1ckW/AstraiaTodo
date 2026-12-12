package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"astraia-todo/pkg/protocol"
)

func newTestServer(t *testing.T, nowFn func() time.Time) (*SQLiteStore, *httptest.Server) {
	t.Helper()
	store, err := NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	h := NewHandler(store, Config{
		AuthToken:     "test-secret-token",
		MaxClockDrift: protocol.DefaultMaxClockDrift,
		Now:           nowFn,
	})
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	return store, ts
}

func TestServerAuthIdempotencyCompactionAndBlobs(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	store, ts := newTestServer(t, func() time.Time { return now })
	client := ts.Client()

	// 1. Healthz unauthenticated
	resp, err := client.Get(ts.URL + "/healthz")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /healthz failed: resp=%v err=%v", resp, err)
	}
	_ = resp.Body.Close()

	// 2. Unauthorized without token
	resp, err = client.Get(ts.URL + "/v1/sync/info")
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %v err=%v", resp.StatusCode, err)
	}
	_ = resp.Body.Close()

	// 3. Push delta idempotency
	dek := bytes.Repeat([]byte{0x11}, protocol.DEKSize)
	env, err := protocol.SealPayload(dek, "batch-1", "clientaa", "k_1", now, []byte(`{"schema_version":1,"changes":[]}`))
	if err != nil {
		t.Fatalf("SealPayload: %v", err)
	}
	body, _ := json.Marshal(env)

	post := func(payload []byte) *http.Response {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/sync/deltas", bytes.NewReader(payload))
		req.Header.Set("Authorization", "Bearer test-secret-token")
		req.Header.Set("Content-Type", "application/json")
		r, err := client.Do(req)
		if err != nil {
			t.Fatalf("POST deltas: %v", err)
		}
		return r
	}

	r1 := post(body)
	var p1 protocol.PushDeltaResponse
	_ = json.NewDecoder(r1.Body).Decode(&p1)
	_ = r1.Body.Close()
	if r1.StatusCode != http.StatusOK || p1.ServerSeq != 1 || p1.Duplicate {
		t.Fatalf("unexpected first push: code=%d %+v", r1.StatusCode, p1)
	}

	r2 := post(body)
	var p2 protocol.PushDeltaResponse
	_ = json.NewDecoder(r2.Body).Decode(&p2)
	_ = r2.Body.Close()
	if r2.StatusCode != http.StatusOK || p2.ServerSeq != 1 || !p2.Duplicate {
		t.Fatalf("unexpected duplicate push: code=%d %+v", r2.StatusCode, p2)
	}

	// 4. Clock drift -> 422 CLOCK_DRIFT
	driftEnv, _ := protocol.SealPayload(dek, "batch-drift", "clientaa", "k_1", now.Add(10*time.Minute), []byte(`{}`))
	driftBody, _ := json.Marshal(driftEnv)
	rDrift := post(driftBody)
	_ = rDrift.Body.Close()
	if rDrift.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 CLOCK_DRIFT, got %d", rDrift.StatusCode)
	}

	// 5. Compaction boundary: compact upToSeq=1 -> min_available_seq=2.
	// since=1 succeeds (client already has seq 1); since=0 returns 410 Gone.
	if err := store.Compact(context.Background(), 1); err != nil {
		t.Fatalf("Compact: %v", err)
	}
	getDeltas := func(since int) int {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/v1/sync/deltas?since="+string(rune('0'+since)), nil)
		req.Header.Set("Authorization", "Bearer test-secret-token")
		r, err := client.Do(req)
		if err != nil {
			t.Fatalf("GET deltas: %v", err)
		}
		_ = r.Body.Close()
		return r.StatusCode
	}
	if code := getDeltas(1); code != http.StatusOK {
		t.Fatalf("expected 200 for since == min_available_seq-1, got %d", code)
	}
	if code := getDeltas(0); code != http.StatusGone {
		t.Fatalf("expected 410 Gone for since < min_available_seq-1, got %d", code)
	}

	// 6. Blob put/get hash check
	blob := []byte("encrypted-blob-bytes")
	sum := sha256.Sum256(blob)
	shaHex := hex.EncodeToString(sum[:])

	putReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/v1/blobs/"+shaHex, bytes.NewReader(blob))
	putReq.Header.Set("Authorization", "Bearer test-secret-token")
	putResp, err := client.Do(putReq)
	if err != nil || putResp.StatusCode != http.StatusOK {
		t.Fatalf("PUT blob failed: %v %v", putResp, err)
	}
	_ = putResp.Body.Close()

	getReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/v1/blobs/"+shaHex, nil)
	getReq.Header.Set("Authorization", "Bearer test-secret-token")
	getResp, err := client.Do(getReq)
	if err != nil || getResp.StatusCode != http.StatusOK {
		t.Fatalf("GET blob failed: %v %v", getResp, err)
	}
	_ = getResp.Body.Close()
}
