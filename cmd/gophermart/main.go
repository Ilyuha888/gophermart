// AI-log: ported by an agent (Claude) from the owner's metrics-alerting server; the owner chose the parts and their shape.

// Command gophermart runs the loyalty points HTTP service.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/Ilyuha888/gophermart/internal/accrual"
	"github.com/Ilyuha888/gophermart/internal/handler"
	"github.com/Ilyuha888/gophermart/internal/logger"
	"github.com/Ilyuha888/gophermart/internal/service"
	"github.com/Ilyuha888/gophermart/internal/storage"
	"github.com/Ilyuha888/gophermart/internal/storage/database"
)

// shutdownTimeout bounds the wait for requests in flight after a signal.
const shutdownTimeout = 10 * time.Second

// startupTimeout bounds opening the database: a server that never answers would otherwise hold
// the start for as long as its connect hangs.
const startupTimeout = 10 * time.Second

const (
	pollInterval = time.Second
	pollWorkers  = 5
)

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

	client, err := accrual.NewClient(p.accrualAddress)
	if err != nil {
		return fmt.Errorf("accrual client, set -r or ACCRUAL_SYSTEM_ADDRESS: %w", err)
	}

	// From here on a signal no longer kills the process: it only cancels ctx.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	openCtx, cancel := context.WithTimeout(ctx, startupTimeout)
	defer cancel()
	pool, err := database.Open(openCtx, p.databaseURI)
	if err != nil && ctx.Err() != nil {
		lg.Info("stopped during startup", "err", err)
		return nil
	}
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	// Deferred before the server starts, so it runs after Shutdown: only a request still running at
	// the shutdown timeout outlives the pool.
	defer pool.Close()

	st := storage.New(pool)
	auth, err := service.NewAuth(st, []byte(p.jwtSecret))
	if err != nil {
		return fmt.Errorf("auth: %w", err)
	}
	orders := service.NewOrders(st)
	balance := service.NewBalance(st)
	poller, err := accrual.NewPoller(client, st, accrual.Config{Interval: pollInterval, Workers: pollWorkers}, lg)
	if err != nil {
		return fmt.Errorf("accrual poller: %w", err)
	}

	var polling sync.WaitGroup
	polling.Go(func() { poller.Run(ctx) })
	// Runs before pool.Close on every exit, a listen error included: the poller saves through the pool.
	defer func() {
		stop()
		polling.Wait()
	}()

	lg.Info("listening", "address", p.runAddress)
	srv := &http.Server{
		Addr:              p.runAddress,
		Handler:           handler.NewRouter(auth, orders, balance, lg),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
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
