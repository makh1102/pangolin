import React, { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { PillMenu } from './pill-menu';
import { api, apiData, streamChat } from './api';
import type { components } from './api-schema';
import { Icon } from './icons';
import { ModelPicker } from './model-picker';
import { SkillsPicker } from './skills';
import { Markdown } from './markdown';

export type Chat = components['schemas']['Chat'];
type ChatMessage = components['schemas']['ChatMessage'];
type Job = components['schemas']['Job'];

const PENDING_ID = -1;
const STREAM_ID = -2;

type Props = {
  chatId: string | null;
  jobs: Job[];
  // Changes when the login state changes, so the readiness notice refreshes.
  authKey: unknown;
  onChange: (chat: Chat, select: boolean) => void;
  onDeleted: (id: string) => void;
};

export function ChatView({ chatId, jobs, authKey, onChange, onDeleted }: Props) {
  const [chat, setChat] = useState<Chat | null>(null);
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [loading, setLoading] = useState(false);
  const [input, setInput] = useState('');
  const [sending, setSending] = useState(false);
  const [error, setError] = useState('');
  const [historyTruncated, setHistoryTruncated] = useState(false);
  const [jobId, setJobId] = useState('');
  const [source, setSource] = useState<string>('');
  const [model, setModel] = useState('');
  const [reasoning, setReasoning] = useState('');
  const [thinking, setThinking] = useState('');
  const [skills, setSkills] = useState<string[]>([]);
  const sendingRef = useRef(false);
  const skipLoadFor = useRef<string | null>(null);
  const bottom = useRef<HTMLDivElement>(null);
  const box = useRef<HTMLTextAreaElement>(null);
  const streamController = useRef<AbortController | null>(null);

  useEffect(() => () => streamController.current?.abort(), [chatId]);

  useEffect(() => {
    let cancelled = false;
    apiData(api.GET('/api/v1/llm/models', { cache: 'no-store' }), 'Could not check the AI login.')
      .then((models) => { if (!cancelled) setSource(models.source); })
      .catch(() => { if (!cancelled) setSource(''); });
    return () => { cancelled = true; };
  }, [authKey]);

  useEffect(() => {
    setError('');
    setHistoryTruncated(false);
    if (!chatId) {
      setChat(null);
      setMessages([]);
      return;
    }
    if (skipLoadFor.current === chatId) {
      skipLoadFor.current = null;
      return;
    }
    let cancelled = false;
    setLoading(true);
    apiData(api.GET('/api/v1/chats/{id}', { params: { path: { id: chatId } }, cache: 'no-store' }), 'Could not load this chat.')
      .then((data) => { if (!cancelled) { setChat(data.chat); setMessages(data.messages); } })
      .catch((cause) => { if (!cancelled) setError(cause.message); })
      .finally(() => { if (!cancelled) setLoading(false); });
    return () => { cancelled = true; };
  }, [chatId]);

  useLayoutEffect(() => {
    bottom.current?.scrollIntoView({ block: 'end' });
  }, [messages.length, sending, loading]);

  async function send() {
    const text = input.trim();
    if (!text || sendingRef.current) return;
    sendingRef.current = true;
    setSending(true);
    setError('');
    setThinking('');
    setInput('');
    if (box.current) box.current.style.height = 'auto';
    setMessages((current) => [...current, { id: PENDING_ID, role: 'user', content: text, created: Date.now() / 1000 }]);
    const controller = new AbortController();
    streamController.current = controller;
    try {
      let id = chatId;
      let active = chat;
      const creating = !id;
      const reply = await streamChat(id, text, model, reasoning, skills, controller.signal, (delta) => {
        setMessages((current) => {
          const existing = current.find((message) => message.id === STREAM_ID);
          if (existing) return current.map((message) => message.id === STREAM_ID ? { ...message, content: message.content + delta } : message);
          return [...current, { id: STREAM_ID, role: 'assistant', content: delta, created: Date.now() / 1000 }];
        });
      }, (summary) => setThinking((current) => current + summary), creating ? jobId : undefined);
      streamController.current = null;
      if (creating) {
        if (!reply.chat || controller.signal.aborted) throw new Error('Could not start a chat.');
        active = reply.chat;
        id = active.id;
        skipLoadFor.current = id;
        setChat(active);
        onChange(active, true);
      }
      if (reply.dropped_messages > 0) setHistoryTruncated(true);
      setMessages((current) => [...current.filter((message) => message.id !== PENDING_ID && message.id !== STREAM_ID), reply.user, reply.assistant]);
      if (active) {
        const updated = { ...active, title: reply.title, updated: reply.assistant.created };
        setChat(updated);
        onChange(updated, false);
      }
    } catch (cause) {
      streamController.current = null;
      if (controller.signal.aborted) return;
      setMessages((current) => current.filter((message) => message.id !== PENDING_ID && message.id !== STREAM_ID));
      if (cause instanceof DOMException && cause.name === 'AbortError') return;
      setInput(text);
      setError(cause instanceof Error ? cause.message : 'Could not get a reply.');
    } finally {
      sendingRef.current = false;
      setSending(false);
      setThinking('');
      box.current?.focus();
    }
  }

  async function remove() {
    if (!chatId || !window.confirm('Delete this chat?')) return;
    try {
      const result = await api.DELETE('/api/v1/chats/{id}', { params: { path: { id: chatId } } });
      if (!result.response.ok) throw new Error('Could not delete this chat.');
      onDeleted(chatId);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not delete this chat.');
    }
  }

  const finished = jobs.filter((job) => job.status === 'complete');
  const attached = jobs.find((job) => job.id === (chat?.job_id || ''));
  const attachedName = attached ? attached.name || attached.filename : chat?.job_id ? 'Deleted transcription' : '';
  const empty = !loading && messages.length === 0;

  const attachedOptions = [{ value: '', label: 'No transcript' }, ...finished.map((job) => ({ value: job.id, label: job.name || job.filename }))];
  const suggestions = ['Summarize the key points', 'Quiz me on this material', 'Explain the hardest concept simply'];

  return (
    <section className="chat" key={chatId || 'new'}>
      {chatId && chat && <div className="chat-head">
        <div><strong>{chat.title}</strong>{attachedName && <small>Using transcript: {attachedName}</small>}</div>
        <button type="button" className="ghost icon-only" onClick={remove} aria-label="Delete chat" title="Delete chat"><Icon name="trash" /></button>
      </div>}
      <div className="chat-messages" aria-live="polite">
        <div className={`chat-column${empty ? ' is-empty' : ''}`}>
          {source === 'none' && <div className="notice" role="note">Sign in with ChatGPT (top right) or add an OpenAI API key in Settings to chat.</div>}
          {empty && <div className="chat-empty">
            <img className="brand-mark" src="/logo.svg" alt="" onError={(event) => { event.currentTarget.style.display = 'none'; }} />
            <h1>What do you want to study?</h1>
            <p>Ask questions, get explanations, or quiz yourself{finished.length ? ' — optionally from one of your transcripts' : ''}.</p>
            <div className="suggestions">
              {suggestions.map((text) => <button key={text} type="button" onClick={() => { setInput(text); box.current?.focus(); }}>{text}</button>)}
            </div>
          </div>}
          {loading && <p className="hint">Loading…</p>}
          {historyTruncated && <p className="hint">Earlier messages are no longer sent to the model.</p>}
          {messages.map((message) => (
            <div key={message.id} className={`bubble ${message.role}`}>{message.role === 'assistant' ? <Markdown content={message.content} /> : message.content}</div>
          ))}
          {sending && !messages.some((message) => message.id === STREAM_ID) && <div className="bubble assistant pending">
            <span>Thinking…</span>
            {thinking.trim() && <div className="reasoning"><Markdown content={thinking} /></div>}
          </div>}
          {error && <div className="notice error" role="alert">{error}</div>}
          <div ref={bottom} />
        </div>
      </div>
      <div className="composer-wrap">
        <form className="chat-composer" onSubmit={(event) => { event.preventDefault(); void send(); }}>
          <textarea
            ref={box}
            rows={1}
            value={input}
            maxLength={20000}
            placeholder="Ask a question…"
            aria-label="Message"
            onChange={(event) => {
              setInput(event.currentTarget.value);
              event.currentTarget.style.height = 'auto';
              event.currentTarget.style.height = `${Math.min(event.currentTarget.scrollHeight, 220)}px`;
            }}
            onKeyDown={(event) => {
              if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing) {
                event.preventDefault();
                void send();
              }
            }}
          />
          <div className="composer-bar">
            <ModelPicker authKey={authKey} onModelChange={setModel} onReasoningChange={setReasoning} />
            <span className="pill-sep" aria-hidden="true" />
            <SkillsPicker selected={skills} onChange={setSkills} />
            {!chatId && finished.length > 0 && <>
              <span className="pill-sep" aria-hidden="true" />
              <PillMenu ariaLabel="Transcript to study from" label={attachedOptions.find((option) => option.value === jobId)?.label ?? 'No transcript'} value={jobId} options={attachedOptions} onChange={setJobId} width={260} />
            </>}
            <span className="composer-spacer" />
            <button type="submit" className="send-btn" disabled={!input.trim() || sending} aria-label="Send message" title="Send (Enter)"><Icon name="arrowUp" /></button>
          </div>
        </form>
        <p className="composer-hint"><kbd>Enter</kbd> to send · <kbd>Shift Enter</kbd> for a new line</p>
      </div>
    </section>
  );
}
