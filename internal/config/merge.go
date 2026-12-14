package config

import (
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
)

type mapSchema struct {
	known   map[string]bool
	submaps map[string]mapSchema
	byName  map[string]bool
}

type kvPair struct {
	key, val *yaml.Node
	name     string
}

func configMapSchema() mapSchema {
	ai := structMapSchema(reflect.TypeFor[AIConfig](), nil, nil)
	return structMapSchema(
		reflect.TypeFor[Config](),
		map[string]mapSchema{"ai": ai},
		map[string]bool{"contexts": true},
	)
}

func contextMapSchema() mapSchema {
	return structMapSchema(reflect.TypeFor[Context](), nil, nil)
}

func structMapSchema(t reflect.Type, submaps map[string]mapSchema, byName map[string]bool) mapSchema {
	known := make(map[string]bool, t.NumField())
	for i := range t.NumField() {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		name, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		if name == "-" {
			continue
		}
		if name == "" {
			name = strings.ToLower(f.Name)
		}
		known[name] = true
	}
	return mapSchema{known: known, submaps: submaps, byName: byName}
}

// marshalConfig encodes c into doc when doc is a mergeable YAML document
// without aliases, preserving comments and unknown keys. It falls back to a
// plain yaml.Marshal when the merge cannot be used: an alias in the old file,
// or a merged file that would not load back as exactly c.
func marshalConfig(c *Config, doc *yaml.Node) ([]byte, error) {
	if !canMergeDoc(doc) {
		return yaml.Marshal(c)
	}
	var fresh yaml.Node
	if err := fresh.Encode(c); err != nil {
		return nil, err
	}
	mergeDocument(doc, &fresh)
	data, err := yaml.Marshal(doc)
	if err != nil || !reloadsAs(data, c) {
		return yaml.Marshal(c)
	}
	return data, nil
}

// reloadsAs reports whether data passes the same checks as load and decodes to
// c. yaml.v3 can emit a merged document it cannot read back (a line comment
// before an anchor), so the merge is never trusted without this check.
func reloadsAs(data []byte, c *Config) bool {
	var back yaml.Node
	if yaml.Unmarshal(data, &back) != nil || countYAMLNodes(&back) > maxYAMLNodes {
		return false
	}
	var got Config
	if back.Decode(&got) != nil {
		return false
	}
	return reflect.DeepEqual(normalizeConfig(&got), normalizeConfig(c))
}

// normalizeConfig returns a copy where empty slices are nil, because the YAML
// round trip cannot tell them apart.
func normalizeConfig(c *Config) Config {
	cp := *c
	cp.Contexts = append([]Context(nil), c.Contexts...)
	cp.Experimental = append([]string(nil), c.Experimental...)
	cp.AI.Command = append([]string(nil), c.AI.Command...)
	return cp
}

// canMergeDoc accepts a document with one root node and no alias. An empty
// document (an empty or comment-only file) is given an empty mapping root.
func canMergeDoc(doc *yaml.Node) bool {
	if doc == nil {
		return false
	}
	if doc.Kind == 0 && len(doc.Content) == 0 {
		doc.Kind = yaml.DocumentNode
		doc.Content = []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 {
		return false
	}
	return !hasAliasOrMerge(doc)
}

func hasAliasOrMerge(n *yaml.Node) bool {
	if n == nil {
		return false
	}
	if n.Kind == yaml.AliasNode || n.Alias != nil || hasMappingMergeKey(n) {
		return true
	}
	for _, child := range n.Content {
		if hasAliasOrMerge(child) {
			return true
		}
	}
	return false
}

func hasMappingMergeKey(n *yaml.Node) bool {
	if n.Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := n.Content[i]
		if k.Kind == yaml.ScalarNode && k.Value == "<<" &&
			(k.Tag == "" || k.Tag == "!" || k.Tag == "!!merge" || k.Tag == "tag:yaml.org,2002:merge") {
			return true
		}
	}
	return false
}

