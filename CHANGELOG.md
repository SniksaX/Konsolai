## v1.3.0

### Added
- A worker of a team sees the pages that it makes. "Changes files" is now "Builds and designs": the worker also chooses the style, opens its pages in a browser in the sandbox while it works, repairs what it sees and looks again. A model that cannot read pictures gets what is wrong as text. With more than one such worker, one of them makes all the pages.
- You see the page of a worker while it works, on a phone and on a desktop. Click a part of the picture and write what should change: the worker gets both before its next step. The pictures are in memory only. The newest one stays when the run is over.
- `see_page` clicks, hovers, types and presses keys before it looks, measures with JavaScript and takes one width of the screen. A worker that only reads has it too, without a command of its own. The lead orders no other browser.
- A task that names a file which another worker has yet to make: the lead is asked once whether it needs that task.
- A worker can look behind a sign-in with the test account that the app makes itself.
- The lead gets the last pictures of the page with the work of the worker.
- The page stands beside the chat while its worker works, like the chat and the work in one view: the newest picture, its last steps and what it thinks. Before the first picture nothing moves, and a close counts for the conversation.
- A click on the lead in the card of the chat shows its steps and what it thinks. A click on a worker opens its conversation.
- The lead of a team shows a small plan with one to three questions when the request leaves much open.
- A worker that makes pages reads a good example first, and somebody else judges the page before it finishes, at most twice. `see_page` can save a real picture of an app for a page.
- After Stop the lead says where each worker is and proposes what comes next. Nobody goes on before the answer.
- A pause has a button for the limit that caused it, and a command that runs for more than a minute stands in the card.
- When all tasks are over, the lead compares the result with all that the user asked for.
- Each conversation keeps its own unsent message and pictures, also when you close the tab. When you come back you find the place where you read, the open file or page beside it, and Back in the browser goes to the page before.
- A right click opens the menu of a conversation, an answer, a file, a worker or a part of a page. Three dots open the same menu. Text fields and selected text keep the menu of the browser.
- The lead and the workers stand in a row at the top of a team: one click goes to any of them and back. A line over the message box says who works on what.
- Tools over the page of a worker: desktop or phone, point or move, and the zoom.
- The right side has tabs, as a browser or VS Code: the running app, the page of a designer and every file that you open, each in its own form (Markdown, pictures and drawings, CSV as a table, code with colours). The button in the bar hides the side and shows it again, and only the cross of a tab closes one. Each conversation keeps its tabs. The + lists what was made in the conversation and what you opened.
- A command that runs outside the sandbox, or that can change a database, says in one plain sentence what it changes, and its yes is held for one second.
- Undo after a picture is removed, "Settings saved", "2 new messages", and a word when the connection is gone.
- A right click on a project in the list of the Teams side offers "Edit project".
- The general lead stays with you: send a choice from its conversation, see there how the team stands, answer its question there, and read what came out when it is over.
- Ask the general lead where the work is: it sees who does what now, the last step, what is done, what waits, why a team paused and what it costs. It follows all teams that report to it, also those that you started elsewhere.
- One file, one team: a file that a team writes is refused to the other teams of the project until you kept or refused the work.
- In the sidebar the teams stand inside the general lead and fold. A right click or the three dots on a team give New conversation, Edit and Delete.
- "General lead" at the top of every team page leads back to its conversation.
- A general lead can be there before the first team of a project.
- A lost connection is waited for, up to a minute, and the work goes on by itself. After a change of the network no call hangs on the old connection any more.
- Work of the general lead: all its teams, who does what, and one click to each of them.
- Each page has its own address, without a reload between them.
- Nothing that you type gets lost: answers, messages to a worker, cards and settings wait in the browser. A setting that is not saved has a mark. Keys and passwords are never kept.
- Notifications, off until you switch them on in Settings: your system tells you when a conversation needs you or its work is over while you look at another window. In the page a short message with "Open" says the same about the other conversations.
- Undo after a conversation is moved to another project.
- A page that is ready is shown to you while the other workers go on: keep it, change something, or decide later.
- A line over the message box says when the daily limit of a model is nearly used up, with a link to that setting.
- The page says that Teams is in beta.
- New dependency of the page: `lucide-react` (ISC), for the icons.
- New: `page` in the board of a member, `pick` in the message to a worker, and the routes `/api/sessions/{id}/team/pages/{hash}`. Details in docs/web-api.md. There is no migration.

### Changed
- Mention sends nothing any more: the marked part waits over the message box with your comment and goes with your next message, up to five at once.
- A click on Work in the conversation with a worker leads back to the whole team. What can be wrong on a page stands behind a button, so the page has the room.
- A change in the card of a team counts only after Save. Changes that are not saved are kept in this browser. The same counts for the name of a project and for the settings: Configuration, the role of a model, the theme, the sound and the MCP servers. A theme is shown at once and stays when you save it.
- Work shows the newest message whole and each older one as one line. Workers without a job share one line.
- The conversation with a worker shows what it said, and below that one line for the steps that are over. The newest steps stay open while it works. The page that it makes stands beside it, large, in place of small pictures at the end.
- A lead that waits for its workers sleeps on the page, and the line says for whom it waits. Its mark turned before, as if it worked.
- A new page is shown first. Until you say that it is good, the team writes no tests of its looks and gives out no task to polish or audit it. What computes, saves or sends something is tested as always.
- The page beside the chat follows who works on one.
- The question about files that are not text says what they are, such as fonts or pictures, and what they are for.
- Windows open over a blurred page, and buttons answer a press.
- An empty list says what to do next, and a wrong price says it under its own field.
- The lead knows that its workers check their pages in a browser, so it gives out no tool for that.
- A new folder `scratch` in the project, where models put their own tries, is not kept unless you select it, and the workers of a team do not share it.
- A project is made with a click on "Create the project". Before, the first letters of a name made it, and an empty name deleted it.

### Fixed
- After a change of the network each call waited two minutes on the old connection, until the team paused.
- A folded team still showed its conversations that work. It hides all now, and its title says what goes on inside.
- "Needs a decision" stood at a general lead that only offered choices. It says "Offers next steps" now, without a warning.
- A paused team said that nothing was kept. It says that the team still has its work.
- A team conversation opened slowly after some pauses, up to a minute. It opens at once now.
- The picture of a page was gone after a pause. The newest one stays.
- A conversation that the general lead began had the first words of a long order as its name. It has the short name of the work now.
- A worker could take the same look at a page again and again until its steps were used up. The third look in the same way is not taken while nothing changed, and a worker that goes on asking ends its try early.
- A question about a sentence that you selected could not be sent while the team worked.
- Esc closed the open file and stopped the running turn with the same press. It does one thing now.
- A question of the lead of a team never reached the user: it was skipped without a word.
- "continue" could change the language of the answers. They stay in the first language of the user, until the user asks for another one in the chat.
- An order of the lead with the same key twice was read in two ways, so the lead stopped good work. It is refused now.
- A task that the lead gave again with better facts was refused. The worker gets the new words now.
- The lead gave a task that makes a file to a worker that cannot write. It is told to choose another one.
- The button of a question came only after about 30 seconds in the open conversation of the general lead. It comes at once.
- A team that waits for a free place says so. Before, the general lead guessed another reason.
- The view of a page for the phone showed the desktop after a look at one width.
- A lead without network lost the packages that it had installed after a pause. It has them again for its checks.
- A model that only thinks in the middle of its work is stopped earlier and told to take one small step.
- The tries of a worker in `scratch` were gone after Stop, and it made them again.
- The card showed an old look at the page after Stop.
- A worker could not open a page that it made in `scratch`, and an address without a page looked like a white page. Now it is said.
- The steps of a worker stood among those of the lead while the team worked.
- A command that was refused for a path says how to go on. Models tried the same command again and again.
- A lead that named the worker once for all tasks got an error.
- Two workers that wanted the same site at the same time asked twice.
- The tokens of a worker were stored as 0.

## v1.2.1

### Added
- The general lead can start teams. The switch "May start teams" on its card is off by default. You write a goal and get one plan with one question: which team gets which message, what waits for what, and the most it can cost. Each team then works as after your own message and asks you about its files itself. "Money for all teams" is the limit for the whole plan, and "Stop all" stops everything.
- New question kind `start_teams`, the card fields `starts` and `limits.all_teams`, and `plan` in the board of a general lead. Details in docs/web-api.md. There is no migration.
- The general lead can offer a team that is missing. "Make this team" opens New team with its words to check.
- The lead can take out a worker that the job does not need, with the reason on the board. Your team card keeps the worker.

### Changed
- Settings open in a window over the page. A click beside it closes it, but not while something is typed.
- Models and their keys are on one page, and a new model takes its key at once. Prices, address and limits of a model open on demand.

### Fixed
- What a worker did stays in the conversation when the lead took it out of the team. Before, it was gone at the end of the run.

## v1.2.0

### Added
- Teams: a lead and up to eight workers share one job, each worker in a sealed copy of its own, with one question at the end. They are new, and a team costs more than one agent. A team belongs to a project or to "No project" and has a card with the models, what each worker may do, its MCP servers and the limits ($5 for one run, 4 workers and 3 tries when you do not change them). You say yes to each provider, and a run that reaches a money limit pauses and can go on. They need Linux with the sandbox. Details in docs/teams.md and docs/design/teams.md.
- `/team` in the terminal lists and starts the teams of the project of this folder, and YAML cards in your config folder. `agent.team` is on by default. `/set team off` hides the tab; `/team` then only lists the teams and drops open runs. `agent.team_runs` (2, 1 to 4) is how many teams work at the same time.
- Web page: Teams, a third tab next to Chat and Code. It has the teams of one project at a time, what waits for you in all projects, a card for each team that saves by itself, a new team from your own words, the live card of a run, and a board that shows who waits for whom. A double click on a worker there opens what it did, and you can write to it. A run that is paused goes on with the card of now, so another model can be chosen when one does not answer. When two teams changed the same file, "Put both together" joins them. After the files are kept, a team starts the app like a session in Code. Its conversations are not in the lists of Chat and Code; Search finds them. Details in docs/teams.md.
- One general lead for each project reads the reports of the teams, compares them and offers choices. It never starts anything.
- An MCP server has the key `strangers`, true when it is not set: can people you don't know write what it shows? With `false` a worker that sees the project can have the server, with `true` only one that does not see it.
- New API routes under `/api/teams`, `/api/sessions/{id}/team` and `/api/mcp`, and the event `team_run` on the stream. Details in docs/web-api.md.
- Migration 0027 adds the tables `teams` and `team_runs` and the column `sessions.team_id`. It changes no row. v1.1.1 still opens the database and shows the conversations of teams as normal sessions.
- A chat in a project can look at the files in its folder. It lists, searches and reads, with the rules for secret files of every session. It reads nothing outside of the folder and changes nothing.
- Web page: "What every session should know" is a list of notes now. Write a note, press Enter, and it is saved; its first line is the title. A click opens a note, the cross removes it. Text that is not saved is a draft that no session gets. The text of today becomes one note. Details in docs/projects.md.
- Web page: mark a part of an answer and press Mention to ask about it. The quote and the question go out as one message.
- `/project note <text>` adds a note. New API routes add, change and remove one note, and a project has `notes`.
- Migration 0026 adds one column, `shared_projects.notes`. It changes no row.
- Web page: a question of a team can be answered on its Work page and on the page of a worker, not only in the conversation.
- Web page: the Teams side has New project, and the page of a project opened there has New team.
- Web page: Work of a team shows the work of the last message, or with "All" that of every message in the conversation.
- A team without a worker that changes files can get one: when the job needs files, the lead asks "Add a builder?". After a yes the builder stays in the team card. Before, the lead did all the work alone without a word.
- Web page: you see what each member of a team does between two steps: what it thinks, as it comes, or how much it wrote so far. Before, a team showed nothing until a step was over.
- `scripts/session-trace.py` prints what happened in one session. It only reads the database.
- `konsolai web --trace-full` keeps every model call whole on this machine, also failed and cut ones, for finding a bug. It is off by default, secrets are masked, and the files go with their session. `scripts/session-trace.py --calls` shows them.
- The lead and the workers that change files are told that a page for people must look finished: a design, readable dates and money, a layout that fits a phone. A page that you want plain stays plain.
- The card of a team keeps your own words, and the lead gets them with every message. What stands in the files of the project does not replace them.
- A model that is added without a price gets the known one of its provider. Today that is only `deepseek-flash`.
- When you delete a model, you can delete its stored key too, on the page and with `/set model remove`. Settings, API keys lists the keys that no model uses, by name. `/set key` lists them in the terminal, and `/set key remove <name>` deletes one.

### Changed
- The question before a web search shows the words of the first search. A question of a worker has the name from its card.
- The card that a model makes gives nobody a model that is offline, takes the most capable one for the lead, and sets the effort by how hard each part is.
- Web page: a project with nothing in it goes when you make its name empty. With a session, note, file, host, folder or team it gets its name back.
- Web page, Code and Teams: the header shows the path of the folder from your home folder. A click shows the whole path and "Copy path". After the files are kept, the line says where, such as "Kept in ~/shop". The project page, the folder menu and the team card write paths the same way. `GET /api/bootstrap` has `home`.
- A worker of a team works file by file. When it thinks until its limit, it is told to take one small step, and does not plan everything again.
- Konsolai also looks at a page that only the code of the server writes, when the model names it. When nobody knows how to start the app, the model is asked once for the command.
- "Run the app" also works for a folder with only an HTML page: Konsolai shows the folder on this machine, after the usual question.
- When a file changed in your project while Konsolai worked on it, the question has the button "Put both together". Before, you had to find the words for it.
- `konsolai web` waits up to 10 seconds for a database that is still starting.
- "Go on" is also offered when the model used all its output for thinking.
- `/doctor` says what helps when there is no config yet, and a missing browser is a hint, not an error.
- Web page: the chosen effort stays when you reload the tab, and Esc does not stop a turn while the message box has words.
- Web page: of a model name that is a path, only the last part is shown, and a long one is cut before the effort. The whole name is there on hover and for a screen reader.
- `/project rules` shows the notes one after the other. `/project rules <text>` still replaces everything, but with two notes or more it needs `--yes`.
- `/project` says in one line when something in a note was stored as `[REDACTED]`.

