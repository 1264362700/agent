package agent

import (
	"agent/tool"
	"context"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"

	"time"

	"github.com/charmbracelet/log"
)

type Agent struct {
	SystemPrompt   string    `json:"systemPrompt"`
	Model          string    `json:"model"`
	BaseUrl        string    `json:"baseUrl"`
	ApiKey         string    `json:"apiKey"`
	Messages       []Message `json:"messages"`
	Client         *http.Client
	registry       *tool.Registry
	MaxStep        int64        `json:"max_step"`
	MaxHistory     int          `json:"max_history"`
	MemoryStore    *MemoryStore `json:"-"`
	CurrentSession *Session     `json:"-"`
	EnableMemory   bool         `json:"enable_memory"`
	RAGStore       *RAGStore    `json:"-"`
	EnableRAG      bool         `json:"enable_rag"`
	RAGDir         string       `json:"rag_dir"`

	// OnToolConfirm 如果不为空，在执行高风险工具前会被调用（阻塞直到人工决定）。
	// 返回 approved=false 表示本次不执行，工具结果会写“被拒绝”，模型据此调整。
	OnToolConfirm func(call ToolCall) (approved bool, reason string)

	// OnToolEvent 如果不为空，工具开始/结束时会回调，供 UI 展示执行过程。
	// phase: "start" | "done" | "error"
	OnToolEvent func(call ToolCall, phase string, result string)

	// 高风险工具集合（需要人工确认）；nil 表示用默认集合。
	riskyTools map[string]bool

	// runMu 串行化 Run/RunStream，保护 Messages 和会话切换。
	runMu sync.Mutex
}

type Function struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type ToolCall struct {
	ID       string   `json:"id"`
	Type     string   `json:"type"`
	Function Function `json:"function"`
}

func (a *Agent) trimMessage() {
	if len(a.Messages) > a.MaxHistory {
		difference := len(a.Messages) - a.MaxHistory
		startIdxR := difference
		startIdxL := startIdxR - 1
		outIdx := -1
		for startIdxL >= 1 || startIdxR < len(a.Messages) {
			if startIdxL >= 1 {
				if a.Messages[startIdxL].Role == "user" {
					outIdx = startIdxL
					break
				}
				startIdxL--
			}
			if startIdxR < len(a.Messages) {
				if a.Messages[startIdxR].Role == "user" {
					outIdx = startIdxR
					break
				}

				startIdxR++
			}
		}
		if outIdx != -1 {
			a.Messages = append([]Message{a.Messages[0]}, a.Messages[outIdx:]...)
		}
	}
}

// EnableMemorySupport 启用记忆功能
func (a *Agent) EnableMemorySupport(dir string) error {
	if a.EnableMemory {
		return nil // 已启用
	}
	store, err := NewMemoryStore(dir)
	if err != nil {
		return fmt.Errorf("初始化记忆存储失败: %w", err)
	}
	a.MemoryStore = store
	a.EnableMemory = true
	// 创建默认会话
	a.CurrentSession = store.Create("默认会话")
	// 加载会话消息到 Agent
	if len(a.CurrentSession.Messages) > 0 {
		a.Messages = append(a.Messages, a.CurrentSession.Messages...)
	}
	return nil
}

// NewSession 创建新会话（与 Run 互斥）
func (a *Agent) NewSession(title string) error {
	a.runMu.Lock()
	defer a.runMu.Unlock()
	if !a.EnableMemory || a.MemoryStore == nil {
		return fmt.Errorf("记忆功能未启用，请先调用 EnableMemorySupport")
	}
	a.CurrentSession = a.MemoryStore.Create(title)
	a.Messages = []Message{
		{
			Role:    "system",
			Message: a.SystemPrompt,
		},
	}
	return nil
}

// ListSessions 列出所有会话
func (a *Agent) ListSessions() []*Session {
	if !a.EnableMemory || a.MemoryStore == nil {
		return nil
	}
	return a.MemoryStore.List()
}

