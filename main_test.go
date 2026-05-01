package main

import (
	"testing"
)

func TestRemoveProfane(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"hello world", "hello world"},
		{"what a kerfuffle", "what a ****"},
		{"KERFUFFLE please", "**** please"},
		{"sharbert and fornax", "**** and ****"},
	}

	for _, tt := range tests {
		got := removeProfane(tt.input)
		if got != tt.expected {
			t.Errorf("removeProfane(%q) = %q want %q", tt.input, got, tt.expected)
		}
	}
}
