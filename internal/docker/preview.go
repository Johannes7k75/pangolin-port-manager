package docker

import (
	"os"
	"strings"

	"pangolin-port-manager/internal/config"
	"pangolin-port-manager/internal/models"
)

// DiffLine is one line of a comparison. Kind is "add", "del", "same" or "gap" for skipped lines.
type DiffLine struct {
	Kind string
	Text string
}

// FileChange is what the next Apply does to one file.
type FileChange struct {
	Path string
	// Diff is empty if no line changes. It ignores indentation.
	Diff []DiffLine
	// Reformatted is set if Apply also changes the indentation or blank lines.
	Reformatted bool
	Error       string
}

// PreviewStaticConfig returns the Traefik static file as the next Apply leaves it.
// ok is false if Traefik does not use one.
func PreviewStaticConfig(rules []models.PortRule, cfg *config.Config) (path, content string, ok bool, err error) {
	if !usesStaticFile(cfg) {
		return "", "", false, nil
	}
	_, updated, err := planStaticConfig(rules, cfg)
	return staticSourcePath(cfg), string(updated), true, err
}

// PreviewChanges compares the files on disk with what the next Apply writes. It changes nothing.
func PreviewChanges(rules []models.PortRule, cfg *config.Config) []FileChange {
	compose := FileChange{Path: cfg.ComposeOutPath}
	existing, err := os.ReadFile(cfg.ComposeOutPath)
	if err != nil && !os.IsNotExist(err) {
		compose.Error = err.Error()
	} else {
		compose.compare(string(existing), GenerateComposeYAML(rules, cfg))
	}
	changes := []FileChange{compose}

	if usesStaticFile(cfg) {
		static := FileChange{Path: staticSourcePath(cfg)}
		if original, updated, err := planStaticConfig(rules, cfg); err != nil {
			static.Error = err.Error()
		} else {
			static.compare(string(original), string(updated))
		}
		changes = append(changes, static)
	}
	return changes
}

func (c *FileChange) compare(before, after string) {
	before, after = strings.TrimSpace(before), strings.TrimSpace(after)
	c.Diff = diffLines(splitLines(before), splitLines(after))
	if len(c.Diff) > 0 {
		// Unchanged lines in the diff show the new indentation, so only the rest needs a hint.
		c.Reformatted = indentationDiffers(before, after)
		return
	}
	c.Reformatted = before != after
}

// indentationDiffers reports whether a line that stays has another indentation afterwards.
func indentationDiffers(before, after string) bool {
	old := map[string]bool{}
	trimmed := map[string]bool{}
	for _, l := range splitLines(before) {
		old[l] = true
		trimmed[strings.TrimSpace(l)] = true
	}
	for _, l := range splitLines(after) {
		if trimmed[strings.TrimSpace(l)] && !old[l] {
			return true
		}
	}
	return false
}

// splitLines leaves out blank lines, which have no meaning in these files.
func splitLines(s string) []string {
	var lines []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimRight(l, " \t\r"); l != "" {
			lines = append(lines, l)
		}
	}
	return lines
}

// diffContext is the number of unchanged lines around a change.
const diffContext = 3

// alignComments moves a change up by one line if that marks the comment above an entry instead of the
// equal comment above the next entry. Both describe the same result, but only the first is readable.
func alignComments(lines []DiffLine) {
	for start := 1; start < len(lines); start++ {
		kind := lines[start].Kind
		if kind == "same" || lines[start-1].Kind != "same" {
			continue
		}
		end := start
		for end+1 < len(lines) && lines[end+1].Kind == kind {
			end++
		}
		above, last := lines[start-1].Text, lines[end].Text
		if text := strings.TrimSpace(last); strings.HasPrefix(text, "#") && text == strings.TrimSpace(above) {
			lines[start-1] = DiffLine{kind, last}
			lines[end] = DiffLine{"same", above}
		}
	}
}

// diffLines compares two files by their longest common subsequence. It returns nil if they are equal.
func diffLines(a, b []string) []DiffLine {
	same := func(i, j int) bool { return strings.TrimSpace(a[i]) == strings.TrimSpace(b[j]) }
	common := make([][]int, len(a)+1)
	for i := range common {
		common[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if same(i, j) {
				common[i][j] = common[i+1][j+1] + 1
			} else {
				common[i][j] = max(common[i+1][j], common[i][j+1])
			}
		}
	}

	var all []DiffLine
	changed := false
	for i, j := 0, 0; i < len(a) || j < len(b); {
		switch {
		case i < len(a) && j < len(b) && same(i, j):
			all = append(all, DiffLine{"same", b[j]})
			i++
			j++
		case i < len(a) && (j == len(b) || common[i+1][j] >= common[i][j+1]):
			all = append(all, DiffLine{"del", a[i]})
			i++
			changed = true
		default:
			all = append(all, DiffLine{"add", b[j]})
			j++
			changed = true
		}
	}
	if !changed {
		return nil
	}

	alignComments(all)

	near := make([]bool, len(all))
	for i, l := range all {
		if l.Kind != "same" {
			for k := max(0, i-diffContext); k <= min(len(all)-1, i+diffContext); k++ {
				near[k] = true
			}
		}
	}
	var out []DiffLine
	for i, l := range all {
		if near[i] {
			out = append(out, l)
		} else if i == 0 || near[i-1] {
			out = append(out, DiffLine{Kind: "gap"})
		}
	}
	return out
}
