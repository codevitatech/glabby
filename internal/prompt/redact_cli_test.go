package prompt

import (
	"strings"
	"testing"
)

// Secrets given on a command line, in an .npmrc line or as an argument of a
// call (#286). SEC is the planted secret.
var commandLineSecrets = []string{
	// long flags
	"docker login -u ci --password SEC registry.example.test",
	"deploy --token SEC --verbose",
	"skopeo copy --registry-password 'SEC' a b",
	`tool --password "my SEC"`,
	`tool --password "ab\"SEC"`,
	`tool --password 'a'\''SEC'`,
	`tool --password a\ SEC`,
	`tool --password "SEC`,
	"tool --password=SEC",
	"tool --password='x SEC'",
	"tool --password x1 --token SEC --secret SEC",
	"tool --password \\\n  SEC host",
	"tool --password \\\r\n  SEC",
	"+tool --password SEC",
	"2026-12-22T10:00:00.000000Z 01O $ tool --password SEC",
	"tool --password \\\n2026-12-22T10:00:00.000000Z 01O   SEC",
	"tool --token $lower_SEC",
	"tool --token ${CI_TOKEN:-SEC}",
	"tool --token $(echo SEC)",
	"tool --db-pwd SEC",
	`sh -c "tool --password SEC"`,
	`sh -c "tool --password 'a SEC'"`,
	`{"script": "tool --password SEC"}`,
	`{"script": "tool --password \"a SEC\""}`,
	`["tool", "--password", "SEC"]`,
	`["tool","--password","SEC"]`,
	`command: [tool, --password, SEC]`,
	"args:\n  - --password\n  - SEC",
	"+  - \"--password\"\n+  - \"SEC\"",
	`run("--password", "SEC")`,
	`[\"tool\", \"--password\", \"SEC\"]`,
	"tool --password $(echo $(id) SEC)",
	// more than one rule on a line, or one before another
	"tool --password x\n//npm.example.test/:_authToken=SEC",
	"echo SEC | sshpass -p x docker login --password-stdin",
	"docker login -u docker -p SEC host",
	"docker login -u mysql -p SEC host",
	"mysql -u docker -pSEC shop",
	"mysql -u root -p-SEC shop",
	"sshpass -f f ssh -p 22 host && sshpass -p SEC ssh host",
	`docker login -u a\;b -p SEC`,
	`echo "docker login -p SEC"`,
	`docker exec ci sh -c "echo SEC | docker login --password-stdin"`,
	`echo 'a; | SEC' | docker login --password-stdin`,
	`ENV["API_KEY"] ||= "SEC"`,
	// short flags
	"docker login -u ci -p SEC registry.example.test",
	"docker login -pSEC host",
	"docker login -p=SEC host",
	`docker login -p "a SEC" host`,
	`docker login -p "ab\"SEC" host`,
	"podman login -p SEC host",
	"buildah login -u ci -p SEC host",
	"skopeo login -p SEC host",
	"helm registry login host -u ci -p SEC",
	"/usr/bin/docker --config /tmp/c login -p SEC host",
	"docker login -u ci \\\n  -p SEC host",
	"echo ok && docker login -p SEC host",
	`sh -c "docker login -p SEC host"`,
	`sh -c 'docker login -p SEC'`,
	`["docker", "login", "-p", "SEC"]`,
	`["docker","login","-u","ci","-p","SEC"]`,
	"args:\n  - docker\n  - login\n  - -p\n  - SEC",
	"2026-12-22T10:00:00.000000Z 01O $ docker login -p SEC host",
	"+docker login -p SEC host",
	"sshpass -p SEC ssh host",
	"sshpass -pSEC ssh -p 22 host",
	"sshpass -v -p 'SEC' scp a host:b",
	"mysql -u root -pSEC shop",
	"mysqldump -pSEC shop > dump.sql",
	"mysqladmin -h db -pSEC ping",
	"mariadb -pSEC",
	`mysql -e "select 1; select 2" -pSEC`,
	`mysql -p'a SEC' shop`,
	// stdin
	"echo SEC | docker login -u ci --password-stdin host",
	`echo "SEC" | docker login --password-stdin`,
	`echo -n SEC| docker login --password-stdin`,
	`printf '%s' "SEC" | docker login --password-stdin`,
	`printf SEC | podman login --password-stdin host`,
	"echo SEC | base64 -d | docker login --password-stdin",
	"echo SEC |\n  docker login --password-stdin",
	"echo 'a|SEC' | helm registry login --password-stdin host",
	`sh -c "echo SEC | docker login --password-stdin"`,
	"docker login --password-stdin <<< SEC",
	// npm
	"//registry.npmjs.org/:_authToken=SEC",
	"npm config set //npm.example.test/:_authToken SEC",
	`echo "//npm.example.test/:_authToken=SEC" >> .npmrc`,
	"//npm.example.test/:_auth=SEC",
	"//npm.example.test/:_password=SEC",
	"_authToken SEC",
	// nested assignment
	"kubectl create secret generic s --from-literal=password=SEC",
	"kubectl create secret generic s --from-literal api-token=SEC",
	`kubectl create secret generic s --from-literal="password=a SEC"`,
	`kubectl create secret generic s --from-literal=password='a SEC'`,
	// short names
	"Server=db;User Id=shop;Pwd=SEC;",
	"db_pwd: SEC",
	"PW=SEC",
	"export DB_PWD=SEC",
	`{"pwd": "SEC"}`,
	`dbPwd = "SEC"`,
	"- name: DB_PWD\n  value: SEC",
	"db_pwd:\n  value: SEC",
	"<pwd>SEC</pwd>",
	`{\"pwd\": \"SEC\"}`,
	`pwd: token: SEC`,
	`pw=" token="SEC"`,
	// code
	`os.environ["DB_PASSWORD"] = "SEC"`,
	`env['API_TOKEN']='SEC'`,
	`System.setProperty("db.password", "SEC");`,
	`os.Setenv("DB_PASSWORD", "SEC")`,
	`config.put("secret", "SEC")`,
	`r.Header.Set("Authorization", "Bearer SEC")`,
	`getEnvOrDefault("API_TOKEN", "SEC")`,
	`os.environ.setdefault('PASSWORD', 'SEC')`,
	"props.setProperty(\"db.password\",\n    \"SEC\");",
	// AWS
	"InvalidAccessKeyId: SEC",
}

