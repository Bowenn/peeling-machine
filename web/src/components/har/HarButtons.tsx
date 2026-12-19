import { useRef, useState } from 'react';
import { Icon } from '../../views/icons';
import { exportHarUrl, importHar } from '../../api';
import { toServerFilter, type FilterModel } from '../../filterQuery';

// Toolbar buttons: export the current filter as a HAR file, import one.
// The export runs on the server with toServerFilter's part of the filter;
// terms it cannot express yet (bare words, state:, has:body, several
// status / path / type terms) are not applied, and the tooltip says so.
export function HarButtons({ model }: { model: FilterModel }) {
  const fileRef = useRef<HTMLInputElement>(null);
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<string | null>(null);
  const { filter, complete } = toServerFilter(model);
  const href = exportHarUrl({ ...filter });
  const title = complete
    ? 'Download the exchanges matching the current filter as a HAR file'
    : 'Download as HAR. Only part of the current filter can be applied on the server (not bare words, state:, has:body or several status / path / type terms), so the file may hold more than the list shows.';

  async function onFile(f: File | undefined) {
    if (!f) return;
    setBusy(true);
    setMsg(null);
    try {
      const r = await importHar(f);
      let m = `Imported ${r.imported}`;
      if (r.skipped) m += `, skipped ${r.skipped}`;
      setMsg(m);
      if (r.errors?.length) console.warn('HAR import skipped entries', r.errors);
      window.setTimeout(() => setMsg(null), 6000);
    } catch (e) {
      window.alert(`HAR import failed: ${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setBusy(false);
      if (fileRef.current) fileRef.current.value = '';
    }
  }

  return (
    <>
      <a className="btn" href={href} download title={title}>
        <Icon name="download" size={12} />
        <span className="tb-lbl">HAR{complete ? '' : '*'}</span>
      </a>
      <button
        className="btn"
        disabled={busy}
        onClick={() => fileRef.current?.click()}
        title="Import a HAR file (from browser devtools or another export); its entries are added as imported exchanges"
      >
        <Icon name="upload" size={12} />
        <span className="tb-lbl">{busy ? 'Importing…' : 'Import'}</span>
      </button>
      <input
        ref={fileRef}
        type="file"
        accept=".har,application/json"
        hidden
        onChange={(e) => void onFile(e.target.files?.[0])}
      />
      {msg && <span className="har-msg">{msg}</span>}
    </>
  );
}
