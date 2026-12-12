package tunnel

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
	"tunely/internal/config"

	"golang.org/x/crypto/ssh"
)

// This SOCKS5 server is independent of the client library and runs entirely
// in Go, so proxy coverage also runs on Windows without external executables.
type testSOCKS5 struct {
	address          string
	targets          chan string
	accepted, closed chan struct{}
}

func newTestSOCKS5(t *testing.T, mode, destination string) *testSOCKS5 {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	server := &testSOCKS5{address: listener.Addr().String(), targets: make(chan string, 10), accepted: make(chan struct{}, 10), closed: make(chan struct{}, 10)}
	var workers sync.WaitGroup
	workers.Add(1)
	t.Cleanup(func() { cancel(); listener.Close(); workers.Wait() })
	go func() {
		defer workers.Done()
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			workers.Add(1)
			go func() {
				defer workers.Done()
				defer func() { conn.Close(); server.closed <- struct{}{} }()
				stop := context.AfterFunc(ctx, func() { conn.Close() })
				defer stop()
				server.accepted <- struct{}{}
				server.serve(conn, mode, destination)
			}()
		}
	}()
	return server
}

func (s *testSOCKS5) serve(conn net.Conn, mode, destination string) error {
	if mode == "silent" {
		_, err := io.Copy(io.Discard, conn)
		return err
	}
	var header [4]byte
	if _, err := io.ReadFull(conn, header[:2]); err != nil {
		return err
	}
	if header[0] != 5 {
		return fmt.Errorf("invalid SOCKS version")
	}
	methods := make([]byte, header[1])
	if _, err := io.ReadFull(conn, methods); err != nil {
		return err
	}
	if mode == "reject" {
		_, err := conn.Write([]byte{5, 255})
		return err
	}
	if mode == "auth" {
		if !strings.ContainsRune(string(methods), 2) {
			_, err := conn.Write([]byte{5, 255})
			return err
		}
		if _, err := conn.Write([]byte{5, 2}); err != nil {
			return err
		}
		if _, err := io.ReadFull(conn, header[:2]); err != nil {
			return err
		}
		if header[0] != 1 {
			return fmt.Errorf("expected username/password authentication")
		}
		username := make([]byte, header[1])
		if _, err := io.ReadFull(conn, username); err != nil {
			return err
		}
		if _, err := io.ReadFull(conn, header[:1]); err != nil {
			return err
		}
		password := make([]byte, header[0])
		if _, err := io.ReadFull(conn, password); err != nil {
			return err
		}
		if string(username) != "admin" || string(password) != "123456" {
			_, err := conn.Write([]byte{1, 1})
			return err
		}
		if _, err := conn.Write([]byte{1, 0}); err != nil {
			return err
		}
	} else {
		if _, err := conn.Write([]byte{5, 0}); err != nil {
			return err
		}
	}
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		return err
	}
	if header[0] != 5 || header[1] != 1 {
		return fmt.Errorf("expected SOCKS5 CONNECT")
	}
	var host string
	switch header[3] {
	case 1, 4:
		length := 4
		if header[3] == 4 {
			length = 16
		}
		ip := make([]byte, length)
		if _, err := io.ReadFull(conn, ip); err != nil {
			return err
		}
		host = net.IP(ip).String()
	case 3:
		if _, err := io.ReadFull(conn, header[:1]); err != nil {
			return err
		}
		name := make([]byte, header[0])
		if _, err := io.ReadFull(conn, name); err != nil {
			return err
		}
		host = string(name)
	default:
		return fmt.Errorf("invalid SOCKS address type")
	}
	if _, err := io.ReadFull(conn, header[:2]); err != nil {
		return err
	}
	s.targets <- config.Address(host, int(binary.BigEndian.Uint16(header[:2])))
	if mode == "ssh-silent" {
		if _, err := conn.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0}); err != nil {
			return err
		}
		_, err := io.Copy(io.Discard, conn)
		return err
	}
	remote, err := net.DialTimeout("tcp", destination, time.Second)
	if err != nil {
		return err
	}
	defer remote.Close()
	if _, err := conn.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0}); err != nil {
		return err
	}
	copied := make(chan struct{})
	go func() { io.Copy(remote, conn); remote.Close(); close(copied) }()
	io.Copy(conn, remote)
	conn.Close()
	<-copied
	return nil
}

