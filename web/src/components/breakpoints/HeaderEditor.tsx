import type { HeaderPair } from '../../types';
import { useT } from '../../i18n';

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
  const { t } = useT();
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
                  aria-label={h.name ? t('breakpoints.headers.send', { name: h.name }) : t('breakpoints.headers.send-unnamed')}
                />
              </td>
              <td>
                <input
                  value={h.name}
                  placeholder={t('breakpoints.headers.name')}
                  onChange={(e) => update(h.key, { name: e.target.value })}
                  spellCheck={false}
                />
              </td>
              <td>
                <input
                  value={h.value}
                  placeholder={t('breakpoints.headers.value')}
                  onChange={(e) => update(h.key, { value: e.target.value })}
                  spellCheck={false}
                />
              </td>
              <td>
                <button
                  className="icon-btn"
                  title={t('breakpoints.headers.remove')}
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
        {t('breakpoints.headers.add')}
      </button>
    </>
  );
}
