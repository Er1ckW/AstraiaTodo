package conformance

import (
	"path/filepath"
	"testing"
)

func TestGoldenVectors(t *testing.T) {
	vectorsDir := filepath.Join("..", "..", "conformance", "vectors")
	results, err := RunAllVectors(vectorsDir)
	for _, r := range results {
		if !r.Passed {
			t.Errorf("vector %s failed: %v", r.Name, r.Err)
		} else {
			t.Logf("vector %s PASS", r.Name)
		}
	}
	if err != nil {
		t.Fatalf("golden vectors failed: %v", err)
	}
}
