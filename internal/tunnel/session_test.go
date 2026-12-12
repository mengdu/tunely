package tunnel

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"golang.org/x/crypto/ssh"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"
	"tunely/internal/config"
)

type testSSH struct {
	listener        net.Listener
	key             ssh.Signer
	mu              sync.Mutex
	connections     []*ssh.ServerConn
	passwords       int
	reverse         bool
	ignoreKeepalive bool
	keepalives      chan struct{}
	directTargets   chan string
}

func newTestSSH(t *testing.T, mode string, public ssh.PublicKey) *testSSH {
	t.Helper()
	_, private, _ := ed25519.GenerateKey(rand.Reader)
	key, _ := ssh.NewSignerFromKey(private)
	sc := &ssh.ServerConfig{}
	pass := func(c ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
		if c.User() == "test" && string(p) == "demo-password" {
			return nil, nil
		}
		return nil, errors.New("invalid credentials")
	}
	switch mode {
	case "password":
		sc.PasswordCallback = pass
	case "key", "key_password":
		sc.PublicKeyCallback = func(c ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if !bytes.Equal(k.Marshal(), public.Marshal()) {
				return nil, errors.New("wrong key")
			}
			if mode == "key_password" {
				return nil, &ssh.PartialSuccessError{Next: ssh.ServerAuthCallbacks{PasswordCallback: pass}}
			}
			return nil, nil
		}
	}
	sc.AddHostKey(key)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &testSSH{listener: l, key: key, reverse: true, keepalives: make(chan struct{}, 100), directTargets: make(chan string, 100)}
	t.Cleanup(func() {
		l.Close()
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, c := range s.connections {
			c.Close()
		}
	})
	go func() {
		for {
			raw, err := l.Accept()
			if err != nil {
				return
			}
			go s.serve(raw, sc)
		}
	}()
	return s
}

type forwardRequest struct {
	Host string
	Port uint32
}
type directRequest struct {
	Host       string
	Port       uint32
	Origin     string
	OriginPort uint32
}

