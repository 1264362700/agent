package plugins

import (
	"agent/tool"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// FileSandbox 提供受限的文件系统访问。
// 支持多个允许根目录（AllowedRoots），所有操作必须落在任一根目录内。
type FileSandbox struct {
	WorkDir     string    // 相对路径解析基准（空则用 cwd）
	AllowedRoots []string  // 权限边界；为空时从 WorkDir/cwd 派生单根
}

const maxFileSize = 100 * 1024 // 默认单次读取上限 100KB

// roots 返回用于权限校验的绝对根目录列表
func (fs *FileSandbox) roots() ([]string, error) {
	if len(fs.AllowedRoots) > 0 {
		roots := make([]string, 0, len(fs.AllowedRoots))
		for _, r := range fs.AllowedRoots {
			abs, err := filepath.Abs(r)
			if err != nil {
				return nil, err
			}
			roots = append(roots, abs)
		}
		return roots, nil
	}
	base := fs.WorkDir
	if base == "" {
		var err error
		base, err = os.Getwd()
		if err != nil {
			return nil, err
		}
	}
	abs, err := filepath.Abs(base)
	if err != nil {
		return nil, err
	}
	return []string{abs}, nil
}

// baseDir 返回相对路径的解析基准目录（取首个允许根）
func (fs *FileSandbox) baseDir() (string, error) {
	roots, err := fs.roots()
	if err != nil {
		return "", err
	}
	if len(roots) > 0 {
		return roots[0], nil
	}
	return "", fmt.Errorf("没有可用的工作目录")
}

// resolvePathWithAncestors 对路径（或尚不存在时的最近祖先目录）执行 EvalSymlinks，防止符号链接逃逸。
func resolvePathWithAncestors(absPath string) string {
	if resolved, err := filepath.EvalSymlinks(absPath); err == nil {
		return resolved
	}
	// 如果目标文件/目录尚未创建，向上找到最近存在的祖先目录并解析符号链接
	cur := absPath
	var tail []string
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return absPath
		}
		tail = append(tail, filepath.Base(cur))
		if resolved, err := filepath.EvalSymlinks(parent); err == nil {
			parts := make([]string, 0, len(tail)+1)
			parts = append(parts, resolved)
			for i := len(tail) - 1; i >= 0; i-- {
				parts = append(parts, tail[i])
			}
			return filepath.Join(parts...)
		}
		cur = parent
	}
}

// validatePath 校验路径安全性，防止目录穿越与符号链接逃逸；返回目标绝对路径
func (fs *FileSandbox) validatePath(p string) (string, error) {
	roots, err := fs.roots()
	if err != nil {
		return "", err
	}

	var targetAbs string
	if filepath.IsAbs(p) {
		targetAbs, err = filepath.Abs(p)
		if err != nil {
			return "", err
		}
	} else {
		base, err := fs.baseDir()
		if err != nil {
			return "", err
		}
		targetAbs, err = filepath.Abs(filepath.Join(base, p))
		if err != nil {
			return "", err
		}
	}

	resolvedTarget := resolvePathWithAncestors(targetAbs)

	// 安全检查：目标及其解析后的真实路径必须在任一允许根目录内
	for _, root := range roots {
		resolvedRoot := resolvePathWithAncestors(root)
		rel, err := filepath.Rel(resolvedRoot, resolvedTarget)
		if err == nil && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
			return targetAbs, nil
		}
	}
	return "", fmt.Errorf("访问被拒绝：路径超出工作区范围")
}

// ListDir 列出目录内容
type ListDir struct {
	*FileSandbox
}

const listDirPageSize = 200 // list_dir 单页最多条目数，避免大目录撑爆上下文

type ListDirArgs struct {
	Path  string `json:"path"`
	Offset int   `json:"offset,omitempty"` // 跳过前 offset 个条目（按 ReadDir 已排序的顺序）
	Limit  int   `json:"limit,omitempty"`  // 本页最多返回条目数，默认/上限 listDirPageSize
}

