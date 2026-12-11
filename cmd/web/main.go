// Web UI for GoAgent: net/http server + embedded chat frontend.
// POST /api/chat  body: {"message": "..."} -> {"response": "..."}
// GET  /api/tools  -> list of registered tool names
// GET  /           -> index.html
// GET  /app.js     -> frontend JS
package main

import (
	"context"
	"embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	agent2 "agent/agent"
	"agent/plugins"
	"github.com/joho/godotenv"
)

var frontend embed.FS

//go:embed frontend/index.html
var indexHTML string

//go:embed frontend/app.js
var appJS string

type chatRequest struct {
	Message    string          `json:"message"`
	Attachments []agent2.Attachment `json:"attachments,omitempty"`
}

type chatResponse struct {
	Response string `json:"response"`
	Error    string `json:"error,omitempty"`
}

type uploadResponse struct {
	URL      string `json:"url"`      // data URI, e.g. data:image/png;base64,...
	Name     string `json:"name"`
	Mime     string `json:"mime"`
}

type toolInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type sessionInfo struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

type newSessionRequest struct {
	Title string `json:"title"`
}

type switchSessionRequest struct {
	ID string `json:"id"`
}

type ragStatusRequest struct{}

type ragSetDirRequest struct {
	Dir string `json:"dir"`
}

type promptRequest struct {
	Prompt string `json:"prompt"`
}

func main() {
	log.SetFlags(log.LstdFlags | log.Lshortfile)

	_ = godotenv.Load() // 与 main.go 一致，读取同级 .env 的 BASE_URL/API_KEY/MODEL 等

	agent := agent2.NewAgent()
	if err := agent.EnableMemorySupport(""); err != nil {
		log.Printf("记忆功能初始化失败，将以无记忆模式运行: %v", err)
	}

	// RAG (optional)
	{
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		if err := agent.EnableRAGSupport(ctx, ""); err != nil {
			log.Printf("RAG 初始化失败: %v", err)
		} else {
			log.Println("RAG 已启用")
		}
		cancel()
	}

	// MCP (optional, via env)
	if cmd := os.Getenv("MCP_COMMAND"); cmd != "" {
		args := strings.Fields(os.Getenv("MCP_ARGS"))
		if err := agent.EnableMCP(cmd, args...); err != nil {
			log.Printf("MCP 接入失败: %v", err)
		} else {
			log.Println("MCP 工具已接入")
		}
	}

	// Register plugins (mirrors cmd/main.go)
	err := agent.Register(&plugins.Calculator{})
	if err != nil {
		log.Printf("注册插件失败: plugin: Calculator, %v", err)
	}
	err = agent.Register(&plugins.Time{})
	if err != nil {
		log.Printf("注册插件失败: plugin Time, %v", err)
	}
	err = agent.Register(&plugins.Weather{})
	if err != nil {
		log.Printf("注册插件失败: plugin Weather, %v", err)
	}
	sandbox := plugins.NewFileSandbox("")
	err = agent.Register(&plugins.ListDir{FileSandbox: sandbox})
	if err != nil {
		log.Printf("注册插件失败: plugin ListDir, %v", err)
	}
	err = agent.Register(&plugins.ReadFile{FileSandbox: sandbox})
	if err != nil {
		log.Printf("注册插件失败: plugin ReadFile, %v", err)
	}
	err = agent.Register(&plugins.WriteFile{FileSandbox: sandbox})
	if err != nil {
		log.Printf("注册插件失败: plugin WriteFile, %v", err)
	}
	err = agent.Register(&plugins.EditFile{FileSandbox: sandbox})
	if err != nil {
		log.Printf("注册插件失败: plugin EditFile, %v", err)
	}
	err = agent.Register(&plugins.DeleteFile{FileSandbox: sandbox})
	if err != nil {
		log.Printf("注册插件失败: plugin DeleteFile, %v", err)
	}
	err = agent.Register(&plugins.Mkdir{FileSandbox: sandbox})
	if err != nil {
		log.Printf("注册插件失败: plugin Mkdir, %v", err)
	}
	err = agent.Register(&plugins.HttpClient{})
	if err != nil {
		log.Printf("注册插件失败: plugin HttpClient, %v", err)
	}
	err = agent.Register(&plugins.Search{})
	if err != nil {
		log.Printf("注册插件失败: plugin Search, %v", err)
	}
	err = agent.Register(plugins.NewRunCommand(""))
	if err != nil {
		log.Printf("注册插件失败: plugin RunCommand, %v", err)
	}

	if agent.ApiKey == "" || agent.BaseUrl == "" || agent.Model == "" {
		log.Println("警告: 未配置 BASE_URL / API_KEY / MODEL，聊天功能将不可用")
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /", handleIndex)
	mux.HandleFunc("GET /app.js", handleAppJS)
	mux.HandleFunc("POST /api/chat", handleChat(agent))
	mux.HandleFunc("POST /api/chat/stream", handleChatStream(agent))
	mux.HandleFunc("POST /api/upload", handleUpload)
	mux.HandleFunc("GET /api/tools", handleTools(agent))
	mux.HandleFunc("GET /api/sessions", handleListSessions(agent))
	mux.HandleFunc("POST /api/sessions", handleNewSession(agent))
	mux.HandleFunc("POST /api/sessions/switch", handleSwitchSession(agent))
	mux.HandleFunc("DELETE /api/sessions", handleDeleteSession(agent))
	mux.HandleFunc("GET /api/rag/status", handleRAGStatus(agent))
	mux.HandleFunc("POST /api/rag/dir", handleRAGSetDir(agent))
	mux.HandleFunc("GET /api/prompt", handlePromptGet(agent))
	mux.HandleFunc("POST /api/prompt", handlePromptSet(agent))

	addr := ":8080"
	log.Printf("GoAgent Web UI 监听 http://localhost%s", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatal(err)
	}
}

func handleIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, indexHTML)
}

