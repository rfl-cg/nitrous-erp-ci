-- +goose Up
ALTER TABLE mk_bloqueios ADD COLUMN motivo_descadastro text;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION mk_revogar_ao_mudar_cliente() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.papel <> 'cliente' OR (
    lower(btrim(NEW.email)) IS NOT DISTINCT FROM lower(btrim(OLD.email))
    AND NEW.deleted_at IS NOT DISTINCT FROM OLD.deleted_at
  ) THEN RETURN NEW; END IF;
  IF OLD.promo_email_consentimento THEN
    INSERT INTO cliente_consentimentos (tenant_id, cliente_id, acao, origem, detalhe)
    VALUES (OLD.tenant_id, OLD.id, 'revogado', 'cadastro', 'Alteração do e-mail ou exclusão do cliente.');
  END IF;
  IF NEW.deleted_at IS NOT NULL AND coalesce(btrim(OLD.email),'') <> '' THEN
    INSERT INTO mk_bloqueios (tenant_id, email_normalizado, motivo)
    VALUES (OLD.tenant_id, lower(btrim(OLD.email)), 'pedido')
    ON CONFLICT (tenant_id, email_normalizado) DO UPDATE SET motivo = 'pedido', cliente_id = NULL;
  END IF;
  NEW.promo_email_consentimento := false;
  IF OLD.promo_email_consentimento THEN
    NEW.promo_email_origem := 'cadastro';
    NEW.promo_email_em := now();
    NEW.promo_email_por := NULL;
  END IF;
  NEW.promo_email_revisao := OLD.promo_email_revisao + 1;
  RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- +goose Down
ALTER TABLE mk_bloqueios DROP COLUMN motivo_descadastro;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION mk_revogar_ao_mudar_cliente() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.papel <> 'cliente' OR (
    lower(btrim(NEW.email)) IS NOT DISTINCT FROM lower(btrim(OLD.email))
    AND NEW.deleted_at IS NOT DISTINCT FROM OLD.deleted_at
  ) THEN RETURN NEW; END IF;
  IF OLD.promo_email_consentimento THEN
    INSERT INTO cliente_consentimentos (tenant_id, cliente_id, acao, origem, detalhe)
    VALUES (OLD.tenant_id, OLD.id, 'revogado', 'cadastro', 'Alteração do e-mail ou exclusão do cliente.');
  END IF;
  IF NEW.deleted_at IS NOT NULL AND coalesce(btrim(OLD.email),'') <> '' THEN
    INSERT INTO mk_bloqueios (tenant_id, email_normalizado, motivo)
    VALUES (OLD.tenant_id, lower(btrim(OLD.email)), 'pedido')
    ON CONFLICT (tenant_id, email_normalizado) DO UPDATE SET motivo = 'pedido', cliente_id = NULL;
  END IF;
  NEW.promo_email_consentimento := false;
  NEW.promo_email_origem := 'cadastro';
  NEW.promo_email_em := now();
  NEW.promo_email_por := NULL;
  NEW.promo_email_revisao := OLD.promo_email_revisao + 1;
  RETURN NEW;
END;
$$;
-- +goose StatementEnd
