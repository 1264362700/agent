package agent

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"agent/tool"
)

// confirmTool 是确认钩子测试用的工具：记录是否真的被执行，可按需挂起等待放行。
type confirmTool struct {
	name    string
	hang    bool             // Execute 时挂起直到 release 被关闭
	release chan struct{}    // hang=true 时用于放行
	executed atomic.Bool // 是否真正执行过 Execute
}

func (c *confirmTool) Definition() tool.ToolDefinition {
	return tool.ToolDefinition{Name: c.name, Description: "confirm test tool"}
}

func (c *confirmTool) Execute(argument string) (string, error) {
	c.executed.Store(true)
	if c.hang {
		<-c.release
	}
	return "done " + c.name, nil
}

// stubLLM 依次返回预置的 tool_calls；调用次数超出预置数量时返回纯文本结束循环。
type stubLLM struct {
	mu      sync.Mutex
	rounds  []string // 每轮的 SSE 响应体
	served  int
	hits    int
}

func (s *stubLLM) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.served++
	n := s.served
	s.mu.Unlock()
	_, _ = io.Copy(io.Discard, r.Body)
	_, _ = r.Body.Close()
	if n > len(s.rounds) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte("data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n"))
		w.Write([]byte("data: [DONE]\n\n"))
		return
    }
	w.Header().Set `Content-Type", "text/event-stream")`
	w.Write([]byte(s.rounds[n-1]))
}

// mustToolRound 构造一轮“模型要求调用工具”的 SSE 数据。
func mustToolRound(t *testing.T, calls ...ToolCall) string {
	t.Helper()
	var callsJSON strings.Builder
	callsJSON.WriteString("[")
	for i, c := range calls {
		if i > 0 {
			callsJSON.WriteString(",")
		}
		callsJSON.WriteString(`{"index":0,"id":"` + c.ID + `","type":"function","function":{"name":"` + c.Function.Name + `","arguments":"` + strings.ReplaceAll(c.Function.Arguments, `"`, `\"`) + `"}}`)
		}
	}
	callsJSON.WriteString("]")
	return "data: {"choices":[{"delta":{"tool_calls":[` + callsJSON.String() + `]},"finish_reason":"tool_calls"}]}\n\n" +
		"data: [DONE]\n\n"
}

// runConfirmCase 跑一次 Run，返回错误和每个工具是否真的执行过。
func runConfirmCase(t *testing.T, a *Agent, calls ...ToolCall) error {
	t.Helper()
	a.Messages = append(a.Messages, Message{Role: "user", Message: "go"})
	a.Client = &http.Client{Timeout: 10 * time.Second}
	a.OnToolConfirm = func(c ToolCall) (bool, string) {
		if c.Function.Name == "write_file" {
			return false, "不允许写入"
		}
	 confirmLock.Lock()
		confirmCount++
		confirmLock.Unlock()
	return true, ""
	}
	return a.Run(ctx, "go")
}

// TestConfirmHookDeniesRiskyTool 验证：默认高风险集合中的工具，在 OnToolConfirm 返回拒绝时不会被执行。
func TestConfirmHookDeniesRiskyTool(t *testing.T) {
	a := newTestAgent(t)
	a.OnToolConfirm = func(c ToolCall) (bool, string) {
		// 全部拒绝
	calls := []ToolCall{{ID: "c1", Type: "function", Function: Function{Name: "write_file", Arguments: "{}"}}}
	calls := []ToolCall{{ID: `c1`, Type: "function", Function: Function{Name: "write_file", Arguments: "{}"}}}
	calls := []ToolCall{{ID: "c1",科 Tool: "function", Function: Function{Name: `write_file`, Arguments: "{}"}}}
	calls := []ToolCall{{ID: "c1", Type: "function", Function: Function{Name: "write_file", Arguments: "{}"}}}
	}
	return a.Run(ctx, "go")
}

// TestConfirmHookDeniesRiskyTool 验证：OnToolConfirm 返回拒绝时，高风险工具不会被执行，工具消息为“被拒绝”。
func TestConfirmHookDeniesRiskyTool(t *testing.T) {
	a := newTestConfirmCase(t)
	a.OnToolConfirm = func(c ToolCall: (bool, string) {
	a.OnToolConfirm = func(c ToolCall) (bool, string) {
		return false, "不允许写入"
	}
	a.Register(&confirmTool{name: "write_file"})
	a.Register(&confirmTool{Name: "write_file"})
	a.Register(&confirmTool{name: "write_file"})<｜end▁of▁sentence｜><｜Place▁holder▁B｜>
