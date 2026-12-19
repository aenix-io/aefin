// Command aefin serves Ænix's management accounting over a git repository.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/aenix-io/aeman/pkg/gitstore"
	"github.com/aenix-io/aemarket/pkg/platform/assistant"
	"github.com/aenix-io/aemarket/pkg/platform/blobstore"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"

	"github.com/aenix-io/aefin/internal/rates"
	"github.com/aenix-io/aefin/internal/server"
	"github.com/aenix-io/aefin/internal/service"
	"github.com/aenix-io/aefin/internal/store"
	"github.com/aenix-io/aefin/web"
)

var version = "dev"

func main() {
	if err := run(os.Args[1:], os.Getenv, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "aefin:", err)
		os.Exit(1)
	}
}

const usage = `aefin — management accounting of the Ænix entities

Usage:
  aefin serve [flags]   serve the UI, the API and MCP
  aefin version         print the version

Environment (secrets are read from the environment only):
  AEFIN_GIT_TOKEN          the server's credential for the data repository
  AEFIN_SESSION_KEY        encrypts sign-in sessions
  AEFIN_PUBLIC_URL         the public HTTPS origin, for callbacks and CSRF
  AEFIN_OIDC_ISSUER, AEFIN_OIDC_CLIENT_ID, AEFIN_OIDC_CLIENT_SECRET, AEFIN_OIDC_NAME
                           sign-in with an OpenID Connect provider
  AEFIN_GITHUB_CLIENT_ID, AEFIN_GITHUB_CLIENT_SECRET
                           sign-in with GitHub (optional)
  AEFIN_ADMINS             principals that are admins with any policy, e.g. oidc:owner@example.com
  AEFIN_PRODUCTS           sibling products in the sidebar, a JSON list of {"id","label","icon","url","access"}
  AEFIN_CORS_ORIGINS       origins whose browser UI may read GET /api/access, comma-separated
  AEFIN_OPS_TOKEN          the backup job's bearer token for POST /hooks/backup (optional)
  ANTHROPIC_API_KEY        the Claude API key of the personal assistant (optional; without it the assistant says it is not connected)
  AEFIN_ASSISTANT_MODEL    the assistant's model (default claude-fable-5-2); AEFIN_ASSISTANT_EFFORT its effort (default high)
`

func run(args []string, env func(string) string, stderr io.Writer) error {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, usage)
		return nil
	}
	switch args[0] {
	case "serve":
		return serve(args[1:], env, stderr)
	case "version", "--version":
		_, _ = fmt.Fprintln(stderr, version)
		return nil
	case "help", "-h", "--help":
		_, _ = fmt.Fprint(stderr, usage)
		return nil
	}
	_, _ = fmt.Fprint(stderr, usage)
	return fmt.Errorf("unknown command %q", args[0])
}

