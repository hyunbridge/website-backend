package contentmd

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type Tag struct {
	ID   string
	Name string
	Slug string
}

type Link struct {
	ID        string
	Label     string
	URL       string
	LinkType  *string
	SortOrder int
}

type EditorialPostDocument struct {
	ID             string
	Slug           string
	Title          string
	Summary        string
	PublishedAt    string
	CoverImage     *string
	EnableComments bool
	Tags           []Tag
	BodyMarkdown   string
}

type EditorialProjectDocument struct {
	ID           string
	Slug         string
	Title        string
	Summary      string
	PublishedAt  string
	CoverImage   *string
	SortOrder    int
	Tags         []Tag
	Links        []Link
	BodyMarkdown string
}

type PostDocument struct {
	ID                string
	Slug              string
	Title             string
	Summary           string
	CreatedAt         string
	PublishedAt       string
	CoverImage        *string
	EnableComments    bool
	AuthorName        string
	AuthorAvatarURL   *string
	Tags              []Tag
	CreatedBy         string
	ChangeDescription *string
	BodyMarkdown      string
}

type ProjectDocument struct {
	ID                string
	Slug              string
	Title             string
	Summary           string
	CreatedAt         string
	PublishedAt       string
	CoverImage        *string
	SortOrder         int
	OwnerName         string
	OwnerAvatarURL    *string
	Tags              []Tag
	Links             []Link
	CreatedBy         string
	ChangeDescription *string
	BodyMarkdown      string
}

type markdownDocument struct {
	fields   map[string]string
	sections map[string][]map[string]string
	body     string
}

func BuildEditorialPostMarkdown(doc EditorialPostDocument) (string, error) {
	return buildMarkdownDocument([]frontmatterEntry{
		stringEntry("id", doc.ID),
		stringEntry("slug", doc.Slug),
		stringEntry("title", doc.Title),
		stringEntry("summary", doc.Summary),
		optionalStringEntry("publishedAt", doc.PublishedAt),
		boolEntry("enableComments", doc.EnableComments),
		nullableStringEntry("coverImage", doc.CoverImage),
		tagsEntry(doc.Tags),
	}, doc.BodyMarkdown)
}

func BuildEditorialProjectMarkdown(doc EditorialProjectDocument) (string, error) {
	return buildMarkdownDocument([]frontmatterEntry{
		stringEntry("id", doc.ID),
		stringEntry("slug", doc.Slug),
		stringEntry("title", doc.Title),
		stringEntry("summary", doc.Summary),
		optionalStringEntry("publishedAt", doc.PublishedAt),
		intEntry("sortOrder", doc.SortOrder),
		nullableStringEntry("coverImage", doc.CoverImage),
		tagsEntry(doc.Tags),
		linksEntry(doc.Links),
	}, doc.BodyMarkdown)
}

func BuildPostMarkdown(doc PostDocument) (string, error) {
	return buildMarkdownDocument([]frontmatterEntry{
		stringEntry("id", doc.ID),
		stringEntry("slug", doc.Slug),
		stringEntry("title", doc.Title),
		stringEntry("summary", doc.Summary),
		stringEntry("createdAt", doc.CreatedAt),
		optionalStringEntry("publishedAt", doc.PublishedAt),
		boolEntry("enableComments", doc.EnableComments),
		nullableStringEntry("coverImage", doc.CoverImage),
		stringEntry("authorName", doc.AuthorName),
		nullableStringEntry("authorAvatarUrl", doc.AuthorAvatarURL),
		optionalStringEntry("createdBy", doc.CreatedBy),
		nullableStringEntry("changeDescription", doc.ChangeDescription),
		tagsEntry(doc.Tags),
	}, doc.BodyMarkdown)
}

func BuildProjectMarkdown(doc ProjectDocument) (string, error) {
	return buildMarkdownDocument([]frontmatterEntry{
		stringEntry("id", doc.ID),
		stringEntry("slug", doc.Slug),
		stringEntry("title", doc.Title),
		stringEntry("summary", doc.Summary),
		stringEntry("createdAt", doc.CreatedAt),
		optionalStringEntry("publishedAt", doc.PublishedAt),
		intEntry("sortOrder", doc.SortOrder),
		nullableStringEntry("coverImage", doc.CoverImage),
		stringEntry("ownerName", doc.OwnerName),
		nullableStringEntry("ownerAvatarUrl", doc.OwnerAvatarURL),
		optionalStringEntry("createdBy", doc.CreatedBy),
		nullableStringEntry("changeDescription", doc.ChangeDescription),
		tagsEntry(doc.Tags),
		linksEntry(doc.Links),
	}, doc.BodyMarkdown)
}

type frontmatterEntry struct {
	key   string
	value *yaml.Node
}

