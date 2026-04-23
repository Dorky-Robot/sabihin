# sabihin

Say what you want. Get a shell command.

`sabihin` (Filipino: *"to say"*) is a local-first AI CLI that translates natural language into shell commands. It uses Ollama to understand your intent, plan an approach, and generate candidate commands — then lets you pick and run one.

No cloud APIs. No telemetry. Everything runs on your machine.

## Demo

```
$ ai show me the largest files in this directory
  understand  Show disk usage per item sorted by size, largest last.
  plan        Use du -sh * piped to sort -h.

  → du -sh * | sort -h

  [1/2]  tab next · enter run · esc cancel
```

## Install

### One-liner

```bash
curl -fsSL https://raw.githubusercontent.com/Dorky-Robot/sabihin/master/install.sh | bash
```

This installs the `ai` binary and pulls a default Ollama model if needed.

### From source

```bash
git clone https://github.com/Dorky-Robot/sabihin.git
cd sabihin
make install
```

### Homebrew

```bash
brew install dorky-robot/tap/sabihin
```

## Requirements

- [Ollama](https://ollama.com) running locally
- A pulled model (default: `gemma4:latest`)

## Usage

```bash
ai <what you want to do>
```

**Examples:**

```bash
ai show me all docker containers
ai find files larger than 100mb
ai compress this folder
ai what ports are listening
ai show recent git commits with stats
```

### How it works

1. **Understand** — restates your request precisely
2. **Plan** — picks the right tools and flags
3. **Generate** — creates multiple candidate commands in parallel
4. **Select** — you pick from candidates with tab/arrow keys
5. **Execute** — runs the selected command

### Tool awareness

`sabihin` scans your `$PATH` for installed tools and caches their capabilities. It prefers tools you actually have — including [Dorky Robot](https://github.com/Dorky-Robot) ecosystem tools like `yelo`, `tunnels`, and `katulong`.

### Dangerous command detection

Commands matching patterns like `rm -rf`, `mkfs`, `DROP TABLE`, or `git push --force` are flagged with a warning before execution.

## Configuration

| Variable | Default | Description |
|---|---|---|
| `AI_MODEL` | `gemma4:latest` | Ollama model to use |
| `OLLAMA_HOST` | `http://localhost:11434` | Ollama API endpoint |
| `INSTALL_DIR` | `/usr/local/bin` | Install location (install script) |

## Project structure

```
main.go    — entrypoint
cli.go     — TUI: spinner, candidate selector, phased output
llm.go     — Ollama integration, multi-phase pipeline
shell.go   — command execution, danger detection
tools.go   — PATH scanning, tool index caching
```

## License

Licensed under either of:

- Apache License, Version 2.0 ([LICENSE-APACHE](LICENSE-APACHE))
- MIT license ([LICENSE-MIT](LICENSE-MIT))

at your option.

### Contribution

Unless you explicitly state otherwise, any contribution intentionally
submitted for inclusion in the work by you, as defined in the Apache-2.0
license, shall be dual licensed as above, without any additional terms or
conditions.
