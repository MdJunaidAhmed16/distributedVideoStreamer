// transcode.go
// This new file contains all the logic for video transcoding using ffmpeg.
package main

import (
	"context"
	"fmt"

	"log"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// Rendition defines a target video quality profile.
type Rendition struct {
	Name    string // e.g., "480p", "720p"
	Width   int
	Height  int
	Bitrate string // e.g., "500k", "1500k"
}

// renditions is a slice of the target profiles we want to create.
var renditions = []Rendition{
	{Name: "480p", Width: 854, Height: 480, Bitrate: "500k"},
	{Name: "720p", Width: 1280, Height: 720, Bitrate: "1500k"},
	// You can add more renditions here, like 1080p, 360p etc.
	// {Name: "1080p", Width: 1920, Height: 1080, Bitrate: "3000k"},
}

// TranscodeVideo takes an input video file and creates multiple renditions.
// It returns a map of rendition names to their file paths.
func TranscodeVideo(jobID, inputPath string) (map[string]string, error) {
	outputDir := filepath.Join(".", "temp-uploads", jobID)
	if err := os.MkdirAll(outputDir, os.ModePerm); err != nil {
		return nil, fmt.Errorf("could not create output directory: %w", err)
	}

	log.Printf("Starting transcoding for job %s. Output will be in %s", jobID, outputDir)

	// A map to hold the paths of the generated files.
	outputPaths := make(map[string]string)

	// Transcode video into different renditions.
	for _, r := range renditions {
		outputPath := filepath.Join(outputDir, fmt.Sprintf("%s.mp4", r.Name))
		outputPaths[r.Name] = outputPath

		// Set a long timeout for transcoding, as it can be a lengthy process.
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()

		// Construct the ffmpeg command.
		cmd := exec.CommandContext(ctx, "ffmpeg",
			"-i", inputPath, // Input file
			"-vf", fmt.Sprintf("scale=%d:%d", r.Width, r.Height), // Video filter to scale
			"-c:v", "libx264", // Video codec
			"-preset", "veryfast", // Encoding speed/quality trade-off
			"-b:v", r.Bitrate, // Target video bitrate
			"-an", // No audio in the video files
			outputPath,
		)

		log.Printf("Executing command for %s: %s", r.Name, cmd.String())
		output, err := cmd.CombinedOutput() // CombinedOutput captures both stdout and stderr
		if err != nil {
			return nil, fmt.Errorf("ffmpeg failed for %s: %w\nOutput: %s", r.Name, err, string(output))
		}
		log.Printf("Successfully transcoded to %s", r.Name)
	}

	// Extract the audio into a separate file.
	audioOutputPath := filepath.Join(outputDir, "audio.aac")
	outputPaths["audio"] = audioOutputPath
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-i", inputPath,
		"-vn",         // No video
		"-c:a", "aac", // Audio codec
		"-b:a", "128k", // Audio bitrate
		audioOutputPath,
	)

	log.Printf("Executing command for audio extraction: %s", cmd.String())
	output, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("ffmpeg failed for audio extraction: %w\nOutput: %s", err, string(output))
	}
	log.Printf("Successfully extracted audio")

	return outputPaths, nil
}
