import React from 'react';

const PATHS = {
  plus: 'M8 3.5v9M3.5 8h9',
  search: 'M7 11.5a4.5 4.5 0 1 0 0-9 4.5 4.5 0 0 0 0 9ZM10.5 10.5 13.5 13.5',
  settings: 'M2.5 5h6m3 0h2M2.5 11h2m3 0h6M10 6.5a1.5 1.5 0 1 0 0-3 1.5 1.5 0 0 0 0 3ZM6 12.5a1.5 1.5 0 1 0 0-3 1.5 1.5 0 0 0 0 3Z',
  copy: 'M5.5 5.5h8v8h-8zM10.5 5.5v-3h-8v8h3',
  chevron: 'm4.5 6.5 3.5 3.5 3.5-3.5',
  check: 'm3 8.5 3.2 3L13 4.5',
  skills: 'M8 2.5 9.4 6.6 13.5 8 9.4 9.4 8 13.5 6.6 9.4 2.5 8 6.6 6.6Z',
  download: 'M8 2.5v8m0 0L4.8 7.3M8 10.5l3.2-3.2M3 13.5h10',
  trash: 'M2.5 4.5h11M6 4V2.5h4V4M4 4.5l.6 9h6.8l.6-9',
  upload: 'M8 10.5v-8m0 0L4.8 5.7M8 2.5l3.2 3.2M3 10.5v3h10v-3',
  file: 'M4 2.5h5l3 3v8H4zM9 2.5v3h3',
  close: 'm4 4 8 8M12 4l-8 8',
  arrowUp: 'M8 13V3m0 0L3.8 7.2M8 3l4.2 4.2',
  chat: 'M2.5 3.5h11v7h-6l-3 2.5v-2.5h-2z',
  stop: 'M4.5 4.5h7v7h-7z',
};

export type IconName = keyof typeof PATHS;

export function Icon({ name }: { name: IconName }) {
  return <svg className="icon" viewBox="0 0 16 16" aria-hidden="true"><path d={PATHS[name]} /></svg>;
}

const STATUS_LABELS: Record<string, string> = { processing: 'In progress', queued: 'Waiting', complete: 'Complete', error: 'Failed', interrupted: 'Interrupted' };

export function statusLabel(status = '') {
  return STATUS_LABELS[status] || status;
}

export function StatusIcon({ status = '', progress = 0 }: { status?: string; progress?: number }) {
  const circumference = 2 * Math.PI * 3;
  const fraction = Math.max(0.08, Math.min(1, progress / 100));
  return (
    <svg className={`status-icon ${status}`} viewBox="0 0 16 16" role="img" aria-label={statusLabel(status)}>
      {status === 'complete' ? <><circle className="fill" cx="8" cy="8" r="7" /><path className="knockout" d="m5 8.3 2 1.9 4-4.2" /></>
        : status === 'error' ? <><circle className="fill" cx="8" cy="8" r="7" /><path className="knockout" d="m5.8 5.8 4.4 4.4m0-4.4-4.4 4.4" /></>
          : status === 'processing' ? <><circle className="ring" cx="8" cy="8" r="6.2" /><circle className="pie" cx="8" cy="8" r="3" strokeDasharray={`${fraction * circumference} ${circumference}`} transform="rotate(-90 8 8)" /></>
            : <circle className="ring dashed" cx="8" cy="8" r="6.2" />}
    </svg>
  );
}
