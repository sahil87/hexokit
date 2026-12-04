# Plan: Coordinator owner view

## Requirements

- R1. Provide an installed, phone-readable, visual-first report in the current coordinator tab. Open questions carry stable IDs, choices and a recommendation. Direct answers use the established trusted terminal workflow. Recent decisions include an undo.
- R2. Attribute measured event counts and observed fallback duration to each lasting seat across session changes. Identify the observation period, missing coverage and repeated records.
- R3. Use the established topic registry, file presentation and publication gates. Keep all underlying private material out of the served directory.

## Tasks

- [x] T001 Ship the owner report and register it through CLI/MCP.
- [x] T002 Document private projection, publication, updates, metric semantics and owner replies.
- [x] T003 Verify the phone and desktop report, metric calculations and canonical topic delivery.

## Acceptance

- [x] A-001 Status, unresolved choices, recent decisions and undo are legible at phone and desktop widths. <!-- Verification: The viewport and wrapping grid adapt to narrow screens. The renderer places every listed choice and recommendation under its ID and exposes undo in a native disclosure. Desktop and phone recordings exercised the disclosure. -->
- [x] A-002 Counts and fallback intervals use lasting seat identity, stable event IDs and measured time with unknown coverage distinguished. <!-- Verification: The shipped renderer test confirms stable-ID deduplication, missing and empty source counts, exact tier seconds and uncovered time. It rejects overlapping intervals. -->
- [x] A-003 Direct replies use the coordinator terminal. Rendering cannot send a reply or grant approval. <!-- Verification: The report contains escaped text and native disclosures only. Desktop and phone demos verified the typed answer reached the coordinator terminal. The installed renderer rejects duplicate open question IDs before emitting HTML. Updated or replaced questions receive fresh IDs. -->
- [x] A-004 The served root contains only the authorized view. The installed topic is discoverable through both existing transports. <!-- Verification: The recipe stages the JSON and script outside the unique public directory, moves only the rendered HTML into it, and uses the existing file presentation. Extraction fails on missing or unclosed Python fences. CLI/MCP registry and canonical topic tests passed. -->

## Assumptions

See intake.

## Deletion Candidates

None — this change adds new functionality without making existing code redundant.
