#!/usr/bin/env sh
# Opens the TOME demo work tree in an isolated VS Code instance for screenshots.
#
# Builds the tome CLI, packages the Tome Graph extension, and starts VS Code
# with a private user data dir and extensions dir. The instance uses the English
# UI and loads only the Tome Graph extension; the built-in Git and GitHub
# extensions are disabled so the Source Control view shows Tome on its own.
#
# Generated state lives in examples/.screenshots, which Git ignores.
#
# Usage: ./examples/screenshots/launch.sh [--refresh-demo]
#        CODE_BIN=/path/to/code ./examples/screenshots/launch.sh
set -eu

script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
examples_dir=$(dirname -- "$script_dir")
repo_root=$(dirname -- "$examples_dir")

state_dir="$examples_dir/.screenshots"
bin_dir="$state_dir/bin"
data_dir="$state_dir/profile/data"
ext_dir="$state_dir/profile/extensions"
cache_dir="$state_dir/cache"

demo_dir="$examples_dir/.work/demo"
ext_source="$repo_root/integrations/vscode"
workspace_file="$script_dir/tome-shots.code-workspace"
tome_bin="$bin_dir/tome"
vsix="$cache_dir/tome-graph.vsix"
code_bin=${CODE_BIN:-code}

refresh_demo=0
for arg in "$@"; do
    case "$arg" in
        --refresh-demo) refresh_demo=1 ;;
        *)
            echo "usage: $0 [--refresh-demo]" >&2
            exit 2
            ;;
    esac
done

# Recreate the profile on every run so the window always starts from the same
# state: English UI, no previous tabs, no auxiliary bar and only this extension.
rm -rf "$state_dir/profile"
mkdir -p "$bin_dir" "$data_dir" "$ext_dir" "$cache_dir"

echo "Building tome CLI..."
( cd "$repo_root" && go build -o "$tome_bin" ./cmd/tome )

if [ "$refresh_demo" -eq 1 ] || [ ! -f "$demo_dir/.tome/config.toml" ]; then
    echo "Creating the demo repository..."
    USERNAME="Alex Chen" USER="Alex Chen" TOME_BIN="$tome_bin" \
        "$examples_dir/setup-demo.sh" --force
fi

# The extension reads "tome" from PATH. The launched VS Code process and its
# extension host inherit this PATH.
export PATH="$bin_dir:$PATH"

echo "Packaging the Tome Graph extension..."
(
    cd "$ext_source"
    if [ ! -d node_modules ]; then
        npm install
    fi
    npm run compile
    npx --yes @vscode/vsce package --out "$vsix"
)

echo "Unpacking the extension into the isolated profile..."
package_version=$(node -p "require('$ext_source/package.json').version")
package_name=$(node -p "require('$ext_source/package.json').name")
package_publisher=$(node -p "require('$ext_source/package.json').publisher")
extension_dir="$ext_dir/$package_publisher.$package_name-$package_version"

mkdir -p "$extension_dir"

unpack_dir="$cache_dir/unpacked"
rm -rf "$unpack_dir"
mkdir -p "$unpack_dir"
unzip -q "$vsix" -d "$unpack_dir"
cp -R "$unpack_dir/extension/." "$extension_dir/"

"$code_bin" \
    --user-data-dir "$data_dir" \
    --extensions-dir "$ext_dir" \
    --locale=en \
    --disable-workspace-trust \
    --disable-extension vscode.git \
    --disable-extension vscode.github \
    --disable-extension vscode.github-authentication \
    --disable-extension GitHub.copilot-chat \
    --disable-extension TypeScriptTeam.jsts-chat-features \
    --new-window \
    "$workspace_file" >/dev/null 2>&1 &

echo
echo "Screenshot instance launched."
echo "  workspace: $workspace_file"
echo "  profile:   $state_dir/profile"
echo
echo "Open the graph from the Tome status bar item, or run"
echo "  Tome: Show Repository Graph"
echo "in the Command Palette."
