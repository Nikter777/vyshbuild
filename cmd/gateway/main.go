package main

import (
	"time"

	"vyshbuild/internal/gateway"
	"vyshbuild/internal/httpx"
	"vyshbuild/internal/runserver"
)

func main() {
	store := httpx.NewClient(runserver.Env("STORE_URL", "http://localhost:8081"), "store", 3*time.Second)
	analyze := httpx.NewClient(runserver.Env("ANALYZE_URL", "http://localhost:8082"), "analyze", 8*time.Second)
	runserver.Run("gateway", gateway.New(store, analyze).Handler())
}
