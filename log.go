package main

// The log is the harness's raw output. For claude that is stream-json, one event per line, so
// it is rendered the way sand's streamAgent renders it on the Mac: assistant text, tool calls
// by the one field that says what they touched, and the result. Anything that is not an event
// passes through, so a pi run or a harness error still shows.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// longLine is the longest line rendered. Longer is a tool result nobody reads in a browser,
// and shown whole it would stall the page.
const longLine = 1 << 20

// LogLine is one rendered line of a run's log.
type LogLine struct {
	Kind string `json:"kind"` // text, tool, result or raw
	Text string `json:"text"`
}

// agentEvent is the part of a stream-json event worth showing.
type agentEvent struct {
	Type    string `json:"type"`
	Result  string `json:"result"`
	Message struct {
		Content []struct {
			Type  string          `json:"type"`
			Text  string          `json:"text"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		} `json:"content"`
	} `json:"message"`
}

// RenderLog turns a log's bytes into the lines worth reading.
func RenderLog(b []byte) []LogLine {
	var lines []LogLine
	for l := range bytes.Lines(b) {
		if len(l) > longLine {
			lines = append(lines, LogLine{"raw", fmt.Sprintf("(a line of %d bytes, too long to show)", len(l))})
			continue
		}
		line := strings.TrimSpace(string(l))
		if line == "" {
			continue
		}
		var ev agentEvent
		if !strings.HasPrefix(line, "{") || json.Unmarshal([]byte(line), &ev) != nil {
			lines = append(lines, LogLine{"raw", line})
			continue
		}
		switch ev.Type {
		case "assistant":
			for _, c := range ev.Message.Content {
				switch c.Type {
				case "text":
					if t := strings.TrimSpace(c.Text); t != "" {
						lines = append(lines, LogLine{"text", t})
					}
				case "tool_use":
					lines = append(lines, LogLine{"tool", strings.TrimSpace(c.Name + " " + toolHint(c.Input))})
				}
			}
		case "result":
			if t := strings.TrimSpace(ev.Result); t != "" {
				lines = append(lines, LogLine{"result", t})
			}
		}
	}
	return lines
}

// toolHint is the one field of a tool call that says which thing it touched.
func toolHint(input json.RawMessage) string {
	var m map[string]any
	if json.Unmarshal(input, &m) != nil {
		return ""
	}
	for _, k := range []string{"file_path", "command", "path", "pattern", "prompt", "description"} {
		if v, ok := m[k].(string); ok && v != "" {
			v, _, _ = strings.Cut(strings.TrimSpace(v), "\n")
			if len(v) > 160 {
				v = v[:160] + "…"
			}
			return v
		}
	}
	return ""
}
