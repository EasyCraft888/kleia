package agent

import (
	"container/list"
	"sync"

	"github.com/easycraft/kleia/internal/domain/attachment/imageprep"
	"github.com/easycraft/kleia/internal/ports"
)

// DefaultImageCacheBytes is the size of the prepared images an ImageCache
// keeps, by default.
const DefaultImageCacheBytes = 64 << 20

// imageKey: an image is prepared for a blob and the limits of a model.
type imageKey struct {
	id     string
	limits imageprep.Limits
}

type cachedImage struct {
	key imageKey
	img ports.ImagePart
}

// ImageCache keeps the images prepared for the models, least recently used
// first out, up to a total size. It holds the prepared bytes only, never
// the original ones. Safe for concurrent use.
type ImageCache struct {
	mu    sync.Mutex
	max   int64
	size  int64
	order *list.List // front: the most recently used
	items map[imageKey]*list.Element
}

// NewImageCache returns a cache of at most maxBytes of prepared images.
func NewImageCache(maxBytes int64) *ImageCache {
	return &ImageCache{max: maxBytes, order: list.New(), items: map[imageKey]*list.Element{}}
}

func (c *ImageCache) get(k imageKey) (ports.ImagePart, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.items[k]
	if !ok {
		return ports.ImagePart{}, false
	}
	c.order.MoveToFront(e)
	return e.Value.(*cachedImage).img, true
}

// put keeps an image; one larger than the cache is not kept.
func (c *ImageCache) put(k imageKey, img ports.ImagePart) {
	n := int64(len(img.Data))
	if n > c.max {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.items[k]; ok {
		c.size -= int64(len(e.Value.(*cachedImage).img.Data))
		c.order.Remove(e)
	}
	c.items[k] = c.order.PushFront(&cachedImage{key: k, img: img})
	c.size += n
	for c.size > c.max {
		last := c.order.Back()
		old := last.Value.(*cachedImage)
		c.order.Remove(last)
		delete(c.items, old.key)
		c.size -= int64(len(old.img.Data))
	}
}
