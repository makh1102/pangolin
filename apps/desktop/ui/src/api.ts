import createClient from 'openapi-fetch';
import type { components, paths } from './api-schema';

export const api = createClient<paths>({ baseUrl: '' });

type ApiResult<T> = {
  data?: T;
  error?: unknown;
  response: Response;
};

function readError(error: unknown): string | undefined {
  if (!error || typeof error !== 'object' || !('error' in error)) return undefined;
  const message = error.error;
  return typeof message === 'string' ? message : undefined;
}

export async function apiData<T>(resultPromise: Promise<ApiResult<T>>, fallback: string): Promise<T> {
  const result = await resultPromise;
  if (!result.response.ok) throw new Error(readError(result.error) || fallback);
  if (result.data === undefined) throw new Error(fallback);
  return result.data;
}

export type StreamReply = { chat?: components['schemas']['Chat']; user: components['schemas']['ChatMessage']; assistant: components['schemas']['ChatMessage']; model: string; usage: components['schemas']['ChatUsage']; title: string; dropped_messages: number };
export async function streamChat(id: string | null, content: string, model: string, reasoning: string, skills: string[], signal: AbortSignal, onDelta: (text: string) => void, onReasoning: (text: string) => void, jobId?: string): Promise<StreamReply> {
  const route = id ? `/api/v1/chats/${encodeURIComponent(id)}/messages/stream` : '/api/v1/chats/stream';
  const response = await fetch(route, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ content, model, reasoning: reasoning || undefined, skills: skills.length ? skills : undefined, job_id: jobId || undefined }), signal });
  if (!response.ok) {
    let message = 'Could not get a reply.';
    try { const data = await response.json() as { error?: unknown }; if (typeof data.error === 'string') message = data.error; } catch { /* use fallback */ }
    throw new Error(message);
  }
  if (!response.body) throw new Error('Could not get a reply.');
  const reader = response.body.getReader(); const decoder = new TextDecoder(); let buffer = ''; let completed: StreamReply | undefined;
  const consume = (frame: string) => {
    let event = 'message'; const data: string[] = [];
    for (const line of frame.split(/\r?\n/)) { if (line.startsWith('event:')) event = line.slice(6).trim(); else if (line.startsWith('data:')) data.push(line.slice(5).trim()); }
    if (!data.length) return; const value = JSON.parse(data.join('\n')) as Record<string, unknown>;
    if (event === 'delta' && typeof value.text === 'string') onDelta(value.text);
    if (event === 'reasoning' && typeof value.text === 'string') onReasoning(value.text);
    if (event === 'done') completed = value as unknown as StreamReply;
    if (event === 'error') throw new Error(typeof value.error === 'string' ? value.error : 'Could not get a reply.');
  };
  while (true) { const { value, done } = await reader.read(); buffer += decoder.decode(value, { stream: !done }); const frames = buffer.split(/\r?\n\r?\n/); buffer = frames.pop() || ''; for (const frame of frames) consume(frame); if (done) break; }
  if (buffer.trim()) consume(buffer); if (!completed) throw new Error('The reply stream ended unexpectedly.'); return completed;
}

export function transcriptionAudioURL(id: string): string {
  return `/api/v1/transcriptions/${encodeURIComponent(id)}/audio`;
}

export function uploadTranscription(
  file: Blob,
  headers: Record<string, string>,
  onProgress: (percent: number) => void,
): Promise<components['schemas']['CreatedJob']> {
  return new Promise((resolve, reject) => {
    const request = new XMLHttpRequest();
    request.open('POST', '/api/v1/transcriptions');
    request.responseType = 'json';
    Object.entries(headers).forEach(([name, value]) => request.setRequestHeader(name, value));
    request.upload.addEventListener('progress', (event) => {
      if (event.lengthComputable && event.total > 0) {
        onProgress(Math.min(100, Math.round((event.loaded / event.total) * 100)));
      }
    });
    request.addEventListener('load', () => {
      const response = request.response as { error?: unknown; id?: unknown; name?: unknown } | null;
      if (request.status < 200 || request.status >= 300) {
        reject(new Error(typeof response?.error === 'string' ? response.error : 'Could not start transcription.'));
      } else if (typeof response?.id !== 'string' || typeof response?.name !== 'string') {
        reject(new Error('Could not start transcription.'));
      } else {
        resolve({ id: response.id, name: response.name });
      }
    });
    request.addEventListener('error', () => reject(new Error('Audio upload failed. Check your connection and try again.')));
    request.addEventListener('abort', () => reject(new Error('Audio upload was canceled.')));
    request.send(file);
  });
}
