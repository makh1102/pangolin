package sqlite

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"pangolin/internal/application"
	"pangolin/internal/chatgpt"
	"pangolin/internal/domain"
	_ "modernc.org/sqlite"
)

// Store owns the SQLite connection and the files associated with persisted jobs.
type Store struct {
	db       *sql.DB
	audioDir string
}

func Open(dataDir string) (*Store, error) {
	if dataDir == "" {
		dataDir = "data"
	}
	audioDir := filepath.Join(dataDir, "audio")
	if err := os.MkdirAll(audioDir, 0700); err != nil {
		return nil, err
	}
	_ = os.Chmod(dataDir, 0700)
	_ = os.Chmod(audioDir, 0700)
	absDB, err := filepath.Abs(filepath.Join(dataDir, "transcriptions.sqlite3"))
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(absDB)+"?_pragma=busy_timeout(15000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(8)
	store := &Store{db: db, audioDir: audioDir}
	if err := store.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	_ = os.Chmod(absDB, 0600)
	return store, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	if err := s.db.Ping(); err != nil {
		return err
	}
	_, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS transcriptions (
		id TEXT PRIMARY KEY, status TEXT NOT NULL, progress INTEGER NOT NULL DEFAULT 0,
		message TEXT NOT NULL DEFAULT '', transcript TEXT NOT NULL DEFAULT '',
		current_part INTEGER, total_parts INTEGER, duration REAL, filename TEXT NOT NULL,
		name TEXT NOT NULL DEFAULT '', file_size INTEGER NOT NULL, model TEXT NOT NULL,
		language TEXT NOT NULL DEFAULT '',
		created REAL NOT NULL, updated REAL NOT NULL)`)
	if err != nil {
		return err
	}
	cols, err := s.db.Query(`PRAGMA table_info(transcriptions)`)
	if err != nil {
		return err
	}
	defer cols.Close()
	hasName, hasLanguage := false, false
	for cols.Next() {
		var cid, notnull, pk int
		var name, typ string
		var dflt any
		if err := cols.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			return err
		}
		hasName = hasName || name == "name"
		hasLanguage = hasLanguage || name == "language"
	}
	if err := cols.Err(); err != nil {
		return err
	}
	if err := cols.Close(); err != nil {
		return err
	}
	if !hasName {
		if _, err := s.db.Exec(`ALTER TABLE transcriptions ADD COLUMN name TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	if !hasLanguage {
		if _, err := s.db.Exec(`ALTER TABLE transcriptions ADD COLUMN language TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	for _, statement := range []string{
		`UPDATE transcriptions SET name=filename WHERE name=''`,
		`CREATE INDEX IF NOT EXISTS transcriptions_updated ON transcriptions(updated DESC)`,
		`CREATE TABLE IF NOT EXISTS settings (setting_key TEXT PRIMARY KEY, setting_value TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS conversations (id TEXT PRIMARY KEY, title TEXT NOT NULL, job_id TEXT NOT NULL DEFAULT '', created REAL NOT NULL, updated REAL NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS conversation_messages (id INTEGER PRIMARY KEY AUTOINCREMENT, conversation_id TEXT NOT NULL, role TEXT NOT NULL, content TEXT NOT NULL, created REAL NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS conversation_messages_chat ON conversation_messages(conversation_id, id)`,
		`CREATE TABLE IF NOT EXISTS skills (id TEXT PRIMARY KEY, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '', instructions TEXT NOT NULL, created REAL NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS conversations_updated ON conversations(updated DESC)`,
	} {
		if _, err := s.db.Exec(statement); err != nil {
			return err
		}
	}
	_, err = s.db.Exec(`UPDATE transcriptions SET status='interrupted', message='Server restarted before this transcription finished. Any completed part was saved.', updated=? WHERE status IN ('processing','queued')`, time.Now().UnixNano()/1e9)
	return err
}

func (s *Store) LoadSettings() (domain.Settings, error) {
	settings := domain.DefaultSettings()
	rows, err := s.db.Query(`SELECT setting_key, setting_value FROM settings`)
	if err != nil {
		return settings, err
	}
	defer rows.Close()
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return settings, err
		}
		switch key {
		case "api_key":
			settings.APIKey = value
		case "assemblyai_api_key":
			settings.AssemblyAIKey = value
		case "provider":
			settings.Provider = value
		case "model":
			settings.Model = value
		case "language":
			settings.Language = value
		case "prompt":
			settings.Prompt = value
		}
	}
	// Settings saved by a version that still had local transcription.
	if settings.Provider == "local" {
		defaults := domain.DefaultSettings()
		settings.Provider, settings.Model = defaults.Provider, defaults.Model
	}
	return settings, rows.Err()
}

func (s *Store) SaveSettings(settings domain.Settings) (domain.Settings, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return settings, err
	}
	for _, item := range [][2]string{{"provider", settings.Provider}, {"api_key", settings.APIKey}, {"assemblyai_api_key", settings.AssemblyAIKey}, {"model", settings.Model}, {"language", settings.Language}, {"prompt", settings.Prompt}} {
		if _, err := tx.Exec(`INSERT INTO settings(setting_key,setting_value) VALUES(?,?) ON CONFLICT(setting_key) DO UPDATE SET setting_value=excluded.setting_value`, item[0], item[1]); err != nil {
			_ = tx.Rollback()
			return settings, err
		}
	}
	return settings, tx.Commit()
}

func (s *Store) ListJobs() ([]map[string]any, error) {
	rows, err := s.db.Query(`SELECT id,status,progress,message,current_part,total_parts,duration,filename,name,file_size,model,language,created,updated FROM transcriptions ORDER BY created DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []map[string]any{}
	for rows.Next() {
		var id, status, message, filename, name, model, language string
		var progress int
		var currentPart, totalParts sql.NullInt64
		var duration sql.NullFloat64
		var size int64
		var created, updated float64
		if err := rows.Scan(&id, &status, &progress, &message, &currentPart, &totalParts, &duration, &filename, &name, &size, &model, &language, &created, &updated); err != nil {
			return nil, err
		}
		item := map[string]any{"id": id, "status": status, "progress": progress, "message": message, "filename": filename, "name": name, "file_size": size, "model": model, "language": language, "created": created, "updated": updated, "current_part": nullableInt(currentPart), "total_parts": nullableInt(totalParts), "duration": nullableFloat(duration)}
		item["audio_available"] = s.audioExists(id)
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *Store) CreateJob(id string, values map[string]any) error {
	now := float64(time.Now().UnixNano()) / 1e9
	_, err := s.db.Exec(`INSERT INTO transcriptions(id,status,progress,message,transcript,current_part,total_parts,duration,filename,name,file_size,model,language,created,updated) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		id,
		valueOr(values, "status", "processing"),
		valueOr(values, "progress", 1),
		valueOr(values, "message", "Upload received…"),
		valueOr(values, "transcript", ""),
		values["current_part"], values["total_parts"], values["duration"],
		values["filename"], values["name"], values["file_size"], values["model"], values["language"],
		valueOr(values, "created", now), now,
	)
	return err
}

func (s *Store) LoadJob(id string) (map[string]any, error) {
	var status, message, transcript, filename, name, model, language string
	var progress int
	var currentPart, totalParts sql.NullInt64
	var duration sql.NullFloat64
	var size int64
	var created, updated float64
	err := s.db.QueryRow(`SELECT status,progress,message,transcript,current_part,total_parts,duration,filename,name,file_size,model,language,created,updated FROM transcriptions WHERE id=?`, id).Scan(&status, &progress, &message, &transcript, &currentPart, &totalParts, &duration, &filename, &name, &size, &model, &language, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"status": status, "progress": progress, "message": message, "transcript": transcript, "current_part": nullableInt(currentPart), "total_parts": nullableInt(totalParts), "duration": nullableFloat(duration), "filename": filename, "name": name, "file_size": size, "model": model, "language": language, "created": created, "updated": updated}, nil
}

func (s *Store) UpdateJob(id string, values map[string]any) error {
	sets := []string{}
	args := []any{}
	for _, key := range []string{"status", "progress", "message", "transcript", "current_part", "total_parts", "duration", "filename", "name", "file_size", "model", "language"} {
		if value, ok := values[key]; ok {
			sets = append(sets, key+"=?")
			args = append(args, value)
		}
	}
	if len(sets) == 0 {
		return fmt.Errorf("no job fields to update")
	}
	sets = append(sets, "updated=?")
	args = append(args, float64(time.Now().UnixNano())/1e9, id)
	_, err := s.db.Exec(`UPDATE transcriptions SET `+strings.Join(sets, ",")+` WHERE id=?`, args...)
	return err
}

func (s *Store) DeleteFinishedJob(id string) (bool, error) {
	result, err := s.db.Exec(`DELETE FROM transcriptions WHERE id=? AND status IN ('complete','error','interrupted')`, id)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count > 0, err
}

func (s *Store) audioPath(id string) string { return filepath.Join(s.audioDir, id+".mp3") }

func (s *Store) OpenAudio(id string) (application.AudioFile, error) {
	var exists int
	if err := s.db.QueryRow(`SELECT 1 FROM transcriptions WHERE id=?`, id).Scan(&exists); err != nil {
		return nil, err
	}
	return os.Open(s.audioPath(id))
}

func (s *Store) AudioExists(id string) bool { return s.audioExists(id) }

func (s *Store) DeleteAudio(id string) error {
	err := os.Remove(s.audioPath(id))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (s *Store) PersistAudio(id, source string) error {
	staging := filepath.Join(s.audioDir, "."+id+".mp3.tmp")
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(staging, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(staging)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(staging)
		return closeErr
	}
	return os.Rename(staging, s.audioPath(id))
}

func (s *Store) audioExists(id string) bool {
	_, err := os.Stat(s.audioPath(id))
	return err == nil
}

func nullableInt(value sql.NullInt64) any {
	if !value.Valid {
		return nil
	}
	return value.Int64
}

func nullableFloat(value sql.NullFloat64) any {
	if !value.Valid {
		return nil
	}
	return value.Float64
}

func valueOr(values map[string]any, key string, fallback any) any {
	if value, ok := values[key]; ok {
		return value
	}
	return fallback
}

const chatGPTAuthKey = "chatgpt_auth"

func (s *Store) LoadChatGPTAuth() (chatgpt.Credentials, bool, error) {
	var value string
	err := s.db.QueryRow(`SELECT setting_value FROM settings WHERE setting_key=?`, chatGPTAuthKey).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return chatgpt.Credentials{}, false, nil
	}
	if err != nil {
		return chatgpt.Credentials{}, false, err
	}
	var creds chatgpt.Credentials
	if err := json.Unmarshal([]byte(value), &creds); err != nil {
		return chatgpt.Credentials{}, false, err
	}
	return creds, true, nil
}

func (s *Store) SaveChatGPTAuth(creds chatgpt.Credentials) error {
	raw, err := json.Marshal(creds)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO settings(setting_key,setting_value) VALUES(?,?) ON CONFLICT(setting_key) DO UPDATE SET setting_value=excluded.setting_value`, chatGPTAuthKey, string(raw))
	return err
}

func (s *Store) DeleteChatGPTAuth() error {
	_, err := s.db.Exec(`DELETE FROM settings WHERE setting_key=?`, chatGPTAuthKey)
	return err
}

func (s *Store) ChatGPTHostID() (string, error) {
	var value string
	err := s.db.QueryRow(`SELECT setting_value FROM settings WHERE setting_key='chatgpt_host_id'`).Scan(&value)
	if err == nil {
		return value, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	value = fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
	if _, err := s.db.Exec(`INSERT INTO settings(setting_key,setting_value) VALUES('chatgpt_host_id',?) ON CONFLICT(setting_key) DO NOTHING`, value); err != nil {
		return "", err
	}
	return value, nil
}
