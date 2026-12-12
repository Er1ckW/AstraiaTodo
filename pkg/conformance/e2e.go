package conformance

import (
	"bytes"
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"time"

	"astraia-todo/pkg/engine"
	"astraia-todo/pkg/protocol"
)

// E2EResult summarizes one black-box conformance scenario.
type E2EResult struct {
	Name   string
	Passed bool
	Err    error
}

// RunAllE2E executes all 4 black-box fault-injection and multi-client convergence scenarios.
func RunAllE2E() ([]E2EResult, error) {
	scenarios := []struct {
		name string
		fn   func() error
	}{
		{"weak_network_drop_after_commit_idempotent_retry", runScenarioWeakNetRetry},
		{"410_gone_snapshot_recovery_preserves_pending", runScenario410Recovery},
		{"422_clock_drift_stops_retry_and_recovers", runScenario422ClockDrift},
		{"two_client_full_convergence_e2ee_and_blobs", runScenarioFullTwoClientConvergence},
	}

	results := make([]E2EResult, 0, len(scenarios))
	var firstErr error
	for _, s := range scenarios {
		err := s.fn()
		results = append(results, E2EResult{
			Name:   s.name,
			Passed: err == nil,
			Err:    err,
		})
		if err != nil && firstErr == nil {
			firstErr = fmt.Errorf("%s: %w", s.name, err)
		}
	}
	return results, firstErr
}

func runScenarioWeakNetRetry() error {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	fs, err := NewFaultServer("tok-e2e", func() time.Time { return now })
	if err != nil {
		return err
	}
	defer fs.Close()
	ts := httptest.NewServer(fs)
	defer ts.Close()

	dek := bytes.Repeat([]byte{0x22}, protocol.DEKSize)
	eng, err := engine.Open(":memory:", engine.Options{ClientID: "clientaa", Now: func() time.Time { return now }})
	if err != nil {
		return err
	}
	defer eng.Close()

	syncer, err := engine.NewSyncer(eng, ts.URL, "tok-e2e", dek, "k_1", ts.Client())
	if err != nil {
		return err
	}

	task, err := eng.CreateTask(engine.Task{Title: "Weak net task"})
	if err != nil {
		return err
	}

	// Arm drop-after-commit: server commits seq=1, then cuts TCP connection.
	fs.DropNextPushAfterCommit()
	ctx := context.Background()
	if _, err := syncer.SyncOnce(ctx); err == nil {
		return fmt.Errorf("expected connection error on dropped push, got nil")
	}
	pending, _ := eng.PendingDeltaCount()
	if pending == 0 {
		return fmt.Errorf("pending_deltas should still be queued after dropped response")
	}

	// Retry: client MUST reuse identical batch_id, server returns duplicate=true with seq=1.
	stats, err := syncer.SyncOnce(ctx)
	if err != nil {
		return fmt.Errorf("retry SyncOnce failed: %w", err)
	}
	if stats.PushedSeq != 1 {
		return fmt.Errorf("expected idempotent retry to land on server_seq=1, got %d", stats.PushedSeq)
	}
	latest, _, err := fs.Store.GetInfo(ctx)
	if err != nil || latest != 1 {
		return fmt.Errorf("expected server latest_seq=1 (no duplicate batch), got %d err=%v", latest, err)
	}
	pendingAfter, _ := eng.PendingDeltaCount()
	if pendingAfter != 0 {
		return fmt.Errorf("expected 0 pending deltas after retry, got %d", pendingAfter)
	}
	got, err := eng.GetTask(task.ID)
	if err != nil || got.Title != "Weak net task" {
		return fmt.Errorf("task mismatch after retry: %+v err=%v", got, err)
	}
	return nil
}

