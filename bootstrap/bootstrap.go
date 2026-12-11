package bootstrap

import (
	"context"
	"os"
	"strings"
	"time"

	agent2 "agent/agent"
	"agent/plugins"
	"agent/tool"

	"github.com/charmbracelet/log"
	"github.com/joho/godotenv"
)

// Options 控制 Agent 统一装配的可选开关。
type Options struct {
	WorkDir          string
	EnableMemory     bool
	EnableRAG        bool
	EnableMultiAgent bool
	EnableMCP        bool
	AllowShell       bool
}

// DefaultOptions 返回推荐的生产默认配置（Memory/RAG/MultiAgent/MCP 开启，Shell 解释器关闭）。
func DefaultOptions() Options {
	return Options{
		EnableMemory:     true,
		EnableRAG:        true,
		EnableMultiAgent: true,
		EnableMCP:        true,
		AllowShell:       false,
	}
}

// NewAgent 统一初始化 Agent、记忆、RAG、多智能体、MCP 与全部内置插件，
// 供 CLI、Web、Desktop 三端共享，消除重复装配与能力不一致。
func NewAgent(ctx context.Context, opts Options) (*agent2.Agent, error) {
	_ = godotenv.Load()

	ag := agent2.NewAgent()
	if opts.WorkDir != "" && os.Getenv("SYSTEM_PROMPT") == "" {
		_ = ag.SetSystemPrompt(agent2.BuildDefaultSystemPrompt(opts.WorkDir))
	}

	if opts.EnableMemory {
		if err := ag.EnableMemorySupport(""); err != nil {
			log.Warn("记忆功能初始化失败，将以无记忆模式运行", "err", err)
		}
	}

	if opts.EnableRAG {
		ragCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		if err := ag.EnableRAGSupport(ragCtx, ""); err != nil {
			log.Warn("RAG 初始化失败，将以无知识库模式运行", "err", err)
		}
		cancel()
	}

	if opts.EnableMCP {
		if cmd := os.Getenv("MCP_COMMAND"); cmd != "" {
			args := strings.Fields(os.Getenv("MCP_ARGS"))
			if err := ag.EnableMCP(cmd, args...); err != nil {
				log.Warn("MCP 接入失败，将以无 MCP 工具模式运行", "err", err)
			} else {
				log.Info("MCP 工具已接入")
			}
		}
	}

	sandbox := plugins.NewFileSandbox(opts.WorkDir)
	runCmd := plugins.NewRunCommand(opts.WorkDir)
	runCmd.AllowShell = opts.AllowShell

	standardTools := []tool.Tool{
		&plugins.Calculator{},
		&plugins.Time{},
		&plugins.Weather{},
		&plugins.ListDir{FileSandbox: sandbox},
		&plugins.ReadFile{FileSandbox: sandbox},
		&plugins.WriteFile{FileSandbox: sandbox},
		&plugins.EditFile{FileSandbox: sandbox},
		&plugins.DeleteFile{FileSandbox: sandbox},
		&plugins.Mkdir{FileSandbox: sandbox},
		&plugins.FileInfo{FileSandbox: sandbox},
		&plugins.HttpClient{},
		&plugins.Search{},
		runCmd,
	}
	for _, t := range standardTools {
		if err := ag.Register(t); err != nil {
			log.Warn("注册插件失败", "tool", t.Definition().Name, "err", err)
		}
	}

	if opts.EnableMultiAgent {
		if err := ag.EnableMultiAgent(); err != nil {
			log.Warn("多智能体初始化失败", "err", err)
		}
	}

	return ag, nil
}
