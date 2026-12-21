package sqlite

import (
	"database/sql"
	"errors"
	"time"

	"pangolin/internal/application"
)

func nowSeconds() float64 { return float64(time.Now().UnixNano()) / 1e9 }

func (s *Store) CreateConversation(c application.Conversation) (application.Conversation, error) {
	c.Created = nowSeconds()
	c.Updated = c.Created
	_, err := s.db.Exec(`INSERT INTO conversations(id,title,job_id,created,updated) VALUES(?,?,?,?,?)`, c.ID, c.Title, c.JobID, c.Created, c.Updated)
	return c, err
}

func (s *Store) ListConversations() ([]application.Conversation, error) {
	// Failed first sends can leave legacy empty chats behind. Keep them briefly
	// for recovery, then remove them when the collection is next read.
	if _, err := s.db.Exec(`DELETE FROM conversations WHERE updated < ? AND NOT EXISTS (SELECT 1 FROM conversation_messages WHERE conversation_id=conversations.id)`, nowSeconds()-time.Hour.Seconds()); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT id,title,job_id,created,updated FROM conversations ORDER BY updated DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []application.Conversation{}
	for rows.Next() {
		var c application.Conversation
		if err := rows.Scan(&c.ID, &c.Title, &c.JobID, &c.Created, &c.Updated); err != nil {
			return nil, err
		}
		result = append(result, c)
	}
	return result, rows.Err()
}

func (s *Store) LoadConversation(id string) (*application.Conversation, error) {
	var c application.Conversation
	err := s.db.QueryRow(`SELECT id,title,job_id,created,updated FROM conversations WHERE id=?`, id).Scan(&c.ID, &c.Title, &c.JobID, &c.Created, &c.Updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (s *Store) RenameConversation(id, title string) (bool, error) {
	result, err := s.db.Exec(`UPDATE conversations SET title=? WHERE id=?`, title, id)
	if err != nil {
		return false, err
	}
	n, _ := result.RowsAffected()
	return n > 0, nil
}

func (s *Store) DeleteConversation(id string) (bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM conversation_messages WHERE conversation_id=?`, id); err != nil {
		return false, err
	}
	result, err := tx.Exec(`DELETE FROM conversations WHERE id=?`, id)
	if err != nil {
		return false, err
	}
	n, _ := result.RowsAffected()
	return n > 0, tx.Commit()
}

func (s *Store) ListConversationMessages(id string) ([]application.ConversationMessage, error) {
	rows, err := s.db.Query(`SELECT id,role,content,created FROM conversation_messages WHERE conversation_id=? ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []application.ConversationMessage{}
	for rows.Next() {
		var m application.ConversationMessage
		if err := rows.Scan(&m.ID, &m.Role, &m.Content, &m.Created); err != nil {
			return nil, err
		}
		result = append(result, m)
	}
	return result, rows.Err()
}

func (s *Store) AppendConversationMessages(id string, messages []application.ChatMessage) ([]application.ConversationMessage, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	now := nowSeconds()
	stored := make([]application.ConversationMessage, 0, len(messages))
	for _, message := range messages {
		result, err := tx.Exec(`INSERT INTO conversation_messages(conversation_id,role,content,created) VALUES(?,?,?,?)`, id, message.Role, message.Content, now)
		if err != nil {
			return nil, err
		}
		rowID, _ := result.LastInsertId()
		stored = append(stored, application.ConversationMessage{ID: rowID, Role: message.Role, Content: message.Content, Created: now})
	}
	if _, err := tx.Exec(`UPDATE conversations SET updated=? WHERE id=?`, now, id); err != nil {
		return nil, err
	}
	return stored, tx.Commit()
}
