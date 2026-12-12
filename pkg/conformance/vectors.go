package conformance

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"astraia-todo/pkg/engine"
	"astraia-todo/pkg/protocol"
)

// VectorResult reports the outcome of running one golden test vector file.
type VectorResult struct {
	Name   string
	Passed bool
	Err    error
}

// RunAllVectors executes every JSON fixture in vectorsDir against pkg/protocol and pkg/engine.
func RunAllVectors(vectorsDir string) ([]VectorResult, error) {
	runners := []struct {
		file string
		fn   func(path string) error
	}{
		{"hlc.json", runHLCVector},
		{"fractional_index.json", runFracIndexVector},
		{"crypto_envelope.json", runCryptoEnvelopeVector},
		{"merge_convergence.json", runMergeConvergenceVector},
		{"merge_fields_and_ext.json", runMergeFieldsAndExtVector},
		{"merge_todo_edges.json", runMergeTodoEdgesVector},
		{"merge_event_timeblock_sub.json", runMergeEventTimeBlockSubVector},
	}

	results := make([]VectorResult, 0, len(runners))
	var firstErr error
	for _, r := range runners {
		p := filepath.Join(vectorsDir, r.file)
		err := r.fn(p)
		results = append(results, VectorResult{
			Name:   r.file,
			Passed: err == nil,
			Err:    err,
		})
		if err != nil && firstErr == nil {
			firstErr = fmt.Errorf("%s: %w", r.file, err)
		}
	}
	return results, firstErr
}

func readJSONFile(path string, dst any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dst)
}

func runHLCVector(path string) error {
	var v struct {
		MaxClockDriftSeconds int64 `json:"max_clock_drift_seconds"`
		ParseCases           []struct {
			Input string `json:"input"`
			Valid bool   `json:"valid"`
		} `json:"parse_cases"`
		CompareCases []struct {
			A        string `json:"a"`
			B        string `json:"b"`
			Expected int    `json:"expected"`
		} `json:"compare_cases"`
		ClockSteps []struct {
			Name        string `json:"name"`
			Op          string `json:"op"`
			Now         string `json:"now"`
			Remote      string `json:"remote"`
			Expected    string `json:"expected"`
			ExpectError string `json:"expect_error"`
		} `json:"clock_steps"`
	}
	if err := readJSONFile(path, &v); err != nil {
		return err
	}

	for _, tc := range v.ParseCases {
		_, err := protocol.ParseHLC(tc.Input)
		if tc.Valid && err != nil {
			return fmt.Errorf("parse %q expected valid, got %v", tc.Input, err)
		}
		if !tc.Valid && err == nil {
			return fmt.Errorf("parse %q expected invalid, succeeded", tc.Input)
		}
	}

	for _, tc := range v.CompareCases {
		got := protocol.CompareHLC(tc.A, tc.B)
		if got != tc.Expected {
			return fmt.Errorf("compare(%q, %q) = %d, want %d", tc.A, tc.B, got, tc.Expected)
		}
	}

	clk, err := protocol.NewClock("a9f3c210", protocol.HLC{}, time.Duration(v.MaxClockDriftSeconds)*time.Second)
	if err != nil {
		return err
	}
	for _, step := range v.ClockSteps {
		now, err := time.Parse(time.RFC3339Nano, step.Now)
		if err != nil {
			return err
		}
		var out protocol.HLC
		switch step.Op {
		case "tick":
			out, err = clk.Tick(now)
		case "receive":
			rem, pErr := protocol.ParseHLC(step.Remote)
			if pErr != nil {
				return pErr
			}
			out, err = clk.Receive(rem, now)
		default:
			return fmt.Errorf("unknown clock op %q", step.Op)
		}
		if step.ExpectError != "" {
			if err == nil || !errors.Is(err, protocol.ErrClockDrift) {
				return fmt.Errorf("step %s expected %s error, got %v", step.Name, step.ExpectError, err)
			}
			continue
		}
		if err != nil {
			return fmt.Errorf("step %s failed: %v", step.Name, err)
		}
		if out.String() != step.Expected {
			return fmt.Errorf("step %s got %s, want %s", step.Name, out.String(), step.Expected)
		}
	}
	return nil
}

