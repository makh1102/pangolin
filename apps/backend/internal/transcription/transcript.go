package transcription

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var (
	wordRE      = regexp.MustCompile(`\S+`)
	cleanWordRE = regexp.MustCompile(`[^\pL\pN_']`)
)

type transcriptSegment struct {
	Start, End           float64
	Text, Local, Speaker string
}

func diarizedTranscript(chunks []audioChunk, responses []map[string]any) string {
	nextSpeaker := 1
	output := []transcriptSegment{}
	previous := []transcriptSegment{}
	for i := 0; i < len(chunks) && i < len(responses); i++ {
		chunk := chunks[i]
		current := []transcriptSegment{}
		segments, _ := responses[i]["segments"].([]any)
		for _, raw := range segments {
			segment, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			start, ok1 := number(segment["start"])
			end, ok2 := number(segment["end"])
			if !ok1 || !ok2 {
				continue
			}
			start += chunk.Start
			end += chunk.Start
			text, _ := segment["text"].(string)
			text = strings.TrimSpace(text)
			speaker, _ := segment["speaker"].(string)
			if speaker == "" {
				speaker = "Unknown"
			}
			if text != "" {
				current = append(current, transcriptSegment{Start: start, End: end, Text: text, Local: speaker})
			}
		}
		mapping := map[string]string{}
		if i > 0 {
			type pair struct{ old, new string }
			scores := map[pair]float64{}
			seamStart, seamEnd := chunk.KeepStart-chunkOverlap, chunk.KeepStart+chunkOverlap
			for _, old := range previous {
				if old.Speaker == "" {
					continue
				}
				for _, new := range current {
					overlap := minFloat(minFloat(old.End, new.End), seamEnd) - maxFloat(maxFloat(old.Start, new.Start), seamStart)
					if overlap > 0 {
						scores[pair{old.Speaker, new.Local}] += overlap
					}
				}
			}
			pairs := make([]pair, 0, len(scores))
			for p := range scores {
				pairs = append(pairs, p)
			}
			sort.Slice(pairs, func(a, b int) bool { return scores[pairs[a]] > scores[pairs[b]] })
			used := map[string]bool{}
			for _, p := range pairs {
				if scores[p] >= .25 && mapping[p.new] == "" && !used[p.old] {
					mapping[p.new] = p.old
					used[p.old] = true
				}
			}
		}
		for j := range current {
			if mapping[current[j].Local] == "" {
				mapping[current[j].Local] = fmt.Sprintf("Speaker %d", nextSpeaker)
				nextSpeaker++
			}
			current[j].Speaker = mapping[current[j].Local]
		}
		for _, segment := range current {
			mid := (segment.Start + segment.End) / 2
			if mid < chunk.KeepStart || mid >= chunk.KeepEnd {
				continue
			}
			if len(output) > 0 {
				last := output[len(output)-1]
				if last.Speaker == segment.Speaker && strings.EqualFold(last.Text, segment.Text) && abs(last.Start-segment.Start) < 20 {
					continue
				}
			}
			output = append(output, segment)
		}
		previous = current
	}
	sort.SliceStable(output, func(i, j int) bool { return output[i].Start < output[j].Start })
	lines := make([]string, 0, len(output))
	for _, s := range output {
		lines = append(lines, fmt.Sprintf("[%s] %s: %s", formatTimestamp(s.Start), s.Speaker, s.Text))
	}
	return strings.Join(lines, "\n")
}

func mergeOverlap(previous, current string) string {
	left, right := wordRE.FindAllStringIndex(previous, -1), wordRE.FindAllStringIndex(current, -1)
	limit := minInt(80, minInt(len(left), len(right)))
	overlap := 0
	for count := limit; count > 3; count-- {
		same := true
		any := false
		for j := 0; j < count; j++ {
			a := previous[left[len(left)-count+j][0]:left[len(left)-count+j][1]]
			b := current[right[j][0]:right[j][1]]
			a = cleanWordRE.ReplaceAllString(strings.ToLower(a), "")
			b = cleanWordRE.ReplaceAllString(strings.ToLower(b), "")
			if a != "" {
				any = true
			}
			if a != b {
				same = false
				break
			}
		}
		if same && any {
			overlap = count
			break
		}
	}
	if overlap > 0 {
		current = strings.TrimLeft(current[right[overlap-1][1]:], " \t\r\n,.;:!?—–-…")
	}
	if strings.TrimSpace(current) == "" {
		return previous
	}
	return strings.TrimSpace(strings.TrimRight(previous, " \t\r\n") + " " + strings.TrimLeft(current, " \t\r\n"))
}

func formatTimestamp(seconds float64) string {
	total := int(seconds)
	if total < 0 {
		total = 0
	}
	return fmt.Sprintf("%02d:%02d:%02d", total/3600, (total%3600)/60, total%60)
}
func number(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case json.Number:
		f, e := n.Float64()
		return f, e == nil
	default:
		return 0, false
	}
}
func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}
func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}
func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
func minFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
