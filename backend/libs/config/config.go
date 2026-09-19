// Package config provides a single, small env-var loading convention
// so every service configures itself the same way under Tilt/kind
// locally and under Kubernetes in staging/prod.
package config

import (
	"fmt"
	"os"
)

// MustGetEnv returns the value of the given environment variable or
// panics with a clear message. Intended for required config read once
// at service startup, where failing fast is correct — a service with
// missing required config should not start.
func MustGetEnv(key string) string {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		panic(fmt.Sprintf("config: required environment variable %s is not set", key))
	}
	return v
}

// GetEnvOrDefault returns the value of the given environment variable,
// or fallback if it is unset or empty.
func GetEnvOrDefault(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
