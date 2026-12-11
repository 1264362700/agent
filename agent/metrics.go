package agent

import (
	"sync"
	"time"
)

// Usage 记录单次或累计的 Token 消耗。
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// ToolStat 记录单个工具的调用统计。
type ToolStat struct {
	Calls           int64   `json:"calls"`
	Success         int64   `json:"success"`
	Failures        int64   `json:"failures"`
	TotalDurationMs int64   `json:"total_duration_ms"`
	AvgDurationMs   float64 `json:"avg_duration_ms"`
}

// MetricsSnapshot 是可安全序列化给前端/CLI 的只读指标快照。
type MetricsSnapshot struct {
	TotalRequests    int64                `json:"total_requests"`
	FailedRequests   int64                `json:"failed_requests"`
	PromptTokens     int64                `json:"prompt_tokens"`
	CompletionTokens int64                `json:"completion_tokens"`
	TotalTokens      int64                `json:"total_tokens"`
	LastLatencyMs    int64                `json:"last_latency_ms"`
	AvgLatencyMs     float64              `json:"avg_latency_ms"`
	Tools            map[string]*ToolStat `json:"tools"`
}

// Metrics 线程安全地收集 Agent 运行时的 LLM 与工具指标。
type Metrics struct {
	mu               sync.RWMutex
	totalRequests    int64
	failedRequests   int64
	promptTokens     int64
	completionTokens int64
	totalTokens      int64
	totalLatencyMs   int64
	lastLatencyMs    int64
	tools            map[string]*ToolStat
}

// NewMetrics 创建指标收集器。
func NewMetrics() *Metrics {
	return &Metrics{
		tools: make(map[string]*ToolStat),
	}
}

// RecordLLM 记录一次 LLM 请求的耗时、Token 消耗与成败。
func (m *Metrics) RecordLLM(usage Usage, latency time.Duration, err error) {
	if m == nil {
		return
	}
	ms := latency.Milliseconds()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.totalRequests++
	m.totalLatencyMs += ms
	m.lastLatencyMs = ms
	if err != nil {
		m.failedRequests++
	}
	m.promptTokens += int64(usage.PromptTokens)
	m.completionTokens += int64(usage.CompletionTokens)
	if usage.TotalTokens > 0 {
		m.totalTokens += int64(usage.TotalTokens)
	} else if usage.PromptTokens+usage.CompletionTokens > 0 {
		m.totalTokens += int64(usage.PromptTokens + usage.CompletionTokens)
	}
}

// RecordTool 记录一次工具调用的耗时与成败。
func (m *Metrics) RecordTool(name string, latency time.Duration, err error) {
	if m == nil || name == "" {
		return
	}
	ms := latency.Milliseconds()
	m.mu.Lock()
	defer m.mu.Unlock()
	st, ok := m.tools[name]
	if !ok {
		st = &ToolStat{}
		m.tools[name] = st
	}
	st.Calls++
	st.TotalDurationMs += ms
	st.AvgDurationMs = float64(st.TotalDurationMs) / float64(st.Calls)
	if err != nil {
		st.Failures++
	} else {
		st.Success++
	}
}

// Snapshot 返回当前指标的深拷贝快照。
func (m *Metrics) Snapshot() MetricsSnapshot {
	if m == nil {
		return MetricsSnapshot{Tools: map[string]*ToolStat{}}
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	var avg float64
	if m.totalRequests > 0 {
		avg = float64(m.totalLatencyMs) / float64(m.totalRequests)
	}
	toolsCopy := make(map[string]*ToolStat, len(m.tools))
	for k, v := range m.tools {
		cp := *v
		toolsCopy[k] = &cp
	}
	return MetricsSnapshot{
		TotalRequests:    m.totalRequests,
		FailedRequests:   m.failedRequests,
		PromptTokens:     m.promptTokens,
		CompletionTokens: m.completionTokens,
		TotalTokens:      m.totalTokens,
		LastLatencyMs:    m.lastLatencyMs,
		AvgLatencyMs:     avg,
		Tools:            toolsCopy,
	}
}
