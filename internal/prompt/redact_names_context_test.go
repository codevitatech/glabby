package prompt

import "testing"

// Go names its locals in camel case, so "db_password := x" and
// "db-password := x" are from a Makefile.
func TestMakefileDeclarationIsMasked(t *testing.T) {
	checkGone(t,
		[2]string{"db_password := swordfishing", "swordfishing"},
		[2]string{"+db_password := swordfishing", "swordfishing"},
		[2]string{"api_token := swordfishing", "swordfishing"},
		[2]string{"db-password := swordfishing", "swordfishing"},
	)
	checkUnchanged(t,
		"token := newToken",
		"apiToken := tok",
		"dbPassword := cfg.Password",
		"+	secretName := name",
		"-token := newToken",
		"--- dbPassword := cfg.Password",
	)
}
