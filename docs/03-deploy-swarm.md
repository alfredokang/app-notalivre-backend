# Deploy no Docker Swarm com Portainer

> Este guia é de **produção**. Em desenvolvimento, `make dev` sobe um Postgres pelo
> `docker-compose.yml`; se você já tem um Postgres 18 rodando, crie nele o banco e o
> usuário (o SQL da opção A abaixo), aponte o `.env` para ele e use `make local`.

Três stacks, nesta ordem:

| Stack no Portainer | Arquivo | O que roda |
|---|---|---|
| `postgres_notalivre` | `deploy/stack-postgres-notalivre.yml` | Postgres 18 |
| `notalivre` | `deploy/stack-notalivre.yml` | API, worker e migrate |
| `backup_notalivre` | `deploy/stack-backup-postgres-notalivre.yml` | Backup diário conferido |

Pressupõe o que o servidor já tem: Swarm iniciado, a rede `network_public` e o Traefik com o
resolvedor `letsencryptresolver` (o mesmo da Minas Café).

## 1. Antes de tudo

**DNS:** crie um registro `A` do domínio da API (ex.: `fiscal.seudominio.com.br`) apontando
para o IP do servidor. O Traefik só emite o HTTPS depois que o DNS responde.

**No servidor (nó manager), uma vez:**

```bash
mkdir -p /root/backups/notalivre
docker volume create notalivre_postgres_data   # só na opção B (Postgres próprio)
```

**As variáveis:** copie `deploy/notalivre.env.example`, preencha e guarde num lugar seguro
(gerenciador de senhas). Para gerar os segredos:

```bash
for v in ADMIN_TOKEN SECRETS_ENCRYPTION_KEY CREDENTIAL_PEPPER; do echo "$v=$(openssl rand -base64 32)"; done
```

> ⚠️ A `SECRETS_ENCRYPTION_KEY` cifra os certificados A1 no banco e **não vai no backup**.
> Sem ela, nem o backup devolve os certificados. Guarde uma cópia fora do servidor.

## 2. O banco

Duas opções. **A** é a mais simples se você já tem um Postgres 18 no Swarm (o da Minas
Café); **B** é um servidor só para o emissor.

### A. No Postgres que já existe (banco e usuário separados)

O NotaLivre ganha um banco próprio e um usuário que **não enxerga** o banco da loja.
Testado: as migrations rodam sem superusuário (a extensão `btree_gist` é *trusted* desde o
Postgres 13) e o usuário `notalivre` não consegue nem conectar no banco `minascafe`.

No servidor, entre no Postgres como o usuário da loja (que é o superusuário da imagem):

```bash
docker exec -it $(docker ps -q -f name=postgres_minascafe_postgres) psql -U minascafe -d minascafe
```

E rode, trocando a senha:

```sql
CREATE ROLE notalivre LOGIN PASSWORD 'SENHA-FORTE-DO-NOTALIVRE';
CREATE DATABASE notalivre OWNER notalivre;
-- Ninguém além do dono entra no banco do emissor, e o emissor não entra no da loja.
REVOKE ALL ON DATABASE notalivre FROM PUBLIC;
REVOKE CONNECT ON DATABASE minascafe FROM PUBLIC;
```

Nas variáveis da stack `notalivre` (e da `backup_notalivre`):

```bash
POSTGRES_HOST=postgres_minascafe_postgres
POSTGRES_PASSWORD=SENHA-FORTE-DO-NOTALIVRE
POSTGRES_MAX_CONNS=10
```

**Conexões:** o Postgres da loja tem `max_connections=100`. No pior momento (um deploy,
com duas APIs, o worker e o migrate), a loja usa até 80 e o emissor até 4 × o
`POSTGRES_MAX_CONNS`. Com 10, são 40 — some 120 e passa de 100. Então **suba o
`max_connections` da stack `postgres_minascafe` para 150** (`-c max_connections=150`; cada
conexão parada custa poucos MB). Ou baixe o `POSTGRES_MAX_CONNS` para 5, que atende um
emissor de volume pequeno.

Pule a criação da stack `postgres_notalivre` e do volume `notalivre_postgres_data`.

### B. Um Postgres só para o emissor — `postgres_notalivre`

Portainer → **Stacks → Add stack**:

1. Nome: `postgres_notalivre`
2. Web editor: cole `deploy/stack-postgres-notalivre.yml`
3. Environment variables: `POSTGRES_PASSWORD`
4. **Deploy the stack**

Espere o serviço `postgres_notalivre_postgres` ficar `running` (healthy).

## 3. O emissor — `notalivre`

1. Nome: `notalivre`
2. Web editor: cole `deploy/stack-notalivre.yml`
3. Environment variables → **Load variables from .env file** → o `notalivre.env` preenchido
4. **Deploy the stack**

O `migrate` **não roda sozinho**: o serviço `notalivre_migrate` nasce com 0 réplicas, e
nenhum deploy ou atualização da stack mexe no banco. No primeiro deploy, crie as tabelas de
uma das duas formas abaixo. Até lá, a API sobe mas não funciona.

**Rodar as migrations** (sempre que você decidir, nunca automático):

- Portainer → **Services** → `notalivre_migrate` → **Scale** → `1`. Acompanhe os
  **Logs** até aparecer `migrations concluídas` (a tarefa fica `complete`). Depois
  **Scale** → `0`.
- Ou, no manager do Swarm:

  ```bash
  docker service scale notalivre_migrate=1
  docker service logs -f notalivre_migrate   # espere "migrations concluídas"
  docker service scale notalivre_migrate=0
  ```

