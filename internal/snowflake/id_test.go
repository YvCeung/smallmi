package snowflake

import (
	"strconv"
	"sync"
	"testing"
)

func TestLayoutAndRollback(t *testing.T) {
	g := generator{node: 37}
	for i := int64(0); i < 4100; i++ {
		now := epoch + 100
		if i > 0 {
			now--
		}
		raw, err := g.next(now)
		if err != nil {
			t.Fatal(err)
		}
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id>>22 != 100+i/4096 || (id>>12)&1023 != 37 || id&4095 != i%4096 {
			t.Fatalf("第 %d 次 ID 错误 %s", i, raw)
		}
	}
	for _, now := range []int64{epoch - 1, epoch + (1 << 41)} {
		if _, err := g.next(now); err == nil {
			t.Fatal("未拒绝超出范围的时间")
		}
	}
}

func TestConcurrent(t *testing.T) {
	var batches [16][1024]string
	var wg sync.WaitGroup
	for i := range batches {
		wg.Go(func() {
			for j := range batches[i] {
				id, err := Next()
				if err != nil {
					t.Error(err)
					return
				}
				batches[i][j] = id
			}
		})
	}
	wg.Wait()
	seen := make(map[string]bool)
	for _, batch := range batches {
		for _, id := range batch {
			if !Valid(id) || seen[id] {
				t.Fatalf("无效或重复 ID %q", id)
			}
			seen[id] = true
		}
	}
}
