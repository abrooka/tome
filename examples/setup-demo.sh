#!/usr/bin/env sh
# Builds a throwaway TOME repository from the sample files in examples/demo.
#
# Usage: ./examples/setup-demo.sh [--force]
#   TOME_BIN=/path/to/tome ./examples/setup-demo.sh
#
# The work tree and remote store land in examples/.work, which Git ignores.
set -eu

examples_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
tome_bin=${TOME_BIN:-tome}
force=0

for arg in "$@"; do
    case "$arg" in
        --force) force=1 ;;
        *)
            echo "usage: $0 [--force]" >&2
            exit 2
            ;;
    esac
done

if ! command -v "$tome_bin" >/dev/null 2>&1; then
    echo "tome not found: $tome_bin" >&2
    echo "Build it with 'go build -o tome ./cmd/tome' or set TOME_BIN." >&2
    exit 1
fi

work_dir="$examples_dir/.work"
demo_dir="$work_dir/demo"
remote_dir="$work_dir/demo-remote"

if [ -e "$work_dir" ]; then
    if [ "$force" -ne 1 ]; then
        echo "Work directory already exists: $work_dir. Pass --force to recreate it." >&2
        exit 1
    fi
    rm -rf "$work_dir"
fi

mkdir -p "$demo_dir"
cp -R "$examples_dir/demo/." "$demo_dir/"

cd "$demo_dir"

"$tome_bin" init --remote "$remote_dir"
"$tome_bin" commit -m "Import brand assets and design notes"
first=$("$tome_bin" log --json -n 1 | sed -n 's/.*"hash": *"\([0-9a-f]*\)".*/\1/p')

# Second commit on main: adjust the palette and the logo mark.
cat > brand/palette.json <<'EOF'
{
  "name": "Northwind",
  "colors": {
    "ink": "#0f1c24",
    "cream": "#f4ead9",
    "accent": "#e4572e"
  }
}
EOF
cat > brand/logo.svg <<'EOF'
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 120 120" width="120" height="120">
  <rect width="120" height="120" rx="24" fill="#12212b"/>
  <path d="M32 88V32h10l36 40V32h10v56H78L42 48v40z" fill="#f6eedf"/>
</svg>
EOF
"$tome_bin" commit -m "Tune the palette and redraw the logo mark"
second=$("$tome_bin" log --json -n 1 | sed -n 's/.*"hash": *"\([0-9a-f]*\)".*/\1/p')

# Third commit on main: iterate on the hero scene.
cat > scenes/hero.svg <<'EOF'
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 640 360" width="640" height="360">
  <rect width="640" height="360" fill="#f4ead9"/>
  <circle cx="170" cy="180" r="96" fill="#d1495b"/>
  <path d="M300 260V100h32l128 120V100h32v160h-32L332 140v120z" fill="#12212b"/>
</svg>
EOF
cat >> notes/design-log.md <<'EOF'

## 2026-12-02

Hero scene is in. The accent reads warmer on the cream background.
EOF
"$tome_bin" commit -m "Iterate on the hero scene"

# Two extra branches for the graph view.
"$tome_bin" branch concept "$second"
"$tome_bin" branch archive "$first"

"$tome_bin" switch concept
cat > brand/palette.json <<'EOF'
{
  "name": "Northwind",
  "colors": {
    "ink": "#0f1c24",
    "cream": "#f4ead9",
    "accent": "#c8853f"
  }
}
EOF
cat > scenes/concept.svg <<'EOF'
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 640 360" width="640" height="360">
  <rect width="640" height="360" fill="#f6eedf"/>
  <circle cx="170" cy="180" r="110" fill="#c8853f"/>
  <path d="M300 260V100h32l128 120V100h32v160h-32L332 140v120z" fill="#0f1c24"/>
</svg>
EOF
"$tome_bin" commit -m "Explore a warmer concept palette"

cat > brand/logo.svg <<'EOF'
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 120 120" width="120" height="120">
  <rect width="120" height="120" rx="36" fill="#12212b"/>
  <path d="M32 88V32h10l36 40V32h10v56H78L42 48v40z" fill="#f6eedf"/>
</svg>
EOF
"$tome_bin" commit -m "Try a rounder mark for the concept branch"

# Back on main, leave a couple of edits uncommitted so the Source Control view
# has something to show.
"$tome_bin" switch main
cat > brand/palette.json <<'EOF'
{
  "name": "Northwind",
  "colors": {
    "ink": "#10202a",
    "cream": "#f4ead9",
    "accent": "#e4572e"
  }
}
EOF
cat > notes/review.md <<'EOF'
# Review notes

- Check the accent against the cream background at 50% zoom.
- Decide whether the concept branch keeps the rounder mark.
EOF

echo
echo "Demo repository ready:"
echo "  work tree: $demo_dir"
echo "  remote:    $remote_dir"
echo
echo "Branches: main (3 commits), concept (2 extra), archive (at the first commit)."
echo "Uncommitted: brand/palette.json modified, notes/review.md added."
echo
echo "Open it in VS Code:"
echo "  code \"$demo_dir\""
