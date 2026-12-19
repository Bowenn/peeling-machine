// Toolbox state (B4): which tool is showing and each tool's input, kept for
// the session in React state only. Tokens and decoded values never go to
// localStorage, the URL or a log.
import { createContext, useCallback, useContext, useMemo, useState } from 'react';
import { detect, type Codec } from './codec';
import type { ToolName } from './found';
import type { TsKind } from './timestamp';

// Where a loaded value came from, for the source chip.
export interface Source {
  exchangeId?: number;
  where?: string; // "request", "response"
  path?: string; // "Authorization", "$.cursor"
  note?: string; // "Bearer removed"
}

export interface CodecState {
  input: string;
  codec: Codec | null; // null: auto-detect
  dir: 'decode' | 'encode';
  view: 'tree' | 'text';
  source?: Source;
}

export interface ToolboxState {
  tool: ToolName;
  codec: CodecState;
  jwt: { input: string; source?: Source };
  time: { input: string; force?: TsKind; source?: Source };
}

const INITIAL: ToolboxState = {
  tool: 'codec',
  codec: { input: '', codec: null, dir: 'decode', view: 'tree' },
  jwt: { input: '' },
  time: { input: '' },
};

export interface Toolbox {
  state: ToolboxState;
  setTool: (t: ToolName) => void;
  setCodec: (patch: Partial<CodecState>) => void;
  setJwt: (patch: Partial<ToolboxState['jwt']>) => void;
  setTime: (patch: Partial<ToolboxState['time']>) => void;
  // Puts a value in a tool and shows it (the drawer opens on Tools).
  load: (tool: ToolName, value: string, source?: Source, codec?: Codec) => void;
}

export function useToolboxState(onShow: () => void): Toolbox {
  const [state, setState] = useState<ToolboxState>(INITIAL);
  const setTool = useCallback((tool: ToolName) => setState((s) => ({ ...s, tool })), []);
  const setCodec = useCallback((p: Partial<CodecState>) => setState((s) => ({ ...s, codec: { ...s.codec, ...p } })), []);
  const setJwt = useCallback((p: Partial<ToolboxState['jwt']>) => setState((s) => ({ ...s, jwt: { ...s.jwt, ...p } })), []);
  const setTime = useCallback((p: Partial<ToolboxState['time']>) => setState((s) => ({ ...s, time: { ...s.time, ...p } })), []);
  const load = useCallback(
    (tool: ToolName, value: string, source?: Source, codec?: Codec) => {
      setState((s) => {
        if (tool === 'jwt') return { ...s, tool, jwt: { input: value, source } };
        if (tool === 'time') return { ...s, tool, time: { input: value, source } };
        // Auto-detect, unless the caller knows better than detect() would.
        const auto = detect(value)[0]?.codec;
        return { ...s, tool, codec: { ...s.codec, input: value, source, dir: 'decode', codec: codec && codec !== auto ? codec : null } };
      });
      onShow();
    },
    [onShow],
  );
  return useMemo(() => ({ state, setTool, setCodec, setJwt, setTime, load }), [state, setTool, setCodec, setJwt, setTime, load]);
}

// Lets in-context actions (header chips, JSON hover cards, the selection
// pill) load a value without prop drilling. Null outside the provider.
export const ToolboxContext = createContext<Toolbox['load'] | null>(null);

export function useToolboxLoad(): Toolbox['load'] | null {
  return useContext(ToolboxContext);
}
