package transcription

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	chunkTarget  = int64(20 << 20)
	chunkSeconds = 18 * 60
	chunkOverlap = 12.0
)

var silenceRE = regexp.MustCompile(`silence_(start|end):\s*([0-9.]+)`)

type audioChunk struct {
	Path                           string
	Start, End, KeepStart, KeepEnd float64
}

func runCommand(command []string) error {
	cmd := exec.Command(command[0], command[1:]...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := stderr.String()
		if len(detail) > 1800 {
			detail = detail[len(detail)-1800:]
		}
		return fmt.Errorf("Media conversion failed. Check that the file is valid and ffmpeg supports its format. %s", strings.TrimSpace(detail))
	}
	return nil
}

func findSilencePoints(audio string) []float64 {
	cmd := exec.Command("ffmpeg", "-hide_banner", "-i", audio, "-af", "silencedetect=noise=-35dB:d=0.4", "-f", "null", "-")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	_ = cmd.Run()
	points := []float64{}
	var start *float64
	for _, m := range silenceRE.FindAllStringSubmatch(stderr.String(), -1) {
		v, e := strconv.ParseFloat(m[2], 64)
		if e != nil {
			continue
		}
		if m[1] == "start" {
			x := v
			start = &x
		} else if start != nil && v > *start {
			points = append(points, (*start+v)/2)
			start = nil
		}
	}
	return points
}

func planBoundaries(duration float64, silences []float64, target int) []float64 {
	bounds := []float64{0}
	nominal := float64(target)
	for nominal < duration-60 {
		choices := []float64{}
		for _, point := range silences {
			if point >= nominal-45 && point <= nominal+45 && point > bounds[len(bounds)-1]+60 {
				choices = append(choices, point)
			}
		}
		boundary := nominal
		if len(choices) > 0 {
			sort.Slice(choices, func(i, j int) bool { return abs(choices[i]-nominal) < abs(choices[j]-nominal) })
			boundary = choices[0]
		}
		bounds = append(bounds, boundary)
		nominal = boundary + float64(target)
	}
	return append(bounds, duration)
}

func createChunks(audio, work string, duration float64) ([]audioChunk, error) {
	info, err := os.Stat(audio)
	if err != nil {
		return nil, err
	}
	if info.Size() <= chunkTarget && duration <= chunkSeconds {
		return []audioChunk{{Path: audio, Start: 0, End: duration, KeepStart: 0, KeepEnd: duration}}, nil
	}
	silences := findSilencePoints(audio)
	target := chunkSeconds
	for attempt := 0; attempt < 3; attempt++ {
		bounds := planBoundaries(duration, silences, target)
		chunks := []audioChunk{}
		failed := false
		for i := 0; i < len(bounds)-1; i++ {
			cutStart, cutEnd := bounds[i], bounds[i+1]
			windowStart := cutStart
			if i > 0 {
				windowStart = maxFloat(0, cutStart-chunkOverlap)
			}
			windowEnd := cutEnd
			if i < len(bounds)-2 {
				windowEnd = minFloat(duration, cutEnd+chunkOverlap)
			}
			path := filepath.Join(work, fmt.Sprintf("chunk-%03d.mp3", i+1))
			cmd := []string{"ffmpeg", "-y", "-ss", fmt.Sprintf("%.3f", windowStart), "-i", audio, "-t", fmt.Sprintf("%.3f", windowEnd-windowStart), "-vn", "-ac", "1", "-ar", "44100", "-b:a", "128k", "-map_metadata", "-1", path}
			if err := runCommand(cmd); err != nil {
				return nil, err
			}
			chunks = append(chunks, audioChunk{path, windowStart, windowEnd, cutStart, cutEnd})
		}
		for _, chunk := range chunks {
			stat, e := os.Stat(chunk.Path)
			if e != nil || stat.Size() >= 24_000_000 {
				failed = true
				break
			}
		}
		if !failed {
			return chunks, nil
		}
		for _, chunk := range chunks {
			_ = os.Remove(chunk.Path)
		}
		target = int(float64(target) * .75)
	}
	return nil, errors.New("Could not make audio chunks small enough for the 25 MB API upload limit.")
}
