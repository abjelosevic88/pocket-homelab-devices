package server

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"

	"github.com/abjelosevic88/pocket-homelab-devices/internal/store"
)

// ---- servers (Settings → Servers) ----
//
// A person's own SSH sign-ins, for a Smart button press that runs a command.
// The password and the private key are sealed with the same AES-256-GCM key
// as a WiFi move (wifi.go), each bound to its server, and never sent out. A
// key can be made here: then only its public half is shown, to add to the
// server's ~/.ssh/authorized_keys. The server's identity (host key) is
// learned on first contact and checked every time after.

var errHostKeyChanged = errors.New("the server's identity changed since Devices first met it; if you reinstalled it, choose Trust it again")

func sshAD(id int64, what string) string { return fmt.Sprintf("ssh:%d:%s", id, what) }

// serverView is a server as its owner sees it.
func serverView(v store.Server) map[string]any {
	return map[string]any{"id": v.ID, "name": v.Name, "host": v.Host, "port": v.Port, "username": v.Username,
		"has_password": v.PassEnc != "", "has_key": v.KeyEnc != "", "public_key": v.PublicKey, "host_key": v.HostKey,
		"created_at": v.CreatedAt, "updated_at": v.UpdatedAt}
}

func (s *Server) handleListServers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	vs, err := s.store.ListServers(ctx, actorID(ctx))
	if err != nil {
		s.fail(w, err, "servers")
		return
	}
	out := make([]any, 0, len(vs))
	for _, v := range vs {
		out = append(out, serverView(v))
	}
	writeJSON(w, http.StatusOK, out)
}

type serverIn struct {
	Name          *string `json:"name"`
	Host          *string `json:"host"`
	Port          *int    `json:"port"`
	Username      *string `json:"username"`
	Password      string  `json:"password"`       // "" = keep
	PrivateKey    string  `json:"private_key"`    // "" = keep
	ClearPassword bool    `json:"clear_password"` // forget the saved password
	ClearKey      bool    `json:"clear_key"`      // forget the saved key
	GenerateKey   bool    `json:"generate_key"`   // make a new key here
}

// apply checks the fields and puts them on v; the secrets come back to be sealed.
func (in serverIn) apply(v *store.Server) (pass, key string, err error) {
	if in.Name != nil {
		v.Name = strings.TrimSpace(*in.Name)
	}
	if in.Host != nil {
		v.Host = strings.TrimSpace(*in.Host)
	}
	if in.Port != nil {
		v.Port = *in.Port
	}
	if in.Username != nil {
		v.Username = strings.TrimSpace(*in.Username)
	}
	if v.Port == 0 {
		v.Port = 22
	}
	switch {
	case v.Name == "" || utf8.RuneCountInString(v.Name) > 80:
		return "", "", errors.New("give the server a name (up to 80 characters)")
	case v.Host == "" || len(v.Host) > 253 || strings.ContainsAny(v.Host, " /\\@\t\r\n"):
		return "", "", errors.New("the address is a host name or an IP address, like 192.168.1.10 or host.docker.internal")
	case v.Port < 1 || v.Port > 65535:
		return "", "", errors.New("the SSH port is 1 to 65535")
	case v.Username == "" || len(v.Username) > 64 || strings.ContainsAny(v.Username, " \t\r\n@"):
		return "", "", errors.New("add the user name to sign in with")
	}
	if strings.TrimSpace(in.PrivateKey) != "" {
		key = strings.TrimSpace(in.PrivateKey) + "\n"
		signer, perr := ssh.ParsePrivateKey([]byte(key))
		if perr != nil {
			var pe *ssh.PassphraseMissingError
			if !errors.As(perr, &pe) || in.Password == "" {
				return "", "", errors.New("that private key cannot be read (paste the whole OpenSSH or PEM key; one with a passphrase needs the passphrase as the password)")
			}
		} else {
			v.PublicKey = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey())))
		}
	}
	return in.Password, key, nil
}

// newKey makes an ed25519 key: the private half as OpenSSH PEM, the public as an authorized_keys line.
func newKey(comment string) (string, string, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	blk, err := ssh.MarshalPrivateKey(priv, comment)
	if err != nil {
		return "", "", err
	}
	sp, err := ssh.NewPublicKey(pub)
	if err != nil {
		return "", "", err
	}
	return string(pem.EncodeToMemory(blk)), strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sp))) + " " + comment, nil
}

