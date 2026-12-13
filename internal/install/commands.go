package install

import "strings"

// npmName splits "@scope/name" into the scope flag name and the package;
// a name without a scope has none. A second "/" or a stray "@" is unsafe.
func (b *builder) npmName() (name, scope string) {
	n := b.p.Name
	if !strings.HasPrefix(n, "@") {
		return b.seg(n), ""
	}
	sc, rest, ok := strings.Cut(n[1:], "/")
	if !ok || !validSegment(sc) || !validSegment(rest) {
		b.fail()
		return "", ""
	}
	return n, "@" + sc
}

func (b *builder) npm() []Form {
	name, scope := b.npmName()
	v := b.ver(semverRe)
	if namesArchive(v) || namesArchive(name) {
		b.fail()
	}
	registry := "--registry="
	if scope != "" {
		registry = "--" + scope + ":registry="
	}
	return []Form{form("npm", "npm install %s@%s %s%s/npm/", name, v, registry, b.base())}
}

func (b *builder) nuget() []Form {
	return []Form{form("dotnet", "dotnet add package %s --version %s --source %s/nuget/index.json",
		b.seg(b.p.Name), b.ver(nugetRe), b.base())}
}

// mavenName splits "com/example/app" into group "com.example" and artifact "app".
func (b *builder) mavenName() (group, artifact string) {
	i := strings.LastIndexByte(b.p.Name, '/')
	if i < 0 {
		b.fail()
		return "", ""
	}
	g := strings.ReplaceAll(b.path(b.p.Name[:i]), "/", ".")
	if strings.Contains(g, "..") || strings.HasSuffix(g, ".") { // a segment that ends with a dot
		b.fail()
	}
	return g, b.seg(b.p.Name[i+1:])
}

func (b *builder) maven() []Form {
	g, a := b.mavenName()
	v := b.seg(b.p.Version)
	if !validMavenVersion(v) {
		b.fail()
	}
	return []Form{
		snippet("maven", "pom.xml", "<dependency><groupId>%s</groupId><artifactId>%s</artifactId><version>%s</version></dependency>", g, a, v),
		// The spaces inside the parentheses are a guard, not style: pasted into zsh,
		// implementation("oe:cmd:1") is a glob qualifier that runs cmd when a file
		// named "implementation" exists; a space after "(" makes zsh stop with
		// "unknown file attribute". Valid Groovy and Kotlin.
		snippet("gradle", "build.gradle", `implementation( "%s:%s:%s" )`, g, a, v),
	}
}

func (b *builder) pypi() []Form {
	name := b.seg(b.p.Name)
	v := b.seg(b.p.Version)
	if !validPyPI(v) {
		b.fail()
	}
	base := b.base()
	// The token is not in the argv of pip or of any child. A URL with the token
	// is passed to the child pip that builds an sdist (a direct-URL dependency of
	// a wheel; pip 23.0.1, 26.3). So the index URL has no credentials and pip reads
	// them from a netrc (pip's requests honours NETRC, children inherit it). printf
	// is a shell builtin, so the token is not in an argv either. The subshell keeps
	// the trap and the variable out of the user's shell.
	h := strings.TrimPrefix(base, "https://")
	return []Form{form("pip", `(f=$(mktemp) && trap 'rm -f "$f"' EXIT && trap 'exit 130' INT HUP TERM && printf 'machine %%s login __token__ password %%s\n' %s "$GITLAB_TOKEN" >| "$f" && NETRC="$f" PIP_INDEX_URL="https://%s/pypi/simple" pip install --only-binary=:all: %s==%s)`,
		netrcHost(h), h, name, v)}
}

// netrcHost is the host of a validated host[:port], without the port: netrc
// matches the host name only.
func netrcHost(hostport string) string {
	h, _, _ := strings.Cut(hostport, "/")
	h, _, _ = strings.Cut(h, ":")
	return h
}

// composer names are exactly vendor/name.
func (b *builder) composer() []Form {
	n := b.path(b.p.Name)
	if strings.Count(n, "/") != 1 {
		b.fail()
	}
	return []Form{noted("composer", "composer require %s:%s", n, b.seg(b.p.Version))}
}

// conan: only name/version recipes (no user/channel) are supported.
func (b *builder) conan() []Form {
	return []Form{noted("conan", "conan install --requires=%s/%s -r gitlab", b.seg(b.p.Name), b.ver(conanRe))}
}

func (b *builder) helm() []Form {
	return []Form{form("helm", "helm pull %s --version %s --repo %s/helm/%s",
		b.seg(b.p.Name), b.ver(helmRe), b.base(), b.seg(b.f.Channel))}
}

// golang names must live on this host: the command goes through the
// project's own proxy only when the module path says so.
func (b *builder) golang() []Form {
	n := b.path(b.p.Name)
	if !validHost(b.host) || !strings.HasPrefix(n, hostOnly(b.host)+"/") {
		b.fail()
	}
	f := form("go", "go get %s@%s", n, b.ver(goVerRe))
	f.Note = "set GOPRIVATE=" + hostOnly(b.host) + " first" // else the path goes to the public proxy
	return []Form{f}
}

func (b *builder) cargo() []Form {
	return []Form{noted("cargo", "cargo add %s@%s --registry gitlab", b.seg(b.p.Name), b.ver(semverRe))}
}

// generic sends the token as a curl config line read from stdin (-K -): printf
// is a builtin in sh, bash, zsh and dash, so the token is in no argv. "user"
// acts like -u, which curl does not send on after a redirect to another host
// (a -H header would).
// -o names the saved file after the package, so a publisher's file name alone
// (Makefile, go.mod) never picks what is overwritten.
func (b *builder) generic() []Form {
	name, version, file := b.seg(b.p.Name), b.seg(b.p.Version), b.seg(b.f.Name)
	out := name + "-" + version + "-" + file
	if !validSegment(out) { // one short segment, never a leading "-" or "."
		b.fail()
	}
	return []Form{form("curl", `printf 'user = "__token__:%%s"\n' "$GITLAB_TOKEN" | curl -fL -K - -o %s %s/generic/%s/%s/%s`,
		out, b.base(), name, version, file)}
}

// terraform names the module by the top-level group of the project path. The
// text has two lines joined by "\n".
func (b *builder) terraform() []Form {
	root, _, ok := strings.Cut(b.p.ProjectPath, "/")
	if !ok || !validHost(b.host) || !strings.Contains(b.host, ".") || !tfNameRe.MatchString(b.p.Name) {
		b.fail()
	}
	return []Form{snippetPlain("terraform", "main.tf", "source = \"%s/%s/%s\"\nversion = \"%s\"",
		b.host, b.seg(root), b.path(b.p.Name), b.ver(semverRe))}
}
