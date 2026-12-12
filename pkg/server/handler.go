package server

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"astraia-todo/pkg/protocol"
)

const DefaultMaxBlobBytes int64 = 32 * 1024 * 1024

// Config configures the HTTP sync handler.
type Config struct {
	AuthToken            string
	MaxClockDrift        time.Duration
	MaxBlobBytes         int64
	AutoCompactRetainSeq int64 // If > 0, snapshot upload compacts sequences older than base_seq - AutoCompactRetainSeq.
	Now                  func() time.Time
}

// Handler implements the Astraia Sync Protocol v1 zero-knowledge HTTP API.
type Handler struct {
	store Store
	cfg   Config
	mux   *http.ServeMux
}

// NewHandler creates a ready-to-serve http.Handler wrapping store.
func NewHandler(store Store, cfg Config) *Handler {
	if cfg.MaxClockDrift <= 0 {
		cfg.MaxClockDrift = protocol.DefaultMaxClockDrift
	}
	if cfg.MaxBlobBytes <= 0 {
		cfg.MaxBlobBytes = DefaultMaxBlobBytes
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}
	h := &Handler{
		store: store,
		cfg:   cfg,
		mux:   http.NewServeMux(),
	}
	h.routes()
	return h
}

func (h *Handler) routes() {
	h.mux.HandleFunc("/healthz", h.handleHealth)
	h.mux.HandleFunc("/v1/sync/info", h.requireAuth(h.handleSyncInfo))
	h.mux.HandleFunc("/v1/sync/deltas", h.requireAuth(h.handleDeltas))
	h.mux.HandleFunc("/v1/sync/snapshots/latest", h.requireAuth(h.handleGetLatestSnapshot))
	h.mux.HandleFunc("/v1/sync/snapshots", h.requireAuth(h.handlePostSnapshot))
	h.mux.HandleFunc("/v1/sync/keybundle", h.requireAuth(h.handleKeyBundle))
	h.mux.HandleFunc("/v1/blobs/", h.requireAuth(h.handleBlobs))
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.cfg.AuthToken == "" {
			writeJSONError(w, http.StatusInternalServerError, "SERVER_MISCONFIGURED", "auth token is not configured")
			return
		}
		auth := r.Header.Get("Authorization")
		const prefix = "Bearer "
		if !strings.HasPrefix(auth, prefix) {
			writeJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", "missing bearer token")
			return
		}
		token := strings.TrimPrefix(auth, prefix)
		if subtle.ConstantTimeCompare([]byte(token), []byte(h.cfg.AuthToken)) != 1 {
			writeJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", "invalid bearer token")
			return
		}
		next(w, r)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, protocol.SyncErrorResponse{
		Error:   code,
		Message: msg,
	})
}

func (h *Handler) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) handleSyncInfo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	latestSeq, minAvail, err := h.store.GetInfo(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, protocol.SyncInfo{
		ServerTimeUTC:        h.cfg.Now().UTC().Format(time.RFC3339Nano),
		LatestSeq:            latestSeq,
		MinAvailableSeq:      minAvail,
		MaxClockDriftSeconds: int64(h.cfg.MaxClockDrift.Seconds()),
	})
}

