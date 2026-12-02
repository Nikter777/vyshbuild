package main

import (
	"log"
	"time"

	"vyshbuild/internal/analyze"
	"vyshbuild/internal/runserver"
	"vyshbuild/internal/storeapi"
)

func main() {
	store := storeapi.New(runserver.Env("STORE_URL", "http://localhost:8081"), 2*time.Second)
	service, err := analyze.New(runserver.Env("REPORTS_DIR", "data/reports"), store)
	if err != nil {
		log.Fatal(err)
	}
	runserver.Run("analyze", service.Handler())
}
