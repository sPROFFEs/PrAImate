package core

import (
	"crypto/sha256"
	"encoding/json"
	"strings"
)

const nativeLoopFinalPrompt = "Repeated tool actions have stopped producing new evidence. Give a final answer to the current user request using available results. Distinguish confirmed observations from unresolved questions. Do not request more tools."
const nativeLoopNotice = "Repeated tool actions produced no new evidence. Preparing a final response with tools disabled."

type nativeToolLoop struct {
	seen     map[[32]byte]bool
	previous [32]byte
	stalled  int
}

func nativeToolSignature(call nativeToolCall) [32]byte {
	args := call.Function.Arguments
	decoder := json.NewDecoder(strings.NewReader(args))
	decoder.UseNumber()
	var payload any
	if json.Valid([]byte(args)) && decoder.Decode(&payload) == nil {
		if encoded, err := json.Marshal(payload); err == nil {
			args = string(encoded)
		}
	}
	return sha256.Sum256([]byte(call.Function.Name + "\x00" + args))
}

func nativeToolBatch(calls []nativeToolCall) [32]byte {
	hash := sha256.New()
	for _, call := range calls {
		signature := nativeToolSignature(call)
		_, _ = hash.Write(signature[:])
	}
	var result [32]byte
	copy(result[:], hash.Sum(nil))
	return result
}

func (l *nativeToolLoop) repeatedSideEffect(calls []nativeToolCall) bool {
	if l.stalled == 0 || nativeToolBatch(calls) != l.previous {
		return false
	}
	for _, call := range calls {
		switch call.Function.Name {
		case "run_command", "write_file", "edit_file":
			return true
		}
		if strings.HasPrefix(call.Function.Name, "mcp_") {
			return true
		}
	}
	return false
}

func (l *nativeToolLoop) observe(call nativeToolCall, output string) bool {
	signature := nativeToolSignature(call)
	hash := sha256.New()
	_, _ = hash.Write(signature[:])
	_, _ = hash.Write([]byte(output))
	var result [32]byte
	copy(result[:], hash.Sum(nil))
	if l.seen == nil {
		l.seen = make(map[[32]byte]bool)
	}
	fresh := !l.seen[result]
	l.seen[result] = true
	return fresh
}

func (l *nativeToolLoop) completed(calls []nativeToolCall, fresh bool) bool {
	l.previous = nativeToolBatch(calls)
	if fresh {
		l.stalled = 0
	} else {
		l.stalled++
	}
	return l.stalled >= 3
}
