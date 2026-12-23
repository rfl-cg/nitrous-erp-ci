-- AG-08 (agenda da equipe): quem participa de um item da agenda de outra pessoa. «participante» é o convidado de um compromisso;
-- «atribuido» é quem recebeu uma tarefa (ou retorno). O dono continua em agenda_itens.dono_id; a linha «dono» existe só para aceitar o papel
-- na lista da API. A resposta vale para a série inteira (não por ocorrência). Nada sai da empresa: só o sino avisa.
-- +goose Up
CREATE TABLE agenda_participantes (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  item_id        uuid NOT NULL REFERENCES agenda_itens(id) ON DELETE CASCADE,
  user_id        uuid NOT NULL REFERENCES users(id),
  papel          text NOT NULL CHECK (papel IN ('dono', 'participante', 'atribuido')),
  resposta       text NOT NULL DEFAULT 'pendente' CHECK (resposta IN ('pendente', 'aceito', 'recusado')),
  respondido_em  timestamptz,
  convidado_por  uuid REFERENCES users(id),
  created_at     timestamptz NOT NULL DEFAULT now(),
  UNIQUE (item_id, user_id)
);
CREATE INDEX agenda_participantes_user_idx ON agenda_participantes (tenant_id, user_id, item_id);
ALTER TABLE agenda_participantes ENABLE ROW LEVEL SECURITY;
ALTER TABLE agenda_participantes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON agenda_participantes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE agenda_participantes;
