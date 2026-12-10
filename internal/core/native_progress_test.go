package core

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeCompactionKeepsEarlierToolEvidenceAcrossTurns(t *testing.T) {
	c := nativeTestCore(t)
	run := nativeTestRun(c)
	run.local.ContextTokens = 3200
	run.local.OutputTokens = 512
	calls := 0
	var requests [][]nativeMessage
	adapter := &nativeCLIAdapter{http: &http.Client{Transport: nativeTransport(func(req *http.Request) (*http.Response, error) {
		var input struct{ Messages []nativeMessage }
		if err := json.NewDecoder(req.Body).Decode(&input); err != nil {
			return nil, err
		}
		requests = append(requests, input.Messages)
		calls++
		switch calls {
		case 1:
			return nativeHTTP(nativeSSE("", "tool_calls", nativeCall("first", "read_file", `{"path":"observations.txt"}`))), nil
		case 2:
			return nativeHTTP(nativeSSE("", "tool_calls", nativeCall("second", "read_file", `{"path":"details.txt"}`))), nil
		default:
			return nativeHTTP(nativeSSE("Done.", "stop")), nil
		}
	})}}
	ctx := withNativeExecution(context.Background(), run)
	root := writeNativeProgressFixture(t)
	first, err := adapter.SingleShotStream(ctx, SingleShotOpts{Cwd: root, Message: "Compare the two fixture files."}, nil)
	if err != nil {
		t.Fatal(err)
	}
	last, err := adapter.ResumeStream(ctx, first.SessionID, ResumeOpts{Cwd: root, Message: "Report the earlier observation."}, nil)
	if err != nil || last == nil {
		t.Fatalf("resume: %v", err)
	}
	wire, _ := json.Marshal(requests[len(requests)-1])
	if !strings.Contains(string(wire), "Unique rows: 17") || !strings.Contains(string(wire), "observations.txt") {
		for _, m := range requests[len(requests)-1] {
			if m.Role == "user" {
				t.Logf("wire user: %s", nativeLedgerExcerpt(m.Content, 1200))
			}
		}
		t.Fatal("compaction lost an earlier concrete read result")
	}
	if strings.Count(string(wire), "Prior tool evidence") != 1 {
		t.Fatal("earlier observations were not reattached once")
	}
	raw, err := c.GetSetting(ctx, ScopeCLI, "native.session."+first.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	var saved nativeSession
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	for _, message := range saved.Messages {
		if message.Role == "user" && strings.Contains(message.Content, "Prior tool evidence") {
			t.Fatal("durable user message contained injected evidence")
		}
	}
}

func TestNativeNoProgressFinalizesWithoutMoreTools(t *testing.T) {
	c := nativeTestCore(t)
	run := nativeTestRun(c)
	var calls, tools, stops int
	adapter := &nativeCLIAdapter{http: &http.Client{Transport: nativeTransport(func(req *http.Request) (*http.Response, error) {
		var input struct {
			Tools    []nativeTool
			Messages []nativeMessage
		}
		if err := json.NewDecoder(req.Body).Decode(&input); err != nil {
			return nil, err
		}
		calls++
		if len(input.Tools) == 0 {
			return nativeHTTP(nativeSSE("The file has 17 unique rows.", "stop")), nil
		}
		if calls > 7 {
			t.Fatal("model still has access to tools after repeating the same read")
		}
		path := `{"path":"observations.txt"}`
		if calls%2 == 0 {
			path = `{"path": "observations.txt"}`
		}
		return nativeHTTP(nativeSSE("", "tool_calls", nativeCall("call", "read_file", path))), nil
	})}}
	reply, err := adapter.SingleShotStream(withNativeExecution(context.Background(), run), SingleShotOpts{Cwd: writeNativeProgressFixture(t), Message: "Read the observation."}, func(e StreamEvent) {
		if e.Type == "tool_start" {
			tools++
		}
		if e.Type == "loop_guard" {
			stops++
		}
	})
	if err != nil || reply == nil || reply.Text != "The file has 17 unique rows." || tools < 2 || tools > 4 || calls != tools+1 || stops != 1 {
		t.Fatalf("expected bounded finalization, got models=%d tools=%d stops=%d err=%v", calls, tools, stops, err)
	}
}

func TestNativeToolLoopAllowsNewEvidenceAndStopsRepeatedSideEffects(t *testing.T) {
	var loop nativeToolLoop
	for _, step := range []struct {
		offset string
		output string
	}{{"0", "first page"}, {"32", "second page"}, {"32", "second page updated"}, {"64", "second page updated"}} {
		call := nativeCall("read", "read_file", `{"path":"fixture.txt","offset":`+step.offset+`}`)
		if !loop.observe(call, step.output) || loop.completed([]nativeToolCall{call}, true) {
			t.Fatal("a different range or new result must count as progress")
		}
	}
	call := nativeCall("write", "write_file", `{"path":"fixture.txt","content":"hello"}`)
	batch := []nativeToolCall{call}
	for range 2 {
		if loop.repeatedSideEffect(batch) {
			t.Fatal("action was stopped before the repeated result was observed")
		}
		loop.completed(batch, loop.observe(call, "file saved"))
	}
	if !loop.repeatedSideEffect(batch) {
		t.Fatal("another identical write should stop after its result repeated")
	}
}

func writeNativeProgressFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for file, text := range map[string]string{"observations.txt": "Unique rows: 17\n" + strings.Repeat("sample row with repetitive detail\n", 1200), "details.txt": "Tail report: all rows reviewed\n" + strings.Repeat("details are intentionally verbose\n", 1200)} {
		if err := os.WriteFile(filepath.Join(root, file), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}
