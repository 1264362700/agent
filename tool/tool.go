package tool

import "context"

// ToolDefinition 工具元数据定义
type ToolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// Tool 工具接口
type Tool interface {
	Definition() ToolDefinition
	Execute(ctx context.Context, argument string) (string, error)
}
