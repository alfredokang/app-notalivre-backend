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

-- ═══ issuer/001_create_issuer_issuers.sql ═══
-- O emitente: a empresa em nome de quem a nota sai.
--
-- `tenant_id` é texto opaco, sem FK (Constituição, Art. 2): o tenant é de outro contexto, e
-- FK entre módulos impede que este vire serviço.
CREATE TABLE IF NOT EXISTS issuer_issuers (
    id                     UUID         PRIMARY KEY,
    tenant_id              VARCHAR(64)  NOT NULL,
    -- 14 posições: o CNPJ alfanumérico (julho de 2026) tem letras nas 12 primeiras.
    cnpj                   CHAR(14)     NOT NULL,
    legal_name             VARCHAR(60)  NOT NULL,
    trade_name             VARCHAR(60)  NOT NULL DEFAULT '',
    -- Texto, porque ISENTO é valor válido.
    state_registration     VARCHAR(14)  NOT NULL DEFAULT '',
    municipal_registration VARCHAR(15)  NOT NULL DEFAULT '',
    cnae                   VARCHAR(7)   NOT NULL DEFAULT '',
    -- O CRT do XML: 1 Simples, 2 Simples com excesso, 3 regime normal, 4 MEI.
    tax_regime             SMALLINT     NOT NULL CHECK (tax_regime BETWEEN 1 AND 4),
    street                 VARCHAR(60)  NOT NULL DEFAULT '',
    number                 VARCHAR(60)  NOT NULL DEFAULT '',
    complement             VARCHAR(60)  NOT NULL DEFAULT '',
    district               VARCHAR(60)  NOT NULL DEFAULT '',
    city_code              CHAR(7),
    city_name              VARCHAR(60)  NOT NULL DEFAULT '',
    uf                     CHAR(2)      NOT NULL,
    zip_code               CHAR(8),
    phone                  VARCHAR(14)  NOT NULL DEFAULT '',
    -- Nasce em homologação (Constituição, Art. 6.4). Só o caso de uso de promoção muda.
    environment            VARCHAR(16)  NOT NULL DEFAULT 'homologation'
                           CHECK (environment IN ('homologation', 'production')),
    created_at             TIMESTAMPTZ  NOT NULL,
    updated_at             TIMESTAMPTZ  NOT NULL,
    -- O mesmo CNPJ em dois emitentes do mesmo tenant dividiria a numeração em duas
    -- sequências — e a SEFAZ recusa a segunda nota com o mesmo número.
    CONSTRAINT issuer_issuers_tenant_cnpj_key UNIQUE (tenant_id, cnpj)
);

CREATE INDEX IF NOT EXISTS issuer_issuers_tenant_created_idx
    ON issuer_issuers (tenant_id, created_at DESC);

INSERT INTO schema_migrations (module, filename) VALUES ('issuer', '001_create_issuer_issuers.sql');

-- ═══ credential/001_create_credential_keys.sql ═══
-- As credenciais de API de cada tenant. Do segredo, só o HMAC com o pepper do ambiente
-- (Constituição, Art. 9.3): quem leva o dump não leva chave que funcione.
CREATE TABLE IF NOT EXISTS credential_keys (
    id           UUID         PRIMARY KEY,
    tenant_id    VARCHAR(64)  NOT NULL,
    name         VARCHAR(120) NOT NULL,
    prefix       CHAR(11)     NOT NULL,
    hash         CHAR(64)     NOT NULL,
    scopes       TEXT         NOT NULL, -- separados por vírgula
    created_at   TIMESTAMPTZ  NOT NULL,
    last_used_at TIMESTAMPTZ,
    revoked_at   TIMESTAMPTZ,
    CONSTRAINT credential_keys_prefix_key UNIQUE (prefix)
);

CREATE INDEX IF NOT EXISTS credential_keys_tenant_idx ON credential_keys (tenant_id, created_at DESC);

INSERT INTO schema_migrations (module, filename) VALUES ('credential', '001_create_credential_keys.sql');

-- ═══ certificate/001_create_certificate_certificates.sql ═══
-- O certificado A1 de cada emitente.
--
-- O .pfx e a senha só existem aqui CIFRADOS (AES-256-GCM, chave fora do banco —
-- Constituição, Art. 9.1). Quando o certificado é trocado ou revogado, o segredo do antigo
-- é APAGADO (NULL) e só os dados públicos ficam, para o histórico de quem assinou o quê.
CREATE TABLE IF NOT EXISTS certificate_certificates (
    id              UUID         PRIMARY KEY,
    tenant_id       VARCHAR(64)  NOT NULL,
    -- O emitente é de outro módulo: texto opaco, sem FK (Art. 2).
    issuer_ref      UUID         NOT NULL,
    holder_name     VARCHAR(200) NOT NULL,
    cnpj            CHAR(14)     NOT NULL,
    ca_name         VARCHAR(200) NOT NULL,
    serial          VARCHAR(80)  NOT NULL,
    fingerprint     CHAR(64)     NOT NULL,
    not_before      TIMESTAMPTZ  NOT NULL,
    not_after       TIMESTAMPTZ  NOT NULL,
    sealed_pfx      TEXT,
    sealed_password TEXT,
    active          BOOLEAN      NOT NULL DEFAULT TRUE,
    created_at      TIMESTAMPTZ  NOT NULL,
    retired_at      TIMESTAMPTZ,
    -- Ativo sem segredo não assina; inativo com segredo é segredo esquecido.
    CONSTRAINT certificate_certificates_secret_only_when_active
        CHECK ((active AND sealed_pfx IS NOT NULL AND sealed_password IS NOT NULL)
            OR (NOT active AND sealed_pfx IS NULL AND sealed_password IS NULL))
);

