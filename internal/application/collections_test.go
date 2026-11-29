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