func runFracIndexVector(path string) error {
	var v struct {
		KeyBetweenCases []struct {
			Prev         string `json:"prev"`
			Next         string `json:"next"`
			Expected     string `json:"expected"`
			MinExclusive string `json:"min_exclusive"`
			MaxExclusive string `json:"max_exclusive"`
			ExpectError  bool   `json:"expect_error"`
		} `json:"key_between_cases"`
		BatchCases []struct {
			Prev  string `json:"prev"`
			Next  string `json:"next"`
			Count int    `json:"count"`
		} `json:"batch_cases"`
	}
	if err := readJSONFile(path, &v); err != nil {
		return err
	}

	for _, tc := range v.KeyBetweenCases {
		got, err := protocol.KeyBetween(tc.Prev, tc.Next)
		if tc.ExpectError {
			if err == nil {
				return fmt.Errorf("KeyBetween(%q,%q) expected error, got %q", tc.Prev, tc.Next, got)
			}
			continue
		}
		if err != nil {
			return fmt.Errorf("KeyBetween(%q,%q): %v", tc.Prev, tc.Next, err)
		}
		if tc.Expected != "" && got != tc.Expected {
			return fmt.Errorf("KeyBetween(%q,%q) = %q, want %q", tc.Prev, tc.Next, got, tc.Expected)
		}
		if tc.MinExclusive != "" && !(tc.MinExclusive < got) {
			return fmt.Errorf("expected %q < %q", tc.MinExclusive, got)
		}
		if tc.MaxExclusive != "" && !(got < tc.MaxExclusive) {
			return fmt.Errorf("expected %q < %q", got, tc.MaxExclusive)
		}
	}

	for _, bc := range v.BatchCases {
		keys, err := protocol.KeysBetween(bc.Prev, bc.Next, bc.Count)
		if err != nil {
			return err
		}
		if len(keys) != bc.Count {
			return fmt.Errorf("KeysBetween count %d != %d", len(keys), bc.Count)
		}
		prev := bc.Prev
		for _, k := range keys {
			if prev != "" && !(prev < k) {
				return fmt.Errorf("batch order broken: %q >= %q", prev, k)
			}
			prev = k
		}
		if bc.Next != "" && !(prev < bc.Next) {
			return fmt.Errorf("batch order broken at end: %q >= %q", prev, bc.Next)
		}
	}
	return nil
}

func runCryptoEnvelopeVector(path string) error {
	var v struct {
		DEKHex          string `json:"dek_hex"`
		ProtocolVersion int    `json:"protocol_version"`
		BatchID         string `json:"batch_id"`
		ClientID        string `json:"client_id"`
		KeyID           string `json:"key_id"`
		ClientSentAt    string `json:"client_sent_at"`
		NonceBase64     string `json:"nonce_base64"`
		ExpectedAAD     string `json:"expected_aad"`
		PlaintextJSON   string `json:"plaintext_json"`
	}
	if err := readJSONFile(path, &v); err != nil {
		return err
	}

	dek, err := hex.DecodeString(v.DEKHex)
	if err != nil {
		return err
	}
	nonce, err := base64.StdEncoding.DecodeString(v.NonceBase64)
	if err != nil {
		return err
	}
	sentAt, err := time.Parse(time.RFC3339Nano, v.ClientSentAt)
	if err != nil {
		return err
	}

	aad, err := protocol.EnvelopeAAD(v.ProtocolVersion, v.BatchID, v.ClientID, v.KeyID)
	if err != nil {
		return err
	}
	if string(aad) != v.ExpectedAAD {
		return fmt.Errorf("AAD mismatch: got %q, want %q", string(aad), v.ExpectedAAD)
	}

	env, err := protocol.SealPayloadWithNonce(dek, v.BatchID, v.ClientID, v.KeyID, sentAt, nonce, []byte(v.PlaintextJSON))
	if err != nil {
		return err
	}
	got, err := protocol.OpenPayload(dek, env)
	if err != nil {
		return err
	}
	if !bytes.Equal(got, []byte(v.PlaintextJSON)) {
		return fmt.Errorf("decrypted plaintext mismatch")
	}

	tampered := env
	tampered.KeyID = "wrong_key"
	if _, err := protocol.OpenPayload(dek, tampered); !errors.Is(err, protocol.ErrCryptoFailed) {
		return fmt.Errorf("expected ErrCryptoFailed on tampered key_id, got %v", err)
	}
	return nil
}

