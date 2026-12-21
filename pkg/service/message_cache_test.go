package service

import (
	"testing"
	"time"
)

// SWR 窗口：新鲜期内 cacheGet 命中；过了新鲜期、陈旧期内只有
// cacheGetStale 命中（List 据此先返回旧列表并后台刷新）；
// 过了陈旧期两者都不命中且条目被清掉。
func TestMessageCacheStaleWindow(t *testing.T) {
	s := &MessageService{cache: make(map[string]messageCacheEntry)}
	key := "t|a|inbox|0|25"
	s.cachePut(key, &MessageListResult{Channel: "graph"})

	if _, ok := s.cacheGet(key); !ok {
		t.Fatal("新鲜期内应当命中")
	}

	// 把条目推到「过新鲜期、未过陈旧期」。
	s.cacheMu.Lock()
	entry := s.cache[key]
	entry.freshUntil = time.Now().Add(-time.Second)
	s.cache[key] = entry
	s.cacheMu.Unlock()

	if _, ok := s.cacheGet(key); ok {
		t.Error("过了新鲜期 cacheGet 不该命中")
	}
	if _, ok := s.cacheGetStale(key); !ok {
		t.Error("陈旧期内 cacheGetStale 应当命中")
	}

	// 推到陈旧期之外。
	s.cacheMu.Lock()
	entry = s.cache[key]
	entry.staleUntil = time.Now().Add(-time.Second)
	s.cache[key] = entry
	s.cacheMu.Unlock()

	if _, ok := s.cacheGetStale(key); ok {
		t.Error("过了陈旧期不该命中")
	}
	s.cacheMu.Lock()
	_, exists := s.cache[key]
	s.cacheMu.Unlock()
	if exists {
		t.Error("过期条目应当被清掉")
	}
}
