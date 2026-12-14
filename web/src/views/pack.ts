// Sub-row packing for one lane: first-fit by start time, capped at maxRows.

export interface PackItem {
  id: number;
  x: number; // left, px (already clipped to the lane)
  w: number; // width, px
  labelW: number; // estimated width of "METHOD /path" in px
}

export interface Placed<T extends PackItem> {
  item: T;
  row: number;
  /** label fits inside the bar */
  inside: boolean;
  /** free px to the right of the bar before the next bar in the same row (for an outside label) */
  room: number;
}

const ROW_GAP = 3; // min px between two bars in one row
const LABEL_RESERVE_MAX = 118; // an outside label never reserves more than this

/**
 * Label-aware first-fit: when `aware`, a bar whose label won't fit inside also reserves room for an outside label.
 * When all rows are taken, the bar goes into the first row where the bar alone fits (its label is then clipped or hidden),
 * and finally into the last row (overlap; the "+N" chip in the lane tells the user to zoom).
 * Items must be sorted by x.
 */
export function pack<T extends PackItem>(items: readonly T[], maxRows: number, aware: boolean) {
  const awareEnd: number[] = [];
  const barEnd: number[] = [];
  const out: Placed<T>[] = [];
  let overflow = 0;
  for (const it of items) {
    const inside = it.labelW + 12 <= it.w;
    const reserve = inside || !aware ? 0 : Math.min(it.labelW + 8, LABEL_RESERVE_MAX);
    let r = awareEnd.findIndex((end) => it.x >= end + ROW_GAP);
    if (r < 0 && awareEnd.length < maxRows) {
      awareEnd.push(0);
      barEnd.push(0);
      r = awareEnd.length - 1;
    }
    if (r < 0) r = barEnd.findIndex((end) => it.x >= end + ROW_GAP);
    if (r < 0) {
      r = maxRows - 1;
      overflow++;
    }
    awareEnd[r] = Math.max(awareEnd[r], it.x + it.w + reserve);
    barEnd[r] = Math.max(barEnd[r], it.x + it.w);
    out.push({ item: it, row: r, inside, room: Infinity });
  }
  // room for an outside label = distance to the next bar in the same row
  const byRow = new Map<number, Placed<T>[]>();
  for (const p of out) {
    const l = byRow.get(p.row);
    if (l) l.push(p);
    else byRow.set(p.row, [p]);
  }
  for (const list of byRow.values()) {
    list.sort((a, b) => a.item.x - b.item.x);
    for (let j = 0; j < list.length; j++) {
      const p = list[j];
      const next = j + 1 < list.length ? list[j + 1].item.x : Infinity;
      p.room = next - (p.item.x + p.item.w + 5) - 4;
    }
  }
  return { placed: out, rows: awareEnd.length, overflow };
}