func openVectorEngine(now time.Time, clientID string) (*engine.Engine, error) {
	return engine.Open(":memory:", engine.Options{
		ClientID: clientID,
		Now:      func() time.Time { return now },
	})
}

func canonicalChangesJSON(changes []protocol.Change) (string, error) {
	normalized := make([]protocol.Change, len(changes))
	for i, c := range changes {
		var val any
		if err := json.Unmarshal(c.Value, &val); err != nil {
			return "", err
		}
		b, err := json.Marshal(val)
		if err != nil {
			return "", err
		}
		normalized[i] = protocol.Change{
			EntityType: c.EntityType,
			EntityID:   c.EntityID,
			Field:      c.Field,
			Value:      b,
			HLC:        c.HLC,
		}
	}
	b, err := json.Marshal(normalized)
	return string(b), err
}

func runMergeConvergenceVector(path string) error {
	var v struct {
		Now                   string            `json:"now"`
		Changes               []protocol.Change `json:"changes"`
		ExpectedSnapshotState []protocol.Change `json:"expected_snapshot_state"`
	}
	if err := readJSONFile(path, &v); err != nil {
		return err
	}
	now, err := time.Parse(time.RFC3339Nano, v.Now)
	if err != nil {
		return err
	}

	expectedJSON, err := canonicalChangesJSON(v.ExpectedSnapshotState)
	if err != nil {
		return err
	}

	// Order 1: forward, applied 3 times (idempotency)
	eng1, err := openVectorEngine(now, "vecnode1")
	if err != nil {
		return err
	}
	defer eng1.Close()
	for i := 0; i < 3; i++ {
		if _, err := eng1.ApplyRemoteChanges(v.Changes); err != nil {
			return err
		}
	}
	snap1, err := eng1.ExportSnapshot(1)
	if err != nil {
		return err
	}
	got1, err := canonicalChangesJSON(snap1.State)
	if err != nil {
		return err
	}
	if got1 != expectedJSON {
		return fmt.Errorf("forward/idempotent state mismatch:\ngot:  %s\nwant: %s", got1, expectedJSON)
	}

	// Order 2: reversed (commutativity)
	rev := make([]protocol.Change, len(v.Changes))
	for i := range v.Changes {
		rev[i] = v.Changes[len(v.Changes)-1-i]
	}
	eng2, err := openVectorEngine(now, "vecnode2")
	if err != nil {
		return err
	}
	defer eng2.Close()
	if _, err := eng2.ApplyRemoteChanges(rev); err != nil {
		return err
	}
	snap2, err := eng2.ExportSnapshot(1)
	if err != nil {
		return err
	}
	got2, err := canonicalChangesJSON(snap2.State)
	if err != nil {
		return err
	}
	if got2 != expectedJSON {
		return fmt.Errorf("reversed state mismatch:\ngot:  %s\nwant: %s", got2, expectedJSON)
	}
	return nil
}

