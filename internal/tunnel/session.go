package tunnel

import (
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"strings"
	"sync"
	"time"
	"tunely/internal/config"

	"golang.org/x/crypto/ssh"
)

type RuleState struct {
	State, Error string
	Traffic      TrafficStats
}
type Snapshot struct {
	State, Error string
	Rules        map[string]RuleState
	Host         *UnknownHost
	Event        string
}
type rule struct {
	config   config.Forward
	state    RuleState
	worker   *forwardWorker
	traffic  *trafficMeter
	retiring <-chan struct{}
}
type Session struct {
	workers          sync.WaitGroup
	mu               sync.Mutex
	server           config.Server
	creds            Credentials
	hostKey          ssh.HostKeyCallback
	emit             func(Snapshot)
	ctx              context.Context
	cancel           context.CancelFunc
	client           *ssh.Client
	state, lastError string
	forwardFailure   bool
	rules            map[string]*rule
	done             chan struct{}
}

func NewSession(s config.Server, creds Credentials, hostKey ssh.HostKeyCallback, emit func(Snapshot)) *Session {
	ctx, cancel := context.WithCancel(context.Background())
	x := &Session{server: s, creds: creds, hostKey: hostKey, emit: emit, ctx: ctx, cancel: cancel, state: "Connecting", rules: map[string]*rule{}, done: make(chan struct{})}
	for _, f := range s.Forwards {
		x.rules[f.ID] = &rule{config: f, state: idle(f), traffic: &trafficMeter{}}
	}
	return x
}
func idle(f config.Forward) RuleState {
	if f.Enabled {
		return RuleState{State: "Waiting for connection"}
	}
	return RuleState{State: "Off"}
}
func (s *Session) Start()                { go s.run() }
func (s *Session) Done() <-chan struct{} { return s.done }

// Stop only cancels here; cleanup runs on the connection worker, never on the UI thread.
func (s *Session) Stop() { s.cancel() }
func (s *Session) publishLocked(event string, host *UnknownHost) {
	if s.emit == nil {
		return
	}
	s.sampleTrafficLocked(time.Now())
	s.emitSnapshotLocked(event, host)
}

func (s *Session) sampleTrafficLocked(now time.Time) bool {
	changed := false
	for _, r := range s.rules {
		stats := r.traffic.sample(now, r.state.State == "Running")
		changed = changed || stats != r.state.Traffic
		r.state.Traffic = stats
	}
	return changed
}

