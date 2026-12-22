package prompt

import (
	"strings"
	"testing"
	"time"
)

// The findings of the review of #286. SEC is the planted secret.

func assertHidesSEC(t *testing.T, cases []string) {
	t.Helper()
	for _, c := range cases {
		in := strings.ReplaceAll(c, "SEC", secretSEC)
		if out, _ := Redact(in); secretSurvives(out, secretSEC) {
			t.Errorf("Redact(%q) = %q shows the secret", in, out)
		}
		assertExtraOnlyAdds(t, in)
	}
}

func assertReadable(t *testing.T, cases []string) {
	t.Helper()
	for _, in := range cases {
		if out, n := Redact(in); out != in || n != 0 {
			t.Errorf("Redact(%q) = %q (%d), want it unchanged", in, out, n)
		}
	}
}

// A run of backslashes is counted once: these took a minute.
func TestRedactCommandLineBackslashRunsAreLinear(t *testing.T) {
	for _, head := range []string{"--token ", "_auth=", `["token"]=1`, "echo x"} {
		build := func(n int) string {
			return head + strings.Repeat(`\`, n) + " | docker login --password-stdin"
		}
		checkGrowth(t, build(32<<10), build(128<<10), 8, 50*time.Millisecond)
	}
	assertHidesSEC(t, []string{`tool --token a\\\ SEC`, "tool --token a\\\\\\\nSEC"})
}

// A backslash before the line end ends the word there: the indented line is
// another word.
func TestRedactContinuedValueEndsAtTheLine(t *testing.T) {
	in, want := "tool --password a\\\n  host", "tool --password [MASKED]\\\n  host"
	if got, _ := Redact(in); got != want {
		t.Errorf("Redact(%q) = %q, want %q", in, got, want)
	}
}

func TestRedactCommandGluedToText(t *testing.T) {
	assertHidesSEC(t, []string{
		"OUT=$(docker login -p SEC)",
		`RESULT="$(mysql -uroot -pSEC -e x)"`,
		`CMD="docker login -p SEC"`,
		`{"cmd":"mysql -uroot -pSEC"}`,
		`"Cmd":["mysql","-uroot","-pSEC"]`,
		`exec.Command("docker", "login", "-p", "SEC")`,
		`subprocess.run(["docker", "login", "-p", "SEC"])`,
		`os.system("docker login -p SEC")`,
		`rsync --rsh="sshpass -p SEC ssh" a b`,
		"\t@docker login -p SEC",
		"\t-docker login -p SEC",
		"\t@echo SEC | docker login --password-stdin",
		"docker.exe login -p SEC",
		"mysql.exe -pSEC",
		"Docker login -p SEC",
		"OUT=$(echo SEC | docker login --password-stdin)",
		"echo SEC:echo | docker login --password-stdin",
		"echo SEC x/echo | docker login --password-stdin",
	})
}

func TestRedactCommandLineInDiffs(t *testing.T) {
	assertHidesSEC(t, []string{
		"   - --password\n-      - oldvalue\n+      - SEC",
		"   \"--password\",\n-\"oldvalue\",\n+\"SEC\",",
		"   - docker\n   - login\n   - -p\n-  - oldvalue\n+  - SEC",
		"   tool --password \\\n-  oldvalue\n+  SEC",
		"   setProperty(\"db.password\",\n-  \"oldvalue\")\n+  \"SEC\")",
		"   - --password\n-      - oldvalue\n-      - other\n+      - SEC",
		" docker login \\\n-  -p oldvalue\n+  -p SEC",
		" mysql -uroot \\\n-  -poldvalue\n+  -pSEC",
		" docker login \\\n-  -u ci\n+  -u ci -p SEC",
		" docker login \\\n-  -u ci\n-  host\n+  -u ci \\\n+  -p SEC",
		" set(\"token\",\n-  os.Getenv(\"X\"))\n+  \"SEC\")",
	})
}

// The command is taken up only by the added lines right after the removed ones.
func TestCommandLineEndsWithTheDiffHunk(t *testing.T) {
	assertReadable(t, []string{
		" docker login \\\n-  -u ci\n   host\n+mkdir -p dir",
		" docker login host\n-  mkdir -p old\n+  mkdir -p dir",
		" set(\"token\",\n-  os.Getenv(\"X\"))\n+  os.Getenv(\"Y\"))",
		"$ docker login --password-stdin <<EOF # collapsed multi-line command\nLogin Succeeded\n$ go test ./...",
		`echo "pwd: $PWD"; ls`,
	})
}

func TestRedactCommandAsYAMLList(t *testing.T) {
	assertHidesSEC(t, []string{
		"command:\n- docker\n- login\n- -p\n- SEC",
		"- sshpass\n- -p\n- SEC",
		"args:\n- mysql\n- -pSEC",
		"- docker\n\n- login\n# the token\n- -p\n\n- SEC",
		"- docker # tool\n- login\n- -p # flag\n- SEC",
		"  - --password # c\n  - SEC",
		"- --password\n\n# c\n- SEC",
	})
}

func TestRedactWorkingDirectoryByValue(t *testing.T) {
	assertHidesSEC(t, []string{
		"PWD=SEC", `"PWD": "SEC"`, "OLDPWD=SEC", "pwd: SEC",
		"Driver={x};Server=db;UID=sa;PWD=SEC;", "Uid=sa;Pwd=/SEC;", "Uid=sa;PWD=/SEC", "PWD=/SEC;Server=db", "Uid=sa;PWD=$SEC;",
		"Pwd=/SEC", `os.Setenv("PWD", "SEC")`, "tool --pwd SEC",
	})
	assertReadable(t, []string{
		"PWD=/builds/a/b", `PWD=C:\builds\acme`, "PWD=~/work", "PWD=$CI_PROJECT_DIR", `"PWD": "/builds/a"`,
		"OLDPWD=/builds", "pwd: /builds/a/b", `pwd := "/tmp/work"`, `os.Setenv("PWD", "/tmp/work")`, "tool --pwd /opt/app",
	})
}

func TestRedactPasswordStdinForms(t *testing.T) {
	assertHidesSEC(t, []string{
		`docker login -u u --password-stdin host <<< "SEC"`,
		"cat <<< SEC | docker login --password-stdin",
		"{ echo SEC; } | docker login --password-stdin",
		"(echo SEC; ) | docker login --password-stdin",
		"{\n  echo SEC\n} | docker login --password-stdin",
		"echo SEC |& docker login --password-stdin",
		"echo -SEC | docker login --password-stdin",
		"echo -n -e -- SEC | docker login --password-stdin",
		"docker login --password-stdin <<EOF\nSEC\nEOF",
		"docker login --password-stdin <<-'EOF'\n\tSEC\n\tEOF",
		"cat <<EOF | docker login --password-stdin\nSEC\nEOF",
		"echo 'a\nSEC' | docker login --password-stdin",
	})
	assertReadable(t, []string{
		"docker login --password-stdin <<EOF\n$CI_REGISTRY_PASSWORD\nEOF\nmkdir -p dir",
		"cat <<EOF\nhello\nEOF",
	})
}

func TestRedactValuesThatLookLikeReferences(t *testing.T) {
	assertHidesSEC(t, []string{
		"tool --password $(cat f)SEC", `tool --password "$(cat f)SEC"`, "tool --password $(cat <<< SEC)",
		"tool --password <a>SEC", "tool --password <SEC>x", "tool --password <SEC>",
		"tool --password ]SEC", "tool --password }SEC",
		"docker login -p -SEC host", "sshpass -p -SEC ssh host",
		`tool --password $'a\'b SEC'`, "tool --password \"a\nSEC\"", "tool --password 'a\nSEC'", "docker login -p \"a\nSEC\" host",
	})
	assertReadable(t, []string{
		"tool --password $(cat f)", `tool --password "$(cat /run/secrets/pw)"`, "tool --password <token> host",
		"tool --password <your-token>", "tool --password < token.txt", "[--password]",
	})
}

func TestRedactMoreCommands(t *testing.T) {
	assertHidesSEC(t, []string{
		"mariadb-dump -pSEC db", "mariadb-admin -pSEC ping", "mysqlimport -pSEC db f", "mysqlcheck -pSEC db",
		"mysqlshow -pSEC", "nerdctl login -p SEC", "oras login -u u -p SEC host",
		"crane auth login host -u u -p SEC", "oc login -u u -p SEC https://host", "twine upload -u __token__ -p SEC dist/*",
		`sshpass -P "Enter pass" -p SEC ssh host`, `sshpass -P"Enter pass" -p SEC ssh host`,
		"docker login -u $(id -un | tr a b) -p SEC", "docker login -u $(id -un; echo) -p SEC",
	})
}

func TestRedactCommandLineInCode(t *testing.T) {
	assertHidesSEC(t, []string{
		`os.environ["DB_PASSWORD"] = f"SEC"`, `os.environ["DB_PASSWORD"] = b'SEC'`, `os.environ["DB_PASSWORD"] = r"SEC"`,
		`m[\"password\"] = \"SEC\"`, `setenv(\"DB_PASSWORD\", \"SEC\")`,
		`config.set("password", "SEC")`, `opts.setdefault("password", "SEC")`,
	})
}

func TestCommandLinePortsAndSetsStayReadable(t *testing.T) {
	assertReadable(t, []string{
		"find . -name mysql -print", "find / -name mysql -prune -o -print", "find / -path /x/mysql -prune -o -print",
		"find . -name docker -o -name login -print",
		"docker run --name mysql -p3306:3306 mysql", "docker run --name login -p 80:80 app", "docker run -p 8080:80 mysql",
		`new Set(["password", "token"])`, `Set.of("password", "token")`, `new Set("password", "token")`, `setOf(["password", "token"])`, `sets.StringSet{"password", "token"}`,
	})
	assertHidesSEC(t, []string{
		"find . -name x -exec mysql -pSEC {} +", "docker run db mysql -pSEC", "docker login -u run -p SEC",
		"docker run app docker login -p SEC",
	})
}

func TestCommandLineMarkdownSpansStayReadable(t *testing.T) {
	assertReadable(t, []string{
		"the `--password` flag", "(`--token`), `_authToken` in `.npmrc`", "`_auth` and `_password` after",
		"`--password`, `--token` and more", "run `docker login` with `-p` or a file",
	})
	assertHidesSEC(t, []string{
		"run `docker login --password SEC` first", "run `docker login -p SEC` first", "[`--password`, `SEC`]",
	})
}
