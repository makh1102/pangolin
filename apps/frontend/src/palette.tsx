import React, { useEffect, useRef, useState } from 'react';
import { Modal } from '@mantine/core';

export type Command = { id: string; group: string; label: string; icon: React.ReactNode; hint?: string; run: () => void };

export function CommandPalette({ opened, onClose, commands }: { opened: boolean; onClose: () => void; commands: Command[] }) {
  const [query, setQuery] = useState('');
  const [active, setActive] = useState(0);
  const list = useRef<HTMLDivElement>(null);
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  const matches = commands.filter((command) => words.every((word) => command.label.toLowerCase().includes(word)));
  const index = Math.min(active, Math.max(0, matches.length - 1));

  useEffect(() => {
    if (!opened) return;
    setQuery('');
    setActive(0);
  }, [opened]);

  useEffect(() => {
    list.current?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' });
  }, [index, query]);

  const run = (command?: Command) => {
    if (!command) return;
    onClose();
    command.run();
  };

  return (
    <Modal opened={opened} onClose={onClose} withCloseButton={false} padding={0} size={560} yOffset="14vh" transitionProps={{ transition: 'pop', duration: 120 }} classNames={{ content: 'palette' }} aria-label="Command menu">
      <input
        className="palette-input"
        data-autofocus
        value={query}
        placeholder="Type a command or search transcriptions…"
        role="combobox"
        aria-expanded="true"
        aria-controls="palette-list"
        aria-activedescendant={matches[index] ? `command-${matches[index].id}` : undefined}
        onChange={(event) => { setQuery(event.target.value); setActive(0); }}
        onKeyDown={(event) => {
          if (event.key === 'ArrowDown') { event.preventDefault(); setActive(matches.length ? (index + 1) % matches.length : 0); }
          if (event.key === 'ArrowUp') { event.preventDefault(); setActive(matches.length ? (index - 1 + matches.length) % matches.length : 0); }
          if (event.key === 'Enter') { event.preventDefault(); run(matches[index]); }
        }}
      />
      <div className="palette-list" id="palette-list" role="listbox" ref={list}>
        {matches.length ? matches.map((command, position) => (
          <React.Fragment key={command.id}>
            {matches[position - 1]?.group !== command.group && <div className="palette-group">{command.group}</div>}
            <button type="button" id={`command-${command.id}`} role="option" tabIndex={-1} aria-selected={position === index} onMouseMove={() => setActive(position)} onClick={() => run(command)}>
              {command.icon}<span>{command.label}</span>{command.hint && <kbd>{command.hint}</kbd>}
            </button>
          </React.Fragment>
        )) : <div className="palette-empty">No results.</div>}
      </div>
    </Modal>
  );
}
