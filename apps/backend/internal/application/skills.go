package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

const (
	maxSkillNameRunes         = 60
	maxSkillDescriptionRunes  = 200
	maxSkillInstructionsRunes = 4000
	maxSkillsPerMessage       = 5
	maxCustomSkills           = 100
)

var (
	ErrSkillNotFound = errors.New("skill not found")
	ErrInvalidSkill  = errors.New("invalid skill")
)

// Skill is a named set of instructions that can be switched on for a message.
// Built-in skills ship with the app and cannot be changed.
type Skill struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Description  string  `json:"description"`
	Instructions string  `json:"instructions"`
	Builtin      bool    `json:"builtin"`
	Created      float64 `json:"created"`
}

// SkillInput is the editable part of a custom skill.
type SkillInput struct {
	Name         string `json:"name"`
	Description  string `json:"description"`
	Instructions string `json:"instructions"`
}

type SkillRepository interface {
	ListSkills() ([]Skill, error)
	CreateSkill(Skill) (Skill, error)
	UpdateSkill(id string, input SkillInput) (bool, error)
	DeleteSkill(id string) (bool, error)
}

var builtinSkills = []Skill{
	{ID: "builtin:quiz", Name: "Quiz me", Description: "Test your knowledge one question at a time.",
		Instructions: "Quiz the user on the material. Ask one question at a time, wait for their answer, then say whether it is right, explain briefly, and ask the next question. Mix recall and understanding questions and increase difficulty as they succeed."},
	{ID: "builtin:explain-simply", Name: "Explain simply", Description: "Plain language, analogies, no jargon.",
		Instructions: "Explain as if to a smart beginner. Use plain language, define any term you must use, and prefer a concrete analogy or example over abstract description. Keep it short and check that nothing important is lost."},
	{ID: "builtin:summarize", Name: "Summarize", Description: "Key points and takeaways.",
		Instructions: "Summarize the material: a one-sentence overview, then the key points as a short bulleted list, then any definitions, dates or numbers worth remembering. Do not add information that is not in the source."},
	{ID: "builtin:flashcards", Name: "Flashcards", Description: "Turn material into question/answer cards.",
		Instructions: "Turn the material into flashcards. Output each as '**Q:** ...' followed by '**A:** ...' on the next line, one fact or idea per card, answers short enough to recall from memory."},
	{ID: "builtin:socratic", Name: "Socratic tutor", Description: "Guide with questions instead of answers.",
		Instructions: "Act as a Socratic tutor. Do not give the answer straight away. Ask guiding questions that lead the user to work it out, give a hint if they are stuck, and confirm or correct their reasoning at the end."},
}

// Skills manages built-in and user-created skills.
type Skills struct{ repository SkillRepository }

func NewSkills(repository SkillRepository) *Skills { return &Skills{repository: repository} }

// List returns the built-in skills followed by the user's own.
func (s *Skills) List() ([]Skill, error) {
	custom, err := s.repository.ListSkills()
	if err != nil {
		return nil, err
	}
	return append(append([]Skill{}, builtinSkills...), custom...), nil
}

func (s *Skills) Create(input SkillInput) (Skill, error) {
	input, err := cleanSkill(input)
	if err != nil {
		return Skill{}, err
	}
	existing, err := s.repository.ListSkills()
	if err != nil {
		return Skill{}, err
	}
	if len(existing) >= maxCustomSkills {
		return Skill{}, fmt.Errorf("%w: you can keep up to %d custom skills", ErrInvalidSkill, maxCustomSkills)
	}
	id, err := newID()
	if err != nil {
		return Skill{}, err
	}
	return s.repository.CreateSkill(Skill{ID: id, Name: input.Name, Description: input.Description, Instructions: input.Instructions})
}

