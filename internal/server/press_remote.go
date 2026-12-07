package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/abjelosevic88/pocket-homelab-devices/internal/store"
)

// ---- press actions through Pocket Remote ----
//
// Pocket Remote runs on the host network and holds the computers' SSH
// sign-ins, so a press that wakes a computer or runs a command asks Remote to
// do it (an app link through Pocket Core: remote:wake, remote:run, or the
// person's direct URL + token). Devices never sees a sign-in or a command's
// text; a command is one the person saved in Remote (Commands).
//
// The button waits, so everything fits in the action's timeout (≤ 2 s): a
// command still running then counts as started (ok); Remote lets it finish.

// remoteFor is the person's Pocket Remote with one scope, within ctx's time.
func (s *Server) remoteFor(ctx context.Context, d *store.Device, scope string) (*siblingConn, string) {
	sib, err := s.clients(ctx, d.UserID).conn(ctx, appRemote, scope)
	if err != nil {
		if isNotConnected(err) {
			return nil, "Pocket Remote not connected"
		}
		return nil, "Pocket Remote: " + err.Error()
	}
	return sib, ""
}

func (s *Server) runWake(ctx context.Context, d *store.Device, a pressAction) (bool, string) {
	ctx, cancel := context.WithTimeout(ctx, actionTimeout(a))
	defer cancel()
	sib, msg := s.remoteFor(ctx, d, scopeRemoteWake)
	if sib == nil {
		return false, msg
	}
	ok, text, err := sib.client.Wake(ctx, a.MachineID)
	name := firstNonEmpty(a.MachineName, "the computer")
	switch {
	case err != nil:
		return false, remoteErr(ctx, err, name)
	case !ok:
		return false, firstNonEmpty(text, "wake failed")
	}
	return true, "Woke " + name
}

func (s *Server) runRemoteCommand(ctx context.Context, d *store.Device, a pressAction) (bool, string) {
	timeout := actionTimeout(a)
	deadline := time.Now().Add(timeout)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	sib, msg := s.remoteFor(ctx, d, scopeRemoteRun)
	if sib == nil {
		return false, msg
	}
	// leave Remote time to answer "still running" before we give up on it
	wait := int(time.Until(deadline).Milliseconds()) - 250
	if wait < 0 {
		wait = 0
	}
	res, err := sib.client.RunCommand(ctx, a.CommandID, wait)
	name := firstNonEmpty(a.CommandName, "the command")
	switch {
	case err != nil:
		return false, remoteErr(ctx, err, name)
	case !res.Done && res.OK:
		return true, "Started " + name
	case !res.Done:
		return false, firstNonEmpty(res.Message, name+" still running")
	case !res.OK && res.Exit > 0:
		return false, fmt.Sprintf("Exit %d: %s", res.Exit, name) // the code first: the button keeps 32 characters
	}
	return res.OK, firstNonEmpty(res.Message, name)
}

func actionTimeout(a pressAction) time.Duration {
	if a.TimeoutMS <= 0 || a.TimeoutMS > webhookTimeoutMax {
		return webhookTimeoutDefault * time.Millisecond
	}
	return time.Duration(a.TimeoutMS) * time.Millisecond
}

// remoteErr is a short reason for the press log (and the button's console).
func remoteErr(ctx context.Context, err error, name string) string {
	t := err.Error()
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded):
		return "Pocket Remote took too long"
	case strings.Contains(t, "not found"):
		return name + " is gone from Pocket Remote"
	case strings.Contains(t, "401"), strings.Contains(t, "403"):
		return "Pocket Remote refused: " + t
	}
	if _, after, ok := strings.Cut(t, ": "); ok && strings.HasPrefix(t, "HTTP ") {
		return after
	}
	return "Pocket Remote: " + t
}

// ---- the editor's pickers ----

// handleRemoteMachines: GET /remote/machines → the computers a press can wake.
func (s *Server) handleRemoteMachines(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sib, err := s.clients(ctx, actorID(ctx)).conn(ctx, appRemote, scopeRemoteRead)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"connected": false, "error": err.Error(), "machines": []any{}})
		return
	}
	ms, err := sib.client.RemoteMachines(ctx)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"connected": true, "error": err.Error(), "machines": []any{}, "open_url": sib.public})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"connected": true, "machines": ms, "open_url": sib.public})
}

// handleRemoteCommands: GET /remote/commands → the saved commands a press can run.
func (s *Server) handleRemoteCommands(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sib, err := s.clients(ctx, actorID(ctx)).conn(ctx, appRemote, scopeRemoteRun)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"connected": false, "error": err.Error(), "commands": []any{}})
		return
	}
	cs, err := sib.client.RemoteCommands(ctx)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"connected": true, "error": err.Error(), "commands": []any{}, "open_url": sib.public})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"connected": true, "commands": cs, "open_url": sib.public})
}