func runMergeFieldsAndExtVector(path string) error {
	var v struct {
		Now                     string            `json:"now"`
		IncomingChanges         []protocol.Change `json:"incoming_changes"`
		LocalTaskTitleUpdate    string            `json:"local_task_title_update"`
		ExpectedPreservedFields []protocol.Change `json:"expected_preserved_fields"`
	}
	if err := readJSONFile(path, &v); err != nil {
		return err
	}
	now, err := time.Parse(time.RFC3339Nano, v.Now)
	if err != nil {
		return err
	}

	eng, err := openVectorEngine(now, "vecnode1")
	if err != nil {
		return err
	}
	defer eng.Close()

	if _, err := eng.ApplyRemoteChanges(v.IncomingChanges); err != nil {
		return err
	}
	if err := eng.UpdateTaskFields("t1", map[string]any{"title": v.LocalTaskTitleUpdate}); err != nil {
		return err
	}

	snap, err := eng.ExportSnapshot(1)
	if err != nil {
		return err
	}

	stateMap := make(map[string]protocol.Change, len(snap.State))
	for _, ch := range snap.State {
		stateMap[ch.EntityType+"|"+ch.EntityID+"|"+ch.Field] = ch
	}

	for _, exp := range v.ExpectedPreservedFields {
		key := exp.EntityType + "|" + exp.EntityID + "|" + exp.Field
		got, ok := stateMap[key]
		if !ok {
			return fmt.Errorf("missing preserved field %s", key)
		}
		if got.HLC != exp.HLC {
			return fmt.Errorf("field %s HLC mismatch: got %s, want %s", key, got.HLC, exp.HLC)
		}
		var gVal, eVal any
		_ = json.Unmarshal(got.Value, &gVal)
		_ = json.Unmarshal(exp.Value, &eVal)
		gb, _ := json.Marshal(gVal)
		eb, _ := json.Marshal(eVal)
		if string(gb) != string(eb) {
			return fmt.Errorf("field %s value mismatch: got %s, want %s", key, gb, eb)
		}
	}
	return nil
}