func TestSOCKS5UsernamePassword(t *testing.T) {
	server := newTestSSH(t, "password", nil)
	proxy := newTestSOCKS5(t, "auth", server.listener.Addr().String())
	cfg := serverConfig(server)
	cfg.SSH.SOCKS5Address = proxy.address
	cfg.SSH.SOCKS5Username = "admin"
	cred := Credentials{Password: "demo-password", SOCKS5Password: "123456"}
	if err := Test(context.Background(), cfg, cred, ssh.FixedHostKey(server.key.PublicKey())); err != nil {
		t.Fatalf("authenticated SOCKS5 connection failed: %v", err)
	}
	for _, password := range []string{"wrong-secret", ""} {
		bad := cred
		bad.SOCKS5Password = password
		err := Test(context.Background(), cfg, bad, ssh.FixedHostKey(server.key.PublicKey()))
		if err == nil {
			t.Fatal("SOCKS5 accepted invalid credentials")
		}
		if strings.Contains(err.Error(), "123456") || strings.Contains(err.Error(), "wrong-secret") {
			t.Fatal("SOCKS5 error leaked a password")
		}
	}
	server.mu.Lock()
	defer server.mu.Unlock()
	if len(server.connections) != 1 {
		t.Fatal("failed SOCKS5 authentication bypassed the proxy")
	}
}

func TestSOCKS5Transport(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "bastion.invalid", "::1"} {
		t.Run(host, func(t *testing.T) {
			server := newTestSSH(t, "password", nil)
			proxy := newTestSOCKS5(t, "forward", server.listener.Addr().String())
			cfg := serverConfig(server)
			cfg.Host = host
			cfg.SSH.SOCKS5Address = proxy.address
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			client, err := Dial(ctx, cfg, Credentials{Password: "demo-password"}, ssh.FixedHostKey(server.key.PublicKey()))
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			cancel()
			if _, _, err := client.SendRequest("probe", true, nil); err != nil {
				t.Fatalf("proxy connection died after setup: %v", err)
			}
			if target := <-proxy.targets; target != cfg.Address() {
				t.Fatalf("wrong proxy destination: %s", target)
			}
			target := echoServer(t)
			stream, err := client.Dial("tcp", target.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer stream.Close()
			data := "proxied SSH"
			if _, err := stream.Write([]byte(data)); err != nil {
				t.Fatal(err)
			}
			got := make([]byte, len(data))
			if _, err := io.ReadFull(stream, got); err != nil || string(got) != data {
				t.Fatalf("proxy stream failed: %q, %v", got, err)
			}
			client.Close()
			select {
			case <-proxy.closed:
			case <-time.After(time.Second):
				t.Fatal("proxy connection leaked after close")
			}
			rejectHost := func(string, net.Addr, ssh.PublicKey) error { return fmt.Errorf("host-key-rejected") }
			if err := Test(context.Background(), cfg, Credentials{Password: "demo-password"}, rejectHost); err == nil || !strings.Contains(err.Error(), "host-key-rejected") {
				t.Fatalf("proxy bypassed host key verification: %v", err)
			}
		})
	}
}

func TestSOCKS5TimeoutAndCancellation(t *testing.T) {
	for _, mode := range []string{"silent", "ssh-silent"} {
		t.Run(mode, func(t *testing.T) {
			server := newTestSSH(t, "password", nil)
			proxy := newTestSOCKS5(t, mode, "")
			cfg := serverConfig(server)
			cfg.SSH.SOCKS5Address = proxy.address
			cfg.SSH.ConnectTimeout = 1
			started := time.Now()
			if err := Test(context.Background(), cfg, Credentials{Password: "demo-password"}, ssh.FixedHostKey(server.key.PublicKey())); err == nil {
				t.Fatal("proxy ignored ConnectTimeout")
			}
			if elapsed := time.Since(started); elapsed < 800*time.Millisecond || elapsed > 3*time.Second {
				t.Fatalf("proxy timeout did not follow ConnectTimeout: %v", elapsed)
			}
			<-proxy.accepted
			select {
			case <-proxy.closed:
			case <-time.After(time.Second):
				t.Fatal("timeout leaked the proxy socket")
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				done <- Test(ctx, cfg, Credentials{Password: "demo-password"}, ssh.FixedHostKey(server.key.PublicKey()))
			}()
			select {
			case <-proxy.accepted:
			case <-time.After(time.Second):
				t.Fatal("proxy connection did not start")
			}
			cancel()
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("canceled proxy connection succeeded")
				}
			case <-time.After(time.Second):
				t.Fatal("proxy cancellation hung")
			}
			select {
			case <-proxy.closed:
			case <-time.After(time.Second):
				t.Fatal("cancellation leaked the proxy socket")
			}
		})
	}
}

