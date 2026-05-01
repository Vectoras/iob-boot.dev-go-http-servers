package main

import (
	"fmt"
	"log"
	"net/http"
	"sync/atomic"
)

type apiConfig struct {
	port           string
	filepathRoot   string
	fileserverHits atomic.Int32
}

func (cfg *apiConfig) middlewareMetricsInc(next http.Handler) http.Handler {
	return http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		// middleware logic
		cfg.fileserverHits.Add(1)
		// handler
		next.ServeHTTP(res, req)
	})
}

func (cfg *apiConfig) serveHitsMetric(res http.ResponseWriter, req *http.Request) {
	res.Header().Add("Content-Type", "text/html")
	res.WriteHeader(200)
	res.Write(fmt.Appendf(
		nil,`
<html>
  <body>
	  <h1>Welcome, Chirpy Admin</h1>
	  <p>Chirpy has been visited %d times!</p>
  </body>
</html>`,
		cfg.fileserverHits.Load()))
}

func (cfg *apiConfig) resetHitsMetric(res http.ResponseWriter, req *http.Request) {
	// reset
	cfg.fileserverHits.Swap(0)

	res.Header().Add("Content-Type", "text/plain; charset=utf-8")
	res.WriteHeader(200)
	res.Write(fmt.Appendf(nil, "%d", cfg.fileserverHits.Load()))
}

func main() {
	// - config

	config := apiConfig{
		port:         "8080",
		filepathRoot: ".",
	}

	// - routing

	mux := http.NewServeMux()

	// -- app

	mux.Handle("/app/", config.middlewareMetricsInc(http.StripPrefix("/app/", http.FileServer(http.Dir(config.filepathRoot)))))

	// -- api

	mux.HandleFunc("GET /api/healthz", func(res http.ResponseWriter, req *http.Request) {
		res.Header().Add("Content-Type", "text/plain; charset=utf-8")
		res.WriteHeader(200)
		res.Write([]byte(http.StatusText(http.StatusOK)))
	})

	// -- admin

	mux.HandleFunc("GET /admin/metrics", config.serveHitsMetric)
	mux.HandleFunc("POST /admin/reset", config.resetHitsMetric)

	// - server

	srv := &http.Server{
		Handler: mux,
		Addr:    ":" + config.port,
	}

	log.Printf("Serving files from '%s' on port: '%s'\n", config.filepathRoot, config.port)
	log.Fatal(srv.ListenAndServe())

}
