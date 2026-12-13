package gitlab

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"golang.org/x/time/rate"

	"gitlab.com/codevita-solutions/glabby/internal/model"
)

// oldServer refuses introspection and answers like graphql-ruby when a query
// names a field in missing ("Type.field") or the type in noType. It records
// the queries that are not introspection.
type oldServer struct {
	t       *testing.T
	missing []string
	noType  string
	schema  string // the answer to a schema query
	queries []string
}

func (s *oldServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var req gqlRequest
	body, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(body, &req)
	if strings.Contains(req.Query, "__type(") {
		_, _ = io.WriteString(w, s.schema)
		return
	}
	s.queries = append(s.queries, req.Query)
	var errs []string
	for _, m := range s.missing {
		typ, field, _ := strings.Cut(m, ".")
		if strings.Contains(req.Query, field) {
			errs = append(errs, `{"message":"Field '`+field+`' doesn't exist on type '`+typ+`' (Did you mean `+"`x`"+`?)"}`)
		}
	}
	if s.noType != "" && strings.Contains(req.Query, s.noType) {
		errs = append(errs, `{"message":"No such type `+s.noType+`, so it can't be a fragment condition"}`)
	}
	if len(errs) > 0 {
		_, _ = io.WriteString(w, `{"errors":[`+strings.Join(errs, ",")+`]}`)
		return
	}
	_, _ = io.WriteString(w, `{"data":{"project":{"mergeRequests":{"nodes":[]},"packages":{"nodes":[]},"containerRepositories":{"nodes":[]},"projectRunners":{"nodes":[]},"groupRunners":{"nodes":[]}},
		"package":{"id":"gid://gitlab/Packages::Package/1","name":"n","packageType":"GENERIC","project":{"id":"gid://gitlab/Project/1","fullPath":"g/p"}},
		"containerRepository":{"tags":{"nodes":[]}}}}`)
}

const refusedSchema = `{"errors":[{"message":"Field '__type' doesn't exist on type 'Query'"}]}`

// Every list with optional fields opens on a server that lacks them and refuses
// introspection (a self-managed CE answered approvalsRequired with an error):
// the missing fields are dropped in one more request, and stay dropped.
func TestListsDropFieldsTheServerLacks(t *testing.T) {
	ctx, scope := context.Background(), model.Scope{Path: "g/p"}
	e := func(_ any, err error) error { return err }
	mrs := func(c Client) error { return e(c.ListMergeRequests(ctx, "g/p", ListMergeRequestsOptions{})) }
	for name, tc := range map[string]struct {
		missing []string
		noType  string
		call    func(Client) error
	}{
		"mrs":      {[]string{"MergeRequest.approvalsRequired"}, "", mrs},
		"mrs, all": {missingAll("MergeRequest"), "", mrs},
		"runners":  {missingAll("CiRunner"), "", func(c Client) error { return e(c.ListRunners(ctx, "g/p")) }},
		"images":   {missingAll("Project"), "", func(c Client) error { return e(c.ListImageRepositories(ctx, scope, "", "")) }},
		"tags": {missingAll("ContainerRepositoryTag"), "", func(c Client) error {
			return e(c.ListImageTags(ctx, "gid://gitlab/ContainerRepository/1", ListTagsOptions{}))
		}},
		"packages":             {[]string{"Package.statusMessage", "Package.tags"}, "", func(c Client) error { return e(c.ListPackages(ctx, scope, ListPackagesOptions{})) }},
		"package":              {[]string{"PackageDetailsType.statusMessage", "PackageFile.fileSha256"}, "", func(c Client) error { return e(c.GetPackage(ctx, "gid://gitlab/Packages::Package/1")) }},
		"package, no metadata": {[]string{"PackageFile.fileMetadata"}, "", func(c Client) error { return e(c.GetPackage(ctx, "gid://gitlab/Packages::Package/1")) }},
		"package, no helm":     {nil, "HelmFileMetadata", func(c Client) error { return e(c.GetPackage(ctx, "gid://gitlab/Packages::Package/1")) }},
	} {
		t.Run(name, func(t *testing.T) {
			s := &oldServer{t: t, missing: tc.missing, noType: tc.noType, schema: refusedSchema}
			srv := httptest.NewServer(s)
			t.Cleanup(srv.Close)
			c := newTestClient(t, srv)
			for i, want := range []int{2, 3, 4} {
				if err := tc.call(c); err != nil {
					t.Fatalf("call %d: %v", i, err)
				}
				if len(s.queries) != want {
					t.Fatalf("call %d: %d queries, want %d", i, len(s.queries), want)
				}
			}
		})
	}
}

