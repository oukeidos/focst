# FoCST

FoCST translates subtitles in a desktop GUI or from the command line.
Both default to OpenRouter on a fresh installation. You can also use Google
Gemini, OpenAI directly, or a local llama.cpp server.
All modes preserve segment IDs, share subtitle processing and support retrying failed chunks.

New users: read Disclaimer, then Quick Start (GUI), then Setup, then Using the GUI.

## Disclaimer (Read First)

- The software is provided "as-is" with no warranty or liability; it is not affiliated with Google, OpenAI, or other providers.
- Third-party APIs (Gemini, OpenAI, OpenRouter) apply their own terms, pricing, rate limits, and data policies; you are responsible for keys and costs.
- You are responsible for rights, licenses, and platform compliance for any subtitle content you translate or distribute.
- Subtitles and inputs may be sent to external APIs; local logs and recovery files may be created; keys can be stored in your OS keychain.
- Translations can be wrong or incomplete; you must review results before use or release.
- See [DISCLAIMER.md](DISCLAIMER.md) for the full text.

## Quick Start (GUI first)

1. Download and install the latest build from GitHub Releases.
2. Open **Settings → Translation** to choose a provider and model. Cloud jobs ask for a key when needed. Local jobs need a configured server or GGUF preset.
3. Drag and drop a subtitle file onto the window (or click the + icon) and check the output file.

Notes:
- If you save the key to the OS keychain, it is stored on this computer. Use caution on shared machines.
- Default translation is Japanese -> Korean. Change it in the Settings window (gear icon).

## Installation

### Prebuilt Binaries (Recommended)

Prebuilt packages are intended to be published on GitHub Releases.

- Windows (EXE)
  - Installs per-user by default (for example, under your user profile).
  - Expect Start Menu and desktop shortcuts.
  - Windows SmartScreen may show a warning for unsigned or new binaries.
- Linux (AppImage)
  - Grant execute permission, then run the AppImage.
  - Optional: integrate with your desktop using AppImageLauncher or similar tools.
- Linux (CLI tar.gz)
  - Includes the `focst` binary plus license/docs.
  - Extract and run `./focst --version` to verify.

### Build from Source

Requirements:
- Go 1.25.6+ (see `go.mod`)
- CGO enabled for the GUI (required by Fyne)

Build commands:

```bash
# CLI
go build ./cmd/focst

# GUI (requires CGO and Fyne system dependencies)
go build ./cmd/focst-gui
```

## Setup (API Keys and Providers)

Choose a translation mode and configure only the services you use.

| CLI mode | Setup | Default concurrency | Translation output |
| --- | --- | ---: | --- |
| `openrouter` (default) | OpenRouter API key | 7 | ID and translated text |
| `openai` | OpenAI API key | 7 | ID and translated text |
| `gemini` | Gemini API key | 7 | ID and translated text |
| `local` | Running llama.cpp server or explicit launch settings | 1 | Text and an exact copy of the source per ID, checked for drift |

Cloud modes share one prompt and response format. All modes send the original
line breaks in each cue and its context. The prompt requests one line for short
cues and up to two lines with natural breaks or speaker changes. FoCST keeps
the model's line breaks, including any extra lines. Local translation also
checks the copied source text against the input, including line breaks.

The GUI and CLI remember their own selections. They share named cloud presets, local presets and
OS keychain entries for each provider. When an older Google setup matches both
the retired Custom slot and the unnamed cloud selection, FoCST resets that
cloud selection to Sol High. Named cloud and local presets are preserved.

Name extraction is a separate web search. **Names → Extract** lets you choose
OpenRouter or OpenAI independently of translation. New GUI installations start
with OpenRouter. Existing GUI translation settings retain OpenAI for names.
The CLI defaults to OpenRouter. Use `names --service openai` for direct GPT-6.2 Sol.
Both services require evidence of a completed search and have a ten-minute
deadline. The default OpenRouter search model is `openai/gpt-6.2-sol`. Override
the OpenRouter search model with `--model` or save it with
`focst config set names-model MODEL_ID --mode openrouter`. This leaves the
translation model unchanged. Applying an existing `--names` file requires no search.

