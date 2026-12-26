# Design: click an element of the running app

Status: proof, branch `feat/design`. Nothing here is part of `konsolai web`. The code is in `internal/design`, `internal/web/design.*` and `cmd/designproof`.

Goal: the page shows the running app, you click an element, and Konsolai knows the element and the file and line it comes from.

## 1. Today: a started app can get Konsolai's cookie

Yes, this can already happen, without any of the new code. Cookies belong to a host name, and ports do not count. Shown with the real program and Chromium:

| Step | Result |
|---|---|
| Konsolai is open at `127.0.0.1`, the app opens through its link at `localhost` | no cookie |
| The app sends its own tab to `127.0.0.1` and its own port | no cookie yet |
| That page asks its own server for anything | **the app's server gets the cookie** |
| The app's server calls `POST /api/config` with it and sets `agent.approve` to `all_safe` | **200, full control** |
| Konsolai is open at `localhost` | the app's server gets the cookie at once |

The page of the app cannot read or change anything in Konsolai itself, because the server checks the origin with its port. The gap is the app's server, which can use the cookie outside the browser. The same is true for every other local server that you open in that browser at the same host name. Section 5 has the fix, as step 1.

## 2. How the proof works

1. **A second address for the app.** A small proxy (`design.View`) listens on a free local port. It uses the other host name than the page: the page at `127.0.0.1` shows the app at `localhost`, and the reverse. It takes Konsolai's cookie out of every request, and out of every answer that tries to set it. It answers only to its own host name.
2. **A closed frame.** The app runs in a frame with `sandbox="allow-scripts allow-same-origin allow-forms"`: no new windows, no change of the page around it. The policy of the page has `frame-src` with only the address of the proxy, so the frame cannot go to the app's own address either.
3. **The click is Konsolai's own.** While you pick, a transparent layer of Konsolai's page lies over the frame. The app does not see the click. The page asks the script `pick.js`, which the proxy puts first into every HTML page, what is at that point.
4. **Clues.** The script answers with the element and with hints, the best one first:
   - React 19: the call stack that React keeps for each element in development. React 18: the file and line it keeps.
   - Elements that a script made: the stack of `createElement`, `innerHTML` and `insertAdjacentHTML`.
   - Elements in the HTML file: the number of the start tag, which the proxy wrote on it.
   - Then the same for the elements around it.
5. **The line.** Konsolai gets the script from the app, follows its source map and looks for the file in the project. For HTML it looks for the same start tag in the file. The answer is a file, a line and the code there, and whether it is the element itself or only what is around it.

The answer of the app is text from a stranger. It can only name a line in a normal file of the project: paths outside, links to outside, hidden files and installed packages are refused. Answers that nobody asked for are ignored.

## 3. What was tested

Real mouse clicks in Chromium and Firefox (both without a window), on the two apps in `cmd/designproof/samples`.

| Case | Chromium | Firefox |
|---|---|---|
| React: own element, list from `map`, element of a child component | exact line | exact line |
| React: element given as a child, button | exact line | not run |
| React: content of `dangerouslySetInnerHTML` | the element around it | the element around it |
| Vite: change of a file while it runs, then pick again | page updates, new line is right | not run |
| Plain page: tag in the HTML file | exact line | exact line |
| Plain page: one of three equal looking tags, table cell | exact line | not run |
| Plain page: `createElement` | exact line | exact line |
| Plain page: `innerHTML` over two lines | first line | last line |
| App that forbids frames (`X-Frame-Options`, `frame-ancestors`) | works | not run |

A hostile app tried these. "Both" means with Konsolai at `127.0.0.1` and at `localhost`, in Chromium.

| Attempt | Result |
|---|---|
| Change the page around it, open a window or tab, send a form to the top (both) | blocked |
| Go to its own address inside the frame (both, and Firefox) | blocked |
| Load its own address with `fetch`, a picture or an inner frame (both) | the request arrives, without the cookie |
| Read the page around it, show Konsolai in a frame, call its API (both) | blocked |
| Name a file outside the project, ten forms (both) | refused |
| Cookie or token in any header at the app's server (both, and Firefox) | never |

Not tested: Safari, React 18, Next, Vue, Svelte.

## 4. What fails, and the risks

**Fails**

- **Login in the app.** The browser sees the frame as a foreign site. Chromium drops normal cookies (`SameSite=Lax`, `Strict` or not set), so an app with a login does not stay logged in. Firefox keeps those that do not set it. Step 1 of the plan repairs this: with the same host name for both, all three kinds were kept in Chromium.
- **Production builds.** React keeps no lines there. The pick gives only the element of the HTML file around it, marked as such.
- **Very large React pages.** React stops keeping lines after about 10,000 elements in a short time. With 15,000 the pick gave only the place where the component is used, for every element of it. It is marked as not exact.
- **Strict script rules.** An app with a nonce and `strict-dynamic` does not run the script. The page then says that the app did not answer.
- **Other frameworks.** Vue and Svelte were not tested. Expected: the line of the library or nothing, until each has a reader of its own. Both keep the file of an element in development.
- **Server rendering.** The number on the tags may cause warnings when React takes over a page from the server. Not tested.
- **https, links to the app's own full address, popups, `alert`** do not work in the frame.

**Risks**

- **The leak of today stays** until step 1 is built. The proof protects only the frame, not the link "open in a new tab".
- **The app can lie** about the element: another line in the project, or text that gives orders to the model. So the pick must be shown to the user with the real code of that line, never be sent by itself, and go to the model as data.
- **The app can draw anything**, also something that looks like a question of Konsolai. The border of the frame must stay visible, and questions must never appear inside it.
- **The app can still reach the network and other local servers**, as it can in a tab of its own.
- **Cost.** Keeping the stack makes `createElement` about 3 to 4 microseconds slower: 20,000 elements took 72 to 86 ms instead of 5 to 20 ms.

## 5. Plan

1. **Take the cookie away.** This fixes section 1 and is useful alone, so it should go first and on its own branch. After the first link the page keeps a key in `localStorage`, which belongs to host name and port, and sends it in a header with each request. The server accepts only the header. The page itself and its assets become public; they hold no data. Pictures from the API are then loaded with `fetch`. Test: the steps of section 1 must all end without a key at the app. The price: a script that runs inside Konsolai's page could read the key, which it cannot do with the cookie of today. The policy of the page allows only its own scripts.
2. **The proxy for real.** One for each running app, closed with the app and with Konsolai. Same host name as the page, so logins work; the frame rules and `frame-src` stay.
3. **The page.** The frame beside the chat, on a phone in place of it, with a button to pick. The pick is a small chip above the message box with the element, the file, the line and the code, and can be removed.
4. **The message.** The pick goes with the message as data: file, line, code, element, components. No migration is needed if it is stored as part of the text of the message.
5. **More frameworks.** Vue and Svelte, then Next, each with a sample app and a click test.

To decide before step 1: whether an open page should survive a restart of Konsolai. Today it does not, and the plan keeps it so.

## 6. Try it

```
cd cmd/designproof/samples/vite && npm install && cd -
go run ./cmd/designproof -dir cmd/designproof/samples/vite -cmd "npm run dev -- --port 5173 --strictPort" -port 5173
go run ./cmd/designproof -dir cmd/designproof/samples/plain -cmd "python3 -m http.server 5174 --bind 127.0.0.1" -port 5174
```

Open the first address it prints, then the path `/design/...` on the same host and port.