-- Um ativo por emitente: dois ativos e cada nota assinaria com um diferente.
CREATE UNIQUE INDEX IF NOT EXISTS certificate_certificates_one_active_idx
    ON certificate_certificates (tenant_id, issuer_ref) WHERE active;

-- O aviso de vencimento varre os ativos por data.
CREATE INDEX IF NOT EXISTS certificate_certificates_expiry_idx
    ON certificate_certificates (not_after) WHERE active;

INSERT INTO schema_migrations (module, filename) VALUES ('certificate', '001_create_certificate_certificates.sql');

-- ═══ taxrule/001_create_taxrule_tables.sql ═══
-- Perfis tributários (a regra fiscal de cada operação da empresa) e as alíquotas da
-- reforma por vigência (Constituição, Art. 12).

CREATE TABLE IF NOT EXISTS taxrule_profiles (
    tenant_id  VARCHAR(64)  NOT NULL,
    code       VARCHAR(40)  NOT NULL,
    name       VARCHAR(120) NOT NULL,
    -- O perfil é um valor: lido e gravado inteiro, sem consulta por campo. JSONB e não
    -- trinta colunas porque cada NT acrescenta campos, e o perfil é congelado na nota.
    rules      JSONB        NOT NULL,
    updated_at TIMESTAMPTZ  NOT NULL,
    PRIMARY KEY (tenant_id, code)
);

-- Alíquotas de IBS e CBS. Não têm tenant: são lei, iguais para todos os emitentes da
-- instalação. Local vazio = alíquota geral; preenchido prevalece sobre a geral.
CREATE EXTENSION IF NOT EXISTS btree_gist;

CREATE TABLE IF NOT EXISTS taxrule_rates (
    id         UUID         PRIMARY KEY,
    kind       VARCHAR(8)   NOT NULL CHECK (kind IN ('cbs', 'ibs_uf', 'ibs_mun')),
    uf         VARCHAR(2)   NOT NULL DEFAULT '',
    city_code  VARCHAR(7)   NOT NULL DEFAULT '',
    value      NUMERIC(7,4) NOT NULL CHECK (value >= 0 AND value <= 100),
    valid_from DATE         NOT NULL,
    valid_to   DATE,
    source     TEXT         NOT NULL,
    created_at TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CHECK (valid_to IS NULL OR valid_to >= valid_from),
    -- Duas alíquotas vigentes ao mesmo tempo para o mesmo tributo e local fariam a nota
    -- depender da ordem de leitura. O banco recusa, mesmo com duas gravações simultâneas.
    CONSTRAINT taxrule_rates_no_overlap EXCLUDE USING gist (
        kind WITH =, uf WITH =, city_code WITH =,
        daterange(valid_from, valid_to, '[]') WITH &&
    )
);

-- 2026, o ano de teste da reforma: CBS 0,9% e IBS 0,1%, iguais no país inteiro, destacados
-- e compensáveis com PIS/COFINS. De 2027 em diante NADA é semeado: as alíquotas ainda
-- dependem de resolução do Senado, e uma emissão sem alíquota cadastrada falha com
-- mensagem clara em vez de usar número inventado.
INSERT INTO taxrule_rates (id, kind, value, valid_from, valid_to, source) VALUES
    ('01900000-0000-7000-8000-000000002601', 'cbs',     0.9000, '2026-01-01', '2026-12-31', 'LC 214/2025 — alíquota de teste da CBS em 2026'),
    ('01900000-0000-7000-8000-000000002602', 'ibs_uf',  0.1000, '2026-01-01', '2026-12-31', 'LC 214/2025 — alíquota de teste do IBS em 2026'),
    ('01900000-0000-7000-8000-000000002603', 'ibs_mun', 0.0000, '2026-01-01', '2026-12-31', 'LC 214/2025 — em 2026 o IBS de teste é só estadual')
ON CONFLICT (id) DO NOTHING;

INSERT INTO schema_migrations (module, filename) VALUES ('taxrule', '001_create_taxrule_tables.sql');

-- ═══ taxrule/002_transition_phases_and_2027_rates.sql ═══
-- O calendário da transição (2026–2033) como dado com vigência (Constituição, Art. 12), e as
-- alíquotas de IBS/CBS de 2027 já fixadas.

