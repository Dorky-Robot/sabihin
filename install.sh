#!/usr/bin/env bash
set -euo pipefail

REPO="Dorky-Robot/sabihin"
BINARY="ai"
INSTALL_DIR="${INSTALL_DIR:-/usr/local/bin}"
OLLAMA_MODEL="qwen2.5-coder:1.5b"

main() {
    local os arch target
    os="$(uname -s)"
    arch="$(uname -m)"

    case "$os" in
        Linux)  os="linux" ;;
        Darwin) os="darwin" ;;
        *)      echo "Unsupported OS: $os" >&2; exit 1 ;;
    esac

    case "$arch" in
        x86_64|amd64)   arch="amd64" ;;
        aarch64|arm64)  arch="arm64" ;;
        *)              echo "Unsupported architecture: $arch" >&2; exit 1 ;;
    esac

    target="${os}-${arch}"

    local version
    version="$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" | grep '"tag_name"' | sed 's/.*"v\(.*\)".*/\1/')"

    if [ -z "$version" ]; then
        echo "Error: could not determine latest version" >&2
        exit 1
    fi

    local url="https://github.com/${REPO}/releases/download/v${version}/${BINARY}-${target}.tar.gz"
    local tmpdir
    tmpdir="$(mktemp -d)"
    trap 'rm -rf "$tmpdir"' EXIT

    echo "Installing ai v${version} for ${target}..."
    curl -fsSL "$url" | tar -xz -C "$tmpdir"

    install -d "$INSTALL_DIR"
    install -m 755 "$tmpdir/${BINARY}" "$INSTALL_DIR/${BINARY}"

    if [ "$(uname -s)" = "Darwin" ]; then
        codesign --sign - --force "$INSTALL_DIR/${BINARY}" 2>/dev/null || true
    fi

    echo "ai v${version} installed to ${INSTALL_DIR}/${BINARY}"

    # Check for Ollama
    if ! command -v ollama &>/dev/null; then
        echo ""
        echo "Ollama is required but not installed."
        read -rp "Install Ollama now? [y/N] " yn
        case "$yn" in
            [Yy]*)
                echo "Installing Ollama..."
                curl -fsSL https://ollama.com/install.sh | sh
                ;;
            *)
                echo "Install Ollama manually: https://ollama.com"
                echo "Then run: ollama pull ${OLLAMA_MODEL}"
                exit 0
                ;;
        esac
    fi

    # Pull default model
    if ! ollama list 2>/dev/null | grep -q "${OLLAMA_MODEL}"; then
        echo ""
        echo "Pulling default model (${OLLAMA_MODEL})..."
        ollama pull "${OLLAMA_MODEL}"
    fi

    echo ""
    echo "Ready! Try: ai show me all files in this directory"
}

main "$@"