// awsKeyID is built at run time so that secret scanners do not match it (#244).
const awsKeyID = "AKIA" + "IOSFODNN7EXAMPLE"

func TestRedactCommandLineSecrets(t *testing.T) {
	for _, c := range commandLineSecrets {
		secret := secretSEC
		if strings.HasPrefix(c, "InvalidAccessKeyId") {
			c, secret = "unknown key "+awsKeyID+" (ASIA"+"IOSFODNN7EXAMPLE)", awsKeyID
		}
		in := strings.ReplaceAll(c, "SEC", secretSEC)
		out, n := Redact(in)
		if secretSurvives(out, secret) || n == 0 {
			t.Errorf("Redact(%q) = %q shows the secret", in, out)
		}
		assertExtraOnlyAdds(t, in)
	}
}

func TestRedactCommandLineKeepsTheName(t *testing.T) {
	tests := []struct{ in, want string }{
		{"tool --password hunter2 host", "tool --password [MASKED] host"},
		{"tool --password x --token y", "tool --password [MASKED] --token [MASKED]"},
		{`tool --password "a b" host`, `tool --password "[MASKED]" host`},
		{"docker login -u ci -p hunter2 host", "docker login -u ci -p [MASKED] host"},
		{"mysql -phunter2 shop", "mysql -p[MASKED] shop"},
		{"echo -n hunter2 | docker login --password-stdin", "echo -n [MASKED] | docker login --password-stdin"},
		{"_authToken=abc123", "_authToken=[MASKED]"},
		{"--from-literal=password=abc123", "--from-literal=password=[MASKED]"},
		{`setProperty("db.password", "abc123")`, `setProperty("db.password", "[MASKED]")`},
		{`sh -c "docker login -p abc123"`, `sh -c "docker login -p [MASKED]"`},
		{`["docker", "login", "-p", "abc123"]`, `["docker", "login", "-p", "[MASKED]"]`},
	}
	for _, tt := range tests {
		if got, _ := Redact(tt.in); got != tt.want {
			t.Errorf("Redact(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestCommandLineTextStaysReadable(t *testing.T) {
	for _, in := range []string{
		"mkdir -p dir",
		"docker run -p 80:80 app",
		"docker login host && mkdir -p dir",
		"docker login host; mkdir -p dir",
		"docker login host | tee -p log",
		"script:\n  - docker login host\n  - mkdir -p dir",
		"docker pull img\nmkdir -p dir",
		"ssh -p 22 host",
		"sshpass -e ssh -p 22 host",
		"mysql -P 3306",
		"mysql -p shop",
		"mysql -u root -p",
		"docker login --password-stdin",
		`echo "$CI_REGISTRY_PASSWORD" | docker login -u ci --password-stdin $CI_REGISTRY`,
		"echo a | grep b",
		"cat token.txt | docker login --password-stdin",
		"tool --token --verbose",
		"tool --token $CI_JOB_TOKEN",
		`tool --token "${CI_JOB_TOKEN}"`,
		`docker login -p "$CI_REGISTRY_PASSWORD" host`,
		"tool --password $(cat /run/secrets/pw)",
		"      --password string   Password",
		"  -p, --password string   Password or token",
		"usage: tool --token <token>",
		"usage: tool [--password PASSWORD]",
		"      --password-stdin    Take the password from stdin",
		"--from-literal=region=eu-west-1",
		"//npm.example.test/:_authToken=${NPM_TOKEN}",
		"PWD=/builds/a/b",
		"OLDPWD=/builds/a",
		"pwd: /builds/a/b",
		`pwd := "/tmp/work"`,
		"echo ${PWD}:/src",
		`[]string{"password", "token"}`,
		`args = append(args, "--token", token)`,
		`r.Header.Set("Authorization", "Bearer "+token)`,
		`fields = ["password", "token"]`,
		`m["region"] = "eu-west-1"`,
		`os.Setenv("REGION", "eu-west-1")`,
		`contains("password", "token")`,
		"AKIA" + "IOSFODNN is short",
		"x" + awsKeyID,
		awsKeyID + "x",
		`PWD=C:\builds\acme`,
	} {
		if out, n := Redact(in); out != in || n != 0 {
			t.Errorf("Redact(%q) = %q (%d), want it unchanged", in, out, n)
		}
	}
}
