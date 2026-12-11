package ssh

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/ecrespo/umbral/internal/ssh/domain"
	"github.com/ecrespo/umbral/internal/ssh/ports"
)

const prefixForward = "fwd"

type activeForward struct {
	info     domain.Forward
	host     domain.Host
	listener net.Listener
	cancel   context.CancelFunc

	mu    sync.Mutex
	conns map[net.Conn]struct{}
	wg    sync.WaitGroup
}

func (f *activeForward) track(c net.Conn) {
	f.mu.Lock()
	if f.conns == nil {
		f.conns = make(map[net.Conn]struct{})
	}
	f.conns[c] = struct{}{}
	f.mu.Unlock()
}

func (f *activeForward) untrack(c net.Conn) {
	f.mu.Lock()
	delete(f.conns, c)
	f.mu.Unlock()
}

func (f *activeForward) stop() {
	f.cancel()
	_ = f.listener.Close()
	f.mu.Lock()
	for c := range f.conns {
		_ = c.Close()
	}
	f.mu.Unlock()
	f.wg.Wait()
}

func (s *Service) publishForward(f domain.Forward) {
	if s.cfg.Bus != nil {
		s.cfg.Bus.Publish(ports.ForwardChanged{
			ID:         f.ID,
			Host:       f.Host,
			LocalAddr:  f.LocalAddr,
			RemoteHost: f.RemoteHost,
			RemotePort: f.RemotePort,
			State:      f.State,
		})
	}
}

// ForwardList returns active localhost-only SSH TCP port forwards, optionally filtered by host (REQ-RMT-011).
func (s *Service) ForwardList(_ context.Context, hostFilter string) ([]domain.Forward, error) {
	hostFilter = strings.TrimSpace(strings.ToLower(hostFilter))
	s.fwdMu.Lock()
	out := make([]domain.Forward, 0, len(s.forwards))
	for _, f := range s.forwards {
		if hostFilter != "" && f.info.Host != hostFilter {
			continue
		}
		out = append(out, f.info)
	}
	s.fwdMu.Unlock()

	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt < out[j].CreatedAt
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// ForwardAdd opens an authenticated localhost-only (127.0.0.1) TCP port forward over the
// pooled SSH connection for params.Host (REQ-RMT-011, DD-036).
func (s *Service) ForwardAdd(ctx context.Context, params domain.ForwardParams) (domain.Forward, error) {
	v, err := domain.ValidateForwardParams(params)
	if err != nil {
		return domain.Forward{}, err
	}
	host, err := s.cfg.Store.Get(ctx, v.Host)
	if err != nil {
		return domain.Forward{}, err
	}

	// Security invariant: bind strictly to 127.0.0.1 (never 0.0.0.0 / wildcard).
	bindAddr := fmt.Sprintf("127.0.0.1:%d", v.LocalPort)
	lc := net.ListenConfig{}
	ln, err := lc.Listen(ctx, "tcp4", bindAddr)
	if err != nil {
		return domain.Forward{}, fmt.Errorf("%w: listen %s: %w", domain.ErrConflict, bindAddr, err)
	}
	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok || !tcpAddr.IP.Equal(net.IPv4(127, 0, 0, 1)) {
		_ = ln.Close()
		return domain.Forward{}, fmt.Errorf("%w: listener did not bind to 127.0.0.1", domain.ErrValidation)
	}

	fwdCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	info := domain.Forward{
		ID:         s.cfg.NewID(prefixForward),
		Host:       host.Name,
		LocalAddr:  ln.Addr().String(),
		RemoteHost: v.RemoteHost,
		RemotePort: v.RemotePort,
		State:      domain.ForwardStateActive,
		CreatedAt:  s.nowMs(),
	}
	af := &activeForward{
		info:     info,
		host:     host,
		listener: ln,
		cancel:   cancel,
	}

	s.fwdMu.Lock()
	if s.forwards == nil {
		s.forwards = make(map[string]*activeForward)
	}
	s.forwards[info.ID] = af
	s.fwdMu.Unlock()

	af.wg.Add(1)
	go s.serveForward(fwdCtx, af)

	s.publishForward(info)
	return info, nil
}

// ForwardRemove stops and removes one active SSH port forward by id (REQ-RMT-011).
func (s *Service) ForwardRemove(_ context.Context, id string) (bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return false, fmt.Errorf("%w: id is required", domain.ErrValidation)
	}
	s.fwdMu.Lock()
	af, ok := s.forwards[id]
	if ok {
		delete(s.forwards, id)
	}
	s.fwdMu.Unlock()
	if !ok {
		return false, nil
	}
	af.stop()
	closed := af.info
	closed.State = domain.ForwardStateClosed
	s.publishForward(closed)
	return true, nil
}

func (s *Service) closeForwardsForHost(hostName string) {
	s.fwdMu.Lock()
	var victim []*activeForward
	for id, af := range s.forwards {
		if hostName == "" || af.info.Host == hostName {
			victim = append(victim, af)
			delete(s.forwards, id)
		}
	}
	s.fwdMu.Unlock()

	for _, af := range victim {
		af.stop()
		closed := af.info
		closed.State = domain.ForwardStateClosed
		s.publishForward(closed)
	}
}

func (s *Service) serveForward(ctx context.Context, af *activeForward) {
	defer af.wg.Done()
	remoteAddr := net.JoinHostPort(af.info.RemoteHost, strconv.Itoa(af.info.RemotePort))
	for {
		localConn, err := af.listener.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		af.wg.Add(1)
		go func(lc net.Conn) {
			defer af.wg.Done()
			af.track(lc)
			defer func() {
				af.untrack(lc)
				_ = lc.Close()
			}()

			rc, dialErr := s.cfg.Client.DialTCP(ctx, af.host, remoteAddr)
			if dialErr != nil {
				return
			}
			af.track(rc)
			defer func() {
				af.untrack(rc)
				_ = rc.Close()
			}()

			done := make(chan struct{})
			go func() {
				_, _ = io.Copy(rc, lc)
				if tc, ok := rc.(interface{ CloseWrite() error }); ok {
					_ = tc.CloseWrite()
				}
				close(done)
			}()
			_, _ = io.Copy(lc, rc)
			if tc, ok := lc.(interface{ CloseWrite() error }); ok {
				_ = tc.CloseWrite()
			}
			<-done
		}(localConn)
	}
}
