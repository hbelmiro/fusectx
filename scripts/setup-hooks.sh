#!/bin/sh

set -e

echo "Setting up git hooks..."

# Use pre-commit if available
if command -v pre-commit >/dev/null 2>&1; then
    pre-commit install
    echo "Git hooks installed via pre-commit!"
else
    ln -sf ../../scripts/pre-commit .git/hooks/pre-commit
    echo "Git hooks installed via symlink!"
    echo "TIP: Install pre-commit for better hook management: pip install pre-commit"
fi
