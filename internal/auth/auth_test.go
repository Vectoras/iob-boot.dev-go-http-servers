package auth

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestJWTEncodingDecoding(t *testing.T) {
	userID := uuid.New()
	secret := "test-secret"

	tests := []struct {
		name           string
		tokenSecret    string // secret used to SIGN
		validateSecret string // secret used to VALIDATE
		expiresIn      time.Duration
		wantErr        bool
	}{
		{
			name:           "valid token round-trips",
			tokenSecret:    secret,
			validateSecret: secret,
			expiresIn:      time.Hour,
			wantErr:        false,
		},
		{
			name:           "invalid token expired",
			tokenSecret:    secret,
			validateSecret: secret,
			expiresIn:      -time.Hour,
			wantErr:        true,
		},
		{
			name:           "invalid token wrong secret",
			tokenSecret:    secret,
			validateSecret: "wrong-secret",
			expiresIn:      time.Hour,
			wantErr:        true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tokenString, err := MakeJWT(userID, tt.tokenSecret, tt.expiresIn)
			if err != nil {
				t.Fatalf("MakeJWT returned error: %v", err)
			}

			gotID, err := ValidateJWT(tokenString, tt.validateSecret)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ValidateJWT error = %v, wantErr = %v", err, tt.wantErr)
			}

			// Only check the ID when we expect success
			if !tt.wantErr && gotID != userID {
				t.Errorf("expected user ID %v, got %v", userID, gotID)
			}
		})
	}
}

func TestGetBearerToken(t *testing.T) {
	token := "test-token"
	validHeaders := http.Header{}
	validHeaders.Set("Authorization", "Bearer "+token)
	invalidHeaders := http.Header{}
	invalidHeaders.Set("Authorization", "Bearer "+"wrong-token")

	tests := []struct {
		name      string
		headers   http.Header
		token     string
		wantMatch bool
	}{
		{
			name:      "valid token",
			headers:   validHeaders,
			token:     token,
			wantMatch: true,
		},
		{
			name:      "invalid token",
			headers:   invalidHeaders,
			token:     token,
			wantMatch: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			token, err := GetBearerToken(tt.headers)
			if err != nil {
				t.Fatalf("GetBearerToken returned error: %v", err)
			}

			if token == tt.token && tt.wantMatch != true {
				t.Errorf("Expected '%v' to return '%v', got '%v'", tt.headers, tt.token, token)
			}

			if token != tt.token && tt.wantMatch == true {
				t.Errorf("Expected '%v' to not return '%v', got '%v'", tt.headers, tt.token, token)
			}

		})
	}
}
