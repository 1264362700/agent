package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSendMessageReturnsHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"rate limit exceeded"}}`))
	}))
	defer srv.Close()

	a := newTestAgent(t)
	a.BaseUrl = srv.URL
	_, err := a.Run(context.Background(), "hello")
	if err == nil {
		t.Fatal("expected HTTP 429 error, got nil")
	}
	if !strings.Contains(err.Error(), "429") || !strings.Contains(err.Error(), "rate limit") {
		t.Fatalf("unexpected error message: %v", err)
	}
	snap := a.GetMetrics()
	if snap.TotalRequests != 1 || snap.FailedRequests != 1 {
		t.Fatalf("metrics mismatch: %+v", snap)
	}
}

func TestSendMessageCollectsUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hi\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5,\"total_tokens\":15}}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer srv.Close()

	a := newTestAgent(t)
	a.BaseUrl = srv.URL
	out, err := a.Run(context.Background(), "hello")
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if out != "hi" {
		t.Fatalf("expected hi, got %q", out)
	}
	snap := a.GetMetrics()
	if snap.PromptTokens != 10 || snap.CompletionTokens != 5 || snap.TotalTokens != 15 {
		t.Fatalf("expected 10/5/15 tokens, got %+v", snap)
	}
}
