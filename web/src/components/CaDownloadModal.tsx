import { useEffect, useState } from 'react';
import { caDownloadUrl } from '../api';
import { rich, useT, type Key } from '../i18n';

interface Props {
  open: boolean;
  onClose: () => void;
}

interface UninstallLink {
  platform: Key;
  href: string;
}

const UNINSTALL_LINKS: UninstallLink[] = [
  {
    platform: 'ca.uninstall.macos',
    href: 'https://support.apple.com/guide/keychain-access/remove-a-certificate-kyca3004/mac',
  },
  {
    platform: 'ca.uninstall.windows',
    href: 'https://learn.microsoft.com/en-us/windows-hardware/drivers/install/trusted-root-certification-authorities-certificate-store',
  },
  {
    platform: 'ca.uninstall.linux',
    href: 'https://ubuntu.com/server/docs/security-trust-store',
  },
  {
    platform: 'ca.uninstall.ios',
    href: 'https://support.apple.com/guide/iphone/install-or-remove-configuration-profiles-iph6c493b19/ios',
  },
  {
    platform: 'ca.uninstall.android',
    href: 'https://support.google.com/pixelphone/answer/2844832',
  },
];

export function CaDownloadModal({ open, onClose }: Props) {
  const { t } = useT();
  const [ackDecrypt, setAckDecrypt] = useState(false);
  const [ackOwn, setAckOwn] = useState(false);

  // Reset checkboxes every time the modal opens — acknowledgements do not
  // persist across sessions; every download is a fresh consent event.
  useEffect(() => {
    if (open) {
      setAckDecrypt(false);
      setAckOwn(false);
    }
  }, [open]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, onClose]);

  if (!open) return null;

  const ready = ackDecrypt && ackOwn;

  function doDownload() {
    if (!ready) return;
    const a = document.createElement('a');
    a.href = caDownloadUrl();
    a.download = 'peeling-machine-ca.crt';
    document.body.appendChild(a);
    a.click();
    a.remove();
    onClose();
  }

  return (
    <div className="modal-backdrop" onClick={onClose} role="presentation">
      <div
        className="modal"
        role="dialog"
        aria-modal="true"
        aria-labelledby="ca-modal-title"
        onClick={(e) => e.stopPropagation()}
      >
        <h2 id="ca-modal-title" className="modal-title">
          <span className="modal-warn-icon" aria-hidden>!</span>
          {t('ca.title')}
        </h2>

        <p className="modal-lead">
          {rich(t('ca.lead'), { decrypt: <strong>{t('ca.lead-decrypt')}</strong> })}
        </p>

        <label className="modal-check">
          <input
            type="checkbox"
            checked={ackDecrypt}
            onChange={(e) => setAckDecrypt(e.target.checked)}
          />
          <span>
            {t('ca.ack-decrypt')}
          </span>
        </label>

        <label className="modal-check">
          <input
            type="checkbox"
            checked={ackOwn}
            onChange={(e) => setAckOwn(e.target.checked)}
          />
          <span>
            {rich(t('ca.ack-own'), { not: <strong>{t('ca.ack-own-not')}</strong> })}
          </span>
        </label>

        <div className="modal-uninstall">
          <h3>{t('ca.uninstall')}</h3>
          <ul>
            {UNINSTALL_LINKS.map((l) => (
              <li key={l.platform}>
                <a href={l.href} target="_blank" rel="noreferrer noopener">
                  {t(l.platform)}
                </a>
              </li>
            ))}
          </ul>
        </div>

        <div className="modal-actions">
          <button className="btn" onClick={onClose}>
            {t('ca.cancel')}
          </button>
          <button
            className="btn btn-primary"
            disabled={!ready}
            onClick={doDownload}
          >
            {t('ca.download')}
          </button>
        </div>
      </div>
    </div>
  );
}
