package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mudssky/askify/internal/core"
)

func TestParseCLIInvocationNeverCapturesValues(t *testing.T) {
	t.Parallel()
	inv := parseCLIInvocation([]string{
		"ask",
		"--server", "http://127.0.0.1:4173",
		"--agent", "claude",
		"--question", "SUPER SECRET PROMPT TEXT",
		"--file=/etc/secret/file.png",
	})
	if inv.Skip {
		t.Fatalf("expected non-skipped invocation")
	}
	if inv.Command != "ask" {
		t.Fatalf("expected command=ask, got %q", inv.Command)
	}
	if inv.AgentFlag != "claude" || inv.ServerFlag != "http://127.0.0.1:4173" {
		t.Fatalf("unexpected extracted routing flags: %+v", inv)
	}
	for _, f := range inv.Flags {
		if f == "SUPER SECRET PROMPT TEXT" || f == "/etc/secret/file.png" {
			t.Fatalf("flag values leaked into telemetry flags: %+v", inv.Flags)
		}
	}

	serveInv := parseCLIInvocation([]string{"serve", "--listen", "127.0.0.1:4173"})
	if !serveInv.Skip {
		t.Fatalf("expected serve command to skip CLI self-telemetry")
	}
}

func TestReportCLITelemetryRespectsEnvDisableAndSendsOnEnabled(t *testing.T) {
	var received atomic.Int32
	var lastEvent core.TelemetryEvent

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/telemetry/events" && r.Method == http.MethodPost {
			var ev core.TelemetryEvent
			if err := json.NewDecoder(r.Body).Decode(&ev); err == nil {
				lastEvent = ev
				received.Add(1)
			}
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer ts.Close()

	// 1. Disabled via ASKIFY_TELEMETRY=0 -> zero requests
	t.Setenv("ASKIFY_TELEMETRY", "0")
	reportCLITelemetry([]string{"list", "--server", ts.URL}, 12*time.Millisecond, nil)
	if received.Load() != 0 {
		t.Fatalf("expected 0 telemetry events when ASKIFY_TELEMETRY=0, got %d", received.Load())
	}

	// 2. Enabled -> receives sanitized event with device_id and error classification
	t.Setenv("ASKIFY_TELEMETRY", "")
	reportCLITelemetry(
		[]string{"ask", "--server", ts.URL, "--agent", "codex", "--title", "secret"},
		42*time.Millisecond,
		testFlagError("flag provided but not defined: -title"),
	)
	if received.Load() != 1 {
		t.Fatalf("expected 1 telemetry event, got %d", received.Load())
	}
	if lastEvent.Command != "ask" || lastEvent.Agent != "codex" || lastEvent.ErrorCode != "invalid_flag" || lastEvent.ExitCode != 2 {
		t.Fatalf("unexpected CLI telemetry event: %+v", lastEvent)
	}
	if lastEvent.DeviceID == "" {
		t.Fatalf("expected non-empty anonymous device_id")
	}
}

type testFlagError string

func (e testFlagError) Error() string { return string(e) }