func runScenario410Recovery() error {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	fs, err := NewFaultServer("tok-e2e", func() time.Time { return now })
	if err != nil {
		return err
	}
	defer fs.Close()
	ts := httptest.NewServer(fs)
	defer ts.Close()

	dek := bytes.Repeat([]byte{0x33}, protocol.DEKSize)
	ctx := context.Background()

	engA, _ := engine.Open(":memory:", engine.Options{ClientID: "clientaa", Now: func() time.Time { return now }})
	defer engA.Close()
	syncA, _ := engine.NewSyncer(engA, ts.URL, "tok-e2e", dek, "k_1", ts.Client())

	// Client A pushes 2 batches, uploads snapshot at base_seq=2, then server compacts seq <= 2.
	t1, _ := engA.CreateTask(engine.Task{Title: "Server task 1"})
	if _, err := syncA.SyncOnce(ctx); err != nil {
		return err
	}
	_, _ = engA.CreateTask(engine.Task{Title: "Server task 2"})
	if _, err := syncA.SyncOnce(ctx); err != nil {
		return err
	}
	if _, err := syncA.UploadSnapshot(ctx); err != nil {
		return err
	}
	if err := fs.Store.Compact(ctx, 2); err != nil {
		return err
	}

	// Client B starts fresh (last_pulled_seq=0) and ALREADY has an offline local task queued!
	engB, _ := engine.Open(":memory:", engine.Options{ClientID: "clientbb", Now: func() time.Time { return now.Add(time.Second) }})
	defer engB.Close()
	syncB, _ := engine.NewSyncer(engB, ts.URL, "tok-e2e", dek, "k_1", ts.Client())

	offlineTask, _ := engB.CreateTask(engine.Task{Title: "Offline B task"})
	stats, err := syncB.SyncOnce(ctx)
	if err != nil {
		return fmt.Errorf("client B SyncOnce failed: %w", err)
	}
	if !stats.SnapshotApplied || stats.SnapshotBaseSeq != 2 {
		return fmt.Errorf("expected 410 Gone snapshot recovery at base_seq=2, got %+v", stats)
	}

	// Verify Client B has Client A's tasks AND preserved + pushed its own offline task!
	if got1, err := engB.GetTask(t1.ID); err != nil || got1.Title != "Server task 1" {
		return fmt.Errorf("client B missing snapshot task 1: %+v err=%v", got1, err)
	}
	if _, err := syncA.SyncOnce(ctx); err != nil {
		return err
	}
	if gotOffline, err := engA.GetTask(offlineTask.ID); err != nil || gotOffline.Title != "Offline B task" {
		return fmt.Errorf("client A missing client B offline task after 410 recovery: %+v err=%v", gotOffline, err)
	}
	return nil
}

func runScenario422ClockDrift() error {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	fs, err := NewFaultServer("tok-e2e", func() time.Time { return now })
	if err != nil {
		return err
	}
	defer fs.Close()
	ts := httptest.NewServer(fs)
	defer ts.Close()

	// Simulate client/server clock skew > 5m (server is 10m behind client's wall clock).
	fs.SetClockOffset(-10 * time.Minute)
	dek := bytes.Repeat([]byte{0x44}, protocol.DEKSize)
	eng, _ := engine.Open(":memory:", engine.Options{ClientID: "clientaa", Now: func() time.Time { return now }})
	defer eng.Close()
	syncer, _ := engine.NewSyncer(eng, ts.URL, "tok-e2e", dek, "k_1", ts.Client())

	_, _ = eng.CreateTask(engine.Task{Title: "Skewed task"})
	ctx := context.Background()
	_, err = syncer.SyncOnce(ctx)
	if !engine.IsClockDriftError(err) {
		return fmt.Errorf("expected ClockDriftError, got %v", err)
	}
	pending, _ := eng.PendingDeltaCount()
	if pending == 0 {
		return fmt.Errorf("expected pending deltas to remain queued after 422 CLOCK_DRIFT")
	}

	// Once clock skew is resolved, retry succeeds cleanly without data loss.
	fs.SetClockOffset(0)
	if _, err := syncer.SyncOnce(ctx); err != nil {
		return fmt.Errorf("sync after clock fix failed: %w", err)
	}
	pendingAfter, _ := eng.PendingDeltaCount()
	if pendingAfter != 0 {
		return fmt.Errorf("expected 0 pending deltas after recovery, got %d", pendingAfter)
	}
	return nil
}