func (s *testSSH) serve(raw net.Conn, sc *ssh.ServerConfig) {
	c, channels, requests, err := ssh.NewServerConn(raw, sc)
	if err != nil {
		raw.Close()
		return
	}
	s.mu.Lock()
	s.connections = append(s.connections, c)
	s.mu.Unlock()
	var mu sync.Mutex
	listeners := map[string]net.Listener{}
	defer func() {
		mu.Lock()
		for _, l := range listeners {
			l.Close()
		}
		mu.Unlock()
		c.Close()
	}()
	go func() {
		for ch := range channels {
			if ch.ChannelType() != "direct-tcpip" {
				ch.Reject(ssh.UnknownChannelType, "unsupported")
				continue
			}
			var d directRequest
			if ssh.Unmarshal(ch.ExtraData(), &d) != nil {
				ch.Reject(ssh.Prohibited, "bad request")
				continue
			}
			select {
			case s.directTargets <- config.Address(d.Host, int(d.Port)):
			default:
			}
			target, err := net.Dial("tcp", config.Address(d.Host, int(d.Port)))
			if err != nil {
				ch.Reject(ssh.ConnectionFailed, err.Error())
				continue
			}
			stream, req, err := ch.Accept()
			if err != nil {
				target.Close()
				continue
			}
			go ssh.DiscardRequests(req)
			go testBridge(stream, target)
		}
	}()
	for req := range requests {
		switch req.Type {
		case "tcpip-forward":
			var d forwardRequest
			ssh.Unmarshal(req.Payload, &d)
			address := config.Address(d.Host, int(d.Port))
			l, e := net.Listen("tcp", address)
			if e != nil {
				req.Reply(false, nil)
				continue
			}
			mu.Lock()
			listeners[address] = l
			mu.Unlock()
			req.Reply(true, nil)
			go func() {
				for {
					conn, e := l.Accept()
					if e != nil {
						return
					}
					go func() {
						origin := conn.RemoteAddr().(*net.TCPAddr)
						stream, r, e := c.OpenChannel("forwarded-tcpip", ssh.Marshal(directRequest{d.Host, d.Port, origin.IP.String(), uint32(origin.Port)}))
						if e != nil {
							conn.Close()
							return
						}
						go ssh.DiscardRequests(r)
						testBridge(stream, conn)
					}()
				}
			}()
		case "cancel-tcpip-forward":
			var d forwardRequest
			ssh.Unmarshal(req.Payload, &d)
			address := config.Address(d.Host, int(d.Port))
			mu.Lock()
			l := listeners[address]
			delete(listeners, address)
			mu.Unlock()
			if l != nil {
				l.Close()
			}
			req.Reply(l != nil, nil)
		case "keepalive@openssh.com":
			s.mu.Lock()
			ignore := s.ignoreKeepalive
			s.mu.Unlock()
			select {
			case s.keepalives <- struct{}{}:
			default:
			}
			if !ignore {
				req.Reply(false, nil) // Even a rejected keepalive proves the peer is alive.
			}
		default:
			req.Reply(false, nil)
		}
	}
}
func testBridge(a ssh.Channel, b net.Conn) {
	defer a.Close()
	defer b.Close()
	done := make(chan struct{})
	go func() { io.Copy(a, b); a.CloseWrite(); close(done) }()
	io.Copy(b, a)
	if tcp, ok := b.(*net.TCPConn); ok {
		tcp.CloseWrite()
	}
	<-done
}
func echoServer(t *testing.T) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, e := l.Accept()
			if e != nil {
				return
			}
			go func() { defer c.Close(); io.Copy(c, c) }()
		}
	}()
	return l
}
func portOf(l net.Listener) int { return l.Addr().(*net.TCPAddr).Port }
func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := portOf(l)
	l.Close()
	return p
}
func serverConfig(s *testSSH) config.Server {
	host, port, _ := net.SplitHostPort(s.listener.Addr().String())
	p, _ := strconv.Atoi(port)
	return config.Server{ID: "s", Name: "Integration", Host: host, Port: p, Username: "test", Auth: config.Auth{Mode: "password"}}
}
func await(t *testing.T, ch <-chan Snapshot, predicate func(Snapshot) bool) Snapshot {
	t.Helper()
	timer := time.NewTimer(6 * time.Second)
	defer timer.Stop()
	var last Snapshot
	for {
		select {
		case x := <-ch:
			last = x
			if predicate(x) {
				return x
			}
		case <-timer.C:
			t.Fatalf("timeout, last snapshot: %+v", last)
			return last
		}
	}
}
func roundTrip(t *testing.T, addr string) {
	t.Helper()
	c, e := net.DialTimeout("tcp", addr, time.Second)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(time.Second))
	data := []byte("Tunely real SSH stream\x00\xff")
	if _, e = c.Write(data); e != nil {
		t.Fatal(e)
	}
	got := make([]byte, len(data))
	if _, e = io.ReadFull(c, got); e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(data, got) {
		t.Fatalf("bad echo %q", got)
	}
}
func TestForwardsLifecycle(t *testing.T) {
	sshServer := newTestSSH(t, "password", nil)
	target := echoServer(t)
	cfg := serverConfig(sshServer)
	local := config.Forward{ID: "local", Name: "Local", Type: "local", ListenHost: "127.0.0.1", ListenPort: freePort(t), TargetHost: "127.0.0.1", TargetPort: portOf(target), Enabled: true}
	remote := local
	remote.ID = "remote"
	remote.Name = "Remote"
	remote.Type = "remote"
	remote.ListenPort = freePort(t)
	cfg.Forwards = []config.Forward{local, remote}
	events := make(chan Snapshot, 1000)
	s := NewSession(cfg, Credentials{Password: "demo-password"}, ssh.FixedHostKey(sshServer.key.PublicKey()), func(x Snapshot) { events <- x })
	s.Start()
	t.Cleanup(func() { s.Stop(); <-s.Done() })
	await(t, events, func(x Snapshot) bool {
		return x.Rules[local.ID].State == "Running" && x.Rules[remote.ID].State == "Running"
	})
	roundTrip(t, local.ListenAddress())
	roundTrip(t, remote.ListenAddress())
	active, err := net.Dial("tcp", local.ListenAddress())
	if err != nil {
		t.Fatal(err)
	}
	defer active.Close()
	local.Enabled = false
	s.SetForward(local)
	await(t, events, func(x Snapshot) bool { return x.Rules[local.ID].State == "Off" })
	// Wait for the old worker to finish closing its listener and active streams.
	deadline := time.Now().Add(2 * time.Second)
	for {
		l, e := net.Listen("tcp", local.ListenAddress())
		if e == nil {
			l.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("local port was not released")
		}
		time.Sleep(5 * time.Millisecond)
	}
	active.SetReadDeadline(time.Now().Add(time.Second))
	if _, err = active.Read(make([]byte, 1)); err == nil {
		t.Fatal("disabled rule kept stream open")
	}
	roundTrip(t, remote.ListenAddress())
	// Rapid toggles must serialize cleanup, then resume with one listener.
	for i := 0; i < 10; i++ {
		local.Enabled = true
		s.SetForward(local)
		local.Enabled = false
		s.SetForward(local)
	}
	local.Enabled = true
	s.SetForward(local)
	await(t, events, func(x Snapshot) bool { return x.Rules[local.ID].State == "Running" })
	roundTrip(t, local.ListenAddress())
	remote.Enabled = false
	s.SetForward(remote)
	await(t, events, func(x Snapshot) bool { return x.Rules[remote.ID].State == "Off" })
	roundTrip(t, local.ListenAddress())
	// An unexpected transport loss restores enabled rules, leaving disabled rules off.
	sshServer.mu.Lock()
	for _, c := range sshServer.connections {
		c.Close()
	}
	sshServer.mu.Unlock()
	await(t, events, func(x Snapshot) bool { return x.State == "Reconnecting" })
	await(t, events, func(x Snapshot) bool {
		return x.State == "Connected" && x.Rules[local.ID].State == "Running" && x.Rules[remote.ID].State == "Off"
	})
	roundTrip(t, local.ListenAddress())
	// A target failure is attached to the rule without destroying its listener.
	broken := local
	broken.TargetPort = freePort(t)
	s.SetForward(broken)
	await(t, events, func(x Snapshot) bool { return x.Rules[local.ID].State == "Running" && x.Rules[local.ID].Error == "" })
	probe, e := net.DialTimeout("tcp", local.ListenAddress(), time.Second)
	if e != nil {
		t.Fatal(e)
	}
	probe.SetDeadline(time.Now().Add(time.Second))
	probe.Read(make([]byte, 1))
	probe.Close()
	await(t, events, func(x Snapshot) bool { return x.Rules[local.ID].State == "Running" && x.Rules[local.ID].Error != "" })
	s.Stop()
	select {
	case <-s.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("session did not stop")
	}
	for _, f := range []config.Forward{local, remote} {
		l, e := net.Listen("tcp", f.ListenAddress())
		if e != nil {
			t.Fatalf("port not released: %v", e)
		}
		l.Close()
	}
}
func TestAuthenticationAndHostKeys(t *testing.T) {
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := ssh.NewSignerFromKey(key)
	for _, mode := range []string{"password", "key", "key_password"} {
		t.Run(mode, func(t *testing.T) {
			server := newTestSSH(t, mode, signer.PublicKey())
			cfg := serverConfig(server)
			cfg.Auth.Mode = mode
			cred := Credentials{Password: "demo-password", Passphrase: "key-passphrase"}
			if mode != "password" {
				block, e := ssh.MarshalPrivateKeyWithPassphrase(key, "integration", []byte(cred.Passphrase))
				if e != nil {
					t.Fatal(e)
				}
				cfg.Auth.PrivateKeyPath = filepath.Join(t.TempDir(), "id_ed25519")
				os.WriteFile(cfg.Auth.PrivateKeyPath, pem.EncodeToMemory(block), 0600)
			}
			hosts := &HostKeys{Path: filepath.Join(t.TempDir(), "known_hosts")}
			err := Test(context.Background(), cfg, cred, hosts.Check)
			var unknown *UnknownHost
			if !errors.As(err, &unknown) {
				t.Fatalf("expected unknown host: %v", err)
			}
			if err = hosts.Trust(unknown); err != nil {
				t.Fatal(err)
			}
			if err = Test(context.Background(), cfg, cred, hosts.Check); err != nil {
				t.Fatal(err)
			}
			if mode != "key" {
				bad := cred
				bad.Password = "wrong"
				if Test(context.Background(), cfg, bad, hosts.Check) == nil {
					t.Fatal("wrong password accepted")
				}
			}
			_, otherKey, _ := ed25519.GenerateKey(rand.Reader)
			other, _ := ssh.NewSignerFromKey(otherKey)
			if hosts.Check(cfg.Address(), server.listener.Addr(), other.PublicKey()) == nil {
				t.Fatal("changed host key accepted")
			}
		})
	}
}
func TestConflictAndHandshakeCancellation(t *testing.T) {
	sshServer := newTestSSH(t, "password", nil)
	occupied := echoServer(t)
	cfg := serverConfig(sshServer)
	f := config.Forward{ID: "occupied", Name: "Occupied", Type: "local", ListenHost: "127.0.0.1", ListenPort: portOf(occupied), TargetHost: "127.0.0.1", TargetPort: 80, Enabled: true}
	cfg.Forwards = []config.Forward{f}
	events := make(chan Snapshot, 100)
	s := NewSession(cfg, Credentials{Password: "demo-password"}, ssh.FixedHostKey(sshServer.key.PublicKey()), func(x Snapshot) { events <- x })
	s.Start()
	defer s.Stop()
	snap := await(t, events, func(x Snapshot) bool { return x.Rules[f.ID].State == "Failed" })
	if snap.State != "Connected" {
		t.Fatal("one listener failure disconnected SSH")
	}
	s.Stop()
	<-s.Done()
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	accepted := make(chan struct{})
	go func() {
		c, e := silent.Accept()
		if e == nil {
			close(accepted)
			defer c.Close()
			io.Copy(io.Discard, c)
		}
	}()
	cfg.Port = portOf(silent)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- Test(ctx, cfg, Credentials{Password: "demo-password"}, ssh.FixedHostKey(sshServer.key.PublicKey()))
	}()
	select {
	case <-accepted:
	case <-time.After(time.Second):
		t.Fatal("connection did not start")
	}
	cancel()
	select {
	case e := <-done:
		if e == nil {
			t.Fatal("canceled connection succeeded")
		}
	case <-time.After(time.Second):
		t.Fatal("handshake cancellation hung")
	}
}
func TestFailureSnapshotSurvivesWorkerExit(t *testing.T) {
	cfg := config.Server{ID: "failure", Name: "Failure", Host: "127.0.0.1", Port: freePort(t), Username: "test", Auth: config.Auth{Mode: "password"}}
	ch := make(chan Snapshot, 10)
	s := NewSession(cfg, Credentials{Password: "demo"}, func(string, net.Addr, ssh.PublicKey) error { return fmt.Errorf("not reached") }, func(x Snapshot) { ch <- x })
	s.Start()
	<-s.Done()
	close(ch)
	var last Snapshot
	for x := range ch {
		last = x
	}
	if last.State != "Failed" || last.Error == "" {
		t.Fatalf("failure disappeared: %+v", last)
	}
}