func missingAll(typ string) []string {
	var out []string
	for _, f := range optionalFields()[typ] {
		out = append(out, typ+"."+f)
	}
	return out
}

// A schema answer that claims a field the server does not have is corrected by
// the server's error.
func TestMissingFieldBeatsTheSchemaAnswer(t *testing.T) {
	s := &oldServer{t: t, missing: []string{"MergeRequest.approvalsRequired"}, schema: `{"data":{"__type":{"fields":[{"name":"approvalsRequired"},{"name":"approvedBy"}]}}}`}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	if _, err := newTestClient(t, srv).ListMergeRequests(context.Background(), "g/p", ListMergeRequestsOptions{}); err != nil || len(s.queries) != 2 {
		t.Fatalf("%d queries, err = %v", len(s.queries), err)
	}
	if !strings.Contains(s.queries[0], "approvalsRequired") || strings.Contains(s.queries[1], "approvalsRequired") || !strings.Contains(s.queries[1], "approvedBy") {
		t.Fatalf("queries:\n%s", strings.Join(s.queries, "\n----\n"))
	}
}

// Only the exact server texts about optional fields teach anything; every other
// error is returned after one request.
func TestOtherErrorsTeachNothing(t *testing.T) {
	for _, msg := range []string{
		"Field 'title' doesn't exist on type 'MergeRequest'",
		"Field 'approvalsRequired' doesn't exist on type 'Other'",
		"x Field 'approvalsRequired' doesn't exist on type 'MergeRequest'",
		"approvalsRequired: you don't have permission",
		"x No such type HelmFileMetadata, so it can't be a fragment condition",
		"No such type User, so it can't be a fragment condition",
		"Timeout on MergeRequest.approvalsRequired",
	} {
		requests := 0
		c := fastEnvClient(t, func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			if strings.Contains(string(body), "__type(") {
				_, _ = io.WriteString(w, refusedSchema)
				return
			}
			requests++
			_, _ = io.WriteString(w, `{"errors":[{"message":`+mustJSON(msg)+`}]}`)
		})
		_, err := c.ListMergeRequests(context.Background(), "g/p", ListMergeRequestsOptions{})
		if err == nil || requests != 1 || len(raw(c).missing) != 0 {
			t.Errorf("%q: %d requests, missing %v, err = %v", msg, requests, raw(c).missing, err)
		}
	}
}

// A server that keeps naming new fields gets one more request per call.
func TestMissingFieldsAreAskedOnceMorePerCall(t *testing.T) {
	requests, fields := 0, optionalFields()["MergeRequest"]
	c := fastEnvClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "__type(") {
			_, _ = io.WriteString(w, refusedSchema)
			return
		}
		f := fields[requests%len(fields)]
		requests++
		_, _ = io.WriteString(w, `{"errors":[{"message":"Field '`+f+`' doesn't exist on type 'MergeRequest'"}]}`)
	})
	if _, err := c.ListMergeRequests(context.Background(), "g/p", ListMergeRequestsOptions{}); err == nil || requests != 2 {
		t.Fatalf("%d requests, err = %v", requests, err)
	}
	for range 50 {
		_, _ = c.ListMergeRequests(context.Background(), "g/p", ListMergeRequestsOptions{})
	}
	if got := len(raw(c).missing); got != len(fields) {
		t.Fatalf("%d fields remembered, want %d", got, len(fields))
	}
	requests = 0
	if _, _ = c.ListMergeRequests(context.Background(), "g/p", ListMergeRequestsOptions{}); requests != 1 {
		t.Fatalf("a known missing field was asked again: %d requests, want 1", requests)
	}
}