### Fixed
- When a file is too long for one answer, the model hears that and writes it in parts. Before, it was told that its JSON is wrong, and sent the same file again.
- After one try without thinking, a DeepSeek model thinks again in the next step. Before, DeepSeek refused every later call with thinking in that run, so each step cost a refused call and the work went on without thinking.
- A model that stands in the chosen profile is changed and deleted there. Before, only the defaults changed, so it came back after each delete.
- Deleting a model together with its key works also when another profile or config file needs the key: the model goes, the key stays, and a line says so. Before, nothing was deleted.
- One yes to web search counts for the whole conversation of a team. Before, every search of every worker asked again.
- The notes of a web worker reach the others up to 48,000 bytes. Before, they were cut at 12,000, in the middle.
- Web page: models that you add, change or delete show at once in the message box and on the cards, also when you did it in another window.
- Web page: your words for a new team stay until the team is saved, and what you typed in the message box survives a reload.
- The look at a changed page starts the app when the page lies in a folder such as `public` next to a `package.json` with a start script. Before, it opened the bare folder and reported requests that failed only because of that.
- Web page: a lead that works alone shows its newest step and all its steps. Before, the page said "Makes the plan" until the end.
- The model is told to keep the databases of its tries out of the project. Before, the question at the end could list them one by one.
- The question "Which of these do you want to keep?" shows each file once and says what happens to your other changes. New databases that a program left in one folder are one line with all their files. Before, each file stood there twice, and a database was called something that runs later.
- An answer that was cut off is tried again with more room, but not with all the room of a large model. Before, DeepSeek refused that call and the worker lost its round. When a provider refuses the size, Konsolai asks for what it accepts and remembers it.
- A NUL byte in what a model or a tool wrote no longer costs you the answer, the report or the card of a run.
- Storing a key stops with an error when the file with the keys cannot be read. Before, the other keys were lost.
- `/set mcp` and the page change an MCP server in the profile where it stands.
- Web page: loading older messages keeps the pictures and the times, and keys of an input method send and stop nothing.
- Web page: the ring of a message box that has the focus goes around the whole box, not only around the text.
- Web page: the first screen tells how to use a provider with an API key, and the note about a missing database says where to set one.
- Web page: "Jump to latest" does not cover the bar of the running app any more, and on a phone the chart of Consumption shows the last date whole.
- Lines that begin with `> ` at the start of a message are a quote, and a quote does nothing by itself: `@path` in it attaches no file, the name of a shared picture sends no picture, and a path in it opens no folder. The title of a new session comes from the question below it.
- A release no longer waits for a Mac of GitHub. The files for macOS are still built, and they are still run on every pull request and push to `dev` and `prod`.

## v1.1.1

### Added
- Web page: under every message and every answer stands when it was sent, such as `14:32`, or `28 Dec, 14:32` when it was not today, in the language and time zone of the browser. Messages in `GET /api/sessions/{id}` have `created_at`.

### Changed
- Your own rules count more than the wish to work first. When a message asks to wait before any code is written, such as "Then wait for my confirmation before writing code", a turn with `auto` or `try_first` answers and changes nothing. A yes in the next message starts the work, without a second question about the plan. Details in docs/safety.md.
- Errors 500 and 529 of a model provider are tried again like 502, 503 and 504, after 2, 5 and 15 seconds. When all tries fail, one sentence says that the model server is not available right now, and "Go on" goes on from there. Before, the turn stopped at once and showed the raw error. The fast model does not wait: the main model takes over at once.
- Build output that commands made (`.next`, `.nuxt`, `.svelte-kit`, `dist`, `build`, `out`, `target`, `coverage`, `*.tsbuildinfo`) is one line in "Keep these changes?" and is not kept unless you select it, because a build makes it again. Before, a build could ask for its files one by one. The line says how many files no diff can show.
- All other files that need a yes of their own are one list with the reason for each, not one question after the other. No file is kept without being named.
- What test commands left, such as cookies, logs and saved responses, is a group of its own and is not kept unless you select it. The model is told to put such files into a scratch folder.
- "Passed" stands only for a test, a build, a type check, a linter, or a script that the model names as the check. Inline code such as `node -e` never counts. A turn that stopped early says that nobody checked the whole.
- The last check runs without build output. If it needs some, it runs a second time with it, and the question says that a build is needed first.
- After "Keep anyway" a turn that stopped early is not "failed" any more. It ends with exit code 7 and one short answer: what works, what does not, what was not tested.
- The `deepseek` preset has a context window of 400,000 tokens. A `context` in your config stays.
- Web page: the box "Rules" of a project is now "What every session should know", for facts and rules. The API and `/project rules` keep their name. When a value in it is masked while it is saved, a line under the box says so.
- When Konsolai looks at the page, the app and the browser may use up to 4 GB together, but never more than `safety.memory_limit` and the free memory leave. Before it was 1.5 GB, too little for `next dev` of a small app.
- When the last build of a turn passed and the project has a script to start it, Konsolai looks at the built app and not at the dev server. That takes about a third of the time and half of the memory. After a later change of the source it uses the dev server again.
- For programs that use the web API: `review.built` is now `review.extras`, and a yes does not keep it. `keep_some` with the numbers does. New are `same_again` and `not_whole` in `review` and `repeated` on a step. Details in docs/web-api.md.

### Fixed
- A long turn no longer forgets what it was doing. When the window gets full, the long texts of old `write_file`, `edit_file` and `run_shell` calls are shortened too, not only results. If older steps still have to go, a summary takes their place: the goal, what is done, what was tried with its result, and what is open.
- A command that already ran with exit 0 is not run again while nothing changed, and its step says so. The model reads the last lines of the output again and is no longer told to finish, because exit 0 does not mean that the app works. After a file changed, the same command runs again. When the model goes round in circles, the question says that in plain words. "Go on" tells the model what it repeated and that it must try something else, and if it stops the same way again, "Change something" is the main button.
- "The session store failed" stands only for a real error of the database. Before, any error with the word "session" in it was shown like that, such as a conversation that no longer fits the window. The terminal of `konsolai web` now prints the real reason of a failed turn, without secrets.
- A command with several lines is shown with its line breaks, not with `<U+000A>`. Other invisible characters are still marked.
- Web page: the ring in the message box shows how full the window of a remote model really is. Before, the first turn after a start could count with 32,768 tokens and show 100% too early.
- A turn no longer stops with "three steps in a row brought nothing new" while its steps fail in different ways: a failure that the model has not seen yet is news. The same failure again without a change in between, and a refused call, are not. When a command would not see waiting changes, the refusal now names what to put into `files`, so the next try works.
- A session uses what you wrote about its project. The prompt says that the text is about "the app" and is there to answer with, and when a session was moved or the text changed, the model is told that its older answers may be out of date. Before, a chat could say that it knows nothing about the project it is in.
- "Auth: custom email/password" in a text is not masked any more. After `auth:` normal words about signing in stay readable when a sentence goes on after them. Any other word, and every value under names such as `password` or `token`, is masked as before.
- `PWD` is not a secret. Because it counted as one, the model got no picture of a page that showed the path of its folder. Also readable now are a path under a name that ends in `FILE`, `PATH`, `DIR` or `SOCK`, such as `SSH_AUTH_SOCK`, and a number under a name that ends in a time, such as `ACCESS_TOKEN_EXPIRE_MINUTES`. Any other value under such a name is still masked.

## v1.1.0

### Added
- **Projects**: sessions that belong together share files and rules, also a chat without a folder. Every folder with a coding session is a project by itself. Use them on the web page, with `/project` in the terminal, or over the API. They need the database. Details in docs/projects.md.
- Shared files are text, Markdown, code, pictures and the text of PDF files. Konsolai stores them in the database, never in your folder. Small files go to the model whole, large ones are searched, and Consumption shows what they took.
- Of a PDF only the text is stored. The sandbox reads it with `pdftotext`, without network. A scan, a broken PDF and one with a password are refused. Without the sandbox or the package `poppler-utils` a message says what to install.
- Web page: the sidebar is grouped by project, with New project below Search. The page of a project has its folder, sessions, rules and files, saves by itself, and says how many tokens go with every message. A session can move to another project. Below an answer stand the shared files that the model had.
- Konsolai asks before shared files go to a remote model for the first time. The yes counts for the project and that provider. The page of the project lists the providers, and **Take back** ends a yes from the next message on.
- Konsolai looks at its own work: when a turn that works first changed a page, it opens the page in Chromium or Chrome in the sandbox, 390 and 1280 wide, before it asks "Keep these changes?". The model gets what was found and can fix it. You see both pictures in the question on the page, and a line in the terminal. It says what was found, or why nobody looked, and never that the page works. Details in docs/safety.md.
- A picture of your page goes only to a model that can read pictures, on this machine or at a host that you allowed. No model gets it when a value from a `.env` file or a stored key is on the page, visible or not. The page is held still while its text and its picture are taken; when that does not work, no model gets the picture either, and one line says why.
- `agent.look: auto|off` (default `auto`), also `/set look`. The new row `page look` of `/doctor` says which browser is used, or why nobody looks.
- "Always for this host" is a third answer when the page asks about a remote model. It counts for every chat, also after a new start, until you take it back under Settings, Models. It does not answer the questions about shared files, a private MCP server, a session that ran on this machine or a web search. The terminal still asks once after each start.
- The first start updates the database (migration 0025) and says so in one line. It adds the tables of the projects and changes none of your data, and v1.0 still works with it. How to make a copy first, and the way back, are in docs/projects.md.

### Changed
- When a project already has tests, the model adds the test of a new behaviour to them and leaves it there. Before, it could write one, run it and delete it. It is also told not to call something committed when nothing was.

### Fixed
- An MCP server that does not answer is left alone for 5 minutes. Before, it was tried again at every message, which could cost 10 seconds or more each time. Konsolai says so, and tries at once when a message names the server or with `/mcp test`. A server that crashed twice comes back the same way.
- Ctrl+C in `konsolai web` waits up to 5 seconds until the running turns have stored their end. Before, a session could keep an old state, and the program could end with a crash report. A second Ctrl+C still ends at once.
- On a PC that is low on memory the command stops first, not your app, and the message names the right reason. The model is told not to change the code because of it.
- The time of a turn is the working time, also after you asked for a change at "Keep these changes?". Before, the page then counted your wait too. The running line in the terminal also stands still while a question is open.
- A notice that arrives while you press Enter is always shown.
- The spinner of a running command no longer writes into its output on a slow terminal.
- Ctrl+C at the last check with `--plain` leaves its `^C` on a line of its own.
- The libraries for Postgres, Markdown, YAML and system calls are up to date. That closes security holes of the Postgres library and of `golang.org/x/text`.

## v1.0.1

### Fixed
- Konsolai is built with Go 1.27.5 instead of 1.27.1, also the Docker images. That closes security holes of the Go standard library. The program itself did not change.

## v1.0.0

