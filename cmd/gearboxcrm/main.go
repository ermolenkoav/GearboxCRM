// Command gearboxcrm: the web server and operator CLI.
//
//	gearboxcrm [serve]                         run the server (migrations applied on start)
//	gearboxcrm migrate up|status               database migrations
//	gearboxcrm user create --login L --name N [--admin]   password from stdin
//	gearboxcrm user passwd --login L           password from stdin
//	gearboxcrm health                          exit 0 if the server is healthy (container healthcheck)
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // distroless/minimal hosts may lack /usr/share/zoneinfo

	"golang.org/x/crypto/acme/autocert"
	"golang.org/x/term"

	"gearboxcrm/internal/adapters/pg"
	"gearboxcrm/internal/adapters/web"
	"gearboxcrm/internal/app"
	"gearboxcrm/internal/bootstrap"
	"gearboxcrm/internal/domain"
	"gearboxcrm/internal/platform/config"
	"gearboxcrm/internal/platform/metrics"
	"gearboxcrm/internal/platform/telemetry"
)

var version = "dev"

func main() {
	cfgPath := os.Getenv("GB_CONFIG")
	if cfgPath == "" {
		cfgPath = "config.yaml"
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		fatal(err)
	}
	flushLogs = setupLogging(cfg)
	defer flushLogs()

	args := os.Args[1:]
	cmd := "serve"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch cmd {
	case "serve":
		err = serve(ctx, cfg)
	case "migrate":
		err = migrate(ctx, cfg, args)
	case "user":
		err = user(ctx, cfg, args)
	case "health":
		err = health(cfg)
	case "version":
		fmt.Println(version)
	default:
		err = fmt.Errorf("unknown command %q (serve, migrate, user, health, version)", cmd)
	}
	if err != nil {
		fatal(err)
	}
}

// flushLogs sends buffered OTLP log records; fatal calls it because os.Exit skips defers.
var flushLogs = func() {}

func fatal(err error) {
	slog.Error("fatal", "err", err)
	flushLogs()
	os.Exit(1)
}

// setupLogging: stderr (text locally, JSON in prod) and, when OTEL_EXPORTER_OTLP_ENDPOINT is
// set (make run), OTLP to the shared collector in ../DataBases.
func setupLogging(cfg config.Config) (flush func()) {
	var h slog.Handler = slog.NewTextHandler(os.Stderr, nil)
	if cfg.Prod() {
		h = slog.NewJSONHandler(os.Stderr, nil)
	}
	log, shutdown := telemetry.Logger(context.Background(), h,
		telemetry.Options{Service: "gearboxcrm", Version: version, Level: slog.LevelInfo})
	slog.SetDefault(log)
	return func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = shutdown(ctx)
	}
}

func open(ctx context.Context, cfg config.Config) (*pg.DB, *bootstrap.Services, error) {
	d, err := pg.Open(ctx, cfg.Database.URL, cfg.Database.MaxConns)
	if err != nil {
		return nil, nil, err
	}
	svc := bootstrap.New(d, bootstrap.Options{
		Clock:    app.SystemClock{Loc: cfg.Location()},
		Timezone: cfg.Timezone,
		Auth:     app.AuthConfig{IdleTTL: cfg.Session.IdleTTL, AbsoluteTTL: cfg.Session.AbsoluteTTL},
	})
	return d, svc, nil
}

