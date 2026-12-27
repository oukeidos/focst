# FoCST: Format Constrained Subtitle Translator 

FoCST translates subtitles in a desktop GUI or from the command line.
The GUI uses Gemini. The CLI defaults to OpenRouter and also supports direct
Google Gemini and OpenAI connections and a local llama.cpp server.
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
2. Launch the GUI and set your Gemini API key (Keychain is recommended).
3. Drag and drop a subtitle file onto the window (or click the + icon) and check the output file.

Notes:
- If you save the key to the OS keychain, it is stored on this computer. Use caution on shared machines.
- Default translation is Japanese -> Korean. Change it in the Settings window (three-dot button).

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

The GUI uses its own settings and always translates with Gemini, even when
the CLI default is Local. Name extraction is a separate web search. It uses
OpenAI (`gpt-6.2-sol`) in the GUI and by default in the CLI. The CLI also supports
`names --service openrouter`, which defaults to `openai/gpt-6.2-sol`. Override
the OpenRouter search model with `--model` or save it with
`focst config set names-model MODEL_ID --mode openrouter`. This leaves the
translation model unchanged. Applying an existing `--names` file requires no search.

### GUI Setup (Recommended for beginners)

- Open the GUI and enter your Gemini API key on the key screen.
- Choose either:
  - Save: stores the key in the OS keychain.
  - Once: keeps the key only for the current session.
- If you use the Dictionary/Names feature, save an OpenAI key in the Settings window (Keys tab).

Notes:
- The GUI does not read environment variables.
- Keychain storage writes to the local system; use caution on shared computers.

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

- Set the Gemini API key.
- Drop a subtitle file (.srt, .vtt, .ttml, .stl, .ssa, .ass) or click the + icon.
- If you drop multiple files at once, only the first is processed; drops are ignored while a job is running.
- Check the status: success, partial success, or failure.
- Default language is Japanese -> Korean; change Source/Target in the Settings window (three-dot button).

If you save the key to the OS keychain, it is stored on this computer. Use caution on shared machines.

### Repair (Retry Failed Chunks)

- If a run partially fails, a JSON recovery log is created.
- Drop the JSON file to retry only the failed chunks.
- This is a recovery feature; results depend on model stability and may still fail.

### Dictionary (Name Mapping)

- Optional feature to improve name consistency.
- Create, load, overwrite, or delete dictionaries in the GUI.
- The GUI asks for confirmation before overwriting a dictionary file.
- Name extraction uses the OpenAI key saved in the Keys tab.
- Dictionaries are stored in `~/.focst/names/`.
- On Windows, uninstalling FoCST does not delete these dictionary files.

### Advanced Tab

You can adjust:
- Chunk size, context size, and concurrency
- Request a character limit per line (optional prompt guidance, off by default)
- Preprocess and postprocess toggles (full or language-specific)
- Max output tokens for name extraction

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

The GUI lists `gemini-4-hydrogen` (default), `gemini-4-neon` and
`gemini-4-carbon`. Saved GUI selections outside this list reset to Hydrogen. The CLI accepts
any Gemini model ID via `--model` or `focst config set model MODEL_ID --mode gemini`.
It reports token usage without a cost estimate for models outside this list.

### Gemini thinking level

Choose **Models → Thinking Level** in the GUI or use `--thinking-level` in the CLI.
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

The default endpoint is `http://127.0.0.1:9931/v1`. Use `--model` to match
the alias exposed by the server. Choose a trusted endpoint because it receives
subtitle text. Local translation, glossary extraction and residue repair use that
endpoint without looking up cloud credentials. To have FoCST start the server
for one run, specify the executable and GGUF paths.

```bash
focst input.srt output.srt --mode local --llama-server-mode start \
  --llama-server-bin /path/to/llama-server --model-path /path/to/model.gguf \
  --model my-model-alias --ctx-size 16384 --parallel 1
```

FoCST stops the process it started unless you specify `--keep-llama-server`.
An externally managed server stays running. For a different port, use
`--llama-base-url http://127.0.0.1:8080/v1` with an existing server or
`--llama-port 8080` with `--llama-server-mode start`.

### Glossaries, names and untranslated text

All translation modes choose chunk boundaries locally using punctuation,
cue timing and continuation marks. No model requests are used for splitting.
Use `--no-sentence-aware-chunks` for fixed chunks. Name mappings take precedence over glossary entries.

