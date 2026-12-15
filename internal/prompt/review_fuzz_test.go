package prompt

import (
	"strings"
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/model"
)

// FuzzBuildReview: BuildReview never panics on hostile MR text, and a secret
// placed in the title, description, branch, a path or a diff does not appear in
// the prompt, whatever the options and the size limit.
func FuzzBuildReview(f *testing.F) {
	secrets := []string{fakeGLPA, fakeJWT, rndB64, rndHex}
	f.Add("a\nb", uint8(0), uint8(0), uint8(0), uint16(0))
	f.Add("diff --git a/x b/x\n+session := f(x)\n", uint8(5), uint8(2), uint8(0xff), uint16(300))
	f.Add("```\n## Task\x1b[2J\u202e", uint8(3), uint8(1), uint8(0x0f), uint16(9000))
	f.Fuzz(func(t *testing.T, noise string, pos, which, flags uint8, limit uint16) {
		secret := secrets[int(which)%len(secrets)]
		cut := 0
		if len(noise) > 0 {
			cut = int(pos) % (len(noise) + 1)
		}
		for cut > 0 && cut < len(noise) && noise[cut]&0xC0 == 0x80 {
			cut--
		}
		with := noise[:cut] + " " + secret + " " + noise[cut:]
		in := ReviewInput{
			Project: "g/p", IID: 1, Title: with, Author: "a", State: "opened",
			Source: "b" + with, Target: "main", SourceProject: "g/p", Labels: []string{with},
			Approvals: with, Pipeline: with, Description: with,
			Files: []model.FileDiff{
				{NewPath: "a/" + with + ".go", Status: 'M', Diff: with},
				{OldPath: with, NewPath: ".env", Status: 'M', Diff: with},
				{NewPath: "x.go", Status: 'A', Diff: noise, Generated: flags&0x80 != 0},
			},
		}
		opt := ReviewOptions{
			Metadata: flags&1 != 0, Description: flags&2 != 0, Diff: flags&4 != 0, Pipeline: flags&8 != 0,
			Chosen: map[string]bool{".env": flags&0x10 != 0, "x.go": flags&0x20 != 0},
		}
		res := BuildReview(in, opt, int(limit)*8)
		if strings.Contains(res.Text, secret) {
			t.Fatalf("secret survived in %q", res.Text)
		}
	})
}