func (l *ListDir) Execute(ctx context.Context, argument string) (string, error) {
	var args ListDirArgs
	if err := json.Unmarshal([]byte(argument), &args); err != nil {
		return "", fmt.Errorf("参数解析失败: %w", err)
	}
	if args.Path == "" {
		args.Path = "."
	}
	if args.Offset < 0 {
		args.Offset = 0
	}
	if args.Limit <= 0 || args.Limit > listDirPageSize {
		args.Limit = listDirPageSize
	}

	path, err := l.validatePath(args.Path)
	if err != nil {
		return "", err
	}

	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("路径不存在: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("路径不是目录")
	}

	entries, err := os.ReadDir(path)
	if err != nil {
		return "", fmt.Errorf("读取目录失败: %w", err)
	}

	total := len(entries)
	if args.Offset > total {
		args.Offset = total
	}
	end := args.Offset + args.Limit
	if end > total {
		end = total
	}
	page := entries[args.Offset:end]

	var sb strings.Builder
	fmt.Fprintf(&sb, "目录 %s 的内容（共 %d 项，显示第 %d-%d 项）：\n", args.Path, total, args.Offset+1, end)
	for _, e := range page {
		typeIcon := "  "
		if e.IsDir() {
			typeIcon = "[D]"
		}
		size := ""
		if !e.IsDir() {
			if fi, err := e.Info(); err == nil {
				size = fmt.Sprintf(" (%d bytes)", fi.Size())
			}
		}
		fmt.Fprintf(&sb, "%s %s%s\n", typeIcon, e.Name(), size)
	}
	if end < total {
		fmt.Fprintf(&sb, "... [还有 %d 项未显示，继续请指定 offset=%d]\n", total-end, end)
	}
	return sb.String(), nil
}

func (l *ListDir) Definition() tool.ToolDefinition {
	return tool.ToolDefinition{
		Name:        "list_dir",
		Description: "列出工作区内指定目录的文件和文件夹。只能访问当前工作目录范围内的路径。大目录自动分页，每页最多 200 项。",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{
					"type":        "string",
					"description": "要列出的目录路径，相对于工作目录，如 '.' 或 'src'，默认为 '.'",
				},
				"offset": map[string]any{
					"type":        "integer",
					"description": "跳过前多少个条目，用于翻页，默认 0",
				},
				"limit": map[string]any{
					"type":        "integer",
					"description": "本页最多返回多少项（上限 200）",
				},
			},
		},
	}
}

// ReadFile 读取文件内容（支持分段读取）
type ReadFile struct {
	*FileSandbox
}

