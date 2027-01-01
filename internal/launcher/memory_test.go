package launcher

import (
	"strings"
	"testing"
)

func BenchmarkRemoteLog(b *testing.B) {
	chunk := strings.Repeat("a", 256)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		run := &remoteRun{}
		for j := 0; j < 512; j++ {
			run.log(chunk)
			if j%128 == 127 {
				run.snapshot(-1)
			}
		}
		run.finish(ExecutionResult{Status: "success"})
		run.snapshot(-1)
	}
}

func TestRemoteLogTailAndWaiters(t *testing.T) {
	run := &remoteRun{state: remoteRunState{remoteRunSummary: remoteRunSummary{Status: "running"}, Version: 1}}
	var want string
	for _, size := range []int{123, maxRemoteLog - 123, 80, 700, maxRemoteLog - 1, 3, maxRemoteLog + 5, 37} {
		before, _ := run.snapshot(-1)
		_, changed := run.snapshot(before.Version)
		_, second := run.snapshot(before.Version)
		if changed == nil || changed != second {
			t.Fatal("missing shared waiter")
		}
		text := strings.Repeat("日志abc", size/len("日志abc")+1)[:size]
		run.log(text)
		select {
		case <-changed:
		default:
			t.Fatal("did not notify")
		}
		want += text
		got, ch := run.snapshot(before.Version)
		if ch != nil || got.Log != want[max(0, len(want)-maxRemoteLog):] || got.Truncated != (len(want) > maxRemoteLog) || got.Version != before.Version+1 {
			t.Fatalf("incorrect tail after %d", size)
		}
	}
	_, changed := run.snapshot(run.state.Version)
	run.finish(ExecutionResult{Status: "success"})
	select {
	case <-changed:
	default:
		t.Fatal("finish did not notify")
	}
	if got, ch := run.snapshot(run.state.Version); ch != nil || got.Status != "success" {
		t.Fatal("finished run still waiting")
	}
}
