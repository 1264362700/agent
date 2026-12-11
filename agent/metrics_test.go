package agent

import (
	"errors"
	"sync"
	"testing"
	"time"
)

func TestMetricsConcurrentSnapshot(t *testing.T) {
	m := NewMetrics()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var err error
			if i%4 == 0 {
				err = errors.New("boom")
			}
			m.RecordLLM(Usage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15}, 10*time.Millisecond, err)
			m.RecordTool("read_file", 5*time.Millisecond, err)
		}(i)
	}
	wg.Wait()

	snap := m.Snapshot()
	if snap.TotalRequests != 20 || snap.FailedRequests != 5 {
		t.Fatalf("unexpected request counts: %+v", snap)
	}
	if snap.TotalTokens != 300 {
		t.Fatalf("expected 300 total tokens, got %d", snap.TotalTokens)
	}
	ts, ok := snap.Tools["read_file"]
	if !ok || ts.Calls != 20 || ts.Success != 15 || ts.Failures != 5 {
		t.Fatalf("unexpected tool stat: %+v", ts)
	}
}