func runMergeTodoEdgesVector(path string) error {
	var v struct {
		Now           string `json:"now"`
		RecurringTask struct {
			SeriesID              string `json:"series_id"`
			RRule                 string `json:"rrule"`
			RRuleMode             string `json:"rrule_mode"`
			CurrentOccurrenceKey  string `json:"current_occurrence_key"`
			ExpectedCurrentID     string `json:"expected_current_id"`
			ExpectedNextDueDate   string `json:"expected_next_due_date"`
			ExpectedNextID        string `json:"expected_next_id"`
		} `json:"recurring_task"`
		DAGTwoNodeCycle struct {
			Changes               []protocol.Change `json:"changes"`
			ExpectedBrokenTaskID  string            `json:"expected_broken_task_id"`
			ExpectedSurvivingParent struct {
				TaskID   string `json:"task_id"`
				ParentID string `json:"parent_id"`
			} `json:"expected_surviving_parent"`
		} `json:"dag_two_node_cycle"`
		DAGThreeNodeCycle struct {
			Changes              []protocol.Change `json:"changes"`
			ExpectedBrokenTaskID string            `json:"expected_broken_task_id"`
		} `json:"dag_three_node_cycle"`
		TombstoneResurrection struct {
			Changes                    []protocol.Change `json:"changes"`
			ExpectedDeletedBefore      bool              `json:"expected_deleted_before_restore"`
			RestoreChange              protocol.Change   `json:"restore_change"`
			ExpectedDeletedAfter       bool              `json:"expected_deleted_after_restore"`
		} `json:"tombstone_resurrection"`
		NotesConflict struct {
			Changes             []protocol.Change `json:"changes"`
			ExpectedWinning     string            `json:"expected_winning_notes"`
			ExpectedLosing      string            `json:"expected_losing_notes"`
		} `json:"notes_conflict"`
	}
	if err := readJSONFile(path, &v); err != nil {
		return err
	}
	now, err := time.Parse(time.RFC3339Nano, v.Now)
	if err != nil {
		return err
	}

	eng, err := openVectorEngine(now, "vecnode1")
	if err != nil {
		return err
	}
	defer eng.Close()

	// 1. Recurring task UUIDv5
	curID, err := protocol.RecurringTaskInstanceID(v.RecurringTask.SeriesID, v.RecurringTask.CurrentOccurrenceKey)
	if err != nil {
		return err
	}
	if curID != v.RecurringTask.ExpectedCurrentID {
		return fmt.Errorf("recurring current ID got %s, want %s", curID, v.RecurringTask.ExpectedCurrentID)
	}
	rrule := v.RecurringTask.RRule
	mode := v.RecurringTask.RRuleMode
	series := v.RecurringTask.SeriesID
	due := v.RecurringTask.CurrentOccurrenceKey
	occKey := v.RecurringTask.CurrentOccurrenceKey
	if _, err := eng.CreateTask(engine.Task{
		ID:         series,
		Title:      "Weekly Task",
		IsTemplate: true,
		RRule:      &rrule,
		RRuleMode:  &mode,
	}); err != nil {
		return err
	}
	if _, err := eng.CreateTask(engine.Task{
		ID:            curID,
		Title:         "Weekly Task",
		DueDate:       &due,
		SeriesID:      &series,
		OccurrenceKey: &occKey,
	}); err != nil {
		return err
	}
	nextTask, err := eng.CompleteTask(curID, now)
	if err != nil || nextTask == nil {
		return fmt.Errorf("CompleteTask failed: next=%v err=%v", nextTask, err)
	}
	if nextTask.ID != v.RecurringTask.ExpectedNextID {
		return fmt.Errorf("next instance ID got %s, want %s", nextTask.ID, v.RecurringTask.ExpectedNextID)
	}
	if nextTask.DueDate == nil || *nextTask.DueDate != v.RecurringTask.ExpectedNextDueDate {
		return fmt.Errorf("next due date mismatch: %v", nextTask.DueDate)
	}

	// 2. 2-node DAG cycle
	if _, err := eng.ApplyRemoteChanges(v.DAGTwoNodeCycle.Changes); err != nil {
		return err
	}
	broken2, err := eng.GetTask(v.DAGTwoNodeCycle.ExpectedBrokenTaskID)
	if err != nil || broken2.ParentID != nil {
		return fmt.Errorf("2-node cycle expected %s.parent_id=nil, got %+v err=%v", v.DAGTwoNodeCycle.ExpectedBrokenTaskID, broken2.ParentID, err)
	}
	surv2, err := eng.GetTask(v.DAGTwoNodeCycle.ExpectedSurvivingParent.TaskID)
	if err != nil || surv2.ParentID == nil || *surv2.ParentID != v.DAGTwoNodeCycle.ExpectedSurvivingParent.ParentID {
		return fmt.Errorf("2-node cycle surviving parent mismatch: %+v err=%v", surv2.ParentID, err)
	}

	// 3. 3-node DAG cycle
	if _, err := eng.ApplyRemoteChanges(v.DAGThreeNodeCycle.Changes); err != nil {
		return err
	}
	broken3, err := eng.GetTask(v.DAGThreeNodeCycle.ExpectedBrokenTaskID)
	if err != nil || broken3.ParentID != nil {
		return fmt.Errorf("3-node cycle expected %s.parent_id=nil, got %+v err=%v", v.DAGThreeNodeCycle.ExpectedBrokenTaskID, broken3.ParentID, err)
	}

	// 4. Tombstone explicit resurrection
	if _, err := eng.ApplyRemoteChanges(v.TombstoneResurrection.Changes); err != nil {
		return err
	}
	tdel, err := eng.GetTask("t_del")
	if err != nil || tdel.Deleted != v.TombstoneResurrection.ExpectedDeletedBefore {
		return fmt.Errorf("tombstone before restore mismatch: deleted=%v err=%v", tdel.Deleted, err)
	}
	if _, err := eng.ApplyRemoteChanges([]protocol.Change{v.TombstoneResurrection.RestoreChange}); err != nil {
		return err
	}
	tdel, err = eng.GetTask("t_del")
	if err != nil || tdel.Deleted != v.TombstoneResurrection.ExpectedDeletedAfter {
		return fmt.Errorf("tombstone after restore mismatch: deleted=%v err=%v", tdel.Deleted, err)
	}

	// 5. Notes conflict copy
	if _, err := eng.ApplyRemoteChanges(v.NotesConflict.Changes); err != nil {
		return err
	}
	tn, err := eng.GetTask("t_notes")
	if err != nil || tn.Notes != v.NotesConflict.ExpectedWinning {
		return fmt.Errorf("notes winner mismatch: got %q, want %q", tn.Notes, v.NotesConflict.ExpectedWinning)
	}
	conflicts, err := eng.GetUnresolvedConflicts("t_notes")
	if err != nil || len(conflicts) != 1 || conflicts[0].LosingValue != v.NotesConflict.ExpectedLosing {
		return fmt.Errorf("notes conflict copy mismatch: %+v err=%v", conflicts, err)
	}
	return nil
}

