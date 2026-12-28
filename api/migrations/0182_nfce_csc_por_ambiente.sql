-- +goose Up
ALTER TABLE fiscal_lojas
  ADD COLUMN nfce_id_token_homologacao text NOT NULL DEFAULT '',
  ADD COLUMN nfce_id_token_producao text NOT NULL DEFAULT '',
  ADD COLUMN nfce_csc_cifrado_homologacao bytea,
  ADD COLUMN nfce_csc_cifrado_producao bytea;

UPDATE fiscal_lojas
SET nfce_id_token_homologacao = nfce_id_token,
    nfce_id_token_producao = nfce_id_token,
    nfce_csc_cifrado_homologacao = nfce_csc_cifrado,
    nfce_csc_cifrado_producao = nfce_csc_cifrado;

-- O binário anterior continua atendendo durante a troca de contêiner e no rollback.
-- Os campos antigos refletem a credencial ativa. Gravações antigas alteram só esse ambiente.
-- +goose StatementBegin
CREATE FUNCTION fiscal_sincronizar_csc_ativo() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.nfce_ambiente = 1 THEN
    IF NEW.nfce_id_token IS DISTINCT FROM OLD.nfce_id_token THEN
      NEW.nfce_id_token_producao := NEW.nfce_id_token;
    END IF;
    IF NEW.nfce_csc_cifrado IS DISTINCT FROM OLD.nfce_csc_cifrado THEN
      NEW.nfce_csc_cifrado_producao := NEW.nfce_csc_cifrado;
    END IF;
    NEW.nfce_id_token := NEW.nfce_id_token_producao;
    NEW.nfce_csc_cifrado := NEW.nfce_csc_cifrado_producao;
  ELSE
    IF NEW.nfce_id_token IS DISTINCT FROM OLD.nfce_id_token THEN
      NEW.nfce_id_token_homologacao := NEW.nfce_id_token;
    END IF;
    IF NEW.nfce_csc_cifrado IS DISTINCT FROM OLD.nfce_csc_cifrado THEN
      NEW.nfce_csc_cifrado_homologacao := NEW.nfce_csc_cifrado;
    END IF;
    NEW.nfce_id_token := NEW.nfce_id_token_homologacao;
    NEW.nfce_csc_cifrado := NEW.nfce_csc_cifrado_homologacao;
  END IF;
  RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER fiscal_csc_ativo
BEFORE UPDATE OF nfce_ambiente, nfce_id_token, nfce_csc_cifrado, nfce_id_token_homologacao,
  nfce_id_token_producao, nfce_csc_cifrado_homologacao, nfce_csc_cifrado_producao
ON fiscal_lojas FOR EACH ROW EXECUTE FUNCTION fiscal_sincronizar_csc_ativo();

-- +goose Down
DROP TRIGGER fiscal_csc_ativo ON fiscal_lojas;
DROP FUNCTION fiscal_sincronizar_csc_ativo();
ALTER TABLE fiscal_lojas
  DROP COLUMN nfce_id_token_homologacao,
  DROP COLUMN nfce_id_token_producao,
  DROP COLUMN nfce_csc_cifrado_homologacao,
  DROP COLUMN nfce_csc_cifrado_producao;
