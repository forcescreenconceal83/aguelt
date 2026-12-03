// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package keyfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadKey(t *testing.T) {
	const marker = "synthetic-token"
	limit := strings.Repeat("x", 4096)
	for _, tt := range []struct {
		name, content, want string
	}{
		{"plain", marker, marker},
		{"utf8-bom-and-crlf", "\ufeff" + marker + "\r\n", marker},
		{"surrounding-space", " \t" + marker + "\n", marker},
		{"size-limit", limit, limit},
		{"too-large-before-trimming", limit + "\n", ""},
		{"empty", "", ""},
		{"bom-only", "\ufeff \r\n", ""},
		{"two-lines", marker + "\r\nother", ""},
		{"embedded-space", marker + " other", ""},
		{"embedded-tab", marker + "\tother", ""},
		{"nul", marker + "\x00", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "synthetic-file")
			if err := os.WriteFile(path, []byte(tt.content), 0600); err != nil {
				t.Fatal(err)
			}
			got, err := Read(path)
			if got != tt.want || (err != nil) != (tt.want == "") {
				t.Fatalf("unexpected key result: length %d, error present %t", len(got), err != nil)
			}
			if err != nil && strings.Contains(err.Error(), marker) {
				t.Error("key contents exposed in error")
			}
		})
	}
	path := filepath.Join(t.TempDir(), "missing-file")
	if got, err := Read(path); err == nil || got != "" || strings.Contains(err.Error(), "missing-file") {
		t.Error("missing key file should fail without exposing its path")
	}
}
