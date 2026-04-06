package handlers

import (
	"bytes"
	"html/template"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
)

// DocPage represents a documentation page.
type DocPage struct {
	Title    string
	Slug     string
	Category string
	Content  template.HTML
	Path     string
	Order    int
}

// NavItem represents a navigation item.
type NavItem struct {
	Title string
	Slug  string
	Path  string
	Order int
}

// NavCategory represents a category of navigation items.
type NavCategory struct {
	Name  string
	Items []NavItem
	Order int
}

// PageData is passed to the page template.
type PageData struct {
	Title      string
	Content    template.HTML
	Navigation []NavCategory
	CurrentDoc string
}

// DocsLoader handles loading and parsing markdown documentation.
type DocsLoader struct {
	docsDir    string
	rootDir    string
	md         goldmark.Markdown
	Pages      map[string]*DocPage
	Navigation []NavCategory
}

// Category configuration with display names and order
var categoryConfig = map[string]struct {
	DisplayName string
	Order       int
}{
	"general":    {"General", 0},
	"guides":     {"Guides", 1},
	"services":   {"Services", 2},
	"algorithms": {"Algorithms", 3},
	"trading":    {"Risk Management", 4},
}

// Document order within categories
var docOrder = map[string]int{
	// General
	"readme":       0,
	"changelog":    1,
	"contributing": 2,
	"security":     3,
	// Guides
	"overview":               0,
	"architecture":           1,
	"configuration":          2,
	"trading-profiles":       3,
	"telegram-notifications": 4,
	"profiling":              5,
	"multi-exchange":         6,
	"redis-data-samples":     7,
	// Services
	"direction":     0,
	"liquidation":   1,
	"watchlist":     2,
	"execution":     3,
	"order-manager": 4,
	// Algorithms
	"swing-points":     0,
	"market-structure": 1,
	"choch":            2,
	"bos":              3,
	"volume-rejection": 4,
	"fvg":              5,
	"orderblock":       6,
	"atr":              7,
	"choch-exit":       8,
	// Risk Management (trading folder)
	"entry-sl-tp":     0,
	"trailing-stop":   1,
	"risk-management": 2,
}

// NewDocsLoader creates a new documentation loader.
func NewDocsLoader(docsDir, rootDir string) *DocsLoader {
	return &DocsLoader{
		docsDir: docsDir,
		rootDir: rootDir,
		md: goldmark.New(
			goldmark.WithExtensions(extension.GFM, extension.Table),
			goldmark.WithParserOptions(parser.WithAutoHeadingID()),
			goldmark.WithRendererOptions(html.WithUnsafe()),
		),
		Pages: make(map[string]*DocPage),
	}
}

// Load loads all documentation files.
func (l *DocsLoader) Load() error {
	l.Pages = make(map[string]*DocPage)

	rootFiles := []string{"README.md", "CONTRIBUTING.md", "CHANGELOG.md", "SECURITY.md"}
	for _, f := range rootFiles {
		path := filepath.Join(l.rootDir, f)
		if _, err := os.Stat(path); err == nil {
			if err := l.loadFile(path, "general"); err != nil {
				log.Printf("Warning: failed to load %s: %v", f, err)
			}
		}
	}

	err := filepath.WalkDir(l.docsDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".md") {
			return nil
		}
		return l.loadFile(path, l.categorize(path))
	})
	if err != nil && !os.IsNotExist(err) {
		return err
	}

	l.buildNavigation()
	return nil
}

func (l *DocsLoader) loadFile(path, category string) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	var buf bytes.Buffer
	if err := l.md.Convert(content, &buf); err != nil {
		return err
	}

	title := extractTitle(content)
	slug := pathToSlug(path)

	order := 99
	if o, ok := docOrder[slug]; ok {
		order = o
	}

	l.Pages[slug] = &DocPage{
		Title:    title,
		Slug:     slug,
		Category: category,
		Content:  template.HTML(buf.String()),
		Path:     path,
		Order:    order,
	}

	return nil
}

func extractTitle(content []byte) string {
	lines := strings.Split(string(content), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "# ") {
			return strings.TrimPrefix(line, "# ")
		}
	}
	return "Untitled"
}

func pathToSlug(path string) string {
	slug := strings.TrimSuffix(filepath.Base(path), ".md")
	slug = strings.ToLower(slug)
	slug = regexp.MustCompile(`[^a-z0-9-]`).ReplaceAllString(slug, "-")
	return slug
}

func (l *DocsLoader) categorize(path string) string {
	rel, err := filepath.Rel(l.docsDir, path)
	if err != nil {
		return "general"
	}

	parts := strings.Split(rel, string(filepath.Separator))
	if len(parts) > 1 {
		dir := strings.ToLower(parts[0])
		if _, ok := categoryConfig[dir]; ok {
			return dir
		}
	}

	return "general"
}

