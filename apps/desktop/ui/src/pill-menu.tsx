import { Menu } from '@mantine/core';
import { Icon } from './icons';

export type PillOption = { value: string; label: string };

// A compact, content-sized picker for the composer bar: label plus a small chevron.
export function PillMenu({ label, ariaLabel, value, options, onChange, disabled, title, width = 200 }: {
  label: string; ariaLabel: string; value: string; options: PillOption[]; onChange: (value: string) => void; disabled?: boolean; title?: string; width?: number;
}) {
  return <Menu position="top-start" width={width} withinPortal shadow="md" disabled={disabled} transitionProps={{ duration: 80 }}>
    <Menu.Target>
      <button type="button" className="pill" aria-label={ariaLabel} title={title} disabled={disabled}>
        <span>{label}</span><Icon name="chevron" />
      </button>
    </Menu.Target>
    <Menu.Dropdown className="pill-dropdown">
      {options.map((option) => <Menu.Item key={option.value} onClick={() => onChange(option.value)} rightSection={option.value === value ? <Icon name="check" /> : null}>{option.label}</Menu.Item>)}
    </Menu.Dropdown>
  </Menu>;
}
