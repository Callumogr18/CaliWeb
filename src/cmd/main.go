package main

import (
	"bufio"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	server "mysite/src/server"
	"mysite/src/store"
)

const (
	bcryptCost       = 12
	maxPasswordBytes = 72 // bcrypt ignores everything past this
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "hashpw" {
		hashPassword()
		return
	}

	loadEnvFile("src/.env")

	hash := os.Getenv("ADMIN_PASSWORD_HASH")
	if _, err := bcrypt.Cost([]byte(hash)); err != nil {
		fmt.Fprintln(os.Stderr, "ADMIN_PASSWORD_HASH is missing or not a valid bcrypt hash. Generate one with: go run ./src/cmd hashpw")
		os.Exit(1)
	}

	store.Migrate()
	if err := store.PruneSessions(); err != nil {
		fmt.Fprintln(os.Stderr, "pruning sessions:", err)
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080" // Port for local dev
	}

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           server.NewRouter(hash, os.Getenv("COOKIE_INSECURE") == "1"),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	fmt.Println("Serving on port 127.0.0.1:" + port)
	if err := srv.ListenAndServe(); err != nil {
		fmt.Println("Error running server:", err)
	}
}

// hashPassword reads a password from stdin (so it never lands in shell history
// or the process list) and prints its bcrypt hash.
func hashPassword() {
	fmt.Fprintln(os.Stderr, "Type the password, then press Enter:")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		fmt.Fprintln(os.Stderr, "no password read")
		os.Exit(1)
	}
	pw := strings.TrimRight(line, "\r\n")
	if len(pw) < 12 || len(pw) > maxPasswordBytes {
		fmt.Fprintf(os.Stderr, "the password must be 12 to %d bytes\n", maxPasswordBytes)
		os.Exit(1)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(pw), bcryptCost)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("ADMIN_PASSWORD_HASH='%s'\n", hash)
}

// loadEnvFile reads KEY=VALUE lines from path into the environment so a local
// `go run ./src/cmd` (from the repo root) picks up src/.env, which Docker
// Compose already loads. Variables that are already set win. A missing file is
// fine. Values may be wrapped in single or double quotes; no interpolation.
func loadEnvFile(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		key, val = strings.TrimSpace(key), strings.TrimSpace(val)
		if !ok || key == "" {
			continue
		}
		if n := len(val); n >= 2 && (val[0] == '\'' && val[n-1] == '\'' || val[0] == '"' && val[n-1] == '"') {
			val = val[1 : n-1]
		}
		if _, set := os.LookupEnv(key); !set {
			os.Setenv(key, val)
		}
	}
}
