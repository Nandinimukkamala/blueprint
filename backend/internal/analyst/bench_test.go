package analyst

import (
	"context"
	"sync"
	"testing"
	"time"

	"blueprint/internal/llm"
)

// BenchmarkRunFake times the whole pipeline with the fake provider, so the numbers are
// our code only (no LLM latency). Stage times come from the progress hooks.
func BenchmarkRunFake(b *testing.B) {
	chunks := sampleChunks(b)
	cfg := testCfg()
	f := installFixtures(b, "po", chunks, cfg, nil)
	var plan, mapped, reduced, validated, total time.Duration
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var mu sync.Mutex
		at := map[string]time.Time{}
		start := time.Now()
		h := Hooks{Progress: func(stage string, done, tot int) {
			mu.Lock()
			if done == tot {
				at[stage] = time.Now()
			}
			mu.Unlock()
		}}
		if _, _, err := Run(context.Background(), newClient(f, llm.NewMemStore()), chunks, cfg, h); err != nil {
			b.Fatal(err)
		}
		end := time.Now()
		plan += at["plan"].Sub(start)
		mapped += at["map"].Sub(at["plan"])
		reduced += at["reduce"].Sub(at["map"])
		validated += at["validate"].Sub(at["reduce"])
		total += end.Sub(start)
	}
	n := float64(b.N)
	b.ReportMetric(float64(plan.Microseconds())/n, "plan-us/op")
	b.ReportMetric(float64(mapped.Microseconds())/n, "map-us/op")
	b.ReportMetric(float64(reduced.Microseconds())/n, "reduce-us/op")
	b.ReportMetric(float64(validated.Microseconds())/n, "validate-us/op")
	b.ReportMetric(float64(total.Microseconds())/n, "total-us/op")
}
