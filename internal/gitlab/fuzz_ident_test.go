package gitlab

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/safecheck"
)

// FuzzIdentDecoderCases checks identifier fields in package, registry and
// server-info decoders even when a server inserts default-ignorable characters.
func FuzzIdentDecoderCases(f *testing.F) {
	names := []string{
		"packages",
		"group packages",
		"image repositories",
		"group image repositories",
		"image tags",
		"package",
		"server info",
	}
	cases := fuzzCases()
	for _, name := range names {
		tc := fuzzCaseByName(cases, name)
		fixture := firstNonEmpty(tc.gql, firstNonEmpty(tc.prot, tc.rest))
		body := fuzzFixture(f, fixture)
		if len(body) > 64<<10 {
			f.Fatalf("fixture %s exceeds the fuzz seed limit", fixture)
		}
		f.Add(name, body)
		poisonedBody := poisonFuzzIdentFixture(f, body)
		if len(poisonedBody) > 64<<10 {
			f.Fatalf("poisoned fixture %s exceeds the fuzz seed limit", fixture)
		}
		f.Add(name, poisonedBody)
	}

	newClient, current := fuzzServer(f)
	envs, prot := fuzzFixture(f, "environments.json"), fuzzFixture(f, "protected_environments.json")
	f.Fuzz(func(t *testing.T, name string, body []byte) {
		if len(body) > 64<<10 {
			t.Skip()
		}
		if !slices.Contains(names, name) {
			t.Skip()
		}
		tc := fuzzCaseByName(cases, name)
		current.Store(answersFor(tc, 200, body, envs, prot))
		got, err := tc.call(newClient())
		if err != nil {
			return
		}
		checkFuzzIdentFields(t, name, got)
	})
}

func fuzzCaseByName(cases []sanitiseCase, name string) sanitiseCase {
	i := slices.IndexFunc(cases, func(tc sanitiseCase) bool { return tc.name == name })
	if i < 0 {
		panic("missing fuzz decoder case")
	}
	return cases[i]
}

func poisonFuzzIdentFixture(f *testing.F, body []byte) []byte {
	f.Helper()
	var doc any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		f.Fatal("decode identifier fixture")
	}
	out, err := json.Marshal(poison(doc, "", "\u200b\u200d", false))
	if err != nil {
		f.Fatal("encode identifier fixture")
	}
	return out
}

func checkFuzzIdentFields(t *testing.T, name string, got any) {
	t.Helper()
	switch name {
	case "packages", "group packages":
		checkFuzzPackagePage(t, got)
	case "image repositories", "group image repositories":
		checkFuzzRepositoryPage(t, got)
	case "image tags":
		checkFuzzTagPage(t, got)
	case "package":
		checkFuzzPackageDetails(t, got)
	case "server info":
		checkFuzzServerInfo(t, got)
	default:
		t.Fatal("unexpected identifier decoder case")
	}
}

func checkFuzzIdentValue(t *testing.T, field, value string) {
	t.Helper()
	if bad := safecheck.Ident(value); bad != "" {
		t.Fatalf("%s contains unsafe identifier character %s", field, bad)
	}
}

func checkFuzzPackage(t *testing.T, prefix string, p model.Package) {
	t.Helper()
	for _, field := range []struct{ name, value string }{
		{"ID", p.ID},
		{"Name", p.Name},
		{"Version", p.Version},
		{"Type", p.Type},
		{"Status", p.Status},
		{"Ref", p.Ref},
		{"Author", p.Author},
		{"ProjectPath", p.ProjectPath},
	} {
		checkFuzzIdentValue(t, prefix+"."+field.name, field.value)
	}
	if bad := safecheck.Text(p.StatusText); bad != "" {
		t.Fatalf("%s.StatusText contains unsafe prose character %s", prefix, bad)
	}
	for i, tag := range p.Tags {
		checkFuzzIdentValue(t, prefix+".Tags["+strconv.Itoa(i)+"]", tag)
	}
}

func checkFuzzPackagePage(t *testing.T, got any) {
	t.Helper()
	page, ok := got.(model.Page[model.Package])
	if !ok {
		t.Fatal("package decoder returned an unexpected model")
	}
	for i, p := range page.Items {
		checkFuzzPackage(t, "Items["+strconv.Itoa(i)+"]", p)
	}
}

func checkFuzzRepositoryPage(t *testing.T, got any) {
	t.Helper()
	page, ok := got.(model.Page[model.ImageRepository])
	if !ok {
		t.Fatal("repository decoder returned an unexpected model")
	}
	for i, repo := range page.Items {
		prefix := "Items[" + strconv.Itoa(i) + "]"
		checkFuzzIdentValue(t, prefix+".ID", repo.ID)
		checkFuzzIdentValue(t, prefix+".Name", repo.Name)
		checkFuzzIdentValue(t, prefix+".Location", repo.Location)
		checkFuzzIdentValue(t, prefix+".Cleanup", repo.Cleanup)
		checkFuzzIdentValue(t, prefix+".ProjectPath", repo.ProjectPath)
	}
}

func checkFuzzTagPage(t *testing.T, got any) {
	t.Helper()
	page, ok := got.(model.Page[model.ImageTag])
	if !ok {
		t.Fatal("tag decoder returned an unexpected model")
	}
	for i, tag := range page.Items {
		prefix := "Items[" + strconv.Itoa(i) + "]"
		checkFuzzIdentValue(t, prefix+".Name", tag.Name)
		checkFuzzIdentValue(t, prefix+".Digest", tag.Digest)
		checkFuzzIdentValue(t, prefix+".Revision", tag.Revision)
		checkFuzzIdentValue(t, prefix+".Kind", tag.Kind)
	}
}

func checkFuzzPackageDetails(t *testing.T, got any) {
	t.Helper()
	details, ok := got.(model.PackageDetails)
	if !ok {
		t.Fatal("package details decoder returned an unexpected model")
	}
	checkFuzzPackage(t, "Package", details.Package)
	for i, version := range details.Versions {
		prefix := "Versions[" + strconv.Itoa(i) + "]"
		checkFuzzIdentValue(t, prefix+".ID", version.ID)
		checkFuzzIdentValue(t, prefix+".Version", version.Version)
	}
	for i, file := range details.Files {
		prefix := "Files[" + strconv.Itoa(i) + "]"
		checkFuzzIdentValue(t, prefix+".Name", file.Name)
		checkFuzzIdentValue(t, prefix+".SHA256", file.SHA256)
		checkFuzzIdentValue(t, prefix+".Channel", file.Channel)
	}
}

func checkFuzzServerInfo(t *testing.T, got any) {
	t.Helper()
	info, ok := got.(model.ServerInfo)
	if !ok {
		t.Fatal("server info decoder returned an unexpected model")
	}
	checkFuzzIdentValue(t, "Username", info.Username)
	checkFuzzIdentValue(t, "Version", info.Version)
}
