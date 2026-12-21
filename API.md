# Local transcription API

The API lets local scripts and agents submit media, poll progress, and retrieve transcripts. It is available at `http://127.0.0.1:8766` while the transcription app is running. The caller must run on the same machine as the app because the server listens on loopback only. The app uses the transcription provider and settings selected in its UI.

An OpenAPI 3.1 description is available at [`/openapi.json`](http://127.0.0.1:8766/openapi.json) when the app is running.

## Submit a transcription

Send the media file as the raw request body. `X-Filename` is optional; when provided, give the transcript a descriptive name with the optional `X-Name` header. If `X-Name` is omitted, the filename without its extension is used. URL-encode non-ASCII names in headers. Model, language, and prompt headers are optional; omitted values use the saved app settings.

```sh
curl -X POST http://127.0.0.1:8766/api/v1/transcriptions \
  -H 'Content-Type: application/octet-stream' \
  -H 'X-Filename: lecture.mp4' \
  -H 'X-Name: GTI611%20lecture%201' \
  --data-binary @lecture.mp4
```

Response (`202 Accepted`):

```json
{"id":"0123456789abcdef0123456789abcdef","name":"GTI611 lecture 1"}
```

Optional headers:

- `X-Model`: OpenAI `gpt-4o-transcribe-diarize` or `gpt-4o-transcribe`; AssemblyAI `assemblyai-universal-3-5-pro`, `assemblyai-universal-2`, `assemblyai-universal-3-5-pro-diarize`, or `assemblyai-universal-2-diarize`. The model must belong to the currently selected provider in Settings.
- `X-Name`: transcript label (up to 200 characters); defaults to the filename stem
- `X-Language`: language code such as `en` or `fr`
- `X-Prompt`: vocabulary or context hint (up to 4,000 characters)

## Poll and retrieve results

Poll the job until its `status` is `complete`, `error`, or `interrupted`:

```sh
curl http://127.0.0.1:8766/api/v1/transcriptions/0123456789abcdef0123456789abcdef
```

The response includes `id`, `name`, `status`, `progress`, `message`, `current_part`, `total_parts`, `duration`, `filename`, `file_size`, `model`, and `audio_available`. The ID uniquely identifies a transcription even when multiple transcriptions use the same name. Add `?detail=1` to include transcript text in the JSON response.

Retrieve the transcript as plain UTF-8 text. The response also has `X-Transcription-ID` and URL-encoded `X-Transcription-Name` headers, so the raw transcript body stays free of metadata:

```sh
curl http://127.0.0.1:8766/api/v1/transcriptions/0123456789abcdef0123456789abcdef/transcript
```

List up to the 100 most recent jobs:

```sh
curl http://127.0.0.1:8766/api/v1/transcriptions
```

If the converted MP3 is available, it can be streamed or downloaded from:

```text
GET /api/v1/transcriptions/{id}/audio
```

The audio endpoint supports HTTP byte ranges for seeking. It returns `404` until the MP3 is ready or if no MP3 was retained for that job.

Delete a finished transcription and its saved audio with `DELETE`. Active jobs cannot be deleted while they are processing:

```sh
curl -X DELETE http://127.0.0.1:8766/api/v1/transcriptions/0123456789abcdef0123456789abcdef
```

## LLM chat

Backend features that need a language model (for example study aids built on transcripts) call OpenAI with the **OpenAI API key saved in Settings**; it is read on each request, so no extra configuration is needed. The key is used even when AssemblyAI is the selected transcription provider, as long as an OpenAI key is saved.

```sh
curl -X POST http://127.0.0.1:8766/api/v1/llm/chat \
  -H 'Content-Type: application/json' \
  -d '{"messages":[{"role":"user","content":"Summarize: ..."}]}'
```

Request fields: `messages` (required; roles `system`, `user`, `assistant`), `model` (optional; defaults to `gpt-4o-mini`; must be one of `gpt-4o-mini`, `gpt-4o`, `gpt-4.1`, `gpt-4.1-mini`, `gpt-4.1-nano`, also listed by `GET /api/v1/llm/models`), `temperature` (optional, 0-2), and `max_tokens` (optional).

Response: `{"model":"...","content":"...","finish_reason":"stop","usage":{"prompt_tokens":0,"completion_tokens":0,"total_tokens":0}}`.

### Sign in with ChatGPT (optional)

Instead of an API key, calls can run on a ChatGPT subscription. The Studying page has a **Sign in with ChatGPT** button. When signed in, the subscription takes priority over the saved API key and the model allowlist changes (`gpt-6-luna` default, `gpt-6-sol`, `gpt-5.5`). `GET /api/v1/llm/models` reports the active `source` (`chatgpt`, `api_key` or `none`), `default` and `models`.

- `POST /api/v1/auth/chatgpt/login` returns `{"url": "..."}` to open in a browser. While signing in, the app listens briefly on a random `127.0.0.1` port for the redirect.
- `GET /api/v1/auth/chatgpt` returns `{"connected", "email", "pending"}`.
- `DELETE /api/v1/auth/chatgpt` signs out and deletes the stored tokens.

The sign-in is the same "token sharing" flow T3 Code uses: OAuth with PKCE at `auth.openai.com`, registering Pangolin as a third-party agent and requesting the `chatgpt.tokens.use.direct` scope. The token is then sent as a bearer to the public `https://api.openai.com/v1/responses`. Which models work depends on the subscription. `temperature` is ignored on this path. Tokens are stored locally in the app database.

Errors: `400` for invalid input or no saved key, `401`/`403`/`429` when OpenAI rejects or rate-limits the key, and `502` when OpenAI is unreachable or failing.

## Study chats

Chats are stored locally and answered with the LLM (ChatGPT subscription if signed in, otherwise the saved API key). A chat can be grounded in one transcription: its transcript is given to the model as context (truncated at 120,000 characters).

- `POST /api/v1/chats` with optional `{"title", "job_id"}` creates an empty chat (`201`). Supplying `{"content", "job_id"?, "model"?}` instead completes the first exchange before creating the chat; success returns `{"chat", "user", "assistant", "model", "usage"}` (`201`). LLM failure leaves no chat behind. An unknown `job_id` returns `400`.
- `POST /api/v1/chats/stream` with `{"content", "job_id"?, "model"?}` creates a chat after its first streamed reply completes. It emits `delta` events, then `done` with `chat`, `user`, `assistant`, `model`, `usage`, `title`, and `dropped_messages`. Failures before the first event use the normal JSON error response; failures after streaming begins emit an `error` event. Failed replies leave no chat behind.
- `GET /api/v1/chats` lists chats, most recently active first.
- `GET /api/v1/chats/{id}` returns `{"chat", "messages"}`.
- `PATCH /api/v1/chats/{id}` with `{"title"}` renames; `DELETE` removes the chat and its messages (`204`).
- `POST /api/v1/chats/{id}/messages` with `{"content", "model"?}` returns `{"user", "assistant", "model", "usage", "title", "dropped_messages"}`. Messages are limited to 20,000 characters; model context has a 100,000-rune combined budget for the system prompt, transcript, and recent complete history. `dropped_messages` reports earlier stored messages omitted to fit that budget. Nothing is stored if the model call fails, so a retry is safe. The first message of a chat names it.

LLM failures use the same status codes as `/api/v1/llm/chat`.

## Limits and errors

- Uploads are limited to 20 GB.
- OpenAI and AssemblyAI require a saved API key.
- Transcription runs in a background worker; callers should poll instead of holding the upload request open for the full transcription.
- Errors are JSON objects with an `error` field, except successful transcript downloads, which are `text/plain`.

Legacy `/api/jobs` routes remain available alongside `/api/v1/transcriptions`.

## Streaming study chat replies

`POST /api/v1/chats/{id}/messages/stream` accepts `{ "content": "...", "model": "..." }` and responds with `text/event-stream`. Each event has a JSON `data:` payload: `delta` carries `{ "text": "..." }`, `done` carries the completed reply (`user`, `assistant`, `model`, `usage`, and `title`), and `error` carries `{ "error": "...", "status": 502 }`. Errors detected before streaming begins use the normal JSON error response and status code. Partial replies are not saved.