func (s *Session) emitSnapshotLocked(event string, host *UnknownHost) {
	snap := Snapshot{State: s.state, Error: s.lastError, Host: host, Event: event, Rules: map[string]RuleState{}}
	for id, r := range s.rules {
		snap.Rules[id] = r.state
	}
	s.emit(snap)
}
func (s *Session) SetForward(f config.Forward) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var previous <-chan struct{}
	meter := &trafficMeter{}
	if old := s.rules[f.ID]; old != nil {
		meter = old.traffic
		previous = old.retiring
		if old.worker != nil {
			old.worker.cancel()
			previous = old.worker.done
		}
	}
	r := &rule{config: f, state: idle(f), traffic: meter, retiring: previous}
	s.rules[f.ID] = r
	if f.Enabled && s.client != nil {
		s.startLocked(r, previous)
	}
	s.publishLocked("Forward settings updated", nil)
}
func (s *Session) RemoveForward(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r := s.rules[id]; r != nil && r.worker != nil {
		r.worker.cancel()
	}
	delete(s.rules, id)
	s.publishLocked("Forward deleted", nil)
}
func (s *Session) startLocked(r *rule, previous <-chan struct{}) {
	if s.ctx.Err() != nil {
		return
	}
	client := s.client
	w := newForwardWorker(s.ctx, client, r.config, r.traffic, func(state, detail string) {
		s.mu.Lock()
		if s.client != client || s.rules[r.config.ID] != r || r.worker == nil || r.worker.ctx.Err() != nil {
			s.mu.Unlock()
			return
		}
		r.state = RuleState{State: state, Error: detail}
		message := r.config.Name + ": " + state
		if detail != "" {
			message += " · " + detail
		}
		terminate := state == "Failed" && s.server.SSH.ExitOnForwardFailure
		if terminate {
			s.forwardFailure = true
			s.state, s.lastError = "Failed", message
		}
		s.publishLocked(message, nil)
		s.mu.Unlock()
		if terminate {
			client.Close()
		}
	})
	r.worker = w
	r.state = RuleState{State: "Starting"}
	s.workers.Add(1)
	go func() {
		defer s.workers.Done()
		if previous != nil {
			<-previous
		}
		if w.ctx.Err() != nil {
			close(w.done)
			return
		}
		w.run()
	}()

}
func (s *Session) run() {
	defer close(s.done)
	defer func() { s.cancel(); s.mu.Lock(); s.client = nil; s.mu.Unlock(); s.workers.Wait() }()
	defer func() {
		s.mu.Lock()
		s.creds = Credentials{}
		if s.ctx.Err() != nil {
			s.state = "Disconnected"
			s.lastError = ""
			s.publishLocked("Disconnected", nil)
		}
		s.mu.Unlock()
	}()
	backoff := time.Second
	established := false
	for {
		if s.ctx.Err() != nil {
			return
		}
		c, err := Dial(s.ctx, s.server, s.creds, s.hostKey)
		if err != nil {
			if s.ctx.Err() != nil {
				return
			}
			var host *UnknownHost
			errors.As(err, &host)
			// Initial failures need user action. Network failures after an established
			// connection keep retrying; host-key and authentication failures stop.
			var networkError net.Error
			recoverable := errors.As(err, &networkError) || errors.Is(err, io.EOF) || strings.Contains(err.Error(), "connection reset")
			if established && recoverable && host == nil {
				s.mu.Lock()
				s.state = "Reconnecting"
				s.lastError = err.Error()
				s.publishLocked("Reconnect failed; retrying", nil)
				s.mu.Unlock()
				if !s.retryDelay(backoff) {
					return
				}
				backoff = min(30*time.Second, backoff*2)
				continue
			}
			s.mu.Lock()
			s.state = "Failed"
			s.lastError = err.Error()
			s.publishLocked("Connection failed", host)
			s.mu.Unlock()
			return
		}
		established = true
		s.mu.Lock()
		s.client = c
		s.state = "Connected"
		s.lastError = ""
		for _, r := range s.rules {
			if r.config.Enabled {
				s.startLocked(r, nil)
			}
		}
		s.publishLocked("SSH connected", nil)
		s.mu.Unlock()
		connectedAt := time.Now()
		stopClose := context.AfterFunc(s.ctx, func() { c.Close() })
		err = s.waitConnection(c)
		stopClose()
		c.Close()
		s.mu.Lock()
		s.client = nil
		forwardFailure := s.forwardFailure
		var workers []*forwardWorker
		for _, r := range s.rules {
			if r.worker != nil {
				r.worker.cancel()
				workers = append(workers, r.worker)
				r.worker = nil
			}
			if !forwardFailure || r.state.State != "Failed" {
				r.state = idle(r.config)
			}
		}
		if forwardFailure {
			s.publishLocked("Disconnected after forward failure", nil)
		} else if s.ctx.Err() == nil {
			s.state = "Reconnecting"
			s.lastError = "SSH connection lost"
			s.publishLocked("Connection lost; reconnecting", nil)
		}
		s.mu.Unlock()
		for _, w := range workers {
			<-w.done
		}
		s.workers.Wait()
		if s.ctx.Err() != nil || forwardFailure {
			return
		}
		if time.Since(connectedAt) > time.Minute {
			backoff = time.Second
		}
		if !s.retryDelay(backoff) {
			return
		}
		// Retry transport failures, but a handshake/auth failure is shown for manual correction.
		if backoff < 30*time.Second {
			backoff = min(30*time.Second, backoff*2)
		}
	}
}

