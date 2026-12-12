# AstraiaTodo `nsh` Cross-Platform Client

Adaptive desktop and mobile client for **AstraiaTodo**, combining the Phase 1 pure Rust protocol/storage engine ([`../../rust/`](../../rust/README.md)) with an [`nsh`](https://nsh.dev/) 0.9 TypeScript TSX UI.

## Architecture

- **Zero-UI Pure Rust Core Reuse**: `ext/astraia-nsh-native/` depends directly on `astraia-protocol`, `astraia-engine`, and `astraia-sync` via workspace path dependencies while keeping `../../rust/Cargo.toml` free of UI dependencies.
- **Security Isolation**: Local SQLite (`SQLite WAL`), `Argon2id` + `XChaCha20-Poly1305` E2EE vault unlock, delta sync, and ICS fetching run inside Rust. The decrypted `DEK` stays inside a Rust `Mutex` and never crosses the JS bridge.
- **Non-Blocking Async Bridge**: Heavy cryptographic key derivation, HTTP sync calls, and ICS feed fetches run on dedicated OS threads via `Instance<Self>` + `tokio::sync::oneshot` channels so the UI stays responsive.
- **Single-Roundtrip Snapshots**: `getWorkspaceSnapshotJson` consolidates lists, tags, tasks, dependencies, My Day suggestions, active calendar windows, workday profiles, conflicts, and sync status into one payload.

## Directory Layout

```text
clients/nsh/
├── App.tsx                          # Adaptive desktop (3-pane) / compact mobile shell & keymap
├── App.test.tsx                     # 5 headless E2E UI test suites (Desktop + iOS 390x844)
├── nsh.json                         # App metadata (dev.astraia.todo) & native module binding
├── ext/astraia-nsh-native/
│   ├── Cargo.toml                   # Links astraia-protocol, astraia-engine, astraia-sync
│   └── src/
│       ├── lib.rs                   # #[native_module("astraia-nsh-native")] AstraiaClient class
│       ├── config.rs                # ClientConfig persistence (0600/0700) & DEK memory guard
│       └── bridge.rs                # Snapshot builder, CRUD, conflict merge, workday preview, ICS
└── src/
    ├── types.ts                     # Shared TypeScript models & ext.* constants
    ├── theme.ts                     # Jewel-accent system/light/dark palette tokens
    ├── nlp.ts / nlp.test.ts         # Chinese/English natural-language quick-add parser
    ├── taskGraph.ts / .test.ts      # Subtask folding, sequential order & dependency hard-locks
    ├── timelineLayout.ts / .test.ts # 15m snap grid, overlap lane packing, month cells
    ├── store.ts                     # Reactive signal store, async sync wrappers & Undo actions
    └── components/                  # Sidebar, TasksView, CalendarView, InspectorPane, SettingsView, Dialogs
```

## Implemented Capabilities

- **Desktop & Compact Adaptive Layout**: Automatic switching at `horizontalSizeClass() === "compact"` or width `< 760px` between 3-pane `ResizablePanelGroup` + `TitleBar` and mobile bottom tab bar + left drawer & bottom inspector `Sheet`s.
- **Tasks & Workflows**: Natural-language quick entry with IME composition preview, inline ProseMirror Markdown `RichEditor` with raw Markdown toggle, nested subtasks, sequential ordering (`ext.astraia.sequential`), hard-lock enforcement with blocker jump, fractional-index reordering, and Undo delete toasts.
- **Calendar & Time-Blocking**: Month / Week / Day views, 4 visibility toggles (`events`, `time_blocks`, `due_tasks`, `subscription_events`), recurring event `exdates` skip/restore & single-occurrence exception creation, plus `PanResponder` drag-to-schedule, move, and bottom-grip resize.
- **Settings (5 Tabs)**: Theme & layout preferences, E2EE vault creation / recovery unlock / sync controls, ICS subscriptions + local cache loader, `DiffView` split/unified conflict resolution, and Workday Profile CRUD with live 14-day preview.
- **Keyboard Shortcuts (Desktop)**: `mod+k` Command Palette, `mod+,` Settings, `mod+\` Toggle Inspector, `mod+r` Sync, `mod+n` Quick-create.

## Commands

Run from repo root (passing `./clients/nsh`) or from inside `clients/nsh/`:

```sh
# Launch desktop backend
nsh run

# Launch or inspect other targets
nsh run --target ios
nsh run --target android
nsh run --target web

# Type-check TS against generated .nsh/types/astraia-nsh-native.d.ts & check Rust crate
nsh check

# Run Rust unit/integration tests + TS unit tests + headless Desktop/iOS UI E2E tests
nsh test

# Bundle production JS & bytecode into .nsh/out/
nsh build

# Package for distribution
nsh package --target web   # or macos, ios, android, linux, windows
```

Works with standard `cargo` or [`huacnlee/cargo`](https://huacnlee.github.io/cargo/). Generated `.nsh/` and `target/` directories are excluded by `.gitignore`.