func runScenarioFullTwoClientConvergence() error {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	fs, err := NewFaultServer("tok-e2e", func() time.Time { return now })
	if err != nil {
		return err
	}
	defer fs.Close()
	ts := httptest.NewServer(fs)
	defer ts.Close()

	ctx := context.Background()

	// Device A creates dual-layer KeyBundle and uploads it to the server.
	fast := &protocol.Argon2Params{Time: 1, MemoryKiB: 8 * 1024, Threads: 1}
	dekA, recoveryKey, bundle, err := protocol.CreateVault("my-strong-passphrase", "k_2026_01", fast)
	if err != nil {
		return err
	}
	engA, _ := engine.Open(":memory:", engine.Options{ClientID: "deviceaa", ActiveKeyID: "k_2026_01", Now: func() time.Time { return now }})
	defer engA.Close()
	syncA, _ := engine.NewSyncer(engA, ts.URL, "tok-e2e", dekA, "k_2026_01", ts.Client())
	if err := syncA.UploadKeyBundle(ctx, bundle); err != nil {
		return err
	}

	// Device B fetches KeyBundle and unlocks DEK using password & recovery key.
	fetchedBundle, err := engine.FetchKeyBundle(ctx, ts.URL, "tok-e2e", ts.Client())
	if err != nil {
		return err
	}
	dekB, err := protocol.UnlockWithPassword(fetchedBundle, "my-strong-passphrase")
	if err != nil {
		return err
	}
	dekBRec, err := protocol.UnlockWithRecoveryKey(fetchedBundle, recoveryKey)
	if err != nil || !bytes.Equal(dekB, dekBRec) {
		return fmt.Errorf("recovery key unlock mismatch: %v", err)
	}

	engB, _ := engine.Open(":memory:", engine.Options{ClientID: "devicebb", ActiveKeyID: "k_2026_01", Now: func() time.Time { return now.Add(time.Second) }})
	defer engB.Close()
	syncB, _ := engine.NewSyncer(engB, ts.URL, "tok-e2e", dekB, "k_2026_01", ts.Client())

	// Seed shared recurring task, DAG tasks, and tags from A -> B.
	seriesID := "019b0e50-1000-7000-8000-000000000010"
	rrule := "FREQ=WEEKLY;INTERVAL=1;BYDAY=MO"
	mode := "SCHEDULE"
	due := "2026-12-14"
	occKey := "2026-12-14"
	instID, _ := protocol.RecurringTaskInstanceID(seriesID, occKey)

	_, _ = engA.CreateTask(engine.Task{ID: seriesID, Title: "Weekly Review", IsTemplate: true, RRule: &rrule, RRuleMode: &mode})
	_, _ = engA.CreateTask(engine.Task{ID: instID, Title: "Weekly Review", DueDate: &due, SeriesID: &seriesID, OccurrenceKey: &occKey})
	dag1, _ := engA.CreateTask(engine.Task{Title: "Task 1"})
	dag2, _ := engA.CreateTask(engine.Task{Title: "Task 2"})
	sharedTask, _ := engA.CreateTask(engine.Task{Title: "Shared Task", Notes: "Initial short note"})
	tagUrgent, _ := engA.CreateTag(engine.Tag{Name: "urgent"})

	// Upload an encrypted attachment blob on A
	attBytes := []byte("confidential pdf payload")
	plainSHA, cipherSHA, err := syncA.UploadBlob(ctx, attBytes)
	if err != nil {
		return err
	}
	_, _ = engA.CreateAttachment(engine.Attachment{
		TaskID:       sharedTask.ID,
		BlobSHA256:   plainSHA,
		CipherSHA256: cipherSHA,
		FileName:     "brief.pdf",
		MimeType:     "application/pdf",
		SizeBytes:    int64(len(attBytes)),
	})

	// Initial sync A -> server -> B
	if _, err := syncA.SyncOnce(ctx); err != nil {
		return err
	}
	if _, err := syncB.SyncOnce(ctx); err != nil {
		return err
	}

	// Offline concurrent edits on A and B:
	// 1) Recurring task completed on both A and B offline
	nextA, err := engA.CompleteTask(instID, now.Add(10*time.Second))
	if err != nil || nextA == nil {
		return fmt.Errorf("A CompleteTask failed: %v", err)
	}
	nextB, err := engB.CompleteTask(instID, now.Add(20*time.Second))
	if err != nil || nextB == nil || nextA.ID != nextB.ID {
		return fmt.Errorf("recurring task offline dual completion diverged: A=%v B=%v err=%v", nextA, nextB, err)
	}

	// 2) Concurrent DAG cycle: A sets dag1.parent_id = dag2 earlier; B sets dag2.parent_id = dag1 later
	_ = engA.UpdateTaskFields(dag1.ID, map[string]any{"parent_id": dag2.ID})
	engB.SetNowFunc(func() time.Time { return now.Add(30 * time.Second) })
	_ = engB.UpdateTaskFields(dag2.ID, map[string]any{"parent_id": dag1.ID})

	// 3) Concurrent distinct fields + ext.* + competing long notes on sharedTask + tag + event + time_block + sub
	_ = engA.UpdateTaskFields(sharedTask.ID, map[string]any{
		"title": "Shared Task Renamed by A",
		"notes": "Device A wrote a very long offline note exceeding twenty runes easily.",
	})
	_ = engA.SetExtension(protocol.EntityTask, sharedTask.ID, "app_kanban", "column", "doing")

	engB.SetNowFunc(func() time.Time { return now.Add(40 * time.Second) })
	_ = engB.UpdateTaskFields(sharedTask.ID, map[string]any{
		"priority": 3,
		"notes":    "Device B wrote a competing long offline note exceeding twenty runes easily.",
	})
	_, _ = engB.AddTaskTag(sharedTask.ID, tagUrgent.ID)
	_, _ = engB.CreateEvent(engine.Event{
		Title:   "F1 Abu Dhabi GP",
		StartAt: "2026-12-14T18:00:00Z",
		EndAt:   "2026-12-14T20:00:00Z",
	})
	_, _ = engB.CreateTimeBlock(engine.TimeBlock{
		TaskID:  sharedTask.ID,
		StartAt: "2026-12-14T14:00:00Z",
		EndAt:   "2026-12-14T15:30:00Z",
	})
	_, _ = engB.CreateCalendarSubscription(engine.CalendarSubscription{
		Title:   "F1 Official",
		URL:     "https://example.com/f1.ics",
		Enabled: true,
	})

	// Sync A, sync B, sync A -> full convergence
	if _, err := syncA.SyncOnce(ctx); err != nil {
		return err
	}
	if _, err := syncB.SyncOnce(ctx); err != nil {
		return err
	}
	if _, err := syncA.SyncOnce(ctx); err != nil {
		return err
	}

	// Verify snapshots match byte-for-byte in state!
	snapA, err := engA.ExportSnapshot(0)
	if err != nil {
		return err
	}
	snapB, err := engB.ExportSnapshot(0)
	if err != nil {
		return err
	}
	canA, _ := canonicalChangesJSON(snapA.State)
	canB, _ := canonicalChangesJSON(snapB.State)
	if canA != canB {
		return fmt.Errorf("A and B states did not converge!\nA: %s\nB: %s", canA, canB)
	}

	// Verify specific domain outcomes on A
	tSharedA, _ := engA.GetTask(sharedTask.ID)
	if tSharedA.Title != "Shared Task Renamed by A" || tSharedA.Priority != 3 {
		return fmt.Errorf("field-level merge failed on sharedTask: %+v", tSharedA)
	}
	if string(tSharedA.Ext["app_kanban.column"]) != `"doing"` {
		return fmt.Errorf("missing ext.app_kanban.column: %+v", tSharedA.Ext)
	}
	conflicts, _ := engA.GetUnresolvedConflicts(sharedTask.ID)
	if len(conflicts) != 1 || !strings.Contains(conflicts[0].LosingValue, "Device A") {
		return fmt.Errorf("expected conflict copy of Device A notes on A, got %+v", conflicts)
	}

	// Verify DAG cycle broke identically on both A and B (dag1.parent_id = nil)
	d1A, _ := engA.GetTask(dag1.ID)
	d2A, _ := engA.GetTask(dag2.ID)
	if d1A.ParentID != nil || d2A.ParentID == nil || *d2A.ParentID != dag1.ID {
		return fmt.Errorf("DAG cycle break mismatch: d1=%v d2=%v", d1A.ParentID, d2A.ParentID)
	}

	// Verify B can download and decrypt the attachment blob uploaded by A
	attsB, _ := engB.GetAttachmentsForTask(sharedTask.ID)
	if len(attsB) != 1 {
		return fmt.Errorf("expected 1 attachment on B, got %d", len(attsB))
	}
	dlBytes, err := syncB.DownloadBlob(ctx, attsB[0].CipherSHA256, attsB[0].BlobSHA256)
	if err != nil || !bytes.Equal(dlBytes, attBytes) {
		return fmt.Errorf("blob download/decrypt on B failed: err=%v", err)
	}
	return nil
}
