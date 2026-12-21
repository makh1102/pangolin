package application

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"sync"
)

const (
	MaxMessageRunes     = 20_000
	maxTitleRunes       = 120
	maxHistoryMessages  = 40 // retained for the in-progress streaming implementation
	maxChatContextRunes = 100_000
	maxTranscriptRunes  = 120_000
	defaultChatTitle    = "New chat"
)

var (
	ErrConversationNotFound = errors.New("conversation not found")
	ErrTranscriptNotFound   = errors.New("transcription not found")
	ErrInvalidConversation  = errors.New("invalid conversation request")
)

type Conversation struct {
	ID      string  `json:"id"`
	Title   string  `json:"title"`
	JobID   string  `json:"job_id"`
	Created float64 `json:"created"`
	Updated float64 `json:"updated"`
}

type ConversationMessage struct {
	ID      int64   `json:"id"`
	Role    string  `json:"role"`
	Content string  `json:"content"`
	Created float64 `json:"created"`
}

type ConversationRepository interface {
	CreateConversation(Conversation) (Conversation, error)
	ListConversations() ([]Conversation, error)
	LoadConversation(id string) (*Conversation, error)
	RenameConversation(id, title string) (bool, error)
	DeleteConversation(id string) (bool, error)
	ListConversationMessages(id string) ([]ConversationMessage, error)
	// AppendConversationMessages stores messages in order and bumps the conversation.
	AppendConversationMessages(id string, messages []ChatMessage) ([]ConversationMessage, error)
}

type TranscriptSource interface {
	LoadJob(id string) (map[string]any, error)
}

type ChatCompleter interface {
	Chat(context.Context, ChatRequest) (ChatResult, error)
}

type Reply struct {
	User            ConversationMessage `json:"user"`
	Assistant       ConversationMessage `json:"assistant"`
	Model           string              `json:"model"`
	Usage           ChatUsage           `json:"usage"`
	Title           string              `json:"title"`
	DroppedMessages int                 `json:"dropped_messages"`
}

// Conversations stores study chats and answers them with the LLM, optionally
// grounded in one transcription.
type Conversations struct {
	repository  ConversationRepository
	transcripts TranscriptSource
	llm         ChatCompleter
	locks       sync.Map // conversation id -> *sync.Mutex
}

func NewConversations(repository ConversationRepository, transcripts TranscriptSource, llm ChatCompleter) *Conversations {
	return &Conversations{repository: repository, transcripts: transcripts, llm: llm}
}

func (c *Conversations) List() ([]Conversation, error) { return c.repository.ListConversations() }

func (c *Conversations) Create(title, jobID string) (Conversation, error) {
	title = clipRunes(strings.TrimSpace(title), maxTitleRunes)
	if title == "" {
		title = defaultChatTitle
	}
	if jobID != "" {
		job, err := c.transcripts.LoadJob(jobID)
		if err != nil {
			return Conversation{}, err
		}
		if job == nil {
			return Conversation{}, ErrTranscriptNotFound
		}
	}
	id, err := newID()
	if err != nil {
		return Conversation{}, err
	}
	return c.repository.CreateConversation(Conversation{ID: id, Title: title, JobID: jobID})
}

func (c *Conversations) Get(id string) (Conversation, []ConversationMessage, error) {
	conversation, err := c.repository.LoadConversation(id)
	if err != nil {
		return Conversation{}, nil, err
	}
	if conversation == nil {
		return Conversation{}, nil, ErrConversationNotFound
	}
	messages, err := c.repository.ListConversationMessages(id)
	return *conversation, messages, err
}

func (c *Conversations) Rename(id, title string) error {
	title = clipRunes(strings.TrimSpace(title), maxTitleRunes)
	if title == "" {
		return fmt.Errorf("%w: title is empty", ErrInvalidConversation)
	}
	ok, err := c.repository.RenameConversation(id, title)
	if err == nil && !ok {
		err = ErrConversationNotFound
	}
	return err
}

func (c *Conversations) Delete(id string) error {
	ok, err := c.repository.DeleteConversation(id)
	if err == nil && !ok {
		err = ErrConversationNotFound
	}
	return err
}

// Send answers a user message. Nothing is stored unless the model replies, so a
// failed call can simply be retried.
func (c *Conversations) Send(ctx context.Context, id, content, model string) (Reply, error) {
	content = strings.TrimSpace(content)
	if content == "" || len([]rune(content)) > MaxMessageRunes {
		return Reply{}, fmt.Errorf("%w: message must be between 1 and %d characters", ErrInvalidConversation, MaxMessageRunes)
	}
	lock, _ := c.locks.LoadOrStore(id, &sync.Mutex{})
	mutex := lock.(*sync.Mutex)
	mutex.Lock()
	defer mutex.Unlock()

	conversation, history, err := c.Get(id)
	if err != nil {
		return Reply{}, err
	}
	system, err := c.systemPrompt(conversation)
	if err != nil {
		return Reply{}, err
	}
	availableHistoryRunes := maxChatContextRunes - len([]rune(system))
	keptHistory, droppedCount := BuildHistory(history, content, availableHistoryRunes)
	messages := []ChatMessage{{Role: "system", Content: system}}
	messages = append(messages, keptHistory...)

	result, err := c.llm.Chat(ctx, ChatRequest{Model: model, Messages: messages})
	if err != nil {
		return Reply{}, err
	}
	answer := strings.TrimSpace(result.Content)
	if answer == "" {
		answer = "(The model returned an empty reply.)"
	}
	stored, err := c.repository.AppendConversationMessages(id, []ChatMessage{{Role: "user", Content: content}, {Role: "assistant", Content: answer}})
	if err != nil {
		return Reply{}, err
	}
	reply := Reply{User: stored[0], Assistant: stored[1], Model: result.Model, Usage: result.Usage, Title: conversation.Title, DroppedMessages: droppedCount}
	if conversation.Title == defaultChatTitle && len(history) == 0 {
		title := clipRunes(strings.Join(strings.Fields(content), " "), 60)
		if ok, err := c.repository.RenameConversation(id, title); err == nil && ok {
			reply.Title = title
		}
	}
	return reply, nil
}

func (c *Conversations) systemPrompt(conversation Conversation) (string, error) {
	prompt := "You are a study assistant inside a transcription app. Help the user understand and remember what they are studying. Be accurate and concise, explain step by step when useful, and say so when you are unsure."
	if conversation.JobID == "" {
		return prompt, nil
	}
	job, err := c.transcripts.LoadJob(conversation.JobID)
	if err != nil {
		return "", err
	}
	if job == nil {
		return prompt + "\n\nThe transcript attached to this chat was deleted, so answer from general knowledge and tell the user if you need it.", nil
	}
	transcript := strings.TrimSpace(fmt.Sprint(job["transcript"]))
	if transcript == "" {
		return prompt, nil
	}
	name := strings.TrimSpace(fmt.Sprint(job["name"]))
	if len([]rune(transcript)) > maxTranscriptRunes {
		transcript = clipRunes(transcript, maxTranscriptRunes) + "\n[Transcript truncated.]"
	}
	return fmt.Sprintf("%s\n\nThe user attached the transcript of %q. Ground your answers in it and quote it when helpful. If the answer is not in the transcript, say so before using other knowledge.\n\n<transcript>\n%s\n</transcript>", prompt, name, transcript), nil
}

func clipRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) > limit {
		return string(runes[:limit])
	}
	return value
}

func newID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", b), nil
}
