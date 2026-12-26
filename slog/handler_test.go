package slog

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/taigrr/log-nats/v2/log"
)

func startTestNATS(t *testing.T) (*nats.Conn, func()) {
	t.Helper()
	opts := &natsserver.Options{Host: "127.0.0.1", Port: -1}
	ns, err := natsserver.NewServer(opts)
	if err != nil {
		t.Fatalf("nats server: %v", err)
	}
	ns.Start()
	if !ns.ReadyForConnections(5 * time.Second) {
		t.Fatal("nats not ready")
	}
	nc, err := nats.Connect(ns.ClientURL())
	if err != nil {
		ns.Shutdown()
		t.Fatalf("nats connect: %v", err)
	}
	log.SetDefaultConn(nc)
	return nc, func() {
		log.SetDefaultConn(nil)
		nc.Close()
		ns.Shutdown()
	}
}

func receiveEntry(ch <-chan log.Entry, timeout time.Duration) (log.Entry, bool) {
	select {
	case e := <-ch:
		return e, true
	case <-time.After(timeout):
		return log.Entry{}, false
	}
}

func subscribeCh(t *testing.T, nc *nats.Conn, subject string) <-chan log.Entry {
	t.Helper()
	ch := make(chan log.Entry, 100)
	sub, err := nc.Subscribe(subject, func(msg *nats.Msg) {
		var e log.Entry
		if err := json.Unmarshal(msg.Data, &e); err == nil {
			ch <- e
		}
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	nc.Flush()
	t.Cleanup(func() { sub.Unsubscribe() })
	return ch
}

func TestHandler_Enabled(t *testing.T) {
	h := NewHandler(WithLevel(slog.LevelWarn))
	if h.Enabled(context.Background(), slog.LevelInfo) {
		t.Error("expected Info to be disabled when min level is Warn")
	}
	if !h.Enabled(context.Background(), slog.LevelWarn) {
		t.Error("expected Warn to be enabled")
	}
	if !h.Enabled(context.Background(), slog.LevelError) {
		t.Error("expected Error to be enabled")
	}
}

func TestHandler_Handle(t *testing.T) {
	nc, cleanup := startTestNATS(t)
	defer cleanup()

	ch := subscribeCh(t, nc, "logging.test-ns.INFO")

	h := NewHandler(WithNamespace("test-ns"))
	logger := slog.New(h)
	logger.Info("hello world", "key", "value")

	e, ok := receiveEntry(ch, time.Second)
	if !ok {
		t.Fatal("timed out waiting for log entry")
	}
	if e.Namespace != "test-ns" {
		t.Errorf("namespace = %q, want %q", e.Namespace, "test-ns")
	}
	if e.Level != "INFO" {
		t.Errorf("level = %q, want INFO", e.Level)
	}
	if e.Output == "" {
		t.Error("output should not be empty")
	}
}

func TestHandler_WithAttrs(t *testing.T) {
	nc, cleanup := startTestNATS(t)
	defer cleanup()

	ch := subscribeCh(t, nc, "logging.default.INFO")

	h := NewHandler()
	h2 := h.WithAttrs([]slog.Attr{slog.String("service", "api")})
	logger := slog.New(h2)
	logger.Info("request")

	e, ok := receiveEntry(ch, time.Second)
	if !ok {
		t.Fatal("timed out")
	}
	if e.Output != "request service=api" {
		t.Errorf("output = %q, want %q", e.Output, "request service=api")
	}
}

func TestHandler_WithGroup(t *testing.T) {
	nc, cleanup := startTestNATS(t)
	defer cleanup()

	ch := subscribeCh(t, nc, "logging.default.INFO")

	h := NewHandler()
	h2 := h.WithGroup("http").WithAttrs([]slog.Attr{slog.Int("status", 200)})
	logger := slog.New(h2)
	logger.Info("done")

	e, ok := receiveEntry(ch, time.Second)
	if !ok {
		t.Fatal("timed out")
	}
	if e.Output != "done http.status=200" {
		t.Errorf("output = %q, want %q", e.Output, "done http.status=200")
	}
}

func TestHandler_GroupAttr(t *testing.T) {
	nc, cleanup := startTestNATS(t)
	defer cleanup()

	ch := subscribeCh(t, nc, "logging.default.INFO")

	logger := slog.New(NewHandler())
	logger.Info("done", slog.Group("http", slog.Int("status", 200), slog.String("method", "GET")))

	e, ok := receiveEntry(ch, time.Second)
	if !ok {
		t.Fatal("timed out")
	}
	if e.Output != "done http.status=200 http.method=GET" {
		t.Errorf("output = %q, want %q", e.Output, "done http.status=200 http.method=GET")
	}
}

func TestHandler_GroupAttrWithWithGroup(t *testing.T) {
	nc, cleanup := startTestNATS(t)
	defer cleanup()

	ch := subscribeCh(t, nc, "logging.default.INFO")

	logger := slog.New(NewHandler().WithGroup("request"))
	logger.Info("done", slog.Group("http", slog.Int("status", 200)))

	e, ok := receiveEntry(ch, time.Second)
	if !ok {
		t.Fatal("timed out")
	}
	if e.Output != "done request.http.status=200" {
		t.Errorf("output = %q, want %q", e.Output, "done request.http.status=200")
	}
}

func TestHandler_QuotesAmbiguousStringAttrs(t *testing.T) {
	nc, cleanup := startTestNATS(t)
	defer cleanup()

	ch := subscribeCh(t, nc, "logging.default.INFO")

	logger := slog.New(NewHandler())
	logger.Info("request",
		slog.String("path", "/search?q=log nats"),
		slog.String("empty", ""),
		slog.String("esc", "\x1b[31mred\x1b[0m"),
		slog.String("plain", "ok"),
	)

	e, ok := receiveEntry(ch, time.Second)
	if !ok {
		t.Fatal("timed out")
	}
	want := `request path="/search?q=log nats" empty="" esc="\x1b[31mred\x1b[0m" plain=ok`
	if e.Output != want {
		t.Errorf("output = %q, want %q", e.Output, want)
	}
}

func TestHandler_WithAttrsKeepsCurrentGroup(t *testing.T) {
	nc, cleanup := startTestNATS(t)
	defer cleanup()

	ch := subscribeCh(t, nc, "logging.default.INFO")

	logger := slog.New(
		NewHandler().
			WithGroup("request").
			WithAttrs([]slog.Attr{slog.String("id", "abc")}).
			WithGroup("http"),
	)
	logger.Info("done", slog.Int("status", 200))

	e, ok := receiveEntry(ch, time.Second)
	if !ok {
		t.Fatal("timed out")
	}
	if e.Output != "done request.id=abc request.http.status=200" {
		t.Errorf("output = %q, want %q", e.Output, "done request.id=abc request.http.status=200")
	}
}

func TestSlogLevelMapping(t *testing.T) {
	tests := []struct {
		level slog.Level
		want  string
	}{
		{slog.LevelDebug, "DEBUG"},
		{slog.LevelInfo, "INFO"},
		{slog.LevelWarn, "WARN"},
		{slog.LevelError, "ERROR"},
	}
	for _, tt := range tests {
		got := slogLevelToString(tt.level)
		if got != tt.want {
			t.Errorf("slogLevelToString(%v) = %q, want %q", tt.level, got, tt.want)
		}
	}
}

func TestHandler_EmptyNamespaceUsesDefault(t *testing.T) {
	nc, cleanup := startTestNATS(t)
	defer cleanup()

	ch := subscribeCh(t, nc, "logging.default.INFO")
	logger := slog.New(NewHandler(WithNamespace("custom"), WithNamespace("")))
	logger.Info("default namespace")

	entry, ok := receiveEntry(ch, time.Second)
	if !ok {
		t.Fatal("timed out waiting for entry on default namespace subject")
	}
	if entry.Namespace != log.DefaultNamespace {
		t.Errorf("namespace = %q, want %q", entry.Namespace, log.DefaultNamespace)
	}
}

<<<<<<< HEAD
// countingValue exposes repeated evaluation of attributes bound to a handler.
type countingValue struct {
	calls int
}

func (value *countingValue) LogValue() slog.Value {
	value.calls++
	return slog.IntValue(value.calls)
}

func TestHandler_WithAttrsResolvesOnce(t *testing.T) {
	nc, cleanup := startTestNATS(t)
	defer cleanup()
	ch := subscribeCh(t, nc, "logging.default.INFO")
	value := &countingValue{}
	logger := slog.New(NewHandler()).With(slog.Group("bound", slog.Any("value", value)))
	if value.calls != 1 {
		t.Errorf("With evaluated LogValue %d times, want 1", value.calls)
	}
	derived := logger.WithGroup("request").With("id", "abc")
	for _, logger := range []*slog.Logger{logger, derived, logger} {
		logger.Info("event")
		entry, ok := receiveEntry(ch, time.Second)
		if !ok {
			t.Fatal("timed out waiting for entry")
		}
		want := "event bound.value=1"
		if logger == derived {
			want += " request.id=abc"
		}
		if entry.Output != want {
			t.Errorf("output = %q, want %q", entry.Output, want)
		}
	}
	if value.calls != 1 {
		t.Errorf("LogValue evaluated %d times, want 1", value.calls)
=======
// Records may arrive from adapters rather than slog.Logger. Preserve their
// timestamp and call site, and route custom levels to the expected subject.
func TestHandler_RecordMetadata(t *testing.T) {
	natsConn, cleanup := startTestNATS(t)
	defer cleanup()

	var programCounters [1]uintptr
	runtime.Callers(1, programCounters[:])
	frame, _ := runtime.CallersFrames(programCounters[:]).Next()
	wantFile := fmt.Sprintf("%s:%d", filepath.Base(frame.File), frame.Line)
	wantTime := time.Date(2026, time.December, 6, 4, 30, 0, 123456789, time.FixedZone("EST", -5*60*60))

	for _, test := range []struct {
		name      string
		level     slog.Level
		pc        uintptr
		file      string
		wireLevel string
	}{
		{"below debug", slog.LevelDebug - 1, programCounters[0], wantFile, "DEBUG"},
		{"between info and warn", slog.LevelInfo + 1, programCounters[0], wantFile, "INFO"},
		{"between warn and error", slog.LevelWarn + 1, programCounters[0], wantFile, "WARN"},
		{"above error", slog.LevelError + 1, programCounters[0], wantFile, "ERROR"},
		{"missing call site", slog.LevelInfo, 0, "???", "INFO"},
	} {
		t.Run(test.name, func(t *testing.T) {
			entries := subscribeCh(t, natsConn, "logging.metadata."+test.wireLevel)
			record := slog.NewRecord(wantTime, test.level, "adapter record", test.pc)
			record.AddAttrs(slog.String("source", "adapter"))
			handler := NewHandler(WithNamespace("metadata"))
			if err := handler.Handle(context.Background(), record); err != nil {
				t.Fatal(err)
			}
			entry, ok := receiveEntry(entries, time.Second)
			if !ok {
				t.Fatal("timed out waiting for record on expected level subject")
			}
			if !entry.Timestamp.Equal(wantTime) {
				t.Errorf("timestamp = %v, want %v", entry.Timestamp, wantTime)
			}
			if entry.File != test.file {
				t.Errorf("file = %q, want %q", entry.File, test.file)
			}
			if entry.Level != test.wireLevel || entry.Namespace != "metadata" {
				t.Errorf("routing metadata = %q/%q, want metadata/%s", entry.Namespace, entry.Level, test.wireLevel)
			}
			if entry.Output != "adapter record source=adapter" {
				t.Errorf("output = %q", entry.Output)
			}
		})
>>>>>>> origin/cd/entry-wire-tests-20261206
	}
}
