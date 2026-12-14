// Command wildcall is the WILDCALL engine: it generates the world, runs the
// simulation and serves the web client over HTTP + WebSocket (docs/contract.md §6).
//
//	wildcall [-addr 127.0.0.1:8080] [-seed <text>] [-save <dir>] [-daylen <seconds>]
//	         [-dev] [-open] [-parent-stdin]
//
// With -server it is the multiplayer world server instead (internal/worldserver):
//
//	wildcall -server [-listen :47800] [-state <dir>] [-seed <word>] [-name <server name>]
//	                 [-password-file <path>] [-max-players 8] [-daylen <seconds>]
//	wildcall -server -set-password [-state <dir>]   (reads one line from stdin)
//
// The server also reads WILDCALL_SERVER_PASSWORD (the password, held in memory only),
// _BIND (default all interfaces; use 127.0.0.1 behind a tunnel), _PORT (47800),
// _LISTEN (host:port, instead of BIND+PORT), _STATE, _NAME, _SEED, _MAX_PLAYERS,
// _PASSWORD_FILE and WILDCALL_LOG_FORMAT=json. It answers GET /healthz and the
// WebSocket /link; behind a TLS-terminating proxy players connect with wss://.
//
// As soon as the engine accepts connections it prints exactly one line to stdout:
//
//	WILDCALL_LISTENING http://127.0.0.1:<port>
//
// Everything else (diagnostics, timings) goes to stderr.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"github.com/Rik-Stokmans/wildcall/internal/game"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
	"github.com/Rik-Stokmans/wildcall/internal/save"
	"github.com/Rik-Stokmans/wildcall/internal/server"
	"github.com/Rik-Stokmans/wildcall/internal/worldserver"
)

func main() {
	start := time.Now()
	addr := flag.String("addr", "127.0.0.1:8080", "listen address (host:port; port 0 picks a free one)")
	seed := flag.String("seed", os.Getenv("WILDCALL_SERVER_SEED"), "world seed used when no save exists yet (text or number; empty = random; env WILDCALL_SERVER_SEED for -server)")
	saveDir := flag.String("save", "", "save directory (default: <user config dir>/Wildcall)")
	// 0 = the engine's default day (env.DefaultDayLen), so the flag never pins an
	// older length when the default changes.
	dayLen := flag.Float64("daylen", 0, "real seconds per in-game day (0 = the default day length)")
	version := flag.Bool("version", false, "print the wire version and build, then exit")
	dev := flag.Bool("dev", false, "serve web/ from disk and enable debug commands")
	open := flag.Bool("open", false, "open the system browser (development)")
	parentStdin := flag.Bool("parent-stdin", false, "exit (after saving) when stdin reaches EOF")
	// The world server (docs/contract.md MP.6): the shared birds, clock and weather of
	// a multiplayer game; players' own engines link to it.
	serverMode := flag.Bool("server", false, "run the multiplayer world server instead of the game")
	// Every -server option also reads an environment variable (WILDCALL_SERVER_*, see
	// serverEnv); a flag on the command line wins over the variable.
	env := serverEnv(os.Getenv)
	listen := flag.String("listen", env.listen, "-server: listen address (host:port); env WILDCALL_SERVER_LISTEN, or _BIND + _PORT")
	stateDir := flag.String("state", env.state, "-server: state directory (default: <user config dir>/WildcallServer); env WILDCALL_SERVER_STATE")
	serverName := flag.String("name", env.name, "-server: the server's name players see (default \"Wildcall\"; stored); env WILDCALL_SERVER_NAME")
	passwordFile := flag.String("password-file", env.passwordFile, "-server: file whose first line is the password; env WILDCALL_SERVER_PASSWORD_FILE")
	maxPlayers := flag.Int("max-players", env.maxPlayers, "-server: most players at once, 1-16 (default 8; stored); env WILDCALL_SERVER_MAX_PLAYERS")
	logFormat := flag.String("log-format", env.logFormat, "-server: log format, text or json; env WILDCALL_LOG_FORMAT")
	setPassword := flag.Bool("set-password", false, "-server: read a new password from stdin, store it and exit")
	flag.Parse()
	if *version {
		fmt.Printf("wildcall wire %s link %d build %s\n", proto.Version, proto.LinkProtocol, proto.BuildInfo())
		return
	}
	if *serverMode || *setPassword {
		os.Exit(runServer(*setPassword, *logFormat, worldserver.Options{
			Listen: *listen, StateDir: *stateDir, Seed: *seed, Name: *serverName, PasswordFile: *passwordFile,
			Password:   os.Getenv("WILDCALL_SERVER_PASSWORD"),
			MaxPlayers: *maxPlayers, DayLen: float32(*dayLen),
		}))
	}

	logger := log.New(os.Stderr, "wildcall: ", log.Ltime|log.Lmicroseconds)
	logf := logger.Printf

	if err := run(start, *addr, *seed, *saveDir, float32(*dayLen), *dev, *open, *parentStdin, logf); err != nil {
		logger.Printf("fatal: %v", err)
		os.Exit(1)
	}
}

