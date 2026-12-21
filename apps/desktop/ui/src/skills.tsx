import { useEffect, useState } from 'react';
import { Modal, Popover, TextInput, Textarea } from '@mantine/core';
import { api, apiData } from './api';
import type { components } from './api-schema';
import { Icon } from './icons';

type Skill = components['schemas']['Skill'];
const MAX_SELECTED = 5;
const STORAGE_KEY = 'study-chat-skills';

function readSelected(): string[] {
  try { const value = JSON.parse(window.localStorage.getItem(STORAGE_KEY) || '[]'); return Array.isArray(value) ? value.filter((id) => typeof id === 'string') : []; } catch { return []; }
}

function saveSelected(ids: string[]): void {
  try { window.localStorage.setItem(STORAGE_KEY, JSON.stringify(ids)); } catch { /* Storage can be unavailable. */ }
}

async function loadSkills(): Promise<Skill[]> {
  return (await apiData(api.GET('/api/v1/skills', { cache: 'no-store' }), 'Could not load skills.')).skills;
}

export function SkillsPicker({ selected, onChange }: { selected: string[]; onChange: (ids: string[]) => void }) {
  const [skills, setSkills] = useState<Skill[]>([]);
  const [open, setOpen] = useState(false);
  const [managing, setManaging] = useState(false);

  const refresh = () => loadSkills().then((list) => {
    setSkills(list);
    // Drop remembered skills that no longer exist.
    const valid = (current: string[]) => current.filter((id) => list.some((skill) => skill.id === id));
    onChange(valid(selected.length ? selected : readSelected()));
  }).catch(() => setSkills([]));

  useEffect(() => { void refresh(); }, []);

  const toggle = (id: string) => {
    const next = selected.includes(id) ? selected.filter((item) => item !== id) : selected.length < MAX_SELECTED ? [...selected, id] : selected;
    saveSelected(next);
    onChange(next);
  };

  return <>
    <Popover opened={open} onChange={setOpen} position="top-start" width={300} withinPortal shadow="md">
      <Popover.Target>
        <button type="button" className="pill" onClick={() => setOpen((value) => !value)} aria-label="Skills" title="Skills" aria-expanded={open}>
          <Icon name="skills" /><span>{selected.length ? `Skills · ${selected.length}` : 'Skills'}</span><Icon name="chevron" />
        </button>
      </Popover.Target>
      <Popover.Dropdown className="skills-pop">
        <div className="skills-list" role="group" aria-label="Skills for the next message">
          {skills.map((skill) => <label key={skill.id} className="skill-row">
            <input type="checkbox" checked={selected.includes(skill.id)} onChange={() => toggle(skill.id)} disabled={!selected.includes(skill.id) && selected.length >= MAX_SELECTED} />
            <span><strong>{skill.name}</strong>{skill.description && <small>{skill.description}</small>}</span>
          </label>)}
        </div>
        <div className="skills-foot">
          <small>{selected.length}/{MAX_SELECTED} on</small>
          <button type="button" className="ghost" onClick={() => { setOpen(false); setManaging(true); }}>Manage skills…</button>
        </div>
      </Popover.Dropdown>
    </Popover>
    <Modal opened={managing} onClose={() => { setManaging(false); void refresh(); }} centered size={520} title="Skills" transitionProps={{ transition: 'pop', duration: 120 }}>
      <SkillManager skills={skills} onChanged={(list) => setSkills(list)} />
    </Modal>
  </>;
}

type Draft = { id: string | null; name: string; description: string; instructions: string };
const EMPTY: Draft = { id: null, name: '', description: '', instructions: '' };

function SkillManager({ skills, onChanged }: { skills: Skill[]; onChanged: (skills: Skill[]) => void }) {
  const [draft, setDraft] = useState<Draft | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  async function save() {
    if (!draft) return;
    setBusy(true);
    setError('');
    const body = { name: draft.name, description: draft.description, instructions: draft.instructions };
    try {
      if (draft.id) await apiData(api.PUT('/api/v1/skills/{id}', { params: { path: { id: draft.id } }, body }), 'Could not save the skill.');
      else await apiData(api.POST('/api/v1/skills', { body }), 'Could not save the skill.');
      onChanged(await loadSkills());
      setDraft(null);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not save the skill.');
    } finally {
      setBusy(false);
    }
  }

  async function remove(skill: Skill) {
    if (!window.confirm(`Delete “${skill.name}”?`)) return;
    setError('');
    try {
      const result = await api.DELETE('/api/v1/skills/{id}', { params: { path: { id: skill.id } } });
      if (!result.response.ok) throw new Error('Could not delete the skill.');
      onChanged(await loadSkills());
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not delete the skill.');
    }
  }

  if (draft) return <form className="skill-form" onSubmit={(event) => { event.preventDefault(); void save(); }}>
    <TextInput label="Name" value={draft.name} maxLength={60} required data-autofocus onChange={(event) => setDraft({ ...draft, name: event.currentTarget.value })} />
    <TextInput label="Description" value={draft.description} maxLength={200} placeholder="Shown in the skills menu" onChange={(event) => setDraft({ ...draft, description: event.currentTarget.value })} />
    <Textarea label="Instructions" value={draft.instructions} maxLength={4000} minRows={6} autosize required placeholder="How the assistant should behave when this skill is on" onChange={(event) => setDraft({ ...draft, instructions: event.currentTarget.value })} />
    {error && <div className="notice error" role="alert">{error}</div>}
    <div className="dialog-actions">
      <button type="button" className="button" onClick={() => { setDraft(null); setError(''); }}>Cancel</button>
      <button type="submit" className="button primary" disabled={busy || !draft.name.trim() || !draft.instructions.trim()}>Save</button>
    </div>
  </form>;

  return <div className="skill-manager">
    <p className="hint">Skills are instructions you can switch on for a message. Built-in skills can’t be changed.</p>
    <ul className="skill-items">
      {skills.map((skill) => <li key={skill.id}>
        <span><strong>{skill.name}</strong><small>{skill.description || (skill.builtin ? 'Built in' : '')}</small></span>
        {skill.builtin ? <small className="faint">Built in</small> : <>
          <button type="button" className="ghost" onClick={() => setDraft({ id: skill.id, name: skill.name, description: skill.description, instructions: skill.instructions })}>Edit</button>
          <button type="button" className="ghost icon-only" onClick={() => void remove(skill)} aria-label={`Delete ${skill.name}`}><Icon name="trash" /></button>
        </>}
      </li>)}
    </ul>
    {error && <div className="notice error" role="alert">{error}</div>}
    <div className="dialog-actions">
      <button type="button" className="button primary" onClick={() => setDraft(EMPTY)}>New skill</button>
    </div>
  </div>;
}
