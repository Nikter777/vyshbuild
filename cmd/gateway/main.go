package main

import (
	"time"

	"vyshbuild/internal/gateway"
	"vyshbuild/internal/httpx"
	"vyshbuild/internal/runserver"
	"vyshbuild/internal/storeapi"
)

func main() {
	store := storeapi.New(runserver.Env("STORE_URL", "http://localhost:8081"), 3*time.Second)
	analyze := httpx.NewClient(runserver.Env("ANALYZE_URL", "http://localhost:8082"), "analyze", 8*time.Second)
	runserver.Run("gateway", gateway.New(store, analyze).Handler())
}
