package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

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
	fmt.Print(`
       \ /
     .-o-o-.
  __/  </>  \__
 (__)| === |(__)
      \===/
        V

`)
	figure.NewFigure("SMALLMI", "slant", true).Print()
	fmt.Println("  研发小蜜 · 你的研发小助手")
	fmt.Println()
}

func run() error {
	address := os.Getenv("HTTP_ADDR")
	if address == "" {
		address = ":8080"
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("smallmi server is running\n"))
	})

	server := &http.Server{
		Addr:              address,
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

	log.Printf("HTTP server listening on %s", address)
	serveErr := server.ListenAndServe()

	// Also trigger shutdown when ListenAndServe exits because of a startup
	// error, so the shutdown goroutine can always finish before main returns.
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