func handleAppJS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	fmt.Fprint(w, appJS)
}

func handleChat(agent *agent2.Agent) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, chatResponse{Error: "读取请求失败: " + err.Error()})
			return
		}
		var req chatRequest
		if err := json.Unmarshal(body, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, chatResponse{Error: "解析请求失败: " + err.Error()})
			return
		}
		req.Message = strings.TrimSpace(req.Message)
		if req.Message == "" {
			writeJSON(w, http.StatusBadRequest, chatResponse{Error: "消息不能为空"})
			return
		}
		// 把附件挂到本轮用户消息上
		for i := range req.Attachments {
			agent.Messages = append(agent.Messages, agent2.Message{
				Role:        "user",
				Message:     "",
				Attachments: []agent2.Attachment{req.Attachments[i]},
			})
		}

		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		output, err := agent.Run(ctx, req.Message)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, chatResponse{Error: err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, chatResponse{Response: output})
	}
}

func handleChatStream(agent *agent2.Agent) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "读取请求失败: "+err.Error(), http.StatusBadRequest)
			return
		}
		var req chatRequest
		if err := json.Unmarshal(body, &req); err != nil {
			http.Error(w, "解析请求失败: "+err.Error(), http.StatusBadRequest)
			return
		}
		req.Message = strings.TrimSpace(req.Message)
		if req.Message == "" {
			http.Error(w, "消息不能为空", http.StatusBadRequest)
			return
		}

		// 把附件挂到本轮用户消息上
		for i := range req.Attachments {
		agent.Messages = append(agent.Messages, agent2.Message{
			Role:        "user",
			Message:     "",
			Attachments: []agent2.Attachment{req.Attachments[i]},
		})
	}

	w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}

		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()

		_, err = agent.RunStream(ctx, req.Message, func(chunk string) {
			fmt.Fprintf(w, "data: %s\n\n", chunk)
			flusher.Flush()
		})
		fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
		if err != nil {
			fmt.Fprintf(w, "data: {\"error\": %q}\n\n", err.Error())
			flusher.Flush()
		}
	}
}

func handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	const maxSize = 20 << 20 // 20MB
	r.Body = http.MaxBytesReader(w, r.Body, maxSize)
	if err := r.ParseMultipartForm(maxSize); err != nil {
		http.Error(w, "上传文件过大或解析失败: "+err.Error(), http.StatusBadRequest)
		return
	}
	files := r.MultipartForm.File["files"]
	if len(files) == 0 {
		http.Error(w, "没有文件", http.StatusBadRequest)
		return
	}
	dir := "uploads"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		http.Error(w, "创建上传目录失败: "+err.Error(), http.StatusInternalServerError)
		return
	}
	var results []uploadResponse
	for _, fh := range files {
		f, err := fh.Open()
		if err != nil {
			http.Error(w, "打开上传文件失败: "+err.Error(), http.StatusInternalServerError)
			return
		}
		data, err := io.ReadAll(f)
		f.Close()
		if err != nil {
			http.Error(w, "读取上传文件失败: "+err.Error(), http.StatusInternalServerError)
			return
		}
		mimeType := mime.TypeByExtension(filepath.Ext(fh.Filename))
		if mimeType == "" {
			mimeType = http.DetectContentType(data)
		}
		b64 := base64.StdEncoding.EncodeToString(data)
		results = append(results, uploadResponse{
			URL:    "data:" + mimeType + ";base64," + b64,
			Name:   fh.Filename,
			Mime:   mimeType,
		})
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"files": results})
}

func handleTools(agent *agent2.Agent) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		defs := agent.GetToolDefinitions()
		tools := make([]toolInfo, 0, len(defs))
		for _, d := range defs {
			tools = append(tools, toolInfo{
				Name:        d.Function.Name,
				Description: d.Function.Description,
			})
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"tools": tools})
	}
}

func handleListSessions(agent *agent2.Agent) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !agent.EnableMemory || agent.MemoryStore == nil {
			writeJSON(w, http.StatusOK, map[string]interface{}{"sessions": []interface{}{}, "current": agent.CurrentSessionID()})
			return
		}
		sessions := agent.ListSessions()
		list := make([]sessionInfo, 0, len(sessions))
		for _, s := range sessions {
			list = append(list, sessionInfo{
				ID:        s.ID,
				Title:     s.Title,
				CreatedAt: s.CreatedAt.Format("2006-01-02 15:04:05"),
				UpdatedAt: s.UpdatedAt.Format("2006-01-02 15:04:05"),
			})
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"sessions": list, "current": agent.CurrentSessionID()})
	}
}

func handleNewSession(agent *agent2.Agent) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !agent.EnableMemory || agent.MemoryStore == nil {
			writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "记忆功能未启用"})
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "读取请求失败: " + err.Error()})
			return
		}
		var req newSessionRequest
		if err := json.Unmarshal(body, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "解析请求失败: " + err.Error()})
			return
		}
		title := strings.TrimSpace(req.Title)
		if title == "" {
			title = "新会话"
		}
		if err := agent.NewSession(title); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]interface{}{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"id": agent.CurrentSessionID(), "title": title})
	}
}

func handleSwitchSession(agent *agent2.Agent) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !agent.EnableMemory || agent.MemoryStore == nil {
			writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "记忆功能未启用"})
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "读取请求失败: " + err.Error()})
			return
		}
		var req switchSessionRequest
		if err := json.Unmarshal(body, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "解析请求失败: " + err.Error()})
			return
		}
		if err := agent.SwitchSession(req.ID); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"id": agent.CurrentSessionID()})
	}
}

func handleDeleteSession(agent *agent2.Agent) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !agent.EnableMemory || agent.MemoryStore == nil {
			writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "记忆功能未启用"})
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "读取请求失败: " + err.Error()})
			return
		}
		var req switchSessionRequest
		if err := json.Unmarshal(body, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "解析请求失败: " + err.Error()})
			return
		}
		if err := agent.DeleteSession(req.ID); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]interface{}{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"deleted": req.ID})
	}
}

func handleRAGStatus(agent *agent2.Agent) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, agent.RAGStatus())
	}
}

func handleRAGSetDir(agent *agent2.Agent) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "读取请求失败: " + err.Error()})
			return
		}
		var req ragSetDirRequest
		if err := json.Unmarshal(body, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "解析请求失败: " + err.Error()})
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		if err := agent.EnableRAGSupport(ctx, req.Dir); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]interface{}{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, agent.RAGStatus())
	}
}

func handlePromptGet(agent *agent2.Agent) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]interface{}{"prompt": agent.SystemPrompt})
	}
}

func handlePromptSet(agent *agent2.Agent) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "读取请求失败: " + err.Error()})
			return
		}
		var req promptRequest
		if err := json.Unmarshal(body, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "解析请求失败: " + err.Error()})
			return
		}
		if err := agent.SetSystemPrompt(req.Prompt); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]interface{}{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"prompt": agent.SystemPrompt})
	}
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
