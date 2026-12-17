package httpserver

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
)

// RunWorker runs a process that serves no API, such as the relay of an outbox
// or the consumer of a queue (TPL-0014). It runs each function of work until
// ctx is canceled, and serves the health check on addr meanwhile, so that
// Docker Compose and ECS watch a worker with the command that watches an API
// (Main).
//
// The health check says that the process runs. A worker that cannot reach its
// database or its broker stays healthy and tries again: restarting it would
// not bring them back.
//
// When a function of work returns, or when the listener fails, RunWorker
// stops the others, and returns once all have ended.
func RunWorker(ctx context.Context, addr string, logger *slog.Logger, work ...func(context.Context) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	health := http.NewServeMux()
	handleHealth(health)
	running := append([]func(context.Context) error{func(ctx context.Context) error {
		return Run(ctx, addr, health, logger)
	}}, work...)

	ended := make(chan error, len(running))
	for _, run := range running {
		go func() {
			defer cancel()
			ended <- run(ctx)
		}()
	}
	var errs []error
	for range running {
		errs = append(errs, <-ended)
	}
	return errors.Join(errs...)
}