-- Fases da transição. Não têm tenant: são lei, iguais para todos os emitentes.
--   icms_reduction: quanto das alíquotas de ICMS deixa de valer, em percentual (ADCT, art. 128).
--   pis_cofins_extinct: PIS e COFINS extintos (ADCT, art. 126).
--   selective_tax: Imposto Seletivo em vigor.
CREATE TABLE IF NOT EXISTS taxrule_phases (
    id                 UUID         PRIMARY KEY,
    valid_from         DATE         NOT NULL,
    valid_to           DATE,
    icms_reduction     NUMERIC(7,4) NOT NULL DEFAULT 0 CHECK (icms_reduction >= 0 AND icms_reduction <= 100),
    pis_cofins_extinct BOOLEAN      NOT NULL DEFAULT FALSE,
    selective_tax      BOOLEAN      NOT NULL DEFAULT FALSE,
    source             TEXT         NOT NULL,
    created_at         TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CHECK (valid_to IS NULL OR valid_to >= valid_from),
    -- Duas fases ao mesmo tempo fariam a nota depender da ordem de leitura.
    CONSTRAINT taxrule_phases_no_overlap EXCLUDE USING gist (
        daterange(valid_from, valid_to, '[]') WITH &&
    )
);

-- O calendário é o da Constituição: ele não depende de resolução do Senado e por isso é
-- semeado inteiro. O início do IS é o da MP 1.399/2026 (efeitos a partir de 02/02/2027); se
-- a lei mudar a data, corrige-se a linha pelo POST /v1/admin/tax-phases, sem deploy.
INSERT INTO taxrule_phases (id, valid_from, valid_to, icms_reduction, pis_cofins_extinct, selective_tax, source) VALUES
    ('01900000-0000-7000-8000-000000002610', '2026-01-01', '2026-12-31',   0, FALSE, FALSE, 'EC 132/2023, ADCT, art. 125 — 2026, ano de teste do IBS e da CBS'),
    ('01900000-0000-7000-8000-000000002710', '2027-01-01', '2027-02-01',   0, TRUE,  FALSE, 'EC 132/2023, ADCT, art. 126 — CBS cobrada e PIS/COFINS extintos; IS ainda sem efeitos'),
    ('01900000-0000-7000-8000-000000002711', '2027-02-02', '2028-12-31',   0, TRUE,  TRUE,  'MP 1.399/2026, art. 19 — IS com efeitos a partir de 02/02/2027'),
    ('01900000-0000-7000-8000-000000002910', '2029-01-01', '2029-12-31',  10, TRUE,  TRUE,  'EC 132/2023, ADCT, art. 128 — ICMS a 9/10 das alíquotas'),
    ('01900000-0000-7000-8000-000000003010', '2030-01-01', '2030-12-31',  20, TRUE,  TRUE,  'EC 132/2023, ADCT, art. 128 — ICMS a 8/10 das alíquotas'),
    ('01900000-0000-7000-8000-000000003110', '2031-01-01', '2031-12-31',  30, TRUE,  TRUE,  'EC 132/2023, ADCT, art. 128 — ICMS a 7/10 das alíquotas'),
    ('01900000-0000-7000-8000-000000003210', '2032-01-01', '2032-12-31',  40, TRUE,  TRUE,  'EC 132/2023, ADCT, art. 128 — ICMS a 6/10 das alíquotas'),
    ('01900000-0000-7000-8000-000000003310', '2033-01-01', NULL,         100, TRUE,  TRUE,  'EC 132/2023, ADCT, art. 129 — ICMS extinto')
ON CONFLICT (id) DO NOTHING;

-- 2027. A CBS de referência foi fixada em 10,5% pela Resolução do Senado nº 61/2026 (DOU de
-- 11/12/2026), só para 2027; em 2027 e 2028 ela é cobrada com 0,1 ponto a menos, que é o IBS
-- de teste (0,05% estadual e 0,05% municipal). A CBS de 2028 NÃO é semeada: depende da
-- resolução do próximo ano, e sem ela a emissão para com mensagem clara.
INSERT INTO taxrule_rates (id, kind, value, valid_from, valid_to, source) VALUES
    ('01900000-0000-7000-8000-000000002701', 'cbs',     10.4000, '2027-01-01', '2027-12-31', 'Resolução do Senado nº 61/2026 (CBS de referência de 10,5%) menos 0,1 ponto em 2027 (LC 214/2025)'),
    ('01900000-0000-7000-8000-000000002702', 'ibs_uf',   0.0500, '2027-01-01', '2028-12-31', 'LC 214/2025 — IBS de teste em 2027 e 2028, parcela estadual'),
    ('01900000-0000-7000-8000-000000002703', 'ibs_mun',  0.0500, '2027-01-01', '2028-12-31', 'LC 214/2025 — IBS de teste em 2027 e 2028, parcela municipal')
