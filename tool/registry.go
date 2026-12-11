package tool

import "fmt"

// Registry 工具注册中心
type Registry struct {
    tools map[string]Tool
}

func (t *Registry) Register(tool Tool) error {
    name := tool.Definition().Name
    existing, _ := t.GetTool(name)
    if existing != nil {
        return fmt.Errorf("重复注册")
    }
    t.tools[name] = tool
    return nil
}

func (t *Registry) GetTool(name string) (Tool, error) {
    tool := t.tools[name]
    if tool == nil {
        return nil, fmt.Errorf("未注册的插件: %s", name)
    }
    return tool, nil
}

func (t *Registry) GetAllTools() map[string]Tool {
    return t.tools
}

func NewToolRegistry() *Registry {
    return &Registry{
        tools: make(map[string]Tool),
    }
}
