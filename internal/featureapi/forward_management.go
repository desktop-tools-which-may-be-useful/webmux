package featureapi

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/rainchan/webmux/internal/contract"
	wire "github.com/rainchan/webmux/internal/featurewire"
	"github.com/rainchan/webmux/internal/forward"
	"github.com/rainchan/webmux/internal/transport"
)

func (s *Server) forwardRoutes(mux transport.Registrar) {
	if s.Forward == nil {
		return
	}
	f := s.Forward
	s.previewRoutes(mux)
	mux.HandleFunc("GET /api/forwards", func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, wire.Forwards(f.List()))
	})
	serveIn(mux, "POST /api/forwards", http.StatusCreated, forwardFailure, func(r *http.Request, req contract.ForwardRequest) (contract.Forward, error) {
		out, err := f.Add(r.Context(), wire.ForwardInput(req))
		return wire.Forward(out), err
	})
	serveIn(mux, "PATCH /api/forwards/{port}", http.StatusOK, forwardFailure, func(r *http.Request, req contract.ForwardUpdate) (contract.Forward, error) {
		port, ok := forwardPort(r.PathValue("port"))
		if !ok {
			return contract.Forward{}, fmt.Errorf("%w: %s", forward.ErrNotFound, r.PathValue("port"))
		}
		out, err := f.Update(port, wire.ForwardUpdate(req))
		return wire.Forward(out), err
	})
	serveDone(mux, "DELETE /api/forwards/{port}", forwardFailure, func(r *http.Request) error {
		port, ok := forwardPort(r.PathValue("port"))
		if !ok {
			return fmt.Errorf("%w: %s", forward.ErrNotFound, r.PathValue("port"))
		}
		return f.Remove(port)
	})
	mux.HandleFunc("POST /api/forwards/tickets", func(w http.ResponseWriter, r *http.Request) {
		ticket, err := f.Credentials().IssueTicket()
		if err != nil {
			failure(w, http.StatusInternalServerError, err)
			return
		}
		reply(w, http.StatusCreated, wire.ForwardTicket(ticket))
	})
}

// forwardPort parses a decimal port without sign or leading zeros.
func forwardPort(raw string) (int, bool) {
	if raw == "" || raw[0] == '0' || len(raw) > 5 {
		return 0, false
	}
	for _, c := range raw {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	port, err := strconv.Atoi(raw)
	return port, err == nil && port <= 65535
}