ON CONFLICT (id) DO NOTHING;

INSERT INTO schema_migrations (module, filename) VALUES ('taxrule', '002_transition_phases_and_2027_rates.sql');

-- ═══ numbering/001_create_numbering_tables.sql ═══
-- A numeração das notas: uma sequência por emitente, modelo, série e ambiente, e o registro
-- de cada número entregue (Constituição, Art. 6.2).

CREATE TABLE IF NOT EXISTS numbering_series (
    tenant_id   VARCHAR(64) NOT NULL,
    issuer_ref  UUID        NOT NULL, -- texto opaco ao módulo issuer, sem FK (Art. 2)
    model       SMALLINT    NOT NULL CHECK (model IN (55, 65)),
    series      SMALLINT    NOT NULL CHECK (series BETWEEN 0 AND 999),
    environment VARCHAR(16) NOT NULL CHECK (environment IN ('homologation', 'production')),
    next_number INTEGER     NOT NULL CHECK (next_number BETWEEN 1 AND 1000000000),
    PRIMARY KEY (tenant_id, issuer_ref, model, series, environment)
);

CREATE TABLE IF NOT EXISTS numbering_reservations (
    id           UUID        PRIMARY KEY,
    tenant_id    VARCHAR(64) NOT NULL,
    issuer_ref   UUID        NOT NULL,
    model        SMALLINT    NOT NULL,
    series       SMALLINT    NOT NULL,
    environment  VARCHAR(16) NOT NULL,
    number       INTEGER     NOT NULL,
    document_ref VARCHAR(80) NOT NULL,
    status       VARCHAR(10) NOT NULL DEFAULT 'reserved' CHECK (status IN ('reserved', 'used', 'voided')),
    reserved_at  TIMESTAMPTZ NOT NULL,
    settled_at   TIMESTAMPTZ,
    -- Número repetido é pior que buraco: a SEFAZ rejeita a segunda nota como duplicidade.
    CONSTRAINT numbering_reservations_unique UNIQUE (tenant_id, issuer_ref, model, series, environment, number)
);

-- A varredura dos buracos lê só as reservas abertas, por idade.
CREATE INDEX IF NOT EXISTS numbering_reservations_open_idx
    ON numbering_reservations (reserved_at) WHERE status = 'reserved';

INSERT INTO schema_migrations (module, filename) VALUES ('numbering', '001_create_numbering_tables.sql');

-- ═══ numbering/002_allow_dps_model.sql ═══
-- Modelo 99: a sequência da DPS (NFS-e Nacional). A DPS tem numeração própria do
-- prestador e não tem inutilização: número sem NFS-e não precisa ser comunicado.
ALTER TABLE numbering_series DROP CONSTRAINT IF EXISTS numbering_series_model_check;
ALTER TABLE numbering_series ADD CONSTRAINT numbering_series_model_check CHECK (model IN (55, 65, 99));

INSERT INTO schema_migrations (module, filename) VALUES ('numbering', '002_allow_dps_model.sql');

-- ═══ numbering/003_reservation_claim.sql ═══
-- A reserva idempotente por venda. claim_key é a Idempotency-Key da emissão: duas
-- requisições da MESMA venda chegando juntas recebem a MESMA reserva (mesmo número e mesmo
-- documento), em vez de gastar dois números — o segundo virava buraco a inutilizar.
ALTER TABLE numbering_reservations ADD COLUMN IF NOT EXISTS claim_key VARCHAR(80);

CREATE UNIQUE INDEX IF NOT EXISTS numbering_reservations_claim
    ON numbering_reservations (tenant_id, issuer_ref, model, series, environment, claim_key)
    WHERE claim_key IS NOT NULL;

INSERT INTO schema_migrations (module, filename) VALUES ('numbering', '003_reservation_claim.sql');

-- ═══ invoice/001_create_invoice_invoices.sql ═══
-- As notas emitidas. A linha nasce ANTES do envio, com a chave de acesso e o XML assinado
-- (Constituição, Art. 6.1); o XML autorizado (nfeProc) é imutável depois de gravado (6.3).
CREATE TABLE IF NOT EXISTS invoice_invoices (
    id              UUID         PRIMARY KEY,
    tenant_id       VARCHAR(64)  NOT NULL,
    issuer_ref      UUID         NOT NULL, -- texto opaco ao issuer, sem FK (Art. 2)
    idempotency_key VARCHAR(80)  NOT NULL,
    request_hash    CHAR(64)     NOT NULL,
    model           SMALLINT     NOT NULL,
    series          SMALLINT     NOT NULL,
    number          INTEGER      NOT NULL,
    reservation_ref UUID         NOT NULL, -- a reserva do numbering, texto opaco
    environment     VARCHAR(16)  NOT NULL,
    access_key      VARCHAR(44)  NOT NULL,
    status          VARCHAR(12)  NOT NULL CHECK (status IN
                        ('signed', 'authorized', 'denied', 'rejected', 'uncertain', 'not_sent', 'canceled')),
    cstat           INTEGER      NOT NULL DEFAULT 0,
    motive          TEXT         NOT NULL DEFAULT '',
    protocol        VARCHAR(20)  NOT NULL DEFAULT '',
    total_amount    NUMERIC(15,2) NOT NULL,
    signed_xml      BYTEA        NOT NULL,
    authorized_xml  BYTEA,
    xml_hash        CHAR(64),
    created_at      TIMESTAMPTZ  NOT NULL,
    updated_at      TIMESTAMPTZ  NOT NULL,
    authorized_at   TIMESTAMPTZ,
    CONSTRAINT invoice_invoices_idempotency UNIQUE (tenant_id, idempotency_key),
    CONSTRAINT invoice_invoices_access_key UNIQUE (access_key)
);

