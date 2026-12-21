// Package snowflake 在进程内生成并校验雪花 ID。
package snowflake

import (
	"errors"
	"math/rand/v2"
	"strconv"
	"sync"
	"time"
)

const (
	epoch    int64 = 1704067200000 // 2024-01-01 UTC
	nodeBits       = 10
	seqBits        = 12
)

type generator struct {
	mu   sync.Mutex
	node int64
	tick int64
}

var local = generator{node: rand.Int64N(1 << nodeBits)}

func Next() (string, error) {
	return local.next(time.Now().UnixMilli())
}

func (g *generator) next(now int64) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	// 时钟回拨时保持递增，序号用尽后自动进到下一毫秒。
	ms := now - epoch
	if ms < 0 || ms >= 1<<41 || g.tick >= (1<<(41+seqBits))-1 {
		return "", errors.New("雪花 ID 时间超出范围")
	}
	g.tick = max(ms<<seqBits, g.tick+1)
	logicalMS := g.tick >> seqBits
	sequence := g.tick & (1<<seqBits - 1)
	id := logicalMS<<(nodeBits+seqBits) | g.node<<seqBits | sequence
	return strconv.FormatInt(id, 10), nil
}

func Valid(id string) bool {
	if len(id) == 0 || id[0] < '1' || id[0] > '9' {
		return false
	}
	_, err := strconv.ParseInt(id, 10, 64)
	return err == nil
}
