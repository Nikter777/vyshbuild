package runserver

import (
	"log"
	"net/http"
	"os"
	"time"
)

func Env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func Run(name string, handler http.Handler) {
	addr := Env("HTTP_ADDR", ":8080")
	server := &http.Server{
		Addr: addr, Handler: handler, ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second,
		IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10,
	}
	log.Printf("%s listening on %s", name, addr)
	log.Fatal(server.ListenAndServe())
}