CREATE INDEX IF NOT EXISTS invoice_invoices_tenant_created_idx ON invoice_invoices (tenant_id, created_at DESC);
-- A conciliação varre as notas que ficaram sem resposta conclusiva.
CREATE INDEX IF NOT EXISTS invoice_invoices_pending_idx ON invoice_invoices (updated_at)
    WHERE status IN ('signed', 'uncertain');

-- Nota autorizada não muda nem some: o XML autorizado, o protocolo e a chave são o
-- documento fiscal, e a guarda é de 5 anos. O gatilho vale para qualquer cliente do banco,
-- não só para este código.
CREATE OR REPLACE FUNCTION invoice_protect_authorized() RETURNS trigger AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        IF OLD.status IN ('authorized', 'denied', 'canceled') THEN
            RAISE EXCEPTION 'nota % (%) não pode ser apagada', OLD.access_key, OLD.status;
        END IF;
        RETURN OLD;
    END IF;
    IF OLD.authorized_xml IS NOT NULL AND (
        NEW.authorized_xml IS DISTINCT FROM OLD.authorized_xml OR NEW.xml_hash IS DISTINCT FROM OLD.xml_hash OR
        NEW.access_key <> OLD.access_key OR NEW.protocol <> OLD.protocol OR NEW.signed_xml <> OLD.signed_xml) THEN
        RAISE EXCEPTION 'o XML autorizado da nota % é imutável', OLD.access_key;
    END IF;
    -- Autorizada só vira cancelada (pelo evento homologado); denegada e cancelada não mudam.
    IF OLD.status IN ('authorized', 'denied', 'canceled') AND NEW.status <> OLD.status
       AND NOT (OLD.status = 'authorized' AND NEW.status = 'canceled') THEN
        RAISE EXCEPTION 'nota % está %: não pode passar a %', OLD.access_key, OLD.status, NEW.status;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS invoice_protect_authorized ON invoice_invoices;
CREATE TRIGGER invoice_protect_authorized BEFORE UPDATE OR DELETE ON invoice_invoices
    FOR EACH ROW EXECUTE FUNCTION invoice_protect_authorized();

INSERT INTO schema_migrations (module, filename) VALUES ('invoice', '001_create_invoice_invoices.sql');

-- ═══ invoice/002_create_invoice_events.sql ═══
-- Os eventos da nota: cancelamento (110111) e carta de correção (110110). O evento
-- registrado é documento fiscal, imutável como a nota (Constituição, Art. 6.3).
CREATE TABLE IF NOT EXISTS invoice_events (
    id          UUID         PRIMARY KEY,
    tenant_id   VARCHAR(64)  NOT NULL,
    invoice_id  UUID         NOT NULL REFERENCES invoice_invoices (id), -- mesma fronteira: FK permitida
    access_key  VARCHAR(44)  NOT NULL,
    type        CHAR(6)      NOT NULL CHECK (type IN ('110111', '110110')),
    seq         SMALLINT     NOT NULL CHECK (seq BETWEEN 1 AND 20),
    status      VARCHAR(12)  NOT NULL CHECK (status IN ('signed', 'registered', 'rejected', 'uncertain', 'not_sent')),
    cstat       INTEGER      NOT NULL DEFAULT 0,
    motive      TEXT         NOT NULL DEFAULT '',
    protocol    VARCHAR(20)  NOT NULL DEFAULT '',
    text        TEXT         NOT NULL, -- justificativa ou correção
    signed_xml  BYTEA        NOT NULL,
    proc_xml    BYTEA,
    created_at  TIMESTAMPTZ  NOT NULL,
    updated_at  TIMESTAMPTZ  NOT NULL
);

-- O mesmo tipo e sequência numa nota é o mesmo evento para a SEFAZ. O rejeitado fica de
-- fora: a SEFAZ não o registrou, e a próxima tentativa usa a mesma sequência.
CREATE UNIQUE INDEX IF NOT EXISTS invoice_events_unique
    ON invoice_events (access_key, type, seq) WHERE status <> 'rejected';

