// Package server serves aefin's HTTP surface: the sign-in, the REST API,
// MCP and the UI.
package server

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aenix-io/aemarket/pkg/platform/assistant"
	"github.com/aenix-io/aemarket/pkg/platform/authn"
	"github.com/aenix-io/aemarket/pkg/platform/problem"

	"github.com/aenix-io/aefin/internal/api"
	"github.com/aenix-io/aefin/internal/mcptools"
	"github.com/aenix-io/aefin/internal/service"
)

// Config is what the server needs besides the service.
type Config struct {
	SessionKey, SessionFile                                                string
	GitHubClientID, GitHubClientSecret                                     string
	OIDCIssuer, OIDCClientID, OIDCClientSecret, OIDCName, OIDCHostedDomain string
	Admins                                                                 []string
	DevLogin                                                               string
	PublicURL                                                              string
	// Products are the sibling products in the sidebar; their origins join
	// connect-src, since the UI asks each one's access URL.
	Products []service.Link
	// CORSOrigins may read GET /api/access with the visitor's session.
	CORSOrigins []string
	// OpsToken authenticates the backup job's POST /hooks/backup.
	OpsToken string
	// Assistant is where the personal assistant keeps the users' spaces,
	// proposals and alerts.
	Assistant AssistantConfig
	UI        fs.FS
	Logger    *slog.Logger
}

// Server serves aefin.
type Server struct {
	draining atomic.Bool
	cfg      Config
	svc      *service.Service
	gate     *authn.Gate
	handler  http.Handler

	backupMu sync.Mutex
	backup   map[string]any
	// assistant serves the users' spaces and proposals to the UI and the
	// assistant's tools and prompts over /mcp.
	assistant *assistant.Assistant
}

// New builds the server.
func New(cfg Config, svc *service.Service) *Server {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	s := &Server{cfg: cfg, svc: svc}
	s.assistant = s.newAssistant()
	s.gate = authn.New(authn.Config{
		Product:    "aefin",
		SignInText: "Sign in to the finances of Ænix",
		SessionKey: cfg.SessionKey, SessionFile: cfg.SessionFile,
		GitHubClientID: cfg.GitHubClientID, GitHubClientSecret: cfg.GitHubClientSecret,
		OIDCIssuer: cfg.OIDCIssuer, OIDCClientID: cfg.OIDCClientID, OIDCClientSecret: cfg.OIDCClientSecret,
		OIDCName: cfg.OIDCName, OIDCHostedDomain: cfg.OIDCHostedDomain,
		Admins: cfg.Admins, DevLogin: cfg.DevLogin, PublicURL: cfg.PublicURL, Logger: cfg.Logger,
		Policy:    svc.AccessPolicy,
		SetPolicy: svc.SetAccessPolicy,
		Audit: func(actor, kind, provider, detail string) {
			svc.RecordAudit(actor, kind, provider, 0, detail)
		},
	})
	mux := http.NewServeMux()
	s.gate.Register(mux)
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /readyz", s.readyz)
	mux.HandleFunc("POST /hooks/backup", s.backupHook)
	h := api.New(svc, s.visitor)
	h.LastBackup = s.lastBackup
	h.Register(mux)
	mux.Handle("/mcp", s.mcpHandler())
	s.assistant.Register(mux, s.assistantCaller)
	mux.HandleFunc("/", s.serveUI)
	csp := appCSP(origins(cfg.Products))
	s.handler = authn.CORS(cfg.CORSOrigins, []string{"/api/access"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("X-Frame-Options", "DENY")
		hd.Set("Content-Security-Policy", csp)
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("Referrer-Policy", "same-origin")
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, api.MaxUpload+2<<20)
		}
		if strings.HasPrefix(r.URL.Path, "/api/") && !strings.HasPrefix(r.URL.Path, "/api/access/") && !s.guardAPI(w, r) {
			return
		}
		mux.ServeHTTP(w, r)
	}))
	return s
}

// AppCSP is the policy of the application's pages.
const AppCSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; frame-src 'self'; " +
	"worker-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'"

func appCSP(origins []string) string {
	if len(origins) == 0 {
		return AppCSP
	}
	return strings.Replace(AppCSP, "connect-src 'self';", "connect-src 'self' "+strings.Join(origins, " ")+";", 1)
}

