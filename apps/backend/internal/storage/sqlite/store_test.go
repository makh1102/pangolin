package sqlite

import (
	"database/sql"
	"os"
	"pangolin/internal/application"
	"pangolin/internal/chatgpt"
	"path/filepath"
	"testing"
	"time"

	"pangolin/internal/domain"
)

func TestStorePersistsSettingsAndJobs(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	settings, err := store.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settings != domain.DefaultSettings() {
		t.Fatalf("initial settings = %#v", settings)
	}
	wantSettings := domain.Settings{Provider: domain.ProviderAssemblyAI, Model: domain.AssemblyModelUniversal2, Language: "en"}
	if _, err := store.SaveSettings(wantSettings); err != nil {
		t.Fatal(err)
	}
	gotSettings, err := store.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if gotSettings != wantSettings {
		t.Fatalf("loaded settings = %#v, want %#v", gotSettings, wantSettings)
	}

	const id = "00112233445566778899aabbccddeeff"
	job := map[string]any{
		"status": "processing", "progress": 1, "message": "started", "transcript": "",
		"filename": "audio.mp3", "name": "Audio", "file_size": int64(12), "model": "gpt-4o-transcribe", "language": "en",
	}
	if err := store.CreateJob(id, job); err != nil {
		t.Fatal(err)
	}
	if deleted, err := store.DeleteFinishedJob(id); err != nil || deleted {
		t.Fatalf("DeleteFinishedJob(active job) = %t, %v; want false, nil", deleted, err)
	}
	if err := store.UpdateJob(id, map[string]any{"status": "complete", "progress": 100, "transcript": "hello"}); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.LoadJob(id)
	if err != nil {
		t.Fatal(err)
	}
	if loaded["status"] != "complete" || loaded["transcript"] != "hello" {
		t.Fatalf("loaded job = %#v", loaded)
	}
	jobs, err := store.ListJobs()
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0]["id"] != id {
		t.Fatalf("listed jobs = %#v", jobs)
	}
	if deleted, err := store.DeleteFinishedJob(id); err != nil || !deleted {
		t.Fatalf("DeleteFinishedJob(completed job) = %t, %v; want true, nil", deleted, err)
	}
	loaded, err = store.LoadJob(id)
	if err != nil || loaded != nil {
		t.Fatalf("LoadJob after delete = %#v, %v; want nil, nil", loaded, err)
	}
}

func TestLoadSettingsReplacesRemovedLocalProvider(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.SaveSettings(domain.Settings{Provider: "local", Model: "whisper.cpp-base", APIKey: "kept"}); err != nil {
		t.Fatal(err)
	}
	got, err := store.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	want := domain.DefaultSettings()
	want.APIKey = "kept"
	if got != want {
		t.Fatalf("loaded settings = %#v, want %#v", got, want)
	}
}

