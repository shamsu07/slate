package textdiff

import (
	"bytes"
	"fmt"
	"strings"
)

const defaultContextLines = 3
const maxDiffMatrixCells = 4_000_000

type opKind byte

const (
	opEqual  opKind = ' '
	opDelete opKind = '-'
	opAdd    opKind = '+'
)

type op struct {
	kind  opKind
	text  string
	oldNo int
	newNo int
}

func Unified(fromName, toName string, from, to []byte) string {
	diff, _ := UnifiedWithStatus(fromName, toName, from, to)
	return diff
}

func UnifiedWithStatus(fromName, toName string, from, to []byte) (string, bool) {
	var b strings.Builder
	fmt.Fprintf(&b, "--- %s\n", fromName)
	fmt.Fprintf(&b, "+++ %s\n", toName)
	if bytes.Equal(from, to) {
		return b.String(), false
	}

	fromLines := splitLines(from)
	toLines := splitLines(to)

	degraded := shouldUseReplacementDiff(fromLines, toLines)
	var ops []op
	if degraded {
		ops = annotate(replaceAllLines(fromLines, toLines))
	} else {
		ops = annotate(diffLines(fromLines, toLines))
	}

	changeIdxs := changeIndexes(ops)
	if len(changeIdxs) == 0 {
		return b.String(), degraded
	}

	for _, hunk := range buildHunks(ops, changeIdxs, defaultContextLines) {
		oldStart, oldCount, newStart, newCount := hunkHeader(hunk)
		fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", oldStart, oldCount, newStart, newCount)
		for _, line := range hunk {
			b.WriteByte(byte(line.kind))
			b.WriteString(line.text)
			if !strings.HasSuffix(line.text, "\n") {
				b.WriteByte('\n')
			}
		}
	}
	return b.String(), degraded
}

func splitLines(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	raw := bytes.SplitAfter(data, []byte("\n"))
	lines := make([]string, 0, len(raw))
	for _, line := range raw {
		if len(line) == 0 {
			continue
		}
		lines = append(lines, string(line))
	}
	return lines
}

func diffLines(a, b []string) []op {
	dp := make([][]int, len(a)+1)
	for i := range dp {
		dp[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
				continue
			}
			if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}

	var ops []op
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			ops = append(ops, op{kind: opEqual, text: a[i]})
			i++
			j++
		case j < len(b) && (i == len(a) || dp[i][j+1] > dp[i+1][j]):
			ops = append(ops, op{kind: opAdd, text: b[j]})
			j++
		case i < len(a):
			ops = append(ops, op{kind: opDelete, text: a[i]})
			i++
		}
	}
	return ops
}

func shouldUseReplacementDiff(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	return int64(len(a))*int64(len(b)) > maxDiffMatrixCells
}

func replaceAllLines(a, b []string) []op {
	ops := make([]op, 0, len(a)+len(b))
	for _, line := range a {
		ops = append(ops, op{kind: opDelete, text: line})
	}
	for _, line := range b {
		ops = append(ops, op{kind: opAdd, text: line})
	}
	return ops
}

func annotate(in []op) []op {
	out := make([]op, len(in))
	oldNo := 1
	newNo := 1
	for i, line := range in {
		out[i] = line
		switch line.kind {
		case opEqual:
			out[i].oldNo = oldNo
			out[i].newNo = newNo
			oldNo++
			newNo++
		case opDelete:
			out[i].oldNo = oldNo
			oldNo++
		case opAdd:
			out[i].newNo = newNo
			newNo++
		}
	}
	return out
}

func changeIndexes(ops []op) []int {
	var idxs []int
	for i, line := range ops {
		if line.kind != opEqual {
			idxs = append(idxs, i)
		}
	}
	return idxs
}

func buildHunks(ops []op, changes []int, context int) [][]op {
	if len(changes) == 0 {
		return nil
	}
	var hunks [][]op
	groupStart := changes[0]
	groupEnd := changes[0]
	for _, idx := range changes[1:] {
		if idx-groupEnd <= context*2 {
			groupEnd = idx
			continue
		}
		hunks = append(hunks, sliceHunk(ops, groupStart, groupEnd, context))
		groupStart = idx
		groupEnd = idx
	}
	hunks = append(hunks, sliceHunk(ops, groupStart, groupEnd, context))
	return hunks
}

func sliceHunk(ops []op, changeStart, changeEnd, context int) []op {
	start := max(changeStart-context, 0)
	end := min(changeEnd+context+1, len(ops))
	return ops[start:end]
}

func hunkHeader(hunk []op) (oldStart, oldCount, newStart, newCount int) {
	oldStart = firstLineNumber(hunk, true)
	newStart = firstLineNumber(hunk, false)
	oldCount = countLines(hunk, true)
	newCount = countLines(hunk, false)
	if oldStart == 0 {
		oldStart = 1
	}
	if newStart == 0 {
		newStart = 1
	}
	return oldStart, oldCount, newStart, newCount
}

func firstLineNumber(hunk []op, old bool) int {
	for _, line := range hunk {
		if old && line.oldNo > 0 {
			return line.oldNo
		}
		if !old && line.newNo > 0 {
			return line.newNo
		}
	}
	return 0
}

func countLines(hunk []op, old bool) int {
	count := 0
	for _, line := range hunk {
		if old && line.kind != opAdd {
			count++
		}
		if !old && line.kind != opDelete {
			count++
		}
	}
	return count
}
