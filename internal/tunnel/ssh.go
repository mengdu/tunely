package tunnel

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"tunely/internal/config"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

type Credentials struct{ Password, Passphrase, SOCKS5Password string }
type UnknownHost struct {
	Address, Algorithm, Fingerprint string
	Key                             ssh.PublicKey
}

func (e *UnknownHost) Error() string {
	return fmt.Sprintf("Unknown host %s · %s · %s", e.Address, e.Algorithm, e.Fingerprint)
}

type HostKeys struct {
	Path string
	mu   sync.Mutex
}

func (h *HostKeys) Check(host string, remote net.Addr, key ssh.PublicKey) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	check, err := knownhosts.New(h.Path)
	if os.IsNotExist(err) {
		return &UnknownHost{host, key.Type(), ssh.FingerprintSHA256(key), key}
	}
	if err != nil {
		return err
	}
	err = check(host, remote, key)
	var ke *knownhosts.KeyError
	if errors.As(err, &ke) {
		if len(ke.Want) == 0 {
			return &UnknownHost{host, key.Type(), ssh.FingerprintSHA256(key), key}
		}
		return fmt.Errorf("Host key changed for %s. Connection blocked. Verify the server and update %s manually", host, h.Path)
	}
	return err
}
func (h *HostKeys) Trust(host *UnknownHost) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(h.Path), 0700); err != nil {
		return err
	}
	// Refuse to add a different key if another operation trusted this host meanwhile.
	if check, err := knownhosts.New(h.Path); err == nil {
		err = check(host.Address, &net.TCPAddr{}, host.Key)
		if err == nil {
			return nil
		}
		var ke *knownhosts.KeyError
		if !errors.As(err, &ke) || len(ke.Want) > 0 {
			return fmt.Errorf("Host key changed; review known_hosts manually")
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	f, err := os.OpenFile(h.Path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(knownhosts.Line([]string{host.Address}, host.Key) + "\n")
	if err != nil {
		return err
	}
	return f.Sync()
}
func authMethods(s config.Server, cred Credentials) ([]ssh.AuthMethod, error) {
	var methods []ssh.AuthMethod
	if s.Auth.Mode != "password" {
		p := s.Auth.PrivateKeyPath
		if strings.HasPrefix(p, "~/") {
			home, err := os.UserHomeDir()
			if err != nil {
				return nil, err
			}
			p = filepath.Join(home, p[2:])
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("Read private key: %w", err)
		}
		var signer ssh.Signer
		if cred.Passphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase(b, []byte(cred.Passphrase))
		} else {
			signer, err = ssh.ParsePrivateKey(b)
		}
		if err != nil {
			return nil, fmt.Errorf("Unlock private key: %w", err)
		}
		methods = append(methods, ssh.PublicKeys(signer))
	}
	if s.Auth.Mode != "key" {
		if cred.Password == "" {
			return nil, fmt.Errorf("SSH password is required")
		}
		methods = append(methods, ssh.Password(cred.Password))
	}
	return methods, nil
}
func Dial(ctx context.Context, s config.Server, cred Credentials, hostKey ssh.HostKeyCallback) (*ssh.Client, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	methods, err := authMethods(s, cred)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(s.SSH.Timeout())*time.Second)
	defer cancel()
	conn, err := dialTransport(ctx, s, cred)
	if err != nil {
		return nil, fmt.Errorf("Connect: %w", err)
	}
	tracked := newActivityConn(conn)
	conn = tracked
	deadline, _ := ctx.Deadline()
	conn.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	c, ch, req, err := ssh.NewClientConn(conn, s.Address(), &ssh.ClientConfig{User: s.Username, Auth: methods, HostKeyCallback: hostKey})
	if err != nil {
		stop()
		conn.Close()
		return nil, fmt.Errorf("SSH handshake: %w", err)
	}
	if !stop() || ctx.Err() != nil {
		c.Close()
		return nil, ctx.Err()
	}
	conn.SetDeadline(time.Time{})
	client := ssh.NewClient(c, ch, req)
	if interval := s.SSH.AliveInterval(); interval > 0 {
		go keepAlive(client, tracked, time.Duration(interval)*time.Second, s.SSH.AliveCountMax())
	}
	return client, nil
}

// Test authenticates and closes the temporary transport. It never starts forwards.
func Test(ctx context.Context, s config.Server, cred Credentials, hostKey ssh.HostKeyCallback) error {
	c, err := Dial(ctx, s, cred, hostKey)
	if err == nil {
		c.Close()
	}
	return err
}
