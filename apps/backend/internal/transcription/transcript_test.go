package transcription

import (
	"reflect"
	"testing"
)

func TestMergeOverlapRemovesRepeatedBoundaryWords(t *testing.T) {
	got := mergeOverlap("one two three four five six", "three four five six seven")
	want := "one two three four five six seven"
	if got != want {
		t.Fatalf("mergeOverlap() = %q, want %q", got, want)
	}
}

func TestPlanBoundariesPrefersNearbySilence(t *testing.T) {
	got := planBoundaries(3000, []float64{970, 1030, 1990}, 1000)
	want := []float64{0, 970, 1990, 3000}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("planBoundaries() = %v, want %v", got, want)
	}
}

func TestDiarizedTranscriptFormatsSpeakerSegments(t *testing.T) {
	chunks := []audioChunk{{Start: 0, KeepStart: 0, KeepEnd: 30}}
	responses := []map[string]any{{"segments": []any{
		map[string]any{"start": 2.0, "end": 3.5, "text": "Hello there.", "speaker": "A"},
	}}}
	got := diarizedTranscript(chunks, responses)
	want := "[00:00:02] Speaker 1: Hello there."
	if got != want {
		t.Fatalf("diarizedTranscript() = %q, want %q", got, want)
	}
}