CREATE INDEX IF NOT EXISTS invoice_events_invoice_idx ON invoice_events (invoice_id, created_at);

CREATE OR REPLACE FUNCTION invoice_protect_event() RETURNS trigger AS $$
BEGIN
    IF OLD.status = 'registered' THEN
        RAISE EXCEPTION 'o evento % da nota % está registrado e não muda', OLD.type, OLD.access_key;
    END IF;
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS invoice_protect_event ON invoice_events;
CREATE TRIGGER invoice_protect_event BEFORE UPDATE OR DELETE ON invoice_events
    FOR EACH ROW EXECUTE FUNCTION invoice_protect_event();

INSERT INTO schema_migrations (module, filename) VALUES ('invoice', '002_create_invoice_events.sql');

-- ═══ invoice/003_create_invoice_voids.sql ═══
-- As inutilizações de faixas de numeração. A homologada é documento fiscal: não muda e não
-- some (Constituição, Art. 6.3).
CREATE TABLE IF NOT EXISTS invoice_voids (
    id               UUID         PRIMARY KEY,
    tenant_id        VARCHAR(64)  NOT NULL,
    issuer_ref       UUID         NOT NULL,
    environment      VARCHAR(16)  NOT NULL,
    model            SMALLINT     NOT NULL,
    series           SMALLINT     NOT NULL,
    number_from      INTEGER      NOT NULL,
    number_to        INTEGER      NOT NULL CHECK (number_to >= number_from),
    justification    TEXT         NOT NULL,
    -- As reservas do numbering que esta faixa fecha, como texto opaco (Art. 2), separadas
    -- por vírgula (são UUIDs).
    reservation_refs TEXT         NOT NULL DEFAULT '',
    status           VARCHAR(12)  NOT NULL CHECK (status IN ('signed', 'voided', 'rejected', 'uncertain', 'not_sent')),
    cstat            INTEGER      NOT NULL DEFAULT 0,
    motive           TEXT         NOT NULL DEFAULT '',
    protocol         VARCHAR(20)  NOT NULL DEFAULT '',
    signed_xml       BYTEA        NOT NULL,
    proc_xml         BYTEA,
    created_at       TIMESTAMPTZ  NOT NULL,
    updated_at       TIMESTAMPTZ  NOT NULL
);

CREATE INDEX IF NOT EXISTS invoice_voids_tenant_idx ON invoice_voids (tenant_id, created_at DESC);

CREATE OR REPLACE FUNCTION invoice_protect_void() RETURNS trigger AS $$
BEGIN
    IF OLD.status = 'voided' THEN
        RAISE EXCEPTION 'a inutilização %-% está homologada e não muda', OLD.number_from, OLD.number_to;
    END IF;
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS invoice_protect_void ON invoice_voids;
CREATE TRIGGER invoice_protect_void BEFORE UPDATE OR DELETE ON invoice_voids
    FOR EACH ROW EXECUTE FUNCTION invoice_protect_void();

INSERT INTO schema_migrations (module, filename) VALUES ('invoice', '003_create_invoice_voids.sql');

-- ═══ invoice/004_create_invoice_contingency.sql ═══
-- O estado de contingência de cada autorizadora: quando a SEFAZ da UF cai, as notas novas
-- saem pela SEFAZ Virtual de Contingência (SVC-AN ou SVC-RS). Sem tenant: a
-- disponibilidade da SEFAZ é a mesma para todos os emitentes da UF.
CREATE TABLE IF NOT EXISTS invoice_contingency (
    uf              CHAR(2)      NOT NULL,
    model           SMALLINT     NOT NULL,
    environment     VARCHAR(16)  NOT NULL,
    active          BOOLEAN      NOT NULL DEFAULT FALSE,
    kind            VARCHAR(6)   NOT NULL DEFAULT '', -- SVCAN | SVCRS
    reason          TEXT         NOT NULL DEFAULT '',
    started_at      TIMESTAMPTZ,
    -- Falhas de conexão seguidas com a autorizadora normal: três em dez minutos ativam a SVC.
    failures        INTEGER      NOT NULL DEFAULT 0,
    last_failure_at TIMESTAMPTZ,
    PRIMARY KEY (uf, model, environment)
);

INSERT INTO schema_migrations (module, filename) VALUES ('invoice', '004_create_invoice_contingency.sql');

-- ═══ invoice/005_add_nfce_offline.sql ═══
-- NFC-e em contingência offline (tpEmis 9): a nota emitida sem a SEFAZ, pendente de
-- transmissão, e o vínculo com a nota online que ela substituiu.
ALTER TABLE invoice_invoices DROP CONSTRAINT IF EXISTS invoice_invoices_status_check;
ALTER TABLE invoice_invoices ADD CONSTRAINT invoice_invoices_status_check CHECK (status IN
    ('signed', 'authorized', 'denied', 'rejected', 'uncertain', 'not_sent', 'canceled', 'offline'));