func origins(ps []service.Link) []string {
	var out []string
	for _, p := range ps {
		for _, raw := range []string{p.Access, p.URL} {
			if u, err := url.Parse(raw); err == nil && u.Scheme != "" && u.Host != "" {
				out = append(out, u.Scheme+"://"+u.Host)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Handler is the server's handler.
func (s *Server) Handler() http.Handler { return s.handler }

// SetDraining makes /readyz answer 503.
func (s *Server) SetDraining() { s.draining.Store(true) }

func visitorOf(id authn.Identity) service.Visitor {
	return service.Visitor{Login: id.Login, View: id.View, Edit: id.Edit, Admin: id.Admin, MCP: id.Bearer}
}

func (s *Server) visitor(r *http.Request) (service.Visitor, error) {
	id, err := s.gate.Visitor(r)
	if err != nil {
		return service.Visitor{}, err
	}
	return visitorOf(id), nil
}

func (s *Server) guardAPI(w http.ResponseWriter, r *http.Request) bool {
	v, err := s.visitor(r)
	if err != nil {
		problem.Write(w, http.StatusUnauthorized, "notAuthenticated", "Sign in to aefin.")
		return false
	}
	if r.URL.Path == "/api/access" && r.Method == http.MethodGet {
		return true
	}
	if !v.View {
		problem.Write(w, http.StatusForbidden, "noAccess", "Your account has no access to the finances. Ask an administrator.")
		return false
	}
	write := r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions
	if write && s.cfg.DevLogin == "" && !s.gate.SameOrigin(r) {
		problem.Write(w, http.StatusForbidden, "originRefused", "The request came from another site and was refused.")
		return false
	}
	return true
}

func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	out := map[string]any{"status": "ok"}
	st := s.svc.StatusOf(nil)
	if st.Sync != "ok" {
		out["sync"] = "synchronization pending"
	}
	if len(st.BrokenFiles) > 0 {
		out["status"] = "degraded"
		var files []string
		for _, f := range st.BrokenFiles {
			files = append(files, f.Path)
		}
		out["broken_files"] = files
	}
	if st.Repository.State != "ok" {
		// What it is stays behind the sign-in, in /api/status.
		out["status"] = "degraded"
		out["repository"] = st.Repository.State
	}
	problem.JSON(w, http.StatusOK, out)
}

func (s *Server) readyz(w http.ResponseWriter, _ *http.Request) {
	if s.draining.Load() {
		problem.JSON(w, http.StatusServiceUnavailable, map[string]string{"status": "draining"})
		return
	}
	out := map[string]string{"status": "ready"}
	if st := s.svc.RepositoryStatus().State; st != "ok" {
		// Said, not failed: this is the only instance.
		out["repository"] = st
	}
	problem.JSON(w, http.StatusOK, out)
}

// backupHook records the backup job's report (bearer OpsToken).
func (s *Server) backupHook(w http.ResponseWriter, r *http.Request) {
	if s.cfg.OpsToken == "" {
		problem.Write(w, http.StatusNotFound, "unknownRoute", "Backup reports are not switched on (AEFIN_OPS_TOKEN).")
		return
	}
	scheme, got, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare([]byte(strings.TrimSpace(got)), []byte(s.cfg.OpsToken)) != 1 {
		w.Header().Set("WWW-Authenticate", `Bearer realm="aefin"`)
		problem.Write(w, http.StatusUnauthorized, "notAuthenticated", "The token does not match AEFIN_OPS_TOKEN.")
		return
	}
	var in map[string]any
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in); err != nil {
		problem.Write(w, http.StatusBadRequest, "badBody", "The body is not a JSON backup report.")
		return
	}
	in["received_at"] = time.Now().UTC().Format(time.RFC3339)
	s.backupMu.Lock()
	s.backup = in
	s.backupMu.Unlock()
	s.svc.RecordAudit("ops", "backup", "backup", 0, strings.TrimSpace(stringOf(in["status"])+" "+stringOf(in["detail"])))
	problem.JSON(w, http.StatusOK, map[string]bool{"recorded": true})
}

func stringOf(v any) string {
	s, _ := v.(string)
	return s
}

func (s *Server) lastBackup() map[string]any {
	s.backupMu.Lock()
	defer s.backupMu.Unlock()
	return s.backup
}

// mcpHandler serves the MCP tools and prompts to a bearer principal: aefin's
// and the assistant's.
func (s *Server) mcpHandler() http.Handler {
	inner := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		id, _ := authn.IdentityFrom(r.Context())
		v := visitorOf(id)
		v.MCP = true
		srv := mcp.NewServer(&mcp.Implementation{Name: "aefin", Version: "1"}, nil)
		mcptools.AddTools(srv, s.svc, func(context.Context) (service.Visitor, error) { return v, nil })
		// The employee's own Claude: their personal space, proposals and
		// prompts, with their rights.
		s.assistant.AddMCP(srv, s.callerOf(v))
		return srv
	}, &mcp.StreamableHTTPOptions{Stateless: true, DisableLocalhostProtection: true})
	return s.gate.MCP(inner)
}

func (s *Server) serveUI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	v, err := s.visitor(r)
	if err != nil {
		http.Redirect(w, r, "/auth/login?return="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
		return
	}
	if !v.View {
		problem.Write(w, http.StatusForbidden, "noAccess", "Your account has no access to the finances. Ask an administrator.")
		return
	}
	if s.cfg.UI == nil {
		http.Error(w, "this binary was built without the UI", http.StatusNotFound)
		return
	}
	rel := strings.TrimPrefix(r.URL.Path, "/")
	if rel != "" && !strings.HasSuffix(rel, "/") {
		if data, err := fs.ReadFile(s.cfg.UI, path.Clean(rel)); err == nil {
			if strings.HasPrefix(rel, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			http.ServeContent(w, r, rel, time.Time{}, bytes.NewReader(data))
			return
		}
		if strings.HasPrefix(rel, "assets/") {
			http.NotFound(w, r)
			return
		}
	}
	data, err := fs.ReadFile(s.cfg.UI, "index.html")
	if err != nil {
		http.Error(w, "this binary was built without the UI", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}

// ErrNotLoopback refuses a dev login on an address others can reach.
var ErrNotLoopback = errors.New("--dev-login grants every right without a sign-in; it is refused unless --listen is a loopback address")

// IsLoopback reports whether a listen address only takes local connections.
func IsLoopback(listen string) bool {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
