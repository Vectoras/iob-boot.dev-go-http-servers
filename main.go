package main

import (
	"log"
	"net/http"
)

func main() {

	// - routing

	const filepathRoot = "./static-files"

	mux := http.NewServeMux()

	mux.Handle("/", http.FileServer(http.Dir(filepathRoot)))

	// - server

	const port = "8080"

	srv := &http.Server{
		Handler: mux,
		Addr:    ":" + port,
	}

	log.Printf("Serving files from '%s' on port: '%s'\n", filepathRoot, port)
	log.Fatal(srv.ListenAndServe())

}
