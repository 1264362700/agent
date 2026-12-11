package main

import (
	agent2 "agent/agent"
	"agent/plugins"
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/log"
	"github.com/chzyer/readline"
	"github.com/joho/godotenv"
)

func main() {
	log.SetLevel(log.DebugLevel)
	log.SetTimeFormat(time.Kitchen)
	err := godotenv.Load()
	if err != nil {
		log.Fatal("Error loading .env file")
	}
	agent := agent2.NewAgent()
	if err := agent.EnableMemorySupport(""); err != nil {
		log.Warn("记忆功能初始化失败，将以无记忆模式运行", "err", err)
	} else {
		log.Info("记忆功能已启用，会话自动持久化")
	}
	// 阶段五：启用轻量级 RAG（本地文档检索），目录不存在则跳过不阻断启动
	{
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		if err := agent.EnableRAGSupport(ctx, ""); err != nil {
			log.Warn("RAG 初始化失败，将以无知识库模式运行", "err", err)
		} else {
			log.Info("RAG 已启用")
		}
		cancel()
	}
	// 阶段六：启用多智能体模式（researcher / coder / reviewer）
	if err := agent.EnableMultiAgent(); err != nil {
		log.Warn("多智能体初始化失败", "err", err)
	}
	// 阶段七：接入 MCP（如配置 MCP_COMMAND 环境变量）
	if cmd := os.Getenv("MCP_COMMAND"); cmd != "" {
		args := strings.Fields(os.Getenv("MCP_ARGS"))
		if err := agent.EnableMCP(cmd, args...); err != nil {
			log.Warn("MCP 接入失败，将以无 MCP 工具模式运行", "err", err)
		} else {
			log.Info("MCP 工具已接入")
		}
	}
	err = agent.Register(&plugins.Calculator{})
	if err != nil {
		log.Error("Error register: plugin: Calculator")
	}
	err = agent.Register(&plugins.Time{})
	if err != nil {
		log.Error("Error register: plugin Time")
	}
	err = agent.Register(&plugins.Weather{})
	if err != nil {
		log.Error("Error register: plugin Weather")
	}
	sandbox := plugins.NewFileSandbox("")
	err = agent.Register(&plugins.ListDir{FileSandbox: sandbox})
	if err != nil {
		log.Error("Error register: plugin ListDir")
	}
	err = agent.Register(&plugins.ReadFile{FileSandbox: sandbox})
	if err != nil {
		log.Error("Error register: plugin ReadFile")
	}
	err = agent.Register(&plugins.HttpClient{})
	if err != nil {
		log.Error("Error register: plugin HttpClient")
	}
	err = agent.Register(plugins.NewRunCommand(""))
	if err != nil {
		log.Error("Error register: plugin RunCommand")
	}
	if agent.ApiKey == "" || agent.BaseUrl == "" || agent.Model == "" {
		fmt.Println("请先配置以下环境变量：")
		fmt.Println("BASE_URL")
		fmt.Println("API_KEY")
		fmt.Println("MODEL")
		return
	}
	fmt.Println("================================")
	fmt.Println("       GoAgent v0.2")
	fmt.Println("       Function Calling")
	fmt.Println("================================")
	fmt.Println("输入 exit 退出，输入 /help 查看命令")
	rl, err := readline.NewEx(&readline.Config{
		Prompt:            "\033[32myou:\033[31m",
		HistoryFile:       "/tmp/agent_history.tmp",
		InterruptPrompt:   "^C",
		EOFPrompt:         "exit",
		HistorySearchFold: true,
	})
	if err != nil {
		log.Fatal(err)
	}
	defer rl.Close()

	for {
		line, err := rl.Readline()
		if err != nil {
			break
		}
		input := strings.TrimSpace(line)
		if input == "" {
			continue
		}
		if input == "exit" {
			fmt.Println("GoAgent 已退出")
			break
		}
		if strings.HasPrefix(input, "/") {
			if err := handleCommand(agent, input); err != nil {
				log.Error("命令执行失败", "err", err)
			}
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		output, err := agent.Run(ctx, input)
		cancel()
		if err != nil {
			log.Error("Agent 错误：" + err.Error())
			continue
		}
		fmt.Printf("\nAgent: %s\n\n", output)
	}
}

func handleCommand(agent *agent2.Agent, input string) error {
	parts := strings.Fields(input)
	if len(parts) == 0 {
		return nil
	}
	cmd := parts[0]
	args := parts[1:]

	switch cmd {
	case "/new":
		title := "新会话"
		if len(args) > 0 {
			title = strings.Join(args, " ")
		}
		if err := agent.NewSession(title); err != nil {
			return err
		}
		fmt.Printf("已创建新会话：%s\n", title)
		return nil

	case "/list":
		sessions := agent.ListSessions()
		if len(sessions) == 0 {
			fmt.Println("暂无会话")
			return nil
		}
		fmt.Println("=== 会话列表 ===")
		for _, s := range sessions {
			current := ""
			if agent.CurrentSession != nil && s.ID == agent.CurrentSession.ID {
				current = " (当前)"
			}
			fmt.Printf("%s%s - %s (%d 条消息)\n", s.ID, current, s.Title, len(s.Messages))
		}
		return nil

	case "/load":
		if len(args) == 0 {
			return fmt.Errorf("用法: /load <session_id>")
		}
		if err := agent.SwitchSession(args[0]); err != nil {
			return err
		}
		fmt.Printf("已切换到会话：%s\n", args[0])
		return nil

	case "/delete":
		if len(args) == 0 {
			return fmt.Errorf("用法: /delete <session_id>")
		}
		if err := agent.DeleteSession(args[0]); err != nil {
			return err
		}
		fmt.Printf("已删除会话：%s\n", args[0])
		return nil

	case "/help":
		fmt.Println("内置命令：")
		fmt.Println("  /new [标题]     - 创建新会话")
		fmt.Println("  /list           - 列出所有会话")
		fmt.Println("  /load <id>      - 切换到指定会话")
		fmt.Println("  /delete <id>    - 删除指定会话")
		fmt.Println("  /help           - 显示帮助")
		fmt.Println("  exit            - 退出程序")
		return nil

	default:
		return fmt.Errorf("未知命令: %s，输入 /help 查看帮助", cmd)
	}
}
