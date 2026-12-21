package application

import (
	"context"
	"fmt"
	"strings"
	"sync"
)

type ChatStreamer interface {
	Stream(context.Context, ChatRequest, func(string)) (ChatResult, error)
}

// SendStream persists the exchange only after the provider has completed it.
func (c *Conversations) SendStream(ctx context.Context, id, content, model string, delta func(string)) (Reply, error) {
	content = strings.TrimSpace(content)
	if content == "" || len([]rune(content)) > MaxMessageRunes {
		return Reply{}, fmt.Errorf("%w: message must be between 1 and %d characters", ErrInvalidConversation, MaxMessageRunes)
	}
	streamer, ok := c.llm.(ChatStreamer)
	if !ok {
		return Reply{}, ErrLLMUnavailable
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
	messages, droppedCount := BuildHistory(history, content, maxChatContextRunes-len([]rune(system)))
	messages = append([]ChatMessage{{Role: "system", Content: system}}, messages...)
	result, err := streamer.Stream(ctx, ChatRequest{Model: model, Messages: messages}, delta)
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
		if ok, renameErr := c.repository.RenameConversation(id, title); renameErr == nil && ok {
			reply.Title = title
		}
	}
	return reply, nil
}
