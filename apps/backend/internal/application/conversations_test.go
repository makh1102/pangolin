package application

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type memConversations struct {
	chats    map[string]Conversation
	messages map[string][]ConversationMessage
	nextID   int64
}

func newMemConversations() *memConversations {
	return &memConversations{chats: map[string]Conversation{}, messages: map[string][]ConversationMessage{}}
}

func (m *memConversations) CreateConversation(c Conversation) (Conversation, error) {
	m.chats[c.ID] = c
	return c, nil
}
func (m *memConversations) ListConversations() ([]Conversation, error) {
	out := []Conversation{}
	for _, c := range m.chats {
		out = append(out, c)
	}
	return out, nil
}
func (m *memConversations) LoadConversation(id string) (*Conversation, error) {
	c, ok := m.chats[id]
	if !ok {
		return nil, nil
	}
	return &c, nil
}
func (m *memConversations) RenameConversation(id, title string) (bool, error) {
	c, ok := m.chats[id]
	c.Title = title
	m.chats[id] = c
	return ok, nil
}
func (m *memConversations) DeleteConversation(id string) (bool, error) {
	_, ok := m.chats[id]
	delete(m.chats, id)
	delete(m.messages, id)
	return ok, nil
}
func (m *memConversations) ListConversationMessages(id string) ([]ConversationMessage, error) {
	return m.messages[id], nil
}
func (m *memConversations) AppendConversationMessages(id string, msgs []ChatMessage) ([]ConversationMessage, error) {
	out := []ConversationMessage{}
	for _, msg := range msgs {
		m.nextID++
		stored := ConversationMessage{ID: m.nextID, Role: msg.Role, Content: msg.Content}
		m.messages[id] = append(m.messages[id], stored)
		out = append(out, stored)
	}
	return out, nil
}

type fakeTranscripts map[string]map[string]any

func (f fakeTranscripts) LoadJob(id string) (map[string]any, error) { return f[id], nil }

type recordingLLM struct {
	requests []ChatRequest
	err      error
}

type recordingStreamer struct {
	result  ChatResult
	err     error
	request ChatRequest
}

func (r *recordingStreamer) Chat(context.Context, ChatRequest) (ChatResult, error) {
	return ChatResult{}, nil
}
func (r *recordingStreamer) Stream(ctx context.Context, req ChatRequest, delta func(string)) (ChatResult, error) {
	r.request = req
	delta("one")
	if r.err != nil {
		return ChatResult{}, r.err
	}
	delta("two")
	return r.result, nil
}

func TestConversationSendStreamPersistsOnlyAfterCompletion(t *testing.T) {
	repo := newMemConversations()
	llm := &recordingStreamer{result: ChatResult{Model: "chosen-model", Content: "answer"}}
	chats := NewConversations(repo, fakeTranscripts{}, llm)
	chat, _ := chats.Create("", "")
	var deltas []string
	reply, err := chats.SendStream(context.Background(), chat.ID, "first question", "chosen-model", func(s string) { deltas = append(deltas, s) })
	if err != nil || strings.Join(deltas, ",") != "one,two" || reply.Title != "first question" || reply.Model != "chosen-model" {
		t.Fatalf("reply=%#v deltas=%v err=%v", reply, deltas, err)
	}
	if llm.request.Model != "chosen-model" || len(repo.messages[chat.ID]) != 2 {
		t.Fatalf("request=%#v messages=%#v", llm.request, repo.messages[chat.ID])
	}

	chat2, _ := chats.Create("Plain", "")
	llm.err = errors.New("stream stopped")
	if _, err := chats.SendStream(context.Background(), chat2.ID, "question", "m", func(string) {}); err == nil {
		t.Fatal("expected stream error")
	}
	if len(repo.messages[chat2.ID]) != 0 {
		t.Fatal("failed stream persisted messages")
	}
}

func (r *recordingLLM) Chat(_ context.Context, request ChatRequest) (ChatResult, error) {
	r.requests = append(r.requests, request)
	if r.err != nil {
		return ChatResult{}, r.err
	}
	return ChatResult{Model: "m", Content: " answer "}, nil
}