// SwitchSession 切换会话（与 Run 互斥：不能在模型跑一半时换掉 Messages）
func (a *Agent) SwitchSession(id string) error {
	a.runMu.Lock()
	defer a.runMu.Unlock()
	if !a.EnableMemory || a.MemoryStore == nil {
		return fmt.Errorf("记忆功能未启用")
	}
	s, ok := a.MemoryStore.Get(id)
	if !ok {
		return fmt.Errorf("会话不存在: %s", id)
	}
	a.CurrentSession = s
	a.Messages = []Message{}
	if len(s.Messages) > 0 {
		a.Messages = append(a.Messages, s.Messages...)
	} else {
		a.Messages = append(a.Messages, Message{
			Role:    "system",
			Message: a.SystemPrompt,
		})
	}
	return nil
}

// DeleteSession 删除会话
func (a *Agent) DeleteSession(id string) error {
	if !a.EnableMemory || a.MemoryStore == nil {
		return fmt.Errorf("记忆功能未启用")
	}
	return a.MemoryStore.Delete(id)
}

// CurrentSessionID 返回当前会话 ID（供 UI 使用）
func (a *Agent) CurrentSessionID() string {
	if a.CurrentSession != nil {
		return a.CurrentSession.ID
	}
	return ""
}

// saveMessages 保存当前消息到会话
func (a *Agent) saveMessages() error {
	if !a.EnableMemory || a.MemoryStore == nil || a.CurrentSession == nil {
		return nil
	}
	return a.MemoryStore.ReplaceMessages(a.CurrentSession.ID, a.Messages)
}

// EnableRAGSupport 启用 RAG 知识库：加载目录下 .txt/.md 并建索引。
// dir 为空时默认 ./knowledge。embedding 不可用时自动退化为 TF-IDF。
func (a *Agent) EnableRAGSupport(ctx context.Context, dir string) error {
	if dir == "" {
		if v := os.Getenv("KNOWLEDGE_DIR"); v != "" {
			dir = v
		} else {
			dir = "knowledge"
		}
	}
	embedder := NewOpenAIEmbeddingService(a.BaseUrl, a.ApiKey)
	store := NewRAGStore(embedder)
	if os.Getenv("RAG_FORCE_TFIDF") == "1" {
		store.UseTFIDF = true
	}
	n, err := store.LoadDirectory(ctx, dir)
	if err != nil {
		return fmt.Errorf("加载知识库失败: %w", err)
	}
	a.RAGStore = store
	a.EnableRAG = n > 0
	a.RAGDir = dir
	log.Info("RAG 知识库已启用", "dir", dir, "chunks", n)
	return nil
}

// RAGStatus 返回知识库当前状态（供 UI 查询）。
func (a *Agent) RAGStatus() map[string]interface{} {
	status := map[string]interface{}{
		"enable": a.EnableRAG,
		"dir":    a.RAGDir,
		"chunks": 0,
	}
	if a.RAGStore != nil {
		status["chunks"] = len(a.RAGStore.Chunks)
	}
	return status
}

// SetSystemPrompt 更新系统提示词，并把 Messages[0] 同步为新的 system 消息（与 Run 互斥）。
func (a *Agent) SetSystemPrompt(prompt string) error {
	a.runMu.Lock()
	defer a.runMu.Unlock()
	a.SystemPrompt = prompt
	if len(a.Messages) > 0 && a.Messages[0].Role == "system" {
		a.Messages[0].Message = prompt
	} else {
		a.Messages = append([]Message{{Role: "system", Message: prompt}}, a.Messages...)
	}
	return nil
}

// Run 是统一入口，main.go 直接调用。
// 同一 Agent 上的 Run/RunStream/SwitchSession 串行执行，避免并发请求互相踩 Messages。
func (a *Agent) Run(ctx context.Context, input string) (string, error) {
	a.runMu.Lock()
	defer a.runMu.Unlock()
	// 优先用摘要修剪，失败则退化为简单修剪
	if err := a.TrimWithSummary(ctx); err != nil {
		log.Warn("摘要修剪失败，回退普通修剪", "err", err)
		a.trimMessage()
	}
	// RAG：先检索再注入上下文
	if a.EnableRAG {
		a.RetrieveAndInject(ctx, input)
	}
	return a.runLoop(ctx, input)
}

// RunStream 同 Run，但会把模型逐条回调给 onChunk，供前端打字机显示。
func (a *Agent) RunStream(ctx context.Context, input string, onChunk func(string)) (string, error) {
	a.runMu.Lock()
	defer a.runMu.Unlock()
	// 优先用摘要修剪，失败则退化为简单修剪
	if err := a.TrimWithSummary(ctx); err != nil {
		log.Warn("摘要修剪失败，回退普通修剪", "err", err)
		a.trimMessage()
	}
	// RAG：先检索再注入上下文
	if a.EnableRAG {
		a.RetrieveAndInject(ctx, input)
	}
	return a.runLoopStream(ctx, input, onChunk)
}

