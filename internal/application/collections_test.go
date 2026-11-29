package application

import (
	"testing"

	"github.com/nefdevelop/godian/internal/domain"
)

// La colección desactivada desaparece del nav por defecto: su página ya no
// existe y el enlace daría 404.
func TestWithoutDisabledCollections(t *testing.T) {
	nav := []Link{
		{Label: "Inicio", URL: "/"},
		{Label: "Blog", URL: "/blog/"},
		{Label: "Docs", URL: "/docs/"},
	}
	disabled := false
	cols := []domain.CollectionConfig{
		{Name: "docs", Folder: "docs", Enabled: &disabled},
	}

	got := withoutDisabledCollections(nav, cols)
	if len(got) != 2 {
		t.Fatalf("nav = %d enlaces, want 2: %+v", len(got), got)
	}
	for _, l := range got {
		if l.URL == "/docs/" {
			t.Error("el nav conserva /docs/ con la coleccion desactivada")
		}
	}
}

func TestWithoutDisabledCollectionsKeepsNavWhenNothingDisabled(t *testing.T) {
	nav := []Link{{Label: "Blog", URL: "/blog/"}, {Label: "Docs", URL: "/docs/"}}
	got := withoutDisabledCollections(nav, domain.DefaultCollections())
	if len(got) != len(nav) {
		t.Fatalf("nav = %d, want %d", len(got), len(nav))
	}
}

// Una colección ausente de la config se considera activa (comportamiento previo).
func TestCollectionEnabledDefaultsToTrue(t *testing.T) {
	b := &Build{opts: Options{Collections: []domain.CollectionConfig{{Name: "blog", Folder: "blog"}}}}
	if !b.collectionEnabled("blog") {
		t.Error("blog deberia estar activa")
	}
	if !b.collectionEnabled("docs") {
		t.Error("una coleccion no declarada deberia seguir activa")
	}
}

// El nav explícito también se filtra: un enlace a una colección desactivada
// deja una referencia rota ("search/index.html -> /docs/") y rompe el build.
func TestExplicitNavDropsDisabledCollection(t *testing.T) {
	disabled := false
	cols := []domain.CollectionConfig{{Name: "docs", Folder: "docs", Enabled: &disabled}}
	nav := withoutDisabledCollections(navFromLinks([]domain.NavLink{
		{Label: "Blog", URL: "/blog/"},
		{Label: "Docs", URL: "/docs/"},
	}), cols)

	if len(nav) != 1 || nav[0].URL != "/blog/" {
		t.Fatalf("nav = %+v, want solo /blog/", nav)
	}
}

// Con submenús: si el padre apunta a la colección desactivada, se va con él.
func TestExplicitNavDropsNestedDisabledCollection(t *testing.T) {
	disabled := false
	cols := []domain.CollectionConfig{{Name: "docs", Folder: "docs", Enabled: &disabled}}
	nav := withoutDisabledCollections(navFromLinks([]domain.NavLink{
		{Label: "Inicio", URL: "/"},
		{Label: "Guías", URL: "/docs/", Children: []domain.NavLink{{Label: "Intro", URL: "/docs/intro/"}}},
	}), cols)

	if len(nav) != 1 || nav[0].URL != "/" {
		t.Fatalf("nav = %+v, want solo /", nav)
	}
}

// Un submenú que apunta a la colección desactivada también se elimina, aunque
// su padre sea válido: si no, el build reporta la referencia rota.
func TestNestedChildDropsDisabledCollection(t *testing.T) {
	disabled := false
	cols := []domain.CollectionConfig{{Name: "docs", Folder: "docs", Enabled: &disabled}}
	nav := withoutDisabledCollections(navFromLinks([]domain.NavLink{
		{Label: "Más", URL: "/archive/", Children: []domain.NavLink{
			{Label: "Archivo", URL: "/archive/"},
			{Label: "Docs", URL: "/docs/"},
		}},
	}), cols)

	if len(nav) != 1 {
		t.Fatalf("nav = %d elementos, want 1", len(nav))
	}
	if len(nav[0].Children) != 1 || nav[0].Children[0].URL != "/archive/" {
		t.Fatalf("hijos = %+v, want solo /archive/", nav[0].Children)
	}
}
