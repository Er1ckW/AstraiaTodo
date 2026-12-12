package engine

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"astraia-todo/pkg/protocol"
)

// ClockDriftError is returned when the server rejects a push with HTTP 422 CLOCK_DRIFT.
type ClockDriftError struct {
	Message string
}

func (e *ClockDriftError) Error() string {
	return "clock drift rejected by server: " + e.Message
}

// AuthError is returned when the server rejects requests with HTTP 401.
type AuthError struct {
	Message string
}

func (e *AuthError) Error() string {
	return "unauthorized: " + e.Message
}

// SyncStats summarizes one Pull-Apply-Push sync cycle.
type SyncStats struct {
	PulledBatches   int
	PulledChanges   int
	SnapshotApplied bool
	SnapshotBaseSeq int64
	PushedChanges   int
	PushedSeq       int64
}

// Syncer runs Pull-then-Push synchronization between an Engine and a zero-knowledge dumb server.
type Syncer struct {
	engine     *Engine
	baseURL    string
	authToken  string
	dek        []byte
	keyID      string
	httpClient *http.Client
}

// NewSyncer constructs a Syncer for engine against serverURL.
func NewSyncer(eng *Engine, serverURL, authToken string, dek []byte, keyID string, httpClient *http.Client) (*Syncer, error) {
	if eng == nil {
		return nil, fmt.Errorf("engine cannot be nil")
	}
	if len(dek) != protocol.DEKSize {
		return nil, fmt.Errorf("invalid DEK length %d", len(dek))
	}
	if keyID == "" {
		keyID = eng.ActiveKeyID()
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &Syncer{
		engine:     eng,
		baseURL:    strings.TrimRight(serverURL, "/"),
		authToken:  authToken,
		dek:        append([]byte(nil), dek...),
		keyID:      keyID,
		httpClient: httpClient,
	}, nil
}

func (s *Syncer) doJSON(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var bodyReader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.baseURL+path, bodyReader)
	if err != nil {
		return nil, err
	}
	if s.authToken != "" {
		req.Header.Set("Authorization", "Bearer "+s.authToken)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return s.httpClient.Do(req)
}

func decodeSyncError(resp *http.Response) error {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	var se protocol.SyncErrorResponse
	_ = json.Unmarshal(b, &se)
	if resp.StatusCode == http.StatusUnauthorized {
		return &AuthError{Message: se.Message}
	}
	if resp.StatusCode == http.StatusUnprocessableEntity && se.Error == "CLOCK_DRIFT" {
		return &ClockDriftError{Message: se.Message}
	}
	if se.Error != "" {
		return fmt.Errorf("http %d (%s): %s", resp.StatusCode, se.Error, se.Message)
	}
	return fmt.Errorf("http %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
}

// GetInfo queries GET /v1/sync/info.
func (s *Syncer) GetInfo(ctx context.Context) (protocol.SyncInfo, error) {
	var info protocol.SyncInfo
	resp, err := s.doJSON(ctx, http.MethodGet, "/v1/sync/info", nil)
	if err != nil {
		return info, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return info, decodeSyncError(resp)
	}
	err = json.NewDecoder(resp.Body).Decode(&info)
	return info, err
}

// SyncOnce executes a full Pull-Apply-Push cycle.
func (s *Syncer) SyncOnce(ctx context.Context) (SyncStats, error) {
	var stats SyncStats

	// 1. Pull (with automatic 410 Gone snapshot recovery)
	if err := s.pullLoop(ctx, &stats); err != nil {
		return stats, err
	}

	// 2. Push pending local deltas (resuming interrupted batch_id first if present)
	for {
		pushed, seq, err := s.pushNextBatch(ctx)
		if err != nil {
			return stats, err
		}
		if pushed == 0 {
			break
		}
		stats.PushedChanges += pushed
		stats.PushedSeq = seq
	}

	// 3. If we pushed new batches, pull once more so last_pulled_seq stays caught up
	// (if another client interleaved between pull and push, we receive it immediately).
	if stats.PushedChanges > 0 {
		if err := s.pullLoop(ctx, &stats); err != nil {
			return stats, err
		}
	}

	return stats, nil
}

func (s *Syncer) pullLoop(ctx context.Context, stats *SyncStats) error {
	recoveredSnapshot := false
	for {
		since, err := s.engine.LastPulledSeq()
		if err != nil {
			return err
		}
		path := fmt.Sprintf("/v1/sync/deltas?since=%d&limit=200", since)
		resp, err := s.doJSON(ctx, http.MethodGet, path, nil)
		if err != nil {
			return err
		}

		if resp.StatusCode == http.StatusGone {
			_ = resp.Body.Close()
			if recoveredSnapshot {
				return fmt.Errorf("server returned 410 Gone repeatedly after snapshot recovery")
			}
			baseSeq, err := s.recoverFromSnapshot(ctx)
			if err != nil {
				return err
			}
			recoveredSnapshot = true
			stats.SnapshotApplied = true
			stats.SnapshotBaseSeq = baseSeq
			continue
		}

		if resp.StatusCode != http.StatusOK {
			err := decodeSyncError(resp)
			_ = resp.Body.Close()
			return err
		}

		var pulled protocol.PullDeltasResponse
		err = json.NewDecoder(resp.Body).Decode(&pulled)
		_ = resp.Body.Close()
		if err != nil {
			return err
		}

		if len(pulled.Deltas) == 0 {
			break
		}

		for _, rec := range pulled.Deltas {
			plain, err := protocol.OpenPayload(s.dek, rec.Envelope)
			if err != nil {
				return fmt.Errorf("decrypt server_seq %d: %w", rec.ServerSeq, err)
			}
			var payload protocol.DeltaPayload
			if err := json.Unmarshal(plain, &payload); err != nil {
				return fmt.Errorf("decode delta payload %d: %w", rec.ServerSeq, err)
			}
			if _, err := s.engine.ApplyRemoteBatch(payload.Changes, rec.ServerSeq); err != nil {
				return fmt.Errorf("apply server_seq %d: %w", rec.ServerSeq, err)
			}
			stats.PulledBatches++
			stats.PulledChanges += len(payload.Changes)
		}

		if !pulled.HasMore {
			break
		}
	}
	return nil
}

func (s *Syncer) recoverFromSnapshot(ctx context.Context) (int64, error) {
	resp, err := s.doJSON(ctx, http.MethodGet, "/v1/sync/snapshots/latest", nil)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, decodeSyncError(resp)
	}
	var snapEnv protocol.SnapshotEnvelope
	if err := json.NewDecoder(resp.Body).Decode(&snapEnv); err != nil {
		return 0, err
	}
	plain, err := protocol.OpenPayload(s.dek, snapEnv.Envelope)
	if err != nil {
		return 0, fmt.Errorf("decrypt snapshot: %w", err)
	}
	var snap protocol.SnapshotPayload
	if err := json.Unmarshal(plain, &snap); err != nil {
		return 0, fmt.Errorf("decode snapshot payload: %w", err)
	}
	snap.BaseSeq = snapEnv.BaseSeq
	if _, err := s.engine.ApplySnapshot(&snap); err != nil {
		return 0, fmt.Errorf("apply snapshot: %w", err)
	}
	return snap.BaseSeq, nil
}

func (s *Syncer) preparePendingBatch() (batchID string, changes []protocol.Change, err error) {
	err = s.engine.withTx(func(tx *sql.Tx) error {
		// Check if there is an already-assigned (in-flight / interrupted) batch_id first.
		var existingBatch sql.NullString
		err := tx.QueryRow(
			`SELECT batch_id FROM pending_deltas WHERE batch_id IS NOT NULL ORDER BY local_seq ASC LIMIT 1`,
		).Scan(&existingBatch)
		if err != nil && err != sql.ErrNoRows {
			return err
		}

		if existingBatch.Valid && existingBatch.String != "" {
			batchID = existingBatch.String
		} else {
			var cnt int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM pending_deltas`).Scan(&cnt); err != nil {
				return err
			}
			if cnt == 0 {
				return nil
			}
			batchID = protocol.NewBatchID()
			if _, err := tx.Exec(
				`UPDATE pending_deltas SET batch_id = ? WHERE local_seq IN (
					SELECT local_seq FROM pending_deltas WHERE batch_id IS NULL ORDER BY local_seq ASC LIMIT 200
				)`,
				batchID,
			); err != nil {
				return err
			}
		}

		rows, err := tx.Query(
			`SELECT entity_type, entity_id, field, value_json, hlc
			 FROM pending_deltas WHERE batch_id = ? ORDER BY local_seq ASC`,
			batchID,
		)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c protocol.Change
			var valStr string
			if err := rows.Scan(&c.EntityType, &c.EntityID, &c.Field, &valStr, &c.HLC); err != nil {
				return err
			}
			c.Value = json.RawMessage(valStr)
			changes = append(changes, c)
		}
		return rows.Err()
	})
	return batchID, changes, err
}

func (s *Syncer) pushNextBatch(ctx context.Context) (int, int64, error) {
	batchID, changes, err := s.preparePendingBatch()
	if err != nil || len(changes) == 0 {
		return 0, 0, err
	}

	payload := protocol.DeltaPayload{
		SchemaVersion: protocol.SchemaVersion,
		Changes:       changes,
	}
	plain, err := json.Marshal(payload)
	if err != nil {
		return 0, 0, err
	}
	env, err := protocol.SealPayload(s.dek, batchID, s.engine.ClientID(), s.keyID, s.engine.nowFn(), plain)
	if err != nil {
		return 0, 0, err
	}

	resp, err := s.doJSON(ctx, http.MethodPost, "/v1/sync/deltas", env)
	if err != nil {
		return 0, 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, 0, decodeSyncError(resp)
	}

	var pushResp protocol.PushDeltaResponse
	if err := json.NewDecoder(resp.Body).Decode(&pushResp); err != nil {
		return 0, 0, err
	}

	// Delete acknowledged batch rows from pending_deltas.
	if err := s.engine.withTx(func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM pending_deltas WHERE batch_id = ?`, batchID)
		return err
	}); err != nil {
		return 0, 0, err
	}

	return len(changes), pushResp.ServerSeq, nil
}

// UploadSnapshot exports the current full engine state at LastPulledSeq and uploads it to the server.
func (s *Syncer) UploadSnapshot(ctx context.Context) (int64, error) {
	baseSeq, err := s.engine.LastPulledSeq()
	if err != nil {
		return 0, err
	}
	snap, err := s.engine.ExportSnapshot(baseSeq)
	if err != nil {
		return 0, err
	}
	plain, err := json.Marshal(snap)
	if err != nil {
		return 0, err
	}
	env, err := protocol.SealPayload(s.dek, protocol.NewBatchID(), s.engine.ClientID(), s.keyID, s.engine.nowFn(), plain)
	if err != nil {
		return 0, err
	}
	reqBody := protocol.SnapshotEnvelope{
		BaseSeq:  baseSeq,
		Envelope: env,
	}
	resp, err := s.doJSON(ctx, http.MethodPost, "/v1/sync/snapshots", reqBody)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, decodeSyncError(resp)
	}
	return baseSeq, nil
}

