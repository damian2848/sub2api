package service

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/tidwall/gjson"
)

// Buffer only the current SSE event, respecting both line and event limits.
// Keep the original framing (including comments and CRLF) for passthrough.
func readGeminiPoolFrame(reader *boundedSSELineReader) (openAICompatSSEFrame, string, error) {
	var parser openAICompatSSEFrameParser
	var raw strings.Builder
	for {
		line, err := reader.ReadLineString()
		if err != nil && !errors.Is(err, io.EOF) {
			return openAICompatSSEFrame{}, "", err
		}
		if len(line) == 0 && raw.Len() == 0 {
			return openAICompatSSEFrame{}, "", io.EOF
		}
		_, _ = raw.WriteString(line)
		trimmed := strings.TrimRight(line, "\r\n")
		if trimmed != "" {
			parser.AddLine(trimmed)
		}
		if err != nil || trimmed == "" {
			if err != nil {
				// A complete JSON payload at EOF is valid even without a final
				// separator. SSE clients still need a blank line to dispatch it.
				if !strings.HasSuffix(raw.String(), "\n") {
					_ = raw.WriteByte('\n')
				}
				_ = raw.WriteByte('\n')
			}
			frame, _ := parser.Finish()
			return frame, raw.String(), nil
		}
	}
}

func geminiPoolDoneTrailer(reader *boundedSSELineReader) string {
	buf, _ := reader.reader.Peek(reader.reader.Buffered())
	for _, trailer := range []string{"data: [DONE]\n\n", "data: [DONE]\r\n\r\n", "data:[DONE]\n\n", "data:[DONE]\r\n\r\n"} {
		if bytes.HasPrefix(buf, []byte(trailer)) {
			return trailer
		}
	}
	return ""
}

// reason is a bounded local enum, never the upstream error text, tool names,
// arguments, or arbitrary vendor event types.
type geminiPoolTerminal struct {
	reason             string
	finished, failed   bool
	added, done, final int
	responseID, model  string
	createdAt          responsesCreatedAtStamper
	nextSequence       int64
}

func (s *geminiPoolTerminal) tools() int { return max(max(s.added, s.done), s.final) }

func geminiPoolToolItem(item gjson.Result) bool {
	switch item.Get("type").String() {
	case "function_call", "custom_tool_call", "mcp_call", "computer_call", "web_search_call", "file_search_call", "code_interpreter_call", "image_generation_call":
		return true
	}
	return false
}

// Validate complete argument snapshots only; deltas may end mid-string.
// Custom tools have unstructured input, not JSON function arguments.
func invalidGeminiFunctionArgs(args gjson.Result) bool {
	if args.Type != gjson.String {
		return true
	}
	v := strings.TrimSpace(args.String())
	return !strings.HasPrefix(v, "{") || !gjson.Valid(v)
}

func (s *geminiPoolTerminal) observe(data []byte, event string) {
	if seq := gjson.GetBytes(data, "sequence_number"); seq.Type == gjson.Number && seq.Int() >= s.nextSequence {
		s.nextSequence = seq.Int() + 1
	}
	if event == "response.created" || event == "response.in_progress" {
		s.createdAt.Observe(data, event)
		if id := gjson.GetBytes(data, "response.id").String(); id != "" && len(id) <= 256 {
			s.responseID = id
		}
		if model := gjson.GetBytes(data, "response.model").String(); model != "" && len(model) <= 256 {
			s.model = model
		}
	}
	if event == "response.output_item.added" || event == "response.output_item.done" {
		item := gjson.GetBytes(data, "item")
		if geminiPoolToolItem(item) {
			if event == "response.output_item.added" {
				s.added++
			} else {
				s.done++
				if item.Get("type").String() == "function_call" && item.Get("status").String() != "incomplete" && invalidGeminiFunctionArgs(item.Get("arguments")) {
					s.reason = "incomplete_tool_arguments"
					return
				}
			}
		}
	}
	if event == "response.function_call_arguments.done" && invalidGeminiFunctionArgs(gjson.GetBytes(data, "arguments")) {
		s.reason = "incomplete_tool_arguments"
		return
	}
	if isOpenAICompatResponsesTerminalEvent(event) {
		if output, ok := openAIResponsesCompletedOutput(data); ok {
			output.ForEach(func(_, item gjson.Result) bool {
				if geminiPoolToolItem(item) {
					s.final++
					if (event == "response.completed" || event == "response.done") && item.Get("type").String() == "function_call" && invalidGeminiFunctionArgs(item.Get("arguments")) {
						s.reason = "incomplete_tool_arguments"
						return false
					}
				}
				return true
			})
			if s.reason != "" {
				return
			}
		}
	}
	switch event {
	case "response.failed", "response.cancelled", "response.canceled":
		s.reason, s.finished, s.failed = event, true, true
	case "response.incomplete":
		s.reason, s.finished = event, true
	default:
		status := gjson.GetBytes(data, "response.status").String()
		if event == "error" || status == "failed" || status == "cancelled" || status == "canceled" || openAIResponsesCompletedHasError(data) {
			s.reason = "upstream_error"
		} else if event == "response.completed" || event == "response.done" {
			s.reason, s.finished = event, true
		}
	}
}

func (s *geminiPoolTerminal) failureSSE(message string) string {
	// Never forward arbitrary data from an untyped error object into a new event.
	seq := []byte(fmt.Sprintf(`{"sequence_number":%d}`, s.nextSequence))
	return buildOpenAIResponseFailedSSE(s.responseID, s.model, s.createdAt.Value(), seq, message)
}
