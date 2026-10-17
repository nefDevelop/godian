package themes

import (
	"io/fs"
	"testing"
)

func TestDefaultContieneTema(t *testing.T) {
	for _, f := range []string{"theme.yaml", "templates/home.html", "assets/css/styles.css"} {
		if _, err := fs.Stat(Default(), f); err != nil {
			t.Errorf("%s no encontrado: %v", f, err)
		}
	}
}