### GUI Setup (Recommended for beginners)

- Choose **Settings → API keys** to save credentials in the OS keychain. You can also enter a key at the start of a cloud job. Leave **Save in keychain** unchecked to keep it in memory for that provider until the app closes.
- GUI translation does not read API keys from the environment. An unavailable model or missing credential never triggers a switch to a different service.
- Automatic name extraction needs a key for its selected provider. Applying a saved dictionary works offline.

### CLI Setup (Advanced / Automation)

Recommended: store keys in your OS keychain:

```bash
focst env setup --service gemini
focst env setup --service openai
focst env setup --service openrouter
focst env status --service gemini
```

Key resolution order in the CLI:
1. OS keychain (default)
2. Environment variables if `--allow-env` is set
3. Interactive prompt if running in a terminal

Environment variables (optional):
- `GEMINI_API_KEY`
- `OPENAI_API_KEY`
- `OPENROUTER_API_KEY`

Options:
- `--allow-env` allows reading the environment variables.
- `--env-only` ignores keychain and requires the env vars.

For OpenRouter, `--openrouter-env-file PATH` or `OPENROUTER_ENV_FILE` selects
a private file containing `OPENROUTER_API_KEY=...` before keychain lookup.
On Unix, set its permissions to `0600`. A missing or invalid selected file
fails the command. Omit the file selection when using `--env-only`.

Costs and rate limits are your responsibility; check your provider dashboard.

## Using the GUI

### Basic Translation Flow

Settings save automatically. Selections and checkboxes take effect immediately.
Press Enter or leave a number or model ID field to save a valid edit.
Close Settings with **Esc** or the window close button to return to the main window.
Invalid edits keep the last valid values. Dictionary and API key changes have
their own save actions. Changes do not alter a running job.

