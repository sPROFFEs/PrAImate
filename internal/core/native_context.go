package core

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

// NativeUsage is measured by the endpoint, not inferred from response bytes.
type NativeUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

type NativeContextStatus struct {
	Model            string       `json:"model"`
	Source           string       `json:"source,omitempty"`
	Window           int          `json:"window_tokens"`
	WindowKnown      bool         `json:"window_known"`
	InputUncertain   bool         `json:"input_estimate_uncertain"`
	OutputReserve    int          `json:"output_reserve_tokens"`
	SafetyReserve    int          `json:"safety_reserve_tokens"`
	InputLimit       int          `json:"input_limit_tokens"`
	EstimatedInput   int          `json:"estimated_input_tokens"`
	LastUsage        *NativeUsage `json:"last_usage,omitempty"`
	Calibration      float64      `json:"calibration"`
	Compactions      int          `json:"compactions"`
	OutputAutomatic  bool         `json:"output_automatic"`
	LastOutputLimit  int          `json:"last_output_limit_tokens,omitempty"`
	OutputRecoveries int          `json:"output_recoveries"`
}

// No universal tokenizer exists for local/remote routers. This deliberately
// conservative estimate distinguishes words, punctuation and Unicode instead
// of counting JSON escaping or base64 as model tokens. Usage can increase the
// estimate for a particular model; it never makes budgeting less conservative.
func nativeTextTokens(s string) int {
	tokens, word, space := 0, 0, 0
	flush := func() { tokens += (word+2)/3 + (space+3)/4; word, space = 0, 0 }
	for _, r := range s {
		switch {
		case r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			if space > 0 {
				flush()
			}
			word++
		case r == ' ' || r == '\t':
			if word > 0 {
				flush()
			}
			space++
		default:
			flush()
			tokens += max(1, (utf8.RuneLen(r)+1)/2)
		}
	}
	flush()
	return tokens
}

const nativeMessagePrimingTokens = 16

func nativeMessageTokens(messages []nativeMessage) int {
	n := nativeMessagePrimingTokens
	for _, message := range messages {
		n += nativeMessageCost(message)
	}
	return n
}

func nativeMessageCost(m nativeMessage) int {
	n := 12 + nativeTextTokens(m.Role) + nativeTextTokens(m.Content) + nativeTextTokens(m.Reasoning) + nativeTextTokens(m.ToolCallID)
	for _, call := range m.ToolCalls {
		n += 12 + nativeTextTokens(call.ID) + nativeTextTokens(call.Function.Name) + nativeTextTokens(call.Function.Arguments)
	}
	for _, img := range m.Images {
		// Provider usage calibrates this estimate for each vision encoder.
		n += max(1024, ((img.Width+31)/32)*((img.Height+31)/32))
	}
	return n
}

func nativeContextBudget(route ChatLocalEndpoint, previous NativeContextStatus) NativeContextStatus {
	if previous.Model != route.Model {
		previous = NativeContextStatus{Model: route.Model}
	}
	unknown := strings.Contains(route.ContextSource, "server window unknown")
	window := route.ContextTokens
	if previous.Source == "backend context rejection" && previous.Window > 0 && previous.Window < window {
		window = previous.Window
		route.ContextSource = previous.Source
		unknown = false
	}
	if unknown && previous.Model == route.Model {
		window = max(window, previous.Window)
	}
	previous.Window, previous.OutputReserve = window, route.OutputTokens
	previous.WindowKnown = !unknown
	previous.Source = route.ContextSource
	previous.OutputAutomatic = route.OutputAutomatic
	previous.SafetyReserve = max(256, window/20)
	previous.InputLimit = previous.Window - previous.OutputReserve - previous.SafetyReserve
	if previous.Calibration < 1 || math.IsNaN(previous.Calibration) || math.IsInf(previous.Calibration, 0) {
		previous.Calibration = 1
	}
	return previous
}

// The reserve guarantees some output space during compaction. In automatic
// mode it is a minimum, not a generation ceiling: short prompts can use the
// remaining window for reasoning and the final answer. Estimates already
// include tools, images, skill payloads and upward tokenizer calibration.
func nativeOutputLimit(route ChatLocalEndpoint, status NativeContextStatus) int {
	if !route.OutputAutomatic {
		return route.OutputTokens
	}
	if !status.WindowKnown || status.InputUncertain {
		return 0 // omit max_tokens; the backend owns its generation default
	}
	available := status.Window - status.SafetyReserve - status.EstimatedInput
	return max(1, available)
}

func (s *NativeContextStatus) observe(usage *NativeUsage, uncalibrated int) {
	if usage == nil {
		s.LastUsage = nil
		return
	}
	copyUsage := *usage
	s.LastUsage = &copyUsage
	if uncalibrated > 0 {
		s.Calibration = max(s.Calibration, float64(usage.PromptTokens)*1.1/float64(uncalibrated))
	}
}

func nativeContextEvent(kind string, status NativeContextStatus) StreamEvent {
	raw, _ := json.Marshal(status)
	var fields map[string]any
	_ = json.Unmarshal(raw, &fields)
	detail := fmt.Sprintf("Context ~%d/%d input tokens; %d output + %d safety reserved", status.EstimatedInput, status.InputLimit, status.OutputReserve, status.SafetyReserve)
	if status.OutputAutomatic {
		if status.LastOutputLimit > 0 {
			detail += fmt.Sprintf("; automatic output limit %d (includes reasoning)", status.LastOutputLimit)
		} else {
			detail += "; backend-selected output (includes reasoning)"
		}
	}
	if !status.WindowKnown {
		detail = "Adaptive planning threshold; backend window unknown. " + detail
	}
	if kind == "usage" && status.LastUsage != nil {
		detail = fmt.Sprintf("Endpoint usage: %d input / %d output tokens", status.LastUsage.PromptTokens, status.LastUsage.CompletionTokens)
	}
	e := StreamEvent{Type: kind, Detail: detail, Raw: fields, OK: true, Model: status.Model}
	if kind == "usage" {
		e.Usage = status.LastUsage
	}
	return e
}

// NativeContext returns only budgeting metadata, never prompts, images or keys.
// LastUsage refers to the last completed request, not the next request's size.
func (c *Core) NativeContext(ctx context.Context, chatID string) (*NativeContextStatus, error) {
	chat, err := c.GetChat(ctx, chatID)
	if err != nil {
		return nil, err
	}
	route, err := c.resolveNativeRoute(ctx, chat.Settings.Local, chat.Settings.Model)
	if err != nil {
		return nil, err
	}
	status, err := c.NativeStoredContext(ctx, chat)
	if err != nil {
		return nil, err
	}
	var previous NativeContextStatus
	if status != nil {
		previous = *status
	}
	budget := nativeContextBudget(*route, previous)
	return &budget, nil
}

// NativeStoredContext reads the last known budget without contacting the model.
func (c *Core) NativeStoredContext(ctx context.Context, chat *Chat) (*NativeContextStatus, error) {
	var session struct {
		Context NativeContextStatus `json:"context"`
	}
	if nativeIDPattern.MatchString(chat.SessionID) {
		raw, err := c.GetSetting(ctx, ScopeCLI, "native.session."+chat.SessionID)
		if err != nil {
			return nil, err
		}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &session); err != nil {
				return nil, err
			}
		}
	}
	if session.Context.Window == 0 {
		return nil, nil
	}
	return &session.Context, nil
}
