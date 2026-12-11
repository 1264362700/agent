package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	agent2 "agent/agent"
	"agent/plugins"
)

func TestServerRoutesAndStaticAssets(t *testing.T) {
	ag := agent2.NewAgent()
	ag.Model = "test-model"
	_ = ag.EnableMemorySupport(t.TempDir())
	_ = ag.Register(&plugins.Time{})

	srv := New(ag, "web")
	h := srv.Handler()

	for _, path := range []string{"/", "/style.css", "/app.js", "/api/meta", "/api/tools", "/api/metrics", "/api/sessions"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s returned %d: %s", path, rec.Code, rec.Body.String())
		}
	}

	// 验证会话消息列表接口
	req := httptest.NewRequest(http.MethodGet, "/api/sessions/"+ag.CurrentSessionID()+"/messages", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET session messages returned %d", rec.Code)
	}
	var body map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if _, ok := body["messages"]; !ok {
		t.Fatalf("missing messages field: %v", body)
	}
}
