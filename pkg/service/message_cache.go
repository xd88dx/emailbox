package service

import (
	"fmt"
	"time"

	"emailbox/pkg/mailer"
)

// messageCacheTTL 是收件箱首页的新鲜期:期内直接返回,不打上游。
// messageCacheStaleTTL 是陈旧可用期:过了新鲜期但还在陈旧期内时,
// 先把旧列表返回给用户,同时后台刷新一份新的写回缓存
// (stale-while-revalidate)——切回看过的邮箱感知上是秒开,
// 新邮件最迟在下一次打开时出现。手动刷新绕过两层,直接打上游。
const (
	messageCacheTTL      = time.Minute
	messageCacheStaleTTL = 10 * time.Minute
)

// messageCacheMaxEntries 限制缓存规模。只缓存首页,单个条目就是 25 封邮件的
// 元数据;这个上限对内存足够宽裕,又能防住「几千个账号全被打开过」的场景。
const messageCacheMaxEntries = 512

type messageCacheEntry struct {
	result     MessageListResult
	freshUntil time.Time
	staleUntil time.Time
}

func messageCacheKey(tenantID, accountID string, opt messageListCacheOptions) string {
	return fmt.Sprintf("%s|%s|%s|%d|%d", tenantID, accountID, opt.folder, opt.skip, opt.top)
}

// messageListCacheOptions 是缓存键里用得到的列表参数。
type messageListCacheOptions struct {
	folder string
	skip   int
	top    int
}

// cacheGet 只返回新鲜期内的条目。
func (s *MessageService) cacheGet(key string) (*MessageListResult, bool) {
	return s.cacheGetWithin(key, false)
}

// cacheGetStale 返回陈旧可用期内的条目（可能已过新鲜期）。
func (s *MessageService) cacheGetStale(key string) (*MessageListResult, bool) {
	return s.cacheGetWithin(key, true)
}

func (s *MessageService) cacheGetWithin(key string, allowStale bool) (*MessageListResult, bool) {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	entry, ok := s.cache[key]
	if !ok {
		return nil, false
	}
	now := time.Now()
	if now.After(entry.staleUntil) {
		delete(s.cache, key)
		return nil, false
	}
	if !allowStale && now.After(entry.freshUntil) {
		return nil, false
	}
	result := entry.result
	return &result, true
}

// cacheGeneration 返回账号当前缓存代次。删除/标已读失效时递增；
// 在途的拉取（尤其 SWR 后台刷新）写回前比对代次，旧代次结果丢弃，
// 否则删除前发起的刷新会把已删邮件写回缓存「复活」。
func (s *MessageService) cacheGeneration(tenantID, accountID string) uint64 {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	return s.cacheGen[tenantID+"|"+accountID]
}

func (s *MessageService) cachePutGen(
	tenantID, accountID string, gen uint64, key string, result *MessageListResult,
) {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	if s.cacheGen[tenantID+"|"+accountID] != gen {
		return
	}
	s.cachePutLocked(key, result)
}

func (s *MessageService) cachePut(key string, result *MessageListResult) {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	s.cachePutLocked(key, result)
}

func (s *MessageService) cachePutLocked(key string, result *MessageListResult) {
	if len(s.cache) >= messageCacheMaxEntries {
		now := time.Now()
		for k, entry := range s.cache {
			if now.After(entry.staleUntil) {
				delete(s.cache, k)
			}
		}
		// 清掉过期项仍然满,就丢一个旧条目。缓存本来只是省请求的手段,
		// 不值得为「丢哪个」引入 LRU 的复杂度。
		for k := range s.cache {
			if len(s.cache) < messageCacheMaxEntries {
				break
			}
			delete(s.cache, k)
		}
	}
	now := time.Now()
	s.cache[key] = messageCacheEntry{
		result:     *result,
		freshUntil: now.Add(messageCacheTTL),
		staleUntil: now.Add(messageCacheStaleTTL),
	}
}

// invalidateMessageCache 丢掉某个账号的全部列表缓存。
// 标已读/删除之后列表内容已经变了,继续返回旧列表会让用户以为操作没生效。
func (s *MessageService) invalidateMessageCache(tenantID, accountID string) {
	prefix := tenantID + "|" + accountID + "|"
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	if s.cacheGen == nil {
		s.cacheGen = make(map[string]uint64)
	}
	s.cacheGen[tenantID+"|"+accountID]++
	for key := range s.cache {
		if len(key) >= len(prefix) && key[:len(prefix)] == prefix {
			delete(s.cache, key)
		}
	}
}

// 单文件夹首页的缓存键。folder=all 归并时顺带写回这两个键，
// 之后切到「收件箱」就能直接命中，不必为同一批邮件再打一次上游。
func (s *MessageService) folderCacheKey(
	tenantID, accountID string, folder mailer.Folder, top int,
) string {
	return messageCacheKey(tenantID, accountID, messageListCacheOptions{
		folder: string(folder), skip: 0, top: top,
	})
}

// cacheGetAllFolders 取回 folder=all 归并所需的两个单文件夹缓存。
//
// 两片都在才算命中：只拿到一片时照样要打上游，而打上游后另一片也会被写回，
// 所以「部分命中」没有可利用的价值。
func (s *MessageService) cacheGetAllFolders(
	tenantID, accountID string, top int, allowStale bool,
) ([]mailer.Message, []mailer.Message, bool) {
	get := s.cacheGet
	if allowStale {
		get = s.cacheGetStale
	}
	inbox, ok := get(s.folderCacheKey(tenantID, accountID, mailer.FolderInbox, top))
	if !ok {
		return nil, nil, false
	}
	junk, ok := get(s.folderCacheKey(tenantID, accountID, mailer.FolderJunk, top))
	if !ok {
		return nil, nil, false
	}
	return inbox.Items, junk.Items, true
}
