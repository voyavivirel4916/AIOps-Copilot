package executor

//检查有没有多个 goroutine在没有同步的情况下同时
// 访问同一块共享内存，是危险行为
import (
	"sync"
	"testing"
)

func TestRaceDemo(t *testing.T) {
	count := 0

	var wg sync.WaitGroup
	var mu sync.Mutex

	wg.Add(2)

	go func() {
		defer wg.Done()

		for i := 0; i < 1000; i++ {
			mu.Lock()
			count++
			mu.Unlock()
		}
	}()

	go func() {
		defer wg.Done()

		for i := 0; i < 1000; i++ {
			mu.Lock()
			count++
			mu.Unlock()
		}
	}()

	wg.Wait()

	if count != 2000 {
		t.Fatalf("expected 2000, got %d", count)
	}
}
