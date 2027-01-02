-- +goose Up
-- CON-69D: o pedido de plano feito no cadastro é apagado junto com a empresa. NOT VALID não relê (nem apaga) o que já está gravado;
-- a cascata e a conferência das gravações novas valem do mesmo jeito.
SET LOCAL lock_timeout = '10s';
ALTER TABLE plataforma_assinatura_pedidos
  ADD CONSTRAINT plataforma_assinatura_pedidos_empresa_fkey FOREIGN KEY (empresa_id) REFERENCES tenants (id) ON DELETE CASCADE NOT VALID;
SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE plataforma_assinatura_pedidos DROP CONSTRAINT plataforma_assinatura_pedidos_empresa_fkey;
