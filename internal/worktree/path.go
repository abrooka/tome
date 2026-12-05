package worktree

import (
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

var foldCaser = cases.Fold()

// NormalizePath returns the NFC form of p.
func NormalizePath(p string) string {
	return norm.NFC.String(p)
}

// FoldPath returns the NFC case-folded form used to detect path collisions.
func FoldPath(p string) string {
	return foldCaser.String(norm.NFC.String(p))
}
