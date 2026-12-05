# Konsolai v0.7.2

This release cleans up the Trajectory view: it shows values that exist and nothing else.

- A row shows a field only when it can have one. Tool rows have no first-token, generation, throughput or token rows, user messages have no tokens or schema, and an exit code appears only on rows that recorded one. Reasoning shows only when the provider reported it, and first-token and generation time only for streamed calls.
- "not recorded" is no longer a placeholder for things that cannot exist. It now means a value that should be there is missing.
- Older sessions show one neutral label, "Not available for older sessions", instead of a "not recorded" on every field. An old shell row shows no exit code.
- A refused action shows its decision as "denied: <reason>", the same reason the chat row shows, and no start, duration or exit code, since it never ran.
- User, context and finish-summary rows take their start time from the stored message time.
- Live and stored rows now read the same: every live row has its turn and step, tools keep their exit code, turn and tool starts use the server time, throughput is computed the same way, and tool titles name the tool and its target.

Checked end to end against a running server: a throwaway turn with a read, two writes, a passing, a failing and a timed out command, and one refused command showed no "not recorded" text in the stored data or in any of the 75 detail panels.

Known limits:

- Live tool rows have no tool_calls (the arguments) until v0.8. The frame that starts a tool does not carry them, and v0.7.2 adds no new frames.
- Some live rows still use the browser clock for their start: refused tools, the plan, questions, the streaming answer and the turn end.

Upgrade with the same install path you used for v0.7.1; the embedded web build is in the binary.