-- superseded_by: a nota online que ficou sem resposta aponta para a NFC-e offline que
-- cobriu a mesma venda. Ela nunca é reenviada: se tiver sido autorizada, é cancelada por
-- substituição (110112); se a SEFAZ não a conhece, o número vai para a inutilização.
ALTER TABLE invoice_invoices ADD COLUMN IF NOT EXISTS superseded_by UUID;

CREATE INDEX IF NOT EXISTS invoice_invoices_offline_idx ON invoice_invoices (created_at)
    WHERE status = 'offline' OR superseded_by IS NOT NULL;

ALTER TABLE invoice_events DROP CONSTRAINT IF EXISTS invoice_events_type_check;
ALTER TABLE invoice_events ADD CONSTRAINT invoice_events_type_check CHECK (type IN ('110111', '110110', '110112'));

INSERT INTO schema_migrations (module, filename) VALUES ('invoice', '005_add_nfce_offline.sql');

-- ═══ dfe/001_create_dfe_tables.sql ═══
-- O recebimento de notas: a posição da distribuição de cada emitente (o NSU) e os
-- documentos que chegaram contra o CNPJ dele.
CREATE TABLE IF NOT EXISTS dfe_cursors (
    tenant_id     VARCHAR(64) NOT NULL,
    issuer_ref    UUID        NOT NULL, -- texto opaco ao issuer, sem FK (Art. 2)
    last_nsu      BIGINT      NOT NULL DEFAULT 0,
    max_nsu       BIGINT      NOT NULL DEFAULT 0,
    -- A SEFAZ bloqueia por uma hora quem consulta sem documento novo: a próxima consulta
    -- só sai a partir daqui.
    next_query_at TIMESTAMPTZ NOT NULL DEFAULT '-infinity',
    last_cstat    INTEGER     NOT NULL DEFAULT 0,
    PRIMARY KEY (tenant_id, issuer_ref)
);

CREATE TABLE IF NOT EXISTS dfe_documents (
    id            UUID         PRIMARY KEY,
    tenant_id     VARCHAR(64)  NOT NULL,
    issuer_ref    UUID         NOT NULL,
    nsu           BIGINT       NOT NULL,
    schema        VARCHAR(40)  NOT NULL,
    kind          VARCHAR(16)  NOT NULL CHECK (kind IN ('summary', 'full', 'event_summary', 'event')),
    access_key    VARCHAR(44)  NOT NULL DEFAULT '',
    emitter_doc   VARCHAR(14)  NOT NULL DEFAULT '',
    emitter_name  VARCHAR(120) NOT NULL DEFAULT '',
    total         VARCHAR(20)  NOT NULL DEFAULT '',
    issued_at     VARCHAR(30)  NOT NULL DEFAULT '',
    situation     VARCHAR(2)   NOT NULL DEFAULT '',
    manifestation VARCHAR(6)   NOT NULL DEFAULT '',
    xml           BYTEA        NOT NULL,
    created_at    TIMESTAMPTZ  NOT NULL,
    -- O NSU é único por interessado: a mesma consulta repetida não duplica documento. A
    -- consulta por chave (depois da ciência) traz o NSU original do documento.
    CONSTRAINT dfe_documents_nsu UNIQUE (tenant_id, issuer_ref, nsu, schema)
);

CREATE INDEX IF NOT EXISTS dfe_documents_list_idx ON dfe_documents (tenant_id, issuer_ref, created_at DESC);
CREATE INDEX IF NOT EXISTS dfe_documents_key_idx ON dfe_documents (tenant_id, access_key);

INSERT INTO schema_migrations (module, filename) VALUES ('dfe', '001_create_dfe_tables.sql');

-- ═══ nfse/001_create_nfse_documents.sql ═══
-- As NFS-e (padrão nacional). A DPS assinada e o Id dela são gravados ANTES do envio
-- (Constituição, Art. 6.1): depois de um timeout é pelo Id que se consulta o Sistema
-- Nacional. A NFS-e autorizada não muda nem some; só pode passar a cancelada.
CREATE TABLE IF NOT EXISTS nfse_documents (
    id              UUID         PRIMARY KEY,
    tenant_id       VARCHAR(64)  NOT NULL,
    issuer_ref      UUID         NOT NULL, -- texto opaco ao issuer (Art. 2)
    idempotency_key VARCHAR(80)  NOT NULL,
    request_hash    CHAR(64)     NOT NULL,
    series          INTEGER      NOT NULL,
    number          INTEGER      NOT NULL,
    reservation_ref UUID         NOT NULL,
    environment     VARCHAR(16)  NOT NULL,
    dps_id          CHAR(45)     NOT NULL,
    access_key      VARCHAR(50),
    nfse_number     VARCHAR(15)  NOT NULL DEFAULT '',
    status          VARCHAR(12)  NOT NULL CHECK (status IN ('signed', 'authorized', 'rejected', 'uncertain', 'not_sent', 'canceled')),
    -- O cancelamento por análise fiscal (e101103): a nota segue válida até o município decidir.
    cancel_state    VARCHAR(10)  NOT NULL DEFAULT '' CHECK (cancel_state IN ('', 'analysis', 'denied')),
    error_code      VARCHAR(10)  NOT NULL DEFAULT '',
    message         TEXT         NOT NULL DEFAULT '',
    total           NUMERIC(15,2) NOT NULL,
    signed_xml      BYTEA        NOT NULL,
    nfse_xml        BYTEA,
    xml_hash        CHAR(64),
    created_at      TIMESTAMPTZ  NOT NULL,
    updated_at      TIMESTAMPTZ  NOT NULL,
    CONSTRAINT nfse_documents_idempotency UNIQUE (tenant_id, idempotency_key),
    CONSTRAINT nfse_documents_dps UNIQUE (dps_id)
);

