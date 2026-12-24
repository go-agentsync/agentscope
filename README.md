# agentscope

[![ci](https://github.com/go-agentsync/agentscope/actions/workflows/ci.yml/badge.svg)](https://github.com/go-agentsync/agentscope/actions/workflows/ci.yml)
[![License: BSD-3-Clause](https://img.shields.io/badge/License-BSD--3--Clause-blue.svg)](LICENSE)

A live graphical view of the Claude Code agent network on **this machine**: which
sessions and sub-agents exist, what task each has, which repository each holds,
and the messages between them. Built for the "about 25 sessions at once" case that
[`agentsync`](https://github.com/go-agentsync/agentsync) exists to coordinate, and
where `agentsync claims` can only list leases. Landing page:
<https://go-agentsync.github.io/>.

```
agentscope snapshot            # one snapshot in the terminal
agentscope serve               # the live view on http://127.0.0.1:8765/
```

The view is a graph of session clusters (each with its sub-agents) beside a
repositories cluster, a sessions table and a detail pane. It is not shown here as
a picture: a capture of a live view carries real session ids and lease notes, and
captures never go inside a repository.

## What it reads (read-only) and what it keeps

| Source | What is taken |
|---|---|
| `~/.claude/agentsync/locks/*.lease` | resource, owner session, note, acquired/expires |
| `~/.claude/agentsync/locks/<target>.messages` | `agentsync tell` sender, target, text (truncated), time |
| `~/.claude/agentsync/sessions/<uuid>.json` | **how many** entries and when the last was added; the entries themselves are memory-index text and are decoded into nothing |
| `~/.claude/sessions/<pid>.json` | the **reachable name**: `sessionId`, `name`, `messagingSocketPath` (must still be a socket), `status`. Nothing else |
| `~/.claude/projects/*/<session>.jsonl` | timestamp, cwd, git branch, slug, the session title, PR link, and the *names* of `SendMessage` recipients |
| `~/.claude/projects/*/<session>/subagents/agent-*.meta.json` | agent type, description, spawn depth |
| `~/.claude/projects/**/*.jsonl` (the Quota tab) | per assistant message: timestamp, `message.id`, `message.model`, `usage.output_tokens`, `usage.cache_read_input_tokens`, summed per 10 minutes and model family |
| `aiquota status -o json` (the Quota tab) | the official usage windows: label, percent, reset instant; whether a window is available |
| `~/.claude/projects/**/*.jsonl` (the Guardrails tab) | per tool result a gate refused (an error result whose text starts `<Event>:<Tool> hook error:`): its time and the **gate its first words name**; the text itself is read to tell the gate and never kept |
| `recur --memory <dir> --json` (the Guardrails tab) | per lesson: name, recurrence sentences (truncated), the ledger's decision, text (truncated) and time |

**Privacy.** Only that metadata is extracted. A transcript line is decoded into a
struct that has no field for message content, so a prompt or a response is never
copied into memory, let alone onto the wire or the screen. A test feeds a prompt
and a response through every parser and fails if either shows up in the snapshot.
Nothing leaves the machine: the server binds a loopback address and refuses any
other (below).

Transcripts are untrusted input (they are written by a process that also holds
whatever a web page told it) and are hundreds of megabytes. They are read
**incrementally and bounded**: the first time a file is seen only its last 4 MiB
is read, afterwards only what was appended, from a remembered offset; a line over
1 MiB is skipped and counted; a half-written last line is left for the next pass;
a file that shrank is read again and reported.

## The picture

| | |
|---|---|
| **cluster** | one per session (`<short id> <repo>`), and one "other repositories" for repositories nobody holds |
| **node** | the session's main agent (orange = active, yellow = idle), its sub-agents (**labelled by their task**, the `description` in their meta; coloured by agent type), and **every repository it holds, inside its own cluster**, so who holds what is where it sits. Repository labels are `org/repo`; when that does not fit the ORG is shortened and the repo kept whole |
| **edge** | session to sub-agent (spawn), session to repository (lease), sender to target (`tell`) |
| **table** | session, **model**, repository, task (live lease note, else title, else slug), last activity, #sub-agents |
| **status line** | counts, and the sessions and sub-agents per model family ("models: Sonnet 29 \| Opus 23 \| Haiku 1"): where the token budget goes |
| **detail** | the selection's facts; with nothing selected, the **anomalies** |
| **search** | dims the graph and narrows the table |

**Focus.** With nothing selected only the edges of **active** sessions are drawn,
and dimmed (an expired lease's edge is not drawn at all); tells are always in full,
there are few and each is a message. Select a node and its edges are drawn in full
while the rest stay dimmed; select a session and its whole cluster is in focus.
Edges to **expired** leases are not drawn (the detail pane lists them in full); the
**expired leases** check button, bound to the ViewModel, draws them for a selection.
Select an edge to see it alone in full. Only edges change on a selection: no node
moves.

Repositories nobody holds are **folded by org**: one grey node per org with a count
(`+ go-authn (6)`). Enter, or a second click on it, expands it (`-`); Escape folds
every org again. The expansion is ViewModel state. A session with no live lease is
titled with the repository of its transcript's last cwd, marked `(cwd)` so it is not
mistaken for one it holds. GraphView has no hover events, so the full text of a
node (a sub-agent's whole description, a whole `org/repo`, an org's repositories) is
in the detail pane for the selected node.

Click a node and its table row is selected, and the reverse. Each cluster is sized
by its own members and the graph scrolls (wheel, scrollbar, arrow keys) when they
overflow, so every repository is reachable. Safety bounds on what is drawn: the
newest 64 sessions, 6 sub-agents per session (then a "+N more" node) and 200
repositories (live leases first); the table and the detail pane list everything
and the status line says what the graph left out.

### The whole surface, the panel and the tabs

The canvas is the browser's viewport: its size is the viewport times
`devicePixelRatio`, it is laid out again on every resize (the page has no scrollbars and no
maximum width), and the graph takes every pixel the header and the tab strip leave.
The layout is in logical pixels and the toolkit's metric scale (`SetMetricScale`) is set
to the device pixel ratio, so a 2x screen is drawn at 2x and not stretched. The
graph's clusters flow into as many columns as the width holds; a resize may lay the
graph out again, an edge update never does.

**Rendering is sober.** The canvas is repainted only when something it shows changed,
the user interacted, or the size changed: a snapshot that differs from the last one
only by its clock, its per-pass counters or the instant the usage view was built
repaints nothing (the status line has no clock for that reason), and the Quota
charts are not rebuilt while another tab is shown. While the tab is **hidden**
(`visibilitychange`) nothing is applied or drawn, the newest snapshot is kept and
shown once, in one repaint, when the tab is visible again. The backing store is capped
at **8 million device pixels** (the device pixel ratio is lowered to fit, and
re-fitted when the ratio changes, by a `resolution` media query), and one pixel buffer
and one `ImageData` serve every frame (they are made again only when the size
changes). `agentscopeStats()` in the page console returns the number of redraws and
the wasm heap.

The **sessions table and the details are a side panel docked beside the graph** (a
toolkit `Splitter`, 420 logical pixels by default), **closed by default**. Opening it
shrinks the graph to the width that is left (the graph lays itself out again, with
fewer cluster columns), closing it gives the width back; the panel never covers the
graph. The **Sessions (t)** button, the key `t` (when the search box is not focused)
and the **close button (xmark)** in the panel's top bar run the same ViewModel command
(`TogglePanel`); **Escape** closes it while the focus is in the panel. Selecting a
node does not open it (it would move the node you just clicked); its details are there
when you open the panel. The panel is not shown on the Quota tab.

**Resizing.** Drag the panel's left edge (the cursor becomes a resize cursor): the
graph shrinks as the panel grows. The panel stays between **320 px and 70 %** of the
width and the graph keeps at least 320 px. The width and the **column widths** of the
sessions table (drag a header separator; each column has its own minimum) are
ViewModel state, kept **per viewer in the browser's `localStorage`** (every access in
try/catch; a store that cannot be read leaves the defaults, and what it holds is
clamped).

**Splitting.** Drag the divider between **Sessions** and **Details** (a vertical resize
cursor; the keyboard works on it too) to give either more height. Each pane keeps at
least **120 px** and scrolls its own content; a window resize keeps the ratio and the
minimums. A **double-click** on the divider restores **55 % / 45 %**. The ratio is
ViewModel state, kept per viewer in `localStorage` like the width (a missing or corrupt
value is the default, a number is clamped to 10-90 %). When Sessions is at its minimum the
filter rows leave it so the table keeps the room.

**Filters** above the sessions table, all ViewModel state and combined with AND (and
with the search text): **state** (All / Active / Idle), **last activity** (any, < 10
min, < 1 h, < 6 h, < 24 h), **repository** (a session matches any repository it holds
or sits in), **model** (check boxes of the most used models present, "?" for unknown;
checked ones are OR-ed) and **Clear filters**. The status line says "N of M sessions
shown". The filters narrow the table only: the graph's dimming is a text match (the
search box), which a set of filters cannot express.

### Context pressure

The **Context** column of the sessions table, and the gauges at the top of the Details
pane (the selected session and each of its sub-agents), show how full a context is: the
`input_tokens + cache_read_input_tokens + cache_creation_input_tokens` of the **last API
call** of the transcript (entries of one `message.id` are one call; a synthetic entry
or one with no usage changes nothing), read incrementally and bounded like the rest,
against the compaction window: `autoCompactWindow` of `~/.claude/settings.json`, else
`CLAUDE_CODE_AUTO_COMPACT_WINDOW`, else 1,000,000. The gauge is the toolkit's
`Table.CellBar`, with the number beside it ("212k / 300k"), in five bands: below 40 %
dark green, 40-60 % light green, 60-75 % yellow, 75-90 % orange, 90 % and over red.
Graph nodes carry no tint: `GraphView` has no per-node colour hook.

### Quota

The second tab, **Quota**, has an **account selector** ("All (aggregated)" or one
account; ViewModel state), a span selector (**5 h**, **7 days**, **4 x 7 days**) and,
for the 4 x 7 days span, an output / cache-read selector.

**Accounts.** An account is named by the label aiquota gives it, its plan and a short
hash of its key (`Claude Code (team) #3d3c`); its e-mail and id are never sent to the
browser, drawn or recorded (only a SHA-256 prefix of the id is kept). The accounts
table has a **Plan** column (aiquota's reading; every recorded sample keeps the plan it
had) and a **Rename** button (select a row first): the display name is written by the
`serve` process, atomically with mode 0600, to `<user config dir>/agentscope/accounts.toml`,

```toml
"7567" = "Labo (team)"
```

(the key is the hash shown after `#`; you may edit the file by hand; a missing or
corrupt file means no alias at all). The alias replaces the label everywhere: the
selector, the table, the chart legends and the reset markers. With **`serve --show-org`**
(off by default) the Rename dialog starts with the organisation's name from
`~/.claude.json` as a *suggestion*; nothing is saved until you confirm, and without the
flag no organisation name is read, sent, drawn or logged. The renaming goes over the
same loopback WebSocket as the stream (same-origin only), as the one write the UI makes.

**Account colours.** In the "all accounts" quota view each account's lines and reset
markers are drawn in an automatic colour (by the account's position). The **Colour...**
button (select a row first) opens the toolkit's colour picker; **OK** gives the account
a colour of its own, **Reset** gives the automatic one back, **Cancel** (or Escape)
changes nothing. The choice is written by the `serve` process, atomically with mode
0600, to `<user config dir>/agentscope/account-colors.toml`, the same key as the aliases:

```toml
"7567" = "#12ab34"
```

A colour is exactly `#` and six hexadecimal digits (the picker's alpha is dropped, a
line is always opaque); anything else is refused by the server, and ignored in a file
edited by hand, which is read with the same 64 KiB bound as the aliases and at most 256
entries. A missing or corrupt file means the automatic colours; the colours survive a
restart.

*Official usage* comes from `aiquota status -o json` (run from `PATH`, fixed arguments, no
shell; aiquota already shares one reading between processes and serves stale data when
rate-limited, so agentscope reads it **at most every 5 minutes**), one reading per account
aiquota reports. aiquota keeps only its last reading, so agentscope **records the
history**: append-only JSON lines in `<user config dir>/agentscope/quota.jsonl`
(`--history-dir`), one line per account and reading, rotated to `quota.jsonl.1` past 4 MiB.
Each line carries the account key, label and plan. aiquota's JSON names an account only
by a label (every Claude Code account is "Claude Code"), so the key of a single-account
reading is the account **Claude Code is signed in to**, read from the `oauthAccount` of
`~/.claude.json` just before and after the call; if it changed in between, or cannot be
read, the reading is recorded with **no account**. Rows written before accounts were
recorded have no account either: they are shown as **"unknown account"**, never
assigned, and never counted in the capacity. A window the provider reports as not
available is **listed, never drawn as 0**. A line needs two recorded readings; until
then the page says *recording since <date>*.

*Local consumption* is derived from the transcripts: tokens per model family (Opus, Sonnet,
Haiku, Fable, stacked), **output and cache-read apart** (they differ by three orders of
magnitude, so they are two charts). One API message is split over several transcript
entries that share a `message.id`; within a file the entries are **counted once** (the larger
counts win). The transcripts are read **incrementally**: the scanner remembers each file's
offset and keeps only per-10-minute sums per account, cached in
`<user cache dir>/agentscope/usage.json`, so a restart reads what was appended and not
gigabytes (measured 2026-11-20, load 4: a cold scan of 12.4 GiB / 1470 transcripts takes
26 s; a restart with the cache 46 ms); a transcript untouched for 35 days is not opened.

**How a call is attributed to an account.** The assistant entries of a transcript carry
no account. Claude Code writes a `session-owner` entry (account id, organisation id,
session id; no timestamp) when a session starts or resumes, and the scanner attributes
every assistant entry to the **latest session-owner entry before it in the same file**.
An entry before the first one, or in a file that has none (older Claude Code versions),
**falls back to the stamps timeline** (below): the latest stamp at or before the call.
With no stamp that old either it is **unattributed**: drawn as its own grey layer in the
aggregated charts, counted in the notes, and **never given to a guessed account**. Order:
the session-owner entry, else the stamps, else unattributed. Gaps: a session whose
account changed without Claude Code writing a new session-owner entry is attributed to
the account at its start or last resume; and the transcripts written before Claude Code
recorded the owner, and before the hook below was installed, are unattributed.
`~/.claude.json` holds only the account signed in *now*, and the aiquota stamps carry no
account id, so neither can date an account switch: that is what the hook is for.

**`agentscope stamp`** is a hook verb for Claude Code's `SessionStart` and
`UserPromptSubmit` events. It reads the hook payload on stdin and the signed-in account
from `~/.claude.json`, and appends `{at, session_id, account_hash, label, plan}` to
`<user config dir>/agentscope/accounts.jsonl` **only when the account changed** since the
last line (locked, so ~25 sessions can share the file; rotated to `accounts.jsonl.1` past
256 KiB). It prints nothing on stdout (a hook's stdout reaches the model), makes no
network call, and exits 0 whatever happens (`--verbose` says why on stderr). Wire it in
`~/.claude/settings.json` yourself (agentscope never edits it):

```json
{
  "hooks": {
    "SessionStart": [
      { "hooks": [ { "type": "command", "command": "agentscope stamp" } ] }
    ],
    "UserPromptSubmit": [
      { "hooks": [ { "type": "command", "command": "agentscope stamp" } ] }
    ]
  }
}
```

(use the full path of the binary if `agentscope` is not on the hook's `PATH`).

**Aggregated view.** Each account's 5 h and weekly percentages side by side in a table
with the account-weeks of capacity left, Σ(100 − weekly %)/100, each account's next
weekly reset, and which account is active; accounts with a reading whose reset has
passed, and the unknown account, are listed and not counted. The 5 h and 7 day charts draw
one line per account with its own reset marker; the tokens are summed over accounts
(plus the unattributed layer).

**4 x 7 days.** For one account, four weekly windows aligned on **that account's weekly
reset instant aiquota reports** (not calendar weeks; earlier resets are found by stepping
back 7 days; if aiquota cannot be read the last recorded reset is used and the page says
so): one stacked bar per week, output or cache-read (selectable), four lines of cumulative
consumption over days 0 to 7 of each window on one axis, and the final official weekly
percentage of each week where it was recorded ("not recorded" where it was not). The
current week is marked in progress. In the aggregated view the accounts have different
reset anchors, so it is aligned on **calendar days** (28 days of tokens per day) and each
account's resets, one week apart, are its own marker series on the weekly-percentage chart.

### Diagnostics: the REST budget

The fourth tab, **Diagnostics**, starts with the GitHub REST budget: per token
(shown by a short fingerprint, never its value) and resource, the limit, what
remains, the reset instant, where the reading came from, and whether a
secondary limit answered in the last 15 minutes. Below it, who spent the last
hour (from the call ledger `~/.claude/ghbudget/calls.jsonl`, read up to 1 MiB)
and the spend no ledger line explains, shown as **unattributed**, never as 0.
A row is red under 10 % remaining or after a secondary limit. agentscope reads
and never spends: its only network call is the free `GET /rate_limit`, at most
once a minute, and none when the ledger already holds a reading younger than a
minute. A token file or ledger that cannot be read is "not measured" with its
reason, never a budget of zero.

#### Lease queues

Under the spenders, one row per resource that has a line: the holder of its lease
(a short session id, with the time its lease ends) and the sessions waiting
behind it, in order, with how long each has waited. It reads agentsync's lock
directory (`~/.claude/agentsync/locks`) through agentsync's own `ReadLines`, and
never writes a queue or calls `claim`. A holder that has done nothing for the
idle limit (15 minutes) while someone waits is red. A lock directory that does not
exist yet reads "none yet"; one that cannot be listed is "not measured" with its
reason, never "no one waits"; queue files that cannot be read are counted under the
table whenever there is one.

#### Refusals

The fourth pane, "Refusals (last 2 h)", lists which session was refused by which gate:
one row per session and gate with the count and the time of the last refusal, read from
the transcripts (PreToolUse denials, hook-error tool results and Stop hooks' blocking
errors, a sub-agent's counting for its session). A session refused three times by one gate
within 15 minutes is red ("burst"), and so is one whose last three tool results were
all refusals and which was refused within the last 15 minutes ("stuck"). Selecting a row
shows the gates' own latest words to that session, with the command a gate quotes cut
away, token-shaped strings removed (gitsafe's redaction), the home directory written `~`
and each excerpt capped at 200 characters. Before the first pass over the transcripts the
pane says "not measured", never "none". The `replystamp` count is cross-checked against
that program's own denial log (`<config dir>/fleettools/replystamp/denials.jsonl`); a
disagreement is written under the table, never averaged. The first start after this
version rebuilds the transcript cache (its format changed to remember sessions).

#### Tools

The fifth pane, "Tools (`~/.local/bin`)", judges the Go programs installed there, with
go-fleettools/staletools used as a library (never as a program). Two questions per tool.
Does sum.golang.org confirm the module it was built from (`sumverify`: VERIFIED,
MISMATCH, UNVERIFIED, NOSUM, NOTGO)? And is it behind, on the toolchain it was built
with (only a tool that reads Go source matters there, and only when older than the
toolchain agentscope itself runs on) or on its latest release (`staleness`, from the
module proxy)? **Red**: any MISMATCH or UNVERIFIED (a file that cannot be read is
UNVERIFIED, never green). **Amber**: NOSUM (built from a working tree, nothing to
confirm; the count is written under the table), a toolchain older than the current
one, a release behind. Only the tools that are not green are listed; the counts of all
of them are under the table. The proxy and the checksum database are reached by one
background goroutine every five minutes, never by the UI; a tool whose file did not
change since a final verdict (VERIFIED, NOSUM, NOTGO) is not hashed again, whereas an
UNVERIFIED or MISMATCH one is asked again at each pass. Before the first pass the pane
says "not measured", never "none"; a directory that cannot be scanned is "not measured"
with its reason (without the path).

#### Clones

The sixth pane, "Clones (`~/Documents/VCS/GIT/localhost`)", judges the git clones and
linked worktrees under that root, with go-gitsafe/gitsafe `clonestate` used as a library.
It reads local facts only and never fetches, so "behind" is as of each clone's last
fetch. **Red**: an orphan worktree (its main repository is gone), a remote URL that
carries a credential, or commits that exist only on this disk (ahead of the upstream:
lost with the directory). **Amber**: dirty, behind, stale or unknown, or a branch that
tracks nothing. A scan that could not see everything (a repository past its 10 s
timeout, a link that escapes the root, a failed read, the repository cap reached) is
never better than amber and says why; a root that cannot be scanned is "not measured".
Only the clones that are not green are listed (at most 200, the rest counted);
the counts of all of them are under the table. The scan runs in one background
goroutine every ten minutes, four repositories at a time, never in the UI; the cache
of clonestate answers (for up to fifteen minutes) for a repository whose HEAD, index
and refs did not change, so a tracked file edited in a clean clone shows up within
that time. On the author's workspace (13,737 repositories and worktrees) a cold pass
took 456 s at a machine load of about 70 and allocated 2.1 GB in 10.25 million
allocations (0.15 MB per repository); a pass the cache answers took 35 s and
0.31 GB in 2.5 million allocations. The pane says "reading" until the first pass ends.
Before the first pass the pane says "not measured", never "none".

#### Background tasks

The seventh pane lists the shells and sub-agents each session launched in the
background, for the last 48 hours. It is read from three undocumented Claude Code
internals, and says so under the table: the transcripts (the launch result carries a
`backgroundTaskId` or `agentId`; a `<task-notification>` queue entry carries the
task id, its status and a summary), the task output files
(`/private/tmp/claude-<uid>/<project>/<session>/tasks/<id>.output`), and the session
registry. No process id or exit status is recorded per task, so only **finished,
failed and stopped** are stated by Claude Code; **running** (the output changed
within 30 minutes), **unknown** (the session lives, the output is stale) and
**orphaned** (its session has no live process and no notification came) are
INFERRED. **Red**: a task whose last word is a quota failure (`You've hit your ...
limit`) that nothing resumed within 24 h, a background shell running for over 4 h, a
task an idle session has left with no sign of life for over 1 h, a parked agent
whose notifications ("waiting on its own background work") woke its parent five times
within an hour, each time re-reading the parent's whole context. **Amber**: unknown,
orphaned or failed. Finished and stopped tasks are only counted. A shell's last
output line is shown, redacted and capped; an agent's output file is its transcript,
so only its age is read, and a link there is followed only if it resolves under the
transcript tree (a refusal is counted). Commands and titles are redacted (gitsafe
`redact`) before they are kept or cached. The pane never signals a process. Before
the first pass it says "not measured", never "none", and a registry that cannot be
read makes the pane partial (no task is judged orphaned).

### Guardrails

The third tab, **Guardrails**, answers one question: do the fleet's gates work?

- **Chips.** Untriaged lessons; **leaking gates** (a landed gate with a recurrence dated
  *after the day it landed*; a recurrence on the day itself may be the one that prompted
  the gate, so it is not counted); **silent gates**; refusals this week against last.
- **Recurrences per week** (12 weeks, Monday to Sunday, local time): the dated
  recurrences `recur` found, with those whose year `recur` had to *infer* drawn as their
  own line, so a viewer can tell stated from inferred. Dashed vertical lines mark every
  moment a gate was written into the ledger. Undated recurrences cannot be placed: they are
  counted in the lessons table and named in the notes line.
- **Gate refusals per week, stacked by gate**, from the transcripts, sub-agents included.
  A refusal is attributed to its gate by what its text says (guard-bash, replystamp,
  agentsync gate, recur, mutsweep, modtidy, modelgate, ctxgate, ghbyhand, prbody,
  paritycheck, quotaclaim); the table was built from a week of real refusals, and one no
  rule recognises is counted as **other gate**, never dropped. Only an error result whose
  text *starts* like a refusal counts: a file or a test log that quotes one does not.
- **Lessons table**, one row per lesson, sortable by any column (click a header) and
  filtered by decision: name, recurrences, last recurrence, decision, the gate's text
  (truncated), and **recurrences after the gate** counted from the ledger's `writtenAt`,
  red when above 0: *a gate that leaks is the headline*. Selecting a row lists its
  recurrence sentences, year-inferred ones marked.
- **Silent gate** (amber flag): a landed gate at least 4 weeks old, **whose ledger text
  names a hook the transcripts show** (`replystamp`, `mutsweep -hook`, ...), with no
  refusal from any of them in the last 4 weeks and no recurrence since it landed: either
  obsolete or no longer running. A gate that is a test or a CI step has no refusals to
  count and is never flagged.

Nothing is ever shown as 0 for what could not be read: if `recur` is missing, fails or
prints something that is not its JSON, the chips and the notes say **not measured** and
give the reason; the transcripts' half is measured on its own. `recur` is run at most
every 10 minutes with a 30 second timeout, and its answer is kept between runs.
`--memory-dir DIR` names the memory directory it reads; by default it is the one under
`<claude dir>/projects/*/memory` whose `.recur-ledger.md` was written last.

### Look

The look is the toolkit's **Slate** theme (`toolkit.Slate(brand, dark)`), modelled on
the go-authn account page: a slate-50 page, white cards with a soft border and
shadow, slate-900 ink, and the brand `#0079a8` as the accent (its hover and
brand-ink variants are derived from the brand and match the page's). A header card
holds the Iconoir logo, the name, a **connection chip** and **model-count chips**;
the graph, the sessions table, the details and each chart sit on their own card. Nothing is
drawn by hand in this repository: the cards are `Frame.Card`, the pills `Chip` with
`ChipBrand` / `ChipPlain`, the nodes and clusters `GraphView` with `CornerRadius`.
**The theme is a choice**: the header's **Theme** selector offers System (the default:
`prefers-color-scheme`, read by the wasm host and followed when it changes), Light and
Dark, through the toolkit's `ThemeManager`. The **Language** selector offers Auto
(the browser's `navigator.languages`, negotiated against the catalog), English and
French; the interface's words live in `ui/i18n.go` (a `toolkit.Catalog`, kept
complete by `i18ntest.Check`) and every selector, column title, button, dialog and
chart title follows the language when it changes. Both choices are the owner's: the
server keeps them in `settings.toml`, and a
view that connects later opens in them. Texts built from the data (details, notes,
anomaly messages) are still English; the graph's category palette is the Okabe-Ito order
(colour-vision safe) with its lightness tuned per theme, which keeps the order but
has not been run through a palette validator (none was at hand). The font is the
toolkit's embedded one; it cannot load another.

### Models

The model of a session and of each sub-agent is `message.model` of the **latest
assistant entry** of its transcript (a sub-agent's is in its own
`subagents/agent-<id>.jsonl`; only the tail is read, 4 MiB for a session and 256 KiB
for a sub-agent), so a `/model` change shows up. The table says "Opus 5.5"; the
detail pane has the raw id, and when more than one model was seen inside the
horizon, all of them, newest first. An id that does not match
`claude-(opus|sonnet|haiku|fable)-<major>[-<minor>]` is shown as `?` with the raw
id, and a transcript with no assistant entry as `? (none seen)`: the model is never
guessed. Claude Code's `<synthetic>` placeholder (an error or interruption) is
listed with the models seen but is never the latest. Only the id is decoded from an
entry: it has no field for its content. A sub-agent's model is in its detail (the
graph has no tooltip: GraphView has no hover); colouring nodes by model is not done.

### Anomalies are shown, not hidden

A lease key is whatever a session typed. Those that match a clone
(`~/Documents/VCS/GIT/localhost/<org>-<repo>[-topic]` or
`~/Documents/VCS/GIT/github.com/<org>/<repo>`) or an `org/repo` form are resolved
(`org/repo#topic`, `org/repo:topic` and `org/repo/topic` name the repository).
The rest -- a task note used as the key, a flag (`--note`), a bare name -- are kept
and listed under **ANOMALIES** as `unresolved key`, together with: a live lease
whose owner has no transcript, a tell from or to a session nobody knows, oversized
and unparsable transcript lines, unreadable files, a transcript that shrank.
Expired leases older than `--horizon` are not listed but are **counted**
(`expired leases beyond the horizon, not listed: N`), and their unresolved keys are
reported in one aggregate line.

## Architecture

```
 ~/.claude ──read──> collect.Collector ──snapshot──> wire.Hub ──gRPC/WebSocket──> wasm UI
                                                        │                          (ui.ViewModel
 agentscope serve: 127.0.0.1 only, Host-checked ────────┘                           + ui.Scene)
```

- `model` -- the snapshot (the schema is the Go type).
- `collect` -- the read-only collector (`agentscope snapshot`).
- `wire` -- the gRPC service `agentscope.v1.Scope` (`Snapshot` unary, `Watch`
  server-streaming) with a JSON codec both ends force, so there is no protoc step.
  The hub collects once per `--interval` however many browsers watch, and sends a
  snapshot only when something besides the clock changed, plus a keepalive.
- `serve` -- the loopback HTTP server: the UI and the gRPC endpoint on one origin.
- `ui` -- the **ViewModel** (all state as `go-widgets/mvvm` observables, no widget)
  and the **View** (`go-widgets/toolkit` widgets bound through `mvvmtk`). No
  hand-drawn UI. 100 % covered natively.
- `cmd/agentscope-web` -- the wasm canvas driver (the only file with a build tag).

**gRPC, in the browser.** The owner prefers gRPC over REST, so the wasm UI speaks
gRPC over [`grpc-transports/websocket`](https://github.com/grpc-transports/websocket):
its `js/wasm` client is the same code as the native one (`wire.Dial`), and the
tests run that same client over a real WebSocket against the real gRPC server. No
WebSocket JSON fallback was needed.

## Use

```sh
go install github.com/go-agentsync/agentscope/cmd/agentscope@latest
agentscope serve                 # then open the printed URL
agentscope snapshot --json       # the exact message the browser receives
```

The wasm UI is **built on first run**, not committed (it is 25 MB). `serve`:

1. finds the UI sources that belong to its own binary: after `go install` they are
   in the module cache at the version the binary was built from
   (`runtime/debug.ReadBuildInfo` plus `go env GOMODCACHE`); inside a checkout, the
   working tree;
2. compiles them with the local Go toolchain for `GOOS=js GOARCH=wasm` into
   `<user cache dir>/agentscope/<version>-<go version>/`, and takes `wasm_exec.js`
   from the `GOROOT` of that same toolchain. A new Go release or a changed source is
   a new entry, never an overwrite. Later runs start at once;
3. writes the entry into a temporary directory and renames it into place, so two
   first runs at once cannot corrupt it (the rename that wins is the entry, the
   other build is discarded and its run uses the winner's).

**What it needs:** the Go toolchain on `PATH`, and network access the first time
for the Go modules (the usual `go build` rules; `GOFLAGS=-mod=readonly`). With no
`go` it stops and names the way out: **`agentscope serve --web DIR`** serves a UI you
built elsewhere and needs no toolchain.

**What it will not build from:** a source directory, or any directory above it up to
the module cache, that is not owned by you or root, or that is writable by its group
or by everyone, because whoever can write there decides what the compiler runs.
Commands are run with an argument list, never through a shell. (Ownership checks
are unix; elsewhere the path is trusted.)

### Reachable names: who is `SendMessage`'s `to`?

A session's title or slug is **not** the name other sessions address it by. Claude
Code's peer registry (`~/.claude/sessions/<pid>.json`, verified on this machine)
holds, per live process, the `sessionId`, the `name` that `SendMessage` and
`ListAgents` use, and the unix socket messages are written to. Every session in
`snapshot` (text, `--json`) and in the gRPC/web snapshot carries `reach`:

```json
"reach": {"resolved": true, "name": "twin", "ref": "bbbbbb", "reachable": "twin [bbbbbb]", "status": "idle"}
```

`reachable` is the exact string for `SendMessage`'s `to`; when two live sessions
share a name it ends with a bracketed `[ref]` (the first 6 characters of the session id,
taken from `SendMessage`'s documented `worker [3fa9c1]` form; the registry itself
holds no ref, so confirm it against `ListAgents` before relying on it). A session
with no registry entry, no name, or a socket that is gone is **`(unresolved)`**,
never guessed from its title. A registry that cannot be read is an anomaly, not
silence. Other tools use the same resolver as a library:
`names.Lookup(claudeDir, sessionID)`.

### `agentscope who`: who holds it, who waits, how to reach them

```
agentscope who go-fleettools/fleettools    # an owner/repo
agentscope who d7c789b4                    # the start of a session id (4+ hex)
agentscope who go-fleettools/fleettools --json
agentscope who go-fleettools/fleettools --server ws://127.0.0.1:8765/grpc
```

For a repository it prints the holder (until when, whether the lease is
`TAKEABLE`) and then the FIFO queue in order (`#1`, `#2`...); for a session id,
what that session holds and awaits. Every line carries the lease note, the state
(`active`, `idle`, `no-transcript`, `unknown`), the sub-agent count and
`to=<name>`, the exact `SendMessage` target (`(unresolved)` when none is
established). Exit status: **0** answered, **3** nothing found (the stores were
read and hold nothing), **2** unreadable (never printed as "nobody"), **1** a bad
query or flag. The same function is the gRPC method `agentscope.v1.Scope/Who`
(`wire.Client.Who`; not-found, bad-query and unreadable come back as the
`who.Err*` values), served by `agentscope serve`.

### `agentscope burn`: where the tokens go

```
agentscope burn                    # the last 5 hours
agentscope burn --since 168h       # or 7d; --top 15; --json; --no-cache
```

Reads every transcript under `~/.claude/projects` (sessions and their
`subagents/agent-*.jsonl`) and attributes tokens per session and per sub-agent,
deduplicating streamed messages by `message.id`. Tokens are weighted in
input-equivalents (input 1, cache write 5m 1.25, 1h 2, cache read 0.1, output
5; per-model prices are ignored). Waste classes overlap: retry after a gate
refusal (by gate), idle wake (a task notification answered with no tool call),
agent fixed cost (first turn), hook injection (an estimate of bytes/4 from
`hook_additional_context`, once at 2x and carried at 0.1x until compaction), and
turns on a context above 150k and 250k. Per-file results are cached by size and
mtime in `<user cache dir>/agentscope/burn.json`; a cold 7-day scan took 83 s,
a 5-hour one about 5 s. The transcript format is undocumented; the fields relied
on are listed in the package doc of `burn/scan.go`.

The report ends with a cache-miss section: turns whose cache writes are at least
half of their prompt (and 5k tokens), bucketed by the gap since the previous turn
of the same transcript (under 5 min, 5-60 min, over 60 min) and split 5m / 1h,
then a verdict on the 1 hour cache lifetime. It compares the premium of 1h writes
over 5m ones (2 against 1.25 per token) with what the cache reads after gaps of
5-60 minutes, in transcripts that write 1h entries, would have cost as rewrites
under the 5 minute lifetime. Reads after a gap over 60 minutes are not credited
(the 1h entry has expired too), and the credit is an upper bound: it assumes every
such read hit an entry the 5 minute lifetime would have lost. `--json` carries it
as `CacheMiss`.

### `agentscope whatif`: what a cheaper policy would have saved

```
agentscope whatif                  # the last 7 days
agentscope whatif --since 24h      # --json; --workers 4; --claude-dir DIR
```

Replays the same transcripts, with the weights of `burn`, under three changes:

- **compressing** a share of the Bash, Read, Grep and Glob output, with the number
  of extra turns that would cancel the saving;
- **restarting** from a handoff note every N turns, or when the context passes a
  size, for three amounts of context read back (5k, 20k and 40k tokens). A context
  threshold only restarts when that at least halves the context. The line after the
  table gives medians of the compactions that really happened, to tell which amount
  is realistic;
- **not refusing** the shell pipelines a hook refused: the turn that followed each
  refusal, by the shape of the command.

Every saving is an **upper bound**: no model is run, so work a model would redo is
not seen. Tool output is estimated at 4 bytes a token. Nothing is cached or written.

`snapshot` and `serve` take `--claude-dir`, `--localhost-root`, `--github-root`,
`--active` (a session is **active** when its transcript was written within this;
default 10m), `--horizon` (default 12h), `--tell-window` (24h) and `--max-agents`.
`serve` takes `--addr` (default `127.0.0.1:8765`), `--interval` (2s), `--web DIR`
(serve a directory instead of building the UI), `--cache-dir` (where builds go),
`--memory-dir` (see Guardrails) and `--show-org` (see Accounts; off by default).
`snapshot --stats --warm N` prints the time and allocation counts of one cold and
N incremental collections.

## Security model

What a page served here can reach is narrow, and each line below is a test:

- the listener refuses any address that is not a loopback IP literal;
- every request, the WebSocket upgrade included, must carry a `Host` naming the
  bound loopback address and port -- a DNS-rebinding page arrives with its own
  name and gets **421**;
- the WebSocket handshake also checks `Origin` against `Host` (the transport's
  same-origin default), so a foreign page cannot open the stream;
- GET and HEAD only; the only data is the read-only snapshot; no endpoint writes;
- `Content-Security-Policy: default-src 'none'; script-src 'self'
  'wasm-unsafe-eval'; ...`, `nosniff`, `no-referrer`, `no-store`;
- every parser is **fuzzed** (corpus in `testdata/fuzz/`, replayed by every
  `go test`) and bounded; `govulncheck` runs in CI.

## Performance

`agentscope snapshot --stats --warm 6` on the real tree of the machine that wrote
this (Apple M4 Max, ~300 leases and 59 transcripts in the last 12 h of a 15 GB
`~/.claude/projects`; **1-minute load 28-33, far above the ~8 limit for timings,
so only the allocation counts are exact**):

| | allocations | bytes allocated | time (under load) |
|---|---|---|---|
| cold snapshot (tail of every listed transcript) | 296 k | 95.6 MB | 185 ms |
| warm snapshot, before caching the resolver | 134.6 k | 8.6 MB | 20 ms |
| warm snapshot (each tick) | **20.8 k** | **2.6 MB** | 21-24 ms |

The profile of the first version put 73 % of a warm snapshot's allocations in the
lease-key resolver (called twice per lease, per tick); caching its answers until
the clone index is rebuilt took it from 134.6 k to 20.8 k allocations. The rest is
`readdir` and `stat`. `BenchmarkSnapshotRealTree` and `BenchmarkSnapshotFixture`
(a synthetic tree, comparable across machines) are in `collect/bench_test.go`.
There is no reference tool to compare against: `agentsync claims` reads leases
only. Timings on a quiet machine are an open item (issue filed).

## Development

```sh
go test -race ./...                                     # replays the fuzz corpus too
go test -coverprofile=coverage.out -coverpkg=./... ./... && \
  go run ./internal/covercheck -profile coverage.out -min total=90 -min ui=100
go test -fuzz '^FuzzParseLine$' -fuzztime 30s ./collect # also FuzzScan, FuzzResolve, ...
go vet -vettool="$(which mvvmlint)" ./...               # the MVVM gate
go vet -vettool="$(which bricolint)" ./...              # the no-hand-drawn-UI gate
go run ./internal/capture --out "$HOME/Library/Application Support/agentscope/captures/live.png"
                                                        # a screenshot, after the stream arrived
go run ./cmd/agentscope capture --scenario colors --out demo.svg   # see below
```

### `agentscope capture`: an animated, scalable demo

```sh
agentscope capture --list                              # the scenarios
agentscope capture --scenario theme-lang --out demo.svg
```

<img src="https://go-agentsync.github.io/img/agentscope-demo.svg" width="640" alt="agentscope recorded by agentscope capture: Light to Dark, English to French">

Renders a synthetic scenario of the UI, through the same view-model and the same
scene as the live window, into one animated SVG: text is drawn as glyph outlines
(it scales without blur), the steps loop with CSS keyframes, and a `<title>`
carries each string for screen readers. Scenarios: `overview` (tabs, quota,
guardrails), `colors` (account colours: the Colour dialog, two picks, the chart
repainted), `theme-lang` (Light to Dark, then English to French) and `diagnose`
(below). `--size WxH` sets the window (320 to 4096 a side, default 1280x720).

#### `--scenario diagnose`: how to diagnose with agentscope (3 minutes)

<a href="https://go-agentsync.github.io/agentscope-diagnose.html"><img src="https://go-agentsync.github.io/img/agentscope-diagnose.svg" width="640" alt="agentscope diagnose: a three-minute captioned tour of everything the screen says about a sick fleet"></a>

[Open it in a player](https://go-agentsync.github.io/agentscope-diagnose.html) (play, pause, seek).

A captioned tour of what the screen tells you when something is wrong, in the
order to read it: the connection (connecting, cannot dial, connected), the
graph and the Sessions panel, context pressure (calm to critical) of a session
and of its sub-agents, an idle session still holding a lease, a session with no
transcript, expired leases, tells, anomalies, folded repositories, then search
and filters (and the one button that clears them), the Quota tab (an account
near its limit, the 5 h and 4 x 7 day spans, output or cache-read tokens, a
stale or uncounted account, the quota API's own error, Rename and Colour), the
Guardrails tab (a gate that leaks, decisions and sort, "not measured" is not
zero), then theme, language, a lost connection and the end of the stream.

The caption band under the status line is an ordinary toolkit widget bound to
`ViewModel.Caption`, and its words are in the i18n catalogs (English and French),
so a language switch rewrites it. The live screen never sets it: the band then
takes no room. `--scenario diagnose` is in English from its first frame to its last (a test reads
the language setting off the view-model at record time), `--scenario diagnose-fr`
is its French twin. The data is invented (`DiagSnapshot`:
the demo snapshot plus a near-full account, a leaking gate and so on); the
holds add up to 3 min 21 s (a test keeps them within 170 to 205 s; the tools step
added 3.75 s to the former 3 min 9.75 s, the clones step another 3.75 s, the
background-tasks step another 3.75 s).

**The SVG fills its container.** Its root carries a `viewBox` and no `width` or
`height`, so it scales to the page or the `<img>` that holds it.

**A player page.** `--format html` (or an `--out` ending in `.html`) wraps the
same SVG in one self-contained page with play/pause, a seek bar, the keyboard
controls and a `#t=<ms>` deep link (go-widgets/svg `Player`; the page is in the
language the capture was recorded in).

```sh
agentscope capture --scenario diagnose --out diagnose.html
```

**WebM, for the platforms that take video only.** `--format webm` (or an `--out`
ending in `.webm`; a format that contradicts the extension is refused) rasterises
the very frames of the animated SVG, each shown for its step's hold, and encodes
them as VP8 in a WebM with [avkit](https://github.com/go-avkit/avkit)'s pure-Go
`vp8enc` (the bitstream is [RFC 6386](https://www.rfc-editor.org/rfc/rfc6386);
the container follows the
[WebM guidelines](https://www.webmproject.org/docs/container/)): same scenario,
same view-model, no second rendering path.

```sh
agentscope capture --scenario overview --format webm --out overview.webm
```

The encoder runs at its slow preset (`CPUUsed` 4, screen-content mode), which
keeps UI text sharp, at a constant quantizer: `--quality 1` (best) to `63`
(worst), default 10. A 1280x720 capture is 230 to 410 KB and takes 0.5 to 0.8 s.
Any size works, a multiple of 16 or not (1366x768 included): the encoder pads its
planes to whole macroblocks and the video keeps the window's size. The bytes are the same on every run (a test encodes
one scenario three times and compares them; the muxer writes no clock). A test
decodes every scenario back, at 640x384, 640x360, 1366x768 and the default
1280x720 (not on linux/386, where govpx encodes at 21 to 31 dB,
go-avkit/avkit#137), and asserts at
least 40 dB PSNR against the SVG frames; another checks the file against the
guidelines (DocType `webm`, Codec ID `V_VP8`, Cues before the
first Cluster, a key frame first, carrying the right size); the leak scan reads
the WebM's bytes for the deny-list (the fixed patterns, such as an e-mail address,
apply to the drawn text and the markup: random compressed bytes match one by chance).

Nothing real is read: accounts, repositories and hosts are made up
(`acme-demo/*`, "Acme Lab"), the clock is fixed, and the output is byte-for-byte
the same on every run. The default `--out` is under the user config directory
(`<config>/agentscope/captures/<scenario>.svg`), and a path inside a git work tree
is refused. A leak test builds a deny-list from this machine's own agentscope and
aiquota configuration, `~/.claude.json` and `git config user.email`, adds a
pattern for any e-mail and any `github.com/<org>`, scans every drawn string, every
title and attribute of every scenario, and proves it by injecting a real-looking
value that it must catch. A capture is 2.5 to 3.6 MB raw (about 700 KB gzipped, which
Pages and most hosts apply): glyph outlines (about 60 %) and one-pixel rectangles
from the chart and graph (about 35 %) are the price of text that scales; the five
embedded PNGs are 4 KB.

`internal/capture` drives a real Chrome over the DevTools protocol (headless
`--screenshot` fires at the load event, before the wasm has booted, and shoots an
empty window) and refuses to write inside a git work tree: a capture shows real
session ids and lease notes.

CI runs actionlint, gofmt, vet, `-race` tests, the coverage gate (a Go program,
not awk), vet for darwin and windows, a real first-run UI build from a clean cache,
`govulncheck` judged by `vulngate`, `mvvmlint` and `bricolint` with a negative
control that proves the guard still bites.

## Known limits

Timings were not taken on a quiet machine, only macOS has been exercised
([#2](https://github.com/go-agentsync/agentscope/issues/2)). The organisation
landing page is <https://go-agentsync.github.io/>; there is no docs site page yet.

## License

BSD-3-Clause. See [LICENSE](LICENSE).