Voltar para 0 importa: com a réplica em 1 e a tarefa já `complete`, um novo `scale=1` não
faz nada. Se a migration falhar, ela **não é tentada de novo**: a transação é desfeita, o
erro fica nos logs e o banco continua como estava.

**Para criar as tabelas à mão** (DataGrip, psql) antes do primeiro deploy, rode o
[docs/sql/migrations.sql](sql/migrations.sql) conectado **como o usuário `notalivre`**, no banco
`notalivre`. Conectado como superusuário, as tabelas ficariam com outro dono e a API não
conseguiria usá-las. O arquivo registra cada migration em `schema_migrations`, então o
`migrate` da stack encontra tudo aplicado e não refaz nada. Para conferir:

```sql
SELECT count(*) FROM schema_migrations;  -- uma linha por arquivo de migration
SELECT tablename, tableowner FROM pg_tables WHERE schemaname = 'public' ORDER BY 1;
```

Nas atualizações, use o `migrate` da stack (acima) para aplicar o que for novo: o arquivo é
para banco vazio.

Confira:

```bash
curl https://fiscal.seudominio.com.br/ready      # {"status":"ready"}
```

E abra `https://fiscal.seudominio.com.br/docs`.

## 4. O backup — `backup_notalivre`

1. Nome: `backup_notalivre`
2. Web editor: cole `deploy/stack-backup-postgres-notalivre.yml`
3. Environment variables: `POSTGRES_PASSWORD` (a mesma do banco) e, na opção A,
   `POSTGRES_HOST=postgres_minascafe_postgres`
4. Deploy. Nos logs deve aparecer `backup: ok`, e o arquivo em
   `/root/backups/notalivre/diario/`.

Rodízio: 7 diários, 5 semanais e 12 mensais. Os XMLs têm de ser guardados por 5 anos: o
banco é quem guarda; o backup é para quando o servidor se perde.

**A cópia fora do servidor é obrigatória** — backup que mora só no servidor morre com ele.
No Mac, todo dia às 9h (`crontab -e`):

```
0 9 * * * rsync -az root@IP_DO_SERVIDOR:/root/backups/notalivre/ ~/Backups/notalivre/
```

## 5. Primeiros passos com a API no ar

```bash
API=https://fiscal.seudominio.com.br
TOKEN=<ADMIN_TOKEN>

# 1. O emitente (nasce em homologação)
curl -X POST $API/v1/admin/issuers -H "Authorization: Bearer $TOKEN" -d '{ ... }'

# 2. O certificado A1 (no Linux, troque `base64 -i a1.pfx` por `base64 -w0 a1.pfx`)
curl -X PUT $API/v1/admin/issuers/<id>/certificate -H "Authorization: Bearer $TOKEN" \
  -d "{\"pfx_base64\": \"$(base64 -i a1.pfx)\", \"password\": \"<senha do A1>\"}"
```

Os exemplos completos estão no README e em `/docs`.

## Atualizar

1. Na máquina de desenvolvimento: commit, `git push` e `make publish`.
2. Portainer → Stacks → `notalivre` → **Update the stack** → marque **Re-pull image and
   redeploy**.

A API troca sem parar: a nova sobe e passa no healthcheck antes da antiga cair
(`start-first`). **O banco não é tocado.**

Se a versão nova trouxer migration (um `.sql` novo em `internal/modules/*/.../migrations/`),
faça um backup e então rode o `migrate` como em [3. O emissor](#3-o-emissor--notalivre),
logo depois do update: até lá, o que depende da tabela ou coluna nova falha. O `migrate` só
aplica os arquivos que ainda não estão em `schema_migrations`. Os já aplicados não rodam de
novo.

**Voltar a uma versão anterior:** defina `IMAGE_TAG` com o SHA da versão boa (o que o
`make publish` imprimiu, ex.: `a68e70e`) e atualize a stack. Migrations não voltam: se a
versão nova criou coluna, a velha convive com ela.

## Restaurar o backup

Na opção A, troque `postgres_notalivre_postgres` por `postgres_minascafe_postgres` nos
comandos abaixo — e confira duas vezes o `-d notalivre`: restaurar com `--clean` no banco
errado apaga a loja.

**Teste sempre num banco descartável primeiro.**

```bash
# no servidor: copie o dump para dentro do contêiner do banco e restaure
docker cp /root/backups/notalivre/diario/notalivre-AAAA-MM-DD.dump $(docker ps -q -f name=postgres_notalivre_postgres):/tmp/r.dump
docker exec -it $(docker ps -q -f name=postgres_notalivre_postgres) \
  pg_restore -U notalivre -d notalivre --clean --if-exists /tmp/r.dump
```

Depois, a API precisa da **mesma** `SECRETS_ENCRYPTION_KEY` de antes para abrir os
certificados.

## Armadilhas

- **Worker reiniciando sem parar:** ele não pode herdar o healthcheck da imagem (que
  consulta a porta da API). A stack já desliga; não remova o `healthcheck: disable: true`.
- **`too many clients`:** o Postgres está com `max_connections=100`. Com mais réplicas da
  API, cada uma abre até 20 conexões: aumente junto.
- **A API recusa o banco** ("só funciona com Postgres 18"): a imagem do banco tem de ser
  `postgres:18-alpine`.
- **HTTPS não sai:** o DNS ainda não propagou, ou a porta 80/443 está fechada no firewall.
- **Porta 5435 aberta para a internet:** o Docker passa por cima do `ufw`. Só deixe o bloco
  `ports` na stack do banco se houver firewall de fora do servidor (Cloud Firewall).
