package httpserver

import (
	"html/template"
	"path/filepath"
	"testing"
)

func TestTemplatesParse(t *testing.T) {
	templates := template.Must(template.New("").Funcs(template.FuncMap{
		"dict": func() map[string]string { return map[string]string{} },
		"inc":  func(value int) int { return value + 1 },
		"add":  func(a, b int) int { return a + b },
	}).ParseGlob(filepath.FromSlash("../../web/templates/*/*.html")))

	if _, err := templates.ParseGlob(filepath.FromSlash("../../web/templates/partials/*/*.html")); err != nil {
		t.Fatalf("parse partial templates: %v", err)
	}
}
