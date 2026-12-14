package config

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

type updateKeepCase struct {
	name        string
	missing     bool
	initial     string
	mutate      func(*Config) error
	wantContain []string
	wantAbsent  []string
	check       func(*testing.T, string, *Config)
}

func TestUpdateKeepsCommentsAndUnknownKeys(t *testing.T) {
	for _, tc := range append(updateKeepCases(), reviewKeepCases()...) {
		t.Run(tc.name, func(t *testing.T) {
			runUpdateKeepCase(t, tc)
		})
	}
}

func runUpdateKeepCase(t *testing.T, tc updateKeepCase) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if !tc.missing {
		if err := os.WriteFile(path, []byte(tc.initial), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := Update(path, tc.mutate); err != nil {
		t.Fatalf("Update: %v", err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, want 0600", fi.Mode().Perm())
	}
	rawBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw := string(rawBytes)
	for _, s := range tc.wantContain {
		if !strings.Contains(raw, s) {
			t.Errorf("saved YAML missing %q:\n%s", s, raw)
		}
	}
	for _, s := range tc.wantAbsent {
		if strings.Contains(raw, s) {
			t.Errorf("saved YAML unexpectedly contains %q:\n%s", s, raw)
		}
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load after Update: %v\n%s", err, raw)
	}
	if tc.check != nil {
		tc.check(t, raw, got)
	}
}

func updateKeepCases() []updateKeepCase {
	return []updateKeepCase{
		{
			name: "comment above a context kept after set-context",
			initial: "current-context: work\ncontexts:\n" +
				"  # work production gitlab\n  - name: work\n    host: gitlab.com\n" +
				"  # personal gitlab\n  - name: home\n    host: git.example.com\n",
			mutate: func(c *Config) error {
				c.Upsert(Context{Name: "work", Host: "gitlab.com", Project: "group/proj", PollInterval: 10 * time.Second})
				c.Upsert(Context{Name: "corp", Host: "git.corp.example"})
				return nil
			},
			wantContain: []string{
				"# work production gitlab",
				"# personal gitlab",
				"project: group/proj",
				"name: corp",
			},
			check: func(t *testing.T, _ string, got *Config) {
				if len(got.Contexts) != 3 || got.Contexts[0].Project != "group/proj" || got.Contexts[2].Name != "corp" {
					t.Fatalf("unexpected contexts: %+v", got.Contexts)
				}
			},
		},
		{
			name: "unknown top-level key kept",
			initial: "current-context: work\n" +
				"# future block comment\nfuture_feature:\n  enabled: true # keep inline\n  modes: [fast, safe]\n" +
				"contexts:\n  - name: work\n    host: gitlab.com\n",
			mutate: func(c *Config) error {
				c.Theme = "ocean-depths"
				return nil
			},
			wantContain: []string{
				"# future block comment",
				"future_feature:",
				"enabled: true",
				"# keep inline",
				"theme: ocean-depths",
			},
			check: func(t *testing.T, raw string, got *Config) {
				if got.Theme != "ocean-depths" {
					t.Fatalf("Theme = %q, want ocean-depths", got.Theme)
				}
				assertUnknownMapKey(t, raw, "future_feature")
			},
		},
		{
			name: "unknown key inside a context kept",
			initial: "current-context: work\ncontexts:\n" +
				"  - name: work\n    host: gitlab.com\n    future_ctx_opt: turbo # ctx opt comment\n",
			mutate: func(c *Config) error {
				ctx, err := c.Get("work")
				if err != nil {
					return err
				}
				ctx.Project = "group/sub/proj"
				c.Upsert(ctx)
				return nil
			},
			wantContain: []string{
				"future_ctx_opt: turbo",
				"# ctx opt comment",
				"project: group/sub/proj",
			},
			check: func(t *testing.T, raw string, got *Config) {
				if got.Contexts[0].Project != "group/sub/proj" {
					t.Fatalf("Project = %q", got.Contexts[0].Project)
				}
				assertUnknownContextKey(t, raw, "work", "future_ctx_opt", "turbo")
			},
		},
		{
			name: "deleting a context removes it and its comments",
			initial: "current-context: work\ncontexts:\n" +
				"  # drop first context comment\n  - name: oldfirst\n    host: old.example.com\n" +
				"  # keep work context comment\n  - name: work\n    host: gitlab.com\n" +
				"  # drop staging head comment\n  - name: staging # drop staging inline\n    host: staging.example.com # drop host inline\n    # drop staging foot comment\n",
			mutate: func(c *Config) error {
				if err := c.Delete("oldfirst"); err != nil {
					return err
				}
				return c.Delete("staging")
			},
			wantContain: []string{
				"# keep work context comment",
				"name: work",
			},
			wantAbsent: []string{
				"oldfirst",
				"# drop first context comment",
				"staging",
				"# drop staging head comment",
				"# drop staging inline",
				"# drop host inline",
				"# drop staging foot comment",
			},
		},
		{
			name: "current-context change keeps file comments",
			initial: "# Top file header\n\n" +
				"# Active context selection\ncurrent-context: work # inline current\n" +
				"contexts:\n  # work target\n  - name: work\n    host: gitlab.com\n" +
				"  # home target\n  - name: home\n    host: git.example.com\n\n" +
				"# Bottom file footer\n",
			mutate: func(c *Config) error {
				return c.Use("home")
			},
			wantContain: []string{
				"# Top file header",
				"# Active context selection",
				"# inline current",
				"# work target",
				"# home target",
				"# Bottom file footer",
				"current-context: home",
			},
			check: func(t *testing.T, _ string, got *Config) {
				if got.CurrentContext != "home" {
					t.Fatalf("CurrentContext = %q, want home", got.CurrentContext)
				}
			},
		},
		{
			name: "file with aliases falls back",
			initial: "# alias file comment\ndefaults: &def\n  host: gitlab.com\n" +
				"current-context: work\ncontexts:\n  - <<: *def\n    name: work\n",
			mutate: func(c *Config) error {
				c.Theme = "ocean-depths"
				return nil
			},
			wantContain: []string{
				"current-context: work",
				"host: gitlab.com",
				"theme: ocean-depths",
			},
			wantAbsent: []string{
				"&def",
				"*def",
				"defaults:",
				"# alias file comment",
			},
		},
		roundTripKeepCase(),
		{
			name:    "empty file still works",
			initial: "",
			mutate: func(c *Config) error {
				c.Upsert(Context{Name: "work", Host: "gitlab.com"})
				return nil
			},
			wantContain: []string{"current-context: work", "host: gitlab.com"},
		},
		{
			name:    "missing file still works",
			missing: true,
			mutate: func(c *Config) error {
				c.Upsert(Context{Name: "work", Host: "gitlab.com"})
				return nil
			},
			wantContain: []string{"current-context: work", "host: gitlab.com"},
		},
	}
}

func roundTripKeepCase() updateKeepCase {
	var wantRoundTrip Config
	return updateKeepCase{
		name: "round trip equals struct",
		initial: "# file comment\ncurrent-context: work\n" +
			"theme: dark\ncelebrate_sound: true\nexperimental: [one]\n" +
			"ai:\n  command: [claude, '{prompt}']\n  workdir: /tmp\n" +
			"unknown_root: keep-me\n" +
			"contexts:\n  # work ctx\n  - name: work\n    host: gitlab.com\n    project: old/proj\n    unknown_ctx: 7\n" +
			"  - name: rename-me\n    host: old.example.com\n",
		mutate: func(c *Config) error {
			c.Theme = ""
			c.CelebrateSound = false
			c.Experimental = nil
			c.AI = AIConfig{}
			c.DownloadDir = "/downloads"
			c.Telemetry = "off"
			c.Upsert(Context{Name: "work", Host: "gitlab.com", PollInterval: 8 * time.Second})
			if err := c.Delete("rename-me"); err != nil {
				return err
			}
			c.Upsert(Context{Name: "renamed", Host: "new.example.com", RegistryHost: "reg.corp.example:5000"})
			wantRoundTrip = cloneConfigValue(c)
			return nil
		},
		wantContain: []string{
			"# file comment",
			"# work ctx",
			"unknown_root: keep-me",
			"unknown_ctx: 7",
		},
		wantAbsent: []string{
			"theme:",
			"celebrate_sound:",
			"experimental:",
			"ai:",
			"project: old/proj",
			"rename-me",
		},
		check: func(t *testing.T, _ string, got *Config) {
			if !reflect.DeepEqual(got, &wantRoundTrip) {
				t.Fatalf("round trip = %+v, want %+v", got, &wantRoundTrip)
			}
		},
	}
}

func TestSaveFreshConfigRewritesPlainYAML(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	seed := "# old comment\nunknown_key: 123\ncurrent-context: old\ncontexts:\n  - name: old\n    host: gitlab.com\n"
	if err := os.WriteFile(path, []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	fresh := &Config{}
	fresh.Upsert(Context{Name: "work", Host: "gitlab.com"})
	if err := fresh.Save(path); err != nil {
		t.Fatalf("Save: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "unknown_key") || strings.Contains(string(raw), "# old comment") {
		t.Fatalf("fresh Save kept old document content:\n%s", raw)
	}
}

func TestUpdateSymlinkKeepsCommentsAndUnknownKeys(t *testing.T) {
	link, target := dotfiles(t)
	seed := "# dotfile comment\nfuture_dotfile: yes\ncurrent-context: work\ncontexts:\n  - name: work\n    host: gitlab.com\n"
	if err := os.WriteFile(target, []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Update(link, func(c *Config) error {
		c.Theme = "ocean-depths"
		return nil
	}); err != nil {
		t.Fatalf("Update symlink: %v", err)
	}
	fi, err := os.Lstat(link)
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("link replaced: %v %v", fi, err)
	}
	raw, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# dotfile comment", "future_dotfile: yes", "theme: ocean-depths"} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("target missing %q:\n%s", want, raw)
		}
	}
}

func TestUpdateKeepsUnknownAIKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	seed := "ai:\n  workdir: /tmp\n  future_ai: keep\ncurrent-context: work\ncontexts:\n  - name: work\n    host: gitlab.com\n"
	if err := os.WriteFile(path, []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Update(path, func(c *Config) error {
		c.AI = AIConfig{}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), "workdir") || !strings.Contains(string(raw), "future_ai: keep") {
		t.Fatalf("unexpected ai merge:\n%s", raw)
	}
}

// A file just below maxYAMLNodes loads; when the merge pushes it past the cap
// the save falls back to a plain marshal, so the next Load still works.
func TestUpdateFallsBackPastNodeCap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	nearCap := "unknown_list:\n" + strings.Repeat("  - item\n", 9985) + "contexts:\n  - name: a\n    host: gitlab.com\n"
	if err := os.WriteFile(path, []byte(nearCap), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err != nil {
		t.Fatalf("Load before Update: %v", err)
	}
	if err := Update(path, func(c *Config) error {
		c.Upsert(Context{Name: "b", Host: "git.example.com", Project: "g/p"})
		return nil
	}); err != nil {
		t.Fatalf("Update near cap: %v", err)
	}
	got, err := Load(path)
	if err != nil || len(got.Contexts) != 2 {
		t.Fatalf("Load after near-cap Update: %+v, %v", got, err)
	}
	if raw, _ := os.ReadFile(path); strings.Contains(string(raw), "unknown_list") {
		t.Fatal("fallback kept the unknown list")
	}
}

// yaml.v3 writes a line comment before an anchor in a way it cannot read back;
// the save must notice and fall back instead of writing an unloadable file.
func TestUpdateFallsBackWhenMergeDoesNotReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("contexts: # x\nunknown: &a\n  k: v\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Update(path, func(c *Config) error { c.Theme = "t2"; return nil }); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || got.Theme != "t2" {
		t.Fatalf("Load after Update: %+v, %v", got, err)
	}
}

func reviewKeepCases() []updateKeepCase {
	scalarList := "# header\nexperimental:\n  # about one\n  - one\n  # about two\n  - two\n  - three\n"
	return []updateKeepCase{
		{
			name:    "removing the first scalar list item keeps the others' comments",
			initial: scalarList,
			mutate: func(c *Config) error {
				c.Experimental = []string{"two", "three"}
				return nil
			},
			wantContain: []string{"# about two", "# header"},
			wantAbsent:  []string{"# about one", "- one"},
			check: func(t *testing.T, raw string, got *Config) {
				if !regexp.MustCompile(`# about two\s*\n\s*- two`).MatchString(raw) {
					t.Fatalf("comment not on its item:\n%s", raw)
				}
				if !reflect.DeepEqual(got.Experimental, []string{"two", "three"}) {
					t.Fatalf("Experimental = %v", got.Experimental)
				}
			},
		},
		{
			name:        "dropping the first root key keeps its head comment",
			initial:     "# the theme block\ntheme: dark\ncurrent-context: work\ncontexts:\n  - name: work\n    host: gitlab.com\n",
			mutate:      func(c *Config) error { c.Theme = ""; return nil },
			wantContain: []string{"# the theme block"},
			wantAbsent:  []string{"theme:"},
		},
		{
			name:        "dropping the only root key keeps the file header",
			initial:     "# keep me\ntheme: dark\n",
			mutate:      func(c *Config) error { c.Theme = ""; return nil },
			wantContain: []string{"# keep me"},
			wantAbsent:  []string{"theme:"},
		},
		{
			name:    "comment-only file keeps its comment",
			initial: "# just a comment\n",
			mutate: func(c *Config) error {
				c.Upsert(Context{Name: "work", Host: "gitlab.com"})
				return nil
			},
			wantContain: []string{"# just a comment", "name: work"},
		},
	}
}

func cloneConfigValue(c *Config) Config { return normalizeConfig(c) }

func assertUnknownMapKey(t *testing.T, raw, key string) {
	t.Helper()
	var m map[string]any
	if err := yaml.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("unmarshal generic map: %v", err)
	}
	if _, ok := m[key]; !ok {
		t.Fatalf("top-level key %q lost in:\n%s", key, raw)
	}
}

func assertUnknownContextKey(t *testing.T, raw, ctxName, key, want string) {
	t.Helper()
	var m struct {
		Contexts []map[string]any `yaml:"contexts"`
	}
	if err := yaml.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("unmarshal contexts map: %v", err)
	}
	for _, ctx := range m.Contexts {
		if ctx["name"] == ctxName {
			if got, _ := ctx[key].(string); got != want {
				t.Fatalf("context %q key %q = %v, want %q", ctxName, key, ctx[key], want)
			}
			return
		}
	}
	t.Fatalf("context %q not found", ctxName)
}
