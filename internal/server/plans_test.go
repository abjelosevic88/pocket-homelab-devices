package server

import (
	"testing"
)

func TestPlansCRUDAndIsolation(t *testing.T) {
	a := newApp(t, nil)

	// Alice creates a home plan with an underlay data URL
	created := a.expect(201, a.alice, "POST", "/api/v1/plans", map[string]any{
		"name":  "Ground floor",
		"kind":  "home",
		"notes": "Main house",
		"unit":  "m",
		"data": map[string]any{
			"zones":    []any{map[string]any{"id": "z1", "name": "Kitchen", "preset": "wet", "points": []any{map[string]any{"x": 0, "y": 0}}}},
			"nodes":    []any{},
			"links":    []any{},
			"barriers": []any{},
			"labels":   []any{},
			"underlay": map[string]any{"src": "data:image/jpeg;base64,AAAA", "x": 0, "y": 0, "w": 500, "h": 400, "opacity": 0.4},
		},
	})
	id := int64(num(created, "id"))
	if id <= 0 {
		t.Fatalf("expected positive plan id, got %v", created)
	}
	if num(created, "revision") != 1 {
		t.Fatalf("expected revision 1, got %v", created["revision"])
	}

	// List strips underlay.src for lightweight previews
	code, _, list := a.call(a.alice, "GET", "/api/v1/plans", nil)
	if code != 200 || len(list) != 1 {
		t.Fatalf("GET /plans -> %d len=%d", code, len(list))
	}
	row := list[0].(map[string]any)
	underlay := row["data"].(map[string]any)["underlay"].(map[string]any)
	if underlay["src"] != "" {
		t.Fatalf("expected underlay.src stripped in list, got %q", underlay["src"])
	}

	// GET detail preserves underlay.src
	got := a.ok(a.alice, "GET", "/api/v1/plans/1", nil)
	if got["data"].(map[string]any)["underlay"].(map[string]any)["src"] != "data:image/jpeg;base64,AAAA" {
		t.Fatalf("expected underlay.src preserved in detail")
	}

	// Update bumps revision; stale revision returns 409
	upd := a.ok(a.alice, "PUT", "/api/v1/plans/1", map[string]any{"name": "Ground floor v2", "revision": 1})
	if num(upd, "revision") != 2 || upd["name"] != "Ground floor v2" {
		t.Fatalf("unexpected updated plan: %v", upd)
	}
	a.expect(409, a.alice, "PUT", "/api/v1/plans/1", map[string]any{"name": "Stale", "revision": 1})

	// Duplicate works
	dup := a.expect(201, a.alice, "POST", "/api/v1/plans/1/duplicate", nil)
	if dup["name"] != "Ground floor v2 (copy)" {
		t.Fatalf("unexpected duplicate name: %v", dup["name"])
	}

	// Strict per-person isolation: Bob gets 404 on Alice's plan and empty list
	code, _, bobList := a.call(a.bob, "GET", "/api/v1/plans", nil)
	if code != 200 || len(bobList) != 0 {
		t.Fatalf("expected Bob to see 0 plans, got %d len=%d", code, len(bobList))
	}
	a.expect(404, a.bob, "GET", "/api/v1/plans/1", nil)
	a.expect(404, a.bob, "PUT", "/api/v1/plans/1", map[string]any{"name": "Hijack"})
	a.expect(404, a.bob, "POST", "/api/v1/plans/1/duplicate", nil)
	a.expect(404, a.bob, "DELETE", "/api/v1/plans/1", nil)

	// Validation errors
	a.expect(400, a.alice, "POST", "/api/v1/plans", map[string]any{"name": "   "})
	a.expect(400, a.alice, "POST", "/api/v1/plans", map[string]any{"name": "Bad kind", "kind": "space"})
	a.expect(400, a.alice, "POST", "/api/v1/plans", map[string]any{"name": "Bad unit", "unit": "km"})

	// Export includes plans; importing into Bob brings them over; re-importing is idempotent
	exported := a.ok(a.alice, "GET", "/api/v1/export.json", nil)
	plansExp, _ := exported["plans"].([]any)
	if len(plansExp) != 2 {
		t.Fatalf("expected 2 exported plans, got %d", len(plansExp))
	}
	imp1 := a.ok(a.bob, "POST", "/api/v1/import", exported)
	if num(imp1, "plans") != 2 {
		t.Fatalf("expected 2 imported plans for Bob, got %v", imp1)
	}
	imp2 := a.ok(a.bob, "POST", "/api/v1/import", exported)
	if num(imp2, "plans") != 0 {
		t.Fatalf("expected 0 plans on re-import, got %v", imp2)
	}

	// Delete removes plan
	a.ok(a.alice, "DELETE", "/api/v1/plans/1", nil)
	a.expect(404, a.alice, "GET", "/api/v1/plans/1", nil)
}
