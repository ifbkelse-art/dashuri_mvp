package discovery

import (
	"net/http"

	"dashuri/backend/internal/platform/auth"
	"dashuri/backend/internal/platform/httpx"
	"dashuri/backend/internal/platform/routing"
)

// Routes registers this module's endpoints.
func Routes(mux *http.ServeMux, s *Service, mw routing.Stack) {
	mux.Handle("GET /v1/discovery/hosts", mw.User(s.handleListAvailableHosts))
	mux.Handle("GET /v1/discovery/hosts/{userId}", mw.User(s.handleGetHost))
	mux.Handle("GET /v1/discovery/summary", mw.User(s.handleGetSummary))
	mux.Handle("GET /v1/favourites/hosts", mw.User(s.handleListFavourites))
	mux.Handle("PUT /v1/favourites/hosts/{userId}", mw.User(s.handleSaveFavourite))
	mux.Handle("DELETE /v1/favourites/hosts/{userId}", mw.User(s.handleRemoveFavourite))
}

func (s *Service) handleListFavourites(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	out, err := s.ListFavourites(r.Context(), p)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (s *Service) handleSaveFavourite(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	var in SaveFavouriteRequest
	if r.ContentLength != 0 {
		if err := httpx.DecodeJSON(r, &in); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	if err := s.SaveFavourite(r.Context(), p, r.PathValue("userId"), in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleRemoveFavourite(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	if err := s.RemoveFavourite(r.Context(), p, r.PathValue("userId")); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleListAvailableHosts(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	in, err := parseList(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := s.ListAvailableHosts(r.Context(), p, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (s *Service) handleGetHost(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	out, err := s.GetHost(r.Context(), p, r.PathValue("userId"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (s *Service) handleGetSummary(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	out, err := s.GetSummary(r.Context(), p)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
