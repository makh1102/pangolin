package application

// BuildHistory returns the newest complete user turns that fit budgetRunes.
// The current user message is always included; it is clipped only when it
// alone exceeds the budget. droppedCount counts stored messages omitted.
func BuildHistory(history []ConversationMessage, newUser string, budgetRunes int) (kept []ChatMessage, droppedCount int) {
	if budgetRunes < 0 {
		budgetRunes = 0
	}
	newUser = clipRunes(newUser, budgetRunes)
	remaining := budgetRunes - len([]rune(newUser))
	start := len(history)
	for start > 0 {
		// A turn starts with a user message. Walking backwards past assistant
		// messages lets us add only complete turns, never an orphan assistant.
		turnStart := start - 1
		for turnStart >= 0 && history[turnStart].Role != "user" {
			turnStart--
		}
		if turnStart < 0 {
			break
		}
		cost := 0
		for i := turnStart; i < start; i++ {
			cost += len([]rune(history[i].Content))
		}
		if cost > remaining {
			break
		}
		remaining -= cost
		start = turnStart
	}
	droppedCount = start
	kept = make([]ChatMessage, 0, len(history)-start+1)
	for _, message := range history[start:] {
		kept = append(kept, ChatMessage{Role: message.Role, Content: message.Content})
	}
	kept = append(kept, ChatMessage{Role: "user", Content: newUser})
	return kept, droppedCount
}
