package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os/exec"
	"time"
)

// ProbeData holds the structured metadata extracted by ffprobe.
type ProbeData struct {
	Format  Format   `json:"format"`
	Streams []Stream `json:"streams"`
}

// Format holds container-level metadata.
type Format struct {
	Filename       string `json:"filename"`
	DurationString string `json:"duration"`
	SizeString     string `json:"size"`
}

// Stream holds stream-level metadata (e.g., for video or audio).
type Stream struct {
	CodecType string `json:"codec_type"`
	CodecName string `json:"codec_name"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
}

// Job represents a video processing task with its associated data.
type Job struct {
	ID       string
	FilePath string
}

// JobQueue is a channel that acts as our in-memory queue.
var JobQueue = make(chan Job, 100)

// Worker represents a worker that can process jobs.
type Worker struct {
	ID         int
	JobChannel chan Job
	Quit       chan struct{}
}

// NewWorker creates a new worker instance.
func NewWorker(id int) Worker {
	return Worker{
		ID:         id,
		JobChannel: make(chan Job),
		Quit:       make(chan struct{}),
	}
}

// probeVideo executes the ffprobe command on a video file.
func probeVideo(filePath string) (*ProbeData, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "ffprobe",
		"-v", "quiet", "-print_format", "json", "-show_format", "-show_streams", filePath)

	var out bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		return nil, fmt.Errorf("ffprobe failed: %v\nstderr: %s", err, stderr.String())
	}

	var probeData ProbeData
	if err := json.Unmarshal(out.Bytes(), &probeData); err != nil {
		return nil, fmt.Errorf("failed to unmarshal ffprobe output: %v", err)
	}

	return &probeData, nil
}

// processJob is the core logic for a worker. It now updates the database.
// processJob now orchestrates the full pipeline for a single video.
func (w *Worker) processJob(job Job) {
	log.Printf("Worker %d: Starting full process for job %s", w.ID, job.ID)

	if err := UpdateVideoStatus(job.ID, "processing"); err != nil {
		log.Printf("Worker %d: ERROR updating status for job %s: %v", w.ID, job.ID, err)
		return
	}

	probeData, err := probeVideo(job.FilePath)
	if err != nil {
		log.Printf("Worker %d: ERROR probing video for job %s: %v", w.ID, job.ID, err)
		UpdateVideoStatus(job.ID, "failed")
		return
	}

	renditionPaths, err := TranscodeVideo(job.ID, job.FilePath)
	if err != nil {
		log.Printf("Worker %d: ERROR transcoding video for job %s: %v", w.ID, job.ID, err)
		UpdateVideoStatus(job.ID, "failed")
		return
	}

	// New Step: Package for HLS
	hlsManifestPath, err := PackageForHLS(job.ID, renditionPaths)
	if err != nil {
		log.Printf("Worker %d: ERROR packaging HLS for job %s: %v", w.ID, job.ID, err)
		UpdateVideoStatus(job.ID, "failed")
		return
	}

	// Final step: Update the database with all metadata and paths
	if err := FinalizeVideoRecord(job.ID, hlsManifestPath, probeData, renditionPaths); err != nil {
		log.Printf("Worker %d: ERROR finalizing record for job %s: %v", w.ID, job.ID, err)
		UpdateVideoStatus(job.ID, "failed")
		return
	}

	log.Printf("Worker %d: Successfully finished job %s.", w.ID, job.ID)
}

// Start makes the worker listen for jobs.
func (w *Worker) Start(workerQueue chan<- chan Job) {
	go func() {
		for {
			workerQueue <- w.JobChannel
			select {
			case job := <-w.JobChannel:
				w.processJob(job)
			case <-w.Quit:
				log.Printf("Worker %d: Stopping\n", w.ID)
				return
			}
		}
	}()
}

// StartDispatcher manages the pool of workers and dispatches jobs.
func StartDispatcher(numWorkers int) {
	workerQueue := make(chan chan Job, numWorkers)
	for i := 1; i <= numWorkers; i++ {
		worker := NewWorker(i)
		worker.Start(workerQueue)
	}

	go func() {
		for job := range JobQueue {
			log.Printf("Dispatcher: Dispatching job %s to a worker.\n", job.ID)
			workerChannel := <-workerQueue
			workerChannel <- job
		}
	}()
}
