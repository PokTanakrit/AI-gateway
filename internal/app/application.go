package app

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	assets "supportai"
	"supportai/adapters/controllers/rest"
	"supportai/adapters/repository/files"
	provider "supportai/adapters/repository/openai"

	"supportai/internal/services"
	"time"
)

func Handler(c Config) (http.Handler, error) {
	return handler(c, slog.Default())
}

func handler(c Config, logger *slog.Logger) (http.Handler, error) {
	store, err := files.Load(assets.Files)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	rest.RegisterTools(mux, services.NewTools(store))
	rest.RegisterCompletion(mux, services.NewCompletion(provider.New(c.OpenAIKey, c.OpenAIModel, c.Attempts, c.ModelTimeout)))
	for _, path := range []string{"/health/live", "/health/ready"} {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte("{\"status\":\"ready\"}"))
		})
	}
	return rest.LogTraffic(mux, logger, c.OpenAIKey), nil
}

func Run(ctx context.Context, c Config, logger *slog.Logger) error {
	handler, err := handler(c, logger)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", c.Address)
	if err != nil {
		return err
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	logger.Info("model gateway ready", "address", listener.Addr().String(), "model", c.OpenAIModel)
	select {
	case err := <-done:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(stop); err != nil {
			_ = server.Close()
			return err
		}
		return nil
	}
}
