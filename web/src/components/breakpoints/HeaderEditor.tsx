import type { HeaderPair } from '../../types';

export interface HeaderRow {
  key: number;
  name: string;
  value: string;
  enabled: boolean;
}

let rowSeq = 0;
export const headerRow = (name: string, value: string): HeaderRow => ({
  key: ++rowSeq,
  name,
  value,
  enabled: true,
});

export function rowsToPairs(rows: HeaderRow[]): HeaderPair[] {
  return rows.filter((h) => h.enabled && h.name.trim() !== '').map((h) => [h.name.trim(), h.value]);
}

interface Props {
  rows: HeaderRow[];
  onChange: (rows: HeaderRow[]) => void;
}

// Editable [name, value] table with per-row on/off and remove.
export function HeaderEditor({ rows, onChange }: Props) {
  const update = (key: number, patch: Partial<HeaderRow>) =>
    onChange(rows.map((h) => (h.key === key ? { ...h, ...patch } : h)));
  return (
    <>
      <table className="replay-headers">
        <tbody>
          {rows.map((h) => (
            <tr key={h.key} className={h.enabled ? '' : 'disabled'}>
              <td>
                <input
                  type="checkbox"
                  checked={h.enabled}
                  onChange={(e) => update(h.key, { enabled: e.target.checked })}
                  aria-label={`Send ${h.name || 'header'}`}
                />
              </td>
              <td>
                <input
                  value={h.name}
                  placeholder="Name"
                  onChange={(e) => update(h.key, { name: e.target.value })}
                  spellCheck={false}
                />
              </td>
              <td>
                <input
                  value={h.value}
                  placeholder="Value"
                  onChange={(e) => update(h.key, { value: e.target.value })}
                  spellCheck={false}
                />
              </td>
              <td>
                <button
                  className="icon-btn"
                  title="Remove header"
                  onClick={() => onChange(rows.filter((x) => x.key !== h.key))}
                >
                  ×
                </button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <button className="btn btn-small" onClick={() => onChange([...rows, headerRow('', '')])}>
        + Add header
      </button>
    </>
  );
}