func buildMarkdownDocument(entries []frontmatterEntry, body string) (string, error) {
	mapping := &yaml.Node{Kind: yaml.MappingNode}
	for _, entry := range entries {
		mapping.Content = append(mapping.Content, yamlKeyNode(entry.key), entry.value)
	}

	payload, err := yaml.Marshal(mapping)
	if err != nil {
		return "", err
	}
	var builder strings.Builder
	builder.WriteString("---\n")
	builder.Write(payload)
	builder.WriteString("---\n\n")
	builder.WriteString(strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n")))
	builder.WriteString("\n")
	return builder.String(), nil
}

func stringEntry(key string, value string) frontmatterEntry {
	return frontmatterEntry{key: key, value: yamlStringNode(value)}
}

func optionalStringEntry(key string, value string) frontmatterEntry {
	if strings.TrimSpace(value) == "" {
		return frontmatterEntry{key: key, value: yamlNullNode()}
	}
	return stringEntry(key, value)
}

func nullableStringEntry(key string, value *string) frontmatterEntry {
	if value == nil || strings.TrimSpace(*value) == "" {
		return frontmatterEntry{key: key, value: yamlNullNode()}
	}
	return stringEntry(key, *value)
}

func boolEntry(key string, value bool) frontmatterEntry {
	return frontmatterEntry{
		key: key,
		value: &yaml.Node{
			Kind:  yaml.ScalarNode,
			Tag:   "!!bool",
			Value: strconv.FormatBool(value),
		},
	}
}

func intEntry(key string, value int) frontmatterEntry {
	return frontmatterEntry{
		key: key,
		value: &yaml.Node{
			Kind:  yaml.ScalarNode,
			Tag:   "!!int",
			Value: strconv.Itoa(value),
		},
	}
}

func tagsEntry(tags []Tag) frontmatterEntry {
	items := make([]*yaml.Node, 0, len(tags))
	for _, tag := range tags {
		items = append(items, yamlMappingNode([]frontmatterEntry{
			stringEntry("id", tag.ID),
			stringEntry("name", tag.Name),
			stringEntry("slug", tag.Slug),
		}))
	}
	return frontmatterEntry{key: "tags", value: yamlSequenceNode(items)}
}

func linksEntry(links []Link) frontmatterEntry {
	items := make([]*yaml.Node, 0, len(links))
	for _, link := range links {
		items = append(items, yamlMappingNode([]frontmatterEntry{
			stringEntry("id", link.ID),
			stringEntry("label", link.Label),
			stringEntry("url", link.URL),
			nullableStringEntry("linkType", link.LinkType),
			intEntry("sortOrder", link.SortOrder),
		}))
	}
	return frontmatterEntry{key: "links", value: yamlSequenceNode(items)}
}

func yamlMappingNode(entries []frontmatterEntry) *yaml.Node {
	node := &yaml.Node{Kind: yaml.MappingNode}
	for _, entry := range entries {
		node.Content = append(node.Content, yamlKeyNode(entry.key), entry.value)
	}
	return node
}

func yamlSequenceNode(items []*yaml.Node) *yaml.Node {
	node := &yaml.Node{Kind: yaml.SequenceNode}
	for _, item := range items {
		node.Content = append(node.Content, item)
	}
	return node
}

func yamlStringNode(value string) *yaml.Node {
	return &yaml.Node{
		Kind:  yaml.ScalarNode,
		Tag:   "!!str",
		Value: value,
		Style: yaml.DoubleQuotedStyle,
	}
}

func yamlKeyNode(value string) *yaml.Node {
	return &yaml.Node{
		Kind:  yaml.ScalarNode,
		Tag:   "!!str",
		Value: value,
	}
}

func yamlNullNode() *yaml.Node {
	return &yaml.Node{
		Kind:  yaml.ScalarNode,
		Tag:   "!!null",
		Value: "null",
	}
}

func ParseEditorialPostDocument(payload []byte) (EditorialPostDocument, error) {
	document, err := parseMarkdownDocument(payload)
	if err != nil {
		return EditorialPostDocument{}, err
	}
	return EditorialPostDocument{
		ID:             document.fields["id"],
		Slug:           document.fields["slug"],
		Title:          document.fields["title"],
		Summary:        document.fields["summary"],
		PublishedAt:    document.fields["publishedAt"],
		CoverImage:     nilIfEmpty(document.fields["coverImage"]),
		EnableComments: parseBool(document.fields["enableComments"]),
		Tags:           parseTags(document.sections["tags"]),
		BodyMarkdown:   document.body,
	}, nil
}

func ParseEditorialProjectDocument(payload []byte) (EditorialProjectDocument, error) {
	document, err := parseMarkdownDocument(payload)
	if err != nil {
		return EditorialProjectDocument{}, err
	}
	return EditorialProjectDocument{
		ID:           document.fields["id"],
		Slug:         document.fields["slug"],
		Title:        document.fields["title"],
		Summary:      document.fields["summary"],
		PublishedAt:  document.fields["publishedAt"],
		CoverImage:   nilIfEmpty(document.fields["coverImage"]),
		SortOrder:    parseInt(document.fields["sortOrder"]),
		Tags:         parseTags(document.sections["tags"]),
		Links:        parseLinks(document.sections["links"]),
		BodyMarkdown: document.body,
	}, nil
}

func ParsePostDocument(payload []byte) (PostDocument, error) {
	document, err := parseMarkdownDocument(payload)
	if err != nil {
		return PostDocument{}, err
	}
	return PostDocument{
		ID:                document.fields["id"],
		Slug:              document.fields["slug"],
		Title:             document.fields["title"],
		Summary:           document.fields["summary"],
		CreatedAt:         document.fields["createdAt"],
		PublishedAt:       document.fields["publishedAt"],
		CoverImage:        nilIfEmpty(document.fields["coverImage"]),
		EnableComments:    parseBool(document.fields["enableComments"]),
		AuthorName:        document.fields["authorName"],
		AuthorAvatarURL:   nilIfEmpty(document.fields["authorAvatarUrl"]),
		Tags:              parseTags(document.sections["tags"]),
		CreatedBy:         document.fields["createdBy"],
		ChangeDescription: nilIfEmpty(document.fields["changeDescription"]),
		BodyMarkdown:      document.body,
	}, nil
}

func ParseProjectDocument(payload []byte) (ProjectDocument, error) {
	document, err := parseMarkdownDocument(payload)
	if err != nil {
		return ProjectDocument{}, err
	}
	return ProjectDocument{
		ID:                document.fields["id"],
		Slug:              document.fields["slug"],
		Title:             document.fields["title"],
		Summary:           document.fields["summary"],
		CreatedAt:         document.fields["createdAt"],
		PublishedAt:       document.fields["publishedAt"],
		CoverImage:        nilIfEmpty(document.fields["coverImage"]),
		SortOrder:         parseInt(document.fields["sortOrder"]),
		OwnerName:         document.fields["ownerName"],
		OwnerAvatarURL:    nilIfEmpty(document.fields["ownerAvatarUrl"]),
		Tags:              parseTags(document.sections["tags"]),
		Links:             parseLinks(document.sections["links"]),
		CreatedBy:         document.fields["createdBy"],
		ChangeDescription: nilIfEmpty(document.fields["changeDescription"]),
		BodyMarkdown:      document.body,
	}, nil
}

func parseMarkdownDocument(payload []byte) (markdownDocument, error) {
	content := strings.ReplaceAll(string(payload), "\r\n", "\n")
	if !strings.HasPrefix(content, "---\n") {
		return markdownDocument{}, errors.New("markdown document is missing frontmatter")
	}

	parts := strings.SplitN(content, "\n---\n", 2)
	if len(parts) != 2 {
		return markdownDocument{}, errors.New("markdown document has invalid frontmatter")
	}

	fields, sections, err := parseFrontmatter(strings.TrimPrefix(parts[0], "---\n"))
	if err != nil {
		return markdownDocument{}, err
	}

	return markdownDocument{
		fields:   fields,
		sections: sections,
		body:     strings.TrimSpace(parts[1]),
	}, nil
}

func parseFrontmatter(raw string) (map[string]string, map[string][]map[string]string, error) {
	var payload map[string]any
	if err := yaml.Unmarshal([]byte(raw), &payload); err != nil {
		return nil, nil, errors.New("markdown document has invalid frontmatter")
	}

	fields := make(map[string]string)
	sections := make(map[string][]map[string]string)

	for key, value := range payload {
		switch typed := value.(type) {
		case []any:
			items, ok := normalizeSection(typed)
			if !ok {
				return nil, nil, errors.New("markdown document has invalid frontmatter")
			}
			sections[key] = items
		default:
			fields[key] = stringifyValue(typed)
		}
	}

	return fields, sections, nil
}

func normalizeSection(values []any) ([]map[string]string, bool) {
	items := make([]map[string]string, 0, len(values))
	for _, value := range values {
		record, ok := value.(map[string]any)
		if !ok {
			return nil, false
		}
		item := make(map[string]string, len(record))
		for key, child := range record {
			item[key] = stringifyValue(child)
		}
		items = append(items, item)
	}
	return items, true
}

func parseTags(items []map[string]string) []Tag {
	tags := make([]Tag, 0, len(items))
	for _, item := range items {
		tags = append(tags, Tag{
			ID:   item["id"],
			Name: item["name"],
			Slug: item["slug"],
		})
	}
	return tags
}

func parseLinks(items []map[string]string) []Link {
	links := make([]Link, 0, len(items))
	for _, item := range items {
		links = append(links, Link{
			ID:        item["id"],
			Label:     item["label"],
			URL:       item["url"],
			LinkType:  nilIfEmpty(item["linkType"]),
			SortOrder: parseInt(item["sortOrder"]),
		})
	}
	return links
}

func stringifyValue(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case bool:
		if typed {
			return "true"
		}
		return "false"
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case float64:
		if typed == float64(int64(typed)) {
			return strconv.FormatInt(int64(typed), 10)
		}
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		payload, err := json.Marshal(typed)
		if err != nil {
			return ""
		}
		return string(payload)
	}
}

func parseBool(value string) bool {
	return strings.EqualFold(strings.TrimSpace(value), "true")
}

func parseInt(value string) int {
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return 0
	}
	return parsed
}

func nilIfEmpty(value string) *string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	copyValue := value
	return &copyValue
}
