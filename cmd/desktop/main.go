// Desktop UI for GoAgent: Wails v3.
// Binds AgentService to the frontend; frontend calls Go methods via /wails/runtime.js.
package main

import (
	"context"
	"embed"
	"log"
	"os"
	"strings"
	"time"

	agent2 "agent/agent"
	"agent/plugins"
	"github.com/joho/godotenv"
	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed frontend/index.html
var indexHTML string
var frontend embed.FS

type ToolInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type ChatResponse struct {
	Response string `json:"response"`
	Error    string `json:"error,omitempty"`
}

type SessionInfo struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

type NewSessionRequest struct {
	Title string `json:"title"`
}

type SwitchSessionRequest struct {
	ID string `json:"id"`
}

type ragSetDirRequest struct {
	Dir string `json:"dir"`
}

type promptRequest struct {
	Prompt string `json:"prompt"`
}

// AgentService is bound to the Wails frontend.
type AgentService struct {
	agent *agent2.Agent
}

func NewAgentService() *AgentService {
	a := agent2.NewAgent()
	if err := a.EnableMemorySupport(""); err != nil {
		log.Printf("记忆功能初始化失败，将以无记忆模式运行: %v", err)
	}
	{
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		if err := a.EnableRAGSupport(ctx, ""); err != nil {
			log.Printf("RAG 初始化失败: %v", err)
		} else {
			log.Println("RAG 已启用")
		}
		cancel()
	}
	if cmd := os.Getenv("MCP_COMMAND"); cmd != "" {
		args := strings.Fields(os.Getenv("MCP_ARGS"))
		if err := a.EnableMCP(cmd, args...); err != nil {
			log.Printf("MCP 接入失败: %v", err)
		} else {
			log.Println("MCP 工具已接入")
		}
	}
	// Register plugins (mirrors cmd/main.go)
	err := a.Register(&plugins.Calculator{})
	if err != nil {
		log.Printf("注册插件失败: plugin: Calculator, %v", err)
	}
	err = a.Register(&plugins.Time{})
	if err != nil {
		log.Printf("注册插件失败: plugin Time, %v", err)
	}
	err = a.Register(&plugins.Weather{})
	if err != nil {
		log.Printf("注册插件失败: plugin Weather, %v", err)
	}
	sandbox := plugins.NewFileSandbox("")
	err = a.Register(&plugins.ListDir{FileSandbox: sandbox})
	if err != nil {
		log.Printf("注册插件失败: plugin ListDir, %v", err)
	}
	err = a.Register(&plugins.ReadFile{FileSandbox: sandbox})
	if err != nil {
		log.Printf("注册插件失败: plugin ReadFile, %v", err)
	}
	err = a.Register(&plugins.WriteFile{FileSandbox: sandbox})
	if err != nil {
		log.Printf("注册插件失败: plugin WriteFile, %v", err)
	}
	err = a.Register(&plugins.EditFile{FileSandbox: sandbox})
	if err != nil {
		log.Printf("注册插件失败: plugin EditFile, %v", err)
	}
	err = a.Register(&plugins.DeleteFile{FileSandbox: sandbox})
	if err != nil {
		log.Printf("注册插件失败: plugin DeleteFile, %v", err)
	}
	err = a.Register(&plugins.Mkdir{FileSandbox: sandbox})
	if err != nil {
		log.Printf("注册插件失败: plugin Mkdir, %v", err)
	}
	err = a.Register(&plugins.HttpClient{})
	if err != nil {
		log.Printf("注册插件失败: plugin HttpClient, %v", err)
	}
	err = a.Register(&plugins.Search{})
	if err != nil {
		log.Printf("注册插件失败: plugin Search, %v", err)
	}
	err = a.Register(plugins.NewRunCommand(""))
	if err != nil {
		log.Printf("注册插件失败: plugin RunCommand, %v", err)
	}
	return &AgentService{agent: a}
}

// Chat 处理一条用户消息，返回模型最终回复。
func (s *AgentService) Chat(message string) ChatResponse {
	message = strings.TrimSpace(message)
	if message == "" {
		return ChatResponse{Error: "消息不能为空"}
	}
	if s.agent.ApiKey == "" || s.agent.BaseUrl == "" || s.agent.Model == "" {
		return ChatResponse{Error: "未配置 BASE_URL / API_KEY / MODEL 环境变量"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	output, err := s.agent.Run(ctx, message)
	if err != nil {
		return ChatResponse{Error: err.Error()}
	}
	return ChatResponse{Response: output}
}

// ListTools 返回已注册工具清单。
func (s *AgentService) ListTools() []ToolInfo {
	defs := s.agent.GetToolDefinitions()
	tools := make([]ToolInfo, 0, len(defs))
	for _, d := range defs {
		tools = append(tools, ToolInfo{
			Name:        d.Function.Name,
			Description: d.Function.Description,
		})
	}
	return tools
}

// ListSessions 返回会话列表和当前会话 ID。
func (s *AgentService) ListSessions() map[string]interface{} {
	result := map[string]interface{}{"sessions": []interface{}{}, "current": s.agent.CurrentSessionID()}
	if !s.agent.EnableMemory || s.agent.MemoryStore == nil {
		return result
	}
	sessions := s.agent.ListSessions()
	list := make([]SessionInfo, 0, len(sessions))
	for _, se := range sessions {
		list = append(list, SessionInfo{
			ID:        se.ID,
			Title:     se.Title,
			CreatedAt: se.CreatedAt.Format("2006-01-02 15:04:05"),
			UpdatedAt: se.UpdatedAt.Format("2006-01-02 15:04:05"),
		})
	}
	result["sessions"] = list
	return result
}

// RAGStatus 返回知识库当前状态。
func (s *AgentService) RAGStatus() map[string]interface{} {
	return s.agent.RAGStatus()
}

// PromptGet 返回当前系统提示词。
func (s *AgentService) PromptGet() map[string]interface{} {
	return map[string]interface{}{"prompt": s.agent.SystemPrompt}
}

// PromptSet 设置系统提示词。
func (s *AgentService) PromptSet(req promptRequest) map[string]interface{} {
	if err := s.agent.SetSystemPrompt(req.Prompt); err != nil {
		return map[string]interface{}{"error": err.Error()}
	}
	return map[string]interface{}{"prompt": s.agent.SystemPrompt}
}

// SetRAGDir 设置知识库目录并重建索引。
func (s *AgentService) SetRAGDir(req ragSetDirRequest) map[string]interface{} {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := s.agent.EnableRAGSupport(ctx, req.Dir); err != nil {
		return map[string]interface{}{"error": err.Error()}
	}
	return s.agent.RAGStatus()
}

// NewSession 创建新会话。
func (s *AgentService) NewSession(req NewSessionRequest) map[string]interface{} {
	if !s.agent.EnableMemory || s.agent.MemoryStore == nil {
		return map[string]interface{}{"error": "记忆功能未启用"}
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = "新会话"
	}
	if err := s.agent.NewSession(title); err != nil {
		return map[string]interface{}{"error": err.Error()}
	}
	return map[string]interface{}{"id": s.agent.CurrentSessionID(), "title": title}
}

// SwitchSession 切换会话。
func (s *AgentService) SwitchSession(req SwitchSessionRequest) map[string]interface{} {
	if !s.agent.EnableMemory || s.agent.MemoryStore == nil {
		return map[string]interface{}{"error": "记忆功能未启用"}
	}
	if err := s.agent.SwitchSession(req.ID); err != nil {
		return map[string]interface{}{"error": err.Error()}
	}
	return map[string]interface{}{"id": s.agent.CurrentSessionID()}
}

// DeleteSession 删除会话。
func (s *AgentService) DeleteSession(req SwitchSessionRequest) map[string]interface{} {
	if !s.agent.EnableMemory || s.agent.MemoryStore == nil {
		return map[string]interface{}{"error": "记忆功能未启用"}
	}
	if err := s.agent.DeleteSession(req.ID); err != nil {
		return map[string]interface{}{"error": err.Error()}
	}
	return map[string]interface{}{"deleted": req.ID}
}

func main() {
	log.SetFlags(log.LstdFlags | log.Lshortfile)

	_ = godotenv.Load()

	app := application.New(application.Options{
		Name:        "GoAgent",
		Description: "Go AI Agent — 桌面端",
		Services: []application.Service{
			application.NewService(&AgentService{}),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:             "GoAgent",
		Width:             900,
		Height:            700,
		DevToolsEnabled:   true,
		URL:               "/",
		HTML:              indexHTML,
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
