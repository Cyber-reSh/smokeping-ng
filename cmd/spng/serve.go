package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/brightcolor/spng/internal/agenthub"
	"github.com/brightcolor/spng/internal/alerts"
	"github.com/brightcolor/spng/internal/api"
	"github.com/brightcolor/spng/internal/apperr"
	"github.com/brightcolor/spng/internal/auth"
	"github.com/brightcolor/spng/internal/backup"
	"github.com/brightcolor/spng/internal/config"
	"github.com/brightcolor/spng/internal/notify"
	"github.com/brightcolor/spng/internal/privilege"
	"github.com/brightcolor/spng/internal/probe"
	"github.com/brightcolor/spng/internal/scheduler"
	"github.com/brightcolor/spng/internal/secret"
	"github.com/brightcolor/spng/internal/settings"
	"github.com/brightcolor/spng/internal/store"
	"github.com/brightcolor/spng/internal/svc"
	"github.com/brightcolor/spng/internal/trace"
	"github.com/brightcolor/spng/web"
)

// configFlag registers --config, which defaults to the environment variable SPNG_CONFIG.
func configFlag(fs *flag.FlagSet) *string {
	return fs.String("config", os.Getenv("SPNG_CONFIG"), "path of the configuration file (key = value lines); optional")
}

// asDataOwner lets a command that was started as root continue as the owner of the data folder: SQLite creates
// files next to the database, and files of root would stop the service from writing.
func asDataOwner(configFile string) error {
	v, err := config.Load(configFile, os.Getenv, nil)
	if err != nil {
		return err
	}
	if err := privilege.BecomeOwnerOf(v.String("data.dir")); err != nil {
		return apperr.New("data_owner_unusable", fmt.Sprintf("The command could not switch to the owner of the data folder: %v.", err),
			"Run it as the user of the service.")
	}
	return nil
}

// boot opens the database in data.dir and loads the settings. data.dir comes from the configuration file,
// the environment or the default, because the saved settings live inside the database it names.
func boot(ctx context.Context, configFile string) (*store.Store, *settings.Manager, error) {
	first, err := config.Load(configFile, os.Getenv, nil)
	if err != nil {
		return nil, nil, err
	}
	dir := first.String("data.dir")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, apperr.New("data_dir_unusable",
			fmt.Sprintf("The data folder %q could not be created: %v.", dir, err),
			"Create the folder yourself, give the user running Smokeping-ng write access, or change the setting data.dir.")
	}
	st, err := store.Open(filepath.Join(dir, "spng.db"))
	if err != nil {
		return nil, nil, err
	}
	mgr, err := settings.New(ctx, st, configFile, os.Getenv)
	if err != nil {
		st.Close()
		return nil, nil, err
	}
	st.SetConnections(mgr.Current().Int("store.connections"))
	return st, mgr, nil
}

func fail(out io.Writer, err error) int {
	fmt.Fprintln(out, "Smokeping-ng could not start:", err)
	return 1
}

// serve runs the server until ctx ends.
func serve(ctx context.Context, args []string, out io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(out)
	configFile := configFlag(fs)
	serviceName := fs.String("service-name", svc.DefaultName, "name the service manager knows this program by; set by spng install")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if svc.UnderServiceManager() {
		// The service manager starts and stops the server; its stop request replaces the signals.
		return svc.RunAsService(*serviceName, serviceStopWait(*configFile), func(c context.Context) int {
			return serveUntil(c, *configFile, out)
		})
	}
	return serveUntil(ctx, *configFile, out)
}

// serviceStopWait is how long the service manager waits for a clean stop: the shutdown timeout plus a margin.
func serviceStopWait(configFile string) time.Duration {
	v, err := config.Load(configFile, os.Getenv, nil)
	if err != nil {
		return 15 * time.Second
	}
	return v.Duration("server.shutdown_timeout_seconds") + v.Duration("notify.shutdown_wait_seconds") + 5*time.Second
}