func TestSOCKS5FailureDoesNotConnectDirectly(t *testing.T) {
	server := newTestSSH(t, "password", nil)
	proxy := newTestSOCKS5(t, "reject", "")
	cfg := serverConfig(server)
	cfg.SSH.SOCKS5Address = proxy.address
	err := Test(context.Background(), cfg, Credentials{Password: "demo-password"}, ssh.FixedHostKey(server.key.PublicKey()))
	if err == nil || !strings.Contains(err.Error(), "SOCKS5 proxy") {
		t.Fatalf("proxy rejection was lost or bypassed: %v", err)
	}
	server.mu.Lock()
	defer server.mu.Unlock()
	if len(server.connections) != 0 {
		t.Fatal("failed proxy fell back to a direct SSH connection")
	}
}

func TestConfiguredKeepalive(t *testing.T) {
	server := newTestSSH(t, "password", nil)
	cfg := serverConfig(server)
	interval := 1
	cfg.SSH.ServerAliveInterval = &interval
	client, err := Dial(context.Background(), cfg, Credentials{Password: "demo-password"}, ssh.FixedHostKey(server.key.PublicKey()))
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-server.keepalives:
	case <-time.After(2 * time.Second):
		t.Fatal("configured keepalive interval was ignored")
	}
	if _, _, err := client.SendRequest("probe", true, nil); err != nil {
		t.Fatalf("rejected keepalive disconnected a live server: %v", err)
	}
	client.Close()
	// Zero explicitly disables keepalive rather than restoring the default.
	interval = 0
	client, err = Dial(context.Background(), cfg, Credentials{Password: "demo-password"}, ssh.FixedHostKey(server.key.PublicKey()))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	select {
	case <-server.keepalives:
		t.Fatal("zero interval did not disable keepalive")
	case <-time.After(1100 * time.Millisecond):
	}
}

func TestKeepaliveUnresponsivePeer(t *testing.T) {
	server := newTestSSH(t, "password", nil)
	server.mu.Lock()
	server.ignoreKeepalive = true
	server.mu.Unlock()
	raw, err := net.Dial("tcp", server.listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	conn := newActivityConn(raw)
	c, channels, requests, err := ssh.NewClientConn(conn, server.listener.Addr().String(), &ssh.ClientConfig{User: "test", Auth: []ssh.AuthMethod{ssh.Password("demo-password")}, HostKeyCallback: ssh.FixedHostKey(server.key.PublicKey())})
	if err != nil {
		t.Fatal(err)
	}
	client := ssh.NewClient(c, channels, requests)
	defer client.Close()
	go keepAlive(client, conn, 40*time.Millisecond, 3)
	select {
	case <-server.keepalives:
	case <-time.After(time.Second):
		t.Fatal("keepalive probe not sent")
	}
	done := make(chan struct{})
	go func() { client.Wait(); close(done) }()
	select {
	case <-done:
		t.Fatal("peer disconnected before count limit")
	case <-time.After(50 * time.Millisecond):
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("unresponsive peer was not disconnected")
	}
}

func TestExitOnForwardFailure(t *testing.T) {
	for _, direction := range []string{"local", "remote", "dynamic"} {
		t.Run(direction, func(t *testing.T) {
			server := newTestSSH(t, "password", nil)
			occupied := echoServer(t)
			cfg := serverConfig(server)
			cfg.SSH.ExitOnForwardFailure = true
			f := config.Forward{ID: "occupied", Name: "Occupied", Type: direction, ListenHost: "127.0.0.1", ListenPort: portOf(occupied), TargetHost: "127.0.0.1", TargetPort: 80, Enabled: true}
			cfg.Forwards = []config.Forward{f}
			events := make(chan Snapshot, 100)
			s := NewSession(cfg, Credentials{Password: "demo-password"}, ssh.FixedHostKey(server.key.PublicKey()), func(x Snapshot) { events <- x })
			s.Start()
			defer s.Stop()
			await(t, events, func(x Snapshot) bool { return x.State == "Failed" && x.Rules[f.ID].State == "Failed" })
			select {
			case <-s.Done():
			case <-time.After(3 * time.Second):
				t.Fatal("forward failure did not stop the session")
			}
			close(events)
			for event := range events {
				if event.State != "Failed" || event.Error == "" {
					t.Fatalf("forward failure was lost or reconnected: %+v", event)
				}
			}
		})
	}
}
