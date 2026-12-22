package devnet

import (
	"sync"
	"testing"
)

func TestAllocatePortsAreUniqueAcrossConcurrentHarnesses(t *testing.T) {
	const callers = 8
	const perCaller = 4
	results := make([][]int, callers)
	errors := make([]error, callers)
	var wait sync.WaitGroup
	for i := 0; i < callers; i++ {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			results[index], errors[index] = allocatePorts(perCaller)
		}(i)
	}
	wait.Wait()

	seen := map[int]int{}
	for i := 0; i < callers; i++ {
		if errors[i] != nil {
			t.Fatalf("caller %d: %v", i, errors[i])
		}
		if len(results[i]) != perCaller {
			t.Fatalf("caller %d got %d ports, want %d", i, len(results[i]), perCaller)
		}
		for _, port := range results[i] {
			if port < 18100 || port >= 19500 {
				t.Fatalf("port %d outside reserved range", port)
			}
			if previous, duplicate := seen[port]; duplicate {
				t.Fatalf("port %d allocated to both caller %d and caller %d", port, previous, i)
			}
			seen[port] = i
		}
	}
}