- Click the model name to choose a cloud or local preset. Use the gear to open **Settings → Translation**.
- To create a cloud preset, choose **New preset…** in the **Preset** menu, enter a name, choose the provider and enter the **Model ID**. Select **Create** to activate it. New presets start with OpenRouter selected, model-default reasoning, 7 concurrent requests, 32,768 output tokens and the character limit off. Choose **Model default** to omit a reasoning setting. Choosing **none** sends an explicit value to supported providers. Availability depends on the provider and account.
- Set concurrency and output budget here. **Characters per line** is off by default. Enabling it requests the target language’s default limit in the prompt without truncating the result. Editing a built-in preset directly leaves the original intact and shows **No preset**. Use **Save as…** to keep these changes in the quick menu. Changes apply to the next job.
- Choose **Save as…** to copy the current cloud or local settings into a named preset. Each cloud preset remembers the provider, model ID, reasoning level, concurrency, output limit and character limit toggle. Edits to a named preset save automatically. To keep two variants, choose **Save as…** before editing. **Rename** and **Delete** affect only the selected named preset. Deleting the active cloud preset selects Sol High.
- For local translation, choose **Local → Preset → New preset…** and enter a name. Choose **Managed llama.cpp** and select a template and GGUF files, or choose **External server** and enter the URL and model ID. **Create** activates the preset. Set the executable under **Server options** if llama-server is outside your PATH.
- Deleting a local preset removes only its settings. FoCST selects the first remaining local preset by name. If none remain, it stays in Local mode and asks you to select or create a preset. See [Local server](#local-server).
- Click the language pair to change the source and target. The default is Japanese → Korean.
- Click **+** or drop one subtitle file (.srt, .vtt, .ttml, .stl, .ssa, .ass). Only the first file is processed. While busy, the app ignores new drops.
- The ring tracks completed chunks. The moving light indicates activity. The information button opens job details and the output folder.

### Languages

Open **Settings → Languages** and select **Source** or **Target**. Browse a language group to see its variants, or search across all choices by English name, native name, code or alias. For example, try `日本語`, `Português` or `pt_BR`. Press Enter for an exact code or name, or when only one result remains. Native names stay searchable even if your fonts cannot display them.

Use **Swap languages** or select the language on the other side to reverse the pair. If the new target is ambiguous, choose a specific variant. For example, after swapping English → English (United Kingdom), choose English (United States) as the new target. FoCST keeps your previous pair and dictionary until the selection is valid. Changing to a different valid pair clears the active dictionary and keeps its file.

### Translation instructions

Open **Settings → Instructions** to describe the tone, character relationships or terminology for a translation. The editor starts empty, with **Use instructions** off and no built-in presets. Enter text and turn the switch on. The main window shows when instructions are active. Blank or whitespace-only text leaves the original prompt unchanged.

Use **Save as…** to keep a named copy or **New preset…** to start with an empty editor. Edits save automatically. **Free text** returns to your separate unnamed draft. Deleting the selected preset turns instructions off. These settings are independent of the cloud or local model preset.

Instructions apply to each translation chunk on all four routes. Name extraction, glossary generation and source text cleanup use separate prompts. Keep guidance concise to leave room for the response, particularly on local models. FoCST keeps the built-in cue and output rules. Conflicting guidance can still affect the result.

The GUI stores the draft and presets in `instructions.json` in the FoCST user configuration directory. Cloud providers receive active instructions with every translation request. Recovery files store a copy of the applied text so resuming works even after a preset changes or the original text file is removed. Avoid including secrets.

### Appearance

Open **Settings → Appearance** to choose **System**, **Light** or **Dark**.
**System** follows the appearance reported to Fyne by your desktop.
**UI scale** defaults to **Auto**. Choose 70% to 150% in 10% steps to
scale text, controls and windows together relative to your display scale.
Auto restores the scaling settings FoCST inherited at launch. Changes take
effect immediately and are saved for future launches of FoCST.

### Stop and resume

Use **Stop & save** during translation. Once saved, choose **Resume** or drop the recovery JSON to review the original provider, model and remaining chunks. **New translation** returns to the file picker screen and keeps the recovery file. Closing the main window also requests cancellation and waits for cleanup. Canceling before translation starts, a crash or a power loss may leave no recovery file.

### Dictionary (Name Mapping)

- Optional feature to improve name consistency.
- Create, load, overwrite, or delete dictionaries in the GUI.
- The GUI asks for confirmation before overwriting a dictionary file.
- **Names → Extract** uses web search and medium reasoning. OpenAI uses `gpt-6.2-sol`. OpenRouter defaults to `openai/gpt-6.2-sol` and accepts custom models that support the required search and response format. Set the output budget here. Search can incur API charges.
- Review extracted names in **Dictionary**. Choose **Use for session** to apply edits in memory, **Save as new** to create a dictionary or **Overwrite** to update a selected file.
- Dictionaries are stored in `~/.focst/names/`.
- On Windows, uninstalling FoCST does not delete these dictionary files.

### Advanced Tab

- Set the target chunk size (1–200 cues) and context on each side (0–20). Sentence-aware mode adjusts boundaries offline. Empty minimum and maximum fields use the target minus and plus 10, bounded to 1–200. Turn it off for fixed chunks.
- **Max attempts per chunk** includes the first request. Leave it empty for 3 attempts or enter 1 to disable retries. **Request timeout** applies to each attempt in all four modes. Enter seconds or leave it empty (or zero) for no time limit.
- Control preprocessing, postprocessing and their language-specific rules. **Reset defaults** resets this tab immediately.
- **Source text cleanup** defaults to **Detect only** with **Automatic** writing systems. **Off** skips the check.
- Choose **Custom…** to search by writing system name or paste characters from a subtitle. For example, `東京タワー` finds Han and Katakana. Check one or more rows to save immediately. **Done** closes the picker. An empty selection keeps the setting you had when you opened it.
- Use **Add writing systems** to edit the list or **×** to remove one selection. Removing the last one returns to **Automatic**. Shared writing systems such as Han may also match text you want to keep.
- **Detect and repair** sends one extra request per matching cue to the selected translation model. Each request includes neighboring cues. The local route uses the selected local server. Cloud requests can incur charges.
- Click the cleanup counts on the completion screen to review changes. **Save cleanup report** also writes a Markdown report beside the subtitle with a `.cleanup.md` suffix. Reports contain source and translated text. Job details include cleanup time, token usage and cost within the run totals.

### Output and Overwrite Policy

- GUI output uses the target language suffix (for example `_ko`).
- If a file already exists, a numeric or UUID suffix is added.
- The GUI does not overwrite existing output by default.

## Using the CLI

Basic example:

```bash
focst input.srt output.srt
```

### Upgrading and choosing a mode

To keep using Gemini after upgrading, run `focst config set mode gemini`.
Replace `focst-cloud`
with `focst --mode openrouter` and `focst-local` with `focst --mode local`
for direct translations. For subcommands, put the flag after the command.
Re-register the OpenRouter key and save the preferences you want to carry
over. FoCST leaves both older editions' settings and keychain records alone.

```bash
focst translate input.srt output.srt --mode openrouter --model openai/gpt-6-luna --reasoning-effort high
focst translate input.srt output.srt --mode openai --model gpt-6-luna --reasoning-effort high
focst translate input.srt output.srt --mode gemini --model gemini-helium --thinking-level high
focst input.srt output.srt --mode local --llama-base-url http://127.0.0.1:9931/v1
focst config set model my-model-alias --mode local
focst config set mode local
focst config show
focst input.srt output.srt --mode gemini
focst config unset mode
```

An explicit mode overrides the saved mode for one command. Without either
setting, FoCST uses OpenRouter. Each mode has its own model preference.
The default model for OpenRouter and direct OpenAI is GPT-6.2 Sol.
Sol and GPT-6 Luna use high reasoning for translation unless you select
another effort, explicitly omit it with `--reasoning-effort=`, or configure
OpenRouter reasoning controls. Use `--mode openai` for the Responses API.
The same precedence applies to `--model`. An invalid mode or a failed request
never switches services. CLI preferences live in `focst/cli.json` under the
OS user configuration directory. Run `focst config set --help` for available keys.

### Translation presets and custom models

| CLI shortcut | Model | Default service | Reasoning | Concurrent requests | Output tokens |
| --- | --- | --- | --- | ---: | ---: |
| `--preset sol` | GPT-6.2 Sol | OpenRouter | high | 7 | 32,768 |
| `--preset luna` | GPT-6 Luna | OpenRouter | high | 7 | 32,768 |
| `--preset helium` | Gemini Helium | Google | high | 7 | 32,768 |

Use `--preset "My preset"` to load a cloud preset saved in the GUI. Use its exact
name and omit `--mode` or specify the same provider. FoCST stores these settings
in `focst/cloud-presets.json` under the OS user configuration directory. API
keys stay separate. CLI overrides apply only to the current run.

Explicit options override preset values. Presets override saved mode and model
preferences for the invocation. Use `--model` to supply any supported ID
or `focst config set model MODEL_ID --mode MODE` to save it for that mode.

```bash
focst translate input.srt out.srt --preset luna --mode openai
focst input.srt out.srt --mode openrouter --model deepseek/deepseek-v4.1-flash-1214 --reasoning-effort none
```

An explicit OpenRouter reasoning switch, effort or token budget replaces the
saved reasoning settings, including when resuming. Conflicting switches and
simultaneous effort and token budgets are rejected. In the GUI, editing a
preset model ID clears its inherited reasoning level. An explicitly selected
level is retained when supported by the new provider.

### Gemini thinking level

Choose **Translation → Cloud → Google → Reasoning** in the GUI or use `--thinking-level` in the CLI.
FoCST omits temperature and uses the model's default thinking level unless you
select one. The GUI lists the [levels supported by the selected model](https://aistudio.google.com/docs/thinking).
For example, `gemini-helium` accepts `minimal`, `low`, `medium`, `high` and `xhigh`.

```bash
focst translate input.srt output.srt --mode gemini --model gemini-helium --thinking-level low
focst config set thinking-level medium --mode gemini
focst config unset thinking-level --mode gemini
```

Use `--thinking-level=` to ignore a saved preference for one run.
Repair reuses the original session's level unless you override it on the command line.

### Local server

Local mode starts llama.cpp by default. Select a GGUF file and a server
executable, or put `llama-server` on PATH. The default address is
`http://127.0.0.1:9931/v1`. Use `--llama-server-mode external` or specify
`--llama-base-url` to connect to an existing trusted server. Match its
alias with `--model`. The server receives subtitle text and dictionary
entries. Local translation uses no cloud credentials.

```bash
focst input.srt output.srt --mode local --model-path /path/to/model.gguf --model my-model-alias
focst input.srt output.srt --local-preset "My saved preset"
focst input.srt output.srt --local-preset gemma-31b \
  --model-path /path/to/model.gguf --mtp-path /path/to/mtp.gguf
```

FoCST stores local presets in `focst/local-profiles.json` under the OS user
configuration directory. Both `--local-preset` and the older `--local-profile`
read the same presets. Local and cloud preset names are independent.
Treat presets as trusted local settings. They can run executables and contain
plain-text arguments. Keep secrets out of those arguments.

A new managed preset uses a 16,384-token context, 8,192 output tokens and one
slot. The optional Gemma 4 31B template (`gemma-31b` in the CLI) uses a 10,240
context, 7,040 output tokens, Q8_0 KV caches, MTP, Flash Attention and reasoning
off. Supply both compatible GGUF files. This template requires all layers of
both models on the GPU. If llama.cpp reports partial offload or omits layer
counts, FoCST stops before translating. Its verbose server log can contain
subtitle text. Leave enough room in each slot for the prompt and output.

Changing a preset leaves the running server untouched. If the editor shows
**Running · Restart required**, the next translation or **Start server** applies
the new launch settings. Renaming a preset alone keeps the model loaded.
If you rename a preset, update any CLI commands that use its old name.

The GUI normally stops the managed server after a job. Use **Keep loaded until
FoCST closes** for reuse, or **Start server** to keep it running until stopped,
replaced by a different launch configuration, or the app closes. In the CLI,
FoCST stops the process it started unless you specify `--keep-llama-server`.
An externally managed server stays running. For a different port, use
`--llama-base-url http://127.0.0.1:8080/v1` with an existing server or
`--llama-port 8080` with `--llama-server-mode start`.

### Glossaries, names and untranslated text

All translation modes choose chunk boundaries locally using punctuation,
cue timing and continuation marks. No model requests are used for splitting.
Use `--no-sentence-aware-chunks` for fixed chunks. Name mappings take precedence over glossary entries.

**Automatic glossary is on by default for OpenRouter, Google and OpenAI.**
Each new translation sends the full preprocessed subtitle text in one extra
request to the selected translation model, using the same reasoning and output
limits. This adds time and may incur additional charges. Each chunk receives
only the source and target terms found in its target cues, without cue numbers
or explanations. The model can adapt the terms to context.

- In **Settings → Advanced → Cloud glossary**, turn off **Automatic glossary** to skip the extra request. The CLI equivalent is `--auto-glossary=false`.
- **Review before translation** is off by default. Enable it or pass `--review-glossary` in an interactive terminal to edit translations, exclude terms or skip the glossary for that job. Canceling review stops the job.
- If the request fails, times out or returns no usable data, FoCST warns you and continues translating without a glossary. A normal `NONE` response means no terms were needed. Resume uses the original glossary without another request.
- Use `--save-glossary FILE` to retain a generated glossary or `--glossary-file FILE` to reuse one without generating a new one. Cloud glossaries can be shared between cloud providers for the same language pair.
- Local glossary generation remains opt-in and uses its own windowed extraction. Explicit `--glossary-runs`, `--glossary-window-chunks` or `--glossary-artifacts` options on OpenRouter also select the previous windowed method.

```bash
focst input.srt output.srt --auto-glossary=false
focst input.srt output.srt --preset luna --review-glossary
focst glossary extract input.srt terms.json --mode local
focst input.srt output.srt --mode local --glossary-file terms.json
focst input.srt output.srt --mode openrouter --auto-glossary --save-glossary terms.json
focst input.srt output.srt --detect-residue --residue-report check.md
focst input.srt output.srt --detect-residue=false
focst input.srt output.srt --mode local --repair-residue --residue-scripts auto
focst residue repair input.srt output.srt fixed.srt --mode openai --residue-scripts auto
focst residue detect input.srt output.srt --residue-scripts hiragana,katakana
focst names cast.json --service openrouter --title "Example" --source ja --target ko
```

New translations run `--detect-residue` by default. The offline check only
flags matching source text. Use `--residue-scripts auto` (the default) or
select writing systems with `--residue-scripts Hiragana,Katakana`. Use
`--save-residue-candidates candidates.json` for machine-readable results.
For new translation jobs the saved candidates match the final subtitle after
cleanup and timing adjustment. The cleanup report retains the before and
after text for review.
`residue detect` and `scripts` also run offline.

`--repair-residue` and standalone `residue repair` support all four modes.
Only fully translated jobs run the final check. Repairs use the request timeout
and make one attempt per candidate. Invalid corrections leave the cue unchanged.
Checks cover the cue ID, source echo, selected scripts, protected names, line
breaks and speaker markers. Review names and intentional quotations, especially
when the languages share a writing system. The check cannot guarantee semantic
accuracy or consistent wording across cues.

### CLI translation instructions

Choose at most one source. The CLI shares the GUI's saved preset names but only applies instructions when you explicitly request them. Both `focst` and `focst translate` support these flags.

```sh
focst translate input.srt output.srt --instructions "Use a formal tone for narration."
focst translate input.srt output.srt --instructions-file ./instructions.txt
focst translate input.srt output.srt --instructions-preset "My saved preset"
```

Use a UTF-8 file for multiline text. Preset names match exactly. A resumed job uses its saved instructions.

### Common Options

- `--source` and `--target` accept language codes or full English names from `focst list`. The defaults are `ja` and `ko`.
- `--model`: model ID or alias for the selected mode (Gemini default `gemini-4-hydrogen`).
- `--chunk-size`, `--context-size`, `--concurrency`: performance and context tuning.
- `--translation-timeout 120s` sets a fresh two-minute deadline on each attempt. The default is `0` (off) in all modes.
- `--translation-retry-attempts 3` allows up to three total attempts per translation chunk. The default is 3, including the initial request.
- `--max-tokens` sets the output budget per request (32,768 for cloud and 8,192 for local).
- `--prompt-cpl` asks cloud models to follow the target language's character limit per line. Long lines alone never trigger a retry or truncation.
- `--reasoning-effort` selects the effort for OpenRouter or direct OpenAI.
- `--thinking-level`: Gemini only, set the model's reasoning depth for translation or repair.
- `--no-preprocess`, `--no-postprocess`: disable all preprocessing/postprocessing.
- `--no-lang-preprocess`, `--no-lang-postprocess`: disable only language-specific rules.
- `--names`: JSON mapping file for character names.
- `--log-file`: append JSONL logs to a file.

For full options, run `focst --help` or `focst <command> --help`.

### Translation retries

OpenRouter, OpenAI, Google and Local retry request timeouts, network failures,
HTTP 408, 429 and 5xx responses, and invalid translation output. Cancellation,
authentication failures and other rejected requests such as HTTP 400 and 404
stop the job. Timed-out requests may still incur provider charges.

The retry delay starts at 2 seconds and doubles after each failure. A longer
`Retry-After` delay is used when available. FoCST adds up to one second of
random jitter and caps the total delay at 60 seconds. Use
`--translation-retry-base-delay`, `--translation-retry-max-delay` and
`--translation-retry-jitter` to customize these durations.

### Safety Guards and Limits

- Both interfaces require 1–20 concurrent requests and a positive explicit output limit.
- For managed local servers, concurrency must fit the slot count. The output limit must leave room for the prompt in each slot. Glossary extraction uses the selected local preset’s output limit unless overridden.
- Chunk size and context size are capped at 200 and 20.
- Name extraction max tokens are capped at 128000.
- Output overwrite is opt-in (`--yes` or `-y`), otherwise the CLI prompts.

## Session Recovery and Repair

- A recovery log is created when translation ends in partial success or failure (or cancellation).
- The log is saved next to the output file and uses this naming policy:
  - `basename_recovery.json`
  - `basename_recovery_0.json` to `_9.json`
  - `basename_recovery_<UUID>.json`
- `focst repair <session_log.json>` retries only failed chunks using the recorded timeout and retry settings. An explicit `--translation-timeout` overrides the saved timeout for repair.
- A verified partial subtitle is updated in place. If another job took its filename before the first successful chunk, FoCST chooses a separate filename. If completed cues were edited or the v8 log lacks a checksum, review the file first. Confirm in the GUI or pass `--reuse-output` to merge those cues into a separate copy. Use `--force-repair` to translate every chunk again.
- Resumed jobs use the original cleanup mode after all chunks succeed. Only automatic repair can incur additional cleanup charges. Requested reports stay under the recovery directory. A path outside it is reduced to its filename, and occupied names get a suffix.
- Keep relative paths to the input, output, dictionary and glossary intact. If a generated glossary was unsaved, a temporary `*.glossary.json` beside the log is needed for repair and is removed on success.
- Both front ends restore the recorded mode, model, chunk plan and request settings. Credentials and the endpoint come from the current runtime. Re-supply custom local endpoint or launch options when repairing.
- This release uses v8 logs. Resume v4–v7 jobs with the version that created them or start a fresh translation. FoCST leaves unsupported logs untouched. The GUI and CLI accept v8 logs from all four modes. If a GUI job used an in-memory name mapping, select the same dictionary in the GUI or use `focst repair SESSION.json --names DICTIONARY.json`.
- Logs are written with restrictive permissions (0600). See [Security and Privacy](#security-and-privacy).

## Supported Formats and Language Behavior

Formats:
- Input file extension must be one of: `.srt`, `.vtt`, `.ttml`, `.stl`, `.ssa`, `.ass` (CLI and GUI).
- Output file extension must be one of: `.srt`, `.vtt`, `.ttml`, `.stl`, `.ssa`, `.ass`.

### Language selection

Run `focst list` for 126 choices. Translation, glossary extraction, name extraction and residue commands accept the same codes and full English names. Codes ignore case and accept underscores in place of hyphens. For example, `pt_BR` selects `pt-BR`. The aliases `iw` and `zh` select `he` and `zh-Hans`. Dictionaries and other saved files use language codes.

```sh
focst translate in.srt out.srt --source "English (United States)" --target en-GB
focst translate in.srt out.srt --source pt --target pt-BR
focst translate in.srt out.srt --source zh-Hans --target zh-Hant
```

Choose a specific target when adapting a regional variety. For example, `pt-BR` to `pt-PT` selects European Portuguese. A target of `pt` would leave the desired variety unspecified. Identical choices, including aliases for the same code, are rejected for new jobs. Read-only residue detection can still inspect them.

New adaptations ask the model to preserve already correct text and keep the original cue timings. Review the result, especially for languages sharing a writing system. A model's accuracy varies by language and task. Existing Simplified and Traditional Chinese conversions retain their original translation behavior.

Language-specific input cleanup applies to Japanese. Korean, Japanese and Simplified and Traditional Chinese have separate punctuation rules. Ordinary translations use the target's reading speed for timing correction when postprocessing is enabled. Line length guidance is optional for cloud models. A translated cue can contain line breaks.

When reusing a dictionary or glossary, match the full language pair and direction. A dictionary for `pt` does not automatically cover `pt-BR`. Conflicting values for the same language in one dictionary row must be resolved before use.

### Subtitle timing

With postprocessing on, new translations measure the final text after any source text repairs. FoCST counts grapheme clusters including spaces and excludes line breaks. Each cue keeps its start. Its end can move later to meet the target reading speed or the 800 ms minimum, subject to all three limits below.

- Add at most 500 ms per cue.
- Leave 5 ms before the next cue when extending. Keep existing cuts and overlaps intact.
- Stop extending at a total duration of 7 seconds. Longer original cues keep their end times.

The CLI and **Job details** show how many cues were extended and list up to ten cue IDs still above the target speed. The checks also flag short cues, long cues, overlapping or out-of-order timestamps, and line-length or line-count issues. FoCST never cuts dialogue to meet these targets.

Disable **Advanced → Postprocessing** or use `--no-postprocess` to keep the original times and punctuation. Disabling only the language-specific rules keeps timing correction active. Partial translations wait until completion for timing adjustment. Older v8 jobs without a saved subtitle profile resume with the previous timing rules.

## Security and Privacy

- Keys can be stored in the OS keychain or kept only in memory (GUI session).
- Process API keys require explicit opt-in. OpenRouter also supports selecting a private key file.
- Logs and recovery files are written with restricted permissions (0600).
- Dictionary files are written with restricted permissions and saved under `~/.focst/names/` (0700 directory).
- Sensitive values are redacted in logs where possible.
- Subtitle contents and metadata may be sent to external APIs.

## Costs, Rate Limits, and Quotas

- API usage is billed by the providers (Gemini/OpenAI/OpenRouter).
- Rate limits and quotas are enforced by providers and may cause retries or failures.
- CLI translation stats and GUI **Job details** show provider-reported input, output, reasoning and cached tokens. Throughput divides provider token counts by full run time, including server preparation and retries. Credential prompts, overwrite confirmations and time spent reviewing the glossary are excluded.
- Known direct models use estimated standard text prices from [OpenAI](https://developers.openai.com/api/docs/pricing) and [Google](https://aistudio.google.com/docs/pricing), including cached input. OpenRouter costs are reported totals, subtotals when some requests omit cost, or unavailable. Local translation has no cloud API charge. Missing usage, discounts and service tiers can affect the final bill.

## Troubleshooting / FAQ

- For Gemini translation, confirm a valid key exists in keychain or set `--allow-env`/`--env-only`.
- If `names` fails, check web search support, the selected service key and quota.
- The model is slow or unstable: try again or reduce concurrency.
- Large subtitles are slow: all segments are loaded into memory; split large files if needed.
- `--log-file` keeps growing: it appends; use a new path per run or rotate logs externally.
- "Refusing to write to a symlink path": for security, output/log paths cannot be symlinks; use a real directory/file path.
- "Existing output could not be reused": repair stops when the partial output can't be parsed or its segment count doesn't match; use `--force-repair` to re-translate without reusing the existing output (useful for automation where you prefer completion over reuse).
- "Non-interactive stdin: use --yes/-y to overwrite existing output": the CLI won't prompt without a TTY; pass `--yes` (or `-y`) or choose a new output path.
- "Model not found or no access": change the selected model in Settings or check for a newer release if a model was deprecated.
- For long lines, try enabling character guidance in the Advanced tab or using `--prompt-cpl` in cloud mode. Check the result for over-compression.

## Development

Project structure:
- `cmd/focst`: CLI entrypoint
- `cmd/focst-gui`: GUI entrypoint
- `internal/`: pipeline, translation, recovery, language profiles

Build and test:

```bash
# Run all tests
go test ./...

# Debug GUI build (enables debug state triggers)
go build -tags debug ./cmd/focst-gui
```

The GUI requires CGO and Fyne system dependencies for your OS.

## Licenses and Third-Party Notices

- Project license: MIT (`LICENSE`).
- Third-party notices: `THIRD_PARTY_NOTICES.md`.
- Full third-party license texts: `third_party_licenses/`.
- The CLI also provides `focst licenses` and `focst disclaimer`.

### Model pricing reference

Standard USD per million input/output tokens, excluding cache and tool charges.
Rates updated on 2026-12-17.

| Model | Input | Output |
| --- | ---: | ---: |
| Gemini 4 Hydrogen (default) | $1.50 | $7.50 |
| Gemini 4 Neon | $3.00 | $15.00 |
| Gemini 4 Carbon | $4.00 | $20.00 |
| GPT-6.2 Sol (character names) | $2.00 | $10.00 |

Neon and Carbon require a paid API tier. Embedded prices require a FoCST update when provider rates change.
GPT rates apply up to 272K input tokens.
Reasoning tokens are billed as output. Long-context, cache, and tool charges can differ.
See [Google pricing](https://ai.google.dev/gemini-api/docs/pricing) and
[OpenAI pricing](https://developers.openai.com/api/docs/pricing).
