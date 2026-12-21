import { useEffect, useState } from 'react';
import { Select } from '@mantine/core';
import { api, apiData } from './api';
import type { components } from './api-schema';

type LLMModels = components['schemas']['LLMModels'];

function modelLabel(model: string): string {
  return model
    .replace(/^gpt-/, 'GPT-')
    .replace(/-(\d)/g, ' $1')
    .replace(/-([a-z])/g, (_, letter: string) => ` ${letter.toUpperCase()}`);
}

function readChoice(source: string): string | null {
  try { return window.localStorage.getItem(`study-chat-model:${source}`); } catch { return null; }
}

function saveChoice(source: string, model: string): void {
  try { window.localStorage.setItem(`study-chat-model:${source}`, model); } catch { /* Storage can be unavailable. */ }
}

export function ModelPicker({ authKey, onModelChange }: { authKey: unknown; onModelChange: (model: string) => void }) {
  const [available, setAvailable] = useState<LLMModels | null>(null);
  const [selected, setSelected] = useState('');

  useEffect(() => {
    let cancelled = false;
    setAvailable(null);
    apiData(api.GET('/api/v1/llm/models', { cache: 'no-store' }), 'Could not load chat models.')
      .then((models) => {
        if (cancelled) return;
        setAvailable(models);
        const remembered = models.source === 'none' ? null : readChoice(models.source);
        const model = remembered && models.models.includes(remembered) ? remembered : models.default;
        setSelected(model);
        onModelChange(model);
      })
      .catch(() => { if (!cancelled) { setAvailable(null); setSelected(''); onModelChange(''); } });
    return () => { cancelled = true; };
  }, [authKey]);

  const models = available?.models ?? [];
  const orderedModels = available ? [available.default, ...models.filter((model) => model !== available.default)] : [];
  const disabled = !available || available.source === 'none';
  const label = available?.source === 'none' ? 'Model (sign in to chat)' : 'Model';

  return <div className="model-picker">
    <Select
      aria-label={label}
      label={label}
      allowDeselect={false}
      value={selected || null}
      onChange={(model) => {
        if (!model || !available || available.source === 'none') return;
        setSelected(model);
        saveChoice(available.source, model);
        onModelChange(model);
      }}
      data={orderedModels.map((model) => ({ value: model, label: modelLabel(model) }))}
      disabled={disabled}
      comboboxProps={{ withinPortal: true }}
    />
    {selected && <span className="model-picker-slug" title={selected}>{selected}</span>}
  </div>;
}