func mergeDocument(doc, fresh *yaml.Node) {
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode || fresh.Kind != yaml.MappingNode {
		replaceKeepComments(root, fresh)
		return
	}
	root.Tag = fresh.Tag
	root.Anchor = ""
	var first *yaml.Node
	if len(root.Content) > 0 {
		first = root.Content[0]
	}
	mergeMapping(root, fresh, configMapSchema())
	if first != nil && first.HeadComment != "" && (len(root.Content) == 0 || root.Content[0] != first) {
		carryHeadComment(doc, root, first.HeadComment)
	}
}

// carryHeadComment keeps the comment above a dropped first key: it moves to
// the new first key, or to the document when no key is left.
func carryHeadComment(doc, root *yaml.Node, head string) {
	target := &doc.HeadComment
	if len(root.Content) > 0 {
		target = &root.Content[0].HeadComment
	}
	if *target != "" {
		head += "\n" + *target
	}
	*target = head
}

func indexMapping(src *yaml.Node) (map[string]*yaml.Node, []kvPair) {
	byKey := make(map[string]*yaml.Node, len(src.Content)/2)
	order := make([]kvPair, 0, len(src.Content)/2)
	for i := 0; i+1 < len(src.Content); i += 2 {
		k, v := src.Content[i], src.Content[i+1]
		byKey[k.Value] = v
		order = append(order, kvPair{key: k, val: v, name: k.Value})
	}
	return byKey, order
}

func mergeMapping(dst, src *yaml.Node, schema mapSchema) {
	wasEmpty := len(dst.Content) == 0
	srcByKey, srcOrder := indexMapping(src)
	seen := make(map[string]bool, len(srcOrder))
	out := make([]*yaml.Node, 0, len(dst.Content)+len(src.Content))
	for i := 0; i+1 < len(dst.Content); i += 2 {
		dk, dv := dst.Content[i], dst.Content[i+1]
		if keepMappingEntry(dk, dv, srcByKey, seen, schema) {
			out = append(out, dk, dv)
		}
	}
	for _, p := range srcOrder {
		if !seen[p.name] {
			out = append(out, p.key, p.val)
		}
	}
	if wasEmpty && len(out) > 0 {
		dst.Style &^= yaml.FlowStyle
	}
	dst.Content = out
}

func keepMappingEntry(dk, dv *yaml.Node, srcByKey map[string]*yaml.Node, seen map[string]bool, schema mapSchema) bool {
	name, ok := scalarKey(dk)
	if !ok {
		return true
	}
	if sv, exists := srcByKey[name]; exists && !seen[name] {
		dk.Anchor = ""
		mergeField(dv, sv, name, schema)
		seen[name] = true
		return true
	}
	if !schema.known[name] {
		return true
	}
	if keepKnownSubmap(dv, name, schema) {
		dk.Anchor = ""
		return true
	}
	return false
}

// keepKnownSubmap removes known keys from an omitted sub-struct mapping and
// reports whether any unknown keys remain inside it.
func keepKnownSubmap(dv *yaml.Node, name string, schema mapSchema) bool {
	sub, ok := schema.submaps[name]
	if !ok || dv.Kind != yaml.MappingNode {
		return false
	}
	mergeMapping(dv, &yaml.Node{Kind: yaml.MappingNode}, sub)
	return len(dv.Content) > 0
}

func mergeField(dst, src *yaml.Node, name string, schema mapSchema) {
	if sub, ok := schema.submaps[name]; ok {
		if dst.Kind == yaml.MappingNode && src.Kind == yaml.MappingNode {
			dst.Tag = src.Tag
			dst.Anchor = ""
			mergeMapping(dst, src, sub)
			return
		}
		replaceKeepComments(dst, src)
		return
	}
	if schema.byName[name] {
		mergeContexts(dst, src)
		return
	}
	mergeValue(dst, src)
}

