-- +goose Up
ALTER TABLE canais_venda ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE motivos_perda ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE formas_pagamento ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();

CREATE TRIGGER canais_venda_updated_at BEFORE UPDATE ON canais_venda FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();
CREATE TRIGGER motivos_perda_updated_at BEFORE UPDATE ON motivos_perda FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();
CREATE TRIGGER formas_pagamento_updated_at BEFORE UPDATE ON formas_pagamento FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();
CREATE TRIGGER modelos_mensagem_updated_at BEFORE UPDATE ON modelos_mensagem FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();
CREATE TRIGGER metas_venda_updated_at BEFORE UPDATE ON metas_venda FOR EACH ROW EXECUTE FUNCTION app_avanca_versao_edicao();

CREATE TRIGGER pedidos_updated_at BEFORE UPDATE ON pedidos FOR EACH ROW
  WHEN (OLD.* IS DISTINCT FROM NEW.*) EXECUTE FUNCTION app_avanca_versao_edicao();

-- +goose Down
DROP TRIGGER pedidos_updated_at ON pedidos;
DROP TRIGGER metas_venda_updated_at ON metas_venda;
DROP TRIGGER modelos_mensagem_updated_at ON modelos_mensagem;
DROP TRIGGER formas_pagamento_updated_at ON formas_pagamento;
DROP TRIGGER motivos_perda_updated_at ON motivos_perda;
DROP TRIGGER canais_venda_updated_at ON canais_venda;

ALTER TABLE formas_pagamento DROP COLUMN updated_at;
ALTER TABLE motivos_perda DROP COLUMN updated_at;
ALTER TABLE canais_venda DROP COLUMN updated_at;
