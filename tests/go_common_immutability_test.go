package test

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// The vendored go-common/trace module is a byte-identical, source-pinned copy of
// github.com/msys/go-common at commit a79a370ee178066e3f5a163ce69f0813cb6b249c
// (from 7erminal/msys_mobilization_gateway). It must never be edited locally.
// These tests fail if any of the copied files change, even by a single byte.
const (
	pinnedGoModHash  = "e10300ac64833c11c7ae4a8c82af65d44f3c5dfd2cf36d9e430b4c15de4d5908"
	pinnedTraceHash  = "f0b64d94455e6987b27c5128c297faa3d348881738c156b4d3668e417c19035b"
	pinnedTraceTestHash = "240d88110b538ee6ab755b580c8dad18a96086bfb6ba4977c21d58a2cfeb2433"
)

func goCommonPath(parts ...string) string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", filepath.Join(parts...))
}

func TestGoCommonImmutable(t *testing.T) {
	cases := []struct {
		name string
		path string
		want string
	}{
		{"go-common/go.mod", goCommonPath("go-common", "go.mod"), pinnedGoModHash},
		{"go-common/trace/trace.go", goCommonPath("go-common", "trace", "trace.go"), pinnedTraceHash},
		{"go-common/trace/trace_test.go", goCommonPath("go-common", "trace", "trace_test.go"), pinnedTraceTestHash},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data, err := os.ReadFile(tc.path)
			if err != nil {
				t.Fatalf("read %s: %v", tc.path, err)
			}
			sum := sha256.Sum256(data)
			got := hex.EncodeToString(sum[:])
			if got != tc.want {
				t.Fatalf("%s was modified: got sha256 %s, want %s. The vendored go-common/trace copy must stay byte-identical to the pinned upstream commit.", tc.path, got, tc.want)
			}
		})
	}
}