func run(start time.Time, addr, seed, saveDir string, dayLen float32, dev, open, parentStdin bool, logf func(string, ...any)) error {
	since := func() string { return time.Since(start).Round(time.Millisecond).String() }

	if saveDir == "" {
		cfg, err := os.UserConfigDir()
		if err != nil {
			return fmt.Errorf("no -save given and no user config directory: %w", err)
		}
		saveDir = filepath.Join(cfg, "Wildcall")
	}
	if !(dayLen >= 0) || dayLen > 1e6 {
		return fmt.Errorf("-daylen must be a positive number of seconds (or 0 for the default)")
	}
	store, err := save.Open(saveDir)
	if err != nil {
		return err
	}
	logf("wildcall build %s (wire %s, %s/%s)", proto.BuildInfo(), proto.Version, runtime.GOOS, runtime.GOARCH)
	logf("save dir %s", store.Dir())

	// Bind first so a bad address fails fast, but announce only once serving.
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	logf("[%s] bound %s", since(), ln.Addr())

	sess, err := game.New(game.Config{Store: store, Dev: dev, DayLen: dayLen, Seed: seed, Logf: logf})
	if err != nil {
		ln.Close()
		return err
	}
	logf("[%s] world ready: seed %d, %d birds active", since(), sess.Seed(), sess.Sim().Count())
	for _, e := range game.ValidateCatalogs(sess.HomePOIIDs()) {
		logf("catalog: %v", e)
	}

	runner := game.NewRunner(sess)
	srv := server.New(server.Options{Runner: runner, Dev: dev, WebDir: findWebDir(), Logf: logf})
	httpSrv := &http.Server{Handler: srv, ReadHeaderTimeout: 10 * time.Second}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	simDone := make(chan struct{})
	go func() { runner.Run(ctx); close(simDone) }()

	serveErr := make(chan error, 1)
	go func() { serveErr <- httpSrv.Serve(ln) }()

	url := "http://" + listenURLHost(ln.Addr())
	fmt.Fprintln(os.Stdout, "WILDCALL_LISTENING "+url)
	logf("[%s] listening on %s (dev=%v)", since(), url, dev)
	if open {
		openBrowser(url, logf)
	}

	// Stop on a signal, on stdin EOF (-parent-stdin) or when the server fails.
	stop := make(chan string, 2)
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() { s := <-sig; stop <- "signal " + s.String() }()
	if parentStdin {
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			stop <- "stdin closed"
		}()
	}
	var runErr error
	select {
	case why := <-stop:
		logf("shutting down: %s", why)
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			runErr = err
		}
	}

	// Graceful shutdown: stop accepting, close the WebSockets, let the simulation
	// drain its queue and save.
	sctx, scancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer scancel()
	_ = httpSrv.Shutdown(sctx)
	srv.CloseAll()
	cancel()
	select {
	case <-simDone:
		logf("saved; bye")
	case <-time.After(10 * time.Second):
		logf("simulation did not stop in time")
	}
	return runErr
}

// listenURLHost renders the bound address for the announcement line. A wildcard
// bind is announced as loopback (the desktop shell connects locally).
func listenURLHost(a net.Addr) string {
	ta, ok := a.(*net.TCPAddr)
	if !ok {
		return a.String()
	}
	host := "127.0.0.1"
	if ta.IP != nil && !ta.IP.IsUnspecified() {
		host = ta.IP.String()
		if ta.IP.To4() == nil {
			host = "[" + host + "]"
		}
	}
	return host + ":" + strconv.Itoa(ta.Port)
}

// findWebDir locates the client sources on disk for -dev: ./web, or a web/
// directory beside or above the executable or the working directory.
func findWebDir() string {
	var roots []string
	if wd, err := os.Getwd(); err == nil {
		roots = append(roots, wd)
	}
	if exe, err := os.Executable(); err == nil {
		roots = append(roots, filepath.Dir(exe))
	}
	for _, r := range roots {
		dir := r
		for i := 0; i < 5; i++ {
			cand := filepath.Join(dir, "web")
			if fi, err := os.Stat(filepath.Join(cand, "index.html")); err == nil && !fi.IsDir() {
				return cand
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	return "web"
}

func openBrowser(url string, logf func(string, ...any)) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		logf("open browser: %v", err)
	}
}
