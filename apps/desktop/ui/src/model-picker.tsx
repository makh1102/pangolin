import { useEffect, useState } from 'react';
import { PillMenu } from './pill-menu';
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

const EFFORT_LABELS: Record<string, string> = { low: 'Low', medium: 'Medium', high: 'High', xhigh: 'Extra high', max: 'Max', ultra: 'Ultra' };

function readEffort(): string {
  try { return window.localStorage.getItem('study-chat-effort') || 'medium'; } catch { return 'medium'; }
}

function saveChoice(source: string, model: string): void {
  try { window.localStorage.setItem(`study-chat-model:${source}`, model); } catch { /* Storage can be unavailable. */ }
}

export function ModelPicker({ authKey, onModelChange, onReasoningChange }: { authKey: unknown; onModelChange: (model: string) => void; onReasoningChange: (effort: string) => void }) {
  const [available, setAvailable] = useState<LLMModels | null>(null);
  const [selected, setSelected] = useState('');
  const [effort, setEffort] = useState(readEffort());
  const efforts = available?.reasoning_efforts[selected] ?? [];
  const canReason = efforts.length > 0;
  // Keep a remembered effort only if this model accepts it.
  const activeEffort = efforts.includes(effort) ? effort : efforts.includes('medium') ? 'medium' : efforts[0] ?? '';

  useEffect(() => { onReasoningChange(canReason ? activeEffort : ''); }, [canReason, activeEffort]);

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

  return <>
    <PillMenu
      ariaLabel={label}
      label={selected ? modelLabel(selected) : 'Model'}
      value={selected}
      title={selected}
      disabled={disabled}
      width={220}
      options={orderedModels.map((model) => ({ value: model, label: modelLabel(model) }))}
      onChange={(model) => {
        if (!available || available.source === 'none') return;
        setSelected(model);
        saveChoice(available.source, model);
        onModelChange(model);
      }}
    />
    {canReason && <>
      <span className="pill-sep" aria-hidden="true" />
      <PillMenu
        ariaLabel="Reasoning effort"
        label={EFFORT_LABELS[activeEffort] ?? activeEffort}
        value={activeEffort}
        width={160}
        options={efforts.map((value) => ({ value, label: `${EFFORT_LABELS[value] ?? value} effort` }))}
        onChange={(value) => {
          setEffort(value);
          try { window.localStorage.setItem('study-chat-effort', value); } catch { /* Storage can be unavailable. */ }
        }}
      />
    </>}
  </>;
}
