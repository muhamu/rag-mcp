package main

import (
	"bufio"
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"intelligent-pipeline/mcp-database/db"
	"intelligent-pipeline/mcp-database/handlers"
)

func main() {
	loadDotEnv()

	port := os.Getenv("DATABASE_PORT")
	if port == "" {
		port = "8082"
	}

	ctx := context.Background()
	log.Println("[mcp-database] Connecting to Supabase…")
	if err := db.Connect(ctx); err != nil {
		log.Fatalf("[mcp-database] DB connect failed: %v", err)
	}
	defer db.Close()
	log.Println("[mcp-database] Connected to Supabase ✓")

	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", handlers.MCPHandler)
	mux.HandleFunc("/health", handlers.HealthHandler)

	srv := &http.Server{
		Addr:         ":" + port,
		Handler:      mux,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		log.Printf("[mcp-database] Server starting on :%s", port)
		log.Printf("[mcp-database] MCP endpoint: http://localhost:%s/mcp", port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("[mcp-database] Server failed: %v", err)
		}
	}()

	<-quit
	log.Println("[mcp-database] Shutting down…")
	shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	srv.Shutdown(shutCtx)
}

// loadDotEnv walks up from the current directory until it finds a .env file,
// then sets each KEY=VALUE as an environment variable (without overriding
// variables that are already set).
//
// Unlike godotenv, this parser treats '#' as a comment character ONLY at the
// very start of a line.  A '#' that appears inside a value (e.g. passwords)
// is preserved as-is, even when unquoted.
func loadDotEnv() {
	dir, err := os.Getwd()
	if err != nil {
		log.Println("[env] could not determine working directory:", err)
		return
	}

	for {
		candidate := filepath.Join(dir, ".env")
		if _, err := os.Stat(candidate); err == nil {
			parseEnvFile(candidate)
			log.Printf("[env] Loaded %s", candidate)
			return
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break // reached filesystem root
		}
		dir = parent
	}
	log.Println("[env] No .env file found — using existing environment variables")
}

func parseEnvFile(path string) {
	f, err := os.Open(path)
	if err != nil {
		log.Printf("[env] Cannot open %s: %v", path, err)
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()

		// Skip blank lines and full-line comments.
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		// Strip optional "export " prefix.
		trimmed = strings.TrimPrefix(trimmed, "export ")

		// Split on the FIRST '=' only.
		idx := strings.IndexByte(trimmed, '=')
		if idx < 0 {
			continue
		}
		key := strings.TrimSpace(trimmed[:idx])
		val := trimmed[idx+1:]

		// Strip surrounding quotes (single or double) if present.
		if len(val) >= 2 &&
			((val[0] == '"' && val[len(val)-1] == '"') ||
				(val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}

		// Do NOT strip inline '#' — it may be part of a password or URL.

		// Only set if not already defined in the process environment.
		if os.Getenv(key) == "" {
			os.Setenv(key, val)
		}
	}
}