// UploadBlob encrypts plaintext under the derived blob key and uploads it to /v1/blobs/{cipher_sha256}.
func (s *Syncer) UploadBlob(ctx context.Context, plaintext []byte) (plainSHA256, cipherSHA256 string, err error) {
	cipherBytes, plainSHA256, cipherSHA256, err := protocol.EncryptBlob(s.dek, plaintext)
	if err != nil {
		return "", "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, s.baseURL+"/v1/blobs/"+cipherSHA256, bytes.NewReader(cipherBytes))
	if err != nil {
		return "", "", err
	}
	if s.authToken != "" {
		req.Header.Set("Authorization", "Bearer "+s.authToken)
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", decodeSyncError(resp)
	}
	return plainSHA256, cipherSHA256, nil
}

// DownloadBlob fetches /v1/blobs/{cipherSHA256}, decrypts it, and verifies expectedPlainSHA256 if provided.
func (s *Syncer) DownloadBlob(ctx context.Context, cipherSHA256, expectedPlainSHA256 string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.baseURL+"/v1/blobs/"+cipherSHA256, nil)
	if err != nil {
		return nil, err
	}
	if s.authToken != "" {
		req.Header.Set("Authorization", "Bearer "+s.authToken)
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, decodeSyncError(resp)
	}
	cipherBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	return protocol.DecryptBlob(s.dek, cipherBytes, expectedPlainSHA256)
}

// UploadKeyBundle stores the dual-layer KeyBundle on the sync server.
func (s *Syncer) UploadKeyBundle(ctx context.Context, bundle protocol.KeyBundle) error {
	resp, err := s.doJSON(ctx, http.MethodPut, "/v1/sync/keybundle", bundle)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return decodeSyncError(resp)
	}
	return nil
}

// FetchKeyBundle downloads the dual-layer KeyBundle from the sync server.
func FetchKeyBundle(ctx context.Context, serverURL, authToken string, httpClient *http.Client) (protocol.KeyBundle, error) {
	var bundle protocol.KeyBundle
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(serverURL, "/")+"/v1/sync/keybundle", nil)
	if err != nil {
		return bundle, err
	}
	if authToken != "" {
		req.Header.Set("Authorization", "Bearer "+authToken)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return bundle, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return bundle, decodeSyncError(resp)
	}
	err = json.NewDecoder(resp.Body).Decode(&bundle)
	return bundle, err
}

// IsClockDriftError reports whether err (or a wrapped error) is *ClockDriftError.
func IsClockDriftError(err error) bool {
	var cde *ClockDriftError
	return errors.As(err, &cde)
}
