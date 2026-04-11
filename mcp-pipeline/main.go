package main

import (
	"bufio"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"intelligent-pipeline/mcp-pipeline/handlers"
)

func main() {
	loadDotEnv()

	port := os.Getenv("PIPELINE_PORT")
	if port == "" {
		port = "8081"
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", handlers.MCPHandler)
	mux.HandleFunc("/health", handlers.HealthHandler)
	mux.HandleFunc("/chunks/", handlers.ChunksExportHandler) // GET /chunks/{document_id}

	log.Printf("[mcp-pipeline] Server starting on :%s", port)
	log.Printf("[mcp-pipeline] MCP endpoint: http://localhost:%s/mcp", port)

	if err := http.ListenAndServe(":"+port, mux); err != nil {
		log.Fatalf("[mcp-pipeline] Server failed: %v", err)
	}
}

// loadDotEnv walks up from the current directory until it finds a .env file,
// then sets each KEY=VALUE as an environment variable (without overriding
// variables that are already set).
//
// Unlike godotenv, '#' is only treated as a comment at the START of a line.
// A '#' inside a value (e.g. passwords, URLs) is kept as-is.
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
			break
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

		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		trimmed = strings.TrimPrefix(trimmed, "export ")

		idx := strings.IndexByte(trimmed, '=')
		if idx < 0 {
			continue
		}
		key := strings.TrimSpace(trimmed[:idx])
		val := trimmed[idx+1:]

		// Strip surrounding quotes if present.
		if len(val) >= 2 &&
			((val[0] == '"' && val[len(val)-1] == '"') ||
				(val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}

		if os.Getenv(key) == "" {
			os.Setenv(key, val)
		}
	}
}