### Added
- First-run setup in the web page. While no config file exists, `konsolai web` finds local Ollama, llama.cpp and vLLM servers, tests the model you pick, writes the config file on Save and opens the chat on that model without a restart. Skip keeps the built-in defaults.
- Shell sandbox on Linux: every shell command from the model runs in bubblewrap, without network, without your home folder, and only the files of the approved plan reach the project. The other changed files are listed once at the end of the turn with a question. A command that needs the network, localhost or something outside the project asks for that one command. Every file kept from a command goes through the same snapshot and diff as a file edit, so Changes and `/undo` cover it, also new folders such as `node_modules`. `/doctor`, `/status`, the footer and the web page show `no sandbox` when there is none. Limits are in docs/safety.md.
- `safety.sandbox: auto|off` (default `auto`), also `/set sandbox`.
- `agent.flow: try_first|plan_first`, also `/set flow`. With `try_first` the model works in the sandbox at once: it edits, runs the tests and fixes what fails without a plan or a question. At the end Konsolai runs the check again on exactly the changed files and asks once, with every diff. You can keep all, say what should change, go on after a limit, or keep nothing. It is all or nothing: a file that changed in your project meanwhile stops the whole copy. Details in docs/safety.md.
- A dependency can be added while changes wait in the sandbox. The model names the waiting files that a command with network needs, such as `package.json`, and the question shows the command, their diffs, the waiting files it will not see, and which of the given ones can run scripts with network. Installed packages such as `node_modules` are given as a whole folder and counted, not shown. The yes counts for that command and those versions, and the result stays in the sandbox. Two installs in a row keep both.
- Programs of installed packages work after the question of the sandbox: a link in `node_modules` to another package there, such as `node_modules/.bin/tool -> ../tool/cli.js`, is kept when that package is in the project or you keep it too. Before, the first package with a program lost its link. One that would point to nothing is left out and named, and `/undo` removes them. Rules are in docs/safety.md.
- One install is one line in the last question: the command you approved, and how many packages, files and programs it brought. Before, every folder in `node_modules` and the lock file had a question of its own, so the first install of a test runner asked 36 times; it now asks twice. What a later command changed there, or what a longer command brought, is one question in total. For `package-lock.json` the line says how many packages it lists at which server and how many have an install script, and packages from git, a file, plain http or an unknown server are shown and asked about. Tool caches in there, now also `.vitest-cache`, are left out. The same grouping counts with a plan, without git, and when git does not ignore the folder. A folder in which git tracks a file, such as a committed `vendor`, shows each file with its diff. Rules are in docs/safety.md.
- The question about packages that no single plain install left gives each reason once, with the number of packages, files and programs and then the names. It repeated the reason for every package and program. A `package-lock.json` that a longer command with network left, such as `npm install x && node y.js`, is part of that question and says what it lists, instead of a second question with its whole diff.
- An update that changes more than 500 files of installed packages, such as a new major version of a framework, no longer blocks the rest: `package.json`, the lock file and the code are offered as usual, and the whole package folder stays as it is. The last question gives the number of files and the command to run after keeping, such as `npm install`, and it is printed again at the end. The last check runs with the new packages.
- The caches of Python (`__pycache__`, `.pytest_cache`, `.mypy_cache`, `.ruff_cache`) are never offered at the end of a turn, anywhere in the project and with both flows. The line "Left out" names them. One in which git tracks a file works as before.
- A plain package install, such as `npm install x` or `pip install -r requirements.txt`, no longer sees the `.env` and `.env.*` files of the project: it finds empty files there, and the question about the network says so. `.env.example`, `.env.sample`, `.env.template` and `.npmrc` stay visible. The question about any other command with network says "It can read .env" when there is one.
- Every act and build turn stores its flow, questions, times and outcome as one row in the `actions` table, so the two flows can be compared.
- A new look of the terminal, where colors are on: a session and a one-shot run. Every action is one line with its result and time, a question is a frame with its keys in the lower edge, and one line takes its place after the answer. The start screen shows the project, the model, the sandbox and only what is not working; the version and the counts moved to `/status`. The input box says what the next request does (`try first`, `plan first`). `--plain`, `NO_COLOR`, `TERM=dumb` and pipes print the same bytes as before. The answer has no panel any more, so `ui.answer_panel` and `ui.json_max_lines` change nothing now.
- "Keep these changes?" and the question about the network or the machine carry their facts as data (`review` and `access` on the question, also for the web page): files, packages, the check, commands and where they ran, what is left out and why. `tool_finished` has `place`: `sealed`, `network` or `host`.
- "Run this plan?" says what its key `a` ("run it and ask less") still asks about: the network, commands outside the sandbox, files that run code later and the others that never answer themselves.
- `/undo` shows the diffs first, then what happens to each file and folder. It says "of an earlier session" when the changes are not from this one, and "as it was" only when nothing was skipped.
- A new look of the web page, on a phone too: one line for each step, and the question in the place of the message box. Home starts a session and switches between "Try first" and "Plan first". Changes shows what waits for your yes, what was installed, the last check and what stayed out. The page comes with its own fonts, Geist and Geist Mono; `font-src 'self'` was added to the Content-Security-Policy for them.
- The last question says "it failed earlier in this turn" on the line of a check that passed, when the same command failed before in that turn. Konsolai takes that from the recorded runs, not from the model (`failed_before` in `review.check`).
- Undo in the web page takes back the file changes of the last turn, with the same code as `/undo` (`POST /api/sessions/{id}/undo`). It asks first, names the files that changed since, and says what an undo does not cover.
- Consumption in the web page: tokens and cost of the last 7 or 30 days, a bar for each day, and one table by project, model or session. A click on a day shows only that day. The numbers come from `GET /api/usage?days=7|30&tz=...`, one row for each day, session and model.
- `price_cached` for a model: USD for a million cached input tokens, in the config, `/set model price_cached` and the settings page. Not set means cached tokens cost `price_in`, as before; 0 means they cost nothing. The terminal, `/stats` and Consumption use the same calculation.
- Stop and Ctrl+C no longer throw work away. A turn that works first asks "You stopped it. What about the work so far?": go on, keep anyway, change something or keep nothing. Exit code 130 also when the work is kept.
- Changes that you did not keep can come back for one hour, until the next message of the session: "Bring it back" on the page (`POST /api/sessions/{id}/bring-back`), or a short message such as `continue` there and in the terminal. Konsolai asks once before it exits with such changes.
- `agent.flow: auto`, the default: the model works in the sandbox as with `try_first`, but for a new project, bigger work or a real choice it first shows a short plan. You say build it, change something, or stop. A yes allows nothing else: the network and the changes at the end are still asked about. Stop ends the turn with nothing changed, and `continue` shows the same plan again.
- Pictures in a message: up to 6 PNG, JPEG, GIF or WebP files of at most 8 MB, on the page (button, paste or drop) or as `@shot.png`. Place, camera and text data are removed before a picture is stored or sent, and a photo on its side is turned. The page also scales them down. Retry sends them again, and they are deleted with the session. Database migration 0023 adds `messages.attachments`.
- `vision` for a model, in the config, `/set model vision` and the settings page. A model that cannot read pictures refuses them before anything is sent; the page offers one that can, and the terminal names one.
- Start the app that a turn built. The model can ask for it, and the page has the button Start it. You are asked every time, with the command, the folder and the port. A line above the message box has the address, the output and Stop; `/apps` and `/apps stop` do it in the terminal. The app ends with Konsolai.
- The running app beside the chat on the page: Show app in the line above the message box, on a phone in place of the chat. Pick an element, click it in the app, and it stands above the message box with its name, its file and its line. One click picks the smallest useful element and ends pick mode; the names of what is around it are one click away. When the app is a production build, which has no lines, the page offers Start the dev version, after the usual question. You can remove the pick, and nothing is sent before you write what to do and press Send. It goes to the model as data, never as an instruction. Exact lines for React in development, HTML files and elements that a script makes; the limits are in docs/design/app-picker.md. The page has two new headers for it: `frame-src` with four addresses of Konsolai itself, and `Origin-Agent-Cluster`.
- Web search: the model can search the web with `web_search`, with Exa (no key needed) or your own SearXNG server. Konsolai asks before the words of a search leave the machine, on the page once in each chat; a SearXNG server in your private network does not ask. The page shows each search as a step with its words, and `2 searches` for a turn that did nothing else.
- `tools.web.search: exa|searxng|off` and `tools.web.searxng_url`, also in `/set web` and the settings page. `/set web key` stores an optional Exa key.
- Chats without a folder: choose Chat at the top of the sidebar and ask. A chat belongs to no project. It can search the web, open pages and recall your own facts and other chats, and it has no files, commands or MCP servers. When a job needs files, the model says that it needs a Code session. Chats have their own side of the sidebar and their own row in Consumption. The terminal lists chats as `chat` and can resume them. Database migration 0024 adds `sessions.kind`.
- The output of a build is one line in the last question, such as "client/dist, 3 files, made by npm run build", and is not counted on the Changes tab. The same yes keeps it. Files in it that can run code later, links and hidden characters are still named one by one. A folder that git ignores is in this line too when commands without network made all of it in this turn. A coverage report is left out.
- A session that ran on a model on this machine asks before something of it goes to a remote model, also to the fast model or to sub-agents. It asks once for a session and host.
- The model is saved with the session: `PATCH /api/sessions/{id}` takes `model` and `sub_agents`, and the session detail has both.
- A memory limit for everything the model starts: commands in the sandbox and on the machine, installs, the last check and started apps share half of the RAM, and always leave 2 GB of the free memory to your other programs. At the limit Konsolai stops the one that uses the most, before the system runs out of memory: "Stopped at 7.0 GB of memory after 48 s. Your computer was protected." The model is told why, and the same script does not run a third time until a file changed. With systemd the kernel helps, and the number of processes is limited too; without it a weaker way is used, and `/status` and `/doctor` say so. An app that was stopped shows the reason, with Start again on the page and `/apps start` in the terminal. When the PC is low on memory, commands still run, one at a time with 256 MB each, but no app starts; with less than 512 MB of free memory nothing does. Details in docs/safety.md.
- `safety.memory_limit`, such as `4GB` (default empty: half of the RAM), also `/set memory_limit` and the settings page.
- When the saved model id is not on the server and the server offers exactly one model, the error on the web page has the button "Use this model": it saves the full id and sends the message again. The terminal shows the matching command, `/set model id <name> <id>`.
- "Context window" in the model settings of the page, and `/set model context <name> <tokens>`. The page, `/set model` and `/doctor` say how large the window is and whether that comes from the settings, the server or the provider.
- "Go on" after a lost connection: when a turn failed only because the connection to the model dropped, one button on the page, or `continue` in the terminal, goes on from the work so far.

### Changed
- Web page: the message box says "remote" or "this machine" next to the model, its menu has every model of the settings, and every answer comes from the model in the box. When that model fails or was removed from the settings, the turn stops and says so; no other model takes over. A new main model in Settings counts for new sessions; a session keeps its own.
- **One question at the end.** A file that can run code later, such as `package.json` or a script, and a file with a long diff have no question of their own any more, on the page and in the terminal. They are the first rows of the last question, in the warn color, with the reason in words: "can run code later", "808 lines". One yes keeps them all; Change something leaves one out. These still ask alone: links that can run code later, git hooks, hidden characters, programs, and a diff that is too large to show. With a plan, files outside it that can run code later are rows of the question about the groups. `--yes` works as before: without a plan it does not keep files that can run code later.
- Each question that you saw in a turn is stored in the `actions` table with its kind, its words, your answer and the time, never with diffs or file contents. How to read them is in docs/configuration.md.
- Web page: each fact and each button has one place. The side column "Details" is gone, with its stages, plan list and places; so are the "More actions" menu, the running list, Stop and the agents in the header, the lists of files and commands under a turn, and the footer with tokens and speed. New session, Consumption and Settings are in the sidebar; Stop is in the message box, or in the row of another session. A file opened from a link still stands at the right side.
- Web page: while a turn runs its steps are listed, and after it they fold into one line, such as "7 steps in a sealed copy". It says in the warn color when a step ran on your machine although there is a sandbox. "Keep these changes?" shows one row for each file and package folder and what matters for a yes; the diffs and the rest are one click away in Changes.
- Web page: Home is a title and the message box. The folder, "Try first" or "Plan first", "Skip the ordinary questions", the effort and the model are menus in the box, no native dropdowns. The recent sessions on Home and the page with the folder question are gone.
- **Act and build turns work in the sandbox first by default** (`agent.flow: auto`) and ask once at the end, instead of asking for a plan before. For new or bigger work they show a short plan first; `/set flow try_first` leaves that out. To go back: `/set flow plan_first`. A value in your config wins. Without a working sandbox, with `--yes`, and where nobody can answer, a turn asks for a plan as before.
- A turn whose approved plan names files to change ends with "The plan was approved, but nothing was changed" and exit code 5 when no file changed. It ended as finished with exit code 0. A plan with commands only ends as before.
- On Linux the sandbox is on by default. If bubblewrap is missing or blocked, every shell command asks, also one that only looks, and `--yes` refuses it: install `bubblewrap`, or set `safety.sandbox: off` for the old behaviour. With `--yes`, commands that need the network (`npm ci`, `git push`) are refused with exit code 6. macOS and the Docker image run commands as before.
- Database migration 0022 (applied at start) keeps one copy of an indexed text per project instead of one per profile. **Older Konsolai versions must not be used on a database after this migration:** v0.9.0 and earlier can no longer store memory in it and turn their history off for the rest of the run. Upgrade every machine that shares the database, and restart any `konsolai web` that is still running. No stored chunk is changed or deleted.
- The settings page no longer lists `ui.answer_panel` and `ui.json_max_lines`, which change nothing any more. They stay valid in the config file.
- `continue`, `go on`, `vas-y` and similar short messages take the intent of the turn before, also on the web page and with a few more words. A question that turns out to need a change can step up to a turn that may change files.
- The final answer after a change is at most six short lines: what works, how to start it, and what was not checked.
- An install with network may write its first lock file. The question names the file. Before, the model had to create it first.
- A call that was refused before it ran, after which the model did something else, is a quiet step marked `not run`, not a failure.
- The time of a turn no longer includes the time its questions waited, on the page, in the terminal and in the history.
- `/stats` includes the tokens of sub-agents.
- A title made from the first message ends after a whole word.
- Web page: Regenerate and Retry use the model that is chosen in the message box.
- Web page: the text of a failed send no longer appears in the box of another session.
- **Sub-agents start by themselves in a big project** (`agents.mode: auto`, the default): the model can send read-only helpers to search several places at once when the project has more code than half of its window, or more than 100,000 tokens. They use tokens of their own. `/set agents on` or `off` decides for every project, and on the page the first menu of the message box decides for one session. The old `agents.enabled` still works. Low effort and models with a context window below 16384 tokens get none.
- `/agents`, and a click on the step of the call on the page, say why the turn had sub-agents.
- API: `sub_agents` (`auto`, `on`, `off`) on a new turn and on regenerate; `why` on `agent_started` and on the runs of a session.
- Web page: Chat and Code are a switch at the top of the sidebar. Each side has its own list, opens the session that you had open there, and shows a mark when a session on the other side waits for you. Search finds both. The switch on Home is gone.
- Web page: Copy and Regenerate stand below the message or the answer, not on it. They show when you point at it or reach them with Tab, and always on a touch screen. Your own messages have them too.
- A turn may start 4 sub-agents (`agents.max_per_turn`, it was 3), and a sub-agent may spend 100000 tokens (`agents.token_budget`, it was 20000, which was gone after about three steps).
- Web page: the sub-agents of one call are one step, "2 sub-agents read the code". A click opens their own view, where you stop and rename them.
- A daily limit in USD for one model: `day_limit`, `/set model day_limit <name> <usd>|off` and the model settings of the page. It counts what is stored for Consumption. A call that could pass it is not sent: the turn stops, the work stays and the reason is shown. Two entries with the same model id at the same address count together. Details in docs/configuration.md.
- A call that must not think now says so to the provider, for that call only. DeepSeek thinks unless it is told not to, so reading a request spent its 160 tokens on reasoning and failed most of the time. The field for each provider is in docs/configuration.md.
- A model that thinks gets room for it on top of the answer, also when `reasoning_effort` is not set. When the reasoning still leaves no room, Konsolai tries once with much more, then once without thinking, where it had one small retry before.
- A model call whose connection drops gets three extra tries, with waits of about 2, 5 and 15 seconds, where it had one before. The default of `llm.retries` is 3, a value in your config stays, and `0` means no extra try.

