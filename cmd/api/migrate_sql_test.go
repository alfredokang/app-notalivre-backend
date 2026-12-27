package api

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// docs/sql/migrations.sql é a versão "à mão" das migrations (DataGrip, psql). Desatualizada, ela
// cria um banco sem a última tabela e registra em schema_migrations só parte do que existe.
// Este teste quebra o build quando uma migration nova não foi levada para lá.
func TestDocsMigrationsSQLAtualizado(t *testing.T) {
	const root = "../.."
	doc, err := os.ReadFile(filepath.Join(root, "docs", "sql", "migrations.sql"))
	if err != nil {
		t.Fatalf("docs/sql/migrations.sql não encontrado: rode `make migrations-sql` (%v)", err)
	}
	content := string(doc)

	last := 0
	for _, path := range moduleMigrationPaths {
		module := moduleNameFromPath(path)
		files, err := filepath.Glob(filepath.Join(root, path, "*.sql"))
		if err != nil {
			t.Fatal(err)
		}
		sort.Strings(files)
		for _, file := range files {
			name := filepath.Base(file)
			body, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			at := strings.Index(content, string(body))
			if at < 0 {
				t.Fatalf("docs/sql/migrations.sql não tem a versão atual de %s/%s: rode `make migrations-sql`", module, name)
			}
			// A ordem importa: o arquivo à mão tem de aplicar na mesma ordem do migrate.
			if at < last {
				t.Fatalf("docs/sql/migrations.sql está fora da ordem de moduleMigrationPaths em %s/%s: rode `make migrations-sql`", module, name)
			}
			last = at
			insert := "INSERT INTO schema_migrations (module, filename) VALUES ('" + module + "', '" + name + "');"
			if !strings.Contains(content, insert) {
				t.Fatalf("docs/sql/migrations.sql não registra %s/%s em schema_migrations: rode `make migrations-sql`", module, name)
			}
		}
	}
}
