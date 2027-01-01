# FoCST — AI subtitle translator for Windows and Linux

Translate **SRT, WebVTT, ASS, SSA, TTML and STL** subtitles in an open-source desktop app or from the command line. Use **OpenRouter**, the **OpenAI API** or the **Google Gemini API** for cloud translation. For offline subtitle translation, run a **local LLM with llama.cpp**.

- **Clean up the source** by merging adjacent WebVTT cues with identical timestamps and removing bracketed Japanese notes.
- **Keep sentences together** across long files by choosing natural breaks between requests.
- **Keep terminology consistent** with a shared glossary tailored to each cloud request.
- **Catch misaligned dialogue** when a local model pairs a translation with the wrong cue.
- **Fix untranslated words** with an offline scan and optional corrections for flagged cues only.
- **Make subtitles easier to read** with cleaner punctuation and extra reading time where gaps allow.

[Download FoCST](https://github.com/oukeidos/focst/releases) · [Installation](#install) · [Quick start](#translate-your-first-subtitle-file) · [Detailed guide](#detailed-guide)

![FoCST desktop subtitle translator showing an SRT translation in progress beside OpenRouter model and subtitle layout settings](docs/images/focst-subtitle-translator.png)

## Install

Choose a package from [GitHub Releases](https://github.com/oukeidos/focst/releases). The Windows installer includes both the desktop app and the CLI. Linux packages are separate.

| Platform | Download | Installation |
| --- | --- | --- |
| Windows x64 | `FoCST_*_windows_amd64.exe` | Run the installer. Keep **Add to PATH** selected to use the CLI in a new terminal. |
| Linux x86-64 · desktop | `FoCST_*_linux_amd64.AppImage` | Make the file executable with `chmod +x FoCST_*_linux_amd64.AppImage`, then open it. |
| Linux x86-64 · CLI | `FoCST_*_linux_amd64_cli.tar.gz` | Extract the archive. Run `./focst --version` in the extracted folder or put `focst` on your `PATH`. |

The [online guide](https://github.com/oukeidos/focst#readme) and screenshot reflect the `main` branch. If your release lacks a setting or command, check the README at its release tag or [build from source](#build-from-source).

## Translate your first subtitle file

Start with a subtitle file such as `episode.srt`. If you have only a video or audio track, extract or transcribe the subtitles first.

> **Cloud privacy and cost** — Your provider receives subtitle text and may charge for requests. By default, FoCST sends the full preprocessed subtitle text in one extra request to build a glossary. To skip it, turn off **Advanced → Automatic glossary** or pass `--auto-glossary=false`.

### Desktop app

1. Open **FoCST**. Click the language pair at the bottom to choose the source and target. The default is **Japanese → Korean**.
2. Open **Settings → Translation**. Choose a cloud model or select **Local** and create a llama.cpp preset. A fresh installation uses OpenRouter.
3. Drop one subtitle file onto the window or click **+**. For cloud translation, enter your provider's API key when prompted.
4. Review the translated file next to the original. For example, `episode.srt` becomes `episode_ko.srt`. If that name is taken, the app adds a suffix.

### Command line

To translate Japanese subtitles into English with OpenRouter, run the following commands in the folder containing `episode.srt`. The first command saves a key in your OS keychain.

```sh
focst env setup --service openrouter
focst translate episode.srt episode_en.srt --source ja --target en --mode openrouter
```

For local translation with a GGUF model, put `llama-server` on your `PATH` and replace the model path below.

```sh
focst translate episode.srt episode_en.srt --source ja --target en --mode local --model-path ./model.gguf --model my-model
```

Run `focst list` for language codes and `focst translate --help` for all options. You can omit `translate` when passing input and output files directly.

## Detailed guide

Expand a topic for GUI settings and CLI examples. Commands that translate the same file show alternative ways to run a job.

<details>
<summary><strong>Subtitle formats, output files and line breaks</strong></summary>

FoCST reads and writes these formats. The desktop app keeps the input extension. In the CLI, choose the output format with the destination filename.

| Subtitle format | Extension |
| --- | --- |
| SubRip | `.srt` |
| WebVTT | `.vtt` |
| Advanced SubStation Alpha and SubStation Alpha | `.ass`, `.ssa` |
| Timed Text Markup Language | `.ttml` |
| EBU STL | `.stl` |

```sh
focst translate episode.vtt episode_en.srt --source ja --target en
```

A **cue** is one timed subtitle, which can contain several lines. FoCST rebuilds the output from text and timestamps. Check styling, positioning and metadata after export, especially for ASS and SSA. Keep your original file.

FoCST sends source line breaks to the model. It asks for one line for short cues and up to two lines with natural breaks or speaker changes. It keeps extra lines if the model returns them. For cloud models, **Translation → Characters per line** or `--prompt-cpl` adds the target language's line limit to the prompt. This option is off by default. FoCST never cuts text to fit the limit.

The CLI prompts before overwriting an existing subtitle. Use separate paths for all inputs, outputs, logs, reports and candidate files. To replace an existing residue report or candidate list, pass `--yes`. Even with `--yes`, FoCST rejects paths that would overwrite an input.

EBU STL export uses 25 fps. Choose SRT for text the STL character set cannot represent or cues that exceed the 112-byte text field. FoCST checks the exported text before saving.

If a translation cannot be saved, FoCST tries to preserve a `focst-recovered-*.srt` copy in the destination folder, then in the system temporary folder. Check the error message for the saved path and move temporary copies to a permanent location. A failed cleanup report does not remove a saved subtitle.

</details>

<details>
<summary><strong>Languages, regional variants and script conversion</strong></summary>

In **Settings → Languages**, search by English name, native name or code. The target panel shows reading speed and line length guidelines. Changing the language pair clears the active name dictionary and leaves its file intact.

The CLI accepts codes and full English names. Codes ignore case. `pt_BR` means `pt-BR`, `iw` maps to `he` and `zh` maps to `zh-Hans`.

```sh
focst list
focst translate episode.srt episode_ko.srt --source Japanese --target Korean
focst translate us.srt uk.srt --source en-US --target en-GB
focst translate brazil.srt portugal.srt --source pt-BR --target pt-PT
focst translate simplified.srt traditional.srt --source zh-Hans --target zh-Hant
```

For a regional adaptation, pick a specific target such as `pt-PT`. FoCST rejects identical choices, including two aliases for the same language. Adaptation requests ask the model to leave correct passages alone and retain the original timings. Simplified and Traditional Chinese conversions use the standard translation rules.

</details>

<details>
<summary><strong>Advanced translation settings for presets</strong></summary>

Set desktop defaults in **Settings → Advanced**. Open **Settings → Translation** and choose **Cloud** or **Local**. The **Preset** list switches between saved configurations.

- **New preset** starts with a blank name and the default settings for the chosen provider or server type.
- **Duplicate** shows the source and suggests a new name. Confirm to select an independent copy with the same model, server or subtitle layout, and translation settings. Settings that follow global defaults keep following them.
- Built-in cloud presets are read-only. Custom presets save edits automatically and support **Rename** and **Delete**.

Expand **Advanced translation settings** to see the values for the selected preset.

The heading shows whether you use global defaults or how many settings you customized. You can override automatic glossary generation, chunk sizes, sentence-aware planning, context, attempts, timeout, preprocessing, postprocessing, language rules and source text cleanup.

- Choose **Use global** or clear a numeric field to inherit future changes. The control shows the current default.
- Enter `0` for no context, no timeout or automatic minimum and maximum chunk sizes. A saved zero stays in effect when defaults change.
- **Reset all to global** clears this preset’s translation overrides. Model and server settings stay intact.

The CLI reads the same overrides with `--preset` and `--local-preset`. Unset fields use CLI defaults. Explicit flags take priority for that run. Resume keeps the settings recorded for the original job.

</details>

<details>
<summary><strong>Cloud models, presets and reasoning levels</strong></summary>

Click the model name in the main window to switch presets. In **Settings → Translation → Cloud**, choose **New preset** to enter a provider and any model ID that supports the required output format.

| Built-in preset | CLI shortcut | Default route | Reasoning |
| --- | --- | --- | --- |
| GPT-6.2 Sol | `--preset sol` | OpenRouter | High |
| GPT-6 Luna | `--preset luna` | OpenRouter | High |
| Gemini Helium | `--preset helium` | Google Gemini | High |

The cloud presets start with 7 concurrent requests and a 32,768-token output budget per request. For direct OpenAI access, combine `--preset sol` or `--preset luna` with `--mode openai`. Direct OpenAI translation uses the Responses API.

```sh
focst translate in.srt out.srt --preset luna
focst translate in.srt out.srt --preset sol --mode openai
focst translate in.srt out.srt --mode gemini --model gemini-helium --thinking-level high
focst translate in.srt out.srt --mode openrouter --model openai/gpt-6-luna --reasoning-effort high
```

**Model default** omits the reasoning setting. **None** explicitly requests no reasoning on models that support it. For a single run, `--thinking-level=` clears the saved Gemini setting and `--reasoning-effort=` clears the saved OpenAI or OpenRouter effort. Gemini uses the model's default temperature. OpenRouter also accepts `--openrouter-reasoning-enabled` and `--openrouter-reasoning-max-tokens`. Choose either an effort or a token budget.

Older unnamed cloud settings that differ from the built-ins are saved as **Imported cloud preset** on upgrade. Use `--preset "My cloud preset"` to load a saved preset by its exact name. Explicit CLI options override preset values for that run. A failed request never switches providers automatically.

</details>

<details>
<summary><strong>Offline subtitle translation with llama.cpp and GGUF models</strong></summary>

For local inference, supply a compatible GGUF model and llama.cpp, or connect to a server you trust. Local translation needs no cloud key. To keep subtitle text on your computer, run the server on the same computer and skip optional web-based name extraction.

**Managed server.** In **Settings → Translation → Local → New preset**, choose **Managed llama.cpp** and select the model file. To enable multi-token prediction (MTP), also select a compatible draft GGUF. Set the executable in **Server settings** if `llama-server` is outside `PATH`. The default server uses `127.0.0.1:9931`, one slot, a 16,384-token context and an 8,192-token output limit.

**Existing server.** Choose **External server**, enter its URL ending in `/v1` and match the model ID to the server alias.

```sh
focst translate in.srt out.srt --local-preset "My local preset"
focst translate in.srt out.srt --mode local --llama-base-url http://127.0.0.1:8080/v1 --model my-model
```

FoCST’s local translation workflow was tested with Gemma 4 26B and Gemma 4 31B, both with MTP enabled.

Local models return the source text alongside each translation. FoCST checks the copy, including line breaks, to catch cue mismatches. Allow space for that copy, the input and the response in each context slot. `--ctx-size` sets the server context in tokens. `--context-size` sets the number of neighboring subtitle cues.

FoCST normally stops a server it started after the job. Choose **Keep loaded until FoCST closes**, use **Start server**, or pass `--keep-llama-server` to reuse it. Changes marked **Restart required** apply on the next launch. Deleting a preset leaves model files intact. FoCST leaves external servers running.

</details>

<details>
<summary><strong>Custom translation instructions and style presets</strong></summary>

Open **Settings → Instructions**, enter guidance and turn on **Use instructions**. For example, “The two detectives are old friends. Use informal speech between them and formal speech with witnesses.”

Instructions start off with an empty editor and no built-in presets. **New preset** starts blank. **Duplicate** creates a named copy of the current draft or preset. **Free text** returns to your separate draft. Deleting the selected preset turns instructions off.

The CLI shares saved names with the GUI. Choose at most one source per job. Without a flag, the CLI adds no instructions.

```sh
focst translate in.srt out.srt --instructions "Use formal language for the narrator."
focst translate in.srt out.srt --instructions-file ./style.txt
focst translate in.srt out.srt --instructions-preset "My style"
```

Use UTF-8 for multiline files. Each translation chunk receives the instructions. Name extraction, glossary generation and source text cleanup use separate prompts. Brief guidance leaves more room for dialogue. A recovery file saves the instructions used when the job started.

</details>

<details>
<summary><strong>Automatic glossaries and character name dictionaries</strong></summary>

Use a **glossary** for recurring terms the model can adapt to context. Use a **name dictionary** for spellings you have already chosen. Name mappings take precedence over matching glossary entries.

**Cloud glossary.** On by default. FoCST makes one extra request with the full preprocessed text. Each translation chunk then receives only relevant terms, without cue numbers or explanations. Turn on **Advanced → Review before translation** or use `--review-glossary` in an interactive terminal to edit or exclude terms. You can skip the glossary for that job. Canceling review stops the job.

```sh
focst translate in.srt out.srt --review-glossary --save-glossary terms.json
focst translate next.srt next_ko.srt --glossary-file terms.json
```

If generation fails, FoCST warns you and continues without the glossary. A normal `NONE` response means the model found no terms. Reuse a cloud glossary across cloud providers with the same language pair and direction. Resume reuses the saved glossary.

**Local glossary.** Off by default. Enable it in **Advanced → Local glossary**, in a local preset’s **Advanced translation settings** or with `--auto-glossary`. You can also run `focst glossary extract` separately. The local method examines windows of subtitle chunks. Explicit `--glossary-runs`, `--glossary-window-chunks` or `--glossary-artifacts` also select this method on OpenRouter.

**Names.** In **Settings → Names**, edit a dictionary or use **Extract** to search the web via OpenRouter or OpenAI. This optional search uses its own provider, requires a key and can incur charges even if you translate locally. Review the results before choosing **Use for session**, **Save as new** or **Overwrite**.

```sh
focst names cast.json --service openrouter --title "Example" --source ja --target ko
focst translate in.srt out.srt --names cast.json --source ja --target ko
```

Applying a saved dictionary requires no search. Match the language codes and direction exactly, including regional variants.

</details>

<details>
<summary><strong>Detect and repair untranslated words</strong></summary>

**Advanced → Source text cleanup** starts in **Detect only** mode. The offline check looks for source text that also appears in the translation. **Automatic** selects writing systems for the language pair. For a custom check, search by script name or paste text such as `東京タワー` to find Han and Katakana.

```sh
focst scripts --examples
focst residue detect episode.srt episode_ko.srt --residue-scripts Hiragana,Katakana
```

When several fragments remain in one cue, FoCST matches them in order against the source after filtering for the selected writing systems. Each repeated fragment needs its own match.

To repair text only with selected models, leave **After translation** on **Detect only**. In each saved preset, choose **Advanced translation settings → Source text cleanup → Detect and repair**. An explicit preset mode takes priority even when the global default is **Off**. Previously enabled local repair settings carry over automatically. In the CLI, pass `--repair-residue=false` for detection only or `--detect-residue=false` to skip cleanup for one run.

**Detect and repair** or `--repair-residue` sends one extra request per flagged cue to the translation model, including neighboring dialogue. To repair an existing file, specify the scripts to scan or supply a saved candidate list with `--residue-candidates`.

```sh
focst residue repair episode.srt episode_ko.srt fixed.srt --mode openai --residue-scripts Hiragana,Katakana
```

FoCST checks returned IDs, source copies, protected names and line breaks before accepting changes. Review the result for shared characters and intentional quotations.

Click the cleanup counts on the completion screen to inspect changes. **Save cleanup report** writes a `.cleanup.md` file beside the subtitle. The CLI also supports `--residue-report check.md`, `--save-residue-candidates candidates.json` and `--detect-residue=false`. Reports can contain both source and translated text.

`focst residue repair` stops on authentication errors and exits with an error if any request failed. Previously accepted corrections are saved. If no correction was accepted during a failed job, the command leaves the output untouched. During a regular translation, cleanup request failures appear as warnings and the translated subtitles are still saved.

</details>

<details>
<summary><strong>Subtitle preprocessing, postprocessing and reading speed</strong></summary>

**Before translation**, FoCST trims whitespace and drops empty lines. It decodes HTML entities such as `&amp;` in SRT and WebVTT files and merges consecutive WebVTT cues with identical start and end times.

For Japanese input, FoCST also removes text in parentheses and square brackets and skips cues containing only symbols or punctuation. For example, `（足音）誰かいる？` becomes `誰かいる？`. Use `--no-lang-preprocess` to keep sound descriptions, speaker labels and any dialogue inside brackets. The `--no-preprocess` flag skips all preprocessing.

**After translation**, FoCST applies separate punctuation rules for Korean, Japanese, Simplified Chinese and Traditional Chinese. All four convert `...` to `…`. For example, an ordinary comma between phrases becomes a space in Simplified Chinese and a full-width comma in Traditional Chinese.

**Reading speed** is based on the final text after cleanup. FoCST counts visible character clusters and spaces, excluding line breaks. For ordinary translations, each cue keeps its start time. If the reading speed is too high or the cue is shorter than 800 ms, FoCST can extend the end into a gap.

- Add up to 500 ms per cue, with a total duration of at most 7 seconds after extension.
- Leave 5 ms before the next cue when extending. Touching or overlapping cues keep their times.
- Never shorten a cue, including one already longer than 7 seconds.

The CLI and **Job details** show extensions, line-length issues and up to ten IDs still above the target reading speed. Use `--no-postprocess` to keep the original timings and punctuation. `--no-lang-postprocess` disables only language-specific punctuation rules.

</details>

<details>
<summary><strong>Chunk size, parallel requests, timeouts and retries</strong></summary>

FoCST translates groups of cues called chunks. It looks for nearby sentence boundaries using punctuation, continuation marks and timing. This step runs locally without a model request. Use **Settings → Advanced** or the following CLI flags.

| Option | Default | What it controls |
| --- | --- | --- |
| `--chunk-size` | 100 | Target of 1–200 cues per request |
| `--min-chunk-size`, `--max-chunk-size` | Target ±10 | Search range for a boundary, bounded to 1–200 |
| `--no-sentence-aware-chunks` | Off | Use fixed-size chunks |
| `--context-size` | 5 | Extra cues on either side, from 0 to 20 |
| `--concurrency` | 7 cloud, 1 local | Simultaneous requests, from 1 to 20 |
| `--max-tokens` | 32,768 cloud, 8,192 local | Output budget per request before preset overrides |
| `--translation-timeout` | `0` | Time limit per attempt, such as `120s`. Zero disables the limit. |
| `--translation-retry-attempts` | 3 | Total attempts per chunk, including the first. Set 1 to disable retries. |

Managed local servers need enough slots for the selected concurrency. If the prompt and response do not fit, reduce the chunk size or context cues before increasing server memory use.

Network failures, timeouts, HTTP 408, 429 and 5xx responses, and invalid translations can trigger retries. Authentication failures and most other rejected requests stop the job. Delays start at 2 seconds and double up to 60 seconds, with up to 1 second of jitter. A longer `Retry-After` is respected within the cap. See `focst translate --help` for delay controls.

</details>

<details>
<summary><strong>Stop, save and resume a translation</strong></summary>

Choose **Stop & save** during translation. Select **Resume** or drop the `*_recovery.json` file onto the main window. **New translation** returns to the start screen and keeps the saved job. A crash or cancellation before translation starts may leave no recovery file.

```sh
focst repair episode_ko_recovery.json
```

- Keep the original input, partial output, dictionary and any temporary `*.glossary.json` in their relative locations. Supply the same dictionary with `--names` if the original job used an in-memory mapping.
- Resume restores the model, chunk plan, instructions, glossary, cleanup and request settings. Supply credentials and any custom local server settings again. Use `--translation-timeout` to override the saved timeout.
- FoCST retries unfinished chunks and updates a verified partial output in place. If you edited the partial result or the log lacks a checksum, review it first. Confirm in the GUI or use `--reuse-output` to merge into a separate file. Use `--force-repair` to translate every chunk again. If the full retry fails or stops early, FoCST keeps the original session. When any chunks succeeded, it saves that progress separately and prints the new recovery path.
- If the input changes during translation, restore the original version before resuming. Check the saved subtitle and recovery paths in the CLI or **Job details**.
- This branch reads version 8 recovery logs. Older v8 jobs retain their original timing behavior. For v4–v7 logs, use the version that created them or start a new translation.

</details>

<details>
<summary><strong>API keys, privacy and translation costs</strong></summary>

**Desktop app.** In **Settings → API keys**, save a key in the OS keychain or enter it at the start of a job. Leave **Save in keychain** unchecked to keep it in memory until the app closes. The GUI does not read API keys from environment variables.

**CLI.** Use `openrouter`, `openai` or `gemini` with the keychain commands.

```sh
focst env setup --service openrouter
focst env status --service openrouter
```

To remove the saved key, run `focst env delete --service openrouter`.

The CLI looks in the keychain and can prompt in an interactive terminal. For automation, `--allow-env` enables a fallback to `OPENROUTER_API_KEY`, `OPENAI_API_KEY` or `GEMINI_API_KEY`. Use `--env-only` to require the environment key and skip the keychain.

For OpenRouter, `--openrouter-env-file PATH` or `OPENROUTER_ENV_FILE` selects a private file containing `OPENROUTER_API_KEY=...` before keychain lookup. Set permissions to `0600` on Unix. A missing or invalid selected file stops the command. Leave the file unset with `--env-only`.

**Usage and charges.** The CLI and **Job details** show elapsed time, throughput and available token counts. OpenRouter reports costs, which can be partial. Direct API estimates use prices bundled with FoCST for recognized models. Check your provider's dashboard for actual charges. Glossaries, search, retries, timed-out requests and repairs can add cost. A local llama.cpp translation has no cloud API charge.

**Private data.** Your selected server receives subtitle text, instructions and relevant terms. Recovery files, reports and verbose server logs may contain sensitive text. Only use trusted local presets, executables and server URLs. Keep secrets out of instructions and launch arguments. Review translations before sharing and make sure you have the rights to use the material. Read the [disclaimer](DISCLAIMER.md).

</details>

<details>
<summary><strong>Saved settings, appearance and upgrades</strong></summary>

The desktop app and CLI share named presets and keychain entries but remember their active selections separately. GUI settings save automatically. Press Enter or leave a field to commit a valid edit. Close Settings with Esc. Changes apply to the next job.

- **Settings → Appearance** follows the system theme by default. Choose **Light**, **Dark** or **System** and set **UI scale** to **Auto** or 70–150%.
- The `focst` folder in your OS user configuration directory holds `cli.json`, `cloud-presets.json`, `local-profiles.json` and `instructions.json`. The GUI keeps name dictionaries in `~/.focst/names/`.
- Use `focst config show` to inspect CLI preferences. An explicit `--mode` overrides the saved mode for one run. Save model preferences separately for each provider.

```sh
focst config set mode gemini
focst config set model gemini-helium --mode gemini
focst config set thinking-level medium --mode gemini
focst config show
```

To clear the saved mode, run `focst config unset mode`.

When migrating from `focst-cloud` or `focst-local`, use `focst --mode openrouter` or `focst --mode local` with your input and output paths. With a subcommand, put `--mode` after its name. Register your OpenRouter key again. FoCST leaves the older applications' settings and keychain entries in place.

</details>

<details>
<summary><strong>Troubleshooting</strong></summary>

| Problem | What to check |
| --- | --- |
| Model unavailable or access denied | Confirm the provider, key and model ID. OpenRouter uses provider-prefixed IDs. |
| Rate limits or repeated timeouts | Lower `--concurrency` or `--chunk-size`. Check the provider's quota. |
| Local model runs out of memory | Check the context size, slot count, GPU memory and any MTP model. Leave room for the output. |
| Unexpectedly long subtitles | Enable **Translation → Characters per line** on a cloud model. Review line breaks and reading speed afterward. |
| Partial output cannot be reused | Check that it parses and has the expected cue count. Keep a copy before using `--force-repair`. |
| CLI refuses to overwrite a file | Choose a new output path or confirm with `--yes`. Use real paths for output and logs instead of symlinks. |
| Missing settings or unknown flags | Run `focst --version` and compare your build with the [changelog](CHANGELOG.md). |

For a reproducible bug, [open an issue](https://github.com/oukeidos/focst/issues) with your OS, version and a short synthetic example. Omit real subtitles, recovery files, keys and unredacted logs. See [Contributing](CONTRIBUTING.md).

</details>

<a name="build-from-source"></a>

<details>
<summary><strong>Build from source, run tests and check licenses</strong></summary>

Use Go 1.25.6 or newer. The Fyne desktop app needs CGO, a C compiler and platform graphics dependencies. The [release workflow](.github/workflows/release.yml) lists the Linux build packages and Windows installer steps.

```sh
git clone https://github.com/oukeidos/focst.git
cd focst
go build ./cmd/focst
go build ./cmd/focst-gui
go test ./...
```

The two builds produce `focst` and `focst-gui` in the repository root, with `.exe` on Windows. On Linux, run `./focst --help` or `./focst-gui`. For a debug GUI build, use `go build -tags debug ./cmd/focst-gui`.

FoCST is available under the [MIT license](LICENSE). See [third-party notices](THIRD_PARTY_NOTICES.md) and [third-party licenses](third_party_licenses/), or run `focst licenses` and `focst disclaimer`.

</details>
