import * as React from "react";
import { cx, formatTokens } from "../format";
import { percent } from "../status";
import type { StatusView } from "../status";

/** fillBucket rounds the context fill to a 10% step: a CSS class, never an inline style. */
export function fillBucket(fill: number): number {
  return Math.max(0, Math.min(10, Math.round(fill * 10))) * 10;
}

/**
 * StatusBar is the session's one-line status under the composer: turns,
 * steps, tokens per second, total tokens, the cache hit rate (the running
 * turn's too) and how full the context is. A value nobody reported is left
 * out rather than shown as zero.
 */
export function StatusBar({ view, effort }: { readonly view: StatusView; readonly effort?: string }): React.ReactElement {
  const fill = view.contextFill;
  return (
    <div className="status-bar" role="status" aria-label="Session status">
      <span className="status-bar__item">
        {view.turns} turn{view.turns === 1 ? "" : "s"}
      </span>
      {effort !== undefined && effort.length > 0 ? (
        <span className="status-bar__item status-bar__effort" title="Effort preset of the next turn (v0.9.0)">
          effort {effort}
        </span>
      ) : null}
      <span className="status-bar__item">
        {view.steps} step{view.steps === 1 ? "" : "s"}
      </span>
      {view.tokensPerSecond !== null ? (
        <span className="status-bar__item" title="Completion tokens per second of generation">
          {view.tokensPerSecond.toFixed(1)} tok/s
        </span>
      ) : null}
      <span className="status-bar__item" title={`${view.totalTokens.toLocaleString("en-US")} prompt and completion tokens`}>
        {formatTokens(view.totalTokens)} tokens
      </span>
      {view.cacheHitRate !== null ? (
        <span className="status-bar__item" title="Prompt tokens served from the provider's cache">
          cache {percent(view.cacheHitRate)}
          {view.turnCacheHitRate !== null ? <span className="status-bar__sub"> (this turn {percent(view.turnCacheHitRate)})</span> : null}
        </span>
      ) : null}
      {fill !== null ? (
        <span
          className={cx("status-bar__item", "status-bar__context", fill >= 0.9 ? "status-bar__context--full" : fill >= 0.7 ? "status-bar__context--high" : null)}
          title={`${(view.lastPromptTokens ?? 0).toLocaleString("en-US")} of ${(view.contextWindow ?? 0).toLocaleString("en-US")} context tokens`}
        >
          <span className="status-bar__meter" aria-hidden="true">
            <span className={cx("status-bar__meter-fill", `status-bar__meter-fill--${fillBucket(fill)}`)} />
          </span>
          context {percent(fill)}
        </span>
      ) : null}
    </div>
  );
}
