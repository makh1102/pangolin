package application

import (
	"context"
	"errors"
	"strings"
	"testing"

	"pangolin/internal/domain"
)

type memorySkills struct{ items []Skill }

func (m *memorySkills) ListSkills() ([]Skill, error) { return m.items, nil }
func (m *memorySkills) CreateSkill(s Skill) (Skill, error) {
	m.items = append(m.items, s)
	return s, nil
}
func (m *memorySkills) UpdateSkill(id string, in SkillInput) (bool, error) {
	for i, s := range m.items {
		if s.ID == id {
			m.items[i].Name, m.items[i].Description, m.items[i].Instructions = in.Name, in.Description, in.Instructions
			return true, nil
		}
	}
	return false, nil
}
func (m *memorySkills) DeleteSkill(id string) (bool, error) {
	for i, s := range m.items {
		if s.ID == id {
			m.items = append(m.items[:i], m.items[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}

func TestSkillsBuiltinsAreProtectedAndCustomWork(t *testing.T) {
	skills := NewSkills(&memorySkills{})
	list, err := skills.List()
	if err != nil || len(list) != len(builtinSkills) {
		t.Fatalf("list = %d, %v", len(list), err)
	}
	if err := skills.Delete("builtin:quiz"); !errors.Is(err, ErrInvalidSkill) {
		t.Fatalf("deleting builtin: %v", err)
	}
	if _, err := skills.Create(SkillInput{Name: " ", Instructions: "x"}); !errors.Is(err, ErrInvalidSkill) {
		t.Fatalf("empty name accepted: %v", err)
	}
	created, err := skills.Create(SkillInput{Name: " Pirate ", Instructions: " Talk like a pirate. "})
	if err != nil || created.Name != "Pirate" || created.Instructions != "Talk like a pirate." {
		t.Fatalf("create = %+v, %v", created, err)
	}
	if _, err := skills.Update(created.ID, SkillInput{Name: "Captain", Instructions: "Arr."}); err != nil {
		t.Fatal(err)
	}
	if _, err := skills.Update("missing", SkillInput{Name: "a", Instructions: "b"}); !errors.Is(err, ErrSkillNotFound) {
		t.Fatalf("update missing: %v", err)
	}
	if err := skills.Delete(created.ID); err != nil {
		t.Fatal(err)
	}
}

func TestSkillInstructionsSkipUnknownAndLimit(t *testing.T) {
	skills := NewSkills(&memorySkills{})
	block, err := skills.Instructions([]string{"builtin:quiz", "gone", "builtin:quiz"})
	if err != nil || strings.Count(block, "<skill ") != 1 || !strings.Contains(block, "Quiz me") {
		t.Fatalf("block = %q, %v", block, err)
	}
	if block, _ := skills.Instructions([]string{"gone"}); block != "" {
		t.Fatalf("unknown skill produced %q", block)
	}
	if _, err := skills.Instructions([]string{"a", "b", "c", "d", "e", "f"}); !errors.Is(err, ErrLLMInvalidInput) {
		t.Fatalf("limit: %v", err)
	}
}

func TestLLMAppendsSkillsToSystemMessage(t *testing.T) {
	client := &fakeLLMClient{}
	llm := NewLLM(fakeSettingsRepo{settings: domain.Settings{APIKey: "k"}}, client, nil)
	llm.UseSkills(NewSkills(&memorySkills{}))
	ctx := WithSkills(context.Background(), []string{"builtin:summarize"})
	_, err := llm.Chat(ctx, ChatRequest{Messages: []ChatMessage{{Role: "system", Content: "base"}, {Role: "user", Content: "hi"}}})
	if err != nil {
		t.Fatal(err)
	}
	system := client.request.Messages[0].Content
	if !strings.HasPrefix(system, "base") || !strings.Contains(system, "Summarize") || len(client.request.Messages) != 2 {
		t.Fatalf("system = %q", system)
	}
}
