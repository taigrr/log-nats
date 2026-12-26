package log

import (
	"fmt"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestPrintCaller(t *testing.T) {
	logger := NewLogger("print-caller")
	tests := []struct {
		name   string
		emit   func() int
		output string
	}{
		{name: "package/Print", emit: func() int {
			_, _, line, _ := runtime.Caller(0)
			Print("hello", "world")
			return line + 1
		}, output: "helloworld"},
		{name: "package/Printf", emit: func() int {
			_, _, line, _ := runtime.Caller(0)
			Printf("%s %d", "hello", 42)
			return line + 1
		}, output: "hello 42"},
		{name: "package/Println", emit: func() int {
			_, _, line, _ := runtime.Caller(0)
			Println("hello", "world")
			return line + 1
		}, output: "hello world\n"},
		{name: "logger/Print", emit: func() int {
			_, _, line, _ := runtime.Caller(0)
			logger.Print("hello", "world")
			return line + 1
		}, output: "helloworld"},
		{name: "logger/Printf", emit: func() int {
			_, _, line, _ := runtime.Caller(0)
			logger.Printf("%s %d", "hello", 42)
			return line + 1
		}, output: "hello 42"},
		{name: "logger/Println", emit: func() int {
			_, _, line, _ := runtime.Caller(0)
			logger.Println("hello", "world")
			return line + 1
		}, output: "hello world\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			nc, cleanup := startTestNATS(t)
			defer cleanup()
			entries, sub := subscribe(t, nc, "logging.>")
			defer sub.Unsubscribe()
			line := test.emit()
			entry, ok := receiveEntry(entries, time.Second)
			if !ok {
				t.Fatal("timed out waiting for print entry")
			}
			_, file, _, _ := runtime.Caller(0)
			want := fmt.Sprintf("%s:%d", filepath.Base(file), line)
			if entry.File != want {
				t.Errorf("caller = %q, want %q", entry.File, want)
			}
			if entry.Output != test.output {
				t.Errorf("output = %q, want %q", entry.Output, test.output)
			}
			if entry.Level != "INFO" {
				t.Errorf("level = %q, want INFO", entry.Level)
			}
		})
	}
}

func TestLoggerPrintCallerDepth(t *testing.T) {
	logger := NewLogger("print-depth")
	logger.SetInfoDepth(1)
	tests := []struct {
		name string
		emit func()
	}{
		{"Print", func() { logger.Print("wrapped") }},
		{"Printf", func() { logger.Printf("%s", "wrapped") }},
		{"Println", func() { logger.Println("wrapped") }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			nc, cleanup := startTestNATS(t)
			defer cleanup()
			entries, sub := subscribe(t, nc, "logging.print-depth.INFO")
			defer sub.Unsubscribe()
			_, file, line, _ := runtime.Caller(0)
			test.emit()
			entry, ok := receiveEntry(entries, time.Second)
			if !ok {
				t.Fatal("timed out waiting for wrapped print entry")
			}
			want := fmt.Sprintf("%s:%d", filepath.Base(file), line+1)
			if entry.File != want {
				t.Errorf("caller = %q, want %q", entry.File, want)
			}
			if logger.FileInfoDepth != 1 {
				t.Errorf("caller depth changed to %d", logger.FileInfoDepth)
			}
		})
	}
}