func (s *Session) waitConnection(c *ssh.Client) error {
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	ticker := time.NewTicker(trafficUpdateInterval)
	defer ticker.Stop()
	for {
		select {
		case err := <-done:
			return err
		case <-ticker.C:
			s.mu.Lock()
			if s.emit != nil && s.sampleTrafficLocked(time.Now()) {
				// Traffic samples update the UI without adding connection events.
				s.emitSnapshotLocked("", nil)
			}
			s.mu.Unlock()
		}
	}
}
func (s *Session) retryDelay(delay time.Duration) bool {
	timer := time.NewTimer(delay + time.Duration(rand.Int64N(int64(delay/4))))
	defer timer.Stop()
	select {
	case <-s.ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func keepAlive(c *ssh.Client, conn *activityConn, interval time.Duration, countMax int) {
	timer := time.NewTimer(interval)
	defer timer.Stop()
	var pending <-chan error
	missed := 0
	for {
		select {
		case <-conn.closed:
			return
		case err := <-pending:
			if err != nil {
				c.Close()
				return
			}
			pending, missed = nil, 0
		case <-timer.C:
			idle := time.Since(time.Unix(0, conn.lastRead.Load()))
			if idle < interval {
				missed = 0
				timer.Reset(interval - idle)
				continue
			}
			if pending != nil {
				missed++
				if missed >= countMax {
					c.Close()
					return
				}
			} else {
				result := make(chan error, 1)
				go func() { _, _, err := c.SendRequest("keepalive@openssh.com", true, nil); result <- err }()
				pending = result
			}
			timer.Reset(interval)
		}
	}
}

type forwardWorker struct {
	ctx     context.Context
	cancel  context.CancelFunc
	done    chan struct{}
	client  *ssh.Client
	f       config.Forward
	report  func(string, string)
	mu      sync.Mutex
	streams map[net.Conn]bool
	wg      sync.WaitGroup
	traffic *trafficMeter
}

func newForwardWorker(ctx context.Context, c *ssh.Client, f config.Forward, traffic *trafficMeter, report func(string, string)) *forwardWorker {
	ctx, cancel := context.WithCancel(ctx)
	return &forwardWorker{ctx: ctx, cancel: cancel, done: make(chan struct{}), client: c, f: f, report: report, streams: map[net.Conn]bool{}, traffic: traffic}
}
func (w *forwardWorker) run() {
	defer close(w.done)
	var listener net.Listener
	var err error
	if w.f.Type != "remote" {
		listener, err = net.Listen("tcp", w.f.ListenAddress())
	} else {
		// A remote Listen has no context. Closing the transport unblocks a stalled request.
		type result struct {
			l   net.Listener
			err error
		}
		ch := make(chan result, 1)
		go func() { l, e := w.client.Listen("tcp", w.f.ListenAddress()); ch <- result{l, e} }()
		timer := time.NewTimer(10 * time.Second)
		select {
		case r := <-ch:
			timer.Stop()
			listener, err = r.l, r.err
		case <-w.ctx.Done():
			timer.Stop()
			w.client.Close()
			r := <-ch
			if r.l != nil {
				r.l.Close()
			}
			return
		case <-timer.C:
			w.client.Close()
			r := <-ch
			if r.l != nil {
				r.l.Close()
			}
			w.report("Failed", "Remote listener request timed out")
			return
		}
	}
	if err != nil {
		if w.ctx.Err() == nil {
			w.report("Failed", err.Error())
		}
		return
	}
	cleanupDone := make(chan struct{})
	cleanup := func() {
		defer close(cleanupDone)
		w.mu.Lock()
		for c := range w.streams {
			c.Close()
		}
		w.mu.Unlock()
		closed := make(chan struct{})
		go func() { listener.Close(); close(closed) }()
		select {
		case <-closed:
		case <-time.After(2 * time.Second):
			w.client.Close()
			<-closed
		}

	}
	stop := context.AfterFunc(w.ctx, cleanup)
	defer func() {
		w.cancel()
		if stop() {
			cleanup()
		} else {
			<-cleanupDone
		}
		w.wg.Wait()
	}()
	if w.ctx.Err() != nil {
		return
	}
	w.report("Running", "")
	for {
		conn, e := listener.Accept()
		if e != nil {
			if w.ctx.Err() == nil {
				w.report("Failed", e.Error())
			}
			return
		}
		w.wg.Add(1)
		go func() { defer w.wg.Done(); w.pipe(conn) }()
	}
}
func (w *forwardWorker) add(c net.Conn) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ctx.Err() != nil {
		c.Close()
		return false
	}
	w.streams[c] = true
	return true
}
func (w *forwardWorker) remove(c net.Conn) {
	c.Close()
	w.mu.Lock()
	delete(w.streams, c)
	w.mu.Unlock()
}
func (w *forwardWorker) pipe(in net.Conn) {
	if !w.add(in) {
		return
	}
	defer w.remove(in)
	ctx, cancel := context.WithTimeout(w.ctx, 10*time.Second)
	defer cancel()
	var out net.Conn
	var err error
	target := w.f.TargetAddress()
	if w.f.Type == "dynamic" {
		deadline, _ := ctx.Deadline()
		if err := in.SetDeadline(deadline); err != nil {
			return
		}
		target, err = socks5ConnectRequest(in)
		if err != nil {
			return
		}
	}
	if w.f.Type != "remote" {
		out, err = w.client.DialContext(ctx, "tcp", target)
	} else {
		out, err = (&net.Dialer{}).DialContext(ctx, "tcp", target)
	}
	if err != nil {
		if w.f.Type == "dynamic" {
			socks5Reply(in, 4)
		}
		if w.ctx.Err() == nil {
			w.report("Running", "Target connection failed: "+err.Error())
		}
		return
	}
	if !w.add(out) {
		return
	}
	defer w.remove(out)
	if w.f.Type == "dynamic" {
		if err := socks5Reply(in, 0); err != nil {
			return
		}
		if err := in.SetDeadline(time.Time{}); err != nil {
			return
		}
	}
	done := make(chan struct{})
	// RemoteForward reverses which stream crosses SSH towards this computer.
	toTargetSent := w.f.Type != "remote"
	go func() { copyStream(out, in, w.traffic, toTargetSent); close(done) }()
	copyStream(in, out, w.traffic, !toTargetSent)
	<-done
}
func copyStream(dst, src net.Conn, traffic *trafficMeter, sent bool) {
	_, err := io.Copy(trafficWriter{Writer: dst, meter: traffic, sent: sent}, src)
	if err != nil && !strings.Contains(err.Error(), "closed") {
		dst.Close()
		src.Close()
		return
	}
	if cw, ok := dst.(interface{ CloseWrite() error }); ok {
		cw.CloseWrite()
	} else {
		dst.Close()
	}
}
