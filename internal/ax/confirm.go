package ax

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"

	"github.com/triageagent-dev/alwayson/internal/browsersession"
)

type proposal struct {
	session, op, space, name string
	expires                  time.Time
}
type Confirmations struct {
	Client  *Client
	mu      sync.Mutex
	pending map[string]proposal
}

func (c *Confirmations) Propose(ctx context.Context, op, space, name string) (string, error) {
	session := browsersession.FromContext(ctx)
	if session == "" {
		return "", fmt.Errorf("browser session required")
	}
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
	c.pending[id] = proposal{session: session, op: op, space: space, name: name, expires: time.Now().Add(2 * time.Minute)}
	return id, nil
}

// Confirm consumes a single-use proposal. The operation and identity come from the server.
func (c *Confirmations) Confirm(ctx context.Context, id string) (View, bool, error) {
	c.mu.Lock()
	p, ok := c.pending[id]
	session := browsersession.FromContext(ctx)
	if !ok || session == "" || p.session != session || !time.Now().Before(p.expires) {
		c.mu.Unlock()
		return View{}, false, fmt.Errorf("confirmation expired or invalid")
	}
	delete(c.pending, id)
	c.mu.Unlock()
	return c.Client.Change(ctx, p.op, p.space, p.name)
}
