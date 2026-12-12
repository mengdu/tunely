package tunnel

import (
	"bytes"
	"context"
	"io"
	"net"
	"testing"
	"time"
	"tunely/internal/config"

	"golang.org/x/crypto/ssh"
	"golang.org/x/net/proxy"
)

func socksGreeting(t *testing.T, conn net.Conn) {
	t.Helper()
	if _, err := conn.Write([]byte{5, 1, 0}); err != nil {
		t.Fatal(err)
	}
	var reply [2]byte
	if _, err := io.ReadFull(conn, reply[:]); err != nil || reply != [2]byte{5, 0} {
		t.Fatalf("SOCKS5 negotiation failed: %v, %v", reply, err)
	}
}

func TestSOCKS5Requests(t *testing.T) {
	ipv6 := append([]byte{5, 1, 0, 4}, net.ParseIP("::1").To16()...)
	ipv6 = append(ipv6, 1, 187)
	domain := append([]byte{5, 1, 0, 3, 9}, []byte("localhost")...)
	domain = append(domain, 0, 80)
	for _, tc := range []struct {
		name    string
		request []byte
		target  string
		status  byte
	}{
		{"IPv4", []byte{5, 1, 0, 1, 127, 0, 0, 1, 0, 80}, "127.0.0.1:80", 0},
		{"domain", domain, "localhost:80", 0},
		{"IPv6", ipv6, "[::1]:443", 0},
		{"BIND", []byte{5, 2, 0, 1}, "", 7},
		{"UDP", []byte{5, 3, 0, 1}, "", 7},
		{"address-type", []byte{5, 1, 0, 9}, "", 8},
		{"reserved-byte", []byte{5, 1, 1, 1}, "", 1},
		{"zero-port", []byte{5, 1, 0, 1, 127, 0, 0, 1, 0, 0}, "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, client := net.Pipe()
			defer client.Close()
			client.SetDeadline(time.Now().Add(2 * time.Second))
			done := make(chan struct {
				target string
				err    error
			}, 1)
			go func() {
				defer server.Close()
				target, err := socks5ConnectRequest(server)
				done <- struct {
					target string
					err    error
				}{target, err}
			}()
			socksGreeting(t, client)
			if _, err := client.Write(tc.request); err != nil {
				t.Fatal(err)
			}
			if tc.status != 0 {
				var reply [10]byte
				if _, err := io.ReadFull(client, reply[:]); err != nil || reply[0] != 5 || reply[1] != tc.status {
					t.Fatalf("incorrect failure reply: %v, %v", reply, err)
				}
			}
			result := <-done
			if result.target != tc.target || (result.err == nil) != (tc.status == 0) {
				t.Fatalf("unexpected SOCKS5 request result: %+v", result)
			}
		})
	}
}

func TestSOCKS5PipelinedPayloadAndAuth(t *testing.T) {
	server, client := net.Pipe()
	defer client.Close()
	client.SetDeadline(time.Now().Add(2 * time.Second))
	payload := []byte("pipelined payload\x00\xff")
	done := make(chan error, 1)
	go func() {
		defer server.Close()
		_, err := socks5ConnectRequest(server)
		if err == nil {
			got := make([]byte, len(payload))
			_, err = io.ReadFull(server, got)
			if err == nil && !bytes.Equal(got, payload) {
				err = io.ErrUnexpectedEOF
			}
		}
		done <- err
	}()
	socksGreeting(t, client)
	request := []byte{5, 1, 0, 1, 127, 0, 0, 1, 0, 80}
	if _, err := client.Write(append(request, payload...)); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("SOCKS5 parser consumed the payload: %v", err)
	}
	server, authClient := net.Pipe()
	defer authClient.Close()
	authClient.SetDeadline(time.Now().Add(2 * time.Second))
	go func() { defer server.Close(); _, err := socks5ConnectRequest(server); done <- err }()
	if _, err := authClient.Write([]byte{5, 1, 2}); err != nil {
		t.Fatal(err)
	}
	var reply [2]byte
	if _, err := io.ReadFull(authClient, reply[:]); err != nil || reply != [2]byte{5, 255} {
		t.Fatalf("unsupported authentication was accepted: %v, %v", reply, err)
	}
	if err := <-done; err == nil {
		t.Fatal("authentication-only client did not fail")
	}
}