// An answer about a field the query did not name teaches nothing: a runner
// list cannot hide the fields of merge requests.
func TestAnswersTeachOnlyAboutTheirOwnQuery(t *testing.T) {
	c := fastEnvClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "__type(") {
			_, _ = io.WriteString(w, refusedSchema)
			return
		}
		_, _ = io.WriteString(w, `{"errors":[{"message":"Field 'detailedMergeStatus' doesn't exist on type 'MergeRequest'"},{"message":"No such type HelmFileMetadata, so it can't be a fragment condition"},{"message":"Field 'managers' doesn't exist on type 'CiRunner'"}]}`)
	})
	_, _ = c.ListRunners(context.Background(), "g/p")
	if got := raw(c).missing; len(got) != 1 || !got[[2]string{"CiRunner", "managers"}] {
		t.Fatalf("learned %v, want only CiRunner.managers", got)
	}
	if selects("a { fileSha256 }", "file") || !selects("a{status}", "status") || selects("a { x_status }", "status") {
		t.Error("selects must match whole words")
	}
}

// Without publishedAt the tags are ordered by name in the same retry, and a
// later page is never asked again with a cursor of the other order.
func TestTagsRetryChangesTheOrderToo(t *testing.T) {
	var sorts []string
	c := fastEnvClient(t, func(w http.ResponseWriter, r *http.Request) {
		var req gqlRequest
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &req)
		switch {
		case strings.Contains(req.Query, "__type("):
			_, _ = io.WriteString(w, refusedSchema)
		case strings.Contains(req.Query, "publishedAt"):
			sorts = append(sorts, req.Variables["sort"].(string))
			_, _ = io.WriteString(w, `{"errors":[{"message":"Field 'publishedAt' doesn't exist on type 'ContainerRepositoryTag'"}]}`)
		default:
			sorts = append(sorts, req.Variables["sort"].(string))
			_, _ = io.WriteString(w, `{"data":{"containerRepository":{"tags":{"nodes":[]}}}}`)
		}
	})
	const id = "gid://gitlab/ContainerRepository/1"
	if _, err := c.ListImageTags(context.Background(), id, ListTagsOptions{After: tagCursor(sortPublished, "CUR")}); err == nil || len(sorts) != 1 {
		t.Fatalf("page 2: sorts %v, err %v; want the error after one request", sorts, err)
	}
	if _, err := c.ListImageTags(context.Background(), id, ListTagsOptions{}); err != nil || len(sorts) != 3 || sorts[1] != sortPublished || sorts[2] != sortByName {
		t.Fatalf("page 1: sorts %v, err %v", sorts, err)
	}
}

// The runner pages share one query: a schema answer that cannot be cached is
// asked for once per call, not once per page.
func TestRunnerPagesShareOneQuery(t *testing.T) {
	schema, pages := 0, 0
	c := fastEnvClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "__type(") {
			schema++
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		pages++
		more := `"pageInfo":{"hasNextPage":` + strings.ToLower(mustJSON(pages < 5)) + `,"endCursor":"c` + mustJSON(pages) + `"}`
		_, _ = io.WriteString(w, `{"data":{"project":{"projectRunners":{`+more+`,"nodes":[]},"groupRunners":{"nodes":[]}}}}`)
	})
	if _, err := c.ListRunners(context.Background(), "g/p"); err != nil || pages != 5 || schema != 1 {
		t.Fatalf("%d pages, %d schema requests, err = %v", pages, schema, err)
	}
}

// A list that lost approvalsRequired shows the needed approvals as unknown (-1),
// not as none.
func TestMissingApprovalsAreUnknownAfterTheRetry(t *testing.T) {
	c := fastEnvClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch {
		case strings.Contains(string(body), "__type("):
			_, _ = io.WriteString(w, refusedSchema)
		case strings.Contains(string(body), "approvalsRequired"):
			_, _ = io.WriteString(w, `{"errors":[{"message":"Field 'approvalsRequired' doesn't exist on type 'MergeRequest'"}]}`)
		default:
			_, _ = io.WriteString(w, mrWithoutApprovalsRequired)
		}
	})
	page, err := c.ListMergeRequests(context.Background(), "g/p", ListMergeRequestsOptions{})
	if err != nil || len(page.Items) != 1 || page.Items[0].ApprovalsNeeded != -1 || page.Items[0].ApprovalsGiven != 2 {
		t.Fatalf("%+v, err = %v", page.Items, err)
	}
}

