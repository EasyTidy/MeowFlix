package ffprobe

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Chapter is one chapter entry reported by ffprobe.
type Chapter struct {
	Start float64
	End   float64
	Title string
}

// ProbeChapters runs ffprobe on path and returns its chapters in file order.
func ProbeChapters(ctx context.Context, path string) ([]Chapter, error) {
	bin, err := Find()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-v", "error", "-show_chapters", "-of", "json", path)
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ffprobe chapters: %w", err)
	}
	return parseChaptersJSON(out)
}

func parseChaptersJSON(data []byte) ([]Chapter, error) {
	var doc struct {
		Chapters []struct {
			StartTime string  `json:"start_time"`
			EndTime   string  `json:"end_time"`
			Start     float64 `json:"start"`
			End       float64 `json:"end"`
			Tags      struct {
				Title string `json:"title"`
			} `json:"tags"`
		} `json:"chapters"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse ffprobe chapters: %w", err)
	}
	out := make([]Chapter, 0, len(doc.Chapters))
	for _, c := range doc.Chapters {
		start, end := c.Start, c.End
		if v, err := strconv.ParseFloat(strings.TrimSpace(c.StartTime), 64); err == nil {
			start = v
		}
		if v, err := strconv.ParseFloat(strings.TrimSpace(c.EndTime), 64); err == nil {
			end = v
		}
		out = append(out, Chapter{Start: start, End: end, Title: strings.TrimSpace(c.Tags.Title)})
	}
	return out, nil
}