func runMergeEventTimeBlockSubVector(path string) error {
	var v struct {
		Now        string            `json:"now"`
		Changes    []protocol.Change `json:"changes"`
		RangeStart string            `json:"range_start"`
		RangeEnd   string            `json:"range_end"`
		ICSSample  string            `json:"ics_sample"`
	}
	if err := readJSONFile(path, &v); err != nil {
		return err
	}
	now, err := time.Parse(time.RFC3339Nano, v.Now)
	if err != nil {
		return err
	}
	rangeStart, err := time.Parse(time.RFC3339Nano, v.RangeStart)
	if err != nil {
		return err
	}
	rangeEnd, err := time.Parse(time.RFC3339Nano, v.RangeEnd)
	if err != nil {
		return err
	}

	eng, err := openVectorEngine(now, "vecnode1")
	if err != nil {
		return err
	}
	defer eng.Close()

	if _, err := eng.ApplyRemoteChanges(v.Changes); err != nil {
		return err
	}

	parsed, err := engine.ParseICS(strings.NewReader(v.ICSSample), "sub1", rangeStart, rangeEnd, now)
	if err != nil || len(parsed) != 1 {
		return fmt.Errorf("ParseICS failed: len=%d err=%v", len(parsed), err)
	}
	if err := eng.ReplaceSubscriptionCache("sub1", parsed); err != nil {
		return err
	}

	cal, err := eng.GetCalendarRange(rangeStart, rangeEnd)
	if err != nil {
		return err
	}
	if len(cal.Events) != 1 || cal.Events[0].Title != "F1 Season Finale" {
		return fmt.Errorf("unexpected events: %+v", cal.Events)
	}
	if len(cal.TimeBlocks) != 1 || cal.TimeBlocks[0].TaskTitle != "Prepare quarterly review" {
		return fmt.Errorf("unexpected time_blocks: %+v", cal.TimeBlocks)
	}
	if len(cal.DueTasks) != 1 || cal.DueTasks[0].ID != "task1" {
		return fmt.Errorf("unexpected due_tasks: %+v", cal.DueTasks)
	}
	if len(cal.SubscriptionEvents) != 1 || cal.SubscriptionEvents[0].Title != "Lakers vs Warriors" {
		return fmt.Errorf("unexpected sub events: %+v", cal.SubscriptionEvents)
	}
	pending, err := eng.PendingDeltaCount()
	if err != nil || pending != 0 {
		return fmt.Errorf("expected 0 pending deltas after ICS cache replace, got %d (err=%v)", pending, err)
	}
	return nil
}