func mergeContexts(dst, src *yaml.Node) {
	if dst.Kind != yaml.SequenceNode || src.Kind != yaml.SequenceNode {
		replaceKeepComments(dst, src)
		return
	}
	wasEmpty := len(dst.Content) == 0
	oldByName := make(map[string][]*yaml.Node, len(dst.Content))
	for _, item := range dst.Content {
		if name, ok := contextName(item); ok {
			oldByName[name] = append(oldByName[name], item)
		}
	}
	ctxSchema := contextMapSchema()
	out := make([]*yaml.Node, 0, len(src.Content))
	for _, srcItem := range src.Content {
		name, ok := contextName(srcItem)
		if ok && len(oldByName[name]) > 0 {
			oldItem := oldByName[name][0]
			oldByName[name] = oldByName[name][1:]
			oldItem.Tag = srcItem.Tag
			oldItem.Anchor = ""
			mergeMapping(oldItem, srcItem, ctxSchema)
			out = append(out, oldItem)
			continue
		}
		out = append(out, srcItem)
	}
	if wasEmpty && len(out) > 0 {
		dst.Style &^= yaml.FlowStyle
	}
	dst.Tag = src.Tag
	dst.Anchor = ""
	dst.Content = out
}

func mergeValue(dst, src *yaml.Node) {
	switch {
	case dst.Kind == yaml.ScalarNode && src.Kind == yaml.ScalarNode:
		dst.Anchor = ""
		if dst.Value == src.Value && dst.ShortTag() == src.ShortTag() && dst.Style&yaml.TaggedStyle == 0 {
			return
		}
		dst.Value = src.Value
		dst.Tag = src.Tag
		dst.Style = src.Style
	case dst.Kind == yaml.SequenceNode && src.Kind == yaml.SequenceNode:
		mergeSequence(dst, src)
	default:
		replaceKeepComments(dst, src)
	}
}

// mergeSequence matches scalar items by value, so a removed item takes its
// comments with it and the others keep theirs; other items come from src.
func mergeSequence(dst, src *yaml.Node) {
	wasEmpty := len(dst.Content) == 0
	old := make(map[string][]*yaml.Node, len(dst.Content))
	for _, item := range dst.Content {
		if item.Kind == yaml.ScalarNode {
			old[item.Value] = append(old[item.Value], item)
		}
	}
	out := make([]*yaml.Node, len(src.Content))
	for i, srcItem := range src.Content {
		out[i] = srcItem
		if srcItem.Kind != yaml.ScalarNode || len(old[srcItem.Value]) == 0 {
			continue
		}
		dstItem := old[srcItem.Value][0]
		old[srcItem.Value] = old[srcItem.Value][1:]
		mergeValue(dstItem, srcItem)
		out[i] = dstItem
	}
	if wasEmpty && len(out) > 0 {
		dst.Style &^= yaml.FlowStyle
	}
	dst.Tag = src.Tag
	dst.Anchor = ""
	dst.Content = out
}

func replaceKeepComments(dst, src *yaml.Node) {
	head, line, foot := dst.HeadComment, dst.LineComment, dst.FootComment
	*dst = *src
	dst.HeadComment = head
	dst.LineComment = line
	dst.FootComment = foot
}

func scalarKey(n *yaml.Node) (string, bool) {
	if n == nil || n.Kind != yaml.ScalarNode {
		return "", false
	}
	if n.Tag == "" || n.Tag == "!!str" {
		return n.Value, true
	}
	var s string
	if err := n.Decode(&s); err != nil {
		return "", false
	}
	return s, true
}

func contextName(item *yaml.Node) (string, bool) {
	if item == nil || item.Kind != yaml.MappingNode {
		return "", false
	}
	for i := 0; i+1 < len(item.Content); i += 2 {
		k, ok := scalarKey(item.Content[i])
		if ok && k == "name" {
			return scalarKey(item.Content[i+1])
		}
	}
	return "", false
}
