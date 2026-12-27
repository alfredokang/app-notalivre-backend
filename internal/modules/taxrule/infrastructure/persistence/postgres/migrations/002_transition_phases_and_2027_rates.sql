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
