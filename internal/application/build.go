// Package application contiene los casos de uso del generador.
package application

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/nefdevelop/godian/internal/domain"
	"github.com/nefdevelop/godian/internal/i18n"
	"github.com/nefdevelop/godian/internal/infrastructure/adminui"
	"github.com/nefdevelop/godian/internal/infrastructure/minify"
)

// ContentLoader es el puerto de carga de contenido.
type ContentLoader interface {
	Load() (domain.Content, error)
}

// MarkdownRenderer convierte Markdown en HTML y extrae sus encabezados.
type MarkdownRenderer interface {
	Render(src string) (template.HTML, []domain.Heading, error)
}

// PageRenderer ejecuta plantillas del tema.
type PageRenderer interface {
	Render(w io.Writer, name string, data any) error
}

// Output escribe artefactos en el directorio de salida.
type Output interface {
	Write(relPath string, data []byte) error
	Clean() error
}

// ImageProcessor prepara las imágenes (variantes WebP) antes de renderizar.
type ImageProcessor interface {
	Process() error
}

// OGGenerator genera las imágenes Open Graph.
type OGGenerator interface {
	Generate(site domain.SiteConfig, posts []domain.BlogPost) error
}

// FeedGenerator construye RSS, Atom, JSON Feed y sitemap.
type FeedGenerator interface {
	RSS(site domain.SiteConfig, posts []domain.BlogPost) ([]byte, error)
	Atom(site domain.SiteConfig, posts []domain.BlogPost) ([]byte, error)
	JSONFeed(site domain.SiteConfig, posts []domain.BlogPost) ([]byte, error)
	Sitemaps(site domain.SiteConfig, paths []string) (map[string][]byte, error)
}

// Options agrupa parámetros de presentación del build.
type Options struct {
	Site          domain.SiteConfig
	Taxonomies    []domain.TaxonomyConfig
	Collections   []domain.CollectionConfig
	Giscus        domain.GiscusConfig
	Nav           []domain.NavLink
	Social        []domain.SocialLink
	Support       []domain.SocialLink
	Analytics     domain.AnalyticsConfig
	Data          map[string]any
	Links         *LinkIndex
	I18n          map[string]string
	CSS           []string
	JS            []string
	ChunkDeps     map[string][]string
	AssetsFS      fs.FS
	Images        ImageProcessor
	OG            OGGenerator
	IncludeDrafts bool
	Minify        bool
	Fingerprint   bool
	Clean         bool

	// Fuentes autohospedadas (descargadas en el build): CSS de @font-face y
	// ficheros (ruta relativa al output → datos).
	FontsCSS  []byte
	FontFiles map[string][]byte

	// Admin estático (mode: remote): configuración y schema serializado.
	Admin       domain.AdminConfig
	AdminSchema []byte
}

// Build orquesta la construcción del sitio estático.
type Build struct {
	content   ContentLoader
	md        MarkdownRenderer
	render    PageRenderer
	output    Output
	feeds     FeedGenerator
	opts      Options
	nav       []Link
	css       []string
	js        []string
	chunkURLs map[string]string
	chunkDeps map[string][]string
	now       time.Time
}

// NewBuild construye el caso de uso con sus puertos.
func NewBuild(content ContentLoader, md MarkdownRenderer, render PageRenderer, out Output, feeds FeedGenerator, opts Options) *Build {
	domain.NormalizeSite(&opts.Site)
	if opts.Site.BasePath != "" {
		out = basePathOutput{out: out, base: opts.Site.BasePath}
	}
	nav := navFor(opts.I18n, opts.Site.Language)
	if len(opts.Nav) > 0 {
		nav = navFromLinks(opts.Nav)
	}
	// También el nav explícito: un enlace a una colección desactivada deja una
	// referencia rota y tumba el build.
	nav = withoutDisabledCollections(nav, opts.Collections)
	return &Build{content: content, md: md, render: render, output: out, feeds: feeds, opts: opts, nav: nav, css: opts.CSS, js: opts.JS, chunkDeps: opts.ChunkDeps}
}

// Run carga el contenido, renderiza todas las páginas y escribe la salida.
func (b *Build) Run() (Summary, error) {
	b.now = time.Now()

	c, err := b.content.Load()
	if err != nil {
		return Summary{}, err
	}
	if b.opts.Links != nil {
		b.opts.Links.Build(c.Posts, c.Docs)
	}

	// Limpia la salida para evitar artefactos obsoletos.
	if b.opts.Clean {
		if err := b.output.Clean(); err != nil {
			return Summary{}, err
		}
	}

	// Prepara imágenes (variantes WebP) antes de renderizar.
	if b.opts.Images != nil {
		if err := b.opts.Images.Process(); err != nil {
			return Summary{}, err
		}
	}

	// Prepara assets (fingerprint + minify) antes de renderizar.
	if b.opts.AssetsFS != nil {
		if err := b.prepareAssets(); err != nil {
			return Summary{}, err
		}
	}
	if err := b.writeAdmin(c); err != nil {
		return Summary{}, err
	}

	posts := b.published(c.Posts)

	var paths []string
	paths = append(paths, "/")

	// Páginas individuales de post.
	postPaths, err := b.renderPosts(posts, c.Series, c.Authors)
	if err != nil {
		return Summary{}, err
	}
	paths = append(paths, postPaths...)

	// Home (primeras 6 entradas, con fijados primero).
	home := b.newPage(b.opts.Site.Title, b.opts.Site.Description)
	home.Posts = firstN(cardsOf(sortPinned(posts)), pageSize)
	home.Featured = featuredPost(posts)
	home.HomeTags = b.homeTerms(posts, "tags")
	home.HomeCats = b.homeTerms(posts, "categories")
	home.Stats = &SiteStats{Posts: len(posts), Tags: len(home.HomeTags), Categories: len(home.HomeCats)}
	if err := b.writeTemplate("home", "index.html", home); err != nil {
		return Summary{}, err
	}

	// Página 404.
	notFound := b.newPage("404", "")
	if err := b.writeTemplate("404", "404.html", notFound); err != nil {
		return Summary{}, err
	}

	// Blog paginado.
	blogPaths, err := b.renderList("blog", "/blog/", "Blog", "Thoughts, notes, and everything in between.", sortPinned(posts), nil)
	if err != nil {
		return Summary{}, err
	}
	paths = append(paths, blogPaths...)

	// Taxonomías (tags, categorías, etc.) definidas en la config.
	taxPaths, warnings, err := b.renderTaxonomies(posts)
	if err != nil {
		return Summary{}, err
	}
	paths = append(paths, taxPaths...)

	// Búsqueda (índice + página).
	if err := b.renderSearch(posts, c.Docs); err != nil {
		return Summary{}, err
	}
	paths = append(paths, "/search/")

	// Índice de fechas de contenido (para la isla calendar con source="site").
	if err := b.writeContentDates(posts, c.Docs); err != nil {
		return Summary{}, err
	}

	// Autores.
	authorPaths, err := b.renderAuthors(c, posts)
	if err != nil {
		return Summary{}, err
	}
	paths = append(paths, authorPaths...)

	// Series.
	seriesPaths, err := b.renderSeries(c.Series, posts)
	if err != nil {
		return Summary{}, err
	}
	paths = append(paths, seriesPaths...)

	// Archivo.
	archivePaths, err := b.renderArchive(posts)
	if err != nil {
		return Summary{}, err
	}
	paths = append(paths, archivePaths...)

	// Documentación: solo si la colección sigue activa. Sin esto se generaban
	// /docs/ y /docs/tags/ aunque se hubiera declarado `enabled: false`.
	if b.collectionEnabled("docs") {
		docsPaths, err := b.renderDocs(c.Docs)
		if err != nil {
			return Summary{}, err
		}
		paths = append(paths, docsPaths...)
	}

	// Páginas sueltas (colección "pages", p. ej. "about").
	pagePaths, err := b.renderPages(c.Pages)
	if err != nil {
		return Summary{}, err
	}
	paths = append(paths, pagePaths...)

	// Imágenes Open Graph.
	if b.opts.OG != nil {
		if err := b.opts.OG.Generate(b.opts.Site, posts); err != nil {
			return Summary{}, err
		}
	}

	// favicon + manifest generados.
	if err := b.writeSiteMeta(); err != nil {
		return Summary{}, err
	}

	// Feeds.
	if err := b.writeFeeds(sortByDate(posts), paths); err != nil {
		return Summary{}, err
	}

	summary := NewSummary(c)
	summary.Published = len(posts)
	summary.Scheduled = b.scheduled(c.Posts)
	summary.Warnings = warnings
	return summary, nil
}