func (h *Handler) handleDeltas(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		since := int64(0)
		if raw := r.URL.Query().Get("since"); raw != "" {
			v, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || v < 0 {
				writeJSONError(w, http.StatusBadRequest, "BAD_REQUEST", "invalid since parameter")
				return
			}
			since = v
		}
		limit := 200
		if raw := r.URL.Query().Get("limit"); raw != "" {
			v, err := strconv.Atoi(raw)
			if err != nil || v < 1 || v > 200 {
				writeJSONError(w, http.StatusBadRequest, "BAD_REQUEST", "limit must be between 1 and 200")
				return
			}
			limit = v
		}
		deltas, hasMore, err := h.store.ListDeltas(r.Context(), since, limit)
		if errors.Is(err, ErrCompacted) {
			writeJSONError(w, http.StatusGone, "COMPACTED", "delta log compacted; fetch latest snapshot")
			return
		}
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
			return
		}
		if deltas == nil {
			deltas = []protocol.ServerDeltaRecord{}
		}
		writeJSON(w, http.StatusOK, protocol.PullDeltasResponse{
			Deltas:  deltas,
			HasMore: hasMore,
		})

	case http.MethodPost:
		var env protocol.EncryptedEnvelope
		if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024*1024)).Decode(&env); err != nil {
			writeJSONError(w, http.StatusBadRequest, "BAD_REQUEST", "invalid JSON envelope")
			return
		}
		if err := protocol.ValidateEnvelope(env); err != nil {
			writeJSONError(w, http.StatusBadRequest, "INVALID_ENVELOPE", err.Error())
			return
		}
		sentAt, _ := time.Parse(time.RFC3339Nano, env.ClientSentAt)
		diff := h.cfg.Now().UTC().Sub(sentAt.UTC())
		if diff < 0 {
			diff = -diff
		}
		if diff > h.cfg.MaxClockDrift {
			writeJSONError(w, http.StatusUnprocessableEntity, "CLOCK_DRIFT",
				"client_sent_at differs from server UTC time by more than max allowed drift")
			return
		}
		seq, dup, err := h.store.AppendDelta(r.Context(), env)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, protocol.PushDeltaResponse{
			ServerSeq: seq,
			Duplicate: dup,
		})

	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (h *Handler) handleGetLatestSnapshot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	snap, err := h.store.GetLatestSnapshot(r.Context())
	if errors.Is(err, ErrNotFound) {
		writeJSONError(w, http.StatusNotFound, "NOT_FOUND", "no snapshot uploaded yet")
		return
	}
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (h *Handler) handlePostSnapshot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var snap protocol.SnapshotEnvelope
	if err := json.NewDecoder(io.LimitReader(r.Body, 64*1024*1024)).Decode(&snap); err != nil {
		writeJSONError(w, http.StatusBadRequest, "BAD_REQUEST", "invalid JSON snapshot")
		return
	}
	if err := protocol.ValidateEnvelope(snap.Envelope); err != nil {
		writeJSONError(w, http.StatusBadRequest, "INVALID_ENVELOPE", err.Error())
		return
	}
	if err := h.store.SaveSnapshot(r.Context(), snap); err != nil {
		if errors.Is(err, ErrStaleSnapshot) {
			writeJSONError(w, http.StatusConflict, "STALE_SNAPSHOT", err.Error())
			return
		}
		writeJSONError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	if h.cfg.AutoCompactRetainSeq > 0 && snap.BaseSeq > h.cfg.AutoCompactRetainSeq {
		_ = h.store.Compact(r.Context(), snap.BaseSeq-h.cfg.AutoCompactRetainSeq)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "base_seq": snap.BaseSeq})
}

func (h *Handler) handleKeyBundle(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		b, err := h.store.GetKeyBundle(r.Context())
		if errors.Is(err, ErrNotFound) {
			writeJSONError(w, http.StatusNotFound, "NOT_FOUND", "keybundle not found")
			return
		}
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, b)
	case http.MethodPut:
		var b protocol.KeyBundle
		if err := json.NewDecoder(io.LimitReader(r.Body, 1024*1024)).Decode(&b); err != nil {
			writeJSONError(w, http.StatusBadRequest, "BAD_REQUEST", "invalid keybundle JSON")
			return
		}
		if b.KeyID == "" || b.WrappedDEKPassword == "" || b.WrappedDEKRecovery == "" {
			writeJSONError(w, http.StatusBadRequest, "INVALID_KEYBUNDLE", "missing required keybundle fields")
			return
		}
		if err := h.store.SaveKeyBundle(r.Context(), b); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (h *Handler) handleBlobs(w http.ResponseWriter, r *http.Request) {
	sha := strings.ToLower(strings.TrimPrefix(r.URL.Path, "/v1/blobs/"))
	if len(sha) != 64 || !isLowerHex(sha) {
		writeJSONError(w, http.StatusBadRequest, "BAD_REQUEST", "blob path must be 64-char sha256 hex")
		return
	}
	switch r.Method {
	case http.MethodPut:
		body, err := io.ReadAll(io.LimitReader(r.Body, h.cfg.MaxBlobBytes+1))
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "BAD_REQUEST", err.Error())
			return
		}
		if int64(len(body)) > h.cfg.MaxBlobBytes {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "BLOB_TOO_LARGE", "blob exceeds max allowed size")
			return
		}
		sum := sha256.Sum256(body)
		if hex.EncodeToString(sum[:]) != sha {
			writeJSONError(w, http.StatusBadRequest, "HASH_MISMATCH", "sha256 of body does not match URL")
			return
		}
		if err := h.store.PutBlob(r.Context(), sha, body); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"sha256": sha})

	case http.MethodGet:
		data, err := h.store.GetBlob(r.Context(), sha)
		if errors.Is(err, ErrNotFound) {
			writeJSONError(w, http.StatusNotFound, "NOT_FOUND", "blob not found")
			return
		}
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)

	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func isLowerHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}
