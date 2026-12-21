package application

import (
	"context"
	"fmt"
	"strings"
)

// CreateWithFirstMessage keeps a new chat invisible until its first model reply
// succeeds. Existing empty-chat creation remains available through Create.
func (c *Conversations) CreateWithFirstMessage(ctx context.Context, content, jobID, model string) (Conversation, Reply, error) {
	return c.createWithFirstMessage(ctx, content, jobID, model, nil)
}

// CreateWithFirstMessageStream keeps the chat invisible until its streamed reply succeeds.
func (c *Conversations) CreateWithFirstMessageStream(ctx context.Context, content, jobID, model string, delta func(string)) (Conversation, Reply, error) {
	return c.createWithFirstMessage(ctx, content, jobID, model, delta)
}

func (c *Conversations) createWithFirstMessage(ctx context.Context, content, jobID, model string, delta func(string)) (Conversation, Reply, error) {
	content = strings.TrimSpace(content)
	if content == "" || len([]rune(content)) > MaxMessageRunes {
		return Conversation{}, Reply{}, fmt.Errorf("%w: message must be between 1 and %d characters", ErrInvalidConversation, MaxMessageRunes)
	}
	if jobID != "" {
		job, err := c.transcripts.LoadJob(jobID)
		if err != nil {
			return Conversation{}, Reply{}, err
		}
		if job == nil {
			return Conversation{}, Reply{}, ErrTranscriptNotFound
		}
	}
	conversation := Conversation{Title: clipRunes(strings.Join(strings.Fields(content), " "), 60), JobID: jobID}
	if conversation.Title == "" {
		conversation.Title = defaultChatTitle
	}
	system, err := c.systemPrompt(conversation)
	if err != nil {
		return Conversation{}, Reply{}, err
	}
	request := ChatRequest{Model: model, Messages: []ChatMessage{{Role: "system", Content: system}, {Role: "user", Content: content}}}
	var result ChatResult
	if delta == nil {
		result, err = c.llm.Chat(ctx, request)
	} else {
		streamer, ok := c.llm.(ChatStreamer)
		if !ok {
			return Conversation{}, Reply{}, ErrLLMUnavailable
		}
		result, err = streamer.Stream(ctx, request, delta)
	}
	if err != nil {
		return Conversation{}, Reply{}, err
	}
	answer := strings.TrimSpace(result.Content)
	if answer == "" {
		answer = "(The model returned an empty reply.)"
	}
	conversation.ID, err = newID()
	if err != nil {
		return Conversation{}, Reply{}, err
	}
	conversation, err = c.repository.CreateConversation(conversation)
	if err != nil {
		return Conversation{}, Reply{}, err
	}
	stored, err := c.repository.AppendConversationMessages(conversation.ID, []ChatMessage{{Role: "user", Content: content}, {Role: "assistant", Content: answer}})
	if err != nil {
		_, _ = c.repository.DeleteConversation(conversation.ID)
		return Conversation{}, Reply{}, err
	}
	return conversation, Reply{User: stored[0], Assistant: stored[1], Model: result.Model, Usage: result.Usage, Title: conversation.Title}, nil
}
