package featureapi

import (
	"fmt"
	"net/http"

	"github.com/rainchan/webmux/internal/contract"
	wire "github.com/rainchan/webmux/internal/featurewire"
	"github.com/rainchan/webmux/internal/forward"
	"github.com/rainchan/webmux/internal/transport"
)

func (s *Server) previewRoutes(mux transport.Registrar) {
	f := s.Forward
	for _, method := range []string{"GET", "POST", "DELETE"} {
		serve(mux, method+" /api/forwards/{port}/preview", http.StatusOK, forwardFailure, func(r *http.Request) (contract.Forward, error) {
			port, ok := forwardPort(r.PathValue("port"))
			if !ok {
				return contract.Forward{}, forward.ErrNotFound
			}
			if r.ContentLength != 0 || r.URL.RawQuery != "" {
				return contract.Forward{}, fmt.Errorf("%w: preview takes no parameters", forward.ErrInvalid)
			}
			switch method {
			case "POST":
				out, err := f.StartPreview(port)
				return wire.Forward(out), err
			case "DELETE":
				if err := f.StopPreview(port); err != nil {
					return contract.Forward{}, err
				}
			}
			out, _, ok := f.Lookup(port)
			if !ok {
				return contract.Forward{}, forward.ErrNotFound
			}
			return wire.Forward(out), nil
		})
	}
}
