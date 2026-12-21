package application

import "testing"

func TestBuildHistory(t *testing.T) {
	tests := []struct {
		name    string
		history []ConversationMessage
		user    string
		budget  int
		want    []ChatMessage
		dropped int
	}{
		{"all fit", []ConversationMessage{{Role: "user", Content: "q"}, {Role: "assistant", Content: "a"}}, "next", 20, []ChatMessage{{Role: "user", Content: "q"}, {Role: "assistant", Content: "a"}, {Role: "user", Content: "next"}}, 0},
		{"drop oldest turn", []ConversationMessage{{Role: "user", Content: "old"}, {Role: "assistant", Content: "reply"}, {Role: "user", Content: "new"}, {Role: "assistant", Content: "ok"}}, "go", 9, []ChatMessage{{Role: "user", Content: "new"}, {Role: "assistant", Content: "ok"}, {Role: "user", Content: "go"}}, 2},
		{"no orphan assistant", []ConversationMessage{{Role: "user", Content: "old"}, {Role: "assistant", Content: "a"}, {Role: "user", Content: "new"}, {Role: "assistant", Content: "b"}}, "x", 3, []ChatMessage{{Role: "user", Content: "x"}}, 4},
		{"clip current user", nil, "long", 2, []ChatMessage{{Role: "user", Content: "lo"}}, 0},
		{"negative budget", []ConversationMessage{{Role: "user", Content: "q"}}, "x", -1, []ChatMessage{{Role: "user", Content: ""}}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, dropped := BuildHistory(tt.history, tt.user, tt.budget)
			if dropped != tt.dropped {
				t.Fatalf("dropped = %d, want %d", dropped, tt.dropped)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("messages = %#v, want %#v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("messages = %#v, want %#v", got, tt.want)
				}
			}
		})
	}
}
