// AI-log: ported by an agent (Claude) from the owner's metrics-alerting server; the owner chose the parts and their shape.

// Command gophermart runs the loyalty points HTTP service.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Ilyuha888/gophermart/internal/logger"
)

// shutdownTimeout bounds the wait for requests in flight after a signal.
const shutdownTimeout = 10 * time.Second

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	p, err := parseParams(os.Args[1:])

	switch {
	case errors.Is(err, flag.ErrHelp):
		return nil
	case err != nil:
		return err
	}

	lg := logger.New(p.logLevel)

	// From here on a signal no longer kills the process: it only cancels ctx.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	lg.Info("listening", "address", p.runAddress)
	srv := &http.Server{Addr: p.runAddress, Handler: http.NewServeMux()}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.ListenAndServe() }()

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
	}
	// A second signal now kills the process at once, for a stop that hangs.
	stop()
	lg.Info("shutting down", "timeout", shutdownTimeout)

	// The signal's ctx is already done, so the wait needs a context of its own.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		lg.Error("requests still running at the shutdown timeout, closing their connections", "err", err)
		if err := srv.Close(); err != nil {
			lg.Error("close connections", "err", err)
		}
	}
	// A listen error can race the signal; Shutdown has made ListenAndServe return, so this does not block.
	if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
		return err
	}

	lg.Info("server stopped")
	return nil
}
