package main

import (
	"log"

	"vyshbuild/internal/runserver"
	"vyshbuild/internal/store"
)

func main() {
	service, err := store.New(runserver.Env("STORE_DIR", "data/store"))
	if err != nil {
		log.Fatal(err)
	}
	runserver.Run("store", service.Handler())
}
