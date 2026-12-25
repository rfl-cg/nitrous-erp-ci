-- CON-08: o mapa entre a agenda do Nitrous e o Google Agenda de cada pessoa.
--   saida:   uma linha por (vínculo, item, ocorrência) já criada no Google. É o que impede evento duplicado a cada sincronização e diz o que
--            mudar ou apagar quando o item muda. «hash» é o conteúdo enviado: igual, não chama o Google de novo.
--   ocupado: o que a pessoa marcou no Google, só o horário (sem título, convidados ou descrição: o Google nem os devolve na consulta de
--            livre/ocupado). A Agenda mostra estas linhas como «Ocupado» (camada «google»); cada sincronização troca as da janela.
-- +goose Up
CREATE TABLE google_agenda_eventos (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  vinculo_id      uuid NOT NULL REFERENCES google_vinculos(id) ON DELETE CASCADE,
  sentido         text NOT NULL CHECK (sentido IN ('saida', 'ocupado')),
  item_id         uuid REFERENCES agenda_itens(id) ON DELETE CASCADE,   -- só em «saida»
  ocorrencia      timestamptz,                                          -- só em «saida»: início da ocorrência (a série vai ocorrência a ocorrência)
  google_evento_id text NOT NULL DEFAULT '' CHECK (length(google_evento_id) <= 300),
  hash            text NOT NULL DEFAULT '' CHECK (length(hash) <= 64),
  inicio          timestamptz NOT NULL,
  fim             timestamptz NOT NULL,
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  CHECK (fim >= inicio),
  CHECK ((sentido = 'saida' AND item_id IS NOT NULL AND ocorrencia IS NOT NULL) OR (sentido = 'ocupado' AND item_id IS NULL))
);
CREATE UNIQUE INDEX google_agenda_eventos_saida_uq ON google_agenda_eventos (vinculo_id, item_id, ocorrencia) WHERE sentido = 'saida';
CREATE INDEX google_agenda_eventos_vinculo_idx ON google_agenda_eventos (tenant_id, vinculo_id, sentido, inicio);
CREATE INDEX google_agenda_eventos_item_idx ON google_agenda_eventos (tenant_id, item_id);
ALTER TABLE google_agenda_eventos ENABLE ROW LEVEL SECURITY;
ALTER TABLE google_agenda_eventos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON google_agenda_eventos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE google_agenda_eventos;