func serveUntil(ctx context.Context, configFile string, out io.Writer) int {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	privilege.RaiseNetRaw()
	st, mgr, err := boot(ctx, configFile)
	if err != nil {
		return fail(out, err)
	}
	defer st.Close()
	for _, p := range mgr.Problems() {
		slog.Warn(p)
	}

	vals := mgr.Current()
	authSvc := auth.New(st, vals, time.Now)
	icmp := probe.NewICMP()
	if c, ok := icmp.(io.Closer); ok {
		defer c.Close()
	}
	sched := scheduler.New(st, map[string]probe.Probe{"icmp": icmp, "tcp": probe.NewTCP(), "http": probe.NewHTTP(), "dns": probe.NewDNS(), "imap": probe.NewIMAP(), "jmap": probe.NewJMAP(), "pop3": probe.NewPOP3(), "smtp": probe.NewSMTP(), "ftp": probe.NewFTP(), "ssh": probe.NewSSH(), "sftp": probe.NewSFTP(), "redis": probe.NewRedis(), "postgres": probe.NewPostgres(), "mysql": probe.NewMySQL(), "ldap": probe.NewLDAP(), "ntp": probe.NewNTP(), "tls": probe.NewTLS(), "socket": probe.NewSocket()}, vals, scheduler.RealClock{})
	alarms := alerts.New(st, vals, time.Now)
	sched.SetObserver(alarms)
	sealer, err := secret.LoadOrCreateKey(vals.String("security.key_file"), vals.String("data.dir"))
	if err != nil {
		return fail(out, err)
	}
	sched.SetSecrets(sealer)
	authSvc.SetSealer(sealer)
	sched.SetVersion(version)
	notifier := notify.New(st, notify.Shoutrrr{}, sealer, vals, time.Now)
	tracer := trace.NewService(st, trace.NewRaw(), vals, time.Now)
	defer tracer.Close()
	notifier.SetPaths(tracer)
	notifier.SetHealth(func() []string { return sched.Health().Problems })
	alarms.AddMaintainer(tracer.Maintain)
	alarms.SetSink(alarmSink(tracer, notifier))
	// The first reload ends alarms whose rule or endpoint is gone; the sink has to hear about them.
	if err := alarms.Reload(ctx); err != nil {
		return fail(out, err)
	}
	copies := backup.New(st, vals, time.Now)
	sched.AddProblems(copies.Problems)
	agents := agenthub.New(st, sched, vals, time.Now)
	agents.SetObserver(alarms)
	agents.SetSink(notifier.Event) // an agent that goes offline has no host to trace
	tracer.SetAgentTracers(agents.Tracer)
	mgr.OnChange(func(v config.Values) {
		st.SetConnections(v.Int("store.connections"))
		authSvc.SetValues(v)
		sched.SetValues(v)
		alarms.SetValues(v)
		notifier.SetValues(v)
		tracer.SetValues(v)
		agents.SetValues(v)
		copies.SetValues(v)
	})

	handler := api.NewServer(api.Deps{
		Store: st, Auth: authSvc, Settings: mgr, Scheduler: sched, Alerts: alarms, Notify: notifier, Trace: tracer, Agents: agents, Sealer: sealer, Probe: icmp, Web: web.FS(), Version: version,
	})

	listen := vals.String("server.listen")
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return fail(out, apperr.New("listen_failed",
			fmt.Sprintf("The address %s could not be opened: %v.", listen, err),
			"Another program may already use the port. Change the setting server.listen (environment variable SPNG_SERVER_LISTEN)."))
	}
	srv := newHTTPServer(handler, vals)

	if need, _ := authSvc.NeedsSetup(ctx); need {
		if code, err := authSvc.SetupCode(ctx); err == nil {
			slog.Info("First-run setup is open. Open the page /setup in a browser and enter the setup code. "+
				"You can print the code again with: spng setup-code", "address", ln.Addr().String(), "setup_code", code)
		}
	}
	slog.Info("Smokeping-ng is running", "version", version, "address", ln.Addr().String())

	errc := make(chan error, 2)
	var working sync.WaitGroup // they save and send what is left when the server stops
	working.Add(2)
	go func() {
		defer working.Done()
		if err := sched.Run(ctx); err != nil {
			errc <- err
		}
	}()
	go func() {
		defer working.Done()
		notifier.Run(ctx)
	}()
	go agents.Watch(ctx)
	go copies.Run(ctx)
	go func() {
		if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
			errc <- err
		}
	}()

	code := 0
	select {
	case <-ctx.Done():
	case err := <-errc:
		slog.Error("Smokeping-ng stops because of a problem", "problem", err.Error())
		code = 1
		stop() // the checks and notifications end as after a normal stop, so that nothing finished is lost
	}
	shutdown, cancel := context.WithTimeout(context.Background(), vals.Duration("server.shutdown_timeout_seconds"))
	defer cancel()
	_ = srv.Shutdown(shutdown)
	working.Wait()
	return code
}

