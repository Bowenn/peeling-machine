// Pin as a toolbar button (B4): on saved filters, throttle profiles and
// breakpoint rules. Shows on row hover / focus and stays lit once pinned;
// a lit pin unpins. Renders nothing outside the shortcuts provider.
import { Icon } from '../../views/icons';
import type { ShortcutAction } from './shortcuts';
import { useShortcutPins } from './useShortcuts';

export function PinButton({ action, label = 'Add as toolbar button' }: { action: ShortcutAction; label?: string }) {
  const pins = useShortcutPins();
  if (!pins) return null;
  const pinned = pins.config.shortcuts.find((s) => JSON.stringify(s.action) === JSON.stringify(action));
  return (
    <button
      type="button"
      className={pinned ? 'pin-btn on' : 'pin-btn'}
      title={pinned ? `Pinned as “${pinned.label}”: click to unpin` : label}
      aria-label={pinned ? `Unpin ${pinned.label}` : label}
      aria-pressed={!!pinned}
      onClick={(e) => {
        e.stopPropagation();
        if (pinned) pins.remove(pinned.id);
        else pins.pin(action);
      }}
    >
      <Icon name="pin" size={12} />
    </button>
  );
}