func (s *Skills) Update(id string, input SkillInput) (Skill, error) {
	if isBuiltinSkill(id) {
		return Skill{}, fmt.Errorf("%w: built-in skills cannot be edited", ErrInvalidSkill)
	}
	input, err := cleanSkill(input)
	if err != nil {
		return Skill{}, err
	}
	ok, err := s.repository.UpdateSkill(id, input)
	if err != nil {
		return Skill{}, err
	}
	if !ok {
		return Skill{}, ErrSkillNotFound
	}
	all, err := s.List()
	if err != nil {
		return Skill{}, err
	}
	for _, skill := range all {
		if skill.ID == id {
			return skill, nil
		}
	}
	return Skill{}, ErrSkillNotFound
}

func (s *Skills) Delete(id string) error {
	if isBuiltinSkill(id) {
		return fmt.Errorf("%w: built-in skills cannot be deleted", ErrInvalidSkill)
	}
	ok, err := s.repository.DeleteSkill(id)
	if err == nil && !ok {
		err = ErrSkillNotFound
	}
	return err
}

// Instructions returns the instruction block for the chosen skill ids, in the
// order given. Unknown ids (for example a skill deleted since) are skipped.
func (s *Skills) Instructions(ids []string) (string, error) {
	if len(ids) == 0 {
		return "", nil
	}
	if len(ids) > maxSkillsPerMessage {
		return "", fmt.Errorf("%w: choose at most %d skills at a time", ErrLLMInvalidInput, maxSkillsPerMessage)
	}
	all, err := s.List()
	if err != nil {
		return "", err
	}
	byID := map[string]Skill{}
	for _, skill := range all {
		byID[skill.ID] = skill
	}
	var out strings.Builder
	seen := map[string]bool{}
	for _, id := range ids {
		skill, ok := byID[id]
		if !ok || seen[id] {
			continue
		}
		seen[id] = true
		fmt.Fprintf(&out, "\n\n<skill name=%q>\n%s\n</skill>", skill.Name, skill.Instructions)
	}
	if out.Len() == 0 {
		return "", nil
	}
	return "Apply the following skills when answering. If they conflict with the user's request, follow the user." + out.String(), nil
}

func isBuiltinSkill(id string) bool { return strings.HasPrefix(id, "builtin:") }

func cleanSkill(input SkillInput) (SkillInput, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.Description = strings.TrimSpace(input.Description)
	input.Instructions = strings.TrimSpace(input.Instructions)
	switch {
	case input.Name == "" || len([]rune(input.Name)) > maxSkillNameRunes:
		return input, fmt.Errorf("%w: name must be 1-%d characters", ErrInvalidSkill, maxSkillNameRunes)
	case len([]rune(input.Description)) > maxSkillDescriptionRunes:
		return input, fmt.Errorf("%w: description must be at most %d characters", ErrInvalidSkill, maxSkillDescriptionRunes)
	case input.Instructions == "" || len([]rune(input.Instructions)) > maxSkillInstructionsRunes:
		return input, fmt.Errorf("%w: instructions must be 1-%d characters", ErrInvalidSkill, maxSkillInstructionsRunes)
	}
	return input, nil
}

type skillsKey struct{}

// WithSkills asks the LLM layer to apply the given skill ids to the request.
func WithSkills(ctx context.Context, ids []string) context.Context {
	return context.WithValue(ctx, skillsKey{}, ids)
}

// withSkillInstructions appends the chosen skills to the system message.
func (l *LLM) withSkillInstructions(ctx context.Context, request ChatRequest) (ChatRequest, error) {
	ids, _ := ctx.Value(skillsKey{}).([]string)
	if len(ids) == 0 || l.skills == nil {
		return request, nil
	}
	block, err := l.skills.Instructions(ids)
	if err != nil || block == "" {
		return request, err
	}
	messages := append([]ChatMessage{}, request.Messages...)
	if len(messages) > 0 && messages[0].Role == "system" {
		messages[0].Content += "\n\n" + block
	} else {
		messages = append([]ChatMessage{{Role: "system", Content: block}}, messages...)
	}
	request.Messages = messages
	return request, nil
}