func TestDynamicForwardLifecycle(t *testing.T) {
	server := newTestSSH(t, "password", nil)
	target := echoServer(t)
	cfg := serverConfig(server)
	cfg.SSH.ExitOnForwardFailure = true
	f := config.Forward{ID: "socks", Name: "SOCKS5", Type: "dynamic", ListenHost: "127.0.0.1", ListenPort: freePort(t), Enabled: true}
	cfg.Forwards = []config.Forward{f}
	events := make(chan Snapshot, 1000)
	s := NewSession(cfg, Credentials{Password: "demo-password"}, ssh.FixedHostKey(server.key.PublicKey()), func(x Snapshot) { events <- x })
	s.Start()
	t.Cleanup(func() { s.Stop(); <-s.Done() })
	await(t, events, func(x Snapshot) bool { return x.State == "Connected" && x.Rules[f.ID].State == "Running" })
	dialer, err := proxy.SOCKS5("tcp", f.ListenAddress(), nil, &net.Dialer{})
	if err != nil {
		t.Fatal(err)
	}
	dial := func(address string) (net.Conn, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return dialer.(proxy.ContextDialer).DialContext(ctx, "tcp", address)
	}
	address := config.Address("localhost", portOf(target))
	conn, err := dial(address)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if got := <-server.directTargets; got != address {
		t.Fatalf("destination DNS was resolved before SSH: %s", got)
	}
	s.mu.Lock()
	sent, received := s.rules[f.ID].traffic.sent.Load(), s.rules[f.ID].traffic.received.Load()
	s.mu.Unlock()
	if sent != 0 || received != 0 {
		t.Fatal("SOCKS negotiation counted as payload traffic")
	}
	payload := []byte("SOCKS5 through SSH\x00\xff")
	transfer := func(conn net.Conn) {
		t.Helper()
		conn.SetDeadline(time.Now().Add(2 * time.Second))
		if _, err := conn.Write(payload); err != nil {
			t.Fatal(err)
		}
		got := make([]byte, len(payload))
		if _, err := io.ReadFull(conn, got); err != nil || !bytes.Equal(got, payload) {
			t.Fatalf("dynamic forwarding corrupted data: %v", err)
		}
	}
	transfer(conn)
	conn.Close()
	await(t, events, func(x Snapshot) bool {
		stats := x.Rules[f.ID].Traffic
		return stats.SentBytes == uint64(len(payload)) && stats.ReceivedBytes == uint64(len(payload))
	})
	if conn, err := dial(config.Address("127.0.0.1", freePort(t))); err == nil {
		conn.Close()
		t.Fatal("SOCKS5 reported a successful connection to an unavailable target")
	}
	snap := await(t, events, func(x Snapshot) bool { return x.Rules[f.ID].Error != "" })
	if snap.State != "Connected" || snap.Rules[f.ID].State != "Running" {
		t.Fatal("one failed SOCKS destination stopped the listener")
	}
	active, err := dial(target.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer active.Close()
	stalled, err := net.Dial("tcp", f.ListenAddress())
	if err != nil {
		t.Fatal(err)
	}
	defer stalled.Close()
	stalled.Write([]byte{5, 1}) // Incomplete greeting must be canceled on disable.
	f.Enabled = false
	s.SetForward(f)
	await(t, events, func(x Snapshot) bool { return x.Rules[f.ID].State == "Off" })
	for _, conn := range []net.Conn{active, stalled} {
		conn.SetReadDeadline(time.Now().Add(time.Second))
		if _, err := conn.Read(make([]byte, 1)); err == nil {
			t.Fatal("disabled dynamic forward kept a connection open")
		} else if timeout, ok := err.(net.Error); ok && timeout.Timeout() {
			t.Fatal("disable did not cancel an active stream or incomplete handshake")
		}
	}
	f.Enabled = true
	s.SetForward(f)
	await(t, events, func(x Snapshot) bool { return x.Rules[f.ID].State == "Running" })
	server.mu.Lock()
	for _, conn := range server.connections {
		conn.Close()
	}
	server.mu.Unlock()
	await(t, events, func(x Snapshot) bool { return x.State == "Reconnecting" })
	await(t, events, func(x Snapshot) bool { return x.State == "Connected" && x.Rules[f.ID].State == "Running" })
	conn, err = dial(address)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	transfer(conn)
	conn.Close()
	await(t, events, func(x Snapshot) bool {
		stats := x.Rules[f.ID].Traffic
		return stats.SentBytes == uint64(2*len(payload)) && stats.ReceivedBytes == uint64(2*len(payload))
	})
	s.Stop()
	select {
	case <-s.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("dynamic forward failed to stop")
	}
	listener, err := net.Listen("tcp", f.ListenAddress())
	if err != nil {
		t.Fatalf("dynamic listener port was not released: %v", err)
	}
	listener.Close()
}
