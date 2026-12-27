# Changelog

All notable changes to this project will be documented in this file.

## [Unreleased]

- Removed the built-in Gemma 4 31B template from the GUI and CLI. Existing local presets keep their settings. New managed presets accept an optional MTP draft model.

- Added optional translation instructions and reusable presets for all four routes. The GUI starts with an empty editor and instructions off. The CLI accepts text, a UTF-8 file or a saved preset. Resumed jobs keep their original instructions.

- Subtitle timing now uses the final cleaned text and extends cues only into available gaps, by up to 500 ms. The CLI and GUI job details show remaining reading-speed issues. Older recovery logs retain their original timing behavior.

- Redesigned the GUI language pickers with grouped variants, native name and code search, and guidance for conversions. Incomplete swaps keep the last saved language pair and dictionary.

- Expanded the shared language list from 110 to 126 choices. The CLI accepts codes or full English names, supports regional and language variety conversions, and checks language pairs before starting a job. Existing `iw` and `zh` inputs still work.

- Fixed a visible square behind the main window’s plus sign and progress ring in the GUI.

- Cloud translations now build a glossary by default with the selected model. Both the GUI and CLI support optional review, send only relevant terms per chunk, reuse the glossary on resume and continue with a warning if generation fails.

- The writing system picker now shows examples supported by available fonts and leaves the example blank when none can be displayed. All writing systems remain searchable and selectable.

- Replaced the GUI's custom writing system text field with a searchable multi-select picker. Search by name or paste text, preview example characters and remove individual selections. Existing settings and CLI syntax still work.

- Added offline source text checks by default and optional cleanup across all four translation modes in the GUI and CLI. Cleanup preserves dialogue lines and reports matches, fixes, remaining cues, time and cost.

- Unified local and cloud preset creation, automatic saving, duplication, renaming and deletion. The GUI shows when llama.cpp needs a restart, and the CLI accepts `--local-preset` alongside `--local-profile`.

- Replaced the cloud Custom slot with New preset… in Settings. New presets start with a blank model ID. The quick menu lists built-in and named presets only.

- Added named cloud presets with automatic saving, duplication, renaming, deletion and quick switching in the GUI. The CLI can load them with `--preset`.

- Protected newer subtitles during recovery, added explicit reuse of edited partial files, and kept partial progress, residue checks and reports across resumes.
- Aligned reasoning overrides, numeric limits and local context checks. Incomplete local responses now retain usage and trigger retries. Glossary extraction respects the selected profile’s output limit.
- Kept unrelated settings drafts from blocking translation and preserved advanced local profile fields on save.
- Made OpenRouter the CLI default for name searches. Both search providers now require completed search evidence, validate results consistently and use a ten-minute deadline.
- Unified CLI and GUI translation statistics, including server preparation time, token throughput, reported cost subtotals and direct price estimates for Luna and Helium.

- Unified translation retries and timeouts across all four modes. New jobs default to three attempts per chunk with no timeout. An expired request can retry, while canceling the job stops retries.

- Simplified the project name to FoCST in the GUI, CLI and README.

- GUI settings now save automatically and close with Esc or the window close button. Profile edits, dictionary edits and API keys retain explicit save controls.

- Redesigned GUI settings, added OpenRouter name extraction and chunk, retry and timeout controls, and separated New translation from Resume after stopping.

- Added System, Light and Dark themes and adjustable UI scaling in GUI settings. Changes apply immediately and persist across launches.

- Added shared translation presets, custom model IDs and local llama.cpp profiles, redesigned the GUI with a single progress ring, and enabled CLI and GUI jobs to resume each other’s v8 sessions.

- Made OpenRouter the CLI default, added direct OpenAI translation, unified cloud prompts with Gemini, and preserved multiline input and output with exact source checks for local translation. Cloud line length guidance is opt-in (`--prompt-cpl`). Resume pre-v8 jobs with their original version.

- Unified subtitle chunking across all modes using punctuation and cue timing, removing model requests for boundary selection and the `llm` planner option. Sessions saved with the model-based planner must be resumed in the previous version.
- Added Gemini thinking level selection to the CLI and GUI and preserved the selected level when resuming a translation.

## [0.2.0] - 2026-12-17

- Added OpenRouter and llama.cpp translation to the FoCST CLI. Gemini remains the default and the only GUI translation mode.
- Updated the GUI model list and built-in Gemini pricing to Gemini 4 Hydrogen (default), Neon and Carbon. The CLI still accepts custom model IDs.
- Added independent CLI preferences, OpenRouter credentials and optional OpenRouter web search for character names.
- Set GPT-6.2 Sol as the default for character name extraction through OpenAI and OpenRouter.
- Changed the default llama.cpp port from 8080 to 9931 for both external and FoCST-managed servers.
- Shared subtitle processing and recovery across modes. Added sentence-aware chunks, glossary generation and source-script residue detection and repair for OpenRouter and Local.
- Added v7 recovery logs with compatibility for Gemini v4, Local v5 and OpenRouter v5/v6. See the README for migration and legacy settings.
- Retired the separate editions' Phrase Anchors and Post-polish workflows. Standard subtitle postprocessing remains available.

## [0.1.7] - 2026-11-15

- Added Gemini 4 Carbon and Hydrogen support and made Hydrogen the default translation model in the CLI and GUI.

## [0.1.6] - 2026-10-16

- Default Gemini translation to `gemini-3.8-flash`; retain Flash-Lite and 3.1 Pro, and add `gemini-4-argon`.
- Update character-name extraction to `gpt-6.1-sol` and refresh model pricing.
- Migrate Gemini to `google.golang.org/genai`, preserving JSON output, usage reporting, and application-managed retries.

## [0.1.5] - 2026-09-01

- Added SRT/VTT text entity normalization.
- Updated supported Gemini models, defaults, and pricing.
- Changed the character-name extraction model from `gpt-5.2` to `gpt-5.6-sol`.

## [0.1.4] - 2026-02-27

- Removed `gemini-3-pro-preview` support from embedded Gemini model metadata.
- Added GUI config fallback: if a saved model is no longer supported, it is reset to `gemini-3-flash-preview`.

## [0.1.3] - 2026-02-20

- Removed the example text from the names extractor prompt.
- Added `gemini-3.1-pro-preview` to the embedded Gemini model metadata (GUI model list and CLI cost lookup).

## [0.1.2] - 2026-02-18

- Added a system prompt rule: `Do NOT use "/" as a line-break substitute in subtitle text.`

## [0.1.1] - 2026-02-17

- Added VTT-specific preprocessing that merges consecutive segments with identical start/end timestamps into a single multi-line segment in source order.
- Extended Japanese preprocessing to remove text inside fullwidth brackets `（）` and `［］` (same behavior as `()` and `[]`).
- Updated `README.md` installation guide to refer to the Windows installer as EXE (not MSI).

## [0.1.0] - 2026-02-07

- focst initial release.
- focst-gui initial release.
