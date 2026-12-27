#!/usr/bin/env bash
# Gera docs/sql/migrations.sql: todas as migrations num arquivo só, para aplicar à mão (DataGrip,
# psql) num banco novo. A ordem dos módulos é a de moduleMigrationPaths em
# cmd/api/migrate.go, e cada arquivo é registrado em schema_migrations, como o `migrate`
# faz: o serviço migrate da stack, rodando depois, encontra tudo aplicado e não refaz nada.
#
# Uso: make migrations-sql
set -euo pipefail
cd "$(dirname "$0")/.."

out=docs/sql/migrations.sql
mkdir -p docs/sql
paths=$(grep -o '"internal/modules/[a-z]*/infrastructure/persistence/postgres/migrations"' cmd/api/migrate.go | tr -d '"')
if [ -z "$paths" ]; then
	echo "nenhum caminho de migration encontrado em cmd/api/migrate.go" >&2
	exit 1
fi

{
	cat <<'EOF'
-- NotaLivre: todas as migrations, num arquivo só, para aplicar à mão num banco NOVO.
--
-- ARQUIVO GERADO por `make migrations-sql` a partir das migrations dos módulos: não edite.
--
-- Rode CONECTADO COMO O USUÁRIO DA APLICAÇÃO (notalivre), no banco dela. Como superusuário,
-- as tabelas ficariam com outro dono e a API não conseguiria usá-las.
--
-- Cada arquivo é registrado em schema_migrations: o `notalivre migrate` (o serviço migrate
-- da stack) roda depois sem reaplicar nada. Uma transação só: se algo falha, nada fica.
-- Os avisos "trigger ... does not exist, skipping" são normais num banco novo.
BEGIN;

CREATE TABLE IF NOT EXISTS schema_migrations (
    module     VARCHAR(64)  NOT NULL,
    filename   VARCHAR(255) NOT NULL,
    applied_at TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    PRIMARY KEY (module, filename)
);
EOF
	for path in $paths; do
		module=$(echo "$path" | cut -d/ -f3)
		for file in $(ls "$path"/*.sql | sort); do
			name=$(basename "$file")
			printf '\n-- ═══ %s/%s ═══\n' "$module" "$name"
			cat "$file"
			printf "\nINSERT INTO schema_migrations (module, filename) VALUES ('%s', '%s');\n" "$module" "$name"
		done
	done
	printf '\nCOMMIT;\n'
} > "$out"

echo "gerado: $out"
