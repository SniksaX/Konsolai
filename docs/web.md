# Web UI

`konsolai web` serves a local web UI over the same core. The server binds `127.0.0.1` only (the port comes from `--port`, or a free random port), prints one URL with a random access token and opens the browser unless `--no-open` is given. The token exchange sets an HttpOnly SameSite=Strict cookie and redirects to the clean URL. The API contract is [docs/web-api.md](web-api.md).

The page is a dark, three-zone frontend: a sidebar with the sessions grouped by project and a search box; a top bar with the current session title, the model chip (a remote model is marked) and the Chat | Trajectory tabs; and the chat area with the user and assistant messages, the collapsible tool/plan activity group, streamed answer text, question cards, the composer (message, `/` commands, `@` files, model and approval mode, send/stop) and a footer with turn stats. Trajectory shows the input/model/tools lanes on an SVG timeline, an event list and a detail panel.

The Go server does all of the work: the agent loop, the plan gate, the safety rules, memory and MCP are the same code the terminal uses. The browser renders events and returns answers. The static build is embedded in the Go binary, so `go build` and `go install` need no Node.

Security: the token is required for every API, SSE and asset request, compared in constant time; the Host and Origin must be the loopback origin; no CORS headers are sent; the CSP allows only same-origin scripts/styles plus same-origin or data images; markdown is rendered on the server with raw HTML and unsafe links disabled; request bodies are capped and asset paths are confined to the embedded build. Secrets, environment values, the raw config and MCP command lines are never returned by the API.

Limits: one active turn per process (a second start returns 409; viewing sessions stays concurrent). The live turn and SSE endpoints follow the API contract; the current server answers 501 there while the live-turn adapter is being finished. With no database URL, sessions use the in-memory backend and the UI shows that history is not saved; with Postgres, the existing SessionService is used.
