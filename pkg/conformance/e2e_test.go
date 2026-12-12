package conformance

import "testing"

func TestBlackBoxE2EConformance(t *testing.T) {
	results, err := RunAllE2E()
	for _, r := range results {
		if !r.Passed {
			t.Errorf("e2e %s failed: %v", r.Name, r.Err)
		} else {
			t.Logf("e2e %s PASS", r.Name)
		}
	}
	if err != nil {
		t.Fatalf("black-box E2E conformance failed: %v", err)
	}
}
