package vsh

import (
	"testing"

	"github.com/veypi/vsh/trace"
)

func TestTraceEventsIncludeSchemaSessionAndExecutionIDs(t *testing.T) {
	t.Parallel()
	session := newSession(t, &Config{
		Tracing: TraceConfig{Mode: TraceRaw},
	})

	first := mustExecSession(t, session, "echo first\n")
	second := mustExecSession(t, session, "echo second\n")

	assertTraceMetadata(t, first.Events, trace.SchemaVersion, "")
	assertTraceMetadata(t, second.Events, trace.SchemaVersion, first.Events[0].SessionID)

	if first.Events[0].ExecutionID == second.Events[0].ExecutionID {
		t.Fatalf("ExecutionID should differ across execs: %q", first.Events[0].ExecutionID)
	}
}

func TestTraceRecordsCommandResolutionSources(t *testing.T) {
	t.Parallel()
	session := newSession(t, &Config{
		Tracing: TraceConfig{Mode: TraceRaw},
	})
	writeSessionFile(t, session, "/home/agent/note.txt", []byte("payload\n"))

	result := mustExecSession(t, session, "echo hi\ncat note.txt\n")

	echoEvent := findCommandEvent(result.Events)
	if echoEvent == nil || echoEvent.Command == nil {
		t.Fatalf("missing echo call event: %#v", result.Events)
	}
	if got, want := echoEvent.Command.ResolutionSource, "builtin"; got != want {
		t.Fatalf("echo ResolutionSource = %q, want %q", got, want)
	}

	startEvents := findCommandEvents(result.Events, trace.EventCommandStart, "cat")
	if len(startEvents) != 1 {
		t.Fatalf("command.start cat events = %d, want 1", len(startEvents))
	}

	// vsh fork (D14): bare cat short-circuits through the registry.
	if got, want := startEvents[0].Command.ResolutionSource, "registry"; got != want {
		t.Fatalf("bare cat ResolutionSource = %q, want %q", got, want)
	}
	if got, want := startEvents[0].Command.ResolvedPath, ""; got != want {
		t.Fatalf("bare cat ResolvedPath = %q, want %q", got, want)
	}

}

func TestTraceRecordsFileMutationEvents(t *testing.T) {
	t.Parallel()
	session := newSession(t, &Config{
		Tracing: TraceConfig{Mode: TraceRaw},
	})

	result := mustExecSession(t, session, ""+
		"mkdir -p work\n"+
		"echo hi > work/source.txt\n"+
		"cp work/source.txt work/copy.txt\n"+
		"mv work/copy.txt work/final.txt\n"+
		"rm work/source.txt\n")

	assertFileMutation(t, result.Events, "mkdir", "/home/agent/work", "", "")
	assertFileMutation(t, result.Events, "write", "/home/agent/work/source.txt", "", "")
	assertFileMutation(t, result.Events, "copy", "/home/agent/work/copy.txt", "/home/agent/work/source.txt", "/home/agent/work/copy.txt")
	assertFileMutation(t, result.Events, "rename", "/home/agent/work/final.txt", "/home/agent/work/copy.txt", "/home/agent/work/final.txt")
	assertFileMutation(t, result.Events, "remove", "/home/agent/work/source.txt", "/home/agent/work/source.txt", "")
}

func assertTraceMetadata(t *testing.T, events []trace.Event, schema, sessionID string) {
	t.Helper()

	if len(events) == 0 {
		t.Fatal("expected trace events")
	}
	for i := range events {
		event := events[i]
		if got, want := event.Schema, schema; got != want {
			t.Fatalf("event schema = %q, want %q", got, want)
		}
		if event.SessionID == "" {
			t.Fatal("event SessionID should not be empty")
		}
		if event.ExecutionID == "" {
			t.Fatal("event ExecutionID should not be empty")
		}
		if sessionID != "" && event.SessionID != sessionID {
			t.Fatalf("event SessionID = %q, want %q", event.SessionID, sessionID)
		}
	}
}

func findCommandEvent(events []trace.Event) *trace.Event {
	for i := range events {
		if events[i].Kind == trace.EventCallExpanded && events[i].Command != nil && events[i].Command.Name == "echo" {
			return &events[i]
		}
	}
	return nil
}

func findCommandEvents(events []trace.Event, kind trace.Kind, resolvedName string) []trace.Event {
	out := make([]trace.Event, 0, 2)
	for i := range events {
		event := events[i]
		if event.Kind != kind || event.Command == nil {
			continue
		}
		if event.Command.ResolvedName == resolvedName {
			out = append(out, event)
		}
	}
	return out
}

func assertFileMutation(t *testing.T, events []trace.Event, action, path, fromPath, toPath string) {
	t.Helper()

	for i := range events {
		event := events[i]
		if event.Kind != trace.EventFileMutation || event.File == nil {
			continue
		}
		if event.File.Action == action && event.File.Path == path && event.File.FromPath == fromPath && event.File.ToPath == toPath {
			if event.At.IsZero() {
				t.Fatalf("file mutation action=%q path=%q has zero timestamp", action, path)
			}
			return
		}
	}

	t.Fatalf("missing file mutation action=%q path=%q from=%q to=%q in %#v", action, path, fromPath, toPath, events)
}
