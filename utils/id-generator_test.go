package utils

import (
	"sync"
	"testing"
)

func TestGenerateUniqueIDConcurrent(t *testing.T) {
	const (
		goroutines = 16
		perRoutine = 1000
	)

	var (
		wg  sync.WaitGroup
		mu  sync.Mutex
		ids = make(map[int64]struct{}, goroutines*perRoutine)
	)

	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			local := make([]int64, 0, perRoutine)
			for i := 0; i < perRoutine; i++ {
				id := GenerateUniqueID(1, 9)
				if id <= 0 {
					t.Errorf("expected positive id, got %d", id)
				}
				local = append(local, id)
			}

			mu.Lock()
			for _, id := range local {
				if _, exists := ids[id]; exists {
					t.Errorf("duplicate id generated: %d", id)
				}
				ids[id] = struct{}{}
			}
			mu.Unlock()
		}()
	}

	wg.Wait()
}

func BenchmarkGenerateUniqueID(b *testing.B) {
	for b.Loop() {
		_ = GenerateUniqueID(1, 9)
	}
}

func BenchmarkGenerateUniqueIDParallel(b *testing.B) {
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_ = GenerateUniqueID(1, 9)
		}
	})
}