// Two requests that fail on the same field at the same time both succeed: the
// second does not lose its retry because the first learned the field.
func TestConcurrentListsBothRetry(t *testing.T) {
	var mu sync.Mutex
	failed, both := 0, make(chan struct{})
	c := fastEnvClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch {
		case strings.Contains(string(body), "__type("):
			_, _ = io.WriteString(w, refusedSchema)
		case strings.Contains(string(body), "approvalsRequired"):
			mu.Lock()
			if failed++; failed == 2 {
				close(both)
			}
			mu.Unlock()
			<-both
			_, _ = io.WriteString(w, `{"errors":[{"message":"Field 'approvalsRequired' doesn't exist on type 'MergeRequest'"}]}`)
		default:
			_, _ = io.WriteString(w, mrWithoutApprovalsRequired)
		}
	})
	raw(c).transport.Limiter = rate.NewLimiter(rate.Inf, 0)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.ListMergeRequests(context.Background(), "g/p", ListMergeRequestsOptions{}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}

// Both server texts are matched from their start.
func TestMissingTextsAreAnchored(t *testing.T) {
	const query = "... on HelmFileMetadata { channel } approvalsRequired"
	for msg, want := range map[string]int{
		"No such type HelmFileMetadata, so it can't be a fragment condition":           1,
		"x No such type HelmFileMetadata, so it can't be a fragment condition":         0,
		"Field 'approvalsRequired' doesn't exist on type 'MergeRequest'":               1,
		"title: Field 'approvalsRequired' doesn't exist on type 'MergeRequest'":        0,
		"\nNo such type HelmFileMetadata, so it can't be a fragment condition":         0,
		"Field 'approvalsRequired' doesn't exist on type 'MergeRequest' (Did you ...)": 1,
	} {
		c := &client{}
		learned := c.learnMissing(query, []string{"HelmFileMetadata", "MergeRequest"}, &GraphQLError{Messages: []string{msg}})
		if learned != (want > 0) || len(c.missing) != want {
			t.Errorf("%q: learned %v, %v", msg, learned, c.missing)
		}
		other := &client{}
		if other.learnMissing(query, []string{"Package"}, &GraphQLError{Messages: []string{msg}}) || len(other.missing) != 0 {
			t.Errorf("%q: wrong type learned %v", msg, other.missing)
		}
	}
}

const pkgStatusMissing = `{"errors":[{"message":"Field 'status' doesn't exist on type 'Package'"}]}`

// A missing-field error on one query must not drop that field on a type the
// query does not select (the MR query selects pipeline status, never Package).
func TestLearnedFieldIsTiedToSelectedType(t *testing.T) {
	t.Run("mr list teaches nothing for Package", checkMRListLeavesPackageStatus)
	t.Run("group image repos teach nothing for Project", func(t *testing.T) {
		var reqs []gqlRequest
		c := registryServer(t, "", &reqs, constBody(`{"errors":[{"message":"Field 'containerRegistryEnabled' doesn't exist on type 'Project'"}]}`))
		_, err := c.ListImageRepositories(context.Background(), model.Scope{Path: "g", Group: true}, "", "")
		if err == nil || len(reqs) != 1 || len(raw(c).missing) != 0 {
			t.Fatalf("reqs %d, missing %v, err %v", len(reqs), raw(c).missing, err)
		}
	})
	t.Run("packages query teaches Package.status", checkPackagesTeachesPackageStatus)
}

func checkMRListLeavesPackageStatus(t *testing.T) {
	var reqs []gqlRequest
	c := registryServer(t, "", &reqs, func(req gqlRequest) string {
		if strings.Contains(req.Query, "mergeRequests(") {
			return pkgStatusMissing
		}
		status := ""
		if strings.Contains(req.Query, "status ") {
			status = "ERROR"
		}
		return pkgHead + `{"id":"` + pkgGID + `","name":"bad","version":"1.0.0","packageType":"PYPI","status":"` + status + `"}` + pkgTail
	})
	if _, err := c.ListMergeRequests(context.Background(), "g/p", ListMergeRequestsOptions{}); err == nil {
		t.Fatal("expected MR error")
	}
	if len(reqs) != 1 || len(raw(c).missing) != 0 {
		t.Fatalf("reqs %d, missing %v; want 1 request and nothing learned", len(reqs), raw(c).missing)
	}
	page, err := c.ListPackages(context.Background(), model.Scope{Path: "g/p"}, ListPackagesOptions{})
	if err != nil || len(page.Items) != 1 || page.Items[0].Status != "error" {
		t.Fatalf("packages after MR error: %+v, err = %v", page.Items, err)
	}
}

