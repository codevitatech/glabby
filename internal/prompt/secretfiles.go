package prompt

import (
	"path"
	"sort"
	"strings"

	"gitlab.com/codevita-solutions/glabby/internal/model"
)

// SecretFile reports whether either side of a file's change looks secret, so
// a rename away from a secret name does not leak the old content.
func SecretFile(f model.FileDiff) bool {
	return (f.OldPath != "" && SecretLooking(f.OldPath)) || (f.NewPath != "" && SecretLooking(f.NewPath))
}

// SecretLooking reports whether a file path names something that usually holds
// credentials: .env files, keys, certificates, kubeconfigs. The review prompt
// leaves such files out unless the user chooses them.
func SecretLooking(p string) bool {
	p = strings.ToLower(strings.ReplaceAll(p, "\\", "/"))
	base := path.Base(p)
	for _, prefix := range []string{".env", "id_rsa", "id_ed25519", "id_ecdsa", "id_dsa", "kubeconfig", ".npmrc", ".netrc", "credentials", ".git-credentials", ".pgpass"} {
		if strings.HasPrefix(base, prefix) {
			return true
		}
	}
	if strings.Contains(base, ".tfstate") { // also .tfstate.backup
		return true
	}
	switch base {
	case ".htpasswd", ".vault-token", "secret.yaml", "secret.yml", "secrets.yaml", "secrets.yml", "secrets.json":
		return true
	}
	if strings.HasSuffix(base, ".json") && (strings.HasPrefix(base, "service-account") || strings.HasPrefix(base, "service_account") ||
		strings.HasSuffix(base, "-key.json") || strings.HasSuffix(base, "_key.json")) {
		return true
	}
	for _, suffix := range []string{".pem", ".key", ".p12", ".pfx", ".jks", ".keystore", ".env", ".tfvars", ".tfstate", ".ppk", ".p8", ".kdbx", ".gpg", ".asc"} {
		if strings.HasSuffix(base, suffix) {
			return true
		}
	}
	return p == "kube/config" || p == ".docker/config.json" || strings.HasSuffix(p, "/.docker/config.json") || strings.HasSuffix(p, "kube/config")
}

func testDataPath(p string) bool {
	p = strings.ToLower(strings.ReplaceAll(p, "\\", "/"))
	for _, seg := range strings.Split(p, "/") {
		if seg == "testdata" || seg == "fixtures" || seg == "__snapshots__" {
			return true
		}
	}
	return strings.HasSuffix(p, ".golden") || strings.HasSuffix(p, ".snap")
}

// dropOrder returns the indexes of files in the order the cap removes them:
// generated, then test data, then the rest, largest diff first within each
// class; chosen files go last.
func dropOrder(files []reviewFile, chosen map[string]bool) []int {
	order := make([]int, len(files))
	for i := range order {
		order[i] = i
	}
	class := func(f reviewFile) int {
		switch {
		case chosen[f.path]:
			return 3
		case f.generated:
			return 0
		case testDataPath(f.path):
			return 1
		}
		return 2
	}
	sort.SliceStable(order, func(a, b int) bool {
		fa, fb := files[order[a]], files[order[b]]
		if ca, cb := class(fa), class(fb); ca != cb {
			return ca < cb
		}
		return len(fa.body) > len(fb.body)
	})
	return order
}
