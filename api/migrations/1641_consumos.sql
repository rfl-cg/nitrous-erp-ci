-- +goose Up
CREATE TABLE limite_consumos (
 tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
 usuario_id uuid NOT NULL REFERENCES users(id),
 chave text NOT NULL,
 periodo date NOT NULL,
 consumido numeric(20,2) NOT NULL DEFAULT 0,
 aprovado_extra numeric(20,2) NOT NULL DEFAULT 0,
 PRIMARY KEY (tenant_id,usuario_id,chave,periodo)
);
CREATE TABLE limite_consumo_eventos (
 tenant_id uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
 usuario_id uuid NOT NULL REFERENCES users(id),
 chave text NOT NULL,
 periodo date NOT NULL,
 pedido_id uuid NOT NULL REFERENCES pedidos(id),
 valor numeric(20,2) NOT NULL CHECK(valor>=0),
 extra numeric(20,2) NOT NULL CHECK(extra BETWEEN 0 AND valor),
 PRIMARY KEY (tenant_id,pedido_id,chave)
);
CREATE INDEX limite_eventos_saldo ON limite_consumo_eventos(tenant_id,usuario_id,chave,periodo);
ALTER TABLE limite_consumos ENABLE ROW LEVEL SECURITY;
ALTER TABLE limite_consumos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON limite_consumos USING (tenant_id=app_tenant()) WITH CHECK (tenant_id=app_tenant());
ALTER TABLE limite_consumo_eventos ENABLE ROW LEVEL SECURITY;
ALTER TABLE limite_consumo_eventos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON limite_consumo_eventos USING (tenant_id=app_tenant()) WITH CHECK (tenant_id=app_tenant());
GRANT SELECT,INSERT,UPDATE ON limite_consumos,limite_consumo_eventos TO nitrous_app;

-- Uma chamada por chave. O pedido já está travado pelo service. O UPSERT serializa
-- pedidos diferentes da mesma pessoa. A aplicação decide a faixa e reverte a
-- transação inteira se o saldo devolvido ultrapassar o teto.
-- +goose StatementBegin
CREATE FUNCTION app_consumir_limite(u uuid,k text,d date,p uuid,v numeric,livre numeric,liberado boolean)
RETURNS TABLE(total numeric,delta numeric,exigido numeric) LANGUAGE plpgsql AS $$
DECLARE anterior limite_consumo_eventos%ROWTYPE; adicional numeric; liberacao numeric;
BEGIN
 SELECT * INTO anterior FROM limite_consumo_eventos WHERE pedido_id=p AND chave=k FOR UPDATE;
 -- A pessoa e o período da reserva só valem enquanto ela guarda saldo. Venda
 -- estornada (cancelada ou de volta a orçamento) que volta a valer conta hoje.
 IF FOUND AND anterior.valor>0 THEN
   u:=anterior.usuario_id;
   d:=anterior.periodo;
 ELSIF v=0 THEN
   RETURN;
 END IF;
 delta:=v-coalesce(anterior.valor,0);
 IF delta=0 THEN RETURN; END IF;
 INSERT INTO limite_consumos AS c(usuario_id,chave,periodo,consumido)
 VALUES(u,k,d,delta)
 ON CONFLICT(tenant_id,usuario_id,chave,periodo) DO UPDATE SET consumido=c.consumido+excluded.consumido
 RETURNING c.consumido,c.aprovado_extra INTO total,adicional;
 exigido:=total-adicional;
 liberacao:=coalesce(anterior.extra,0);
 IF delta<0 THEN
   liberacao:=greatest(0,liberacao+delta);
 ELSIF liberado AND livre IS NOT NULL THEN
   liberacao:=liberacao+least(delta,greatest(0,exigido-livre));
 END IF;
 IF liberacao<>coalesce(anterior.extra,0) THEN
   UPDATE limite_consumos SET aprovado_extra=adicional+liberacao-coalesce(anterior.extra,0)
   WHERE usuario_id=u AND chave=k AND periodo=d;
 END IF;
 INSERT INTO limite_consumo_eventos(usuario_id,chave,periodo,pedido_id,valor,extra) VALUES(u,k,d,p,v,liberacao)
 ON CONFLICT(tenant_id,pedido_id,chave) DO UPDATE SET usuario_id=excluded.usuario_id,periodo=excluded.periodo,valor=excluded.valor,extra=excluded.extra;
 RETURN NEXT;
END $$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_consumir_limite(uuid,text,date,uuid,numeric,numeric,boolean) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_consumir_limite(uuid,text,date,uuid,numeric,numeric,boolean) TO nitrous_app;
-- +goose StatementBegin
CREATE FUNCTION app_empresas_consumos(agora timestamptz) RETURNS TABLE(tenant_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path=public,pg_temp AS $$
 SELECT DISTINCT c.tenant_id FROM limite_consumos c WHERE c.periodo<=agora::date
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_empresas_consumos(timestamptz) FROM PUBLIC;
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname='nitrous_sys') THEN
   GRANT EXECUTE ON FUNCTION app_empresas_consumos(timestamptz) TO nitrous_sys;
 END IF;
END $$;
-- +goose StatementEnd
SELECT app_fk_tenant();

-- +goose Down
DROP FUNCTION app_empresas_consumos(timestamptz);
DROP FUNCTION app_consumir_limite(uuid,text,date,uuid,numeric,numeric,boolean);
DROP TABLE limite_consumo_eventos,limite_consumos;
