package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"http_server/internal/auth"
	"http_server/internal/database"
	"log"
	"net/http"
	"os"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/joho/godotenv"
	_ "github.com/lib/pq"
)

// apiConfig

type apiConfig struct {
	port           string
	filepathRoot   string
	platform       string
	jwtSecret      string
	polkaKey       string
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
	// safety check
	if cfg.platform != "dev" {
		respondWithError(res, 403, "Only allowed for development environments", nil)
		return
	}

	// reset
	cfg.fileserverHits.Swap(0)

	// delete all users
	noDeleted, err := cfg.dbQueries.DeleteUsers(req.Context())
	if err != nil {
		respondWithError(res, 500, "Error deleting the users form the db", err)
		return
	}

	type resDataStruct struct {
		Hits           int32 `json:"hits"`
		NoDeletedUsers int64 `json:"no_deleted_users"`
	}
	resData := resDataStruct{cfg.fileserverHits.Load(), noDeleted}

	respondWithJSON(res, 200, resData)
}

// helpers

func respondWithJSON(res http.ResponseWriter, code int, payload any) {

	if payload == nil {
		res.WriteHeader(code)
		return
	}

	responseData, err := json.Marshal(payload)
	if err != nil {
		log.Printf("Error marshalling JSON: %s", err)
		http.Error(res, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}

	res.Header().Set("Content-Type", "application/json")
	res.WriteHeader(code)

	_, err = res.Write(responseData)
	if err != nil {
		log.Printf("Error when sending a json response: %v", err)
	}
}

func respondWithText(res http.ResponseWriter, code int, payload string) {
	res.Header().Set("Content-Type", "text/plain; charset=utf-8")
	res.WriteHeader(code)

	_, err := res.Write([]byte(payload))
	if err != nil {
		log.Printf("Error when sending a text response: %v", err)
	}
}

func respondWithError(res http.ResponseWriter, code int, msg string, err error) {
	if err != nil && code > 499 {
		log.Printf("Responding with 5xx error: %s", err)
	} else if err != nil {
		log.Println(err)
	}
	respondWithText(res, code, msg)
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
		platform:     os.Getenv("PLATFORM"),
		jwtSecret:    os.Getenv("JWT_SECRET"),
		polkaKey:     os.Getenv("POLKA_KEY"),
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
	mux.HandleFunc("GET /api/chirps", func(res http.ResponseWriter, req *http.Request) {

		authorId, err := uuid.Parse(req.URL.Query().Get("author_id"))
		sortParam := req.URL.Query().Get("sort")

		dbChirps := make([]database.Chirp, 0)
		if err == nil && authorId != uuid.Nil {
			dbChirps, err = config.dbQueries.GetChirpsForUser(req.Context(), authorId)
			if err != nil {
				respondWithError(res, 500, "Error getting chirps from the db", err)
				return
			}
		} else {
			dbChirps, err = config.dbQueries.GetChirps(req.Context())
			if err != nil {
				respondWithError(res, 500, "Error getting chirps from the db", err)
				return
			}
		}

		if sortParam == "desc" {
			sort.Slice(dbChirps, func(i, j int) bool {
				return dbChirps[i].CreatedAt.After(dbChirps[j].CreatedAt)
			})
		}

		type responseChirp struct {
			ID        uuid.UUID `json:"id"`
			CreatedAt time.Time `json:"created_at"`
			UpdatedAt time.Time `json:"updated_at"`
			Body      string    `json:"body"`
			UserID    uuid.UUID `json:"user_id"`
		}

		responseData := make([]responseChirp, 0)

		for _, dbChirp := range dbChirps {
			responseData = append(responseData, responseChirp{
				ID:        dbChirp.ID,
				CreatedAt: dbChirp.CreatedAt,
				UpdatedAt: dbChirp.UpdatedAt,
				Body:      dbChirp.Body,
				UserID:    dbChirp.UserID,
			})
		}

		respondWithJSON(res, 200, responseData)
	})
	mux.HandleFunc("GET /api/chirps/{chirpID}", func(res http.ResponseWriter, req *http.Request) {

		chirpId, err := uuid.Parse(req.PathValue("chirpID"))
		if err != nil {
			respondWithError(res, http.StatusBadRequest, "Could not parse the provided id", nil)
			return
		}

		dbChirp, err := config.dbQueries.GetChirp(req.Context(), chirpId)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				respondWithJSON(res, 404, nil)
				return
			}
			respondWithError(res, 500, "Error getting the chirp from the db", err)
			return
		}

		type responseChirp struct {
			ID        uuid.UUID `json:"id"`
			CreatedAt time.Time `json:"created_at"`
			UpdatedAt time.Time `json:"updated_at"`
			Body      string    `json:"body"`
			UserID    uuid.UUID `json:"user_id"`
		}

		responseData := responseChirp{
			ID:        dbChirp.ID,
			CreatedAt: dbChirp.CreatedAt,
			UpdatedAt: dbChirp.UpdatedAt,
			Body:      dbChirp.Body,
			UserID:    dbChirp.UserID,
		}

		respondWithJSON(res, 200, responseData)
	})
	mux.HandleFunc("DELETE /api/chirps/{chirpID}", func(res http.ResponseWriter, req *http.Request) {
		tokenString, err := auth.GetBearerToken(req.Header)
		if err != nil {
			respondWithError(res, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), nil)
			return
		}
		if tokenString == "" {
			respondWithError(res, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), nil)
			return
		}

		userID, err := auth.ValidateJWT(tokenString, config.jwtSecret)
		if err != nil {
			respondWithError(res, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), nil)
			return
		}

		chirpID, err := uuid.Parse(req.PathValue("chirpID"))
		if err != nil {
			respondWithError(res, http.StatusBadRequest, "Could not parse the provided id", err)
			return
		}

		chirp, err := config.dbQueries.GetChirp(req.Context(), chirpID)
		if err != nil {
			if errors.Is(sql.ErrNoRows, err) {
				respondWithError(res, http.StatusNotFound, http.StatusText(http.StatusNotFound), nil)
				return
			}
			respondWithError(res, http.StatusInternalServerError, "Error getting the chirpf from the db", err)
			return
		}

		if chirp.UserID != userID {
			respondWithError(res, http.StatusForbidden, http.StatusText(http.StatusForbidden), nil)
			return
		}

		err = config.dbQueries.DeleteChirpForUser(req.Context(), database.DeleteChirpForUserParams{
			ID:     chirpID,
			UserID: userID,
		})
		if err != nil {
			respondWithError(res, http.StatusInternalServerError, "Error deleting the chirpf from the db", err)
			return
		}

		respondWithJSON(res, http.StatusNoContent, nil)
	})
	mux.HandleFunc("POST /api/chirps", func(res http.ResponseWriter, req *http.Request) {

		tokenString, err := auth.GetBearerToken(req.Header)
		if err != nil {
			respondWithError(res, http.StatusInternalServerError, "Error getting the Bearer token", err)
			return
		}
		if tokenString == "" {
			respondWithError(res, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), nil)
			return
		}

		userID, err := auth.ValidateJWT(tokenString, config.jwtSecret)
		if err != nil {
			respondWithError(res, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), nil)
			return
		}

		type receivedDataStruct struct {
			Body string `json:"body"`
		}

		decoder := json.NewDecoder(req.Body)
		receivedData := receivedDataStruct{}
		err = decoder.Decode(&receivedData)
		if err != nil {
			respondWithError(res, http.StatusInternalServerError, "Error decoding the received data", err)
			return
		}

		type responseSuccess struct {
			ID        uuid.UUID `json:"id"`
			CreatedAt time.Time `json:"created_at"`
			UpdatedAt time.Time `json:"updated_at"`
			Body      string    `json:"body"`
			UserID    uuid.UUID `json:"user_id"`
		}
		// type responseError struct {
		// 	Error string `json:"error"`
		// }

		// invalid
		if len(receivedData.Body) > 140 {
			// respondWithJSON(res, 400, responseError{"Chirp is too long"})
			respondWithError(res, http.StatusBadRequest, "Chirp is too long", nil)
			return
		}

		// create in the db
		chirp, err := config.dbQueries.CreateChirp(
			req.Context(),
			database.CreateChirpParams{
				UserID: userID,
				Body:   removeProfane(receivedData.Body),
			},
		)

		// valid
		respondWithJSON(res, 201, responseSuccess{
			ID:        chirp.ID,
			CreatedAt: chirp.CreatedAt,
			UpdatedAt: chirp.UpdatedAt,
			Body:      chirp.Body,
			UserID:    chirp.UserID,
		})
	})
	mux.HandleFunc("POST /api/users", func(res http.ResponseWriter, req *http.Request) {
		type reqDataStruct struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}
		type resDataStruct struct {
			ID          uuid.UUID `json:"id"`
			CreatedAt   time.Time `json:"created_at"`
			UpdatedAt   time.Time `json:"updated_at"`
			Email       string    `json:"email"`
			IsChirpyRed bool      `json:"is_chirpy_red"`
		}

		reqDecoder := json.NewDecoder(req.Body)
		reqData := reqDataStruct{}
		err := reqDecoder.Decode(&reqData)
		if err != nil {
			respondWithError(res, 500, "Error when decoding the req json body", err)
			return
		}

		hashedPassword, err := auth.HashPassword(reqData.Password)
		if err != nil {
			respondWithError(res, 500, "Error when hashing the the password", err)
			return
		}

		dbUser, err := config.dbQueries.CreateUser(req.Context(), database.CreateUserParams{
			Email:          reqData.Email,
			HashedPassword: hashedPassword,
		})
		if err != nil {
			respondWithError(res, 500, "Error when adding the user to the db", err)
			return
		}

		respondWithJSON(res, 201, resDataStruct{
			ID:          dbUser.ID,
			CreatedAt:   dbUser.CreatedAt,
			UpdatedAt:   dbUser.UpdatedAt,
			Email:       dbUser.Email,
			IsChirpyRed: dbUser.IsChirpyRed,
		})
	})
	mux.HandleFunc("PUT /api/users", func(res http.ResponseWriter, req *http.Request) {
		type reqDataStruct struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}
		type resDataStruct struct {
			ID          uuid.UUID `json:"id"`
			CreatedAt   time.Time `json:"created_at"`
			UpdatedAt   time.Time `json:"updated_at"`
			Email       string    `json:"email"`
			IsChirpyRed bool      `json:"is_chirpy_red"`
		}

		tokenString, err := auth.GetBearerToken(req.Header)
		if err != nil {
			respondWithError(res, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), nil)
			return
		}
		if tokenString == "" {
			respondWithError(res, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), nil)
			return
		}

		userID, err := auth.ValidateJWT(tokenString, config.jwtSecret)
		if err != nil {
			respondWithError(res, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), nil)
			return
		}

		requestData := reqDataStruct{}
		bodyDecoder := json.NewDecoder(req.Body)
		bodyDecoder.Decode(&requestData)

		_, err = config.dbQueries.GetUserById(req.Context(), userID)
		if err != nil {
			if errors.Is(sql.ErrNoRows, err) {
				respondWithJSON(res, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized))
				return
			}
			respondWithError(res, http.StatusInternalServerError, "Error getting the user from the db", err)
			return
		}

		hashedNewPassword, err := auth.HashPassword(requestData.Password)
		if err != nil {
			respondWithError(res, http.StatusInternalServerError, "Error hashing the new password", err)
			return
		}

		updatedUser, err := config.dbQueries.UpdateUserPasswordAndEmail(req.Context(), database.UpdateUserPasswordAndEmailParams{
			Email:          requestData.Email,
			HashedPassword: hashedNewPassword,
			ID:             userID,
		})
		if err != nil {
			respondWithError(res, http.StatusInternalServerError, "Error updating the new password in the db", err)
			return
		}

		respondWithJSON(res, http.StatusOK, resDataStruct{
			ID:          updatedUser.ID,
			CreatedAt:   updatedUser.CreatedAt,
			UpdatedAt:   updatedUser.UpdatedAt,
			Email:       updatedUser.Email,
			IsChirpyRed: updatedUser.IsChirpyRed,
		})
	})
	mux.HandleFunc("POST /api/login", func(res http.ResponseWriter, req *http.Request) {
		type receivedDataStruct struct {
			Password string `json:"password"`
			Email    string `json:"email"`
		}
		type responseDataStruct struct {
			ID           uuid.UUID `json:"id"`
			CreatedAt    time.Time `json:"created_at"`
			UpdatedAt    time.Time `json:"updated_at"`
			Email        string    `json:"email"`
			IsChirpyRed  bool      `json:"is_chirpy_red"`
			Token        string    `json:"token"`
			RefreshToken string    `json:"refresh_token"`
		}

		receivedData := receivedDataStruct{}
		bodyDecoder := json.NewDecoder(req.Body)
		err := bodyDecoder.Decode(&receivedData)
		if err != nil {
			respondWithError(res, http.StatusBadRequest, "Error decoding the received json", err)
			return
		}

		user, err := config.dbQueries.GetUserByEmail(req.Context(), receivedData.Email)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				respondWithJSON(res, 404, nil)
				return
			}
			respondWithError(res, http.StatusInternalServerError, "Error getting the user from the db", err)
			return
		}

		success, err := auth.CheckPasswordHash(receivedData.Password, user.HashedPassword)

		if success != true {
			respondWithError(res, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), nil)
			return
		}

		token, err := auth.MakeJWT(
			user.ID,
			config.jwtSecret,
			time.Hour,
		)

		if err != nil {
			respondWithError(res, http.StatusInternalServerError, "Error generating the jwt token", err)
			return
		}

		refreshToken, err := auth.MakeRefreshToken()
		if err != nil {
			respondWithError(res, http.StatusInternalServerError, "Error generating a refresh token", err)
			return
		}

		config.dbQueries.CreateRefreshToken(req.Context(), database.CreateRefreshTokenParams{
			Token:  refreshToken,
			UserID: user.ID,
		})

		respondWithJSON(res, http.StatusOK, responseDataStruct{
			ID:           user.ID,
			CreatedAt:    user.CreatedAt,
			UpdatedAt:    user.UpdatedAt,
			Email:        user.Email,
			IsChirpyRed:  user.IsChirpyRed,
			Token:        token,
			RefreshToken: refreshToken,
		})
	})
	mux.HandleFunc("POST /api/refresh", func(res http.ResponseWriter, req *http.Request) {
		type ResponseStruct struct {
			Token string `json:"token"`
		}

		tokenString, err := auth.GetBearerToken(req.Header)
		if err != nil {
			respondWithError(res, http.StatusInternalServerError, "Error getting the Bearer token", err)
			return
		}
		if tokenString == "" {
			respondWithError(res, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), nil)
			return
		}

		dbRefreshToken, err := config.dbQueries.GetRefreshToken(req.Context(), tokenString)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				respondWithError(res, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), nil)
				return
			}
			respondWithError(res, http.StatusInternalServerError, "Error getting the Refresh token from the database", err)
			return
		}

		if dbRefreshToken.RevokedAt.Valid || time.Now().After(dbRefreshToken.ExpiresAt) {
			respondWithError(res, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), nil)
			return
		}

		token, err := auth.MakeJWT(
			dbRefreshToken.UserID,
			config.jwtSecret,
			time.Hour,
		)
		if err != nil {
			respondWithError(res, http.StatusInternalServerError, "Error generating the new jwt token", err)
			return
		}

		respondWithJSON(res, http.StatusOK, ResponseStruct{
			Token: token,
		})
	})
	mux.HandleFunc("POST /api/revoke", func(res http.ResponseWriter, req *http.Request) {
		type ResponseStruct struct {
			Token string `json:"token"`
		}

		tokenString, err := auth.GetBearerToken(req.Header)
		if err != nil {
			respondWithError(res, http.StatusInternalServerError, "Error getting the Bearer token", err)
			return
		}
		if tokenString == "" {
			respondWithError(res, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), nil)
			return
		}

		_, err = config.dbQueries.GetRefreshToken(req.Context(), tokenString)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				respondWithError(res, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), nil)
				return
			}
			respondWithError(res, http.StatusInternalServerError, "Error getting the Refresh token from the database", err)
			return
		}

		config.dbQueries.RevokeRefreshToken(req.Context(), tokenString)

		respondWithJSON(res, http.StatusNoContent, nil)
	})
	mux.HandleFunc("POST /api/polka/webhooks", func(res http.ResponseWriter, req *http.Request) {
		type receivedDataStruct struct {
			Event string `json:"event"`
			Data  struct {
				UserID uuid.UUID `json:"user_id"`
			} `json:"data"`
		}

		apiKey, err := auth.GetAPIKey(req.Header)
		if err != nil || apiKey != config.polkaKey {
			respondWithError(res, http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized), nil)
			return
		}

		receivedData := receivedDataStruct{}
		bodyDecoder := json.NewDecoder(req.Body)
		err = bodyDecoder.Decode(&receivedData)
		if err != nil {
			respondWithError(res, http.StatusBadRequest, "Error decoding the received json", err)
			return
		}

		if receivedData.Event != "user.upgraded" {
			respondWithJSON(res, http.StatusNoContent, nil)
		}

		user, err := config.dbQueries.UpgradeUserToRed(req.Context(), receivedData.Data.UserID)
		if err != nil {
			if errors.Is(sql.ErrNoRows, err) {
				respondWithError(res, http.StatusNotFound, http.StatusText(http.StatusNotFound), err)
			}
			respondWithError(res, http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError), err)
			return
		}

		if user.IsChirpyRed == false {
			respondWithError(res, http.StatusInternalServerError, "Failed to upgrade the user to red", err)
			return
		}

		respondWithJSON(res, http.StatusNoContent, nil)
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
