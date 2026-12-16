package ax

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"
)

type proposal struct {
	op, space, name string
	expires         time.Time
}
type Confirmations struct {
	Client  *Client
	mu      sync.Mutex
	pending map[string]proposal
}

func (c *Confirmations) Propose(op, space, name string) (string, error) {
	if (op != "suspend" && op != "resume") || !c.Client.Allowed(space, name) {
		return "", fmt.Errorf("task mutation forbidden")
	}
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	id := hex.EncodeToString(b[:])
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending == nil {
		c.pending = map[string]proposal{}
	}
	for k, p := range c.pending {
		if time.Now().After(p.expires) {
			delete(c.pending, k)
		}
	}
	if len(c.pending) >= 100 {
		return "", fmt.Errorf("too many pending confirmations")
	}
	c.pending[id] = proposal{op, space, name, time.Now().Add(2 * time.Minute)}
	return id, nil
}

// Confirm consumes a single-use proposal. The operation and identity come from the server.
func (c *Confirmations) Confirm(ctx context.Context, id string) (View, bool, error) {
	c.mu.Lock()
	p, ok := c.pending[id]
	delete(c.pending, id)
	c.mu.Unlock()
	if !ok || time.Now().After(p.expires) {
		return View{}, false, fmt.Errorf("confirmation expired or invalid")
	}
	return c.Client.Change(ctx, p.op, p.space, p.name)
}