type ReadFileArgs struct {
	Path   string `json:"path"`
	Offset int64  `json:"offset,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

func (r *ReadFile) Execute(ctx context.Context, argument string) (string, error) {
	var args ReadFileArgs
	if err := json.Unmarshal([]byte(argument), &args); err != nil {
		return "", fmt.Errorf("参数解析失败: %w", err)
	}
	if args.Path == "" {
		return "", fmt.Errorf("path 不能为空")
	}

	path, err := r.validatePath(args.Path)
	if err != nil {
		return "", err
	}

	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("文件不存在: %w", err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("路径是目录，请使用 list_dir")
	}

	totalSize := info.Size()

	// 未指定 limit 时，整体不得超过默认上限；指定 limit 时按 limit 读取（仍受总体上限约束，避免一次读太大）
	limit := args.Limit
	if limit == 0 {
		if totalSize > maxFileSize {
			return "", fmt.Errorf("文件过大 (%d bytes)，最大允许 %d bytes，请指定 offset/limit 分段读取", totalSize, maxFileSize)
		}
		limit = int(totalSize)
	} else if int64(limit) > maxFileSize {
		limit = maxFileSize
	}

	content, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("读取文件失败: %w", err)
	}

	// 应用 offset
	start := args.Offset
	if start < 0 {
		start = 0
	}
	if start > totalSize {
		start = totalSize
	}
	end := start + int64(limit)
	if end > totalSize {
		end = totalSize
	}
	segment := content[start:end]

	truncated := ""
	if end < totalSize {
		truncated = fmt.Sprintf("\n... [文件共 %d 字节，已读 %d-%d，余下未读，如需继续请指定 offset=%d]", totalSize, start+1, end, end)
	}

	return fmt.Sprintf("文件 %s 的内容（共 %d 字节，已读 %d 字节）%s:\n\n%s", args.Path, totalSize, len(segment), truncated, string(segment)), nil
}

func (r *ReadFile) Definition() tool.ToolDefinition {
	return tool.ToolDefinition{
		Name:        "read_file",
		Description: "读取工作区内指定文件的内容。支持 offset/limit 分段读取，避免大文件一次塞满对话。单次读取上限 100KB。",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{
					"type":        "string",
					"description": "文件路径，相对于工作目录，如 'main.go' 或 'src/app.go'",
				},
				"offset": map[string]any{
					"type":        "integer",
					"description": "起始字节偏移（从 0 开始），用于分段读取大文件",
				},
				"limit": map[string]any{
					"type":        "integer",
					"description": "本次最多读取的字节数，默认读取整文件（不超过 100KB）",
				},
			},
			"required": []string{"path"},
		},
	}
}

// WriteFile 写入文件内容
type WriteFile struct {
	*FileSandbox
}

type WriteFileArgs struct {
	Path   string `json:"path"`
	Content string `json:"content"`
	Append bool   `json:"append,omitempty"`
}

func (w *WriteFile) Execute(ctx context.Context, argument string) (string, error) {
	var args WriteFileArgs
	if err := json.Unmarshal([]byte(argument), &args); err != nil {
		return "", fmt.Errorf("参数解析失败: %w", err)
	}
	if args.Path == "" {
		return "", fmt.Errorf("path 不能为空")
	}

	path, err := w.validatePath(args.Path)
	if err != nil {
		return "", err
	}

	// 确保父目录存在
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("创建目录失败: %w", err)
	}

	flag := os.O_CREATE | os.O_TRUNC | os.O_WRONLY
	if args.Append {
		flag = os.O_CREATE | os.O_APPEND | os.O_WRONLY
	}
	f, err := os.OpenFile(path, flag, 0o644)
	if err != nil {
		return "", fmt.Errorf("打开文件失败: %w", err)
	}
	defer f.Close()

	if _, err := f.WriteString(args.Content); err != nil {
		return "", fmt.Errorf("写入文件失败: %w", err)
	}

	action := "写入"
	if args.Append {
		action = "追加"
	}
	return fmt.Sprintf("%s文件 %s 成功（%d 字节）", action, args.Path, len(args.Content)), nil
}

func (w *WriteFile) Definition() tool.ToolDefinition {
	return tool.ToolDefinition{
		Name:        "write_file",
		Description: "在工作区内创建或覆盖写入文件（支持追加）。自动创建父目录。",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{
					"type":        "string",
					"description": "文件路径，相对于工作目录",
				},
				"content": map[string]any{
					"type":        "string",
					"description": "要写入的文件内容",
				},
				"append": map[string]any{
					"type":        "boolean",
					"description": "是否追加到文件末尾而非覆盖，默认 false",
				},
			},
			"required": []string{"path", "content"},
		},
	}
}

// EditFile 按字符串替换编辑文件
type EditFile struct {
	*FileSandbox
}

type EditFileArgs struct {
	Path        string `json:"path"`
	OldStr      string `json:"old_str"`
	NewStr      string `json:"new_str"`
	ReplaceAll  bool   `json:"replace_all,omitempty"`
}

func (e *EditFile) Execute(ctx context.Context, argument string) (string, error) {
	var args EditFileArgs
	if err := json.Unmarshal([]byte(argument), &args); err != nil {
		return "", fmt.Errorf("参数解析失败: %w", err)
	}
	if args.Path == "" {
		return "", fmt.Errorf("path 不能为空")
	}

	path, err := e.validatePath(args.Path)
	if err != nil {
		return "", err
	}

	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("文件不存在: %w", err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("路径是目录，无法编辑")
	}
	if info.Size() > maxFileSize {
		return "", fmt.Errorf("文件过大 (%d bytes)，无法编辑，最大允许 %d bytes", info.Size(), maxFileSize)
	}

	content, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("读取文件失败: %w", err)
	}

	text := string(content)
	var replaced string
	count := 0
	if args.ReplaceAll {
		replaced = strings.ReplaceAll(text, args.OldStr, args.NewStr)
		count = strings.Count(text, args.OldStr)
	} else {
		replaced = strings.Replace(text, args.OldStr, args.NewStr, 1)
		if strings.Contains(text, args.OldStr) {
			count = 1
		}
	}
	if count == 0 {
		return "", fmt.Errorf("未找到匹配内容: %s", args.OldStr)
	}

	if err := os.WriteFile(path, []byte(replaced), 0o644); err != nil {
		return "", fmt.Errorf("写入文件失败: %w", err)
	}

	return fmt.Sprintf("编辑文件 %s 成功，替换 %d 处", args.Path, count), nil
}

func (e *EditFile) Definition() tool.ToolDefinition {
	return tool.ToolDefinition{
		Name:        "edit_file",
		Description: "在工作区内按字符串替换编辑文件（替换首处或全部）。",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{
					"type":        "string",
					"description": "文件路径，相对于工作目录",
				},
				"old_str": map[string]any{
					"type":        "string",
					"description": "要替换的旧字符串",
				},
				"new_str": map[string]any{
					"type":        "string",
					"description": "新字符串",
				},
				"replace_all": map[string]any{
					"type":        "boolean",
					"description": "是否替换全部匹配，默认只替换首处",
				},
			},
			"required": []string{"path", "old_str", "new_str"},
		},
	}
}

// DeleteFile 删除文件
type DeleteFile struct {
	*FileSandbox
}

type DeleteFileArgs struct {
	Path string `json:"path"`
}

func (d *DeleteFile) Execute(ctx context.Context, argument string) (string, error) {
	var args DeleteFileArgs
	if err := json.Unmarshal([]byte(argument), &args); err != nil {
		return "", fmt.Errorf("参数解析失败: %w", err)
	}
	if args.Path == "" {
		return "", fmt.Errorf("path 不能为空")
	}

	path, err := d.validatePath(args.Path)
	if err != nil {
		return "", err
	}

	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("路径不存在: %w", err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("路径是目录，请使用 rm_dir 或先清空目录")
	}

	if err := os.Remove(path); err != nil {
		return "", fmt.Errorf("删除文件失败: %w", err)
	}

	return fmt.Sprintf("删除文件 %s 成功", args.Path), nil
}

func (d *DeleteFile) Definition() tool.ToolDefinition {
	return tool.ToolDefinition{
		Name:        "delete_file",
		Description: "在工作区内删除指定文件（不支持删除非空目录）。",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{
					"type":        "string",
					"description": "要删除的文件路径，相对于工作目录",
				},
			},
			"required": []string{"path"},
		},
	}
}

// Mkdir 创建目录
type Mkdir struct {
	*FileSandbox
}

type MkdirArgs struct {
	Path      string `json:"path"`
	Recursive bool   `json:"recursive,omitempty"`
}

func (m *Mkdir) Execute(ctx context.Context, argument string) (string, error) {
	var args MkdirArgs
	if err := json.Unmarshal([]byte(argument), &args); err != nil {
		return "", fmt.Errorf("参数解析失败: %w", err)
	}
	if args.Path == "" {
		return "", fmt.Errorf("path 不能为空")
	}

	path, err := m.validatePath(args.Path)
	if err != nil {
		return "", err
	}

	if args.Recursive {
		if err := os.MkdirAll(path, 0o755); err != nil {
			return "", fmt.Errorf("创建目录失败: %w", err)
		}
	} else {
		if err := os.Mkdir(path, 0o755); err != nil {
			return "", fmt.Errorf("创建目录失败: %w", err)
		}
	}

	return fmt.Sprintf("创建目录 %s 成功", args.Path), nil
}

func (m *Mkdir) Definition() tool.ToolDefinition {
	return tool.ToolDefinition{
		Name:        "mkdir",
		Description: "在工作区内创建目录（支持递归创建）。",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{
					"type":        "string",
					"description": "要创建的目录路径，相对于工作目录",
				},
				"recursive": map[string]any{
					"type":        "boolean",
					"description": "是否递归创建父目录，默认 false",
				},
			},
			"required": []string{"path"},
		},
	}
}

// NewFileSandbox 创建带工作目录的沙箱（保留向后兼容）
func NewFileSandbox(workDir string) *FileSandbox {
	return &FileSandbox{WorkDir: workDir}
}

// NewFileSandboxWithRoots 创建指定多个允许根目录的沙箱
func NewFileSandboxWithRoots(roots ...string) *FileSandbox {
	return &FileSandbox{AllowedRoots: roots}
}
