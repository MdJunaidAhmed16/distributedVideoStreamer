// database.go
// We need to update our DB schema and functions to store rendition info.
package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"time"

	_ "github.com/lib/pq" // The PostgreSQL driver
)

var db *sql.DB

// initDB now adds a 'renditions' column to our table.
func initDB(connStr string) {
	var err error
	db, err = sql.Open("postgres", connStr)
	if err != nil {
		log.Fatalf("FATAL: Could not open database: %v", err)
	}

	err = db.Ping()
	if err != nil {
		log.Fatalf("FATAL: Could not connect to the database: %v", err)
	}

	// Add a 'renditions' column to store the paths of the transcoded files.
	// We'll store this as a JSON string for flexibility.
	createTableSQL := `
	CREATE TABLE IF NOT EXISTS videos (
		job_id TEXT PRIMARY KEY,
		status TEXT NOT NULL,
		original_filepath TEXT NOT NULL,
		duration_seconds REAL,
		codec_video TEXT,
		codec_audio TEXT,
		width INTEGER,
		height INTEGER,
		renditions JSONB,
		hls_manifest_path TEXT,
		created_at TIMESTAMPTZ DEFAULT NOW(),
		updated_at TIMESTAMPTZ DEFAULT NOW()
	);`

	_, err = db.Exec(createTableSQL)
	if err != nil {
		log.Fatalf("FATAL: Could not create table: %v", err)
	}
	log.Println("Database initialized successfully.")
}

// VideoRecord represents the structure of our 'videos' table.
// We use pointers for fields that can be NULL in the database.
type VideoRecord struct {
	JobID            string          `json:"jobId"`
	Status           string          `json:"status"`
	OriginalFilePath string          `json:"originalFilePath"`
	DurationSeconds  sql.NullFloat64 `json:"durationSeconds"`
	CodecVideo       sql.NullString  `json:"codecVideo"`
	CodecAudio       sql.NullString  `json:"codecAudio"`
	Width            sql.NullInt64   `json:"width"`
	Height           sql.NullInt64   `json:"height"`
	Renditions       []byte          `json:"-"` // Keep as raw JSON bytes for DB
	HLSManifestPath  sql.NullString  `json:"hlsManifestPath"`
	CreatedAt        time.Time       `json:"createdAt"`
	UpdatedAt        time.Time       `json:"updatedAt"`
}

// CreateVideoRecord remains the same.
func CreateVideoRecord(jobID, filePath string) error {
	sqlStatement := `
	INSERT INTO videos (job_id, status, original_filepath)
	VALUES ($1, $2, $3)`
	_, err := db.Exec(sqlStatement, jobID, "queued", filePath)
	return err
}

// UpdateVideoStatus remains the same.
func UpdateVideoStatus(jobID, status string) error {
	sqlStatement := `
	UPDATE videos
	SET status = $1, updated_at = NOW()
	WHERE job_id = $2`
	_, err := db.Exec(sqlStatement, status, jobID)
	return err
}

// FinalizeVideoRecord replaces UpdateVideoMetadata. It now saves all metadata and rendition paths.
func FinalizeVideoRecord(jobID, hlsPath string, data *ProbeData, renditionPaths map[string]string) error {
	var videoStream Stream
	var audioStream Stream
	for _, s := range data.Streams {
		if s.CodecType == "video" {
			videoStream = s
		} else if s.CodecType == "audio" {
			audioStream = s
		}
	}
	duration, _ := strconv.ParseFloat(data.Format.DurationString, 64)
	renditionsJSON, err := json.Marshal(renditionPaths)
	if err != nil {
		return fmt.Errorf("could not marshal rendition paths: %w", err)
	}

	sqlStatement := `
		UPDATE videos
		SET status = $1, duration_seconds = $2, codec_video = $3, codec_audio = $4,
		    width = $5, height = $6, renditions = $7, hls_manifest_path = $8, updated_at = NOW()
		WHERE job_id = $9`

	_, err = db.Exec(sqlStatement,
		"finished", duration, videoStream.CodecName, audioStream.CodecName,
		videoStream.Width, videoStream.Height, renditionsJSON, hlsPath, jobID,
	)
	return err
}

// UpdateVideoMetadata updates the record with the extracted ffprobe data.
func UpdateVideoMetadata(jobID string, data *ProbeData) error {
	var videoStream Stream
	var audioStream Stream

	for _, s := range data.Streams {
		if s.CodecType == "video" {
			videoStream = s
		} else if s.CodecType == "audio" {
			audioStream = s
		}
	}

	duration, _ := strconv.ParseFloat(data.Format.DurationString, 64)

	sqlStatement := `
		UPDATE videos
		SET status = $1, duration_seconds = $2, codec_video = $3, codec_audio = $4, width = $5, height = $6, updated_at = NOW()
		WHERE job_id = $7`

	_, err := db.Exec(sqlStatement,
		"finished", duration, videoStream.CodecName, audioStream.CodecName, videoStream.Width, videoStream.Height, jobID,
	)
	return err
}

// GetVideoRecord retrieves a single video record from the database by its job ID.
func GetVideoRecord(jobID string) (*VideoRecord, error) {
	row := db.QueryRow("SELECT job_id, status, original_filepath, duration_seconds, codec_video, codec_audio, width, height, renditions, hls_manifest_path, created_at, updated_at FROM videos WHERE job_id = $1", jobID)

	var vr VideoRecord
	err := row.Scan(
		&vr.JobID, &vr.Status, &vr.OriginalFilePath, &vr.DurationSeconds,
		&vr.CodecVideo, &vr.CodecAudio, &vr.Width, &vr.Height,
		&vr.Renditions, &vr.HLSManifestPath, &vr.CreatedAt, &vr.UpdatedAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil // Return nil, nil if no record is found
		}
		return nil, err
	}
	return &vr, nil
}
