import { useRef, useState } from 'react';
import { Icon } from '../../views/icons';
import { exportHarUrl, importHar } from '../../api';
import { toServerFilter, type FilterModel } from '../../filterQuery';

// Toolbar buttons: export the current filter as a HAR file, import one.
// The export runs on the server with the whole filter (toServerFilter is
// lossless), so the file holds what the list matches, history included
// (but not tcp / udp exchanges, which HAR cannot hold).
export function HarButtons({ model }: { model: FilterModel }) {
  const fileRef = useRef<HTMLInputElement>(null);
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<string | null>(null);
  const href = exportHarUrl({ ...toServerFilter(model).filter });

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
      <a className="btn" href={href} download title="Download the exchanges matching the current filter as a HAR file">
        <Icon name="download" size={12} />
        <span className="tb-lbl">HAR</span>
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