// saveSecrets seals what changed onto v (v.ID must be set).
func (s *Server) saveSecrets(v *store.Server, in serverIn, pass, key string) error {
	if in.ClearPassword {
		v.PassEnc = ""
	}
	if in.ClearKey {
		v.KeyEnc, v.PublicKey = "", ""
	}
	if in.GenerateKey {
		k, pub, err := newKey("pocket-devices")
		if err != nil {
			return err
		}
		key, v.PublicKey = k, pub
	}
	if pass != "" {
		enc, err := s.sealPass(pass, sshAD(v.ID, "pass"))
		if err != nil {
			return err
		}
		v.PassEnc = enc
	}
	if key != "" {
		enc, err := s.sealPass(key, sshAD(v.ID, "key"))
		if err != nil {
			return err
		}
		v.KeyEnc = enc
	}
	return nil
}

func (s *Server) handleCreateServer(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := actorID(ctx)
	var in serverIn
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	v := store.Server{}
	pass, key, err := in.apply(&v)
	if err == nil && pass == "" && key == "" && !in.GenerateKey {
		err = errors.New("add the password, paste a private key, or make a key here")
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.CreateServer(ctx, uid, &v); err != nil {
		s.fail(w, err, "save server")
		return
	}
	if err := s.saveSecrets(&v, in, pass, key); err != nil {
		_ = s.store.DeleteServer(ctx, uid, v.ID)
		s.fail(w, err, "seal the sign-in")
		return
	}
	if err := s.store.UpdateServer(ctx, uid, &v); err != nil {
		s.fail(w, err, "save server")
		return
	}
	writeJSON(w, http.StatusCreated, serverView(v))
}

func (s *Server) handleUpdateServer(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := actorID(ctx)
	v, err := s.store.GetServer(ctx, uid, idParam(r, "id"))
	if err != nil {
		s.fail(w, err, "server")
		return
	}
	var in serverIn
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	oldAddr := v.Host + ":" + strconv.Itoa(v.Port)
	pass, key, err := in.apply(&v)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if v.Host+":"+strconv.Itoa(v.Port) != oldAddr {
		v.HostKey = "" // another address: meet it again
	}
	if err := s.saveSecrets(&v, in, pass, key); err != nil {
		s.fail(w, err, "seal the sign-in")
		return
	}
	if v.PassEnc == "" && v.KeyEnc == "" {
		writeErr(w, http.StatusBadRequest, "keep a password or a key: the server needs one of them")
		return
	}
	if err := s.store.UpdateServer(ctx, uid, &v); err != nil {
		s.fail(w, err, "save server")
		return
	}
	writeJSON(w, http.StatusOK, serverView(v))
}

func (s *Server) handleDeleteServer(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := s.store.DeleteServer(ctx, actorID(ctx), idParam(r, "id")); err != nil {
		s.fail(w, err, "delete server")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleTrustServerAgain forgets the server's identity (after a reinstall).
func (s *Server) handleTrustServerAgain(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := actorID(ctx)
	v, err := s.store.GetServer(ctx, uid, idParam(r, "id"))
	if err != nil {
		s.fail(w, err, "server")
		return
	}
	if err := s.store.SetServerHostKey(ctx, uid, v.ID, ""); err != nil {
		s.fail(w, err, "server")
		return
	}
	v.HostKey = ""
	writeJSON(w, http.StatusOK, serverView(v))
}

// handleTestServer signs in and runs `true`.
func (s *Server) handleTestServer(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := actorID(ctx)
	v, err := s.store.GetServer(ctx, uid, idParam(r, "id"))
	if err != nil {
		s.fail(w, err, "server")
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	res := s.runSSH(ctx, uid, v, "true")
	msg := "Signed in to " + v.Name + " and ran a command"
	if !res.OK {
		msg = res.Message
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": res.OK, "message": msg, "took_ms": res.TookMS})
}

// ---- running a command ----

const sshOutputMax = 8 << 10

// sshResult is how one run went.
type sshResult struct {
	OK      bool
	Exit    int // -1 = it did not end on its own
	Output  string
	TookMS  int64
	Message string
}

// runSSH signs in to a server and runs one command until it ends or ctx does.
func (s *Server) runSSH(ctx context.Context, uid int64, v store.Server, command string) sshResult {
	start := time.Now()
	res := func(ok bool, exit int, out, msg string) sshResult {
		return sshResult{OK: ok, Exit: exit, Output: out, TookMS: time.Since(start).Milliseconds(), Message: msg}
	}
	var auth []ssh.AuthMethod
	pass := ""
	if v.PassEnc != "" {
		p, err := s.openPass(v.PassEnc, sshAD(v.ID, "pass"))
		if err != nil {
			return res(false, -1, "", "the saved password cannot be read; enter it again")
		}
		pass = p
	}
	if v.KeyEnc != "" {
		k, err := s.openPass(v.KeyEnc, sshAD(v.ID, "key"))
		if err != nil {
			return res(false, -1, "", "the saved key cannot be read; add it again")
		}
		signer, err := ssh.ParsePrivateKey([]byte(k))
		var pe *ssh.PassphraseMissingError
		if errors.As(err, &pe) && pass != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(k), []byte(pass))
		}
		if err != nil {
			return res(false, -1, "", "the saved key cannot be used: "+err.Error())
		}
		auth = append(auth, ssh.PublicKeys(signer))
	}
	if pass != "" {
		auth = append(auth, ssh.Password(pass), ssh.KeyboardInteractive(func(_, _ string, qs []string, _ []bool) ([]string, error) {
			out := make([]string, len(qs))
			for i := range qs {
				out[i] = pass
			}
			return out, nil
		}))
	}
	if len(auth) == 0 {
		return res(false, -1, "", "no password or key saved for "+v.Name)
	}
	learned := ""
	hostKey := func(_ string, _ net.Addr, key ssh.PublicKey) error {
		got := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
		if v.HostKey == "" {
			learned = got
			return nil
		}
		if got != v.HostKey {
			return errHostKeyChanged
		}
		return nil
	}
	addr := net.JoinHostPort(v.Host, strconv.Itoa(v.Port))
	d := net.Dialer{Timeout: 8 * time.Second}
	nc, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		if ctx.Err() != nil {
			return res(false, -1, "", v.Name+" did not answer in time")
		}
		return res(false, -1, "", "cannot reach "+v.Name+" ("+addr+"): is SSH on?")
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = nc.SetDeadline(dl)
	}
	cc, chans, reqs, err := ssh.NewClientConn(nc, addr, &ssh.ClientConfig{User: v.Username, Auth: auth, HostKeyCallback: hostKey, Timeout: 8 * time.Second})
	if err != nil {
		nc.Close()
		switch {
		case strings.Contains(err.Error(), errHostKeyChanged.Error()):
			return res(false, -1, "", errHostKeyChanged.Error())
		case strings.Contains(err.Error(), "unable to authenticate"):
			return res(false, -1, "", v.Name+" did not accept the user name and password (or key)")
		}
		return res(false, -1, "", v.Name+": "+err.Error())
	}
	_ = nc.SetDeadline(time.Time{})
	sc := ssh.NewClient(cc, chans, reqs)
	defer sc.Close()
	if learned != "" {
		_ = s.store.SetServerHostKey(context.WithoutCancel(ctx), uid, v.ID, learned)
	}
	sess, err := sc.NewSession()
	if err != nil {
		return res(false, -1, "", v.Name+" did not open a shell: "+err.Error())
	}
	defer sess.Close()
	out := &limitedBuffer{max: sshOutputMax}
	sess.Stdout, sess.Stderr = out, out
	errc := make(chan error, 1)
	go func() { errc <- sess.Run(command) }()
	select {
	case err = <-errc:
	case <-ctx.Done():
		_ = sess.Signal(ssh.SIGKILL)
		sc.Close()
		return res(false, -1, out.String(), "stopped at its time limit")
	}
	var ee *ssh.ExitError
	switch {
	case err == nil:
		return res(true, 0, out.String(), "done")
	case errors.As(err, &ee):
		return res(false, ee.ExitStatus(), out.String(), fmt.Sprintf("exit code %d", ee.ExitStatus()))
	}
	return res(false, -1, out.String(), err.Error())
}

// limitedBuffer keeps the first max bytes written to it.
type limitedBuffer struct {
	mu   sync.Mutex
	b    bytes.Buffer
	max  int
	more bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	room := max(l.max-l.b.Len(), 0)
	if len(p) > room {
		l.more = true
	}
	l.b.Write(p[:min(room, len(p))])
	return len(p), nil
}

func (l *limitedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	s := strings.ToValidUTF8(l.b.String(), "")
	if l.more {
		s += "\n… (more output not kept)"
	}
	return s
}
