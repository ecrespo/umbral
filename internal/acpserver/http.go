package acpserver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/ecrespo/umbral/internal/acpserver/domain"
)

const maxHTTPBodyBytes = 4 << 20 // 4 MiB

// HTTPHandler returns an http.Handler serving Streamable HTTP ACP JSON-RPC requests guarded by
// constant-time Bearer token authentication (REQ-ACPS-001).
func (s *Server) HTTPHandler(bearerToken string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !domain.VerifyBearer(r.Header.Get("Authorization"), bearerToken) {
			http.Error(w, domain.ErrUnauthorized.Error(), http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, maxHTTPBodyBytes+1))
		if err != nil {
			http.Error(w, "read body failed", http.StatusBadRequest)
			return
		}
		if len(body) > maxHTTPBodyBytes {
			http.Error(w, "payload too large", http.StatusRequestEntityTooLarge)
			return
		}
		resp, hasResp := s.HandleRaw(r.Context(), body, nil)
		if !hasResp {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	})
}

// ServeHTTP binds strictly to loopback (127.0.0.1 / ::1) and serves Streamable HTTP ACP
// requests on /acp until ctx is cancelled (REQ-ACPS-001).
func (s *Server) ServeHTTP(ctx context.Context, addr, bearerToken string, onListen func(boundAddr string)) error {
	if err := domain.ValidateLoopbackAddr(addr); err != nil {
		return err
	}
	if bearerToken == "" {
		return domain.ErrUnauthorized
	}
	lc := net.ListenConfig{}
	ln, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	if onListen != nil {
		onListen(ln.Addr().String())
	}
	mux := http.NewServeMux()
	mux.Handle("/acp", s.HTTPHandler(bearerToken))
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}()
	err = srv.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
