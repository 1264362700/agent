package agent

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/charmbracelet/log"
)

const (
	// toolTimeout 单个工具调用轮次的最长执行时间。
	toolTimeout = 5 * time.Minute
	// maxToolResultBytes 写入上下文的工具返回值最大字节数，避免单次输出撑爆窗口。
	maxToolResultBytes = 16000
)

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

// executeOne 处理单个 tool_call：查表 → 风险判定 → 人工确认 → 带 ctx 执行 → 指标与事件回调。
func (a *Agent) executeOne(ctx context.Context, _ int, c ToolCall) Message {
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
		a.Metrics.RecordTool(name, 0, err)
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
			denyErr := fmt.Errorf("工具调用被人工拒绝: %s", reason)
			a.Metrics.RecordTool(name, 0, denyErr)
			emit("denied", reason)
			return Message{
				Role:       "tool",
				ToolCallID: c.ID,
				Message:    "工具调用被人工拒绝：" + reason,
			}
		}
	}

	// 3. 带 ctx 执行，确保超时或取消能真正向下传播
	start := time.Now()
	emit("start", "")
	result, execErr := t.Execute(ctx, args)
	elapsed := time.Since(start)
	a.Metrics.RecordTool(name, elapsed, execErr)

	if execErr != nil {
		log.Error("插件执行失败", "plugin", name, "err", execErr)
		emit("error", execErr.Error())
		return Message{
			Role:       "tool",
			ToolCallID: c.ID,
			Message:    fmt.Sprintf("插件执行失败, plugin: %s, reason: %s", name, execErr),
		}
	}

	log.Debug("插件执行成功", "plugin", name, "elapsed", elapsed)
	emit("done", truncLong(result, 2000))
	return Message{
		Role:       "tool",
		ToolCallID: c.ID,
		Message:    truncLong(result, maxToolResultBytes),
	}
}

// truncLong 按 UTF-8 边界安全截断过长的文本。
func truncLong(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && s[cut]&0xC0 == 0x80 {
		cut--
	}
	return s[:cut] + fmt.Sprintf("\n…(已截断，原输出共 %d 字节)", len(s))
}
