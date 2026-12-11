// Package 级说明：本文件实现多智能体协同（Multi-Agent）。
// 设计：主从派发模式（Orchestrator-Workers）。
//  1. 主 Agent（编排者）负责理解任务、拆解、汇总；
//  2. 每个 SubAgent 以"工具"形式注册进主 Agent（SubAgentTool），
//     主模型通过 Function Calling 决定派发给谁、派发什么子任务；
//  3. 主 Agent 的 ReAct 循环天然支持多工具并发（sync.WaitGroup），
//     因此多个 SubAgent 会被并行执行；
//  4. 防递归：子 Agent 只继承普通插件，绝不继承 SubAgentTool。
package agent

import (
	"agent/tool"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/log"
)

const (
	subAgentTaskTimeout = 180 * time.Second // 单个子任务超时
	subAgentMaxStep     = 5                 // 子 Agent 最大推理步数
)

// SubAgentTool 把一个子 Agent 包装成工具。
// Execute 时用父 Agent 的配置（模型/密钥/插件）起一个独立子 Agent 跑完整 ReAct 循环。
type SubAgentTool struct {
	Name         string // 工具名，如 "researcher"
	RoleDesc     string // 工具描述，告诉主模型什么时候派发
	SystemPrompt string // 子 Agent 的 system 人设
	parent       *Agent // 父 Agent，用于继承配置与插件
}

// 确保实现 tool.Tool 接口
var _ tool.Tool = (*SubAgentTool)(nil)

func (s *SubAgentTool) Definition() tool.ToolDefinition {
	return tool.ToolDefinition{
		Name:        s.Name,
		Description: s.RoleDesc,
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"task": map[string]any{
					"type":        "string",
					"description": "派发给该专家的完整子任务描述，要自包含（对方看不到主对话），说清目标、约束和期望输出格式",
				},
			},
			"required": []string{"task"},
		},
	}
}

func (s *SubAgentTool) Execute(argument string) (string, error) {
	var args struct {
		Task string `json:"task"`
	}
	if err := json.Unmarshal([]byte(argument), &args); err != nil {
		return "", fmt.Errorf("参数解析失败: %w", err)
	}
	if strings.TrimSpace(args.Task) == "" {
		return "", fmt.Errorf("task 不能为空")
	}

	child, err := s.parent.newChildAgent()
	if err != nil {
		return "", fmt.Errorf("创建子 Agent 失败: %w", err)
	}

	log.Info("多智能体派发", "agent", s.Name, "task", truncate(args.Task, 80))

	ctx, cancel := context.WithTimeout(context.Background(), subAgentTaskTimeout)
	defer cancel()

	answer, err := child.Run(ctx, args.Task)
	if err != nil {
		log.Error("子 Agent 执行失败", "agent", s.Name, "err", err)
		// 错误回传给主模型，触发自我修正（阶段三的错误自愈机制）
		return "", fmt.Errorf("子智能体 %s 执行失败: %w", s.Name, err)
	}
	log.Info("子 Agent 完成", "agent", s.Name, "answer_len", len(answer))
	return fmt.Sprintf("【%s 的回答】\n%s", s.Name, answer), nil
}

// newChildAgent 从父 Agent 派生一个子 Agent：
// 继承模型配置与普通插件，不继承 SubAgentTool（防递归）、不继承记忆与 RAG（子会话即用即弃）。
func (a *Agent) newChildAgent() (*Agent, error) {
	child := &Agent{
		Model:      a.Model,
		BaseUrl:    a.BaseUrl,
		ApiKey:     a.ApiKey,
		MaxStep:    subAgentMaxStep,
		MaxHistory: a.MaxHistory,
		Messages:   []Message{}, // system 由调用方设置
		Client:     a.Client,
		registry:   tool.NewToolRegistry(),
	}
	// 只复制普通插件
	for _, t := range a.registry.GetAllTools() {
		if _, isSub := t.(*SubAgentTool); isSub {
			continue
		}
		if err := child.registry.Register(t); err != nil {
			return nil, err
		}
	}
	return child, nil
}

// 默认专家团：研究员 + 程序员 + 审稿人
var defaultTeamRoles = []SubAgentTool{
	{
		Name:     "researcher",
		RoleDesc: "信息调研专家。需要查资料、对比方案、收集事实依据时派发给它。它可以调用天气查询、网页抓取、文件读取、目录浏览等工具。",
		SystemPrompt: "你是一名严谨的信息调研专家。你的任务是收集和整理信息，给出有依据的结论。" +
			"积极使用可用的工具查询资料；区分事实与推测；最后输出结构化的调研结论。",
	},
	{
		Name:     "coder",
		RoleDesc: "编程执行专家。需要写代码、执行命令、跑测试、验证技术方案时派发给它。它可以执行白名单命令（git/go 等）、读写工作区文件。",
		SystemPrompt: "你是一名务实的编程专家。给出可运行的代码和验证结果，而不是空谈。" +
			"需要时用 run_command 执行命令验证、用 read_file/list_dir 查看文件。输出包含关键代码与验证结论。",
	},
	{
		Name:     "reviewer",
		RoleDesc: "质量审稿专家。需要对方案、代码、结论做审查挑错、评估风险时派发给它。它在收到材料后给出审查意见与改进建议。",
		SystemPrompt: "你是一名挑剔但建设性的审稿专家。逐条指出问题：正确性、边界情况、安全性、可维护性。" +
			"每个问题给出严重程度（高/中/低）和具体修改建议；没有问题也要说明验证过哪些方面。",
	},
}

// EnableMultiAgent 启用多智能体模式：把默认专家团注册进主 Agent。
// 注册后主模型即可通过 Function Calling 派发子任务，多个派发会并行执行。
func (a *Agent) EnableMultiAgent() error {
	if a.registry == nil {
		return fmt.Errorf("Agent 未初始化")
	}
	for i := range defaultTeamRoles {
		role := defaultTeamRoles[i]
		role.parent = a
		if err := a.Register(&role); err != nil {
			// 重复启用时幂等处理
			if strings.Contains(err.Error(), "已注册") || strings.Contains(err.Error(), "exists") {
				continue
			}
			return fmt.Errorf("注册专家 %s 失败: %w", role.Name, err)
		}
	}
	log.Info("多智能体模式已启用", "agents", "researcher/coder/reviewer")
	return nil
}
