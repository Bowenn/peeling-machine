import { useRef, useState } from 'react';
import { Icon } from '../../views/icons';
import { exportHarUrl, importHar } from '../../api';
import { toServerFilter, type FilterModel } from '../../filterQuery';
import { useT } from '../../i18n';

// Toolbar buttons: export the current filter as a HAR file, import one.
// The export runs on the server with the whole filter (toServerFilter is
// lossless), so the file holds what the list matches, history included
// (but not tcp / udp exchanges, which HAR cannot hold).
export function HarButtons({ model }: { model: FilterModel }) {
  const { t } = useT();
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
      setMsg(r.skipped ? t('har.imported-skipped', { n: r.imported, skipped: r.skipped }) : t('har.imported', { n: r.imported }));
      if (r.errors?.length) console.warn('HAR import skipped entries', r.errors);
      window.setTimeout(() => setMsg(null), 6000);
    } catch (e) {
      window.alert(t('har.import-failed', { error: e instanceof Error ? e.message : String(e) }));
    } finally {
      setBusy(false);
      if (fileRef.current) fileRef.current.value = '';
    }
  }

  return (
    <>
      <a className="btn" href={href} download title={t('har.export-title')}>
        <Icon name="download" size={12} />
        <span className="tb-lbl">{t('har.export')}</span>
      </a>
      <button
        className="btn"
        disabled={busy}
        onClick={() => fileRef.current?.click()}
        title={t('har.import-title')}
      >
        <Icon name="upload" size={12} />
        <span className="tb-lbl">{busy ? t('har.importing') : t('har.import')}</span>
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
