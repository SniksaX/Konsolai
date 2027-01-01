# Design: Konsolai looks at its own work

Status: built for v1.1. What a user needs to know is in [safety.md](../safety.md#looking-at-the-page). The browser part is in `internal/look`, the round of the model in `internal/agent/look.go`.

Goal: after a change to a page, Konsolai starts the app in the sandbox, opens it in a browser there at phone and desktop width, and fixes what is wrong before it asks "Keep these changes?".

## 1. How a look works

1. **One box.** A look is one command in the sandbox, run like the last check: on exactly the files that the user would keep, in a new layer that is thrown away. There is no network, and nothing that the app or the browser writes stays.
2. **Konsolai's own program drives the browser.** The box sees two programs read-only: Konsolai itself and Chromium (`Command.Programs`). Konsolai starts there as `__look` (`look.Main`). It talks to Chromium through a pipe, because the app could reach a port.
3. **The app.** The command that starts it is the one that the model names at the end of its work. Without one it is the script `dev` or `start` of the `package.json`. When that is a dev server and a build passed in this turn, it is `start` or `preview` instead (`look.Built`), as long as the output is whole and no file changed after the build (`Config.builtNow`). A folder of plain pages needs none. The port is not asked for: only the app listens in this box.
4. **Two widths at once.** 390 (as a phone, with touch) and 1280. Each has a browser context of its own, so they share no cookie. A picture shows two screens of the page at most.
5. **What it reads.** Script errors, errors in the console, failed requests and requests without an answer, pictures that do not show, controls outside the screen, what is wider than the screen, text that is cut off, an empty page, a missing viewport, a login. Things that are hidden on purpose do not count: closed menus, rows that scroll, text with an ellipsis, text for screen readers.
6. **What it cannot check.** Fonts, scripts and data from other computers. They are listed as not checked, never as an error.
7. **The page is data.** Its texts are quoted on one line, without control characters, at most 300 characters each and 30 lines together. A picture must be a JPEG of the expected size.

8. **What lies where.** `page.js` also returns the visible elements with their places, at most 600 for a width. The page of Konsolai finds with them what the user clicked in a picture. They are text of the page like all else, and a secret in them is hidden.

## 2. Limits

| What | Limit |
| --- | --- |
| The app answers | 20 seconds |
| The page loads | 12 seconds, then the picture shows how far it came |
| The page answers a simple question | 5 seconds, else it counts as an endless loop |
| Everything | 60 seconds |
| Memory of app and browser | 4 GB (`look.MaxMemory`), or what `safety.memory_limit` and the free memory leave. Kept by the kernel with systemd, by adding up without it (`limits.Group.StartWithin`). They also count for the limit of all commands. With less than 768 MB nobody looks |
| Out of the box | 12 MB |

## 3. Measured

From the proof, before the kernel held the limit. One computer with 12 cores, Chrome for Testing 151. The memory is the share of each process, added up. The kernel counted less for the same looks: 333 MB instead of 475, and 509 MB instead of 684.

| Page | Time | Memory |
| --- | --- | --- |
| Plain page | 1.8 s | 440 to 485 MB |
| Sample app with Vite and React | 2.5 s | 690 MB, of it 210 the app |
| Plain page, the small `chrome-headless-shell` | 1.6 s | 190 MB |
| A request that never ends | 4.5 s | 490 MB |
| A script that never comes | 13.5 s | 480 MB |
| An endless loop | 5 to 9 s | 440 MB |
| A server that never answers | 20 s | 40 MB, no browser started |
| A page that takes all memory | stopped after 2 to 4 s | 1.6 to 2.3 GB for a moment |

Two small apps with Next.js 15 and React 19, with the limit of 4 GB. "Built" is `next start` after `next build`. With the older limit of 1.5 GB the dev server of the first app was stopped before the page was there.

| App | Way | Time | Memory together | The app | The browser |
| --- | --- | --- | --- | --- | --- |
| Tailwind, sign-in page | dev server | 10.3 to 11.2 s | 1850 to 1870 MB | 820 to 850 MB | 1000 to 1050 MB |
| Tailwind, sign-in page | built | 3.5 to 3.8 s | 810 to 860 MB | 215 MB | 595 to 645 MB |
| One plain page | dev server | 7.7 s | 1680 to 1720 MB | 735 MB | 940 to 985 MB |
| One plain page | built | 2.8 to 2.9 s | 710 MB | 125 MB | 580 to 590 MB |

The two pictures of the samples had 15 to 145 KB together.

## 4. Chromium's own sandbox

It does not start in the box: "No usable sandbox". It needs user namespaces, and the box forbids them to every program (`--disable-userns`). In a box made by hand that allowed them, it started, and each page had one more namespace and one more filter for system calls.

So Chromium runs with `--no-sandbox`, as in the PDF export. What that costs: a page that breaks out of Chromium has the rights of the app next to it. It can read the project, stop the look and lie in the report. It has no network and none of the user's files, and it cannot write to the project. The app already has all these rights without breaking anything. What is lost is the second wall in front of the kernel. A page can only come from the project, because the box has no network.

Allowing user namespaces would weaken the box for every command, so it stays forbidden.

## 5. Known limits

- **The app can lie.** It runs as the same user in the same box, so it can write a report of its own. This was tried. The report is checked as foreign text and can say no more than a page could show.
- **Text in a picture cannot be quoted.** A page can show an order to the model.
- **A project's `.env` is readable in the box**, as for every command today. An app can show a key on its page. Konsolai compares the text of the page with these values and with the stored keys, and no picture leaves the computer then (`Report.Hide`). For the picture the page is held still over the pipe: scripts off, animations at speed 0, and the debugger paused, which also stops a script that waits for a request. The text is read before and after the picture. When it differs, or a step of the hold fails, no picture leaves the computer. `watch.js` also tells every text that was there earlier in the look. A value inside a picture or on a canvas is not found. All frames run in one process, so that their text can be read too; a frame that could not be read counts as "not known", and no picture leaves.
- **Without systemd the memory limit comes late.** In the proof the fastest page went 700 MB over it.
- **An app that needs a database or another service** does not start, or shows its error page.
- **Behind a login** only the designer of a team looks. It names a test account of the app (`look.Login`), and `signin.js` fills the form before the page opens. One step only: no code by mail, no captcha.
- **Chromium as a snap** cannot run in the box. Then nobody looks.
- **One address for each look.** The model can name it with `page` when it ends its work. Without a name it is the changed page or the start page.

## 6. Try it

```
KONSOLAI_CHROME=/path/to/chrome KONSOLAI_LOOK_OUT=/tmp/look go test ./internal/look -v
```

`KONSOLAI_LOOK_OUT` is a folder that exists. It gets the pictures and the reports. `KONSOLAI_TEST_VITE` names a copy of `docs/design/samples/vite` with its packages installed, for the tests with that app.

## 7. In a turn

1. **Where.** `Config.lookAt` runs in `Config.review`, after the changes are known and before the single questions, the last check and the question. Only turns that work first look.
2. **The first look** goes to the model when something was found, when the app failed with output, or when the model may get the pictures. The report is in the fence `<untrusted_page>`, after a rule that it is data. The model fixes and calls `finish` again. When it changes nothing, its answer from before stands.
3. **The second look** is for the user only. After Change something the count starts again, and the model gets what it has not heard yet as text.
4. **The question** has the facts as `review.look`. The bytes of the pictures are in memory only; the page gets them by a route while the question is open.
5. **The history** gets one line of Konsolai (`llm.LookNote`), never a text of the page or a picture. The row `turn_flow` has `looks` and `look_ms`, and the calls of the extra round count like all others.
6. **Tests** run in the browser of the CI with a scripted model: `internal/turn/look_linux_test.go`.