func checkPackagesTeachesPackageStatus(t *testing.T) {
	var reqs []gqlRequest
	c := registryServer(t, "", &reqs, func(req gqlRequest) string {
		if strings.Contains(req.Query, "status ") {
			return pkgStatusMissing
		}
		return pkgHead + `{"id":"` + pkgGID + `","name":"ok","version":"1.0.0","packageType":"PYPI"}` + pkgTail
	})
	page, err := c.ListPackages(context.Background(), model.Scope{Path: "g/p"}, ListPackagesOptions{})
	if err != nil || len(page.Items) != 1 || len(reqs) != 2 {
		t.Fatalf("reqs %d, items %+v, err %v", len(reqs), page.Items, err)
	}
	if !raw(c).missing[[2]string{"Package", "status"}] || !strings.Contains(reqs[1].Query, "statusMessage") {
		t.Fatalf("missing = %v, query =\n%s", raw(c).missing, reqs[1].Query)
	}
}

// An answer that teaches nothing new (a cross-type field, or a field already
// omitted) never triggers a second identical request.
func TestUnchangedRebuildIsNotSentTwice(t *testing.T) {
	var reqs []gqlRequest
	c := registryServer(t, "", &reqs, constBody(pkgStatusMissing))

	// First MR call: Package is not selected by MRs, so 1 request.
	_, err := c.ListMergeRequests(context.Background(), "g/p", ListMergeRequestsOptions{})
	if err == nil || len(reqs) != 1 {
		t.Fatalf("MR call: %d requests, err = %v; want 1", len(reqs), err)
	}

	// First packages call: learns Package.status and retries without it (2 requests).
	reqs = nil
	_, err = c.ListPackages(context.Background(), model.Scope{Path: "g/p"}, ListPackagesOptions{})
	if err == nil || len(reqs) != 2 {
		t.Fatalf("packages call 1: %d requests, err = %v; want 2", len(reqs), err)
	}

	// Second packages call: Package.status is already omitted, so 1 request.
	reqs = nil
	_, err = c.ListPackages(context.Background(), model.Scope{Path: "g/p"}, ListPackagesOptions{})
	if err == nil || len(reqs) != 1 {
		t.Fatalf("packages call 2: %d requests, err = %v; want 1", len(reqs), err)
	}

	// Even when learnMissing reports a missing optional field, an unchanged
	// rebuilt query is never sent a second time.
	reqs = nil
	fixed := func() string { return "query { package { status } }" }
	var out struct{}
	err = raw(c).graphqlOptional(context.Background(), []string{"Package"}, fixed, nil, &out)
	if err == nil || len(reqs) != 1 {
		t.Fatalf("unchanged rebuild: %d requests, err = %v; want 1", len(reqs), err)
	}
}

