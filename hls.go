// hls.go
// This new file contains the logic for packaging video renditions into the HLS format.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// PackageForHLS now returns a path relative to the stream serving directory.
func PackageForHLS(jobID string, renditionPaths map[string]string) (string, error) {
	hlsOutputDir := filepath.Join(".", "temp-uploads", jobID, "hls")
	if err := os.MkdirAll(hlsOutputDir, os.ModePerm); err != nil {
		return "", fmt.Errorf("could not create HLS output directory: %w", err)
	}

	log.Printf("Starting HLS packaging for job %s", jobID)

	var inputs []string
	var maps []string
	var varStreamMapParts []string // Use a slice to build the stream map parts

	// Add audio input first. It will be input stream 0.
	inputs = append(inputs, "-i", renditionPaths["audio"])
	maps = append(maps, "-map", "0:a")

	// *** FIX IS HERE ***
	// Define the audio stream as belonging to an audio group named "audio".
	varStreamMapParts = append(varStreamMapParts, "a:0,agroup:audio")

	// Add video inputs and build the stream map.
	videoIndex := 1
	for _, r := range renditions {
		renditionPath, ok := renditionPaths[r.Name]
		if !ok {
			continue
		}
		inputs = append(inputs, "-i", renditionPath)
		maps = append(maps, "-map", fmt.Sprintf("%d:v", videoIndex))

		// Tell each video stream to use the "audio" group.
		varStreamMapParts = append(varStreamMapParts, fmt.Sprintf("v:%d,agroup:audio", videoIndex-1))
		videoIndex++
	}

	streamPlaylistPattern := filepath.Join(hlsOutputDir, "stream_%v.m3u8")
	masterPlaylistName := "master.m3u8"
	segmentFilenamePattern := filepath.Join(hlsOutputDir, "stream_%v_segment%03d.ts")

	// Join the stream map parts into a single string.
	varStreamMap := strings.Join(varStreamMapParts, " ")

	args := []string{}
	args = append(args, inputs...)
	args = append(args, maps...)
	args = append(args,
		"-c:v", "copy", "-c:a", "copy", "-f", "hls", "-hls_time", "10",
		"-hls_playlist_type", "vod",
		"-hls_segment_filename", segmentFilenamePattern,
		"-master_pl_name", masterPlaylistName,
		"-var_stream_map", varStreamMap,
		streamPlaylistPattern,
	)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	log.Printf("Executing HLS packaging command: %s", cmd.String())

	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("ffmpeg HLS packaging failed: %w\nOutput: %s", err, string(output))
	}

	relativePath := filepath.Join(jobID, "hls", masterPlaylistName)
	log.Printf("Successfully packaged HLS for job %s. Relative manifest path: %s", jobID, relativePath)
	return relativePath, nil
}
