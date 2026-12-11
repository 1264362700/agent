package agent

import (
	"agent/tool"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// StreamOptions 请求 SSE 流式返回时附加的选项（OpenAI 兼容）。
type StreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

// CatRequest API 请求结构。
type CatRequest struct {
	Model         string         `json:"model"`
	Messages      []interface{}  `json:"messages,omitempty"`
	Tools         []ModelTool    `json:"tools,omitempty"`
	ToolChoice    string         `json:"tool_choice,omitempty"`
	Stream        bool           `json:"stream,omitempty"`
	StreamOptions *StreamOptions `json:"stream_options,omitempty"`
}

type ModelTool struct {
	Type     string              `json:"type"`
	Function tool.ToolDefinition `json:"function"`
}

// CatResponse 非流式 API 响应结构（用于摘要等场景）。
type CatResponse struct {
	Choices []struct {
		Message      Message `json:"message"`
		FinishReason string  `json:"finish_reason"`
	} `json:"choices"`
	Usage *Usage `json:"usage,omitempty"`
}

type StreamChunk struct {
	Choices []struct {
		Index int `json:"index"`
		Delta struct {
			Content   string           `json:"content,omitempty"`
			Role      string           `json:"role"`
			ToolCalls []StreamToolCall `json:"tool_calls,omitempty"`
		} `json:"delta"`
	} `json:"choices"`
	Usage *Usage `json:"usage,omitempty"`
}

type StreamToolCall struct {
	Index    int    `json:"index"`
	ID       string `json:"id"`
	Type     string `json:"type,omitempty"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// contentPart OpenAI 多模态 content 的一部分（text 或 image_url）。
type contentPart struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	ImageURL *struct {
		URL    string `json:"url"`
		Detail string `json:"detail,omitempty"`
	} `json:"image_url,omitempty"`
}

// toOpenAIContent 将 Message 转成 OpenAI 接受的 content：无附件时返回字符串，有附件时返回数组。
func (m *Message) toOpenAIContent() interface{} {
	if len(m.Attachments) == 0 {
		return m.Message
	}
	parts := []contentPart{{Type: "text", Text: m.Message}}
	for _, att := range m.Attachments {
		if att.Base64 == "" {
			continue
		}
		parts = append(parts, contentPart{
			Type: "image_url",
			ImageURL: &struct {
				URL    string `json:"url"`
				Detail string `json:"detail,omitempty"`
			}{URL: att.Base64, Detail: "auto"},
		})
	}
	return parts
}

// openAIMessage 将 agent Message 转成可序列化给 OpenAI 的消息映射。
func (m *Message) openAIMessage() map[string]interface{} {
	msg := map[string]interface{}{
		"role":    m.Role,
		"content": m.toOpenAIContent(),
	}
	if m.ToolCallID != "" {
		msg["tool_call_id"] = m.ToolCallID
	}
	if len(m.ToolCalls) > 0 {
		msg["tool_calls"] = m.ToolCalls
	}
	return msg
}

// buildOpenAIMessages 把 Agent 的消息列表转成 OpenAI 请求格式。
func (a *Agent) buildOpenAIMessages() []interface{} {
	out := make([]interface{}, 0, len(a.Messages))
	for i := range a.Messages {
		out = append(out, a.Messages[i].openAIMessage())
	}
	return out
}

func (a *Agent) httpClient() *http.Client {
	if a.Client != nil {
		return a.Client
	}
	return &http.Client{Timeout: 120 * time.Second}
}

// sendMessage 向大模型发送请求（非流式回调，内部复用统一流式实现）。
func (a *Agent) sendMessage(ctx context.Context) (*Message, error) {
	return a.sendMessageStream(ctx, nil)
}

// sendMessageStream 向大模型发送流式请求，并将文本增量实时回调给 onChunk。
func (a *Agent) sendMessageStream(ctx context.Context, onChunk func(string)) (*Message, error) {
	start := time.Now()
	var usage Usage
	var reqErr error
	defer func() {
		a.Metrics.RecordLLM(usage, time.Since(start), reqErr)
	}()

	requestData := CatRequest{
		Model:         a.Model,
		Messages:      a.buildOpenAIMessages(),
		Tools:         a.GetToolDefinitions(),
		ToolChoice:    "auto",
		Stream:        true,
		StreamOptions: &StreamOptions{IncludeUsage: true},
	}
	if len(requestData.Tools) == 0 {
		requestData.ToolChoice = ""
	}
	jsonData, err := json.Marshal(requestData)
	if err != nil {
		reqErr = fmt.Errorf("序列化请求失败: %w", err)
		return nil, reqErr
	}

	url := strings.TrimRight(a.BaseUrl, "/") + "/v1/chat/completions"
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(jsonData))
	if err != nil {
		reqErr = fmt.Errorf("创建 HTTP 请求失败: %w", err)
		return nil, reqErr
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.ApiKey)

	resp, err := a.httpClient().Do(req)
	if err != nil {
		reqErr = err
		return nil, reqErr
	}
	defer resp.Body.Close()

	// 严格检查 HTTP 状态码，避免 4xx/5xx 时静默返回空消息
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		msg := strings.TrimSpace(string(errBody))
		if msg == "" {
			msg = resp.Status
		}
		reqErr = fmt.Errorf("LLM API 错误 (HTTP %d): %s", resp.StatusCode, msg)
		return nil, reqErr
	}

	reader := bufio.NewReader(resp.Body)
	var sb strings.Builder
	toolMap := make(map[int]*ToolCall)

	for {
		line, err := reader.ReadString('\n')
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "data:") {
			data := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
			if data == "[DONE]" {
				break
			}
			var chunk StreamChunk
			if jsonErr := json.Unmarshal([]byte(data), &chunk); jsonErr == nil {
				if chunk.Usage != nil {
					usage = *chunk.Usage
				}
				if len(chunk.Choices) > 0 {
					delta := chunk.Choices[0].Delta
					if delta.Content != "" {
						sb.WriteString(delta.Content)
						if onChunk != nil {
							onChunk(delta.Content)
						}
					}
					for _, call := range delta.ToolCalls {
						tc := toolMap[call.Index]
						if tc == nil {
							tc = &ToolCall{
								ID:   call.ID,
								Type: call.Type,
							}
							if tc.Type == "" {
								tc.Type = "function"
							}
							toolMap[call.Index] = tc
						}
						if call.ID != "" {
							tc.ID = call.ID
						}
						if call.Function.Name != "" {
							tc.Function.Name += call.Function.Name
						}
						tc.Function.Arguments += call.Function.Arguments
					}
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			reqErr = fmt.Errorf("读取流式响应失败: %w", err)
			return nil, reqErr
		}
	}

	indices := make([]int, 0, len(toolMap))
	for idx := range toolMap {
		indices = append(indices, idx)
	}
	sort.Ints(indices)

	finalTools := make([]ToolCall, 0, len(indices))
	for _, idx := range indices {
		finalTools = append(finalTools, *toolMap[idx])
	}

	return &Message{
		Message:   sb.String(),
		Role:      "assistant",
		ToolCalls: finalTools,
	}, nil
}
