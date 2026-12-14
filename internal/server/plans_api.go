package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/abjelosevic88/pocket-homelab-devices/internal/store"
)

// ---- visual space planner ----
//
// Each plan is a user's canvas (home, garden, or mixed) stored as JSON in
// plans.data. Listing plans strips any large base64 background trace image so
// the overview stays light while still rendering live SVG previews.

const maxPlanDataBytes = 4 << 20 // 4 MiB (room for a traced background photo)

func validPlanKind(k string) bool { return k == "home" || k == "garden" || k == "mixed" }
func validPlanUnit(u string) bool { return u == "m" || u == "ft" }

// stripUnderlaySrc returns a copy of plan data with underlay.src cleared, for
// fast list responses.
func stripUnderlaySrc(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage(`{}`)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return raw
	}
	if u, ok := m["underlay"].(map[string]any); ok {
		if _, has := u["src"]; has {
			u["src"] = ""
			if b, err := json.Marshal(m); err == nil {
				return b
			}
		}
	}
	return raw
}

func (s *Server) handleListPlans(w http.ResponseWriter, r *http.Request) {
	ps, err := s.store.ListPlans(r.Context(), actorID(r.Context()))
	if err != nil {
		s.fail(w, err, "plans")
		return
	}
	for i := range ps {
		ps[i].Data = stripUnderlaySrc(ps[i].Data)
	}
	writeJSON(w, http.StatusOK, ps)
}

func (s *Server) handleGetPlan(w http.ResponseWriter, r *http.Request) {
	p, err := s.store.GetPlan(r.Context(), actorID(r.Context()), idParam(r, "id"))
	if err != nil {
		s.fail(w, err, "plan")
		return
	}
	writeJSON(w, http.StatusOK, p)
}

type planIn struct {
	Name     *string          `json:"name"`
	Kind     *string          `json:"kind"`
	Notes    *string          `json:"notes"`
	Unit     *string          `json:"unit"`
	Data     *json.RawMessage `json:"data"`
	Revision *int64           `json:"revision"`
}

func (in planIn) apply(p *store.Plan) error {
	if in.Name != nil {
		p.Name = strings.TrimSpace(*in.Name)
	}
	if in.Kind != nil {
		p.Kind = strings.TrimSpace(*in.Kind)
	}
	if in.Notes != nil {
		p.Notes = strings.TrimSpace(*in.Notes)
	}
	if in.Unit != nil {
		p.Unit = strings.TrimSpace(*in.Unit)
	}
	if in.Data != nil {
		raw := *in.Data
		if len(raw) == 0 {
			raw = json.RawMessage(`{}`)
		}
		if len(raw) > maxPlanDataBytes {
			return errors.New("this plan is too large (try a smaller background picture)")
		}
		var obj map[string]any
		if err := json.Unmarshal(raw, &obj); err != nil {
			return errors.New("plan data must be a JSON object")
		}
		p.Data = raw
	}
	if p.Kind == "" {
		p.Kind = "home"
	}
	if p.Unit == "" {
		p.Unit = "m"
	}
	switch {
	case p.Name == "" || utf8.RuneCountInString(p.Name) > 100:
		return errors.New("give the plan a name (up to 100 characters)")
	case !validPlanKind(p.Kind):
		return errors.New("plan kind must be home, garden or mixed")
	case !validPlanUnit(p.Unit):
		return errors.New("unit must be m or ft")
	case utf8.RuneCountInString(p.Notes) > 2000:
		return errors.New("notes are limited to 2000 characters")
	}
	return nil
}

func (s *Server) handleCreatePlan(w http.ResponseWriter, r *http.Request) {
	var in planIn
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	p := store.Plan{Kind: "home", Unit: "m", Data: json.RawMessage(`{}`)}
	if err := in.apply(&p); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.CreatePlan(r.Context(), actorID(r.Context()), &p); err != nil {
		s.fail(w, err, "create plan")
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) handleUpdatePlan(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := actorID(ctx)
	cur, err := s.store.GetPlan(ctx, uid, idParam(r, "id"))
	if err != nil {
		s.fail(w, err, "plan")
		return
	}
	var in planIn
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := in.apply(&cur); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var rev int64
	if in.Revision != nil {
		rev = *in.Revision
	}
	if err := s.store.UpdatePlan(ctx, uid, &cur, rev); err != nil {
		if errors.Is(err, store.ErrConflict) {
			writeErr(w, http.StatusConflict, "this plan changed in another tab; reload to see the latest version")
			return
		}
		s.fail(w, err, "update plan")
		return
	}
	writeJSON(w, http.StatusOK, cur)
}

func (s *Server) handleDuplicatePlan(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := actorID(ctx)
	src, err := s.store.GetPlan(ctx, uid, idParam(r, "id"))
	if err != nil {
		s.fail(w, err, "plan")
		return
	}
	name := src.Name + " (copy)"
	if utf8.RuneCountInString(name) > 100 {
		name = string([]rune(src.Name)[:92]) + " (copy)"
	}
	cp := store.Plan{Name: name, Kind: src.Kind, Notes: src.Notes, Unit: src.Unit, Data: src.Data}
	if err := s.store.CreatePlan(ctx, uid, &cp); err != nil {
		s.fail(w, err, "duplicate plan")
		return
	}
	writeJSON(w, http.StatusCreated, cp)
}

func (s *Server) handleDeletePlan(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeletePlan(r.Context(), actorID(r.Context()), idParam(r, "id")); err != nil {
		s.fail(w, err, "delete plan")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
