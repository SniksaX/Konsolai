// v0.8.3: the status bar under the composer. A pure view of the session's
// stored turn stats and the running turn's live model calls.

import type { TrajectoryEvent, TurnStatsDetail } from "./types.ts";
import { readTrajectoryTokens } from "./trajectory.ts";

export interface StatusLiveLike {
  /** The running turn's trajectory (its live-model-call events). */
  readonly trajectory: readonly TrajectoryEvent[];
  readonly contextWindow: number | null;
  readonly lastPromptTokens: number | null;
}

export interface StatusView {
  readonly turns: number;
  readonly steps: number;
  readonly totalTokens: number;
  /** Completion tokens per second of generation; null when unknown. */
  readonly tokensPerSecond: number | null;
  /** Session cache hit rate (0 to 1) over calls that reported it; null when none did. */
  readonly cacheHitRate: number | null;
  /** The running turn's cache hit rate; null when not running or unreported. */
  readonly turnCacheHitRate: number | null;
  /** Last prompt over the context window (0 to 1); null when either is unknown. */
  readonly contextFill: number | null;
  readonly lastPromptTokens: number | null;
  readonly contextWindow: number | null;
}

interface Sums {
  steps: number;
  tokens: number;
  genMs: number;
  genTokens: number;
  cached: number;
  cachePrompt: number;
  cacheSeen: boolean;
}

function finite(value: unknown): number {
  return typeof value === "number" && Number.isFinite(value) && value > 0 ? value : 0;
}

function liveSums(trajectory: readonly TrajectoryEvent[]): Sums {
  const sums: Sums = { steps: 0, tokens: 0, genMs: 0, genTokens: 0, cached: 0, cachePrompt: 0, cacheSeen: false };
  for (const event of trajectory) {
    if (!event.id.startsWith("live-model-call-")) {
      continue;
    }
    sums.steps += 1;
    const tokens = readTrajectoryTokens(event.tokens);
    const prompt = finite(tokens?.prompt);
    const completion = finite(tokens?.completion);
    sums.tokens += prompt + completion;
    const generation = finite(event.timing?.generation_ms);
    if (generation > 0) {
      sums.genMs += generation;
      sums.genTokens += completion;
    }
    if (typeof tokens?.cached === "number") {
      sums.cacheSeen = true;
      sums.cached += Math.min(finite(tokens.cached), prompt);
      sums.cachePrompt += prompt;
    }
  }
  return sums;
}

function rate(cached: number, prompt: number, seen: boolean): number | null {
  return seen && prompt > 0 ? Math.min(1, cached / prompt) : null;
}

/**
 * statusView sums the stored turns and, while a turn runs, its live calls (a
 * finished turn is counted once, from the stored stats, after the reload).
 */
export function statusView(stored: readonly TurnStatsDetail[], live: StatusLiveLike | null, running: boolean): StatusView {
  const total: Sums = { steps: 0, tokens: 0, genMs: 0, genTokens: 0, cached: 0, cachePrompt: 0, cacheSeen: false };
  for (const turn of stored) {
    total.steps += finite(turn.model_calls);
    total.tokens += finite(turn.prompt_tokens) + finite(turn.completion_tokens);
    total.genMs += finite(turn.generation_ms);
    total.genTokens += finite(turn.generation_tokens);
    if (typeof turn.cached_tokens === "number") {
      total.cacheSeen = true;
      total.cached += finite(turn.cached_tokens);
      total.cachePrompt += finite(turn.cache_prompt_tokens);
    }
  }
  const current = running && live !== null ? liveSums(live.trajectory) : null;
  if (current !== null) {
    total.steps += current.steps;
    total.tokens += current.tokens;
    total.genMs += current.genMs;
    total.genTokens += current.genTokens;
    total.cached += current.cached;
    total.cachePrompt += current.cachePrompt;
    total.cacheSeen = total.cacheSeen || current.cacheSeen;
  }
  const window = live !== null && live.contextWindow !== null && live.contextWindow > 0 ? live.contextWindow : null;
  const lastPrompt = live !== null && live.lastPromptTokens !== null && live.lastPromptTokens > 0 ? live.lastPromptTokens : null;
  return {
    turns: stored.length + (running ? 1 : 0),
    steps: total.steps,
    totalTokens: total.tokens,
    tokensPerSecond: total.genMs > 0 && total.genTokens > 0 ? total.genTokens / (total.genMs / 1000) : null,
    cacheHitRate: rate(total.cached, total.cachePrompt, total.cacheSeen),
    turnCacheHitRate: current !== null ? rate(current.cached, current.cachePrompt, current.cacheSeen) : null,
    contextFill: window !== null && lastPrompt !== null ? Math.min(1, lastPrompt / window) : null,
    lastPromptTokens: lastPrompt,
    contextWindow: window,
  };
}

/** percent formats a 0 to 1 rate as "72%". */
export function percent(value: number): string {
  return `${Math.round(value * 100)}%`;
}