// RunWithMemory 带记忆的运行（Run 的别名，保持兼容）
func (a *Agent) RunWithMemory(ctx context.Context, input string) (string, error) {
	return a.Run(ctx, input)
}

func (a *Agent) runLoop(ctx context.Context, input string) (string, error) {
	// 1. 保存用户消息
	a.Messages = append(a.Messages, Message{
		Role:    "user",
		Message: input,
	})
	// 持久化
	a.saveMessages()

	for i := 0; i < int(a.MaxStep); i++ {
		reply, err := a.sendMessage(ctx)
		if err != nil {
			log.Error("大模型请求失败", "step", i+1, "err", err)
			return "", err
		}

		a.Messages = append(a.Messages, *reply)
		a.saveMessages()
		if len(reply.ToolCalls) == 0 {
			return reply.Message, nil
		}
		log.Warn("大模型决定调用工具", "step", i+1, "count", len(reply.ToolCalls))
		toolResults := a.executeTools(ctx, reply.ToolCalls)
		a.Messages = append(a.Messages, toolResults...)
		a.saveMessages()
	}

	return "", fmt.Errorf("超出循环次数上限: %d次", a.MaxStep)
}

func (a *Agent) runLoopStream(ctx context.Context, input string, onChunk func(string)) (string, error) {
	// 1. 保存用户消息
	a.Messages = append(a.Messages, Message{
		Role:    "user",
		Message: input,
	})
	a.saveMessages()

	var full strings.Builder
	for i := 0; i < int(a.MaxStep); i++ {
		reply, err := a.sendMessageStream(ctx, func(chunk string) {
			full.WriteString(chunk)
			if onChunk != nil {
				onChunk(chunk)
			}
		})
		if err != nil {
			log.Error("大模型请求失败", "step", i+1, "err", err)
			return "", err
		}

		a.Messages = append(a.Messages, *reply)
		a.saveMessages()
		if len(reply.ToolCalls) == 0 {
			return full.String(), nil
		}
		log.Warn("大模型决定调用工具", "step", i+1, "count", len(reply.ToolCalls))
		toolResults := a.executeTools(ctx, reply.ToolCalls)
		a.Messages = append(a.Messages, toolResults...)
		a.saveMessages()
	}

	return "", fmt.Errorf("超出循环次数上限: %d次", a.MaxStep)
}

func (a *Agent) Register(t tool.Tool) error {
	err := a.registry.Register(t)
	if err != nil {
		return fmt.Errorf("注册失败, %w", err)
	}
	return nil
}

func (a *Agent) GetToolDefinitions() []ModelTool {
	var definitions []ModelTool
	for _, toolFunc := range a.registry.GetAllTools() {
		definitions = append(definitions, ModelTool{
			Type:     "function",
			Function: toolFunc.Definition(),
		})
	}
	return definitions
}

// NewAgent 构造 Agent，配置从环境变量读取：MODEL/API_KEY/BASE_URL/MAX_STEP/SYSTEM_PROMPT
func NewAgent() *Agent {
	maxStep, err := strconv.ParseInt(os.Getenv("MAX_STEP"), 10, 64)
	if err != nil {
		maxStep = 5
		log.Warn("未配置 MAX_STEP，采用默认值 5")
	}
	systemPrompt := os.Getenv("SYSTEM_PROMPT")
	if systemPrompt == "" {
		systemPrompt = "你是一个专业 友好的AI 助手"
	}
	return &Agent{
		SystemPrompt: systemPrompt,
		Model:        os.Getenv("MODEL"),
		ApiKey:       os.Getenv("API_KEY"),
		BaseUrl:      strings.TrimRight(os.Getenv("BASE_URL"), "/"),
		MaxStep:      maxStep,
		Messages: []Message{
			{
				Role:    "system",
				Message: systemPrompt,
			},
		},
		Client: &http.Client{
			Timeout: 60 * time.Second,
		},
		registry:     tool.NewToolRegistry(),
		MaxHistory:   20,
		EnableMemory: false,
	}
}
