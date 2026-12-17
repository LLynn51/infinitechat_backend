package contracts

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestReferenceSurfaceAndEvidenceRemainPresent(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "../.."))
	report, err := Check(root)
	if err != nil || len(report.Missing) > 0 {
		t.Fatalf("reference parity missing: %+v %v", report, err)
	}
}
