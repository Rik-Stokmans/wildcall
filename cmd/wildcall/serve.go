package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/Rik-Stokmans/wildcall/internal/proto"
	"github.com/Rik-Stokmans/wildcall/internal/worldserver"
)

// serverEnvVars are the defaults of the -server flags read from the environment.
type serverEnvVars struct {
	listen, state, name, passwordFile, logFormat string
	maxPlayers                                   int
}

// serverEnv reads the WILDCALL_SERVER_* variables through get (os.Getenv, or a fake
// in tests). WILDCALL_SERVER_LISTEN wins over WILDCALL_SERVER_BIND + _PORT.
func serverEnv(get func(string) string) serverEnvVars {
	e := serverEnvVars{
		state: get("WILDCALL_SERVER_STATE"), name: get("WILDCALL_SERVER_NAME"),
		passwordFile: get("WILDCALL_SERVER_PASSWORD_FILE"), logFormat: get("WILDCALL_LOG_FORMAT"),
	}
	e.listen = get("WILDCALL_SERVER_LISTEN")
	if e.listen == "" {
		port := get("WILDCALL_SERVER_PORT")
		if port == "" {
			port = strconv.Itoa(proto.LinkDefaultPort)
		}
		e.listen = get("WILDCALL_SERVER_BIND") + ":" + port
		if strings.Contains(get("WILDCALL_SERVER_BIND"), ":") { // an IPv6 address
			e.listen = "[" + get("WILDCALL_SERVER_BIND") + "]:" + port
		}
	}
	if n, err := strconv.Atoi(get("WILDCALL_SERVER_MAX_PLAYERS")); err == nil {
		e.maxPlayers = n
	}
	return e
}

// runServer is `wildcall -server` (docs/contract.md MP.6). Stdout carries only the
// WILDCALL_SERVER_* lines (and "Password set."); everything else goes to stderr.
func runServer(setPassword bool, logFormat string, opt worldserver.Options) int {
	logger := log.New(os.Stderr, "wildcall-server: ", log.LstdFlags)
	logf := logger.Printf
	if strings.EqualFold(logFormat, "json") {
		// One JSON object per line on stderr: {"time","level","msg","component"}.
		sl := slog.New(slog.NewJSONHandler(os.Stderr, nil)).With("component", "wildcall-server")
		logger = log.New(io.Discard, "", 0)
		logf = func(format string, args ...any) {
			msg := fmt.Sprintf(format, args...)
			lvl := slog.LevelInfo
			if strings.HasPrefix(msg, "wrong password") || strings.HasPrefix(msg, "refused") || strings.HasPrefix(msg, "dropping") {
				lvl = slog.LevelWarn
			}
			sl.Log(context.Background(), lvl, msg)
		}
	}
	if setPassword {
		if err := worldserver.SetPassword(opt.StateDir, os.Stdin, os.Stdout); err != nil {
			logf("set password: %v", err)
			return 1
		}
		return 0
	}
	opt.Logf = logf
	opt.Stdout = os.Stdout
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := worldserver.Run(ctx, opt); err != nil {
		logf("fatal: %v", err)
		return 1
	}
	return 0
}
