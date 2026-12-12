package tunnel

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"testing"
	"time"
	"tunely/internal/config"

	"golang.org/x/crypto/ssh"
)

func trafficRequest(address string, request, response []byte) error {
	conn, err := net.DialTimeout("tcp", address, 2*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := io.Copy(conn, bytes.NewReader(request)); err != nil {
		return err
	}
	got := make([]byte, len(response))
	if _, err := io.ReadFull(conn, got); err != nil {
		return err
	}
	if !bytes.Equal(got, response) {
		return fmt.Errorf("forwarded response was corrupted")
	}
	return nil
}

func TestForwardTraffic(t *testing.T) {
	server := newTestSSH(t, "password", nil)
	request, response := bytes.Repeat([]byte("q"), 4096), bytes.Repeat([]byte("r"), 12288)
	target, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { target.Close() })
	go func() {
		for {
			conn, err := target.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(3 * time.Second))
				got := make([]byte, len(request))
				if _, err := io.ReadFull(conn, got); err == nil && bytes.Equal(got, request) {
					io.Copy(conn, bytes.NewReader(response))
				}
			}()
		}
	}()
	cfg := serverConfig(server)
	local := config.Forward{ID: "local", Name: "Local traffic", Type: "local", ListenHost: "127.0.0.1", ListenPort: freePort(t), TargetHost: "127.0.0.1", TargetPort: portOf(target), Enabled: true}
	remote := local
	remote.ID, remote.Name, remote.Type, remote.ListenPort = "remote", "Remote traffic", "remote", freePort(t)
	cfg.Forwards = []config.Forward{local, remote}
	events := make(chan Snapshot, 1000)
	s := NewSession(cfg, Credentials{Password: "demo-password"}, ssh.FixedHostKey(server.key.PublicKey()), func(x Snapshot) { events <- x })
	s.Start()
	t.Cleanup(func() { s.Stop(); <-s.Done() })
	await(t, events, func(x Snapshot) bool {
		return x.Rules[local.ID].State == "Running" && x.Rules[remote.ID].State == "Running"
	})
	// Concurrent streams must sum their successful writes exactly once.
	const parallel = 4
	results := make(chan error, parallel)
	for i := 0; i < parallel; i++ {
		go func() { results <- trafficRequest(local.ListenAddress(), request, response) }()
	}
	for i := 0; i < parallel; i++ {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	sent, received := uint64(parallel*len(request)), uint64(parallel*len(response))
	snap := await(t, events, func(x Snapshot) bool {
		stats := x.Rules[local.ID].Traffic
		return stats.SentBytes == sent && stats.ReceivedBytes == received
	})
	stats := snap.Rules[local.ID].Traffic
	if stats.LastActivity.IsZero() || stats.SentPerSecond <= 0 && stats.ReceivedPerSecond <= 0 || snap.Event != "" {
		t.Fatalf("missing live traffic sample or sample logged as event: %+v", snap)
	}
	if snap.Rules[remote.ID].Traffic.SentBytes != 0 || snap.Rules[remote.ID].Traffic.ReceivedBytes != 0 {
		t.Fatal("traffic leaked between rules")
	}
	await(t, events, func(x Snapshot) bool {
		stats := x.Rules[local.ID].Traffic
		return stats.SentBytes == sent && stats.ReceivedBytes == received && stats.SentPerSecond == 0 && stats.ReceivedPerSecond == 0
	})
	select {
	case extra := <-events:
		t.Fatalf("idle traffic kept publishing snapshots: %+v", extra)
	case <-time.After(3 * trafficUpdateInterval):
	}
	local.Enabled = false
	s.SetForward(local)
	snap = await(t, events, func(x Snapshot) bool { return x.Rules[local.ID].State == "Off" })
	if snap.Rules[local.ID].Traffic.SentBytes != sent || snap.Rules[local.ID].Traffic.ReceivedBytes != received {
		t.Fatal("toggle discarded traffic totals")
	}
	local.Enabled = true
	s.SetForward(local)
	await(t, events, func(x Snapshot) bool { return x.Rules[local.ID].State == "Running" })
	if err := trafficRequest(local.ListenAddress(), request, response); err != nil {
		t.Fatal(err)
	}
	sent, received = sent+uint64(len(request)), received+uint64(len(response))
	await(t, events, func(x Snapshot) bool {
		stats := x.Rules[local.ID].Traffic
		return stats.SentBytes == sent && stats.ReceivedBytes == received
	})
	if err := trafficRequest(remote.ListenAddress(), request, response); err != nil {
		t.Fatal(err)
	}
	// Remote requests arrive from SSH; their larger replies go towards SSH.
	snap = await(t, events, func(x Snapshot) bool {
		stats := x.Rules[remote.ID].Traffic
		return stats.SentBytes == uint64(len(response)) && stats.ReceivedBytes == uint64(len(request))
	})
	if snap.Rules[local.ID].Traffic.SentBytes != sent || snap.Rules[local.ID].Traffic.ReceivedBytes != received {
		t.Fatal("remote traffic changed local totals")
	}
	server.mu.Lock()
	for _, conn := range server.connections {
		conn.Close()
	}
	server.mu.Unlock()
	await(t, events, func(x Snapshot) bool { return x.State == "Reconnecting" })
	snap = await(t, events, func(x Snapshot) bool {
		return x.State == "Connected" && x.Rules[local.ID].State == "Running" && x.Rules[remote.ID].State == "Running"
	})
	if snap.Rules[local.ID].Traffic.SentBytes != sent || snap.Rules[remote.ID].Traffic.SentBytes != uint64(len(response)) {
		t.Fatal("automatic reconnect discarded traffic totals")
	}
	if err := trafficRequest(remote.ListenAddress(), request, response); err != nil {
		t.Fatal(err)
	}
	await(t, events, func(x Snapshot) bool {
		stats := x.Rules[remote.ID].Traffic
		return stats.SentBytes == uint64(2*len(response)) && stats.ReceivedBytes == uint64(2*len(request))
	})
}

type partialTrafficWriter struct{}

func (partialTrafficWriter) Write(p []byte) (int, error) { return 3, io.ErrClosedPipe }

func TestTrafficCountsOnlyWrittenBytes(t *testing.T) {
	meter := &trafficMeter{}
	w := trafficWriter{Writer: partialTrafficWriter{}, meter: meter, sent: true}
	n, err := w.Write([]byte("unsent bytes"))
	stats := meter.sample(time.Now(), true)
	if n != 3 || err != io.ErrClosedPipe || stats.SentBytes != 3 || stats.ReceivedBytes != 0 || stats.LastActivity.IsZero() {
		t.Fatalf("failed write counted unforwarded bytes: %+v", stats)
	}
}
