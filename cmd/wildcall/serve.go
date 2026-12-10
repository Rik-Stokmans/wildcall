package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/Rik-Stokmans/wildcall/internal/worldserver"
)

// runServer is `wildcall -server` (docs/contract.md MP.6). Stdout carries only the
// WILDCALL_SERVER_* lines (and "Password set."); everything else goes to stderr.
func runServer(setPassword bool, opt worldserver.Options) int {
	logger := log.New(os.Stderr, "wildcall-server: ", log.LstdFlags)
	if setPassword {
		if err := worldserver.SetPassword(opt.StateDir, os.Stdin, os.Stdout); err != nil {
			logger.Printf("set password: %v", err)
			return 1
		}
		return 0
	}
	opt.Logf = logger.Printf
	opt.Stdout = os.Stdout
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := worldserver.Run(ctx, opt); err != nil {
		logger.Printf("fatal: %v", err)
		return 1
	}
	return 0
}