func (b *Build) renderPosts(posts []domain.BlogPost, series []domain.Series, authors []domain.Author) ([]string, error) {
	ordered := sortByDate(posts) // más recientes primero
	bySlug := make(map[string]domain.BlogPost, len(posts))
	for _, p := range posts {
		bySlug[p.Slug] = p
	}
	seriesBySlug := make(map[string]domain.Series, len(series))
	for _, s := range series {
		seriesBySlug[s.Slug] = s
	}

	var paths []string
	for i, p := range ordered {
		body, headings, err := b.md.Render(p.Body)
		if err != nil {
			return nil, err
		}
		data := b.newPage(p.Title, p.Description)
		data.Body = body
		data.Date = formatDate(p.Published)
		data.Updated = formatDatePtr(p.Updated)
		data.Tags = p.Tags
		data.Categories = p.Categories
		data.ReadingTime = readingTime(p.Body)
		data.Image = p.Image
		data.AuthorsRef = authorRefs(p.Authors, authors)
		data.Difficulty = string(p.Difficulty)
		data.Downloads = p.Downloads
		data.Links = p.Links
		data.Pinned = p.Pinned
		data.TOC = tocItems(headings)
		data.NeedsMath = needsMath(p.Body)
		data.NeedsCode = needsCode(p.Body)
		data.OGImage = b.ogImage(p.Slug)
		data.JSONLD = b.jsonLD(p)
		data.Related = relatedPosts(p, ordered, 3)

		// prev = más antiguo, next = más reciente.
		if i+1 < len(ordered) {
			data.Prev = postNav(ordered[i+1])
		}
		if i > 0 {
			data.Next = postNav(ordered[i-1])
		}
		data.SeriesNav = seriesNav(p, seriesBySlug, bySlug)
		if b.opts.Links != nil {
			data.Backlinks = b.opts.Links.Backlinks(p.Slug)
		}

		url := "/blog/" + p.Slug + "/"
		if err := b.writeTemplate("post", strings.TrimPrefix(url, "/")+"index.html", data); err != nil {
			return nil, err
		}
		for _, alias := range p.Aliases {
			if err := b.writeRedirect(alias, url); err != nil {
				return nil, err
			}
		}
		paths = append(paths, url)
	}
	return paths, nil
}

// featuredPost devuelve el primer post fijado, si existe.
func featuredPost(posts []domain.BlogPost) *PostCard {
	for _, p := range sortPinned(posts) {
		if p.Pinned {
			c := cardOf(p)
			return &c
		}
	}
	return nil
}

// homeTerms devuelve los términos con conteo de una taxonomía, ordenados por uso.
func (b *Build) homeTerms(posts []domain.BlogPost, field string) []Term {
	var tc *domain.TaxonomyConfig
	for i := range b.opts.Taxonomies {
		if b.opts.Taxonomies[i].Field == field {
			tc = &b.opts.Taxonomies[i]
			break
		}
	}
	if tc == nil {
		return nil
	}
	rt, _ := resolveTaxonomy(*tc, posts)
	base := strings.TrimSuffix(tc.URL, "/") + "/"
	var terms []Term
	for _, t := range rt.terms {
		count := countBy(posts, func(p domain.BlogPost) bool { return rt.postHas(p, t.Name) })
		if count == 0 {
			continue
		}
		terms = append(terms, Term{Name: t.Name, URL: base + t.Name + "/", Count: count})
	}
	sort.SliceStable(terms, func(i, j int) bool {
		if terms[i].Count != terms[j].Count {
			return terms[i].Count > terms[j].Count
		}
		return terms[i].Name < terms[j].Name
	})
	return terms
}

func postNav(p domain.BlogPost) *PostNav {
	return &PostNav{Title: p.Title, URL: "/blog/" + p.Slug + "/"}
}

// relatedPosts devuelve hasta n posts con más tags/categorías en común.
func relatedPosts(p domain.BlogPost, all []domain.BlogPost, n int) []PostCard {
	type scored struct {
		post  domain.BlogPost
		score int
	}
	var list []scored
	for _, o := range all {
		if o.Slug == p.Slug {
			continue
		}
		score := 0
		for _, t := range p.Tags {
			for _, ot := range o.Tags {
				if t == ot {
					score++
				}
			}
		}
		for _, c := range p.Categories {
			for _, oc := range o.Categories {
				if c == oc {
					score++
				}
			}
		}
		if score > 0 {
			list = append(list, scored{post: o, score: score})
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].score != list[j].score {
			return list[i].score > list[j].score
		}
		return list[i].post.Published.After(list[j].post.Published)
	})
	if len(list) > n {
		list = list[:n]
	}
	out := make([]PostCard, 0, len(list))
	for _, s := range list {
		out = append(out, cardOf(s.post))
	}
	return out
}