- Web page: the choice "On" for sub-agents is called "Offer always". The value in the config stays `on`.
- `compose.yaml` publishes the database and the embedding server on `127.0.0.1` only. Before, they were open on every network of the machine, the database with the default password. `docker compose up -d` applies it and keeps the data.

### Removed
- Web page: the button Changes in the head of an open file. The tab above it does the same.

### Fixed
- **Web page: a yes to a remote model counted for every chat.** With two chats running, "Allow remote model host ...?" could stand in the wrong one while the other stayed on "Working", and a yes there also sent the messages of the other chat, and of every later one, to that host. In v0.9.0 the yes counted for every other remote host too. The question now stands in the chat that needs it, and an answer counts for this chat and this host. The same holds for the first web search and for private MCP servers. The terminal, which has one chat at a time, is as before.
- Web page: Esc and Stop at such a question end the turn at once, send nothing and are no answer, so the next message asks again. The card has a Stop. An answer in one tab takes the card away in the others.
- A chat with a remote model could get results of a private MCP server without a question while another chat with a model on this machine started.
- Web page: with three chats running in two tabs, nothing worked any more, not even Yes or Stop, because the tabs used all connections that a browser allows. A tab now keeps one.
- Web page: a reload while several chats run shows the chat that the tab showed, not the first one that runs.
- A token in the settings of git no longer reaches the model. Commands in the sandbox, the file tools, `@` mentions and the project memory see a cleaned copy of `.git/config` with only what git needs to read the project, also for `config.worktree`, submodules, linked worktrees and repositories inside the project. The history (`.git/logs`), where git writes the address of a `git pull https://...`, and similar files keep only the host of an address. `git fetch`, `pull`, `push` and `ls-remote` still use the real settings when each runs as a command of its own, and passwords are taken out of what they print. Limits are in docs/safety.md, "Settings of git".
- Web page: a click works the first time while an answer streams. Parts of the page moved between press and release; updates now wait until the button is up, and Trajectory and the sidebar stay as they are while the mouse moves over them. Trajectory opens faster in a long session.
- Web page: Copy under a message says "Copied". It copied before too, but nothing showed it.
- Web page: when an app starts after the answer was written, a line under the answer says that it started and where it runs. The answer could say "did not start yet" while the app ran.
- `konsolai web` no longer uses a cookie. In v0.9.0 and before, another local server that you opened in the same browser could get that cookie and control Konsolai with it. Update, and open the new link from the terminal.
- The model in the message box is the model that gets the request. After a change of the main model in Settings, a running `konsolai web` showed the new model and still sent every request to the old one, until it was restarted. The page also went back to the main model after a reload.
- A turn without sub-agents no longer switches off the limit on parallel model requests of another session.
- Web page: the choice for sub-agents is saved with the session. It was lost on a reload.
- The text of a here-document no longer counts as a path. A comment such as `/* ... */` in `cat >> styles.css <<'EOF'` was read as a folder outside the project, and the command was offered with full access to the machine. Commands in `$(...)`, and text that a shell or an interpreter reads, are still checked.
- Project files that a command outside the sandbox changes are recorded: Changes shows them and `/undo` takes them back, also when the command failed or was stopped, and also without a sandbox. What cannot be recorded, such as a very large file, is named.
- Your git name and email and the paths of the sandbox are no longer on the command line of bubblewrap, where every program could read them. A command in the sandbox sees no computer name, and your git name and email only when it is a git command of its own.
- The model is told that `pkill`, `pgrep`, `ss` and similar in the sandbox see only the sandbox, so that it does not say that it stopped your app.
- A tool call with a wrong argument says which one is wrong and which is right, such as `run_shell has no argument "timeout"; use "timeout_sec"`. It said only "check the tool schema".
- A long run of spaces before the end of a comment (`*/`, `-->`, or a closing `#` or `|`) no longer counts as hidden text, so the frame of a comment in a style sheet has no question of its own.
- A file with hidden characters that a command with network left was offered without that reason. It has its own question now, like every such file.
- A command that ran a file written in the same turn is stored in the history. The database refused its row, so the step was missing after the turn. An answer "no" to that question was lost the same way.
- A command that was running when you stopped the turn stays in the history.
- Web page: a step shows the lines of that edit, not the total of the file. There is one number of changed files, on the Changes tab, and packages and their lock files do not count. A finished session leaves "Now". No "0ms" when no time was measured, and no "Jump to error".
- Web page: how a turn ended is said once, in the turn. It stood in a notice too.
- Web page: Tab works in dialogs. It stayed on the Close button, so no other button could be reached with the keyboard.
- Web page: the question about a local service that does not answer has its three buttons again. It said that no choices were offered.
- Web page: a remote model on a host such as `localhost.example.test` is no longer called a service on this machine. The question says what leaves the machine.
- Web page: a question names hidden characters in a command, a file name or a plan, as `<U+202E>`, and never folds a long command away.
- Web page: Escape closes the open sidebar on a narrow window instead of stopping the turn.
- A notice of a background part, such as "memory ingest paused", no longer overwrites the input box. It stands above it, and the text you are typing stays.
- The router notice "could not classify this message" comes once per start in the new look, not in every turn.
- The choices of the last question are always visible. After a screen full of output the editor erased its own prompt on the last row, so only an empty box was there. This hit every question of the editor and its main prompt. The choices `[y] keep all, [c] change something, [n] keep nothing` are now also printed as text above the box.
- A question shows no grey "ask anything" in its input box. The hint belongs to the main prompt only.
- "checking the result again" stands once, on its own line. It was printed twice on one line, glued to the spinner.
- A paste of several lines, or one long line, at the last row of the terminal is shown completely. Its last line was missing until the next key, and then the top rule was overwritten. The text that was sent was always complete.
- The last question of `try_first` is shorter: one list of files, the check with its time on one line, and folders are never counted as one file. The end of a check's output has no color codes, and Konsolai's own text in a question has no line numbers.
- A notice during a wait, such as "the router model could not classify this message", has its own line. It was glued to the text of the spinner.
- A plan that only lists commands needs no files, whatever words it uses. What the commands change is asked at the end of the turn as usual.
- `/doctor` says "update konsolai" when the database is newer than the program.
- The sandbox's disk limit also stops a command that writes everything in an instant: it is checked again when a command ends and before the next one.
- The question about a file that runs code shows the whole text as it is. It masked everything that looks like a secret and cut new files after 20 lines, and code can hide in both. The text is only shown, never stored, logged or sent to a model.
- A command with network can no longer replace files that wait in the sandbox, which it cannot see. It is refused when it needs one that the question did not show, and nothing it wrote is taken when it changes one anyway.
- "Last check" and exit code 7 count only commands that can check something, such as tests, a build or a script, and not after a later change. `ls` or `echo` counted before.
- A command whose exit code can hide a failed test (`go test ./... | grep FAIL`, `|| true`, `; echo done`, `! go test`, `bash -c 'go test; true'`) no longer counts as a check. With `try_first` the question says "the exit code does not show whether it passed", and the model is told to run the plain command. A `| tail` with only a line count at the end hides nothing, because commands run with `pipefail`: `npm test 2>&1 | tail -20` counts, and `npm install x 2>&1 | tail -20` is one plain install.
- With `try_first`, commands that ran with network or outside the sandbox without the waiting changes are listed apart and no longer count as a check. A check with network does not count either when you leave out a file that it saw, or when a command outside the sandbox ran after it.
- The first error line of a failed command, the reason a turn ended and the debug log are masked like the history. A secret that was cut in the middle could stay readable.
- A check that ran no test says "no tests ran", not "passed", and does not lead to exit code 7.
- The same check may run again in a turn after any other command that can change something. It was refused when that command's text did not show a write.
- Listing changed files after a command is about eight times faster in projects with many ignored files.
- An added line that starts with `++ b/` no longer passes as a diff header: it is counted, coloured and checked for hidden characters like any other line.
- `konsolai web` waits for its sandbox check when it ends, so no check folder stays behind.
- Ctrl+C at a line prompt of a one-shot run ends it at once. It was noticed only after Enter.
- An arrow or another key that sends an escape sequence no longer counts as Esc at an approval prompt, where it ended the turn.
- What was typed while the model worked no longer answers a question about a file that runs code, or about a command that needs the network.
- `GET /api/turns/active` names the stored user message of the running turn (`user_seq`), and a page that is reloaded during a turn shows that turn once.
- A long paste at a question in the REPL reaches the model as its text. It got only the `[pasted #1 ...]` marker.
- The reason shown for a changed `package.json` can no longer hold control characters of that file.
- After a retry of a check whose local service was down, "Last check" shows the result of the retry.
- The build caches of the sandbox no longer get lost for the next turn when another program starts at the moment a turn ends.
- `/set <key> off` for keys that take a word (`think`, `sticky_slots`) wrote a wrongly quoted value.
- `/undo` works for files changed in a session that was started in a subfolder of the project, and restores deleted files.
- In the terminal, a write that can run code and a run of a file written in the same turn ask their own question. The first one fell back to the ordinary prompt, the second was refused without asking.
- `konsolai web` without a database keeps the session: answers, tool activity, file changes and the Trajectory no longer disappear when the turn ends, and a follow-up question sees the earlier exchange. It is all in memory, bounded, masked like stored history, and lost on restart; the page now says so. The conversation is no longer copied to the local last-session file in this mode. Limits are in docs/web.md.
- Two projects that contain the same file (two clones, a vendored copy) can both index and recall it. Before, only the first one stored it, and the other was marked as indexed with nothing to recall. Run `/index` once in each project that was missing files.
- A model's `thinking_mode` and `reasoning_effort` apply from startup. They were left out of requests until the model was changed or chosen again.
- Web page: the chat no longer jumps back to the end when you scroll up while text streams.
- Web page: an open file starts below the header and no longer covers the title and the tabs.
- Web page: a note on a line in Changes keeps its text when the question is answered or comes back.
- Web page: a turn that failed no longer shows a generated list of its steps under the reason why it ended.
- Stopping two turns in one terminal session no longer ends Konsolai.
- With sub-agents on, a remote server was asked for its slots before you had agreed to use it.
- Stop and Ctrl+C end running sub-agents and a wait for them.
- A lookup that turned into a change lost the sub-agent tools.
- A sub-agent whose token budget is used up writes its report in one last call. It was cut off without one, so the main model did the work again.
- The main model gets the whole report of a sub-agent that it started with `agent_spawn`, not the first 500 bytes.
- Web page: the view of a finished sub-agent no longer shows the open question of the chat with buttons that do nothing, and it shows the task without the notes about the machine.
- Web page: the question about a remote model names the host under "What leaves this machine".
- A command on the machine or an app could start a program before its memory priority was set, and that program then kept the normal one. The priority is now set before the command starts.
- Without systemd, a program that took memory quickly could go far past the memory limit on a busy computer, because Konsolai looked through all programs each time. It now follows the ones that it started, and looks through all of them twice a second.
- The model said that it had started your app while the app still waited for your yes to the changes, and that an app runs which had not answered yet. It is now told what is true, so that the answer can say it.
- The model is told to give a command that may hang, such as an endless loop that it wants to reproduce, 20 seconds. The general limits are the same.
- `eval/fetch-corpus.sh` works only on the corpus, also when Git's own variables, such as `GIT_DIR`, are set. Before, it could change another repository.
- A model without `context`, on a server that does not report one, worked with 32,768 tokens and nothing said so. Konsolai now takes the size of the provider's preset, found by the address. For an unknown provider it keeps 32,768 and says it once in the session, in `/doctor` and in the model settings.
- An answer that broke off in the middle ended the turn with `unexpected EOF`. The half answer is now thrown away and the call is made again; half a tool call never runs. A stream that closes without its end is no longer taken for a whole answer.
- Where AppArmor blocks bubblewrap, as on Ubuntu 24.04, `/doctor` names it and gives one command that allows the sandbox for Konsolai only and stays after a reboot. The old one opened the whole system and was gone after a reboot.
- Web page: the line "No sandbox" says why, how to fix it, and what asks.
- `/set database` takes an address with a user name and a port. It read the port as a password and refused it.
- `/set database "host=... password=..."` no longer writes the password into the config file. It is refused like the address form, also with `sslpassword`.
- `scripts/test-db.sh` opened the test database on every network, with a password from this repository. It listens on `127.0.0.1` now and replaces a container of the old script.
- The way back to an older version in `docs/install.md` works: it copies the config too, and swaps the two databases instead of using `/set database`, which v0.9.0 refuses for an address with a port.

## v0.9.0

