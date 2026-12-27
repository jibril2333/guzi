package api

import (
	"database/sql"
	"errors"
	"net/http"
)

func (s *Server) setSeen(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ThemeID int64 `json:"themeId"`
		On      bool  `json:"on"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	err := s.Store.SetSeen(r.Context(), in.ThemeID, in.On)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		httpError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
