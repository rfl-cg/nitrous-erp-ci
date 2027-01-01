-- AG-07 (recorrência da Agenda): o item próprio ganha a regra de repetição (subconjunto de RRULE, veja api/internal/agenda/recorrencia.go) e a
-- série ganha exceções por ocorrência («só esta»: cancelada ou alterada, ou concluída). As ocorrências NÃO são gravadas: a consulta as expande por intervalo.
-- O lembrete passa a saber de qual ocorrência é (a série mantém só o aviso da próxima ocorrência; o agendador agenda a seguinte depois de avisar).
-- +goose Up
ALTER TABLE agenda_itens ADD COLUMN rrule text NOT NULL DEFAULT '' CHECK (length(rrule) <= 200);
CREATE INDEX agenda_itens_serie_idx ON agenda_itens (tenant_id, inicio) WHERE rrule <> '' AND deleted_at IS NULL;
ALTER TABLE agenda_lembretes ADD COLUMN ocorrencia timestamptz; -- início da ocorrência avisada; nulo: item sem repetição (vale agenda_itens.inicio)

CREATE TABLE agenda_excecoes (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  item_id       uuid NOT NULL REFERENCES agenda_itens(id) ON DELETE CASCADE,
  ocorrencia    date NOT NULL,                     -- o dia de Brasília em que a regra gera a ocorrência (a original, mesmo que ela tenha sido movida)
  acao          text NOT NULL CHECK (acao IN ('cancelada', 'alterada')),
  inicio        timestamptz,                       -- alterada: novo início (nulo: o da regra)
  fim           timestamptz,
  titulo        text CHECK (titulo IS NULL OR length(titulo) BETWEEN 1 AND 160),
  concluido_em  timestamptz,                       -- tarefa ou retorno recorrente: conclui só esta ocorrência
  resultado     text NOT NULL DEFAULT '' CHECK (length(resultado) <= 500), -- resultado do retorno concluído (igual a agenda_itens.resultado)
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (item_id, ocorrencia)
);
CREATE INDEX agenda_excecoes_item_idx ON agenda_excecoes (tenant_id, item_id, ocorrencia);
ALTER TABLE agenda_excecoes ENABLE ROW LEVEL SECURITY;
ALTER TABLE agenda_excecoes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON agenda_excecoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE agenda_excecoes;
ALTER TABLE agenda_lembretes DROP COLUMN ocorrencia;
DROP INDEX IF EXISTS agenda_itens_serie_idx;
ALTER TABLE agenda_itens DROP COLUMN rrule;
