package agent

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/charmbracelet/log"
)

// toolTimeout 单个工具调用的最长执行时间；RunCommand 自带更短的超时保护。
const toolTimeout = 5 * time.Minute

// defaultRiskyTools 默认需要人工确认的工具。
var defaultRiskyTools = map[string]bool{
	"run_command": true,
	"write_file":  true,
	"edit_file":   true,
	"delete_file": true,
	"mkdir":       true,
}

// risky 返回工具是否被标记为高风险（需要人工确认）。
func (a *Agent) risky(name string) bool {
	if a.riskyTools == nil {
		return defaultRiskyTools[name]
	}
	return a.riskyTools[name]
}

// SetRiskyTools 设置需要人工确认的工具集合（nil 恢复默认）。
func (a *Agent) SetRiskyTools(names []string) {
	if names == nil {
		a.riskyTools = nil
		return
	}
	a.riskyTools = make(map[string]bool, len(names))
	for _, n := range names {
		a.riskyTools[n] = true
	}
}

// executeTools 并发执行一轮 tool_calls，返回与调用顺序一致的 tool 结果消息。
func (a *Agent) executeTools(ctx context.Context, calls []ToolCall) []Message {
	results := make([]Message, len(calls))
	if len(calls) == 0 {
		return results
	}
	// 单轮整体超时：避免某个工具卡死拖住整轮。
	ctx, cancel := context.WithTimeout(ctx, toolTimeout)
	defer cancel()
	var wg sync.WaitGroup
	for idx, call := range calls {
		wg.Add(1)
		go func(idx int, c ToolCall) {
			defer wg.Done()
			results[idx] = a.executeOne(ctx, idx, c)
		}(idx, call)
	}
	wg.Wait()
	return results
}

// executeOne 处理单个 tool_call：查表 → 风险判定 → 人工确认 → 超时执行 → 事件回调。
func (a *Agent) executeOne(ctx context.Context, idx int, c ToolCall) Message {
	name := c.Function.Name
	args := c.Function.Arguments

	emit := func(phase, detail string) {
		if a.OnToolEvent != nil {
			a.OnToolEvent(c, phase, detail)
		}
	}

	// 1. 查表
	t, err := a.registry.GetTool(name)
	if err != nil {
		log.Error("获取插件失败", "plugin", name, "err", err)
		emit("error", err.Error())
		return Message{
			Role:       "tool",
			ToolCallID: c.ID,
			Message:    fmt.Sprintf("未找到插件, plugin: %s, reason: %s", name, err),
		}
	}

	// 2. 高风险工具需要人工确认（阻塞直到决定）
	if a.OnToolConfirm != nil && a.risky(name) {
		emit("confirm", "")
		approved, reason := a.OnToolConfirm(c)
		if !approved {
			log.Warn("工具调用被拒绝", "plugin", name, "reason", reason)
			emit("denied", reason)
			return Message{
				Role:       "tool",
				ToolCallID: c.ID,
				Message:    "工具调用被人工拒绝：" + reason,
			}
		}
	}

	// 3. 执行（带超时；工具本身不感知 ctx，超时后 goroutine 被丢弃）
	start := time.Now()
	emit("start", "")
	type outcome struct {
		result string
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		result, err := t.Execute(args)
		done <- outcome{result, err}
	}()

	var out outcome
	select {
	case <-ctx.Done():
		emit("error", ctx.Err().Error())
		return Message{
			Role:       "tool",
			ToolCallID: c.ID,
			Message:    fmt.Sprintf("插件执行被取消, plugin: %s, reason: %s", name, ctx.Err()),
		}
	case out = <-done:
	}

	if out.err != nil {
		log.Error("插件计算失败", "plugin", name, "err", out.err)
		emit("error", out.err.Error())
		return Message{
			Role:       "tool",
			ToolCallID: c.ID,
			Message:    fmt.Sprintf("插件计算失败, plugin: %s, reason: %s", name, out.err),
		}
	}

	log.Debug("插件执行成功", "plugin", name, "elapsed", time.Since(start))
	emit("done", out.result)
	return Message{
		Role:       "tool",
		ToolCallID: c.ID,
		Message:    out.result,
	}
}

// truncLong 截断过长的工具结果，仅用于日志和事件。
func truncLong(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + fmt.Sprintf("…(共 %d 字节)", len(s))
}