func TestConversationSendGroundsInTranscriptAndAutoTitles(t *testing.T) {
	repo := newMemConversations()
	llm := &recordingLLM{}
	chats := NewConversations(repo, fakeTranscripts{"job1": {"name": "Lecture 1", "transcript": "Mitochondria make ATP."}}, llm)
	chat, err := chats.Create("", "job1")
	if err != nil || chat.Title != defaultChatTitle {
		t.Fatalf("chat=%#v err=%v", chat, err)
	}
	reply, err := chats.Send(context.Background(), chat.ID, "  What makes ATP?  ", "")
	if err != nil {
		t.Fatal(err)
	}
	system := llm.requests[0].Messages[0]
	if system.Role != "system" || !strings.Contains(system.Content, "Mitochondria make ATP.") || !strings.Contains(system.Content, "Lecture 1") {
		t.Fatalf("system prompt = %q", system.Content)
	}
	if reply.Assistant.Content != "answer" || reply.Title != "What makes ATP?" {
		t.Fatalf("reply = %#v", reply)
	}
	// Second turn sends history and keeps the title.
	reply, err = chats.Send(context.Background(), chat.ID, "And then?", "")
	if err != nil || reply.Title != "What makes ATP?" {
		t.Fatalf("reply=%#v err=%v", reply, err)
	}
	if got := len(llm.requests[1].Messages); got != 4 { // system + user + assistant + new user
		t.Fatalf("second request has %d messages", got)
	}
}

func TestConversationSendStoresNothingOnFailureAndValidates(t *testing.T) {
	repo := newMemConversations()
	llm := &recordingLLM{err: ErrLLMKeyMissing}
	chats := NewConversations(repo, fakeTranscripts{}, llm)
	chat, _ := chats.Create("Plain", "")
	if _, err := chats.Send(context.Background(), chat.ID, "hi", ""); !errors.Is(err, ErrLLMKeyMissing) {
		t.Fatalf("err = %v", err)
	}
	if len(repo.messages[chat.ID]) != 0 {
		t.Fatal("failed sends must not store messages")
	}
	if _, err := chats.Send(context.Background(), chat.ID, "   ", ""); !errors.Is(err, ErrInvalidConversation) {
		t.Fatalf("empty err = %v", err)
	}
	if _, err := chats.Send(context.Background(), "missing", "hi", ""); !errors.Is(err, ErrConversationNotFound) {
		t.Fatalf("missing err = %v", err)
	}
	if _, err := chats.Create("x", "nope"); !errors.Is(err, ErrTranscriptNotFound) {
		t.Fatalf("transcript err = %v", err)
	}
	if err := chats.Rename(chat.ID, " "); !errors.Is(err, ErrInvalidConversation) {
		t.Fatalf("rename err = %v", err)
	}
	if err := chats.Delete(chat.ID); err != nil {
		t.Fatal(err)
	}
	if err := chats.Delete(chat.ID); !errors.Is(err, ErrConversationNotFound) {
		t.Fatalf("delete err = %v", err)
	}
}

func TestCreateWithFirstMessagePersistsOnlyAfterReply(t *testing.T) {
	repo := newMemConversations()
	llm := &recordingLLM{err: errors.New("offline")}
	chats := NewConversations(repo, fakeTranscripts{}, llm)
	if _, _, err := chats.CreateWithFirstMessage(context.Background(), "first question", "", "m"); err == nil {
		t.Fatal("expected model error")
	}
	if len(repo.chats) != 0 {
		t.Fatalf("failed first send persisted chats: %#v", repo.chats)
	}
	llm.err = nil
	chat, reply, err := chats.CreateWithFirstMessage(context.Background(), "first question", "", "m")
	if err != nil {
		t.Fatal(err)
	}
	if chat.ID == "" || chat.Title != "first question" || reply.User.Content != "first question" || reply.Assistant.Content != "answer" {
		t.Fatalf("chat=%#v reply=%#v", chat, reply)
	}
	if len(repo.chats) != 1 || len(repo.messages[chat.ID]) != 2 {
		t.Fatalf("persisted state chats=%#v messages=%#v", repo.chats, repo.messages)
	}
}

func TestConversationSendStreamRespectsHistoryBudget(t *testing.T) {
	repo := newMemConversations()
	llm := &recordingStreamer{result: ChatResult{Model: "m", Content: "answer"}}
	chats := NewConversations(repo, fakeTranscripts{}, llm)
	chat, _ := chats.Create("Long", "")
	// Three turns of 60,000 characters: 180,000 in total, well over the 100,000 budget
	// but under the 400,000 limit that applies to a single provider request.
	big := strings.Repeat("x", 30_000)
	for i := 0; i < 3; i++ {
		if _, err := repo.AppendConversationMessages(chat.ID, []ChatMessage{{Role: "user", Content: big}, {Role: "assistant", Content: big}}); err != nil {
			t.Fatal(err)
		}
	}
	reply, err := chats.SendStream(context.Background(), chat.ID, "next question", "", func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, message := range llm.request.Messages {
		total += len([]rune(message.Content))
	}
	if total > maxChatContextRunes {
		t.Fatalf("request has %d characters, budget is %d", total, maxChatContextRunes)
	}
	if reply.DroppedMessages == 0 {
		t.Fatalf("expected dropped messages, reply = %#v", reply)
	}
	if last := llm.request.Messages[len(llm.request.Messages)-1]; last.Role != "user" || last.Content != "next question" {
		t.Fatalf("last message = %#v", last)
	}
}