// seriesNav calcula la navegación de un post dentro de su serie.
func seriesNav(p domain.BlogPost, series map[string]domain.Series, bySlug map[string]domain.BlogPost) *SeriesNav {
	if p.Series == "" {
		return nil
	}
	s, ok := series[p.Series]
	if !ok {
		return nil
	}
	idx := -1
	for i, slug := range s.Chapters {
		if slug == p.Slug {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil
	}
	sn := &SeriesNav{Title: s.Title, URL: "/series/" + s.Slug + "/", Index: idx + 1, Total: len(s.Chapters)}
	if idx > 0 {
		if q, ok := bySlug[s.Chapters[idx-1]]; ok {
			sn.Prev = postNav(q)
		}
	}
	if idx < len(s.Chapters)-1 {
		if q, ok := bySlug[s.Chapters[idx+1]]; ok {
			sn.Next = postNav(q)
		}
	}
	return sn
}

// renderList genera un listado paginado con la plantilla indicada.
func (b *Build) renderList(tmpl, base, title, desc string, posts []domain.BlogPost, decorate func(*PageData, string)) ([]string, error) {
	pages := paginate(posts, pageSize)
	var paths []string
	for i, chunk := range pages {
		page := i + 1
		data := b.newPage(title, desc)
		data.Posts = cardsOf(chunk)
		data.Page = newPagination(base, page, len(pages))
		data.Total = len(posts)
		url := pageURL(base, page)
		if decorate != nil {
			decorate(&data, url)
		}
		rel := strings.TrimPrefix(url, "/") + "index.html"
		if err := b.writeTemplate(tmpl, rel, data); err != nil {
			return nil, err
		}
		paths = append(paths, url)
	}
	return paths, nil
}

// renderTaxonomies genera los índices y las páginas de cada termino para todas
// las taxonomías declaradas en la config.
func (b *Build) renderTaxonomies(posts []domain.BlogPost) ([]string, []string, error) {
	var paths, warnings []string
	for _, tc := range b.opts.Taxonomies {
		rt, w := resolveTaxonomy(tc, posts)
		warnings = append(warnings, w...)

		base := strings.TrimSuffix(tc.URL, "/") + "/"

		label := tc.Label
		if v := b.opts.I18n["taxonomy."+tc.Name]; v != "" {
			label = v
		}

		index := b.newPage(label, "")
		for _, t := range rt.terms {
			count := countBy(posts, func(p domain.BlogPost) bool { return rt.postHas(p, t.Name) })
			// Solo se lista si su página se va a generar (evita enlaces rotos).
			if count == 0 && !tc.RenderEmpty {
				continue
			}
			index.Terms = append(index.Terms, Term{
				Name:  t.Name,
				URL:   base + t.Name + "/",
				Count: count,
			})
		}
		if err := b.writeTemplate("terms", strings.TrimPrefix(base, "/")+"index.html", index); err != nil {
			return nil, nil, err
		}
		paths = append(paths, base)

		for _, t := range rt.terms {
			count := countBy(posts, func(p domain.BlogPost) bool { return rt.postHas(p, t.Name) })
			if count == 0 && !tc.RenderEmpty {
				continue
			}
			filtered := filterPosts(posts, func(p domain.BlogPost) bool { return rt.postHas(p, t.Name) })
			title := tc.Prefix + t.Name
			desc := t.Description
			if desc == "" {
				desc = "Posts in " + tc.Name + ": " + t.Name
			}
			termBase := base + t.Name + "/"
			termPaths, err := b.renderList("taxonomy", termBase, title, desc, filtered, func(d *PageData, u string) {
				d.JSONLD = b.collectionPageJSONLD(title, u)
				d.FeedURL = termBase + "rss.xml"
			})
			if err != nil {
				return nil, nil, err
			}
			paths = append(paths, termPaths...)

			// Feed por término.
			feedSite := b.opts.Site
			feedSite.Title = b.opts.Site.Title + " · " + title
			rss, err := b.feeds.RSS(feedSite, filtered)
			if err != nil {
				return nil, nil, err
			}
			if err := b.output.Write(strings.TrimPrefix(termBase, "/")+"rss.xml", rss); err != nil {
				return nil, nil, err
			}
		}
	}
	return paths, warnings, nil
}

// SearchDoc es un documento del índice de búsqueda.
type SearchDoc struct {
	Title       string   `json:"title"`
	URL         string   `json:"url"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	Text        string   `json:"text"`
	Type        string   `json:"type"` // post | doc
}

func (b *Build) renderSearch(posts []domain.BlogPost, docs []domain.Doc) error {
	lang := b.opts.Site.Language
	if lang == "" {
		lang = "en"
	}
	data := b.newPage(i18n.T(lang, "ui.search"), "Search.")
	if err := b.writeTemplate("search", "search/index.html", data); err != nil {
		return err
	}

	items := make([]SearchDoc, 0, len(posts)+len(docs))
	for _, p := range posts {
		items = append(items, SearchDoc{
			Title:       p.Title,
			URL:         b.withBase("/blog/" + p.Slug + "/"),
			Description: p.Description,
			Tags:        p.Tags,
			Text:        plainText(p.Body),
			Type:        "post",
		})
	}
	for _, d := range docs {
		items = append(items, SearchDoc{
			Title:       d.Title,
			URL:         b.withBase("/docs/" + d.Slug + "/"),
			Description: d.Description,
			Tags:        d.Tags,
			Text:        plainText(d.Body),
			Type:        "doc",
		})
	}
	encoded, err := json.Marshal(items)
	if err != nil {
		return err
	}
	return b.output.Write("search-index.json", encoded)
}

// ContentDate es una entrada del índice de fechas (para la isla calendar).
type ContentDate struct {
	Date  string `json:"date"` // YYYY-MM-DD
	Title string `json:"title"`
	URL   string `json:"url"`
	Type  string `json:"type"` // post | doc
}

// writeContentDates genera content-dates.json con las fechas de posts y docs.
func (b *Build) writeContentDates(posts []domain.BlogPost, docs []domain.Doc) error {
	dates := make([]ContentDate, 0, len(posts)+len(docs))
	for _, p := range posts {
		dates = append(dates, ContentDate{
			Date:  p.Published.Format("2006-01-02"),
			Title: p.Title,
			URL:   b.withBase("/blog/" + p.Slug + "/"),
			Type:  "post",
		})
	}
	for _, d := range docs {
		if d.PubDate == nil {
			continue
		}
		dates = append(dates, ContentDate{
			Date:  d.PubDate.Format("2006-01-02"),
			Title: d.Title,
			URL:   b.withBase("/docs/" + d.Slug + "/"),
			Type:  "doc",
		})
	}
	encoded, err := json.Marshal(dates)
	if err != nil {
		return err
	}
	return b.output.Write("content-dates.json", encoded)
}

func (b *Build) renderAuthors(c domain.Content, posts []domain.BlogPost) ([]string, error) {
	info := map[string]domain.Author{}
	for _, a := range c.Authors {
		info[a.Slug] = a
	}

	set := map[string]struct{}{}
	var slugs []string
	for _, p := range posts {
		for _, slug := range p.Authors {
			if _, ok := set[slug]; !ok {
				set[slug] = struct{}{}
				slugs = append(slugs, slug)
			}
		}
	}
	sortStrings(slugs)

	index := b.newPage("Authors", "Browse posts by author.")
	for _, slug := range slugs {
		count := countBy(posts, func(p domain.BlogPost) bool { return hasAuthor(p, slug) })
		card := AuthorCard{Name: slug, Slug: slug, URL: "/authors/" + slug + "/", Count: count}
		if a, ok := info[slug]; ok {
			card.Name = a.Name
			card.Avatar = a.Avatar
			card.Bio = a.Bio
		}
		index.Authors = append(index.Authors, card)
	}
	if err := b.writeTemplate("authors", "authors/index.html", index); err != nil {
		return nil, err
	}
	paths := []string{"/authors/"}

	for _, slug := range slugs {
		filtered := filterPosts(posts, func(p domain.BlogPost) bool { return hasAuthor(p, slug) })
		base := "/authors/" + slug + "/"
		a := info[slug]
		name := slug
		if a.Name != "" {
			name = a.Name
		}
		profile := &AuthorProfile{Name: name, Slug: slug, Avatar: a.Avatar, Bio: a.Bio, Website: a.Website, Github: a.Github, Twitter: a.Twitter, Count: len(filtered)}

		pages := paginate(filtered, pageSize)
		for i, chunk := range pages {
			page := i + 1
			data := b.newPage(name, "Posts by "+name)
			data.Author = profile
			data.Posts = cardsOf(chunk)
			data.Page = newPagination(base, page, len(pages))
			data.Total = len(filtered)
			url := pageURL(base, page)
			data.JSONLD = b.personJSONLD(a, url)
			rel := strings.TrimPrefix(url, "/") + "index.html"
			if err := b.writeTemplate("author", rel, data); err != nil {
				return nil, err
			}
			paths = append(paths, url)
		}
	}
	return paths, nil
}

func (b *Build) renderSeries(series []domain.Series, posts []domain.BlogPost) ([]string, error) {
	bySlug := map[string]domain.BlogPost{}
	for _, p := range posts {
		bySlug[p.Slug] = p
	}

	index := b.newPage("Series", "Browse posts organized as book-like chapters.")
	var details []SeriesDetail
	for _, s := range series {
		var chapters []ChapterCard
		for i, slug := range s.Chapters {
			p, ok := bySlug[slug]
			if !ok {
				continue
			}
			chapters = append(chapters, ChapterCard{
				Number: i + 1, Title: p.Title, URL: "/blog/" + p.Slug + "/",
				Description: p.Description, Date: formatDate(p.Published),
				ReadingTime: readingTime(p.Body), Minutes: readingMinutes(p.Body),
			})
		}
		minutes := totalMinutes(chapters)
		index.SeriesList = append(index.SeriesList, SeriesCard{
			Title: s.Title, Slug: s.Slug, URL: "/series/" + s.Slug + "/",
			Cover: s.Cover, Description: s.Description, Chapters: len(chapters), Minutes: minutes,
		})
		details = append(details, SeriesDetail{
			Title: s.Title, Slug: s.Slug, Cover: s.Cover, Description: s.Description,
			Authors: s.Authors, Chapters: chapters, Minutes: minutes,
		})
	}
	if err := b.writeTemplate("series", "series/index.html", index); err != nil {
		return nil, err
	}
	paths := []string{"/series/"}

	for _, d := range details {
		data := b.newPage(d.Title+" — Series", d.Description)
		detail := d
		data.Series = &detail
		if err := b.writeTemplate("series-detail", "series/"+d.Slug+"/index.html", data); err != nil {
			return nil, err
		}
		paths = append(paths, "/series/"+d.Slug+"/")
	}
	return paths, nil
}

// renderDocs genera el índice de docs y cada página con su navegación lateral.
func (b *Build) renderDocs(docs []domain.Doc) ([]string, error) {
	sections := map[string][]domain.Doc{}
	var order []string
	for _, d := range docs {
		sec := d.Section
		if sec == "" {
			sec = "general"
		}
		if _, ok := sections[sec]; !ok {
			order = append(order, sec)
		}
		sections[sec] = append(sections[sec], d)
	}
	sort.Strings(order)
	for _, sec := range order {
		list := sections[sec]
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].Order != list[j].Order {
				return list[i].Order < list[j].Order
			}
			return list[i].Title < list[j].Title
		})
		sections[sec] = list
	}

	buildNav := func(activeSlug string) []DocSection {
		nav := make([]DocSection, 0, len(order))
		for _, sec := range order {
			ds := DocSection{Section: sec}
			for _, d := range sections[sec] {
				ds.Docs = append(ds.Docs, DocLink{
					Title:  d.Title,
					URL:    "/docs/" + d.Slug + "/",
					Active: d.Slug == activeSlug,
				})
			}
			nav = append(nav, ds)
		}
		return nav
	}

	// Índice.
	index := b.newPage(i18n.T(langOf(b.opts.Site), "nav.docs"), "Documentation.")
	index.DocsNav = buildNav("")
	index.DocTags = docTagTerms(docs)
	index.Breadcrumb = []Link{{Label: i18n.T(langOf(b.opts.Site), "nav.home"), URL: "/"}}
	if err := b.writeTemplate("docs-index", "docs/index.html", index); err != nil {
		return nil, err
	}
	paths := []string{"/docs/"}

	tagPaths, err := b.renderDocTags(docs, buildNav(""))
	if err != nil {
		return nil, err
	}
	paths = append(paths, tagPaths...)

	// Páginas.
	for _, sec := range order {
		for _, d := range sections[sec] {
			body, headings, err := b.md.Render(d.Body)
			if err != nil {
				return nil, err
			}
			data := b.newPage(d.Title, d.Description)
			data.Body = body
			data.NeedsCode = needsCode(d.Body)
			data.TOC = tocItems(headings)
			data.HeroImage = d.HeroImage
			data.PubDate = formatDatePtr(d.PubDate)
			data.UpdatedDate = formatDatePtr(d.UpdatedDate)
			data.DocTags = docTagsOf(d)
			data.DocsNav = buildNav(d.Slug)
			if b.opts.Links != nil {
				data.Backlinks = b.opts.Links.Backlinks(d.Slug)
			}
			data.Breadcrumb = []Link{
				{Label: i18n.T(langOf(b.opts.Site), "nav.home"), URL: "/"},
				{Label: i18n.T(langOf(b.opts.Site), "nav.docs"), URL: "/docs/"},
				{Label: d.Title, URL: "/docs/" + d.Slug + "/"},
			}
			url := "/docs/" + d.Slug + "/"
			if err := b.writeTemplate("docs", strings.TrimPrefix(url, "/")+"index.html", data); err != nil {
				return nil, err
			}
			for _, alias := range d.Aliases {
				if err := b.writeRedirect(alias, url); err != nil {
					return nil, err
				}
			}
			paths = append(paths, url)
		}
	}
	return paths, nil
}

// authorRefs resuelve los datos visibles de los autores de un post.
func authorRefs(slugs []string, authors []domain.Author) []AuthorRef {
	if len(slugs) == 0 {
		return nil
	}
	bySlug := make(map[string]domain.Author, len(authors))
	for _, a := range authors {
		bySlug[a.Slug] = a
	}
	out := make([]AuthorRef, 0, len(slugs))
	for _, slug := range slugs {
		ref := AuthorRef{Name: slug, Slug: slug, URL: "/authors/" + slug + "/"}
		if a, ok := bySlug[slug]; ok {
			if a.Name != "" {
				ref.Name = a.Name
			}
			ref.Avatar = a.Avatar
		}
		out = append(out, ref)
	}
	return out
}

// docTagTerms devuelve los tags de documentación con su conteo.
func docTagTerms(docs []domain.Doc) []Term {
	counts := map[string]int{}
	for _, d := range docs {
		for _, t := range d.Tags {
			counts[t]++
		}
	}
	terms := make([]Term, 0, len(counts))
	for name, count := range counts {
		terms = append(terms, Term{Name: name, URL: "/docs/tags/" + name + "/", Count: count})
	}
	sort.Slice(terms, func(i, j int) bool { return terms[i].Name < terms[j].Name })
	return terms
}

// docTagsOf devuelve los tags de un doc como términos enlazables.
func docTagsOf(d domain.Doc) []Term {
	terms := make([]Term, 0, len(d.Tags))
	for _, t := range d.Tags {
		terms = append(terms, Term{Name: t, URL: "/docs/tags/" + t + "/"})
	}
	sort.Slice(terms, func(i, j int) bool { return terms[i].Name < terms[j].Name })
	return terms
}

// sortedDocs ordena docs por orden y título.
func sortedDocs(docs []domain.Doc) []domain.Doc {
	out := make([]domain.Doc, len(docs))
	copy(out, docs)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Order != out[j].Order {
			return out[i].Order < out[j].Order
		}
		return out[i].Title < out[j].Title
	})
	return out
}

// docCardsOf convierte docs en tarjetas de vista.
func docCardsOf(docs []domain.Doc) []DocCard {
	out := make([]DocCard, 0, len(docs))
	for _, d := range docs {
		out = append(out, DocCard{
			Title:       d.Title,
			URL:         "/docs/" + d.Slug + "/",
			Description: d.Description,
			Date:        formatDatePtr(d.PubDate),
			HeroImage:   d.HeroImage,
			Tags:        d.Tags,
		})
	}
	return out
}

// renderDocTags genera el índice y las páginas de tags de documentación.
// El índice se genera siempre: la navegación lateral enlaza /docs/tags/ en
// todas las páginas de docs y, sin él, la verificación reporta una referencia
// rota cuando no hay docs o ninguno declara tags.
func (b *Build) renderDocTags(docs []domain.Doc, nav []DocSection) ([]string, error) {
	terms := docTagTerms(docs)

	label := i18n.T(langOf(b.opts.Site), "ui.docs_tags")
	index := b.newPage(label, "Documentation tags.")
	index.Terms = terms
	index.DocsNav = nav
	index.Breadcrumb = []Link{
		{Label: i18n.T(langOf(b.opts.Site), "nav.home"), URL: "/"},
		{Label: i18n.T(langOf(b.opts.Site), "nav.docs"), URL: "/docs/"},
		{Label: label, URL: "/docs/tags/"},
	}
	if err := b.writeTemplate("docs-tags", "docs/tags/index.html", index); err != nil {
		return nil, err
	}
	paths := []string{"/docs/tags/"}

	for _, term := range terms {
		var list []domain.Doc
		for _, d := range docs {
			for _, t := range d.Tags {
				if t == term.Name {
					list = append(list, d)
					break
				}
			}
		}
		data := b.newPage("#"+term.Name, "Documentation tagged with "+term.Name+".")
		data.Docs = docCardsOf(sortedDocs(list))
		data.Total = len(list)
		data.DocsNav = nav
		data.Breadcrumb = []Link{
			{Label: i18n.T(langOf(b.opts.Site), "nav.home"), URL: "/"},
			{Label: i18n.T(langOf(b.opts.Site), "nav.docs"), URL: "/docs/"},
			{Label: label, URL: "/docs/tags/"},
			{Label: term.Name, URL: term.URL},
		}
		rel := strings.TrimPrefix(term.URL, "/") + "index.html"
		if err := b.writeTemplate("docs-tag", rel, data); err != nil {
			return nil, err
		}
		paths = append(paths, term.URL)
	}
	return paths, nil
}

// renderPages renderiza la colección "pages" (páginas sueltas) en /<slug>/.
func (b *Build) renderPages(pages []domain.Page) ([]string, error) {
	var paths []string
	for _, p := range pages {
		body, headings, err := b.md.Render(p.Body)
		if err != nil {
			return nil, err
		}
		data := b.newPage(p.Title, p.Description)
		data.Body = body
		data.NeedsCode = needsCode(p.Body)
		data.Stack = p.Stack
		data.TOC = tocItems(headings)
		data.Breadcrumb = []Link{
			{Label: i18n.T(langOf(b.opts.Site), "nav.home"), URL: "/"},
			{Label: p.Title, URL: "/" + p.Slug + "/"},
		}
		if b.opts.Links != nil {
			data.Backlinks = b.opts.Links.Backlinks(p.Slug)
		}
		url := "/" + p.Slug + "/"
		if err := b.writeTemplate("page", strings.TrimPrefix(url, "/")+"index.html", data); err != nil {
			return nil, err
		}
		paths = append(paths, url)
	}
	return paths, nil
}

func langOf(site domain.SiteConfig) string {
	if site.Language == "" {
		return "en"
	}
	return site.Language
}

func (b *Build) renderArchive(posts []domain.BlogPost) ([]string, error) {
	sorted := sortByDate(posts)
	data := b.newPage("Archive", "All posts by year.")
	var years []ArchiveYear
	var current *ArchiveYear
	for _, p := range sorted {
		y := p.Published.Year()
		if current == nil || current.Year != y {
			years = append(years, ArchiveYear{Year: y})
			current = &years[len(years)-1]
		}
		cat := ""
		if len(p.Categories) > 0 {
			cat = p.Categories[0]
		}
		current.Posts = append(current.Posts, ArchivePost{
			Title: p.Title, URL: "/blog/" + p.Slug + "/", Date: p.Published.Format("01-02"), Category: cat,
		})
	}
	data.Years = years
	if err := b.writeTemplate("archive", "archive/index.html", data); err != nil {
		return nil, err
	}
	return []string{"/archive/"}, nil
}

var hexColorRe = regexp.MustCompile(`^#[0-9a-fA-F]{3,8}$`)

// writeSiteMeta genera favicon.svg y site.webmanifest a partir de la config.
func (b *Build) writeSiteMeta() error {
	title := b.opts.Site.Title
	if title == "" {
		title = "godian"
	}
	accent := b.opts.Site.Color
	if !hexColorRe.MatchString(accent) {
		accent = "#2563eb"
	}

	initial := "G"
	for _, r := range title {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			initial = strings.ToUpper(string(r))
			break
		}
	}

	favicon := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64">` +
		`<rect width="64" height="64" rx="14" fill="` + accent + `"/>` +
		`<text x="32" y="43" font-family="system-ui,-apple-system,Segoe UI,Roboto,sans-serif" ` +
		`font-size="36" font-weight="700" fill="#ffffff" text-anchor="middle">` + initial + `</text></svg>`
	if err := b.output.Write("favicon.svg", []byte(favicon)); err != nil {
		return err
	}

	manifest, err := json.Marshal(map[string]any{
		"name":             title,
		"short_name":       title,
		"start_url":        b.withBase("/"),
		"display":          "standalone",
		"background_color": "#ffffff",
		"theme_color":      accent,
		"icons": []map[string]any{
			{"src": b.withBase("/favicon.svg"), "sizes": "any", "type": "image/svg+xml"},
		},
	})
	if err != nil {
		return err
	}
	return b.output.Write("site.webmanifest", manifest)
}

// collectionPageJSONLD describe una página de listado (tag/categoría).
func (b *Build) collectionPageJSONLD(name, pageURL string) template.JS {
	base := strings.TrimRight(b.opts.Site.URL, "/")
	doc := map[string]any{
		"@context": "https://schema.org",
		"@type":    "CollectionPage",
		"name":     name,
		"url":      base + pageURL,
		"isPartOf": map[string]any{"@type": "WebSite", "url": base + "/"},
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return ""
	}
	return template.JS(data)
}

// personJSONLD describe el perfil de un autor.
func (b *Build) personJSONLD(a domain.Author, pageURL string) template.JS {
	base := strings.TrimRight(b.opts.Site.URL, "/")
	doc := map[string]any{
		"@context": "https://schema.org",
		"@type":    "Person",
		"name":     a.Name,
		"url":      base + pageURL,
	}
	if a.Avatar != "" {
		doc["image"] = a.Avatar
	}
	var same []string
	for _, u := range []string{a.Github, a.Twitter, a.Website} {
		if u != "" {
			same = append(same, u)
		}
	}
	if len(same) > 0 {
		doc["sameAs"] = same
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return ""
	}
	return template.JS(data)
}

func (b *Build) ogImage(slug string) string {
	base := strings.TrimRight(b.opts.Site.URL, "/")
	return base + "/og/" + slug + ".png"
}

func (b *Build) jsonLD(p domain.BlogPost) template.JS {
	doc := map[string]any{
		"@context":      "https://schema.org",
		"@type":         "BlogPosting",
		"headline":      p.Title,
		"description":   p.Description,
		"datePublished": p.Published.Format(time.RFC3339),
		"keywords":      strings.Join(p.Tags, ", "),
		"url":           strings.TrimRight(b.opts.Site.URL, "/") + "/blog/" + p.Slug + "/",
	}
	if len(p.Authors) > 0 {
		people := make([]map[string]any, 0, len(p.Authors))
		for _, a := range p.Authors {
			people = append(people, map[string]any{"@type": "Person", "name": a})
		}
		if len(people) == 1 {
			doc["author"] = people[0]
		} else {
			doc["author"] = people
		}
	}
	if p.Updated != nil {
		doc["dateModified"] = p.Updated.Format(time.RFC3339)
	}
	if b.opts.Site.URL != "" {
		doc["image"] = b.ogImage(p.Slug)
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return ""
	}
	return template.JS(data)
}

func (b *Build) writeTemplate(name, relPath string, data PageData) error {
	data.PageURL = urlFromRel(relPath)
	data.NavActive = b.navActive(data.PageURL)
	if b.opts.Site.URL != "" {
		data.Canonical = strings.TrimRight(b.opts.Site.URL, "/") + data.PageURL
	}
	// Chroma (resaltado de código) solo se carga en páginas con bloques de código.
	if !data.NeedsCode {
		data.CSS = withoutChroma(data.CSS)
	}
	var buf bytes.Buffer
	if err := b.render.Render(&buf, name, data); err != nil {
		return err
	}
	out := buf.Bytes()
	if len(b.chunkURLs) > 0 {
		out = injectChunks(out, b.chunkURLs, b.chunkDeps)
	}
	if b.opts.Minify {
		out = minify.HTML(out)
	}
	return b.output.Write(relPath, out)
}

var reDataCSS = regexp.MustCompile(`data-css="([^"]+)"`)

// injectChunks añade al <head> un <link> por cada bloque referenciado con
// data-css="<name> [<name>…]" en la página (sincrónico, sin FOUC). Las
// dependencias declaradas en theme.yaml se resuelven de forma recursiva.
func injectChunks(html []byte, chunks map[string]string, deps map[string][]string) []byte {
	seen := map[string]bool{}
	var links []string

	var add func(string)
	add = func(name string) {
		url, ok := chunks[name]
		if !ok || seen[url] {
			return
		}
		seen[url] = true
		links = append(links, `<link rel="stylesheet" href="`+url+`">`)
		for _, dep := range deps[name] {
			add(dep)
		}
	}

	for _, m := range reDataCSS.FindAllSubmatch(html, -1) {
		for _, name := range strings.Fields(string(m[1])) {
			add(name)
		}
	}
	if len(links) == 0 {
		return html
	}
	idx := bytes.LastIndex(html, []byte("</head>"))
	if idx < 0 {
		return html
	}
	out := make([]byte, 0, len(html)+len(links)*40)
	out = append(out, html[:idx]...)
	out = append(out, []byte(strings.Join(links, ""))...)
	out = append(out, html[idx:]...)
	return out
}

// withoutChroma quita el CSS de Chroma de la lista (páginas sin bloques de código).
func withoutChroma(css []string) []string {
	if len(css) == 0 {
		return css
	}
	out := make([]string, 0, len(css))
	for _, u := range css {
		if strings.Contains(u, "/chroma.") {
			continue
		}
		out = append(out, u)
	}
	return out
}

func (b *Build) writeFeeds(posts []domain.BlogPost, paths []string) error {
	rss, err := b.feeds.RSS(b.opts.Site, posts)
	if err != nil {
		return err
	}
	if err := b.output.Write("rss.xml", rss); err != nil {
		return err
	}

	atom, err := b.feeds.Atom(b.opts.Site, posts)
	if err != nil {
		return err
	}
	if err := b.output.Write("atom.xml", atom); err != nil {
		return err
	}

	jsonFeed, err := b.feeds.JSONFeed(b.opts.Site, posts)
	if err != nil {
		return err
	}
	if err := b.output.Write("feed.json", jsonFeed); err != nil {
		return err
	}

	sitemaps, err := b.feeds.Sitemaps(b.opts.Site, paths)
	if err != nil {
		return err
	}
	for name, data := range sitemaps {
		if err := b.output.Write(name, data); err != nil {
			return err
		}
	}

	return b.writeRobots()
}

// writeRedirect genera una página de redirección (meta refresh) para una URL antigua.
func (b *Build) writeRedirect(alias, target string) error {
	alias = strings.Trim(strings.TrimSpace(alias), "/")
	if alias == "" {
		return nil
	}
	canonical := ""
	if b.opts.Site.URL != "" {
		canonical = strings.TrimRight(b.opts.Site.URL, "/") + target
	}
	html := `<!doctype html><html><head><meta charset="utf-8">` +
		`<meta name="robots" content="noindex">` +
		`<title>Redirecting…</title>` +
		`<link rel="canonical" href="` + canonical + `">` +
		`<meta http-equiv="refresh" content="0; url=` + target + `">` +
		`</head><body><p>Redirecting to <a href="` + target + `">` + target + `</a>…</p></body></html>`
	return b.output.Write(alias+"/index.html", []byte(html))
}

// writeRobots genera robots.txt (permite todo y apunta al sitemap).
func (b *Build) writeRobots() error {
	var sb strings.Builder
	sb.WriteString("User-agent: *\nAllow: /\n")
	if b.opts.Admin.Mode == "remote" {
		sb.WriteString("Disallow: " + b.withBase("/admin/") + "\n")
	}
	if base := strings.TrimRight(b.opts.Site.URL, "/"); base != "" {
		sb.WriteString("\nSitemap: " + base + "/sitemap.xml\n")
	}
	return b.output.Write("robots.txt", []byte(sb.String()))
}

type adminConfigFile struct {
	Provider   string `json:"provider"`
	APIMode    string `json:"api_mode"`
	APIBase    string `json:"api_base"`
	Owner      string `json:"owner"`
	Repo       string `json:"repo"`
	Branch     string `json:"branch"`
	UploadsURL string `json:"uploads_url"`
	VendorBase string `json:"vendor_base"`
	SchemaURL  string `json:"schema_url"`
	OptionsURL string `json:"options_url"`
	SiteTitle  string `json:"site_title"`
	SiteURL    string `json:"site_url"`
	BasePath   string `json:"base_path"`
	MaxUpload  int64  `json:"max_upload"`
}

type adminOptionsFile struct {
	Taxonomies map[string][]string `json:"taxonomies"`
	Authors    []string            `json:"authors"`
	Series     []string            `json:"series"`
	// Collections son las colecciones activas y su carpeta real, para que un
	// cliente externo (p. ej. el plugin de Obsidian) sepa dónde escribir.
	Collections []AdminCollection `json:"collections,omitempty"`
}

// AdminCollection describe una colección activa para clientes externos.
type AdminCollection struct {
	Name   string `json:"name"`
	Folder string `json:"folder"`
}

// writeAdmin genera el admin estático cuando admin.mode = remote.
func (b *Build) writeAdmin(c domain.Content) error {
	a := b.opts.Admin
	if err := domain.NormalizeAdmin(&a); err != nil {
		return err
	}
	if a.Mode != "remote" {
		return nil
	}
	if len(b.opts.AdminSchema) == 0 {
		return fmt.Errorf("admin remoto: falta el schema de contenido")
	}

	css := make([]string, 0, len(b.css)+len(b.chunkURLs))
	for _, u := range b.css {
		css = append(css, b.withBase(u))
	}
	chunkNames := make([]string, 0, len(b.chunkURLs))
	for name := range b.chunkURLs {
		chunkNames = append(chunkNames, name)
	}
	sort.Strings(chunkNames)
	for _, name := range chunkNames {
		css = append(css, b.withBase(b.chunkURLs[name]))
	}
	adminCSS := ""
	if b.opts.AssetsFS != nil {
		if _, err := fs.Stat(b.opts.AssetsFS, "css/admin.css"); err == nil {
			adminCSS = b.withBase("/assets/css/admin.css")
		}
	}

	connect := "'self'"
	if a.APIMode == "direct" {
		if origin := adminConnectSource(a); origin != "" {
			connect = "'self' " + origin
		}
	}

	index, err := adminui.RenderIndex(adminui.IndexData{
		Lang:       b.opts.Site.Language,
		SiteTitle:  b.opts.Site.Title,
		AdminBase:  b.withBase("/admin/"),
		Favicon:    b.withBase("/favicon.svg"),
		CSS:        css,
		AdminCSS:   adminCSS,
		ConnectSrc: connect,
	})
	if err != nil {
		return err
	}
	if err := b.output.Write("admin/index.html", index); err != nil {
		return err
	}

	ui := adminui.FS()
	if err := fs.WalkDir(ui, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || p == "index.html" {
			return nil
		}
		data, err := fs.ReadFile(ui, p)
		if err != nil {
			return err
		}
		return b.output.Write("admin/"+p, data)
	}); err != nil {
		return err
	}

	apiBase := a.APIBase
	if a.APIMode == "proxy" {
		// El proxy vive en la raíz del dominio (Go local o Pages Function),
		// independientemente de site.base_path.
		apiBase = "/admin/api"
	}
	cfg := adminConfigFile{
		Provider:   a.Provider,
		APIMode:    a.APIMode,
		APIBase:    apiBase,
		Owner:      a.Owner,
		Repo:       a.Repo,
		Branch:     a.Branch,
		UploadsURL: b.withBase("/uploads"),
		VendorBase: b.withBase("/assets/vendor/"),
		SchemaURL:  "schema.json",
		OptionsURL: "options.json",
		SiteTitle:  b.opts.Site.Title,
		SiteURL:    b.opts.Site.URL,
		BasePath:   b.opts.Site.BasePath,
		MaxUpload:  10 << 20,
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := b.output.Write("admin/config.json", append(data, '\n')); err != nil {
		return err
	}
	if err := b.output.Write("admin/schema.json", b.opts.AdminSchema); err != nil {
		return err
	}
	// Cloudflare Pages y Netlify leen este archivo; GitHub Pages lo ignora.
	headers := "/admin/*\n" +
		"  X-Frame-Options: DENY\n" +
		"  X-Content-Type-Options: nosniff\n" +
		"  Referrer-Policy: no-referrer\n"
	if err := b.output.Write("_headers", []byte(headers)); err != nil {
		return err
	}

	options := adminOptionsFile{Taxonomies: map[string][]string{}}
	for _, col := range b.opts.Collections {
		if !col.IsEnabled() {
			continue
		}
		folder := col.Folder
		if folder == "" {
			folder = col.Name
		}
		// Ruta real dentro del repo, tal como la usa el loader. Se publica
		// para que un cliente externo escriba en la colección correcta.
		options.Collections = append(options.Collections, AdminCollection{
			Name:   col.Name,
			Folder: path.Join(col.ContentDir, folder),
		})
	}
	for _, tax := range b.opts.Taxonomies {
		terms := make([]string, 0, len(tax.Terms))
		for _, term := range tax.Terms {
			if term.Name != "" {
				terms = append(terms, term.Name)
			}
		}
		options.Taxonomies[tax.Name] = terms
	}
	for _, author := range c.Authors {
		if author.Name != "" {
			options.Authors = append(options.Authors, author.Name)
		}
	}
	for _, series := range c.Series {
		if series.Title != "" {
			options.Series = append(options.Series, series.Title)
		}
	}
	options.Authors = uniqueSorted(options.Authors)
	options.Series = uniqueSorted(options.Series)
	data, err = json.MarshalIndent(options, "", "  ")
	if err != nil {
		return err
	}
	return b.output.Write("admin/options.json", append(data, '\n'))
}

func adminConnectSource(a domain.AdminConfig) string {
	raw := a.APIBase
	if raw == "" {
		raw = a.BaseURL
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func uniqueSorted(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

// withBase prefija una ruta root-absolute con el base path del sitio.
func (b *Build) withBase(p string) string {
	base := b.opts.Site.BasePath
	if base == "" {
		return p
	}
	if p == "" || p == "/" {
		return base + "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return base + p
}

func (b *Build) newPage(title, desc string) PageData {
	og := ""
	if b.opts.Site.URL != "" {
		og = strings.TrimRight(b.opts.Site.URL, "/") + "/og/default.png"
	}
	return PageData{
		Site:        b.opts.Site,
		Title:       title,
		Description: desc,
		Nav:         b.nav,
		CSS:         b.css,
		JS:          b.js,
		Giscus:      b.opts.Giscus,
		Social:      b.opts.Social,
		Support:     b.opts.Support,
		Analytics:   b.opts.Analytics,
		Data:        b.opts.Data,
		OGImage:     og,
		SiteJSONLD:  b.siteJSONLD(),
		Year:        time.Now().Year(),
	}
}

// siteJSONLD construye el JSON-LD WebSite (con SearchAction) para todas las páginas.
func (b *Build) siteJSONLD() template.JS {
	if b.opts.Site.URL == "" {
		return ""
	}
	base := strings.TrimRight(b.opts.Site.URL, "/")
	doc := map[string]any{
		"@context": "https://schema.org",
		"@type":    "WebSite",
		"name":     b.opts.Site.Title,
		"url":      base,
		"potentialAction": map[string]any{
			"@type":       "SearchAction",
			"target":      base + "/search/?q={search_term_string}",
			"query-input": "required name=search_term_string",
		},
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return ""
	}
	return template.JS(data)
}

// urlFromRel deriva la URL pública de un archivo de salida.
func urlFromRel(relPath string) string {
	rel := strings.TrimPrefix(filepath.ToSlash(relPath), "./")
	if rel == "index.html" {
		return "/"
	}
	if strings.HasSuffix(rel, "/index.html") {
		return "/" + strings.TrimSuffix(rel, "index.html")
	}
	return "/" + rel
}

// navActive devuelve la entrada de nav que corresponde a la URL actual.
func (b *Build) navActive(pageURL string) string {
	best := ""
	for _, l := range b.nav {
		if l.URL == "/" {
			if pageURL == "/" {
				return "/"
			}
			continue
		}
		if strings.HasPrefix(pageURL, l.URL) && len(l.URL) > len(best) {
			best = l.URL
		}
	}
	return best
}

// prepareAssets aplica fingerprint (si procede) y copia los assets del tema.
func (b *Build) prepareAssets() error {
	if b.opts.Fingerprint {
		css, err := b.fingerprint(b.opts.CSS)
		if err != nil {
			return err
		}
		js, err := b.fingerprint(b.opts.JS)
		if err != nil {
			return err
		}
		b.css, b.js = css, js
	}
	if err := b.copyAssets(); err != nil {
		return err
	}
	if err := b.writeFonts(); err != nil {
		return err
	}
	if err := b.prepareChunks(); err != nil {
		return err
	}
	return b.writeIslandManifest()
}

// prepareChunks indexa los CSS de bloque (assets/css/chunks/<name>.css) para
// inyectarlos solo en las páginas que declaran data-css="<name>".
func (b *Build) prepareChunks() error {
	b.chunkURLs = map[string]string{}
	return fs.WalkDir(b.opts.AssetsFS, "css/chunks", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path.Ext(p) != ".css" {
			return nil
		}
		name := strings.TrimSuffix(path.Base(p), ".css")
		url := "/assets/" + p
		if b.opts.Fingerprint {
			if urls, ferr := b.fingerprint([]string{url}); ferr == nil && len(urls) == 1 {
				url = urls[0]
			}
		}
		b.chunkURLs[name] = url
		return nil
	})
}

// writeFonts escribe las fuentes autohospedadas y su CSS (opcional).
func (b *Build) writeFonts() error {
	if len(b.opts.FontFiles) == 0 {
		return nil
	}
	for p, data := range b.opts.FontFiles {
		if err := b.output.Write(p, data); err != nil {
			return err
		}
	}
	if len(b.opts.FontsCSS) == 0 {
		return nil
	}
	css := b.minifyAsset("fonts.css", b.opts.FontsCSS)
	name := "assets/css/fonts.css"
	if b.opts.Fingerprint {
		sum := sha256.Sum256(css)
		name = "assets/css/fonts." + hex.EncodeToString(sum[:])[:8] + ".css"
	}
	if err := b.output.Write(name, css); err != nil {
		return err
	}
	b.css = append(b.css, "/"+name)
	return nil
}

// writeIslandManifest genera assets/islands/manifest.json (nombre → js/css).
func (b *Build) writeIslandManifest() error {
	type entry struct {
		JS  string `json:"js,omitempty"`
		CSS string `json:"css,omitempty"`
	}
	m := map[string]entry{}
	_ = fs.WalkDir(b.opts.AssetsFS, "islands", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		base := strings.TrimSuffix(path.Base(p), path.Ext(p))
		url := b.withBase("/assets/" + p)
		e := m[base]
		switch path.Ext(p) {
		case ".js":
			e.JS = url
		case ".css":
			e.CSS = url
		}
		m[base] = e
		return nil
	})
	if len(m) == 0 {
		return nil
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return b.output.Write("assets/islands/manifest.json", data)
}

// fingerprint escribe cada asset con un hash en el nombre y devuelve las URLs nuevas.
func (b *Build) fingerprint(urls []string) ([]string, error) {
	out := make([]string, len(urls))
	for i, u := range urls {
		rel := strings.TrimPrefix(u, "/assets/")
		data, err := fs.ReadFile(b.opts.AssetsFS, rel)
		if err != nil {
			out[i] = u
			continue
		}
		data = b.minifyAsset(rel, data)
		sum := sha256.Sum256(data)
		hashed := strings.TrimSuffix(u, path.Ext(u)) + "." + hex.EncodeToString(sum[:])[:8] + path.Ext(u)
		if err := b.output.Write(strings.TrimPrefix(hashed, "/"), data); err != nil {
			return nil, err
		}
		out[i] = hashed
	}
	return out, nil
}

// copyAssets copia los assets del tema al directorio de salida.
func (b *Build) copyAssets() error {
	return fs.WalkDir(b.opts.AssetsFS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		// Los chunks de CSS se emiten con fingerprint en prepareChunks.
		if strings.HasPrefix(p, "css/chunks/") {
			return nil
		}
		data, err := fs.ReadFile(b.opts.AssetsFS, p)
		if err != nil {
			return err
		}
		return b.output.Write(path.Join("assets", p), b.minifyAsset(p, data))
	})
}

func (b *Build) minifyAsset(name string, data []byte) []byte {
	if !b.opts.Minify {
		return data
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".css":
		return minify.CSS(data)
	case ".js":
		return minify.JS(data)
	}
	return data
}

// published filtra los posts visibles: excluye borradores y posts futuros
// (publicación programada), salvo que se incluyan borradores.
func (b *Build) published(posts []domain.BlogPost) []domain.BlogPost {
	if b.opts.IncludeDrafts {
		return posts
	}
	out := make([]domain.BlogPost, 0, len(posts))
	for _, p := range posts {
		if p.Draft {
			continue
		}
		if !p.Published.IsZero() && p.Published.After(b.now) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// scheduled cuenta los posts programados (fecha futura, no borradores).
func (b *Build) scheduled(posts []domain.BlogPost) int {
	n := 0
	for _, p := range posts {
		if !p.Draft && !p.Published.IsZero() && p.Published.After(b.now) {
			n++
		}
	}
	return n
}

// navFromLinks convierte enlaces de config (con hijos) en enlaces de vista.
func navFromLinks(links []domain.NavLink) []Link {
	out := make([]Link, len(links))
	for i, l := range links {
		out[i] = Link{Label: l.Label, URL: l.URL, Children: navFromLinks(l.Children)}
	}
	return out
}

// withoutDisabledCollections quita del nav por defecto los enlaces a
// colecciones desactivadas, que dejarían de existir en la salida.
func withoutDisabledCollections(nav []Link, cols []domain.CollectionConfig) []Link {
	disabled := make(map[string]bool, len(cols))
	for _, c := range cols {
		if !c.IsEnabled() {
			disabled[c.Name] = true
		}
	}
	if len(disabled) == 0 {
		return nav
	}
	out := make([]Link, 0, len(nav))
	for _, l := range nav {
		if disabled[strings.Trim(l.URL, "/")] {
			continue
		}
		// Los submenús también pueden apuntar a la colección desactivada.
		l.Children = withoutDisabledCollections(l.Children, cols)
		out = append(out, l)
	}
	return out
}

// collectionEnabled indica si la colección está declarada y activa. Una
// colección ausente de la config se considera activa (comportamiento previo).
func (b *Build) collectionEnabled(name string) bool {
	for _, c := range b.opts.Collections {
		if c.Name == name {
			return c.IsEnabled()
		}
	}
	return true
}

func navFor(dict map[string]string, lang string) []Link {
	if lang == "" {
		lang = "en"
	}
	label := func(key string) string {
		if v, ok := dict[key]; ok && v != "" {
			return v
		}
		return i18n.T(lang, key)
	}
	return []Link{
		{Label: label("nav.home"), URL: "/"},
		{Label: label("nav.blog"), URL: "/blog/"},
		{Label: label("nav.docs"), URL: "/docs/"},
		{Label: label("nav.tags"), URL: "/tags/"},
		{Label: label("nav.categories"), URL: "/categories/"},
		{Label: label("nav.authors"), URL: "/authors/"},
		{Label: label("nav.series"), URL: "/series/"},
		{Label: label("nav.archive"), URL: "/archive/"},
	}
}

func formatDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02")
}

// formatDatePtr formatea una fecha opcional.
func formatDatePtr(t *time.Time) string {
	if t == nil {
		return ""
	}
	return formatDate(*t)
}

// Summary resume el contenido cargado y generado.
type Summary struct {
	Posts     int
	Published int
	Docs      int
	Authors   int
	Series    int
	Pages     int
	Drafts    int
	Scheduled int
	Warnings  []string
	Errors    []string
}

// NewSummary calcula el resumen a partir del contenido.
func NewSummary(c domain.Content) Summary {
	s := Summary{
		Posts:   len(c.Posts),
		Docs:    len(c.Docs),
		Authors: len(c.Authors),
		Series:  len(c.Series),
		Pages:   len(c.Pages),
	}
	for _, p := range c.Posts {
		if p.Draft {
			s.Drafts++
		}
	}
	return s
}
