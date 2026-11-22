package docextract

import (
	"container/list"
	"sync"

	"github.com/easycraft/kleia/internal/ports"
)

// textCache keeps the texts of the last documents extracted, by the SHA-256
// of their bytes, up to a total size: a document is extracted when it is
// attached, then for each request that sends it.
type textCache struct {
	mu    sync.Mutex
	limit int
	size  int
	order *list.List // of *cached, the most recent first
	byKey map[string]*list.Element
}

type cached struct {
	key  string
	text ports.ExtractedText
	size int
}

func newTextCache(limit int) *textCache {
	return &textCache{limit: limit, order: list.New(), byKey: map[string]*list.Element{}}
}

func (c *textCache) get(key string) (ports.ExtractedText, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.byKey[key]
	if !ok {
		return ports.ExtractedText{}, false
	}
	c.order.MoveToFront(el)
	return el.Value.(*cached).text, true
}

func (c *textCache) put(key string, text ports.ExtractedText) {
	size := len(text.Text)
	for _, p := range text.Pages {
		size += len(p)
	}
	if size > c.limit {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.byKey[key]; ok {
		return
	}
	c.byKey[key] = c.order.PushFront(&cached{key: key, text: text, size: size})
	c.size += size
	for c.size > c.limit {
		oldest := c.order.Back()
		entry := oldest.Value.(*cached)
		c.order.Remove(oldest)
		delete(c.byKey, entry.key)
		c.size -= entry.size
	}
}
