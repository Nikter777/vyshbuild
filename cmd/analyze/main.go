package main

import (
	"log"
	"time"

	"vyshbuild/internal/analyze"
	"vyshbuild/internal/httpx"
	"vyshbuild/internal/runserver"
)

func main() {
	store := httpx.NewClient(runserver.Env("STORE_URL", "http://localhost:8081"), "store", 2*time.Second)
	service, err := analyze.New(runserver.Env("REPORTS_DIR", "data/reports"), store)
	if err != nil {
		log.Fatal(err)
	}
	runserver.Run("analyze", service.Handler())
}
