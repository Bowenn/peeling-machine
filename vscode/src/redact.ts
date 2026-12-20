// What goes into the output channel. The instance prints token links only
// on a terminal (its stderr here is a pipe), so this is a second line of
// defence: the token itself, `token=` query values and bearer headers are
// masked in anything logged, and so are credentials in URLs. No vscode
// import: unit-tested with vitest.

const mask = '***';

export function redact(text: string, tokens: readonly string[] = []): string {
  let out = text;
  for (const t of tokens) {
    if (t.length >= 8) out = out.split(t).join(mask);
  }
  return out
    .replace(/([?&]token=)[^&\s"'#]+/gi, `$1${mask}`)
    .replace(/(\bBearer\s+)[A-Za-z0-9._~+/=-]+/gi, `$1${mask}`)
    .replace(/(PEELING_MACHINE_API_TOKEN=)\S+/g, `$1${mask}`)
    // Credentials in a URL (--upstream-http http://user:pass@proxy:3128 in extraArgs).
    .replace(/\b([a-z][a-z0-9+.-]*:\/\/)[^\s/@:]*:[^\s/@]*@/gi, `$1${mask}@`);
}

/** LineBuffer splits a process's output into whole lines for the log. */
export class LineBuffer {
  private rest = '';

  push(chunk: string): string[] {
    const s = this.rest + chunk;
    const lines = s.split(/\r?\n/);
    this.rest = lines.pop() ?? '';
    return lines;
  }

  flush(): string[] {
    const r = this.rest;
    this.rest = '';
    return r ? [r] : [];
  }
}
