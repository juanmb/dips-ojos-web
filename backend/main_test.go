package main

import "testing"

func TestValidateSecrets(t *testing.T) {
	tests := []struct {
		name          string
		prod          bool
		jwtSecret     string
		adminPassword string
		wantErr       bool
	}{
		{"dev allows empty", false, "", "", false},
		{"dev allows placeholders", false, devJWTSecret, devAdminPassword, false},
		{"prod with real secrets", true, "s3cr3t-value-14", "strong-pass", false},
		{"prod missing jwt", true, "", "strong-pass", true},
		{"prod missing admin password", true, "s3cr3t-value-14", "", true},
		{"prod missing both", true, "", "", true},
		{"prod placeholder jwt", true, "change-me-in-production", "strong-pass", true},
		{"prod placeholder admin password", true, "s3cr3t-value-14", "admin", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateSecrets(tt.prod, tt.jwtSecret, tt.adminPassword)
			if (err != nil) != tt.wantErr {
				t.Errorf("validateSecrets() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
