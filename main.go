package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	agent2 "agent/agent"
	"agent/bootstrap"

	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/log"
	"github.com/chzyer/readline"
)

func main() {
	log.SetLevel(log.WarnLevel)
	log.SetTimeFormat(time.Kitchen)

	ag, err := bootstrap.NewAgent(context.Background(), bootstrap.DefaultOptions())
	if err != nil {
		log.Fatal("初始化 Agent 失败", "err", err)
	}
	if ag.ApiKey == "" || ag.BaseUrl == "" || ag.Model == "" {
		fmt.Println("请先在 .env 中配置以下环境变量：BASE_URL / API_KEY / MODEL")
		return
	}

	histPath := filepath.Join(os.TempDir(), "goagent_history.tmp")
	rl, err := readline.NewEx(&readline.Config{
		Prompt:            "\033[36myou>\033[0m ",
		HistoryFile:       histPath,
		InterruptPrompt:   "^C",
		EOFPrompt:         "exit",
		HistorySearchFold: true,
	})
	if err != nil {
		log.Fatal(err)
	}
	defer rl.Close()

	var printMu sync.Mutex
	ag.OnToolEvent = func(call agent2.ToolCall, phase string, detail string) {
		printMu.Lock()
		defer printMu.Unlock()
		switch phase {
		case "start":
			fmt.Printf("\n\033[33m[工具] 执行 %s...\033[0m\n", call.Function.Name)
		case "done":
			fmt.Printf("\033[32m[工具] %s 完成\033[0m\n", call.Function.Name)
		case "denied":
			fmt.Printf("\033[31m[工具] %s 已拒绝: %s\033[0m\n", call.Function.Name, detail)
		case "error":
			fmt.Printf("\033[31m[工具] %s 失败: %s\033[0m\n", call.Function.Name, detail)
		}
	}

	stdinReader := bufio.NewReader(os.Stdin)
	ag.OnToolConfirm = func(call agent2.ToolCall) (bool, string) {
		printMu.Lock()
		defer printMu.Unlock()
		fmt.Printf("\n\033[33m[审批] 模型请求执行高风险工具 %s\n参数: %s\n允许执行? [y/N]: \033[0m",
			call.Function.Name, call.Function.Arguments)
		ans, _ := stdinReader.ReadString('\n')
		ans = strings.TrimSpace(strings.ToLower(ans))
		if ans == "y" || ans == "yes" {
			return true, ""
		}
		return false, "用户在终端拒绝执行"
	}

	fmt.Println("==========================================")
	fmt.Printf("  GoAgent CLI · 模型: %s\n", ag.Model)
	fmt.Println("  输入 /help 查看命令，输入 exit 退出")
	fmt.Println("==========================================")

	for {
		line, err := rl.Readline()
		if err != nil {
			break
		}
		input := strings.TrimSpace(line)
		if input == "" {
			continue
		}
		if input == "exit" || input == "quit" {
			fmt.Println("GoAgent 已退出")
			break
		}
		if strings.HasPrefix(input, "/") {
			if err := handleCommand(ag, input); err != nil {
				fmt.Printf("\033[31m命令错误: %v\033[0m\n", err)
			}
			continue
		}

		ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
		fmt.Print("\n\033[35mAgent>\033[0m ")
		firstChunk := true
		output, err := ag.RunStream(ctx, input, func(chunk string) {
			printMu.Lock()
			defer printMu.Unlock()
			if firstChunk {
				firstChunk = false
			}
			fmt.Print(chunk)
		})
		cancel()
		fmt.Println()

		if err != nil {
			fmt.Printf("\033[31mAgent 错误: %v\033[0m\n\n", err)
			continue
		}
		if firstChunk && output != "" {
			if rendered, rErr := glamour.Render(output, "dark"); rErr == nil {
				fmt.Print(rendered)
			} else {
				fmt.Println(output)
			}
		}
		fmt.Println()
	}
}

func handleCommand(ag *agent2.Agent, input string) error {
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
		if err := ag.NewSession(title); err != nil {
			return err
		}
		fmt.Printf("已创建新会话：%s\n", title)
		return nil

	case "/clear":
		if err := ag.NewSession("新会话"); err != nil {
			return err
		}
		fmt.Println("已清空当前上下文并开启新会话")
		return nil

	case "/list":
		sessions := ag.ListSessions()
		if len(sessions) == 0 {
			fmt.Println("暂无会话")
			return nil
		}
		fmt.Println("=== 会话列表 ===")
		for _, s := range sessions {
			current := ""
			if ag.CurrentSession != nil && s.ID == ag.CurrentSession.ID {
				current = " (当前)"
			}
			fmt.Printf("%s%s - %s (%d 条消息)\n", s.ID, current, s.Title, len(s.Messages))
		}
		return nil

	case "/load":
		if len(args) == 0 {
			return fmt.Errorf("用法: /load <session_id>")
		}
		if err := ag.SwitchSession(args[0]); err != nil {
			return err
		}
		fmt.Printf("已切换到会话：%s\n", args[0])
		return nil

	case "/delete":
		if len(args) == 0 {
			return fmt.Errorf("用法: /delete <session_id>")
		}
		if err := ag.DeleteSession(args[0]); err != nil {
			return err
		}
		fmt.Printf("已删除会话：%s\n", args[0])
		return nil

	case "/tools":
		defs := ag.GetToolDefinitions()
		fmt.Printf("=== 已注册工具 (%d) ===\n", len(defs))
		for _, d := range defs {
			fmt.Printf("- %s: %s\n", d.Function.Name, d.Function.Description)
		}
		return nil

	case "/stats":
		m := ag.GetMetrics()
		fmt.Println("=== 运行指标 ===")
		fmt.Printf("LLM 请求: %d (失败 %d) | 平均延迟: %.1f ms\n", m.TotalRequests, m.FailedRequests, m.AvgLatencyMs)
		fmt.Printf("Token 消耗: prompt=%d completion=%d total=%d\n", m.PromptTokens, m.CompletionTokens, m.TotalTokens)
		for name, st := range m.Tools {
			rate := 100.0
			if st.Calls > 0 {
				rate = float64(st.Success) * 100.0 / float64(st.Calls)
			}
			fmt.Printf("  - %-18s 调用=%d 成功率=%.0f%% 平均耗时=%.1fms\n", name, st.Calls, rate, st.AvgDurationMs)
		}
		return nil

	case "/rag":
		if len(args) > 0 {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			if err := ag.EnableRAGSupport(ctx, strings.Join(args, " ")); err != nil {
				return err
			}
		}
		st := ag.RAGStatus()
		fmt.Printf("RAG 状态: enable=%v dir=%v chunks=%v\n", st["enable"], st["dir"], st["chunks"])
		return nil

	case "/help":
		fmt.Println("内置命令：")
		fmt.Println("  /new [标题]     - 创建新会话")
		fmt.Println("  /clear          - 清空当前上下文并新建会话")
		fmt.Println("  /list           - 列出所有会话")
		fmt.Println("  /load <id>      - 切换到指定会话")
		fmt.Println("  /delete <id>    - 删除指定会话")
		fmt.Println("  /tools          - 查看已注册工具")
		fmt.Println("  /stats          - 查看 Token 与工具统计")
		fmt.Println("  /rag [目录]     - 查看或重新加载本地知识库")
		fmt.Println("  /help           - 显示帮助")
		fmt.Println("  exit            - 退出程序")
		return nil

	default:
		return fmt.Errorf("未知命令: %s，输入 /help 查看帮助", cmd)
	}
}
