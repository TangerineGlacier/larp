package task

// Cache is a fixed-capacity cache that evicts the least recently used entry.
type Cache struct {
	cap   int
	order []string // keys, oldest first
	data  map[string]int
}

// New returns a cache holding at most capacity entries (at least 1).
func New(capacity int) *Cache {
	if capacity < 1 {
		capacity = 1
	}
	return &Cache{cap: capacity, data: map[string]int{}}
}

// Get returns the value of key.
func (c *Cache) Get(key string) (int, bool) {
	v, ok := c.data[key]
	return v, ok
}

// Put sets key to value, evicting the least recently used entry when full.
func (c *Cache) Put(key string, value int) {
	if _, ok := c.data[key]; !ok {
		if len(c.data) == c.cap {
			oldest := c.order[0]
			c.order = c.order[1:]
			delete(c.data, oldest)
		}
		c.order = append(c.order, key)
	}
	c.data[key] = value
}

// Len returns the number of entries.
func (c *Cache) Len() int { return len(c.data) }