func TestOpenMigratesExistingDatabase(t *testing.T) {
	dataDir := t.TempDir()
	databasePath := filepath.Join(dataDir, "transcriptions.sqlite3")
	db, err := sql.Open("sqlite", "file:"+databasePath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE transcriptions (
		id TEXT PRIMARY KEY, status TEXT NOT NULL, progress INTEGER NOT NULL DEFAULT 0,
		message TEXT NOT NULL DEFAULT '', transcript TEXT NOT NULL DEFAULT '',
		current_part INTEGER, total_parts INTEGER, duration REAL, filename TEXT NOT NULL,
		file_size INTEGER NOT NULL, model TEXT NOT NULL, created REAL NOT NULL, updated REAL NOT NULL)`)
	if err == nil {
		_, err = db.Exec(`INSERT INTO transcriptions(id,status,progress,message,transcript,filename,file_size,model,created,updated) VALUES(?,?,?,?,?,?,?,?,?,?)`, "00112233445566778899aabbccddeeff", "processing", 30, "working", "part", "old.wav", 5, "gpt-4o-transcribe", 1, 1)
	}
	closeErr := db.Close()
	if err != nil {
		t.Fatal(err)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}

	store, err := Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	job, err := store.LoadJob("00112233445566778899aabbccddeeff")
	if err != nil {
		t.Fatal(err)
	}
	if job["status"] != "interrupted" || job["name"] != "old.wav" || job["language"] != "" {
		t.Fatalf("migrated job = %#v", job)
	}
}

func TestStorePersistsAudioAtomically(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	const id = "00112233445566778899aabbccddeeff"
	if err := store.CreateJob(id, map[string]any{
		"filename": "audio.mp3", "name": "Audio", "file_size": int64(4), "model": "gpt-4o-transcribe", "language": "",
	}); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "audio.mp3")
	if err := os.WriteFile(source, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.PersistAudio(id, source); err != nil {
		t.Fatal(err)
	}
	if !store.AudioExists(id) {
		t.Fatal("expected persisted audio to exist")
	}
	file, err := store.OpenAudio(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteAudio(id); err != nil {
		t.Fatal(err)
	}
	if store.AudioExists(id) {
		t.Fatal("expected deleted audio to be absent")
	}
}

func TestChatGPTAuthRoundTripStaysOutOfSettings(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, ok, err := store.LoadChatGPTAuth(); err != nil || ok {
		t.Fatalf("empty store: ok=%v err=%v", ok, err)
	}
	want := chatgpt.Credentials{AccessToken: "at", RefreshToken: "rt", ClientID: "acct", Email: "a@b.c"}
	if err := store.SaveChatGPTAuth(want); err != nil {
		t.Fatal(err)
	}
	got, ok, err := store.LoadChatGPTAuth()
	if err != nil || !ok || got.AccessToken != "at" || got.ClientID != "acct" {
		t.Fatalf("got=%#v ok=%v err=%v", got, ok, err)
	}
	settings, err := store.LoadSettings()
	if err != nil || settings.APIKey != "" {
		t.Fatalf("settings=%#v err=%v", settings, err)
	}
	if err := store.DeleteChatGPTAuth(); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := store.LoadChatGPTAuth(); ok {
		t.Fatal("credentials should be deleted")
	}
}

func TestConversationsRoundTrip(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	chat, err := store.CreateConversation(application.Conversation{ID: "c1", Title: "New chat", JobID: "j1"})
	if err != nil || chat.Created == 0 {
		t.Fatalf("chat=%#v err=%v", chat, err)
	}
	if missing, err := store.LoadConversation("nope"); err != nil || missing != nil {
		t.Fatalf("missing=%v err=%v", missing, err)
	}
	stored, err := store.AppendConversationMessages("c1", []application.ChatMessage{{Role: "user", Content: "hi"}, {Role: "assistant", Content: "hello"}})
	if err != nil || len(stored) != 2 || stored[0].ID >= stored[1].ID {
		t.Fatalf("stored=%#v err=%v", stored, err)
	}
	messages, _ := store.ListConversationMessages("c1")
	if len(messages) != 2 || messages[1].Content != "hello" {
		t.Fatalf("messages = %#v", messages)
	}
	if ok, _ := store.RenameConversation("c1", "Renamed"); !ok {
		t.Fatal("rename should succeed")
	}
	list, _ := store.ListConversations()
	if len(list) != 1 || list[0].Title != "Renamed" {
		t.Fatalf("list = %#v", list)
	}
	if ok, err := store.DeleteConversation("c1"); err != nil || !ok {
		t.Fatalf("delete ok=%v err=%v", ok, err)
	}
	if messages, _ := store.ListConversationMessages("c1"); len(messages) != 0 {
		t.Fatal("messages should be deleted with the chat")
	}
}

func TestListConversationsPrunesOnlyStaleEmptyChats(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for _, id := range []string{"stale-empty", "recent-empty", "stale-used"} {
		if _, err := store.CreateConversation(application.Conversation{ID: id, Title: id}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.AppendConversationMessages("stale-used", []application.ChatMessage{{Role: "user", Content: "kept"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`UPDATE conversations SET updated=? WHERE id IN ('stale-empty','stale-used')`, nowSeconds()-2*time.Hour.Seconds()); err != nil {
		t.Fatal(err)
	}
	chats, err := store.ListConversations()
	if err != nil {
		t.Fatal(err)
	}
	if len(chats) != 2 || chats[0].ID == "stale-empty" || chats[1].ID == "stale-empty" {
		t.Fatalf("list retained stale empty chat or removed active chat: %#v", chats)
	}
}
