package main

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/c-tonneslan/agentstack/internal/agent"
	"github.com/c-tonneslan/agentstack/internal/judge"
	"github.com/c-tonneslan/agentstack/internal/seed"
	"github.com/c-tonneslan/agentstack/internal/server"
	"github.com/c-tonneslan/agentstack/internal/store"
	"github.com/c-tonneslan/agentstack/internal/worker"
)

//go:embed templates
var tmplFS embed.FS

//go:embed static
var staticFS embed.FS

func main() {
	dbPath := flag.String("db", "agentstack.db", "sqlite database path")
	addr := flag.String("addr", ":8080", "http listen address")
	workers := flag.Int("workers", 4, "worker pool size")
	doSeed := flag.Bool("seed", false, "seed agents and sample questions on startup if db is empty")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))

	s, err := store.Open(*dbPath)
	if err != nil {
		log.Error("open store", "err", err)
		os.Exit(1)
	}
	defer s.Close()

	reg := agent.NewRegistry()
	reg.Register("mock", agent.Mock{Delay: 100 * time.Millisecond})
	if key := os.Getenv("ANTHROPIC_API_KEY"); key != "" {
		reg.Register("anthropic", agent.NewAnthropic(key))
		log.Info("registered anthropic backend")
	} else {
		log.Info("ANTHROPIC_API_KEY not set, only mock backend available")
	}

	var j judge.Judge
	if key := os.Getenv("ANTHROPIC_API_KEY"); key != "" {
		j = judge.NewAnthropic(key)
	} else {
		j = judge.Heuristic{}
	}

	pool := worker.NewPool(s, reg, j, log)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pool.Start(ctx, *workers)

	if *doSeed {
		if err := seed.Apply(ctx, s, pool); err != nil {
			log.Warn("seed", "err", err)
		}
	}

	tmplSub, err := fs.Sub(tmplFS, "templates")
	if err != nil {
		log.Error("template sub", "err", err)
		os.Exit(1)
	}
	staticSub, err := fs.Sub(staticFS, "static")
	if err != nil {
		log.Error("static sub", "err", err)
		os.Exit(1)
	}

	srv, err := server.New(s, pool, log, tmplSub, staticSub)
	if err != nil {
		log.Error("server new", "err", err)
		os.Exit(1)
	}

	httpSrv := &http.Server{
		Addr:         *addr,
		Handler:      srv.Router(),
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
	}

	go func() {
		log.Info("listening", "addr", *addr)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error("http server", "err", err)
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
	fmt.Fprintln(os.Stderr, "shutting down")

	shutCtx, shutCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutCancel()
	_ = httpSrv.Shutdown(shutCtx)
	cancel()
	pool.Stop()
	<-pool.Done()
}
