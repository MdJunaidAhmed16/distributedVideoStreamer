// main.go
// This file contains the web server logic for handling file uploads.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

// checkFFmpeg checks if the ffprobe command is available.
func checkDependencies() {
	// Check for ffprobe
	path, err := exec.LookPath("ffprobe")
	if err != nil {
		log.Fatal("FATAL: ffprobe command not found. Please install FFmpeg.")
	}
	log.Printf("ffprobe is available at: %s", path)

	// Check for ffmpeg
	path, err = exec.LookPath("ffmpeg")
	if err != nil {
		log.Fatal("FATAL: ffmpeg command not found. Please install FFmpeg.")
	}
	log.Printf("ffmpeg is available at: %s", path)
}

// corsMiddleware wraps a handler to add CORS headers
func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "http://localhost:8000")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// uploadHandler handles the video file upload.
func uploadHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if err := r.ParseMultipartForm(32 << 20); err != nil {
		http.Error(w, fmt.Sprintf("Could not parse multipart form: %v", err), http.StatusBadRequest)
		return
	}

	file, handler, err := r.FormFile("video")
	if err != nil {
		http.Error(w, "Invalid file key. Make sure the key is 'video'.", http.StatusBadRequest)
		return
	}
	defer file.Close()

	tempDir := filepath.Join(".", "temp-uploads")
	if err := os.MkdirAll(tempDir, os.ModePerm); err != nil {
		http.Error(w, fmt.Sprintf("Could not create temp directory: %v", err), http.StatusInternalServerError)
		return
	}

	fileName := fmt.Sprintf("%d-%s", time.Now().UnixNano(), handler.Filename)
	dstPath := filepath.Join(tempDir, fileName)
	dst, err := os.Create(dstPath)
	if err != nil {
		http.Error(w, fmt.Sprintf("Could not create destination file: %v", err), http.StatusInternalServerError)
		return
	}
	defer dst.Close()

	if _, err := io.Copy(dst, file); err != nil {
		http.Error(w, fmt.Sprintf("Could not save file: %v", err), http.StatusInternalServerError)
		return
	}

	jobID := uuid.New().String()

	if err := CreateVideoRecord(jobID, dstPath); err != nil {
		log.Printf("CRITICAL: Failed to create video record in DB for job %s: %v", jobID, err)
		http.Error(w, "Failed to queue file for processing.", http.StatusInternalServerError)
		return
	}

	job := Job{ID: jobID, FilePath: dstPath}
	JobQueue <- job
	log.Printf("Added job %s to the queue for file %s\n", job.ID, job.FilePath)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	json.NewEncoder(w).Encode(map[string]string{
		"status":  "success",
		"message": "File uploaded and queued for processing.",
		"jobId":   job.ID,
	})
}

// videoHandler fetches and returns video metadata from the database.
func videoHandler(w http.ResponseWriter, r *http.Request) {
	// Extract job ID from the URL path, e.g., /videos/123e4567...
	parts := strings.Split(r.URL.Path, "/")
	if len(parts) < 3 || parts[2] == "" {
		http.Error(w, "Missing or invalid job ID", http.StatusBadRequest)
		return
	}
	jobID := parts[2]

	videoRecord, err := GetVideoRecord(jobID)
	if err != nil {
		log.Printf("ERROR getting video record for job %s: %v", jobID, err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	if videoRecord == nil {
		http.Error(w, "Video not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(videoRecord)
}

func main() {
	checkDependencies()
	connStr := "postgres://postgres:root@localhost/video_processing?sslmode=disable"
	initDB(connStr)
	numWorkers := 3
	StartDispatcher(numWorkers)
	log.Printf("Started dispatcher with %d workers", numWorkers)

	mux := http.NewServeMux()

	mux.Handle("/videos/", corsMiddleware(http.HandlerFunc(videoHandler)))
	mux.Handle("/upload", corsMiddleware(http.HandlerFunc(uploadHandler)))

	// *** FIX IS HERE ***
	// Wrap the file server handler with the CORS middleware.
	fs := http.FileServer(http.Dir("./temp-uploads"))
	mux.Handle("/stream/", corsMiddleware(http.StripPrefix("/stream/", fs)))

	port := "8080"
	log.Printf("Starting server on http://localhost:%s", port)

	if err := http.ListenAndServe(":"+port, mux); err != nil {
		log.Fatalf("Could not start server: %v", err)
	}
}