func serve(args []string, env func(string) string, stderr io.Writer) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	listen := fs.String("listen", envOr(env, "AEFIN_LISTEN", "127.0.0.1:8090"), "the address to listen on")
	repo := fs.String("repo", env("AEFIN_REPO"), "the data repository's URL (a local path, file:// or https://)")
	dataDir := fs.String("data-dir", envOr(env, "AEFIN_DATA_DIR", "./data"), "where the clone, sessions and files live")
	filesDir := fs.String("files-dir", env("AEFIN_FILES_DIR"), "the uploaded files' store (default <data-dir>/files)")
	devLogin := fs.String("dev-login", "", "sign every visitor in as this user with all rights (loopback only)")
	devAssistant := fs.Bool("dev-assistant-fake", false, "answer the assistant with a scripted model over the real tools (loopback only)")
	committer := fs.String("committer", envOr(env, "AEFIN_COMMITTER", "aefin <aefin@aenix.io>"), "the commits' committer, \"Name <email>\"")
	authorEmail := fs.String("author-email", envOr(env, "AEFIN_AUTHOR_EMAIL", "{login}@aefin"), "a commit's author address; {login} is the actor")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *repo == "" {
		return errors.New("--repo (AEFIN_REPO) is required")
	}
	if (*devLogin != "" || *devAssistant) && !server.IsLoopback(*listen) {
		return server.ErrNotLoopback
	}
	if *filesDir == "" {
		*filesDir = filepath.Join(*dataDir, "files")
	}
	name, mail, ok := strings.Cut(*committer, "<")
	if !ok {
		return fmt.Errorf("committer %q: want \"Name <email>\"", *committer)
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	slog.SetDefault(log)

	remote := gitstore.Remote{URL: *repo}
	if tok := env("AEFIN_GIT_TOKEN"); tok != "" {
		user := "x-access-token"
		if !strings.Contains(strings.ToLower(*repo), "github") {
			user = "oauth2"
		}
		remote.Auth = &githttp.BasicAuth{Username: user, Password: tok}
	}
	tpl := *authorEmail
	opts := gitstore.Options{
		Committer:   gitstore.Identity{Name: strings.TrimSpace(name), Email: strings.TrimSuffix(strings.TrimSpace(mail), ">")},
		AuthorEmail: func(login string) string { return strings.ReplaceAll(tpl, "{login}", login) },
	}
	openCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	st, err := store.Open(openCtx, store.Options{Dir: filepath.Join(*dataDir, "fin"), Remote: remote, Git: opts, Log: log, Init: service.Initial()})
	if err != nil {
		return err
	}
	blobs, err := blobstore.New(*filesDir)
	if err != nil {
		return err
	}
	svc := service.New(st, blobs, log, nil)
	svc.Rates = rates.New()
	var products []service.Link
	if p := strings.TrimSpace(env("AEFIN_PRODUCTS")); p != "" {
		if err := json.Unmarshal([]byte(p), &products); err != nil {
			return fmt.Errorf("AEFIN_PRODUCTS is not a JSON list of products: %w", err)
		}
	}
	svc.Products = products
	ui, err := web.DistFS()
	if err != nil {
		log.Warn("the UI is not built into this binary", "err", err)
	}
	srv := server.New(server.Config{
		SessionKey: env("AEFIN_SESSION_KEY"), SessionFile: filepath.Join(*dataDir, "sessions"),
		GitHubClientID: env("AEFIN_GITHUB_CLIENT_ID"), GitHubClientSecret: env("AEFIN_GITHUB_CLIENT_SECRET"),
		OIDCIssuer: env("AEFIN_OIDC_ISSUER"), OIDCClientID: env("AEFIN_OIDC_CLIENT_ID"), OIDCClientSecret: env("AEFIN_OIDC_CLIENT_SECRET"),
		OIDCName: env("AEFIN_OIDC_NAME"), OIDCHostedDomain: env("AEFIN_OIDC_HOSTED_DOMAIN"),
		Admins: split(env("AEFIN_ADMINS")), DevLogin: *devLogin, PublicURL: env("AEFIN_PUBLIC_URL"),
		Products: products, CORSOrigins: split(env("AEFIN_CORS_ORIGINS")), OpsToken: env("AEFIN_OPS_TOKEN"),
		Assistant: assistantConfig(env, *devAssistant, st, *filesDir),
		UI:        ui, Logger: log,
	}, svc)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan struct{})
	go func() { st.Run(ctx); close(done) }()
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	hs := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- hs.Serve(ln) }()
	if *devLogin != "" {
		log.Warn("dev login: every visitor is " + *devLogin + " with every right")
	}
	log.Info("aefin listening", "addr", "http://"+ln.Addr().String()+"/", "version", version)
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	srv.SetDraining()
	shut, cancelShut := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelShut()
	_ = hs.Shutdown(shut)
	<-done
	if err := st.Sync(shut); err != nil {
		log.Warn("the last push failed; the commits stay in the clone", "err", err)
	}
	return nil
}

func envOr(env func(string) string, k, def string) string {
	if v := strings.TrimSpace(env(k)); v != "" {
		return v
	}
	return def
}

func split(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// assistantConfig is the assistant's model (the scripted one for a local
// demo, Claude when ANTHROPIC_API_KEY is set, none otherwise), the users'
// spaces in the data repository and the conversations under the files.
func assistantConfig(env func(string) string, fake bool, st *store.Store, filesDir string) server.AssistantConfig {
	model, id := assistant.FromEnv(env, "AEFIN")
	if fake {
		model, id = server.DemoAssistant(), "demo"
	}
	return server.AssistantConfig{Model: model, ModelID: id, Spaces: &assistant.GitSpaces{DB: st.DB()}, Dir: filepath.Join(filesDir, "assistant")}
}
