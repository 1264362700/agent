package agent

import (
	"agent/tool"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// CatRequest API请求结构。
type CatRequest struct {
	Model      string        `json:"model"`
	Messages   []interface{} `json:"messages,omitempty"`
	Tools      []ModelTool   `json:"tools,omitempty"`
	ToolChoice string        `json:"tool_choice,omitempty"`
	Stream     bool          `json:"stream,omitempty"`
}
type ModelTool struct {
	Type     string              `json:"type"`
	Function tool.ToolDefinition `json:"function"`
}

// CatResponse API响应结构。
type CatResponse struct {
	Choices []struct {
		Message      Message `json:"message"`
		FinishReason string  `json:"finish_reason"`
	} `json:"choices"`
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
	Type      string `json:"type"`
	Text      string `json:"text,omitempty"`
	ImageURL  *struct {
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

// 像大模型发送消息（流式）。
func (a *Agent) sendMessage(ctx context.Context) (*Message, error) {
	requestData := CatRequest{
		Model:      a.Model,
		Messages:   a.buildOpenAIMessages(),
		Tools:      a.GetToolDefinitions(),
		ToolChoice: "auto",
		Stream:     true,
	}
	jsonData, err := json.Marshal(requestData)
	if err != nil {
		return nil, fmt.Errorf("序列化请求失败: %w", err)
	}
	url := a.BaseUrl + "/v1/chat/completions"
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, fmt.Errorf("创建 HTTP 请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.ApiKey)
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	reader := bufio.NewReader(resp.Body)
	var sb strings.Builder
	toolMap := make(map[int]*ToolCall)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		// 🔴 关键退出条件：遇到 [DONE] 代表模型说完了！
		if data == "[DONE]" {
			break
		}
		var chunk StreamChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if len(chunk.Choices) > 0 {
			var delta = chunk.Choices[0].Delta
			word := delta.Content
			if word != "" {
				sb.WriteString(word)
			}
			if len(delta.ToolCalls) > 0 {
				for _, call := range delta.ToolCalls {
					if toolMap[call.Index] == nil {
						toolMap[call.Index] = &ToolCall{
							ID:   call.ID,
							Type: call.Type,
							Function: Function{
								Name:      call.Function.Name,
								Arguments: "",
							},
						}
					}
					toolMap[call.Index].Function.Arguments += call.Function.Arguments
				}
			}
		}
	}
	var finalTools []ToolCall
	for i := 0; i < len(toolMap); i++ {
		if t, ok := toolMap[i]; ok {
			finalTools = append(finalTools, *t)
		}
	}
	return &Message{
		Message:   sb.String(),
		Role:      "assistant",
		ToolCalls: finalTools,
	}, nil
}

// sendMessageStream 像 sendMessage，但把每条内容增量通过 onChunk 回调出去，供上层做逐字打字机显示。
func (a *Agent) sendMessageStream(ctx context.Context, onChunk func(string)) (*Message, error) {
	requestData := CatRequest{
		Model:      a.Model,
		Messages:   a.buildOpenAIMessages(),
		Tools:      a.GetToolDefinitions(),
		ToolChoice: "auto",
		Stream:     true,
	}
	jsonData, err := json.Marshal(requestData)
	if err != nil {
		return nil, fmt.Errorf("序列化请求失败: %w", err)
	}
	url := a.BaseUrl + "/v1/chat/completions"
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, fmt.Errorf("创建 HTTP 请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.ApiKey)
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	reader := bufio.NewReader(resp.Body)
	var sb strings.Builder
	toolMap := make(map[int]*ToolCall)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var chunk StreamChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if len(chunk.Choices) > 0 {
			var delta = chunk.Choices[0].Delta
			word := delta.Content
			if word != "" {
				sb.WriteString(word)
				if onChunk != nil {
					onChunk(word)
				}
			}
			if len(delta.ToolCalls) > 0 {
				for _, call := range delta.ToolCalls {
					if toolMap[call.Index] == nil {
						toolMap[call.Index] = &ToolCall{
							ID:   call.ID,
							Type: call.Type,
							Function: Function{
								Name:      call.Function.Name,
								Arguments: "",
							},
						}
					}
					toolMap[call.Index].Function.Arguments += call.Function.Arguments
				}
			}
		}
	}
	var finalTools []ToolCall
	for i := 0; i < len(toolMap); i++ {
		if t, ok := toolMap[i]; ok {
			finalTools = append(finalTools, *t)
		}
	}
	return &Message{
		Message:   sb.String(),
		Role:      "assistant",
		ToolCalls: finalTools,
	}, nil
}
