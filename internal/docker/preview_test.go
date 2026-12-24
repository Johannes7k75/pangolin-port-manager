package docker

import (
	"os"
	"strings"
	"testing"

	"pangolin-port-manager/internal/models"
)

func diffText(c FileChange) string {
	signs := map[string]string{"add": "+", "del": "-", "same": " ", "gap": "~"}
	var b strings.Builder
	for _, l := range c.Diff {
		b.WriteString(signs[l.Kind] + strings.TrimSpace(l.Text) + "\n")
	}
	return b.String()
}

func TestPreviewChanges(t *testing.T) {
	source := "entryPoints:\n  web:\n    address: ':80'\nlog:\n  level: INFO\napi:\n  dashboard: true\n"
	cfg := fileConfig(t, source)
	rules := []models.PortRule{{Port: 25565, Protocol: models.ProtocolTCP, Enabled: true}}

	changes := PreviewChanges(rules, cfg)
	if len(changes) != 2 || changes[0].Path != cfg.ComposeOutPath || changes[1].Path != cfg.TraefikStaticConfigPath {
		t.Fatalf("unexpected files: %+v", changes)
	}
	if got := diffText(changes[0]); !strings.Contains(got, `+- "25565:25565/tcp"`) {
		t.Errorf("compose diff:\n%s", got)
	}
	want := " entryPoints:\n web:\n address: ':80'\n" +
		"+# pangolin-port-manager: managed entry point\n+tcp-25565:\n+address: :25565/tcp\n" +
		" log:\n level: INFO\n api:\n~\n"
	if got := diffText(changes[1]); got != want {
		t.Errorf("static diff:\n%s\nwant:\n%s", got, want)
	}
	if !changes[1].Reformatted {
		t.Error("the changed indentation is not reported")
	}
	if raw, _ := os.ReadFile(cfg.TraefikStaticConfigPath); string(raw) != source {
		t.Error("the preview changed the file")
	}
	if _, err := os.Stat(cfg.ComposeOutPath); err == nil {
		t.Error("the preview wrote the compose file")
	}
	path, content, ok, err := PreviewStaticConfig(rules, cfg)
	if err != nil || !ok || path != cfg.TraefikStaticConfigPath {
		t.Fatalf("%q %v %v", path, ok, err)
	}

	// The preview must be exactly what Apply writes, and nothing is left to do afterwards.
	if err := WriteComposeFile(rules, cfg); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(path); string(raw) != content {
		t.Errorf("Apply wrote\n%s\nthe preview showed\n%s", raw, content)
	}
	for _, c := range PreviewChanges(rules, cfg) {
		if len(c.Diff) > 0 || c.Reformatted || c.Error != "" {
			t.Errorf("changes after Apply: %+v", c)
		}
	}

	rules[0].Enabled = false
	for _, c := range PreviewChanges(rules, cfg) {
		if got := diffText(c); !strings.Contains(got, "\n-") {
			t.Errorf("%s: removal is missing in\n%s", c.Path, got)
		}
	}
}

func TestPreviewMarksTheRightComment(t *testing.T) {
	cfg := fileConfig(t, "entryPoints:\n  web:\n    address: ':80'\n")
	rules := []models.PortRule{
		{Port: 25, Protocol: models.ProtocolTCP, Enabled: true}, {Port: 26, Protocol: models.ProtocolTCP, Enabled: true},
	}
	if err := WriteComposeFile(rules, cfg); err != nil {
		t.Fatal(err)
	}
	rules[0].Enabled = false
	const comment = "# pangolin-port-manager: managed entry point\n"
	want := "-" + comment + "-tcp-25:\n-address: :25/tcp\n " + comment + " tcp-26:\n"
	if got := diffText(PreviewChanges(rules, cfg)[1]); !strings.Contains(got, want) {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestPreviewReportsConflict(t *testing.T) {
	cfg := fileConfig(t, "entryPoints:\n  tcp-25:\n    address: ':26'\n")
	rules := []models.PortRule{{Port: 25, Protocol: models.ProtocolTCP, Enabled: true}}
	if c := PreviewChanges(rules, cfg)[1]; !strings.Contains(c.Error, "conflicts") {
		t.Errorf("no conflict in %+v", c)
	}
}

func TestPreviewWithoutStaticFile(t *testing.T) {
	cfg := fileConfig(t, "")
	cfg.TraefikBaseCommands = []string{"--api.dashboard=true"}
	if _, _, ok, err := PreviewStaticConfig(nil, cfg); ok || err != nil {
		t.Errorf("%v %v", ok, err)
	}
	if n := len(PreviewChanges(nil, cfg)); n != 1 {
		t.Errorf("%d files, want only the compose file", n)
	}
}
