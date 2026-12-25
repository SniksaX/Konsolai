// How full the context of the model is. The page knows it from a turn that ran
// in it; for an older session it says nothing.

export interface ContextUse {
  readonly used: number;
  readonly window: number;
}

export function contextOf(live: { readonly contextWindow?: number | null; readonly lastPromptTokens?: number | null } | undefined): ContextUse | null {
  const window = live?.contextWindow ?? 0;
  const used = live?.lastPromptTokens ?? 0;
  return window > 0 && used > 0 ? { used, window } : null;
}
