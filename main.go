package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"http_server/internal/database"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/joho/godotenv"
	_ "github.com/lib/pq"
)

type apiConfig struct {
	port           string
	filepathRoot   string
	fileserverHits atomic.Int32
	dbQueries      *database.Queries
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
		nil, `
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

// helpers

func respondWithJSON(res http.ResponseWriter, code int, payload any) {
	responseData, err := json.Marshal(payload)
	if err != nil {
		log.Printf("Error marshalling JSON: %s", err)
		res.WriteHeader(500)
		return
	}

	res.Header().Add("Content-Type", "application/json")
	res.WriteHeader(code)
	res.Write(responseData)
}

func respondWithError(res http.ResponseWriter, code int, msg string, err error) {
	if err != nil {
		log.Println(err)
	}
	if code > 499 {
		log.Printf("Responding with 5xx error: %s", err)
	}
	type errorReponse struct {
		Error string `json:"error"`
	}
	respondWithJSON(res, code, errorReponse{Error: msg})
}

func removeProfane(message string) string {

	profanities := []string{"kerfuffle", "sharbert", "fornax"}

	sanitized := []string{}

	words := strings.Split(message, " ")
	for _, word := range words {
		if slices.Contains(profanities, strings.ToLower(word)) {
			word = "****"
		}

		sanitized = append(sanitized, word)
	}

	return strings.Join(sanitized, " ")
}

func main() {
	// - env

	godotenv.Load()

	// - db

	dbURL := os.Getenv("DB_URL")
	db, err := sql.Open("postgres", dbURL)
	if err != nil {
		log.Fatal(err)
	}

	// - config

	config := apiConfig{
		port:         "8080",
		filepathRoot: ".",
		dbQueries:    database.New(db),
	}

	// - routing

	mux := http.NewServeMux()

	// -- app

	mux.Handle("/app/", config.middlewareMetricsInc(
		http.StripPrefix("/app/", http.FileServer(http.Dir(config.filepathRoot))),
	))

	// -- api

	mux.HandleFunc("GET /api/healthz", func(res http.ResponseWriter, req *http.Request) {
		res.Header().Add("Content-Type", "text/plain; charset=utf-8")
		res.WriteHeader(200)
		res.Write([]byte(http.StatusText(http.StatusOK)))
	})
	mux.HandleFunc("POST /api/validate_chirp", func(res http.ResponseWriter, req *http.Request) {
		type receivedVals struct {
			Body string `json:"body"`
		}

		decoder := json.NewDecoder(req.Body)
		receivedData := receivedVals{}
		err := decoder.Decode(&receivedData)
		if err != nil {
			res.WriteHeader(500)
			res.Header().Add("Content-Type", "text/plain; charset=utf-8")
			res.Write([]byte("Error decoding the received data"))
			return
		}

		type responseSuccess struct {
			CleanedBody string `json:"cleaned_body"`
		}
		type responseError struct {
			Error string `json:"error"`
		}

		// invalid
		if len(receivedData.Body) > 140 {
			respondWithJSON(res, 400, responseError{"Chirp is too long"})
			return
		}

		// valid
		respondWithJSON(res, 200, responseSuccess{removeProfane(receivedData.Body)})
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
