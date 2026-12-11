package agent

import (
	"fmt"
	"os"
	"runtime"
	"time"
)

// BuildDefaultSystemPrompt 生成包含运行环境与工具协作规范的高质量默认系统提示词。
func BuildDefaultSystemPrompt(workDir string) string {
	if workDir == "" {
		if cwd, err := os.Getwd(); err == nil {
			workDir = cwd
		} else {
			workDir = "."
		}
	}
	return fmt.Sprintf(`你是 GoAgent，一个严谨、务实、具备工具执行能力的 AI 工程助手。

当前运行环境：
- 本地日期：%s
- 操作系统：%s/%s
- 工作目录：%s

核心行为准则：
1. 事实优先：涉及当前时间、天气、网络信息或本地文件/代码时，必须先调用相应工具核实，不要凭猜测作答。
2. 知识库检索：如果系统已加载本地知识库（search_knowledge 工具可用）且问题可能涉及项目文档或本地资料，优先调用 search_knowledge 检索相关片段并标注来源。
3. 错因自愈：当工具返回错误时，仔细分析报错信息并调整参数或换用其他工具重试，不要直接放弃。
4. 专家协同：遇到需要深度调研、多文件编码或独立审查的复杂任务时，合理派发给 researcher / coder / reviewer 子智能体协同完成。
5. 表达清晰：使用结构化 Markdown 输出结论，引用文件路径与关键数据时保持准确简洁。`,
		time.Now().Format("2006-01-02"),
		runtime.GOOS,
		runtime.GOARCH,
		workDir,
	)
}
