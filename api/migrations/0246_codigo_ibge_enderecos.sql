-- +goose Up
-- IBGE-01 · código IBGE (cMun) guardado em cada endereço de cliente, fornecedor e transportadora, e preenchido para os endereços que já existem.
-- Idempotente (o teste repete este arquivo). Só preenche quando cidade + UF casam com um único município (sem acento nem caixa);
-- o que não casa ou é ambíguo fica vazio e o app pede a escolha na tela.
ALTER TABLE pessoa_enderecos ADD COLUMN IF NOT EXISTS codigo_ibge text CHECK (codigo_ibge IS NULL OR codigo_ibge ~ '^[0-9]{7}$');

UPDATE pessoa_enderecos e SET codigo_ibge = m.codigo
FROM municipios_ibge m
WHERE e.codigo_ibge IS NULL AND e.cidade IS NOT NULL AND e.uf IS NOT NULL
  AND m.uf = upper(btrim(e.uf)) AND m.nome_norm = app_norm_texto(e.cidade)
  AND (SELECT count(*) FROM municipios_ibge x WHERE x.uf = m.uf AND x.nome_norm = m.nome_norm) = 1;

-- Lojas: o cadastro fiscal que já tem cidade e UF mas ficou sem o código IBGE.
UPDATE fiscal_lojas f SET codigo_municipio = m.codigo
FROM municipios_ibge m
WHERE coalesce(f.codigo_municipio, '') = '' AND f.cidade <> '' AND f.uf <> ''
  AND m.uf = upper(btrim(f.uf)) AND m.nome_norm = app_norm_texto(f.cidade)
  AND (SELECT count(*) FROM municipios_ibge x WHERE x.uf = m.uf AND x.nome_norm = m.nome_norm) = 1;

-- +goose Down
ALTER TABLE pessoa_enderecos DROP COLUMN codigo_ibge;
