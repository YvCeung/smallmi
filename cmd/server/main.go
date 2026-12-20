package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/YvCeung/smallmi/config"
	"github.com/common-nighthawk/go-figure"
)

const shutdownTimeout = 5 * time.Second

func main() {
	printBanner()

	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func printBanner() {
	figure.NewFigure("SMALLMI", "slant", true).Print()
	fmt.Println("  研发小蜜 · 你的研发小助手")
	fmt.Println()
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("smallmi server is running\n"))
	})

	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(
		context.Background(),
		syscall.SIGINT,
		syscall.SIGTERM,
	)
	defer stop()

	shutdownErr := make(chan error, 1)
	go func() {
		<-ctx.Done()
		log.Println("received shutdown signal, shutting down HTTP server")

		shutdownCtx, cancel := context.WithTimeout(
			context.Background(),
			shutdownTimeout,
		)
		defer cancel()

		shutdownErr <- server.Shutdown(shutdownCtx)
	}()

	log.Printf("HTTP server listening on %s", cfg.HTTPAddr)
	serveErr := server.ListenAndServe()

	// ListenAndServe 异常退出时也触发关闭，确保关闭流程完成。
	stop()
	shutdownErrValue := <-shutdownErr

	if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
		return fmt.Errorf("start HTTP server: %w", serveErr)
	}
	if shutdownErrValue != nil {
		return fmt.Errorf("shutdown HTTP server: %w", shutdownErrValue)
	}

	log.Println("HTTP server stopped")
	return nil
}
