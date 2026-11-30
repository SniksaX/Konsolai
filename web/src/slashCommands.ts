// Composer slash palette. The optional GET /api/commands endpoint exposes the
// Data-class commands; this list keeps the palette useful when that endpoint is
// absent (the current adapter) and mirrors the documented slash commands.

export interface SlashCommand {
  readonly command: string;
  readonly description: string;
}

export const SLASH_COMMANDS: readonly SlashCommand[] = [
  { command: "/help", description: "Show the command list and help" },
  { command: "/new", description: "Start a new session" },
  { command: "/status", description: "Show the model, memory and MCP status" },
  { command: "/stats", description: "Show turn statistics" },
  { command: "/config", description: "Show the resolved configuration" },
  { command: "/facts", description: "List the remembered facts" },
  { command: "/history", description: "List recent sessions" },
  { command: "/show", description: "Show one session" },
  { command: "/diff", description: "Show the file changes of a session" },
  { command: "/output", description: "Show recent shell output" },
  { command: "/recall", description: "Search remembered history" },
  { command: "/remember", description: "Remember a fact" },
  { command: "/forget", description: "Forget a fact" },
  { command: "/prune", description: "Prune old sessions" },
  { command: "/save", description: "Save the last answer" },
  { command: "/pdf", description: "Render the last answer as PDF" },
  { command: "/doctor", description: "Run the environment checks" },
  { command: "/models", description: "List the configured models" },
  { command: "/set", description: "Change one setting" },
  { command: "/theme", description: "Pick a palette" },
  { command: "/mcp", description: "Manage MCP servers and tools" },
  { command: "/resume", description: "Resume a session" },
  { command: "/run", description: "Run a shell command" },
  { command: "/undo", description: "Undo the last answer's file changes" },
  { command: "/copy", description: "Copy the last answer" },
  { command: "/explain", description: "Explain the last failed shell command" },
  { command: "/index", description: "Index the project for recall" },
];

export function filterSlashCommands(text: string): readonly SlashCommand[] {
  const value = text.trimStart();
  if (!value.startsWith("/") || value.includes(" ") || value.includes("\n")) {
    return [];
  }
  const prefix = value.toLowerCase();
  return SLASH_COMMANDS.filter((item) => item.command.startsWith(prefix));
}