CREATE UNIQUE INDEX IF NOT EXISTS nfse_documents_key ON nfse_documents (access_key) WHERE access_key IS NOT NULL;
CREATE INDEX IF NOT EXISTS nfse_documents_tenant_idx ON nfse_documents (tenant_id, created_at DESC);

CREATE OR REPLACE FUNCTION nfse_protect_authorized() RETURNS trigger AS $$
BEGIN
    IF OLD.status = 'canceled' THEN
        RAISE EXCEPTION 'a NFS-e % está cancelada e não muda', OLD.access_key;
    END IF;
    IF OLD.status = 'authorized' THEN
        IF TG_OP = 'DELETE' THEN
            RAISE EXCEPTION 'a NFS-e % está autorizada e não pode ser apagada', OLD.access_key;
        END IF;
        -- Só o cancelamento e o andamento da análise fiscal mexem numa nota autorizada.
        IF NEW.status NOT IN ('authorized', 'canceled')
            OR NEW.access_key IS DISTINCT FROM OLD.access_key
            OR NEW.nfse_number IS DISTINCT FROM OLD.nfse_number
            OR NEW.nfse_xml IS DISTINCT FROM OLD.nfse_xml
            OR NEW.xml_hash IS DISTINCT FROM OLD.xml_hash
            OR NEW.signed_xml IS DISTINCT FROM OLD.signed_xml THEN
            RAISE EXCEPTION 'a NFS-e % está autorizada e não muda', OLD.access_key;
        END IF;
    END IF;
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS nfse_protect_authorized ON nfse_documents;
CREATE TRIGGER nfse_protect_authorized BEFORE UPDATE OR DELETE ON nfse_documents
    FOR EACH ROW EXECUTE FUNCTION nfse_protect_authorized();

INSERT INTO schema_migrations (module, filename) VALUES ('nfse', '001_create_nfse_documents.sql');

-- ═══ nfse/002_create_nfse_events.sql ═══
-- Os eventos da NFS-e: cancelamento (e101101) e pedido de análise fiscal (e101103). Uma
-- linha por nota e tipo: a tentativa recusada é refeita na mesma linha; o evento registrado
-- não muda nem some. O pedido assinado é gravado ANTES do envio (Constituição, Art. 6.1).
CREATE TABLE IF NOT EXISTS nfse_events (
    id            UUID         PRIMARY KEY,
    tenant_id     VARCHAR(64)  NOT NULL,
    document_id   UUID         NOT NULL REFERENCES nfse_documents (id),
    kind          CHAR(6)      NOT NULL CHECK (kind IN ('101101', '101103')),
    reason        SMALLINT     NOT NULL CHECK (reason IN (1, 2, 9)),
    justification TEXT         NOT NULL,
    status        VARCHAR(12)  NOT NULL CHECK (status IN ('signed', 'registered', 'rejected', 'uncertain', 'not_sent')),
    error_code    VARCHAR(10)  NOT NULL DEFAULT '',
    message       TEXT         NOT NULL DEFAULT '',
    signed_xml    BYTEA        NOT NULL,
    event_xml     BYTEA,
    created_at    TIMESTAMPTZ  NOT NULL,
    updated_at    TIMESTAMPTZ  NOT NULL,
    CONSTRAINT nfse_events_one_per_kind UNIQUE (document_id, kind)
);

CREATE INDEX IF NOT EXISTS nfse_events_pending_idx ON nfse_events (updated_at) WHERE status = 'uncertain';

CREATE OR REPLACE FUNCTION nfse_protect_event() RETURNS trigger AS $$
BEGIN
    IF OLD.status = 'registered' THEN
        RAISE EXCEPTION 'o evento % da NFS-e já foi registrado e não muda', OLD.kind;
    END IF;
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS nfse_protect_event ON nfse_events;
CREATE TRIGGER nfse_protect_event BEFORE UPDATE OR DELETE ON nfse_events
    FOR EACH ROW EXECUTE FUNCTION nfse_protect_event();

INSERT INTO schema_migrations (module, filename) VALUES ('nfse', '002_create_nfse_events.sql');

COMMIT;