func (l *DocsLoader) buildNavigation() {
	categoryMap := make(map[string][]NavItem)

	for slug, page := range l.Pages {
		categoryMap[page.Category] = append(categoryMap[page.Category], NavItem{
			Title: page.Title,
			Slug:  slug,
			Path:  page.Path,
			Order: page.Order,
		})
	}

	for cat := range categoryMap {
		sort.Slice(categoryMap[cat], func(i, j int) bool {
			if categoryMap[cat][i].Order != categoryMap[cat][j].Order {
				return categoryMap[cat][i].Order < categoryMap[cat][j].Order
			}
			return categoryMap[cat][i].Title < categoryMap[cat][j].Title
		})
	}

	l.Navigation = nil

	var categories []NavCategory
	for catKey, items := range categoryMap {
		if len(items) == 0 {
			continue
		}
		cfg, ok := categoryConfig[catKey]
		if !ok {
			cfg = struct {
				DisplayName string
				Order       int
			}{catKey, 99}
		}
		categories = append(categories, NavCategory{
			Name:  cfg.DisplayName,
			Items: items,
			Order: cfg.Order,
		})
	}

	sort.Slice(categories, func(i, j int) bool {
		return categories[i].Order < categories[j].Order
	})

	l.Navigation = categories
}

// Search searches documentation for a query string.
func (l *DocsLoader) Search(query string) []map[string]string {
	query = strings.ToLower(query)
	var results []map[string]string

	for slug, page := range l.Pages {
		if strings.Contains(strings.ToLower(page.Title), query) ||
			strings.Contains(strings.ToLower(string(page.Content)), query) {
			results = append(results, map[string]string{
				"title": page.Title,
				"slug":  slug,
			})
		}
	}

	return results
}

// DocsTemplate is the HTML template for documentation pages.
var DocsTemplate = template.Must(template.New("page").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>{{.Title}} - Quant Trading</title>
    <link rel="icon" type="image/svg+xml" href="/static/favicon.svg">
    <link rel="preconnect" href="https://fonts.googleapis.com">
    <link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
    <link href="https://fonts.googleapis.com/css2?family=Inter:wght@400;500;600&family=JetBrains+Mono:wght@400;500&display=swap" rel="stylesheet">
    <link rel="stylesheet" href="/static/style.css">
    <link rel="stylesheet" href="https://cdnjs.cloudflare.com/ajax/libs/highlight.js/11.9.0/styles/github-dark.min.css">
    <style>
        pre code.hljs { display: block; overflow-x: auto; padding: 1em; }
        code.hljs { padding: 3px 5px; }
    </style>
</head>
<body>
    <header class="header">
        <button class="menu-toggle" onclick="toggleSidebar()">☰</button>
        <a href="/doc/readme" class="header-logo">
            <span>⚡</span> Quant Trading
        </a>
        <nav class="header-nav">
            <a href="/account">Account</a>
            <a href="/liquidation">Liquidation</a>
            <a href="/trades">Trades</a>
        </nav>
        <div class="header-right">
            <span id="trading-profile-badge" style="display:none; padding: 4px 10px; border-radius: 4px; font-size: 11px; font-weight: 600; color: white; margin-right: 12px;"></span>
            <div class="header-status">
                <span class="status-dot"></span>
                <span>Online</span>
            </div>
        </div>
    </header>

    <div class="app-container">
        <nav class="sidebar" id="sidebar">
            <div class="sidebar-header">
                <div class="search-box">
                    <input type="text" id="search" placeholder="Search docs... (⌘K)" autocomplete="off">
                    <div class="search-results" id="search-results"></div>
                </div>
            </div>
            {{range .Navigation}}
            <div class="nav-category">
                <div class="nav-category-title">{{.Name}}</div>
                {{range .Items}}
                <a href="/doc/{{.Slug}}" class="nav-item{{if eq .Slug $.CurrentDoc}} active{{end}}">{{.Title}}</a>
                {{end}}
            </div>
            {{end}}
        </nav>

        <main class="main">
            <article class="content">
                {{.Content}}
            </article>
        </main>
    </div>

    <script src="https://cdnjs.cloudflare.com/ajax/libs/highlight.js/11.9.0/highlight.min.js"></script>
    <script src="https://cdnjs.cloudflare.com/ajax/libs/highlight.js/11.9.0/languages/go.min.js"></script>
    <script src="https://cdnjs.cloudflare.com/ajax/libs/highlight.js/11.9.0/languages/yaml.min.js"></script>
    <script src="https://cdnjs.cloudflare.com/ajax/libs/highlight.js/11.9.0/languages/bash.min.js"></script>
    <script src="https://cdnjs.cloudflare.com/ajax/libs/highlight.js/11.9.0/languages/json.min.js"></script>
    <script src="https://cdnjs.cloudflare.com/ajax/libs/highlight.js/11.9.0/languages/plaintext.min.js"></script>
    <script>
        document.querySelectorAll('pre code:not([class])').forEach(el => {
            el.classList.add('language-plaintext');
        });
        hljs.highlightAll();
    </script>
    <script src="/static/app.js"></script>
</body>
</html>
`))
