# Changelog

All notable changes to this project will be documented in this file.

## [Unreleased]

- Separated **New preset** and **Duplicate** from preset selection in Translation and Instructions. Built-in cloud presets are read-only. Duplicate one to customize it. Existing unnamed cloud settings are preserved on upgrade.
- Added **Advanced translation settings** to cloud and local presets for glossaries, chunking, context, retries, timeouts, subtitle processing and source text cleanup. Explicit CLI flags take priority over saved values. Local presets with automatic repair enabled keep **Detect and repair**.
- **Advanced** now has separate defaults for local and cloud glossaries. Local glossary generation remains off by default.
- Fixed low-contrast text caused by mixing light and dark colors when the system reports no theme preference.

## [0.3.2] - 2027-01-01

- Fixed a bug in the GUI and CLI that could miss untranslated text when several fragments remained in one subtitle cue. FoCST now matches each fragment in order against the source, including repeated fragments. Cleanup still sends one repair request per flagged cue.

## [0.3.1] - 2026-12-30

- Prevented subtitles, logs, reports and other outputs from overwriting inputs or each other. The CLI now requires `--yes` to replace an existing residue report or candidate list.
- Added checks for source file changes during translation and resume. Recovery logs now identify the exact input used for translation.
- Preserved the original partial subtitles and recovery log when `--force-repair` fails or stops early. Successful chunks from an incomplete retry are saved in a separate session.
- Added destination checks before translation. FoCST saves subtitles before cleanup reports and tries to save a `focst-recovered-*.srt` copy if export fails.
- Fixed a bug that dropped long SRT lines and all following cues. Missing end times in SRT and WebVTT now produce an error with the line number.
- Fixed EBU STL export by setting the frame rate to 25 fps. FoCST checks that the file preserves all subtitle text and suggests SRT if the text cannot be encoded or exceeds the 112-byte limit per cue.
- Fixed a GUI issue that could send a local job to a different server after a preset changed. Resume now shows the server address and checks the preset again before starting.
- The GUI now shows **Progress saved** only when the current job has saved a recovery log. Job details distinguish saved subtitles from progress available in an earlier log.
- Updated `focst residue repair` to stop on authentication errors, report request failures with a nonzero exit code and keep accepted corrections. During translation, cleanup request failures produce warnings and the subtitles are still saved.

## [0.3.0] - 2026-12-27

- Made OpenRouter the default in the GUI and CLI. Both now support direct OpenAI, Google Gemini and local llama.cpp translation.
- Added v8 recovery logs that the GUI and CLI can resume without overwriting newer files. Resume older jobs with the version that created them.
- Enabled automatic glossaries for cloud translation by default. Each job sends the full subtitle text in one extra request. Review terms before translation or disable generation with `--auto-glossary=false`.
- Added llama.cpp server controls and optional MTP draft models to the GUI. Removed the built-in `gemma-31b` template while preserving saved presets.
- Unified sentence-aware chunking across modes using punctuation and cue timing. Added checks for mismatched cues in local translations.
- Enabled offline detection of untranslated text by default in all modes. Added optional repair for individual flagged cues.
- Expanded the language list to 126 choices and added regional and script conversions. The GUI supports searches by native name or language code.
- Added custom translation instructions and reusable instruction presets to the GUI and CLI.
- Added shared cloud and local presets, custom model IDs and Gemini thinking levels to both interfaces.
- Added OpenRouter name searches to the GUI and made OpenRouter the default for CLI name searches. OpenAI remains available in both.
- Updated reading-speed checks to use the final text after cleanup. Subtitles can extend into available gaps by up to 500 ms.
- Redesigned the GUI settings and progress display, added themes and UI scaling, and separated New translation from Resume.
- Set all modes to three attempts per chunk with no timeout by default. Unified elapsed time, token throughput and cost reporting across the GUI and CLI.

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
