# Demo results: `riff-gig-start`

Recorded with `just demo riff-gig-start --desktop-only --before` on the isolated e2e rig using real agent binaries and production API calls. Both variants completed all cases; no case was unavailable or skipped.

| Case | Before | After |
|------|--------|-------|
| Claude, preset `claude` | Replied to the positional task through the previous direct `claude` launcher | Replied to the positional task through `gig start session --preset claude --` |
| Codex, preset `codex` | Replied to the typed task through the previous direct `codex` launcher | Replied to the typed task through `gig start session --preset codex --` |
| Claude fork | Fork launched with direct `claude … --resume <id> --fork-session` and replied to a new prompt | Fork launched with `gig start session -- --resume <id> --fork-session` and replied to a new prompt |

Evidence:

- `.demo/riff-gig-start-before-desktop.webm`
- `.demo/riff-gig-start-after-desktop.webm`
- `.demo/riff-gig-start-before-results.json`
- `.demo/riff-gig-start-after-results.json`

Additional verification: `just test-backend`, `just lint`, and `just check` passed.
