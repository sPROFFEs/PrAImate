package core

import "context"

// codexUsage meters one headless Codex process. The usage in Codex's
// turn.completed event is the running total of the whole thread, so adding it
// up across resumed turns counts earlier turns again. Per-response OTLP reports
// cover only this process and need no stored baseline.
type codexUsage struct {
	emit     StreamHandler
	receiver *TerminalUsage
	resumed  bool
	stream   []StreamEvent
}

// A receiver that cannot start must not prevent the turn itself: flush falls
// back to what the stream can report reliably.
func beginCodexUsage(model string, env map[string]string, emit StreamHandler, resumed bool) *codexUsage {
	u := &codexUsage{emit: emit, resumed: resumed}
	if emit != nil {
		// Not bound to the turn's context, so reports already sent by a
		// cancelled turn are kept. Callers always Close it.
		u.receiver, _ = beginUsageReceiver(context.Background(), nil, "codex", model, env)
	}
	return u
}

func (u *codexUsage) args() []string {
	if u.receiver == nil {
		return nil
	}
	return u.receiver.Args
}

func (u *codexUsage) env() map[string]string {
	if u.receiver == nil {
		return nil
	}
	return u.receiver.Env
}

func (u *codexUsage) Close() { u.receiver.Close() }

// handler forwards every event except the thread totals, held for flush.
func (u *codexUsage) handler() StreamHandler {
	if u.emit == nil {
		return nil
	}
	return func(e StreamEvent) {
		if e.Type == "usage" {
			u.stream = append(u.stream, e)
			return
		}
		u.emit(e)
	}
}

// flush runs after the process exits, once its exporter has shut down.
func (u *codexUsage) flush() {
	if u.emit == nil {
		return
	}
	var events []StreamEvent
	if u.receiver != nil {
		u.receiver.Close()
		u.receiver.captureMu.Lock()
		events = append(events, u.receiver.captured...)
		u.receiver.captureMu.Unlock()
	}
	// In a new thread the last total is this process's own usage. In a resumed
	// one it includes earlier turns: leave it unreported rather than inflate it.
	if len(events) == 0 && !u.resumed && len(u.stream) > 0 {
		events = u.stream[len(u.stream)-1:]
	}
	for _, e := range events {
		u.emit(e)
	}
}
