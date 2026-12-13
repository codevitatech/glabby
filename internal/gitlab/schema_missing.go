package gitlab

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// optionalFields are the fields a query asks for only when the server has
// them, by GraphQL type. Only these can be learned as missing.
func optionalFields() map[string][]string {
	names := func(sel [][2]string) []string {
		out := make([]string, len(sel))
		for i, f := range sel {
			out[i] = f[0]
		}
		return out
	}
	return map[string][]string{
		"MergeRequest":           names(mrOptionalFields()),
		"CiRunner":               names(runnerOptionalFields()),
		"Project":                {"containerRegistryEnabled"},
		"ContainerRepositoryTag": names(tagOptionalFields),
		"Package":                names(packageOptional),
		"PackageDetailsType":     names(packageOptional),
		"PackageFile":            {"fileSha256", "fileMetadata"},
		"HelmFileMetadata":       {"channel"},
	}
}

var (
	missingFieldRE = regexp.MustCompile(`^Field '(\w+)' doesn't exist on type '(\w+)'`)
	missingTypeRE  = regexp.MustCompile(`^No such type (\w+), so it can't be a fragment condition`)
)

// learnMissing records the optional fields of types that err, the server's own
// answer, says do not exist, for the life of the client. It reports whether
// there is one, so that the query is built again, also when another request
// learned it meanwhile. A permission or a transient error has another text and
// teaches nothing, and an answer teaches nothing about a type or field the
// query did not select.
func (c *client) learnMissing(query string, types []string, err error) bool {
	var gqlErr *GraphQLError
	if !errors.As(err, &gqlErr) {
		return false
	}
	learned := false
	for _, msg := range gqlErr.Messages {
		if c.learnOneMissing(query, types, msg) {
			learned = true
		}
	}
	return learned
}

func (c *client) learnOneMissing(query string, types []string, msg string) bool {
	if m := missingFieldRE.FindStringSubmatch(msg); m != nil {
		return slices.Contains(types, m[2]) && selects(query, m[1]) && c.markMissing(m[2], m[1])
	}
	m := missingTypeRE.FindStringSubmatch(msg)
	if m == nil || !slices.Contains(types, m[1]) || !selects(query, m[1]) {
		return false
	}
	learned := false
	for _, f := range optionalFields()[m[1]] {
		if c.markMissing(m[1], f) {
			learned = true
		}
	}
	return learned
}

// selects reports whether query names word as a whole word.
func selects(query, word string) bool {
	return slices.Contains(strings.FieldsFunc(query, func(r rune) bool {
		return r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}), word)
}

// markMissing remembers an optional field as missing; false when it is not an
// optional field.
func (c *client) markMissing(typ, field string) bool {
	for _, f := range optionalFields()[typ] {
		if f != field {
			continue
		}
		c.schemaMu.Lock()
		defer c.schemaMu.Unlock()
		if c.missing == nil {
			c.missing = map[[2]string]bool{}
		}
		c.missing[[2]string{typ, field}] = true
		return true
	}
	return false
}

func (c *client) isMissing(typ, field string) bool {
	c.schemaMu.Lock()
	defer c.schemaMu.Unlock()
	return c.missing[[2]string{typ, field}]
}

// graphqlOptional runs the query that build makes for the fields of types the
// server is known to have. When the server answers that an optional field of
// types does not exist (its schema could not be read, or an older answer is
// stale), it builds and asks once more when the rebuilt query differs.
func (c *client) graphqlOptional(ctx context.Context, types []string, build func() string, vars map[string]any, out any) error {
	query := build()
	return c.graphqlOptionalPage(ctx, &query, types, build, vars, out)
}

// graphqlOptionalPage is graphqlOptional for a query that several pages share:
// it replaces *query and asks again only when a learned field changes the
// rebuilt query.
func (c *client) graphqlOptionalPage(ctx context.Context, query *string, types []string, build func() string, vars map[string]any, out any) error {
	failed := *query
	err := c.graphql(ctx, failed, vars, out)
	if !c.learnMissing(failed, types, err) {
		return err
	}
	next := build()
	if next == failed {
		return err
	}
	*query = next
	return c.graphql(ctx, *query, vars, out)
}