// alarmSink hands every alarm that starts or ends on: first to the trace service, so that a trace begins at
// once, then to the notifications, which wait a little for the trace of a started alarm.
func alarmSink(tracer interface{ OnAlarm(store.AlertEvent) }, notifier interface{ Event(store.AlertEvent) }) func(store.AlertEvent) {
	return func(ev store.AlertEvent) {
		tracer.OnAlarm(ev)
		notifier.Event(ev)
	}
}

// setupCode prints the one-time code for the first-run setup.
func setupCode(ctx context.Context, args []string, out io.Writer) int {
	fs := flag.NewFlagSet("setup-code", flag.ContinueOnError)
	fs.SetOutput(out)
	configFile := configFlag(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if err := asDataOwner(*configFile); err != nil {
		return fail(out, err)
	}
	st, mgr, err := boot(ctx, *configFile)
	if err != nil {
		return fail(out, err)
	}
	defer st.Close()
	code, err := auth.New(st, mgr.Current(), time.Now).SetupCode(ctx)
	if errors.Is(err, auth.ErrSetupClosed) {
		fmt.Fprintln(out, "The first-run setup is already complete, so there is no setup code. Sign in with the administrator account.")
		return 0
	}
	if err != nil {
		return fail(out, err)
	}
	fmt.Fprintln(out, code)
	return 0
}

// backupNow makes a copy of the database and the key file and removes the copies beyond backup.keep. It works
// while the server runs.
func backupNow(ctx context.Context, args []string, out io.Writer) int {
	fs := flag.NewFlagSet("backup", flag.ContinueOnError)
	fs.SetOutput(out)
	configFile := configFlag(fs)
	fs.Usage = func() {
		fmt.Fprintln(out, "Usage: spng backup [-config file]")
		fmt.Fprintln(out, "The folder and the number of copies come from the settings backup.dir and backup.keep.")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if err := asDataOwner(*configFile); err != nil {
		return fail(out, err)
	}
	st, mgr, err := boot(ctx, *configFile)
	if err != nil {
		return fail(out, err)
	}
	defer st.Close()
	vals := mgr.Current()
	path, err := backup.Create(ctx, st, vals, time.Now())
	if err != nil {
		fmt.Fprintln(out, "The copy could not be made:", err)
		return 1
	}
	fmt.Fprintf(out, "A copy of the database and the key file is in %s\n", path)
	removed, err := backup.Prune(vals)
	if err != nil {
		fmt.Fprintln(out, "Old copies could not be removed:", err)
		return 1
	}
	switch keep := vals.Int("backup.keep"); len(removed) {
	case 0:
	case 1:
		fmt.Fprintf(out, "1 older copy was removed; the newest %d stay (setting backup.keep).\n", keep)
	default:
		fmt.Fprintf(out, "%d older copies were removed; the newest %d stay (setting backup.keep).\n", len(removed), keep)
	}
	fmt.Fprintf(out, "To go back to it, stop the server, put both files of the copy into the data folder %s and start the server.\n", vals.String("data.dir"))
	return 0
}

// totpReset turns two-step sign-in off for one account, when its authenticator app and recovery codes are lost.
func totpReset(ctx context.Context, args []string, out io.Writer) int {
	fs := flag.NewFlagSet("totp-reset", flag.ContinueOnError)
	fs.SetOutput(out)
	configFile := configFlag(fs)
	fs.Usage = func() {
		fmt.Fprintln(out, "Usage: spng totp-reset [-config file] <user name>")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(out, "Name exactly one account, for example: spng totp-reset admin")
		return 2
	}
	if err := asDataOwner(*configFile); err != nil {
		return fail(out, err)
	}
	st, mgr, err := boot(ctx, *configFile)
	if err != nil {
		return fail(out, err)
	}
	defer st.Close()
	if err := auth.New(st, mgr.Current(), time.Now).ResetTwoFactor(ctx, fs.Arg(0)); err != nil {
		fmt.Fprintln(out, "Two-step sign-in could not be turned off:", err)
		return 1
	}
	fmt.Fprintf(out, "Two-step sign-in is off for %q. The account signs in with its password now and can set up an authenticator app again.\n", fs.Arg(0))
	return 0
}

// newHTTPServer builds the web server with the limits for slow and idle clients of the settings server.*.
func newHTTPServer(handler http.Handler, vals config.Values) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: vals.Duration("server.read_header_timeout_seconds"),
		ReadTimeout:       vals.Duration("server.read_timeout_seconds"),
		WriteTimeout:      vals.Duration("server.write_timeout_seconds"),
		IdleTimeout:       vals.Duration("server.idle_timeout_seconds"),
	}
}