func serve(ctx context.Context, cfg config.Config) error {
	d, svc, err := open(ctx, cfg)
	if err != nil {
		return err
	}
	defer d.Close()
	if err := d.Migrate(ctx); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	metrics.BuildInfo.WithLabelValues(version).Set(1)
	metrics.Gauge("active_sessions", "Sessions not yet expired.", func() float64 {
		c, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		n, _ := svc.Sessions.CountActiveSessions(c) // on error 0; db_up tells why
		return float64(n)
	})
	metrics.Gauge("db_up", "Whether PostgreSQL answers a ping.", func() float64 {
		c, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if d.Ping(c) != nil {
			return 0
		}
		return 1
	})

	useTLS := cfg.TLS.Domain != ""
	ws, err := web.New(svc, web.Options{Secure: useTLS, Dev: !cfg.Prod(), Version: version, Clock: app.SystemClock{Loc: cfg.Location()}})
	if err != nil {
		return err
	}
	ops := opsHandler(d)
	appHandler := ws.Handler()
	if cfg.OpsAddr == "" { // dev: one listener; Prometheus scrapes /metrics here
		root := http.NewServeMux()
		root.Handle("/", appHandler)
		root.Handle("GET /metrics", ops)
		root.Handle("GET /healthz", ops)
		root.Handle("GET /readyz", ops)
		appHandler = root
	}

	go purgeSessions(ctx, svc)

	var servers []*http.Server
	failed := make(chan error, 3) // one slot per listener
	start := func(s *http.Server, run func() error) {
		servers = append(servers, s)
		go func() {
			if err := run(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				failed <- fmt.Errorf("listener %s: %w", s.Addr, err)
			}
		}()
	}
	if cfg.OpsAddr != "" {
		s := &http.Server{Addr: cfg.OpsAddr, Handler: ops, ReadHeaderTimeout: 5 * time.Second}
		start(s, s.ListenAndServe)
	}
	if useTLS {
		m := &autocert.Manager{Prompt: autocert.AcceptTOS, HostPolicy: autocert.HostWhitelist(cfg.TLS.Domain),
			Cache: autocert.DirCache(cfg.TLS.CacheDir), Email: cfg.TLS.Email}
		httpsSrv := &http.Server{Addr: ":443", Handler: appHandler, TLSConfig: m.TLSConfig(), ReadHeaderTimeout: 10 * time.Second,
			ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 120 * time.Second}
		start(httpsSrv, func() error { return httpsSrv.ListenAndServeTLS("", "") })
		httpSrv := &http.Server{Addr: ":80", Handler: m.HTTPHandler(nil), ReadHeaderTimeout: 5 * time.Second}
		start(httpSrv, httpSrv.ListenAndServe)
		slog.Info("serving with TLS", "domain", cfg.TLS.Domain, "version", version)
	} else {
		s := &http.Server{Addr: cfg.Addr, Handler: appHandler, ReadHeaderTimeout: 10 * time.Second,
			ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 120 * time.Second}
		start(s, s.ListenAndServe)
		slog.Info("serving", "addr", "http://"+cfg.Addr, "version", version)
	}
	var failure error // a dead listener stops the process with a non-zero exit code
	select {
	case <-ctx.Done():
	case failure = <-failed:
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, s := range servers {
		_ = s.Shutdown(shutdown)
	}
	return failure
}

// opsHandler: /metrics, /healthz (process alive), /readyz (database reachable).
func opsHandler(d *pg.DB) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", metrics.Handler())
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok")) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := d.Ping(ctx); err != nil {
			http.Error(w, "db unavailable", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ready"))
	})
	return mux
}

func purgeSessions(ctx context.Context, svc *bootstrap.Services) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if n, err := svc.Auth.PurgeExpired(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("purge sessions", "err", err)
		} else if n > 0 {
			slog.Info("expired sessions purged", "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func migrate(ctx context.Context, cfg config.Config, args []string) error {
	d, err := pg.Open(ctx, cfg.Database.URL, 2)
	if err != nil {
		return err
	}
	defer d.Close()
	sub := "up"
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "up":
		if err := d.Migrate(ctx); err != nil {
			return err
		}
		fmt.Println("migrations applied")
	case "status":
		lines, err := d.MigrationStatus(ctx)
		if err != nil {
			return err
		}
		fmt.Println(strings.Join(lines, "\n"))
	default:
		return fmt.Errorf("migrate %s: want up|status", sub)
	}
	return nil
}

func user(ctx context.Context, cfg config.Config, args []string) error {
	if len(args) == 0 {
		return errors.New("user create|passwd")
	}
	fs := flag.NewFlagSet("user", flag.ContinueOnError)
	login := fs.String("login", "", "login")
	name := fs.String("name", "", "display name")
	admin := fs.Bool("admin", false, "administrator role")
	locale := fs.String("locale", "ru", "ru|en")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *login == "" {
		return errors.New("--login is required")
	}
	d, svc, err := open(ctx, cfg)
	if err != nil {
		return err
	}
	defer d.Close()
	if err := d.Migrate(ctx); err != nil {
		return err
	}
	pw, err := readPassword()
	if err != nil {
		return err
	}
	switch args[0] {
	case "create":
		role := domain.RoleMaster
		if *admin {
			role = domain.RoleAdmin
		}
		if *name == "" {
			*name = *login
		}
		u, err := svc.Auth.CreateUserCLI(ctx, domain.NewUser{Login: *login, DisplayName: *name, Password: pw, Role: role, Locale: *locale})
		if err != nil {
			return err
		}
		fmt.Printf("user %s (%s) created, id %d\n", u.Login, u.Role, u.ID)
	case "passwd":
		if err := svc.Auth.ResetPasswordCLI(ctx, *login, pw); err != nil {
			return err
		}
		fmt.Println("password changed, sessions terminated")
	default:
		return fmt.Errorf("user %s: want create|passwd", args[0])
	}
	return nil
}

// readPassword reads from the terminal without echo, or a line from piped stdin.
func readPassword() (string, error) {
	if term.IsTerminal(int(os.Stdin.Fd())) {
		fmt.Fprint(os.Stderr, "password: ")
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		return string(b), err
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func health(cfg config.Config) error {
	addr := cfg.OpsAddr
	if addr == "" {
		addr = cfg.Addr
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/readyz", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unhealthy: %s", resp.Status)
	}
	return nil
}
