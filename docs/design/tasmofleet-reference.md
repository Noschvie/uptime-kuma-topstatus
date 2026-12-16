# TasmoFleet as the design reference of the viewer

The viewer (`service/internal/viewer`) follows the TasmoFleet design system, as the Phylax Syslog Viewer and the Smart Irrigation Service do: tokens, type, colours, shell, panels, tables, badges and notices look and behave as there. This file records the reference version and every **intentional** deviation. A difference from TasmoFleet that is not listed here is a bug.

| | |
| --- | --- |
| **Reference version** | TasmoFleet 0.60.0 ("Westerheversand") |
| **Sources** | TasmoFleet `docs/spec/design-system.md` and `internal/web/static/app.css`; taken over through the Phylax Syslog Viewer (`viewer/internal/web/static/app.css`, `layout.templ`, `docs/design/tasmofleet-reference.md`) |
| **Introduced in** | #23 (PRs #24 and following) |

## What the viewer takes over

| TasmoFleet section | In the viewer (`static/viewer.css`, `layout.templ`) |
| --- | --- |
| Tokens | Neutrals, accent and state colours in `:root` and `[data-theme="dark"]`, with the token names of the Phylax Syslog Viewer (`--canvas`, `--surface`, `--ink`, `--muted`, `--accent`, `--good`, `--warn`, `--bad`, their `-soft` and `-mark` variants) |
| Type | Geist / Geist Mono (vendored, `geist-OFL.txt`), type tokens `--fs-*`, phone type scale below 45rem, weights 400/500/600 |
| Shell | Sticky top bar with brand mark and the four views, theme menu (Light / Dark / Auto), status bar fixed to the bottom, phone header with navigation drawer below 45rem, 44 px touch targets below 75rem |
| Cards, badges, notices | Panels (`.panel`), badges (`.pill`), notices (`.notice` with `info`, `good`, `warn`, `bad`) |
| Data tables | Tasmota and WAN tables (`.device-table` in a `.table-panel`) |
| Usage rule: "a device name, a date and a count are never mono: they are `500` in the page font" | Times, durations and counts (`.num`, `td.time`, `td.numeric`, figures); IP addresses and package names are identifiers and stay mono |

## Intentional deviations

| Topic | TasmoFleet | Viewer | Reason |
| --- | --- | --- | --- |
| Page container width | 1640 px | 1200 px (`--container`) | Sized for the iPad: landscape (1180–1366 px) shows the four state cards in a row, portrait (820–1024 px) two by two (#23) |
| State cards of Uptime Kuma | no counterpart | status dot, count in the state colour, a light tint (`-soft`, 55 %) while the count is above zero | The state must be visible at a glance, but calmer than the old full-colour gradients (#23) |
| Colour of Pending | no state colour of its own | `--info` light `#0a5a80`, dark `#84cff2`; `--info-soft`, `--info-mark` | A blue that is not mistaken for the accent (#23) |
| Dashboard figures | `--fs-word` 18 px for a value in a tile | `--fs-figure` 30 px (26 px on phones) for the totals and the state counts | Read from a distance on a wall-mounted or desk iPad |
| Status bar content | service segments of the product | `Live` (WebSocket) and `MQTT` with status dots, version | The connection states of this service; they replace the header badges (#23) |
| User menu | user, role, theme, sign-out | theme only | The viewer has no sign-in |

## Working with this reference

Pull requests that change the look of the viewer compare the changed rules with the reference version and the Phylax Syslog Viewer, and add a row above for every new deviation. When the reference version is raised, go through the TasmoFleet changelog for UI changes since the previous version, align the viewer or add a deviation, and update the version above.
