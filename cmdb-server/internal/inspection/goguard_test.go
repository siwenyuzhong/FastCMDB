package inspection

import "testing"

// guardRound 必须吞掉单轮 panic：常驻循环一旦退出就不会再被拉起，
// 所以「这一轮炸了」只能算丢一轮，不能把整个调度器带走。
func TestGuardRoundSwallowsPanicAndContinues(t *testing.T) {
	rounds := 0
	for i := 0; i < 3; i++ {
		guardRound("test-round", func() {
			rounds++
			if i == 0 {
				panic("boom")
			}
		})
	}
	if rounds != 3 {
		t.Fatalf("guardRound 之后循环应继续执行，期望 3 轮，实际 %d 轮", rounds)
	}
}

// safeGo 同理：协程内 panic 不能传播到进程。
func TestSafeGoSwallowsPanic(t *testing.T) {
	done := make(chan struct{})
	safeGo("test-safe-go", func() {
		defer close(done)
		panic("boom")
	})
	<-done
}
