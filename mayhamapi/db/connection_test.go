package db

import (
	"bytes"
	"log"
	"os"
	"strings"
	"testing"
)

// TestGetEnvWithDefaultDoesNotLogValues guards against regressions of SEC-1:
// environment values (DB_PASSWORD and friends) must never reach the logs.
func TestGetEnvWithDefaultDoesNotLogValues(t *testing.T) {
	const sentinel = "s3ntinel-secret-value-do-not-log"

	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	t.Setenv("DB_PASSWORD", sentinel)

	if got := getEnvWithDefault("DB_PASSWORD", "fallback"); got != sentinel {
		t.Fatalf("getEnvWithDefault returned %q, want the env value", got)
	}
	if strings.Contains(buf.String(), sentinel) {
		t.Fatalf("secret value leaked into log output: %q", buf.String())
	}
	if !strings.Contains(buf.String(), "DB_PASSWORD is set") {
		t.Fatalf("expected presence log line, got %q", buf.String())
	}
}