// When another tags list learns publishedAt missing (or sort rejected) after
// page 1 was loaded, asking for page 2 with page 1's cursor restarts from page
// 1 in NAME_ASC order instead of sending a PUBLISHED_AT_DESC cursor to NAME_ASC.
func TestTagsNextPageRestartsAfterLearnedPublishedAt(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  string
	}{
		{"publishedAt missing", `{"errors":[{"message":"Field 'publishedAt' doesn't exist on type 'ContainerRepositoryTag'"}]}`},
		{"sort rejected", `{"errors":[{"message":"Variable $sort of type ContainerRepositoryTagSort was provided invalid value"}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkTagsNextPageRestarts(t, tc.err)
		})
	}
}

func tagsOrderSwitchBody(teach *bool, errJSON string) func(gqlRequest) string {
	return func(req gqlRequest) string {
		if !*teach {
			// A server cursor that starts with the other sort's name must still be
			// recognised as belonging to PUBLISHED_AT_DESC.
			return `{"data":{"containerRepository":{"tags":{"pageInfo":{"hasNextPage":true,"endCursor":"NAME_ASC:pub-c1"},"nodes":[{"name":"newest-1"}]}}}}`
		}
		if strings.Contains(req.Query, "publishedAt") || req.Variables["sort"] == sortPublished {
			return errJSON
		}
		if req.Variables["after"] == "name-c1" {
			return `{"data":{"containerRepository":{"tags":{"pageInfo":{"hasNextPage":true,"endCursor":""},"nodes":[{"name":"alpha-2"}]}}}}`
		}
		return `{"data":{"containerRepository":{"tags":{"pageInfo":{"hasNextPage":true,"endCursor":"name-c1"},"nodes":[{"name":"alpha-1"}]}}}}`
	}
}

func checkTagsNextPageRestarts(t *testing.T, errJSON string) {
	t.Helper()
	const otherRepoGID = "gid://gitlab/ContainerRepository/9000030"
	teach := false
	var reqs []gqlRequest
	c := registryServer(t, "", &reqs, tagsOrderSwitchBody(&teach, errJSON))

	page1, err := c.ListImageTags(context.Background(), repoGID, ListTagsOptions{})
	if err != nil || page1.Next == "" || page1.Restarted || reqs[0].Variables["sort"] != sortPublished {
		t.Fatalf("page1: %+v, err %v, reqs %+v", page1, err, reqs)
	}

	// While the order stays PUBLISHED_AT_DESC, the colon-bearing cursor is sent back intact.
	reqs = nil
	if _, err := c.ListImageTags(context.Background(), repoGID, ListTagsOptions{After: page1.Next}); err != nil || reqs[0].Variables["after"] != "NAME_ASC:pub-c1" {
		t.Fatalf("same-order cursor: vars %v, err %v", reqs[0].Variables, err)
	}

	teach = true
	if _, err := c.ListImageTags(context.Background(), otherRepoGID, ListTagsOptions{}); err != nil {
		t.Fatalf("other list: %v", err)
	}

	reqs = nil
	page2, err := c.ListImageTags(context.Background(), repoGID, ListTagsOptions{After: page1.Next})
	_, hasAfter := reqs[0].Variables["after"]
	if err != nil || len(reqs) != 1 || hasAfter || reqs[0].Variables["sort"] != sortByName {
		t.Fatalf("restarted page: reqs %+v, err %v", reqs, err)
	}
	if !page2.Restarted || len(page2.Items) != 1 || page2.Items[0].Name != "alpha-1" || page2.Next == "" {
		t.Fatalf("restarted items: %+v", page2)
	}

	checkTagsContinuedNameOrder(t, c, &reqs, page2.Next)
}

func checkTagsContinuedNameOrder(t *testing.T, c Client, reqs *[]gqlRequest, after string) {
	t.Helper()
	*reqs = nil
	page3, err := c.ListImageTags(context.Background(), repoGID, ListTagsOptions{After: after})
	if err != nil || len(*reqs) != 1 || (*reqs)[0].Variables["after"] != "name-c1" || (*reqs)[0].Variables["sort"] != sortByName {
		t.Fatalf("next name page: reqs %+v, err %v", *reqs, err)
	}
	// hasNextPage with an empty endCursor leaves Next empty instead of a bare sort prefix.
	if len(page3.Items) != 1 || page3.Items[0].Name != "alpha-2" || page3.Next != "" {
		t.Fatalf("next name items: %+v", page3)
	}
}

// A server that repeats an already-learned ContainerRepositoryTag field gets
// no second identical request.
// A field learned missing is no longer asked for, so a repeated answer teaches
// nothing and the first page is not asked twice.
func TestTagsLearnedFieldIsNotAskedAgain(t *testing.T) {
	var reqs []gqlRequest
	c := registryServer(t, "", &reqs, constBody(`{"errors":[{"message":"Field 'publishedAt' doesn't exist on type 'ContainerRepositoryTag'"}]}`))
	if _, err := c.ListImageTags(context.Background(), repoGID, ListTagsOptions{}); err == nil || len(reqs) != 2 {
		t.Fatalf("first call: %d requests, err %v; want 2", len(reqs), err)
	}
	reqs = nil
	if _, err := c.ListImageTags(context.Background(), repoGID, ListTagsOptions{}); err == nil || len(reqs) != 1 {
		t.Fatalf("repeat call: %d requests, err %v; want 1", len(reqs), err)
	}
}
