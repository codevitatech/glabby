package prompt

import "testing"

// TestRedactAuditRound2 holds the cases of the second review round of !278
// (#266 to #269, #273): quoted dotted keys, name/value pairs, block scalars and
// more forms of the same secrets.
func TestRedactAuditRound2(t *testing.T) {
	masked := []struct {
		name, input string
		secrets     []string
		keep        []string
	}{
		{"json dotted key", `{"spring.datasource.password": "hunter2hunter2"}`, []string{"hunter2hunter2"}, []string{`"spring.datasource.password"`}},
		{"single quoted dotted key", `'db.password': 'hunter2'`, []string{"hunter2"}, []string{"'db.password'"}},
		{"quoted dotted key spaced equals", `"db.password" = "hunter2"`, []string{"hunter2"}, []string{`"db.password"`}},
		{"quoted aws key", `"aws.secret_key": "AKIAabc"`, []string{"AKIAabc"}, nil},
		{"quoted auth token", `{"auth.token": "abc123"}`, []string{"abc123"}, nil},
		{"removed env line", "-ENV DB_PASS hunter2", []string{"hunter2"}, []string{"ENV DB_PASS"}},
		{"xml single quotes", `<add key='ApiKey' value='abc123' />`, []string{"abc123"}, []string{"ApiKey"}},
		{"xml upper case attrs", `<add Key="ApiKey" Value="abc123def" />`, []string{"abc123def"}, []string{"ApiKey"}},
		{"xml value first", `<add value="abc123def" key="ApiKey"/>`, []string{"abc123def"}, []string{"ApiKey"}},
		{"xml value on next line", "<add key=\"ApiKey\"\n     value=\"abc123def\" />", []string{"abc123def"}, []string{"ApiKey"}},
		{"plist same line", "<key>API_TOKEN</key><string>abc123xyz</string>", []string{"abc123xyz"}, []string{"<key>API_TOKEN</key>"}},
		{"plist next line", "<key>API_TOKEN</key>\n\t<string>abc123xyz</string>", []string{"abc123xyz"}, []string{"<key>API_TOKEN</key>"}},
		{"dotted spaced equals", "+db.password = hunter2hunter2", []string{"hunter2hunter2"}, []string{"db.password"}},
		{"dotted one dot with digit", "db.password = abc123", []string{"abc123"}, []string{"db.password"}},
		{"dotted two dots digit", "a.db.password = hunter2", []string{"hunter2"}, []string{"a.db.password"}},
		{"dotted colon", "  spring.datasource.password: hunter2hunter2", []string{"hunter2hunter2"}, []string{"spring.datasource.password"}},
		{"dotted auth token", "auth.token=abc123xyz", []string{"abc123xyz"}, []string{"auth.token="}},
		{"curl glued user", "curl -uadmin:pw1234 https://x", []string{"pw1234"}, []string{"-uadmin:"}},
		{"url extra at", "https://user:ab/cd@ef@host/x", []string{"ab/cd", "ef"}, []string{"host/x"}},
		{"escaped comma", `helm install --set auth.password=a\,b`, []string{`a\,b`, ",b"}, []string{"auth.password="}},
		{"k8s env pair", "- name: DB_PASSWORD\n  value: hunter2hunter2", []string{"hunter2hunter2"}, []string{"name: DB_PASSWORD", "value:"}},
		{"k8s env pair quoted", "  - name: API_TOKEN\n    value: \"abc123xyz\"", []string{"abc123xyz"}, []string{"API_TOKEN"}},
		{"ecs pair", `{"name": "DB_PASSWORD", "value": "hunter2hunter2"}`, []string{"hunter2hunter2"}, []string{`"DB_PASSWORD"`}},
		{"block literal", "password: |\n  line1secret\n  line2secret\nnext: x", []string{"line1secret", "line2secret"}, []string{"password: |", "next: x"}},
		{"block folded", "db:\n  password: >-\n    abc123def\n  host: x", []string{"abc123def"}, []string{">-", "host: x"}},
		// round 3
		{"pair diff both values", "   - name: DB_PASSWORD\n-    value: oldsecret1\n+    value: newsecret2", []string{"oldsecret1", "newsecret2"}, []string{"DB_PASSWORD", "value:"}},
		{"pair diff added both", "+  - name: DB_PASSWORD\n+    value: newsecret2", []string{"newsecret2"}, []string{"DB_PASSWORD"}},
		{"pair upper case keys", "Environment:\n  - Name: DB_PASSWORD\n    Value: hunter2hunter2", []string{"hunter2hunter2"}, []string{"DB_PASSWORD", "Value:"}},
		{"pair json upper", `{"Name": "DB_PASSWORD", "Value": "hunter2hunter2"}`, []string{"hunter2hunter2"}, []string{`"DB_PASSWORD"`}},
		{"pair go struct", `corev1.EnvVar{Name: "DB_PASSWORD", Value: "hunter2hunter2"}`, []string{"hunter2hunter2"}, []string{`"DB_PASSWORD"`}},
		{"pair terraform env", "env {\n  name  = \"DB_PASSWORD\"\n  value = \"hunter2hunter2\"\n}", []string{"hunter2hunter2"}, []string{`"DB_PASSWORD"`}},
		{"pair helm set", "set {\n  name  = \"auth.password\"\n  value = \"hunter2hunter2\"\n}", []string{"hunter2hunter2"}, []string{`"auth.password"`}},
		{"pair terraform crlf", "env {\r\n  name  = \"DB_PASSWORD\"\r\n  value = \"hunter2hunter2\"\r\n}", []string{"hunter2hunter2"}, []string{`"DB_PASSWORD"`}},
		{"plist diff marker", "+\t<key>API_TOKEN</key>\n+\t<string>hunter2hunter2</string>", []string{"hunter2hunter2"}, []string{"<key>API_TOKEN</key>"}},
		{"plist removed marker crlf", "-\t<key>API_TOKEN</key>\r\n-\t<string>hunter2hunter2</string>", []string{"hunter2hunter2"}, []string{"<key>API_TOKEN</key>"}},
		{"plist context marker", " \t<key>API_TOKEN</key>\n \t<string>hunter2hunter2</string>", []string{"hunter2hunter2"}, []string{"<key>API_TOKEN</key>"}},
		{"xml tag diff marker", "+<add key=\"ApiKey\"\n+     value=\"hunter2hunter2\" />", []string{"hunter2hunter2"}, []string{"ApiKey"}},
		{"xml tag removed marker", "-<add key=\"ApiKey\"\n-     value=\"hunter2hunter2\" />", []string{"hunter2hunter2"}, []string{"ApiKey"}},
		{"xml tag bare attribute", `<input required name="api_key" value="abc123">`, []string{"abc123"}, []string{"api_key", "required"}},
		{"env buildkit gutter", "   3 |     ENV DB_PASS hunter2hunter2", []string{"hunter2hunter2"}, []string{"DB_PASS"}},
		{"env legacy step", "Step 3/7 : ENV DB_PASS hunter2hunter2", []string{"hunter2hunter2"}, []string{"DB_PASS"}},
		{"env buildkit stage", " > [build 3/7] ENV DB_PASS hunter2hunter2", []string{"hunter2hunter2"}, []string{"DB_PASS"}},
		{"env legacy step lower", "Step 3/7 : env DB_PASS hunter2hunter2", []string{"hunter2hunter2"}, []string{"DB_PASS"}},
		{"env buildkit plain", "#5 [3/7] ENV DB_PASS hunter2hunter2", []string{"hunter2hunter2"}, []string{"DB_PASS"}},
		{"env removed tab", "-ENV\tDB_PASS hunter2hunter2", []string{"hunter2hunter2"}, []string{"DB_PASS"}},
		{"pair crlf values", "- name: DB_PASSWORD\r\n  value: hunter2hunter2\r\nnext: x", []string{"hunter2hunter2"}, []string{"[MASKED]\r\nnext: x"}},
		{"env buildkit arrows", ">>> ENV DB_PASS hunter2hunter2", []string{"hunter2hunter2"}, []string{"DB_PASS"}},
		{"env added upper", "+ENV DB_PASS hunter2hunter2", []string{"hunter2hunter2"}, []string{"DB_PASS"}},
		{"block scalar diff", " db:\n+  password: |\n+    secretline\n   host: x\n   port: 5432", []string{"secretline"}, []string{"host: x", "port: 5432"}},
		{"block scalar diff root", "+password: |\n+  s3cretline\n context: a\n context2: b\n+added", []string{"s3cretline"}, []string{"context: a", "context2: b", "+added"}},
		{"block scalar comment", "password: | # c\n  secretbody", []string{"secretbody"}, []string{"password: | # c"}},
		{"block scalar tag", "password: !!binary |\n  aHVudGVyMmh1bnRlcjI=", []string{"aHVudGVyMmh1bnRlcjI="}, []string{"!!binary"}},
		{"block scalar crlf", "password: |\r\n  secretbody\r\nnext: x", []string{"secretbody"}, []string{"[MASKED]\r\nnext: x"}},
		{"block scalar indicator comment", "password: |2- # c\n    secretbody", []string{"secretbody"}, []string{"password: |2- # c"}},
		{
			"go concat key", "\"" + sshBegin[:11] + "PRIVATE" + " KEY-----\\n\" +\n\"MIIEvAIBADANBgkqhkiG9w0BAQEF\\n\" +\n\"QyNTUxOQAAACBzZXR1cA\\n\" +\n\"" + "-----END PRIVATE" + " KEY-----\"",
			[]string{"MIIEvAIBADANBgkqhkiG9w0BAQEF", "QyNTUxOQAAACBzZXR1cA"},
			nil,
		},
	}
	for _, tt := range masked {
		t.Run(tt.name, func(t *testing.T) { checkAuditMasked(t, tt.input, tt.secrets, tt.keep) })
	}
	unchanged := []string{
		"+spring.session.timeout=30m",
		"server.servlet.session.cookie.name=JSESSIONID",
		"jwt.expiration=3600",
		"token.ttl=60",
		"+c.Token = tok",
		"+self.token: str",
		"+this.token = token()",
		"<key>CFBundleIdentifier</key>\n<string>com.example.app</string>",
		"docker run -u 1000:1000 -e URL=http://x img",
		"sudo -u postgres:postgres psql # see https://x",
		"curl -u 1000:1000 https://x",
		"- name: LOG_LEVEL\n  value: debug",
		"curl -u admin:[MASKED] https://x",
		"ENV DB_PASS [MASKED]",
		"<password>[MASKED]</password>",
		"- name: DB_PASSWORD\n  value: [MASKED]",
		"t.token = tok",
		"r.auth = append(r.auth, h)",
		"\t\t{Name: \"SECRET_KEY\", Value: v.Value},",
		"- name: DB_PASSWORD\n  value: cfg.Value",
		"+\tc.cfg.token = tok",
		"+\tr.opts.password = password",
		"+\ts.client.token = token",
		"+\tc.http.token = t",
		"a.db.password = hunter",
		"- ENV API_KEY is required",
		"- env token must be set before deploy",
		"+ ENV API_KEY is required",
		"{\"name\": \"DB_PASSWORD\", \"valueFrom\": \"arn:aws:x\"},\n{\"name\": \"LOG_LEVEL\", \"value\": \"debug\"}",
		"env:\n- name: DB_PASSWORD\n- value: x",
		"<add key=\"token.ttl\" value=\"60\"/>",
		"<token.ttl>60</token.ttl>",
		"<key>token.ttl</key><string>60</string>",
		"https://gitlab-ci-token:[MASKED]@gitlab.com/g/p.git",
		"password: !!binary |\n  [MASKED]",
		"{Name: \"SECRET_KEY\", Value: v.Value},",
		"Step 3/7 : ENV LOG_LEVEL debug",
		"3 | env token must be set",
		"> [not a stage ENV DB_PASS x",
		"#5 [no stage ENV DB_PASS x",
		"+<key>CFBundleName</key>\n+<string>app</string>",
		"it's\nthe 'password\n'=hunter2",
	}
	for _, in := range unchanged {
		t.Run("keeps "+in, func(t *testing.T) {
			if got, count := Redact(in); got != in || count != 0 {
				t.Errorf("Redact(%q) = (%q, %d), want unchanged", in, got, count)
			}
		})
	}
}

func TestRedactAlreadyMaskedIsNotCounted(t *testing.T) {
	for _, in := range []string{"curl -u admin:[MASKED] https://x", "ENV DB_PASS [MASKED]", "<password>[MASKED]</password>"} {
		if got, n := cleanAndRedact(in); got != in || n != 0 {
			t.Errorf("cleanAndRedact(%q) = (%q, %d)", in, got, n)
		}
	}
}