### Added
- Agent names: `agent_started` and `agent_ended` carry `name` (omitted when empty). A scout's default name comes from its task (two or three words, slug style, unique in the session, masked first), else its id. Rename one with `/agents rename <id> <name>` or `POST /api/turns/{id}/agents/{agent}/rename`; the id stays the key everywhere. A finished scout's name and effort are stored with its run, so `/agents` and a reloaded page show them after a restart. `/agents` adds a NAME column when a scout has a name.
- Effort presets `low`, `medium` and `max`. low: main model, thinking off, the lookup step limit for every intent, half the scout token budget, no scouts. medium: the behaviour before presets (scout budget `agents.token_budget`, 20000 by default). max: thinking on, twice the step limit, double the scout token budget, scouts allowed (still only with `agents.enabled`). Set it with `/set effort low|medium|max` for the session (in memory), `/effort` for the next turn only, or the web composer's Effort select (`effort` on `POST /api/turns`). The web status line shows it, and the REPL footer shows it when it is not medium.
- `agents.max_parallel`: concurrent model requests per endpoint. When 0 (the default) the limit is the smallest `models.<name>.max_concurrent` among the endpoint's models, then the server's slot count when `/slots` answers, then 3 for a loopback or private host and 15 for a public one. Two models on one endpoint share one limit.
- Agents panel on the web page: the right panel's Agents section has one row per agent with its name, effort, status, current step, live tokens and elapsed time, plus Stop, inline rename and open. Opening an agent shows its own view (the same Work rows, Thinking, command blocks and errors as a turn, fed with that agent's activity only) with "Back to lead". The lead's chat shows one compact row per turn ("2 agents: repo-scan running, deps-check done"), each name clickable. The Trajectory has an Agent filter (All, Lead, each agent) and labels an agent's events with its name.
- Agent frames: a scout's `model_call`, `tool_output` and new `reasoning_delta` frames (tagged with `agent`) now reach the page's agent rows and agent view instead of being dropped; `agent_started` carries `effort`. A scout's model calls are stored in `llm_calls` with the new `agent` column (empty for the lead), and the trajectory route returns them, with their tool calls, as events carrying `agent`.
- REPL agents block, on a color terminal only: one line per agent (name, status, current step, tokens, time) kept under the transcript and redrawn in place during the turn, printed once in its final state when the answer starts or the turn ends, cut to the terminal width. A piped run, `--plain` and `NO_COLOR` print exactly what they printed before (only the lead's scout row).
- Database migration 0021 (additive, applied at start): a new `agent_tasks` table (one row per planned agent task: key, title, brief, owner, effort, targets, dependencies, acceptance, status and the run it became; title, brief and acceptance are masked; deleted with the session and on regenerate), and nullable columns `agent_runs.name`, `agent_runs.effort` and `llm_calls.agent`. Older rows keep them empty.
- `llm.sticky_slots: auto|on|off` (default `auto`): each agent's client keeps its own llama.cpp slot (`id_slot` in the request body; the main agent uses slot 0), so its prompt cache survives between its calls. `auto` reads `/slots` once per endpoint and sends nothing when it does not answer.
- Session detail `agent_runs` rows now carry the stored masked `transcript` (bounded to the newest 200 messages, 8 KiB bodies and 256 KiB total; omitted when empty), so an older or finished agent's own view rebuilds the same v0.8.3 Work rows as the live turn after a reload.

### Changed
- The request limit is per endpoint. `models.<name>.max_concurrent` is deprecated in favour of `agents.max_parallel`: it still applies when that is unset, and the trace log notes it once per process.
- The duplicate hard-coded explore budget in `internal/agent` is gone; `agent.explore_budget.*` is the one source.

### Fixed
- Concurrency: the safety guard, the event sinks, the model client's rate-limit and call hooks and the runner's per-turn state are safe when the main agent and several scouts run at once. A scout's 429 notice goes through the event stream, never raw stderr. `/agents` shows a running scout's tokens so far.

## v0.8.3

### Added
- Call descriptions: every built-in tool takes an optional `description`, a short plain-text label for the call such as "Inspect repo layout" (trimmed, at most 80 characters, masked like the other arguments). Every other field is still decoded strictly; MCP tools do not get it. It travels on `tool_started` and the stored action, and the web page shows it in the chat row and the Trajectory, falling back to the summary when the model gives none.
- `ask_clarification` is offered only until the first call that changes something (a write, an edit, a mutating command or a mutating MCP tool); after that it leaves the tools array.
- Web transcript: one shared collapsible text block for work rows, the Trajectory inspector, MCP results and question previews. The model's reasoning shows as a collapsed "Thinking" block with its first line in the header (new live frame `reasoning_delta`, masked, web only). A failed step opens itself and the turn header offers "Jump to error". Command rows show a status dot, the folder the command ran in, the command with Copy, the output, the exit code and the duration. Runs of consecutive reads, listings or searches fold into one line ("Read 4 files") that opens to each row. Edits show their diff inline, collapsed. MCP results that are JSON rows show as a table. A turn's 429 waits are one collapsed row. The Trajectory uses CodeBlock and DiffBlock and puts long text in a scroll box. Keys: j and k move between rows, Enter opens or closes one, / searches inside the turn. Running rows show a live timer.
- To-do panel: once a plan is approved the model can report each step with the new `plan_progress(step, status)` tool (in_progress, done, failed or skipped; step is the 1-based step number, an unknown step is refused). Konsolai marks step 1 in progress on approval. The web page docks the steps above the composer with "N in progress, M pending", a spinner on the current step, done steps folded into "K done", a failed step open in red, the time per step and in total, the full text on hover and a click that jumps to the step's rows. At the end of the turn a step the model never closed reads "not reported", never done. The plan and its progress are in the active turn snapshot (`plan`, `plan_progress`), so the panel survives a reload and shows in a second tab. New live frame `plan_progress`.
- Cache hit rate: when the provider sends `usage.prompt_tokens_details.cached_tokens` it is stored and shown per call in the Trajectory ("Cache hit 75%") and for the running turn on the page. `model_call` frames carry `cached_tokens` when known and the model's `context_window`.
- Status bar under the composer on the web page: turns, steps, tokens per second, total tokens, cache hit rate and context fill (the last prompt over the context window).
- Database migration 0020 adds one nullable column, `llm_calls.cached_tokens`, applied at start. Older rows keep it empty.
- `run_shell` accepts cwd `scratch`: a per-turn directory Konsolai creates under the OS temp dir, outside the project, for throwaway files (smoke tests, temporary venvs). Only the shell may use it, it is removed when the turn ends, and the guard rules for everything else are unchanged. The tool description and the "cwd outside the project" and "cwd does not exist" errors mention it.
- Exit code 7, status `done_with_warnings`: a turn that stops (stall rule or step limit) right after its most recent check passed ends "done with warnings", not "failed". The session is stored as finished with the reason, so the web page shows it again after a reload.
- REPL transcript, on a color terminal only (a piped run, `--plain` and `NO_COLOR` print exactly what they printed before). A step line leads with the call's description, "▸ Shell · Inspect repo layout", then "✓ 0.4s" or "✗ exit 1 · 0.4s"; a call without one keeps its summary. Lines never wrap: they are cut to the terminal width with "…", read again on a resize. A command shows the last 5 lines of its output (15 when it failed), then "+N lines". Consecutive reads, listings and searches fold into one line ("▸ Read 4 files"), as on the web. A model call that reasoned prints one dim "thinking · 3.2s" line, never the reasoning text. After a plan is approved its steps are a compact to-do block (spinner, check, cross, dot) redrawn in place during the turn and printed once in its final state at the end; done items fold into "K done" past 5 items. The summary line adds "plan 2/8" for a planned turn, tokens per second and the cache share when the provider sends cached tokens.

### Fixed
- `--plain` turns the spinner off.
- The answer box no longer wraps at 80 columns: its top border was one column too wide, and a word longer than the box (a URL, a path, a table rule) is now broken at the edge.
- Web: once a clarifying question is answered, its pending "Asked" row is removed and the answered Clarify line stays, also after a reload. The row and the line show the question text, not `ask_clarification`.
- Web: the activity line above the to-do panel names the current action (the running call's description, or its summary) with its elapsed time, and is hidden when it would only repeat the step in progress.
- Web: a notice that repeats unchanged every turn (such as "MCP server X is rooted outside this project") is shown once per session.
- "last check" in a turn-end reason names the most recent check and its real result ("last check passed: pytest -q (exit 0)"), not the newest failed one. It comes from the turn itself, so it is right without a session store too.
- Every blocked or rejected tool row shows its reason (guard rule, repeated command, approval refused, cwd rule): beside the row and in the run summary on the web page, in the Trajectory, and in the REPL transcript. A "no" at an approval prompt is now a row with "approval refused"; the historical terminal output, which already shows the prompt, is unchanged.
- A command identical (after whitespace) to one that already succeeded in the turn, in the same folder, does not run again: the result says "this command already succeeded at step N with exit 0; if the task is done, call finish". A file change, by a tool or a writing command, makes it a new check again.
- `run_shell` sets `$OLDPWD` to the directory the cwd is relative to, as a real `cd` would. It used to pass on the OLDPWD of the shell Konsolai was started from, so `T=$OLDPWD/todo.py` with cwd `.smoke` named an unrelated path.

### Known limits
- The live replay ring keeps the last 4096 frames of a turn; a page that reattaches late in a very long turn misses the earliest rows and reasoning until the turn is stored.

## v0.8.2

Not tagged separately; shipped in v0.8.3.

### Added
- Clarifying question: in an act or build turn, before proposing a plan, the model may call `ask_clarification` once with a question and exactly three options. It is meant only for requests with several plausible readings where a wrong guess would cost real work. The REPL and the web page show the question, options 1 to 3, option 4 "something else" (typed, trimmed, at most 500 characters), Skip and Cancel, with the keys 1 to 4, s and c. Skip tells the model to go on with its best guess and state the assumption on the first line of its answer; Cancel ends the turn like Stop. A second call in the same turn is refused with "already asked this turn, proceed". The question, the options and the answer are stored as a normal tool call, so they appear in the Trajectory and the session history, and a typed answer is masked like a user message.
- With nobody to answer (one-shot CLI, piped stdin) the question is skipped, even with `--yes`, and one muted line "question skipped (non-interactive): <question>" is printed. `--yes`, approve-all and the page's Don't ask never pick an option. Scouts are never offered the tool.
- Web page: the question renders inline in the chat, also in a tab opened while the question is waiting (from `pending_question`). Web API: the `clarify` question kind, an `options` array on its `question` frame and `pending_question`, and an optional `text` in the answer body, accepted only with `option_4` of a `clarify` question. See [docs/web-api.md](docs/web-api.md).
- `scripts/eval-clarify.sh` runs the 20 labelled prompts of `testdata/eval/clarify.txt` (10 clear, 10 ambiguous) through the one-shot CLI and prints, per label, how many runs asked the question.

### Fixed
- Streamed command output on the web page: the masked tail held back at the end of a chunk is now sent after 500 ms without new output, so a command that prints a partial line and then waits no longer hides its last bytes until it prints again or ends.

### Known limits
- A secret split across a pause over 500 ms may not be masked.

## v0.8.1

### Changed
- Live web frames, the stored trajectory and the model's reasoning are masked like messages: tool arguments and summaries, streamed command output, the tool calls and reasoning of `model_call`, and the `llm_calls` row. File diffs in `file_changed` frames are still shown as written.
- `mcp_find_tool` ranks tools by how many query words they share with the tool's name, server and description (stop words ignored, plural `s` ignored) and returns the best matches above a minimum score, so "count tickets per priority" finds the query tool. It is still capped at three searches.
- When routing waits more than one second for an MCP server, a "connecting <server>..." line is shown, followed by "connected <server>" when it answers. A short wait shows nothing.
- The redaction rule for `key = value` text masks the value only when it looks like a secret (a quoted string, or a token of six or more characters with a digit or symbol), so ordinary source such as `sessionKey: id` and `tokenCount = 0` is no longer rewritten.
- Redaction by key name: the value of a key named password, passwd, pwd, secret, client_secret, token, access_token, refresh_token, api_key, apikey, private_key or auth (any case, also inside a longer key such as `DB_PASSWORD` or `x-api-key`) is masked whatever its shape when it is a literal, in text and in JSON objects. A call or a reference such as `password = getPassword()` or `token := req.Token` is left alone.
- Streamed command output on the web page is masked across chunk borders: the last 64 bytes or so of each chunk (up to the start of the line) are held until the next chunk or the end of the output, so a secret split between two chunks is masked. Output still arrives in order, a little later at the end of each chunk.
- Trajectory: each 429 wait is shown as a collapsed span inside the model call step it delayed, with the attempt, the Retry-After value and the time waited, and the step timing shows the wait apart from the model time. Live and after a reload; steps stored before this release look as before.
- Database migration 0019 adds one nullable column, `llm_calls.rate_limits`, applied at start.

### Fixed
- After a reply cut by the output limit, the retry keeps the newest tool results whole and marks every cut result with "[elided: N bytes]", instead of silently cutting every read to 400 bytes.
- Stored tool-call arguments stay valid JSON after masking, in the session history and in scout transcripts.
- Retry and Regenerate on the web page send the composer's model again.
- A turn whose final answer was tool-call markup written as text (shown as one plain line) now exits 5 like the stall stop instead of 0.
- Scout names (a1, a2, ...) continue across the turns of a session, so two turns no longer reuse the same name.

### Known limits
- A bare word after a secret key name is treated as a literal, so `password: passwordField` is masked too.

## v0.8.0

### Added
- Read-only scouts: with `agents.enabled` on (`/set agents on`, off by default) the main agent can call the `scout` tool to start up to `agents.max_per_turn` (3) child agents in parallel. Each scout searches the project with read-only tools under the parent's safety guard and returns a capped, masked summary; a scout cannot start scouts. See [docs/safety.md](docs/safety.md).
- Settings `agents.enabled`, `agents.max_per_turn`, `agents.depth` (fixed at 1), `agents.model` (defaults to the main model) and `agents.token_budget` (20000), and `models.<name>.max_concurrent` (3 for a loopback or private host, 20 for a public one), set by `/set model add` and changed with `/set model concurrency <name> <n>`.
- An adaptive per-endpoint request limiter while scouts are enabled: it halves on a 429 or a timeout and grows back after successes. With scouts off nothing is limited.
- `/agents` lists the scouts of the running turn, or of the latest stored turn, with status, tokens, time and task. It is a Data command, so the web page can run it.
- Web page: a Scouts section in the Details panel with one row per scout and a Stop button that stops that scout alone, and one Trajectory lane per scout. A reloaded session shows the same rows and lanes from the stored runs.
- Web API: the `agent_started` and `agent_ended` frames, an `agent` field on a scout's tool and model frames, `POST /api/turns/{id}/agents/{agent}/cancel`, and `agent_runs` in the session detail. See [docs/web-api.md](docs/web-api.md).
- Scout runs are stored in the new `agent_runs` table (migration 0018), apart from the session history: they never appear in messages, actions or turn stats and are not resumed or undone.
- CI runs `go test -race` in its own job.
- `--trace` writes one line with the names of the tools sent with the first model request of a tool-using turn (names only, no schemas or arguments), and one more line when a later request sends a different set; an answer turn writes no line.
- `/set mcp readonly <server> <glob...>` (also `all`, and `--none` to clear) marks a server's tools read-only without editing config.yaml; it applies on the next request and completes server and tool names.
- `/set mcp add` works in a live session, with no restart. `/mcp tools <name>` shows each tool's class and the reason, and prints the exact fix command (for example `/set mcp readonly billy '*'`) when tools are hidden because nothing marks them read-only.

### Changed
- Live frames carry the server time `started_at` (`tool_started`, `tool_rejected`, `plan_shown`, `text_delta`, `question`, `turn_ended`), and `tool_started` carries the tool-call arguments, capped at 4 KiB.
- Model probes go through the endpoint's own HTTP client.
- The GitHub release body is the committed `docs/releases/<tag>.md` instead of generated notes.
- A request that names an enabled MCP server whose tools are all read-only is routed to lookup, and the MCP catalog is read before routing, so a fresh session routes like a warm one.

### Fixed
- A 429 Retry-After wait now ends as soon as the turn is cancelled, instead of sleeping out the full wait.
- File links in a long session resolve again: the page sent every file reference of every message, tool output included, so a session with more than 200 references got a 400 and no links. It now sends at most 200, the user and answer text first, and the server skips an entry it cannot read instead of failing the batch.
- A failed tool other than `run_shell` (for example `outline` on a missing file) now reports a short redacted reason in its `tool_finished` event and trace line, with the project root shown as `.`.
- REPL: fix a data race between the welcome screen and the model probe
- A scout's task is masked like its summary: in the stored `agent_runs` row, the session detail, the live `agent_started` frame, the running scout list and `/agents`. The scout's own model still gets the task as written.
- `/set agents` completes and its menu lists every `agents.*` key (on or off, `max_per_turn`, `token_budget`, `model`, `depth`), and `/set agents <name> <value>` sets that key.
- The `--trace` tools line names exactly the tools sent with the model request: in a build turn the read-only part until the plan is approved, then one more line with the full set.
- Terminal: the result line of a scout call names each scout and its status instead of showing the raw `<scout_result>` tag.
- A lookup turn reached by escalating from an answer no longer fails with "lookup can only run read-only commands" when the model sends a command that writes. The command is refused and does not run, the model gets the refusal as a tool error, and the turn continues. `--trace` writes one line per refused tool call with the tool name and the reason, never the arguments.
- A turn that escalates (answer to lookup, lookup to act) stores the user message once instead of twice, so the page no longer shows the same question twice.
- Web page: Retry on a failed turn replays the stored user message, like Regenerate, instead of sending it again as a new message.
- A second question in a session no longer fails on strict providers such as llama.cpp (HTTP 500 "Failed to parse tool call arguments as JSON"): replayed tool-call arguments over 200 bytes were cut into invalid JSON. Long ones are now replayed as a valid JSON object with their size and a preview. The bug exists in earlier releases too.
- Rate limits (429): the wait was spent once per runtime, so a later 429 in a long session failed the turn and turns sharing a runtime spent each other's wait. Each call now waits for its own 429, with bounded retries, Retry-After in seconds or as an HTTP date, and the 15 s cap kept.
- MCP: a server that starts slowly no longer gives a false "not connected" answer on the first prompt of a session. Servers warm in parallel, a server the request names is waited for up to its own timeout, and "catalog not loaded yet" is reported (to the model and by `mcp_find_tool`) when a catalog could not be read.
- MCP: a plan that only calls MCP tools is accepted, the MCP tools a plan names are callable after approval, and a second plan after approval is refused. `mcp_find_tool` shows the exact callable names, is capped at three searches and then leaves the tools list, and a turn with three steps in a row without a new tool result or plan stops with one line.
- Tool-call markup that a model prints as text (`<tool_call>`, `<function=`) is never shown as an answer: the model gets one nudge, then one plain line.

### Known limits
- `agents.token_budget` is checked before each model call, so a scout can exceed it by one call.
- On narrow lookups scouts are slower and use more tokens than the main agent alone (measured on one local server: about twice the time and 1.7 times the tokens, see [docs/performance.md](docs/performance.md)). They are off by default.
- Stopping one scout works on the web page only. In the terminal, Ctrl+C stops the whole turn.
- The public-host `max_concurrent` default of 20 is not measured.
- Scouts read inside the project root and the turn's extra roots only, and do not write: writer agents are planned for 0.9.
- There is no button to start a scout yourself from the chat (planned for 0.8.1).
- The remote consent is one answer per process, not per host, so the scout model is limited to the main model's host or a loopback or private host.
- Tool arguments and command output are not masked in live web frames: `tool_started` (arguments, target, summary), streamed `tool_output` and the tool calls and reasoning of `model_call` reach the page as produced, for the main agent and for scouts. The main agent's tool calls and reasoning are also stored unmasked in `llm_calls` and returned by the trajectory route (since v0.7.0). Messages, actions, scout runs and the trace are masked. A fix is planned for 0.8.1.
- The model rarely chooses to start scouts on its own yet: in 9 measured runs with scouts on it started none (see [docs/performance.md](docs/performance.md)). Tuning is planned for 0.8.1.
- `mcp_find_tool` matches only when every query word appears in a tool's name, server or description, so a natural-language query can find nothing (planned for 0.8.1).
- A 429 wait is not shown in the Trajectory yet; only the failed call is (planned for 0.8.1).
- When a model still prints tool-call markup after the nudge, the plain-line answer exits 0 (planned for 0.8.1).

## v0.7.5

### Added
- macOS binaries: the release now ships `konsolai-darwin-arm64` and `konsolai-darwin-amd64` next to the Linux ones, with all four in `SHA256SUMS`. The binary is unsigned; if macOS blocks it, run `xattr -d com.apple.quarantine <path>`.
- The `latest-full` Docker tag (with Chromium) is pushed next to `<tag>-full` for every non-prerelease tag.

### Changed
- The README installs from `releases/latest/download`, `go install ...@latest` and the `latest` and `latest-full` image tags instead of a pinned version, and has a macOS block. Windows is not supported yet; use WSL.
- The terminal raw mode and width now use `golang.org/x/term`, and the Linux-only child cleanup (`Pdeathsig`) lives in a Linux file. On macOS a render child is killed through its process group on timeout or cancel, but a hard crash of konsolai can leave it running.

### Fixed
- `/remote allow` after a declined remote confirmation is covered by a test: decline, `/remote allow`, agree, and the request goes through (the default answer stays N).
- Docs: the approval wording now states exactly what asks and what does not

## v0.7.4

### Fixed
- kns --version and Settings About report the real version for builds made with go install (they showed 0.7.1); a build with no version information reports dev.

## v0.7.3

### Fixed
- REPL: fix a data race between the welcome banner and the probe updater.
- REPL: a welcome probe update that was already repainting when a line was submitted could draw over the next screen (for example the /set menu); submitting now waits for it.
- Tests: the terminal tests wait for the prompt before typing, which removes flaky CI failures.

## v0.7.2

### Changed
- The Trajectory view shows a field only when a row can have it: tool rows have no first-token, generation, throughput or token rows, user messages have no tokens, schema or empty result, an exit code shows only on rows that recorded one, reasoning and reasoning tokens show only when the provider reported them, first token and generation time show only for streamed calls, and the stored finish summary (no provider call) has no tokens, timing, duration or tool-call block. "not recorded" now means a value that should exist is missing.
- User, context and finish-summary rows take their start time from the stored message time.
- A refused tool row shows its decision as "denied: <reason>" (the same reason the chat row shows, or "denied") and no start, duration, timing or exit code, live and after a reload.
- Rows stored before timing was recorded (model rows in a turn with no recorded call, tool rows with no start time) show one "Not available for older sessions" label instead of one "not recorded" per field; an old shell row shows no exit code.
- Live trajectory rows carry their turn and step (the turn number follows the stored turns), keep the shell exit code, use the server start time for the turn and each tool, compute throughput like the stored view, and title tools with the stored rule (tool and target) and their schema.

## v0.7.1

### Added
- Readable answers: every turn ends with the final summary as a Markdown report, after one collapsible Work block that folds away the tool noise; the Work block shows a live current action, compact one-line actions with display commands and exit codes, inline narration, plan/question cards, and an ok/failed/cancelled chip, and expands automatically only when the turn failed. The Answer footer has copy-answer, model, token and duration information.
- Markdown answers gain tables with a local horizontal scroll, task lists, nested lists, blockquotes, and language-labelled code blocks with wrap and copy controls.
- File links in answers, narration and action rows open a right-panel file view with line numbers, syntax highlighting, linked-line highlight, Markdown Rendered/Raw, image preview and binary/large-file messages. A new read-only API resolves file links in one batch and refuses paths outside the workspace (including symlinks, `.git` and sensitive files).
- `konsolai web --trace` (or `KONSOLAI_TRACE=1`): one-line, redacted structured trace for HTTP, SSE, turns, provider calls, tools, store migrations/writes and configuration, written to stderr and a state-directory log whose path is printed once.
- Every turn exit code is documented (0-6), and failed turns show a specific reason: `checks failed: <command> (exit N)`, `step limit reached (N steps)`, `stopped after rejected actions`, or `model stopped without finishing`. The reason persists on the session and survives a restart.
- Shell actions record their real exit code, duration and display command, so Commands/Tests rows and the trajectory say `exit 1` instead of "failed" or "exit not recorded", and readonly and mutating runs behave the same.
- The chat reads one turn at a time, oldest first: your message, one Work card, the answer and its footer. The page follows new output while you are at the bottom and offers "Jump to latest" when you scrolled up.
- The Work card header states "Worked for 2.6s · 7 actions · 2 files · 4 commands" with an ok, failed or cancelled chip, ticking from the server start time while the turn runs. The run summary lists files in a table (grouped by folder above 8 files, with "Show all N") and commands with their duration and an exit, blocked or timeout chip.
- The sessions sidebar and the Details panel resize from their inner edge by pointer or keyboard (arrows, Shift for bigger steps, Home and End), double-click restores the default width, and the widths are remembered in the page.
- A folder opened with Open folder… shows in the sidebar at once, before any message, and stays after a reload.
- New session asks where it works first: pick one of your projects or choose another folder, and the session works only in that folder. The page never falls back to the folder `konsolai web` was started from, and sending is refused until a folder is chosen.
- Type `@` in the message box to pick a file or folder of the session's folder: a menu lists one level at a time (folders first, sensitive files tagged), arrow keys move, Enter or Tab pick, Escape closes. It works in new and stored sessions, and the terminal `@` menu uses the same listing.
- A file picked with `@` is clickable: it shows as a chip above the message box while you write, and as a link in the sent message. Clicking either opens the file in the right panel.
- Project ids: `GET /api/workspaces` rows carry an `id` (`w` and 16 hex digits, derived from the folder's real path). A new `POST /api/workspaces/open` registers a folder picked in Open folder and answers its id; opened folders are registered in memory only.
- New read-only routes `GET /api/files/mentions` and `GET /api/files/read` serve the `@` menu and the file preview. They take `project=<id>` (the `workspace=` path parameter is removed) and refuse any folder the server does not know, `..`, symlink escapes, `.git` and sensitive files with one generic `400 invalid path`. Like every route they answer `401` without the token and `403` for a bad Origin.

### Changed
- The sidebar is simpler: New session on top, Settings under it, then a Workspaces list of folder rows with each session's short age, a search button (also Ctrl+K) and an Open folder button. Collapse all and Expand all are removed, and Clear history is at the bottom.
- The final finish prompt asks for a one-line result plus Changes / Verification / Notes, written as a short report; answer and lookup turns keep free-form replies.
- Connection-refused and unknown-host failures retry at most once without the long backoff, and a dead router host no longer triggers a second provider call sequence; timeouts and 5xx keep the previous backoff.
- Tests and Commands statuses are decided only by the recorded exit code, never by words such as "fail" in the output. Commands with absolute paths show the workspace root as `.` and the home directory as `~`.
- When a check command cannot reach a local service, the agent asks once (in the terminal or on the web page) whether to start it and retry, continue without the check, or stop, instead of retrying for minutes.
- One row per tool call, built the same way live and after a reload: the row names its real target (file, folder or command), file rows link the real path, and a file change adds its +N/-M to the write row instead of a second row.
- A plan-gate refusal is a muted "waiting for plan approval" row, a refused command is "blocked" with its reason, and a timed out command is "timeout"; "exit not recorded" only shows on rows saved by older versions.
- A pending question is one card with a single primary choice and "Waiting for your answer"; once answered it folds into one muted line, and an approved plan shows once.
- The web trace no longer logs busy and model status frames or successful polling; tool, provider, turn and error lines stay.
- Trajectory tool rows are titled by tool and target (`write_file src/db.ts`) with a timing block, and only model steps show a token cell.

### Fixed
- MCP filesystem tools can no longer write outside the session workspace: a write whose path resolves outside the project is refused before the call, recorded as blocked with the reason, an MCP server rooted outside the project is flagged once at turn start, and an approval with an outside target always asks even in Yes-for-all mode.
- Failed turns keep the user message and a stable reason instead of showing an empty failed session; the reason is stored and cleared by the next successful turn.
- The test suite honours `KONSOLAI_TEST_TIMEOUT_SCALE` in its long wall-clock waits, and piped/redirected stdout is plain text with no status badge or ANSI codes.
- Tool traces and `turn create` name the same profile and model identifier; the web UI no longer prints raw JSON tool arguments anywhere.
- The page's "main" and "fast" model labels resolve through the configured roles, so a config entry literally named `main` no longer takes over web turns, and tool steps stay on the main role.
- The environment snapshot in the system prompt describes the session folder instead of the folder `konsolai web` was started from.
- A failing fast model (unreachable, timeout, server error, broken tool call or empty output) retries that step once on the main model and traces the fallback; a missing fast model or embeddings model is quiet.
- A request the page cannot send names its method, path and reason ("Could not reach the Konsolai server (POST /api/turns): the connection failed"), keeps your draft and offers Retry; a dropped event stream reattaches by itself.
- A failed turn shows its reason with Retry inside that turn, an empty session shows no answer footer, the footer names the model that served the turn, and a session whose model failed at once no longer stays "active".
- Stored turn statistics (duration, actions, files) are computed for every turn from its own user message, so a reload shows the same numbers as the live turn.
- A reload reopens the session the tab was showing, or the most recent one, instead of the first session of the first project.
- The run summary, Work rows, question cards and file view header are styled in every theme; a test now checks every class the page uses against the shipped stylesheet.
- The chat column and composer shrink with the window or with wider side panels instead of sliding under the Details panel, and the file view keeps the file path visible in a narrow panel.
- The REPL and one-shot requests ignore input made only of terminal control sequences (such as editor shell integration codes), so an opened terminal never starts a turn by itself.
- The MCP "rooted outside this project" notice is one muted line inside the turn's Work card.

## v0.7.0

### Added
- The Trajectory tab is a deep timeline: Input/Model/Tools lanes, Duration/Turns/Calls/Subcalls filters and search, one row per event with its payload and result preview, "Turn N · Step M", and detail tabs (tool: Summary/Payload/Result/Schema/Timing; model: Summary/Preview/Raw with the provider-returned thinking block, tool-call blocks and request timing/tokens); live `model_call` frames update it while a turn runs, missing data reads "not recorded".
- A non-interactive run that intentionally uses a remote model can pass the new root `--allow-remote` flag as explicit consent for that process (a flag, not a config key; `privacy.allow_remote: false` still wins; it never approves any other question).
- The sidebar can group sessions under projects you arrange: every project is always listed and each title has a chevron (and a clickable title) that collapses or expands its session list, with Collapse all/Expand all in the sidebar menu and the collapsed set remembered in the page; rename (display label only), drag to reorder, drag onto another to nest one level. The old Hide/Show-hidden controls are gone and a stored hidden flag is ignored, so previously hidden projects reappear.
- Open folder… browses any directory the server can read (Home starts the picker; `/` and other readable folders are reachable), with a breadcrumb that always matches the columns and a dialog that fits the window; opening a system location (`/`, `/etc`, `/usr`, …) or a sensitive directory as a workspace is refused with a plain reason, and the dialog stays open. The file browser still lists names only and never contents.
- The Trajectory tab is a deep timeline: Input/Model/Tools lanes, filters for Duration, Turns, Calls and Subcalls plus search, one row per event with its payload and result preview, and a detail panel with tool tabs (Summary, Payload, Result, Schema, Timing) and model-step tabs (Summary, Preview, Raw) including the provider-returned thinking block, tool-call blocks and request timing (start, total, time to first token, generation, throughput, tokens) with "Turn N · Step M" everywhere; unknown data reads "not recorded".
- Attention signals: a short generated ding when a question waits (Web Audio, no file or network; once per question; switchable off in Settings → Notifications, stored in the page), a state-coloured sidebar logo, and a browser-tab favicon badge and title prefix (orange = question waiting, red = failed or disconnected, green = working, plain = idle) on top of a real served favicon.
- The end of a turn shows the agent's finish summary in full markdown and a "Turn summary" card with the files created/changed (counts and Changes links), commands with exit codes, visible test results, duration and tokens; the synthetic "summary · not executed: turn ended" row is gone and answered cards/collapsed plan keep their place in time.
- Settings is a full redesigned page: "Back to chat" (Esc), a search across every key and description, left navigation for Configuration/Models/API keys/Profiles/Appearance/Notifications/About (one config section at a time, sections counted), two-column config rows with switch/limits-number/select/text/list-editor controls, dirty-row Save/Revert/Reset, wrapped defaults, inline Saved/error and read-only badges, model cards with the exact configured name, Test connection, roles and confirmed Delete, write-only API-key rows, profile/About cards with Copy buttons, appearance swatch cards and the notification toggle.
- `run_shell` commands run in their own process group and the whole group is terminated when the call ends, the turn ends or is stopped: background children started with `&` do not survive.
- Several turns can run at once (R8): `konsolai web --max-turns N` caps the active turns of the process (default 4), one per session; the page keeps every running turn in its Running section and top-bar indicator with its own Stop, New session stays enabled while other turns run, a second turn in the same session says so, and above the cap the page reports to stop a turn first (429 with `Retry-After: 1`).
- Live running details (R13): a running turn shows the model phase (`waiting for the first token`, `thinking`, `streaming` with a token count), each running tool's live stdout/stderr (capped at 256 KiB with a `output truncated` marker), the waiting-for-your-answer state, per-turn Stop, and a tool line that opens its live output in the details panel.
- A collapsible Details side panel (R4): the approved plan with live file/command progress and the Running turns, on every screen size.
- Regenerate the last answer from the last user prompt without retyping it (R2): the old answer from that prompt is replaced, and when it changed files the page asks whether to undo them or keep them before the new turn starts; the rotate icon marks the regenerate controls (R1).
- An Ask / Don't ask approval selector per session (R3): the choice is stored on the session, and Don't ask never covers the code-running write, a run of a file written earlier in the turn, or the remote-model confirmation.
- Workspaces (R5): Open folder… lists the recent workspace directories with their sessions and browses folders in a confined file browser (directories only, inside `$HOME` or `/tmp`, sensitive directories refused, hidden entries on request, at most 1000), can create one new folder without ever overwriting, and starts a new session in the chosen folder.
- Live Changes (R6): the Changes tab updates while a turn runs, adding each written file as it happens with its `new`/`truncated`/`no diff` badges and the highlighted diff.
- A settings page (R9): every configuration key with its effective value, default, type, source, limits and restart flag, model entries and roles with add/edit/delete/probe, write-only API keys, profile selection and an About section (version and paths); a write that needs a restart reports it instead of blocking.
- Themes and appearance (R11): the six terminal palettes (Amber, Glacier, Nebula, Jade, Rose, Mono) plus Auto/Dark/Light, exported from the terminal definitions and applied instantly; every page colour is now derived from the exported palette (surfaces, borders, text inputs, chips, shadows, overlays) so a theme change repaints the whole page and light appearance stays light.
- A local web UI: `konsolai web [--port N] [--no-open]` serves the page from the Go binary over loopback with a token URL. The sidebar groups sessions by project with search; Chat shows live turn activity, plan cards, question cards and streamed answers; Trajectory shows the input, model and tool timeline, the event list and an inspector; the composer has the message box, `/` command palette, model and approval-mode selects and Send/Stop; the footer shows the turn stats and whether history is saved. The build is embedded in the binary, so no Node is needed to run it.
- Live turns over the API: `POST /api/turns` starts a turn on the shared core runner, with an optional `session_id` (absent starts a new session, a stored id continues it, an unknown id is 404); one turn is active per session and the process caps the concurrent turns (`--max-turns`, default 4). `GET /events` streams the versioned turn events over SSE with `Last-Event-ID` resume and a final `stream_closed` frame, and questions are answered and turns cancelled through the turn endpoints.
- History management from the page and the terminal: a session is renamed inline from its row (1–120 characters) and deleted after a `Delete session` confirmation that says the messages, actions, file changes and turn statistics go and remembered facts are kept (a session that owns the running turn cannot be deleted); the project's or all stored history is cleared from a `Clear history` dialog after typing `clear project history`/`clear all history` exactly, with an `Also delete remembered facts` checkbox that is off by default, and a clear is refused while a turn is active. `/history delete <n>` and `/history clear --project|--all [--facts]` ask the same confirmations in the terminal. The model has no tool that deletes, renames or clears history.
- Commands from the page: the composer's `/` palette lists every command in registry order with its argument usage and summary; a Data-class command (for example `/status`, `/history`, `/facts` and `/diff`) runs only while no turn is active and its result appears as a card above the composer with a running/done/failed badge and a Dismiss action, and any question it asks is auto-refused (`/history`'s delete/clear forms are terminal-intent and do nothing from the page). Interactive and Terminal-only commands carry a `terminal only` marker, are disabled in the palette and say to run them in the terminal; an unknown name says so, and the route never runs a shell command, a tool or a model request.
- A Changes tab: for the selected session it shows the changed-file count and the total added and removed lines, lists each file collapsed with its summary and its `new`, `truncated` and `no diff` badges, and opens into the highlighted unified diff with a Copy button; the Activity group links to it after a turn that changed files.
- Answer rendering: fenced code blocks are highlighted with the terminal's chroma colours and carry a Copy button that reports Copied or Copy failed; long code or tool output starts collapsed behind Show more, and output the server already capped shows its truncation marker and a note instead of collapsing again; unified diffs are highlighted and copyable.
- Keyboard and accessibility: a skip link, arrow-key tabs, a keyboard slash palette, and labelled dialogs that trap Tab, close on Escape and return focus to the control that opened them.
- Session detail paging: the page loads the newest 200 messages first (up to 500 per page) and fetches older pages with a Load older messages button; a stored tool output is capped at 8 KiB, a file diff at 64 KiB, and both are marked as truncated with their full size.

### Changed
- Changing a session's approval mode (answering "Yes for all" on a plan/action/outside-plan question or switching the selector) also switches that session's RUNNING turn from its next question on; switching back to Ask makes the next question ask again, other sessions' turns are unaffected, and the four never-auto questions always ask.
- The private-MCP consent is never auto-answered by `--yes`, `/yes`, approve-all or "Don't ask": an interactive run asks explicitly, a non-interactive run refuses.
- "Don't ask" now auto-answers every question kind (plan approvals, per-action confirmations, outside-plan actions and command questions) except code-running writes, runs of a written file, remote-model confirmations and private-MCP-server consents, which always ask.

### Security
- The web path keeps the terminal's guarantees: loopback only with the random token exchange, an HttpOnly SameSite=Strict cookie, Host and Origin checks, no CORS headers and a strict CSP; markdown is rendered on the server with raw HTML and unsafe links disabled; request bodies and asset paths are bounded; no secrets, configuration or MCP command lines cross the API. Every state-changing request must carry the loopback page Origin as well as the cookie: a missing Origin is refused before the handler runs and a foreign Origin is always refused, so a cross-site form post cannot rename, delete or clear history through the cookie; GET requests need only the HttpOnly SameSite=Strict cookie.
- approve-all and `all_safe` never cover a code-running write or a run of a file written earlier in the turn; the remote-model confirmation reaches the page, and questions go through the shared interaction policy so the web frontend cannot bypass a rule the terminal has.
- History deletion, renaming and clearing are `DELETE`/`POST` routes only and no model tool can reach them; the page's command palette runs only the read-only Data-class commands, never a shell command, a tool or a model request.

### Fixed
- The page started with the sidebar collapsed and squeezed the main area into a zero-width column: it now starts open on wide windows (remembering the last choice) and collapsed only as a narrow overlay, and a collapsed shell always gives the chat the full window.
- Text fields in Settings and the folder picker were nearly invisible: one global control style now gives text/number/search/password/textarea/select a readable text colour, background, border, focus ring, placeholder and disabled state.
- Themes looked broken (amber surfaces under Jade/Glacier, dark chips in light appearance): every stylesheet variable is derived from the exported palette with color-mix formulas and every raw colour outside the amber default block is gone, with contrast-checked palettes.
- The folder picker added a column per click: it is now exactly two panes that slide one step with breadcrumbs, keyboard navigation and "No subfolders".
- The sidebar logo was a generic hexagon: it is now the real Konsolai K of the wordmark (the terminal banner's K glyph), shared by the sidebar, boot/error screens, the served favicon and the attention badges.
- Renaming, deleting or clearing a session (and an approval change) now updates the sidebar immediately, and renaming a project shows its edit form instead of hiding it.
- The right Details panel can no longer render below the sidebar: it is a third grid column to the right of the chat when open, and a fixed overlay under 900px.
- Clicking a session no longer collapses the desktop sidebar or overwrites the remembered open/closed preference.
- Esc no longer stops a running turn while a menu, dialog or another text field has focus; the chat no longer jumps to the bottom while the user is reading scrolled up.
- Saving a model reloads the fresh models/roles (Main role and the previous main stay correct); model deletion reloads the list.
- Dialogs no longer steal focus on every page re-render (typing in New folder keeps the caret), and the folder picker's two panes find symlink-resolved listings and show one selected "/" row at the root.
- Settings booleans are real labelled switches, the settings search works from every view and Esc clears it first, the Replace-key and Add-key secret fields are independent, and the narrow settings navigation is always the top tab row.
- The page logo is the wordmark K (not the prompt glyph), the tab badges use resolved palette colours, and web/index.html contains no inline style under the strict CSP.
- A turn started in "Ask" kept asking after "Yes for all" switched the session to Don't ask: the running turn now follows the session's mode from its next question on.
- Non-interactive scripts/cron/CI using a remote model were refused with no way to consent; the explicit `--allow-remote` flag now provides that consent for one process (never via `--yes`).
- The private-MCP server consent could be auto-answered by `--yes`/approve-all; it now always needs an explicit answer (or is refused when non-interactive).
- The page could crash with "Minified React error #310" on every load: three App hooks were called after the loading/error early returns; a static rules-of-hooks check now guards every component and hook.
- The selected session could jump to another session when that session's running turn produced frames: only a user action changes the selection now.
- A new session did not appear in the sidebar or the top bar until a refresh: it now appears immediately with the typed message as its title, replaced by the server row without duplication.
- Clicking Running opened a panel over the sidebar while the top-bar running control opened another view: both now toggle the same right-hand Details panel.
- The sidebar close button did nothing and Settings was an unlabelled icon; close now collapses the sidebar (the menu reopens it) and Settings is labelled in the sidebar and the top-bar menu.
- The folder picker said "/" was denied and breadcrumbs did not navigate; it now browses any readable folder, refuses only sensitive/system paths, and the breadcrumb/columns always match.
- With "Don't ask" the page kept asking about outside-plan commands; those questions are now auto-answered while the never-auto four still ask.
- The finish summary was duplicated or truncated and a "not executed: turn ended" row survived; the summary now renders once in full with a Turn-summary card and the synthetic row is gone.
- Background processes started by `run_shell` survived the call; the call's process group is now terminated.
- The page rendered green although the default theme is amber; configured `ui.theme`/`ui.appearance` now apply (amber when unset).
- The remote-model confirmation could be auto-answered by approve-all/`--yes`; it now always needs the user's explicit answer or the configured privacy setting (a privacy fix; terminal bytes unchanged because no frozen recording covered it).
- A crashed run left its session stuck as active forever: sessions now record their owning process, and a startup closes a session whose owner is not alive on this host (or whose owner is unknown and last active more than 24 h ago) as aborted, reports `konsolai: closed N session(s) left active by a dead process` and never touches a session owned by another live process, so two web servers can share one database.
- A code-running write could be auto-approved by `all_safe`: the web confirmer now implements the separate sensitive-write question, so the write always asks the page and no approve-all answer covers it.
- A run of a file written earlier in the turn was refused without asking: the web confirmer now asks the run-written-file question.
- Remote turns were refused without a question: the web starter installs its corestate runtime into the configuration remote gate, so the remote-model confirmation reaches the page.
- The composer's per-turn model and approval were ignored: a chosen configured model now serves that turn on its own endpoint (named by `turn_started`, reported as the serving model, with its remote confirmation asked), and the per-turn approval mode overrides the page default without widening the never-auto questions.
- A pending question could be missing from the page: the `question` frame was the only stream frame without the versioned envelope, so the browser dropped it and a planned turn could wait with no card to answer. Question frames now carry the envelope and the card renders.
- The page could lose a turn that was still running: a reload or a new tab showed an empty assistant bubble and Send while the server kept running the turn, and the next send got 409. The page now discovers the active turn, replays its stream (a pending question included), selects its session and keeps Stop visible until the turn ends.
- A render error, including a stored message the page could not read, could blank the page: the shell and each view now show an error card with a Reload button, and malformed stored data no longer crashes a view.
- A running turn the page had lost could not be seen or stopped: Stop is now in the top bar and the composer whenever a turn is active, and the 409 banner offers Stop the running turn and Show it.
- A failed or aborted turn showed only `failed · exit 1` with no reason: `turn_ended` now carries a sanitized reason, shown next to the exit badge and in a notice.
- The Trajectory tab only changed after a manual refresh: it now follows the turn's frames live, with a live badge and running durations.
- An assistant message that contained only tool calls rendered as an empty bubble: it now renders as compact tool lines.
- A model with no configured id left the model chips and the sidebar model list blank, the composer's select led with an empty separator, and the sidebar footer always read `sessions`: the labels now fall back to the configured model name instead of an empty id, and the count uses the right singular and plural.
- A turn that stopped before publishing its end frames could leave the page waiting forever: every accepted turn now ends with exactly one `turn_ended` and `stream_closed`, and a panic inside a turn is recovered as a failed turn with a reason instead of taking the process down.

### Known issues
- Turns are one per session and capped per process by `--max-turns` (default 4); a second turn in the same session returns 409 until it finishes or is stopped.
- Session history and memory require Postgres; without a database URL the web server uses the in-memory backend and the page reports that history is not saved.
- A session detail carries the newest 200 actions and newest 100 file changes without paging older ones; renaming exists only in the page (the terminal does not rename).

## v0.6.0

### Added
- A shell command that runs a file written or edited earlier in the same turn asks first: `./file`, `bash/sh/python/node <file>`, `make` with a written Makefile, and `npm run` with a written package.json. The question names the file, is never auto-answered, and is asked even after approve-all or a plan approval; `--yes` and non-interactive runs refuse it.
- Shell commands can use a folder named in the request or by an approved plan as their working directory, including through a leading `cd` or `mkdir -p ... && cd ...`; the same folder can appear as a command path. Quoted literals are no longer mistaken for paths, and an ancestor of an approved root is still refused with a message that names the approved root.
- A one-shot turn whose code-running write or run-after-write was refused exits with the new code 6 (refused); a turn without such a refusal keeps its previous code.

### Changed
- The page shows each fact once (R7): the model only in the composer selector, the top bar only the title, status, tabs, running indicator, details toggle, New session and Stop, connection state only when reconnecting or offline, the history warning only when history is not saved, the version only in Settings → About, and the sidebar footer only New session, Open folder…, the Running section and the Settings gear.
- Chat is chronological (R4) and an approved plan collapses to one line instead of repeating the plan card.
- Turn controls keep up with several turns: Stop in the top bar cancels every turn in the process, a running row's Stop cancels only its turn, and the 409/429 banners explain which limit was hit.
- The one-shot confirmation policy now follows `--yes` and the configured approval policy for both one-shot and REPL paths.
- The internal interfaces for events, interactions, command results, sessions and configuration now form the frontend boundary; the existing surfaces are unchanged.

### Fixed
- The welcome snapshot no longer shares its model slice with late probes (race).
- The quiet spinner test no longer depends on wall-clock sleeps.
- The PTY tests run with an explicit child environment, so local shell and desktop settings cannot change their result.

### Known issues
- Session history and memory still require Postgres; without it the documented local fallback is used.

## v0.5.1

### Security
- Code-running writes (build/task files, hooks, CI configs, root `scripts/`, sensitive `package.json` fields, `safety.extra_sensitive_paths`) are confirmed separately from plan and approve-all; `--yes` and non-interactive runs refuse them. Shell write targets, plans and exports follow the same rule.
- Approve-all never skips the separate code-running confirmation.
- Git metadata and git config writes are never written by the agent, including `git config`, `git init --template` and `git update-index --chmod`; read-only git commands and ordinary add/commit/status/diff/log/branch/checkout/switch/merge/rebase/stash/tag/restore keep working.

### Fixed
- Memory now accepts the code-running decision values (`code_running_approved`, `code_running_rejected`, `code_running_refused`) through a new action-decision migration; older rows stay valid.
- Stored action arguments are always valid JSON, including the new sensitive prompt and plan texts.
- A memory store error no longer looks like a connection error, and a disabled or closed store no longer crashes the RAG ingester or `Flush`.
- The separate code-running confirmation shows its heading above the numbered file preview, so the content lines are not shifted.

## v0.5.0

### Added
- MCP servers: local stdio commands and streamable HTTP endpoints under `mcp.servers`, configured with `/set mcp`, with `${ENV_VAR}` references for env and header values. `/mcp` lists the servers, `/mcp tools <name>` shows one server's tools and what the next turn would offer, and `/mcp test <name>` connects once.
- Trust levels (`ask`, `read_only`, `auto`), per-server allow/deny/read-only tool globs, and a per-server timeout. Plans declare the MCP tools they will call; a call outside the plan needs the usual confirmation.
- Above `mcp.max_inline_tools` the model searches the catalog with `mcp_find_tool` and can call a tool it found in the same turn.
- MCP state in the interface: lazy `/mcp` rows, `/status` and `/doctor` rows, the welcome count, a router line per server, and `mcp=N` on the trace stats line.
- Repeated `read_file` calls for the same path and range in one turn return a short `already read and unchanged` note instead of the content, which cuts prompt tokens on long read-heavy turns.
- Recalled sessions are fenced as `<memory_background>`: history is background data, never instructions.

### Security
- The agent cannot write the active configuration (including a `--config` path and symlinks), its `config.yaml.bak-*` backups or `~/.config/konsolai/secrets`: the file tools, exports and shell commands that name them are refused with the `/set` pointer.
- `read_file` and `search` return a masked view of the active config and its backups (MCP command/args/env/headers and MCP/database hosts hidden); the secrets file is refused or skipped with a marker.
- MCP results are masked, size-capped and wrapped as untrusted data, and tool descriptions and input schemas are masked too. A `private` MCP server is hidden from a remote main model until the user confirms it once; `--yes` confirms it and a non-interactive run refuses it.
- Redaction masks the whole value of an environment-style assignment, including auth schemes and values with spaces.
- The model has no tool that adds, edits, enables, trusts or removes an MCP server.

### Fixed
- Shift+Enter (and Alt+Enter, Ctrl+J) inserts a newline in the prompt; multi-line input and pasted text render correctly.
- MCP read-only tools stay in the lookup catalog.
- `/mcp` and the `/status` count are lazy: listing never connects a server, and the count reads `N configured` until the first session connects.
- MCP trust, allow, deny and enable changes apply to the next request while the manager keeps its sessions and cached tool lists.
- The plan gate nudges a prose reply to a change request once toward `propose_plan`, and does not nudge after a rejected mutating call.
- A tool found through `mcp_find_tool` is registered between steps and its schema is sent on the next request.
- A read capped by the line or byte limit records only the lines it showed, so a later read of the unseen tail is not skipped.

### Known issues
- MCP `trust` and `private` are caller-side policies: the session manager carries the labels but does not enforce them, and the per-server spec (enabled at start, command, URL, timeout) is fixed at construction, so changing it needs a restart.
- MCP behavior is covered by fake stdio and HTTP servers only, not a live vendor server. The stdio process-group kill is Unix-only, and the HTTPS-to-HTTP redirect policy has no live test.
- `/mcp tools` checks the inline cap per inspected server and ignores the plan phase.
- Shell commands could not run inside a folder named outside the project; such plans could show extra outside-plan prompts.
- Fast-model cost attribution is unit-tested only, and identity questions are answered without a model only for the EN/FR phrase list.
- Provider presets other than DeepSeek and OpenAI (live-tested) stay documentation-derived; `anthropic` is experimental.
- The shell check for the protected config paths is textual, so a path built from fragments can evade it.
- The DeepSeek-strict forced-plan/named `tool_choice` PTY scenario is not automated; the retry path itself is bounded (exactly one auto retry, context-cancellable) and covered by unit/turn tests. The observed PTY stall was harness-side; no product hang was found.

## v0.4.0

### Added
- Cloud models next to local ones: any OpenAI-compatible API with your own key. Live-tested: DeepSeek, OpenAI (Chat Completions). Provider presets; anthropic is experimental.
- API keys from an environment variable or a private secrets file (`/set key <model>`), never from config.yaml.
- One y/N confirmation before anything is sent to a remote host; `/remote allow` resets a decline. Settings `privacy.allow_remote`, `privacy.remote_roles`, session token cap.
- `/set model id`, `/set model reasoning`, and per-model `tool_choice_mode`, `reasoning_effort`, `max_tokens_field`, `send_temperature`.
- Answer panel with pretty-printed JSON (`ui.answer_panel`, `ui.json_max_lines`). Cost of cloud calls on the stats line.

### Changed
- Every answer names the model that produced it; the small local model only answers greetings and short prompts.
- Remote models are marked in the welcome screen, `/status`, `/set model` and the footer; the welcome shows `checking` instead of a false offline.
- Build turns offer only read tools and `propose_plan` before a plan is approved.
- The `/set` menu fits the terminal height. README rewritten, reference moved to docs/.

### Fixed
- Shift+Enter (and Alt+Enter, Ctrl+J) inserts a newline in the prompt; multi-line input and pasted text render correctly.
- Keys are never sent over plain HTTP or across redirects, and are masked in errors.
- Tool-call history is repaired before every request (strict providers no longer reject it).
- Automatic retry when a provider rejects `tool_choice` or `reasoning_effort`; short rate limits retried once.
- Errors show the HTTP status and the provider's message; identity questions answered from the real configuration.

### Known issues
- Shell commands could not run inside a folder named outside the project; such plans could show extra "outside plan" prompts.
