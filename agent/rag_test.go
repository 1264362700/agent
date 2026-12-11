package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChunkText(t *testing.T) {
	chunks := chunkText("第一段。\n\n第二段内容比较长。\n\n第三段。", "test.md")
	if len(chunks) != 3 {
		t.Fatalf("expected 3 chunks, got %d", len(chunks))
	}
	long := strings.Repeat("字", 1000)
	chunks = chunkText(long, "long.md")
	if len(chunks) < 2 {
		t.Fatalf("long text should split into multiple chunks, got %d", len(chunks))
	}
	for _, c := range chunks {
		if len(c.Text) == 0 {
			t.Fatalf("empty chunk text")
		}
		// UTF-8 安全：不应出现替换字符
		if strings.ContainsRune(c.Text, '�') {
			t.Fatalf("chunk contains invalid UTF-8 cut")
		}
	}
}

func TestRAGTFIDFSearch(t *testing.T) {
	dir := t.TempDir()
	weather := "# 天气\n\n今天晴天，适合外出散步，气温二十度。\n\n明天下雨，记得带伞。"
	code := "# 编程\n\nGo 语言适合构建高并发服务，goroutine 轻量高效。\n\nPython 适合快速原型开发。"
	if err := os.WriteFile(filepath.Join(dir, "weather.md"), []byte(weather), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "code.md"), []byte(code), 0644); err != nil {
		t.Fatal(err)
	}

	store := NewRAGStore(nil)
	store.UseTFIDF = true
	n, err := store.LoadDirectory(context.Background(), dir)
	if err != nil {
		t.Fatalf("LoadDirectory failed: %v", err)
	}
	if n == 0 {
		t.Fatalf("expected chunks > 0")
	}

	// 英文关键词检索（TF-IDF tokenize 对英文更稳）
	chunks, scores, err := store.Search(context.Background(), "goroutine 并发", 2)
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	if len(chunks) == 0 {
		t.Fatalf("expected hits for goroutine query")
	}
	if !strings.Contains(chunks[0].Text, "goroutine") {
		t.Errorf("top hit should mention goroutine, got: %s (score %v)", chunks[0].Text, scores[0])
	}

	chunks2, _, err := store.Search(context.Background(), "下雨 带伞", 2)
	if err != nil {
		t.Fatalf("Search2 failed: %v", err)
	}
	if len(chunks2) == 0 {
		t.Fatalf("expected hits for weather query")
	}
	if !strings.Contains(chunks2[0].Text, "伞") && !strings.Contains(chunks2[0].Text, "雨") {
		t.Errorf("top hit should be weather related, got: %s", chunks2[0].Text)
	}
	t.Logf("chunks=%d topGoroutine=%q topWeather=%q", n, chunks[0].Source, chunks2[0].Source)
}

func TestRetrieveAndInject(t *testing.T) {
	dir := t.TempDir()
	doc := "# 项目说明\n\nGoAgent 支持 Function Calling 工具调用与流式输出。\n\n记忆功能支持多会话管理。"
	if err := os.WriteFile(filepath.Join(dir, "guide.md"), []byte(doc), 0644); err != nil {
		t.Fatal(err)
	}
	store := NewRAGStore(nil)
	store.UseTFIDF = true
	if _, err := store.LoadDirectory(context.Background(), dir); err != nil {
		t.Fatalf("LoadDirectory failed: %v", err)
	}

	a := &Agent{
		Messages:  []Message{{Role: "system", Message: "你是一个助手"}},
		RAGStore:  store,
		EnableRAG: true,
	}
	got := a.RetrieveAndInject(context.Background(), "Function Calling 工具调用")
	if got == 0 {
		t.Fatalf("expected injected chunks > 0")
	}
	found := false
	for _, m := range a.Messages {
		if strings.HasPrefix(m.Message, "【本地知识库检索结果") {
			found = true
			if !strings.Contains(m.Message, "guide.md") {
				t.Errorf("RAG message should cite source, got: %s", m.Message)
			}
		}
	}
	if !found {
		t.Fatalf("RAG system message not injected, messages=%+v", a.Messages)
	}

	// 第二次注入应替换而非新增
	before := len(a.Messages)
	a.RetrieveAndInject(context.Background(), "多会话管理")
	if len(a.Messages) != before {
		t.Errorf("second injection should replace, len before=%d after=%d", before, len(a.Messages))
	}
}
