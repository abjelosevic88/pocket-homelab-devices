package server

import (
	"net/http"
	"strings"
)

// Pocket Weather, to pick a clock's place: your places, or a search.

func (s *Server) handleWeatherPlaces(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	conn, err := s.clients(ctx, actorID(ctx)).conn(ctx, appWeather, scopeWeatherRead)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"connected": false, "error": err.Error(), "places": []any{}})
		return
	}
	ps, err := conn.client.Places(ctx)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"connected": true, "error": err.Error(), "places": []any{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"connected": true, "places": ps})
}

func (s *Server) handleWeatherSearch(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len([]rune(q)) < 2 {
		writeJSON(w, http.StatusOK, map[string]any{"connected": true, "places": []any{}})
		return
	}
	// the person's Pocket Weather, else Open-Meteo (no key)
	ps, via, err := s.searchPlaces(ctx, actorID(ctx), q, 8)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"connected": via != "", "via": via, "error": err.Error(), "places": []any{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"connected": true, "via": via, "places": ps})
}
