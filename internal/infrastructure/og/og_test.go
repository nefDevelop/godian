package og

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nefdevelop/godian/internal/domain"
)

// Un post en subcarpeta (content/blog/guia/intro.md) tiene slug con barra: la
// imagen se escribía con os.Create sin crear el directorio y el build entero
// fallaba con "open dist/og/guia/intro.png: no such file or directory".
func TestGenerateNestedSlug(t *testing.T) {
	dir := t.TempDir()
	g, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}

	posts := []domain.BlogPost{{Slug: "guia/intro", Title: "Intro"}}
	if err := g.Generate(domain.SiteConfig{Title: "Sitio"}, posts); err != nil {
		t.Fatalf("Generate: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, "og", "guia", "intro.png")); err != nil {
		t.Fatalf("falta la imagen del slug anidado: %v", err)
	}
}

func TestGenerateFlatAndDefault(t *testing.T) {
	dir := t.TempDir()
	g, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}

	if err := g.Generate(domain.SiteConfig{Title: "Sitio"}, []domain.BlogPost{{Slug: "hola", Title: "Hola"}}); err != nil {
		t.Fatalf("Generate: %v", err)
	}

	for _, name := range []string{"hola.png", "default.png"} {
		if _, err := os.Stat(filepath.Join(dir, "og", name)); err != nil {
			t.Errorf("falta %s: %v", name, err)
		}
	}
}