```bash
focst glossary extract input.srt terms.json --mode local
focst input.srt output.srt --mode local --glossary-file terms.json
focst input.srt output.srt --mode openrouter --auto-glossary --save-glossary terms.json
focst input.srt output.srt --mode local --repair-residue --residue-scripts auto
focst residue detect input.srt output.srt --residue-scripts hiragana,katakana
focst names cast.json --service openrouter --title "Example" --source ja --target ko
```

`residue detect` and `scripts` run offline. `residue repair` can correct selected
rows using OpenRouter or Local. This check works best when the two writing
systems differ. Review the results, especially for names.

### Common Options

- `--source`, `--target`: language codes (default `ja` -> `ko`). Use `focst list` to find codes.
- `--model`: model ID or alias for the selected mode (Gemini default `gemini-4-hydrogen`).
- `--chunk-size`, `--context-size`, `--concurrency`: performance and context tuning.
- `--max-tokens` sets the output budget per request (32,768 for cloud and 8,192 for local).
- `--prompt-cpl` asks cloud models to follow the target language's character limit per line. Long lines alone never trigger a retry or truncation.
- `--reasoning-effort` selects the effort for OpenRouter or direct OpenAI.
- `--thinking-level`: Gemini only, set the model's reasoning depth for translation or repair.
- `--no-preprocess`, `--no-postprocess`: disable all preprocessing/postprocessing.
- `--no-lang-preprocess`, `--no-lang-postprocess`: disable only language-specific rules.
- `--names`: JSON mapping file for character names.
- `--log-file`: append JSONL logs to a file.

For full options, run `focst --help` or `focst <command> --help`.

### Safety Guards and Limits

- Concurrency is clamped to 1-20.
- Chunk size and context size are capped at 200 and 20.
- Name extraction max tokens are capped at 128000.
- Output overwrite is opt-in (`--yes` or `-y`), otherwise the CLI prompts.

## Session Recovery and Repair

- A recovery log is created when translation ends in partial success or failure (or cancellation).
- The log is saved next to the output file and uses this naming policy:
  - `basename_recovery.json`
  - `basename_recovery_0.json` to `_9.json`
  - `basename_recovery_<UUID>.json`
- `focst repair <session_log.json>` retries only failed chunks.
- Keep relative paths to the input, output, dictionary and glossary intact. If a generated glossary was unsaved, a temporary `*.glossary.json` beside the log is needed for repair and is removed on success.
- The CLI restores the recorded mode, model, chunk plan and request settings. Credentials and the endpoint come from the current runtime. Re-supply custom local endpoint or launch options when repairing.
- This release uses v8 logs. Resume v4–v7 jobs with the version that created them or start a fresh translation. FoCST leaves unsupported logs untouched. The GUI accepts Gemini jobs only.
- Logs are written with restrictive permissions (0600). See [Security and Privacy](#security-and-privacy).

## Supported Formats and Language Behavior

Formats:
- Input file extension must be one of: `.srt`, `.vtt`, `.ttml`, `.stl`, `.ssa`, `.ass` (CLI and GUI).
- Output file extension must be one of: `.srt`, `.vtt`, `.ttml`, `.stl`, `.ssa`, `.ass`.

Language behavior:
- CPL/CPS profiles are per language and used for line length limits and timing correction.
- Each cue has one translated text field that can contain line breaks.
- Preprocessing is applied only for Japanese source text.
- Postprocessing is applied for Korean, Chinese, and Japanese targets.

## Security and Privacy

- Keys can be stored in the OS keychain or kept only in memory (GUI "ONCE").
- Process API keys require explicit opt-in. OpenRouter also supports selecting a private key file.
- Logs and recovery files are written with restricted permissions (0600).
- Dictionary files are written with restricted permissions and saved under `~/.focst/names/` (0700 directory).
- Sensitive values are redacted in logs where possible.
- Subtitle contents and metadata may be sent to external APIs.

## Costs, Rate Limits, and Quotas

- API usage is billed by the providers (Gemini/OpenAI/OpenRouter).
- Rate limits and quotas are enforced by providers and may cause retries or failures.
- FoCST estimates costs for listed Gemini models and OpenAI name searches. Direct OpenAI translation reports tokens. OpenRouter costs reflect reported amounts, which can be incomplete or unavailable. Local translation has no cloud API charge.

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
