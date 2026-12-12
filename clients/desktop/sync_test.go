package main

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"astraia-todo/pkg/engine"
	"astraia-todo/pkg/protocol"
	"astraia-todo/pkg/server"

	"github.com/egoist/mygo/ui"
)

func TestDesktopVaultAndLiveSyncUI(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)

	store, err := server.NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer store.Close()

	h := server.NewHandler(store, server.Config{
		AuthToken: "desktop-sync-secret",
		Now:       func() time.Time { return now },
	})
	ts := httptest.NewServer(h)
	defer ts.Close()

	app := newTestApp(t, now)
	app.httpClient = ts.Client()

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	// Open unified Settings -> Server & Sync tab, enter server URL, token, and master password
	if err := tt.Click("设置"); err != nil {
		t.Fatalf("click 设置: %v", err)
	}
	tt.Frame()
	if err := tt.Click("服务器与同步"); err != nil {
		t.Fatalf("click 服务器与同步: %v", err)
	}
	tt.Frame()

	if err := tt.Focus("服务端地址"); err != nil {
		t.Fatalf("focus 服务端地址: %v", err)
	}
	tt.Type(ts.URL)
	if err := tt.Focus("Bearer Token"); err != nil {
		t.Fatalf("focus Bearer Token: %v", err)
	}
	tt.Type("desktop-sync-secret")
	if err := tt.Focus("主密码"); err != nil {
		t.Fatalf("focus 主密码: %v", err)
	}
	tt.Type("correct-desktop-passphrase")

	if err := tt.Click("创建新加密库"); err != nil {
		t.Fatalf("click 创建新加密库: %v", err)
	}
	tt.Frame()

	if !app.vaultUnlocked.Peek() {
		t.Fatalf("expected vault to be unlocked after CreateVault")
	}
	if err := tt.Click("← 返回"); err != nil {
		t.Fatalf("return from settings: %v", err)
	}
	tt.Frame()

	// Create a Task and an Event locally
	createdTask, err := app.eng.CreateTask(engine.Task{Title: "Encrypted Cloud Task"})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	createdEvent, err := app.eng.CreateEvent(engine.Event{
		Title:   "Synced Event",
		StartAt: "2026-12-14T18:00:00Z",
		EndAt:   "2026-12-14T19:00:00Z",
	})
	if err != nil {
		t.Fatalf("CreateEvent: %v", err)
	}
	app.RefreshAll()
	tt.Frame()

	// Click "立即同步" on main header
	if err := tt.Click("立即同步"); err != nil {
		t.Fatalf("click 立即同步: %v", err)
	}
	tt.Frame()

	if app.pendingCount.Peek() != 0 {
		t.Fatalf("expected 0 pending deltas after sync, got %d", app.pendingCount.Peek())
	}

	// Verify a second device fetches KeyBundle, unlocks DEK via master password, and pulls identical data
	ctx := context.Background()
	bundle, err := engine.FetchKeyBundle(ctx, ts.URL, "desktop-sync-secret", ts.Client())
	if err != nil {
		t.Fatalf("FetchKeyBundle on device 2: %v", err)
	}
	dek2, err := protocol.UnlockWithPassword(bundle, "correct-desktop-passphrase")
	if err != nil {
		t.Fatalf("UnlockWithPassword on device 2: %v", err)
	}

	eng2, err := engine.Open(":memory:", engine.Options{
		ClientID:    "desktop2",
		ActiveKeyID: bundle.KeyID,
		Now:         func() time.Time { return now.Add(time.Second) },
	})
	if err != nil {
		t.Fatalf("open device 2 engine: %v", err)
	}
	defer eng2.Close()

	syncer2, err := engine.NewSyncer(eng2, ts.URL, "desktop-sync-secret", dek2, bundle.KeyID, ts.Client())
	if err != nil {
		t.Fatalf("NewSyncer 2: %v", err)
	}
	if _, err := syncer2.SyncOnce(ctx); err != nil {
		t.Fatalf("SyncOnce device 2: %v", err)
	}

	gotTask, err := eng2.GetTask(createdTask.ID)
	if err != nil || gotTask.Title != "Encrypted Cloud Task" {
		t.Fatalf("device 2 task mismatch: %+v err=%v", gotTask, err)
	}
	gotEvent, err := eng2.GetEvent(createdEvent.ID)
	if err != nil || gotEvent.Title != "Synced Event" {
		t.Fatalf("device 2 event mismatch: %+v err=%v", gotEvent, err)
	}

	assertNoUntracked(t, tt)
}
