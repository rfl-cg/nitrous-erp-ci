-- +goose Up
ALTER TABLE pessoas
  ADD COLUMN promo_email_consentimento boolean NOT NULL DEFAULT false,
  ADD COLUMN promo_email_origem text,
  ADD COLUMN promo_email_em timestamptz,
  ADD COLUMN promo_email_por uuid,
  ADD COLUMN promo_email_revisao bigint NOT NULL DEFAULT 0;

CREATE TABLE cliente_consentimentos (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  cliente_id uuid NOT NULL REFERENCES pessoas(id),
  canal text NOT NULL DEFAULT 'email' CHECK (canal = 'email'),
  acao text NOT NULL CHECK (acao IN ('concedido','revogado')),
  origem text NOT NULL,
  detalhe text NOT NULL DEFAULT '',
  usuario_id uuid,
  ip inet,
  user_agent text NOT NULL DEFAULT '',
  criado_em timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX cliente_consentimentos_cliente_idx ON cliente_consentimentos (tenant_id, cliente_id, criado_em DESC);
ALTER TABLE cliente_consentimentos ENABLE ROW LEVEL SECURITY;
ALTER TABLE cliente_consentimentos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON cliente_consentimentos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
REVOKE UPDATE, DELETE, TRUNCATE ON cliente_consentimentos FROM nitrous_app;

CREATE TABLE mk_bloqueios (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  email_normalizado text NOT NULL,
  motivo text NOT NULL CHECK (motivo IN ('descadastro','devolvido','spam','pedido','manual')),
  cliente_id uuid REFERENCES pessoas(id) ON DELETE SET NULL,
  criado_em timestamptz NOT NULL DEFAULT now(),
  criado_por uuid,
  UNIQUE (tenant_id, email_normalizado)
);
ALTER TABLE mk_bloqueios ENABLE ROW LEVEL SECURITY;
ALTER TABLE mk_bloqueios FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON mk_bloqueios USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- +goose StatementBegin
CREATE FUNCTION mk_revogar_ao_mudar_cliente() RETURNS trigger LANGUAGE plpgsql AS $$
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
CREATE TRIGGER mk_revogar_ao_mudar_cliente BEFORE UPDATE OF email, deleted_at ON pessoas
FOR EACH ROW EXECUTE FUNCTION mk_revogar_ao_mudar_cliente();

SELECT app_fk_tenant();

-- +goose Down
DROP TRIGGER mk_revogar_ao_mudar_cliente ON pessoas;
DROP FUNCTION mk_revogar_ao_mudar_cliente();
DROP TABLE mk_bloqueios, cliente_consentimentos;
ALTER TABLE pessoas DROP COLUMN promo_email_consentimento, DROP COLUMN promo_email_origem,
  DROP COLUMN promo_email_em, DROP COLUMN promo_email_por, DROP COLUMN promo_email_revisao;
