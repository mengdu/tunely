package tunnel

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"tunely/internal/config"

	"golang.org/x/net/proxy"
)

func dialTransport(ctx context.Context, s config.Server, cred Credentials) (net.Conn, error) {
	address := strings.TrimSpace(s.SSH.SOCKS5Address)
	direct := &net.Dialer{}
	if address == "" {
		return direct.DialContext(ctx, "tcp", s.Address())
	}
	var auth *proxy.Auth
	if s.SSH.SOCKS5Username != "" {
		if len(cred.SOCKS5Password) == 0 || len(cred.SOCKS5Password) > 255 {
			return nil, fmt.Errorf("SOCKS5 proxy password is required for this session (1–255 bytes)")
		}
		auth = &proxy.Auth{User: s.SSH.SOCKS5Username, Password: cred.SOCKS5Password}
	}
	dialer, err := proxy.SOCKS5("tcp", address, auth, direct)
	if err != nil {
		return nil, fmt.Errorf("SOCKS5 proxy: %w", err)
	}
	contextual, ok := dialer.(proxy.ContextDialer)
	if !ok {
		return nil, fmt.Errorf("SOCKS5 proxy does not support connection cancellation")
	}
	conn, err := contextual.DialContext(ctx, "tcp", s.Address())
	if err != nil {
		return nil, fmt.Errorf("SOCKS5 proxy %s: %w", address, err)
	}
	return conn, nil
}

type activityConn struct {
	net.Conn
	lastRead atomic.Int64
	closed   chan struct{}
	once     sync.Once
}

func newActivityConn(c net.Conn) *activityConn {
	a := &activityConn{Conn: c, closed: make(chan struct{})}
	a.lastRead.Store(time.Now().UnixNano())
	return a
}

func (c *activityConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.lastRead.Store(time.Now().UnixNano())
	}
	return n, err
}

func (c *activityConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(func() { close(c.closed) })
	return err
}
