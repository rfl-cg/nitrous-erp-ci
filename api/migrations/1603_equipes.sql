-- +goose Up
-- PERM-04 (Permissões v2, docs/modulos/permissoes-v2.md §5.3 e §8): equipes em árvore, integrantes (membro ou supervisor) e a tabela de
-- fechamento que responde «quem está debaixo de quem» sem recursão. O número é 1603 (a especificação diz 0603: a faixa 06xx da v2 foi
-- deslocada para 16xx no porte para o lote 39). Nada muda de comportamento: nenhuma regra de acesso lê estas tabelas ainda (PERM-05).

CREATE TABLE equipes (
  id         uuid PRIMARY KEY,
  tenant_id  uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  nome       text NOT NULL CHECK (char_length(btrim(nome)) BETWEEN 2 AND 80),
  loja_id    uuid REFERENCES lojas(id),
  pai_id     uuid REFERENCES equipes(id),
  ativa      boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CHECK (pai_id IS NULL OR pai_id <> id)
);
-- Dois nomes iguais na mesma empresa confundem quem escolhe a equipe: a unicidade ignora maiúsculas.
CREATE UNIQUE INDEX equipes_nome_uq ON equipes (tenant_id, lower(btrim(nome)));
CREATE INDEX equipes_pai_idx ON equipes (tenant_id, pai_id);
CREATE INDEX equipes_loja_idx ON equipes (tenant_id, loja_id) WHERE loja_id IS NOT NULL;
CREATE TRIGGER equipes_updated_at BEFORE UPDATE ON equipes FOR EACH ROW
  WHEN ((to_jsonb(OLD) - 'updated_at') IS DISTINCT FROM (to_jsonb(NEW) - 'updated_at')) EXECUTE FUNCTION app_avanca_versao_edicao();

-- Quem está na equipe e com que papel. Uma pessoa pode ser membro e supervisora da mesma equipe (duas linhas) e estar em várias equipes.
CREATE TABLE equipe_membros (
  tenant_id  uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  equipe_id  uuid NOT NULL REFERENCES equipes(id) ON DELETE CASCADE,
  usuario_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  papel      text NOT NULL CHECK (papel IN ('membro', 'supervisor')),
  desde      date,
  ate        date,
  PRIMARY KEY (equipe_id, usuario_id, papel),
  CHECK (desde IS NULL OR ate IS NULL OR desde <= ate)
);
-- «Em que equipes esta pessoa está» (sujeito do motor de acesso) e «quem é supervisor» (equipes geridas).
CREATE INDEX equipe_membros_usuario_idx ON equipe_membros (tenant_id, usuario_id);
CREATE INDEX equipe_membros_supervisor_idx ON equipe_membros (tenant_id, equipe_id) WHERE papel = 'supervisor';

-- Fechamento: uma linha para cada par (ancestral, descendente), inclusive a equipe com ela mesma (profundidade 0).
-- Mantido só pelos gatilhos abaixo; o service nunca escreve aqui.
CREATE TABLE equipes_fecho (
  tenant_id      uuid NOT NULL DEFAULT app_tenant() REFERENCES tenants(id),
  ancestral_id   uuid NOT NULL REFERENCES equipes(id) ON DELETE CASCADE,
  descendente_id uuid NOT NULL REFERENCES equipes(id) ON DELETE CASCADE,
  profundidade   int NOT NULL CHECK (profundidade >= 0),
  PRIMARY KEY (ancestral_id, descendente_id)
);
CREATE INDEX equipes_fecho_desc_idx ON equipes_fecho (tenant_id, descendente_id);

ALTER TABLE equipes ENABLE ROW LEVEL SECURITY;
ALTER TABLE equipes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON equipes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
ALTER TABLE equipe_membros ENABLE ROW LEVEL SECURITY;
ALTER TABLE equipe_membros FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON equipe_membros USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
ALTER TABLE equipes_fecho ENABLE ROW LEVEL SECURITY;
ALTER TABLE equipes_fecho FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON equipes_fecho USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

-- Antes de gravar: recusa o ciclo (a equipe virar filha dela mesma ou de uma descendente). A trava por empresa serializa as mudanças
-- da árvore: duas movidas simultâneas (A sob B e B sob A) não passam juntas por olharem um fechamento antigo.
-- O erro leva o SQLSTATE próprio NE001 (db.PGEquipeCiclo), que o service troca por uma mensagem de campo.
-- +goose StatementBegin
CREATE FUNCTION app_equipes_ciclo() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  -- A trava vale também para quem vai ao primeiro nível: o fechamento (gatilho abaixo) só fica certo se nenhuma outra mudança da árvore
  -- da empresa correr junto, e uma subida ao topo concorrente a uma descida para dentro dela deixaria linhas velhas.
  PERFORM pg_advisory_xact_lock(hashtextextended('equipes_fecho:' || NEW.tenant_id::text, 0));
  IF NEW.pai_id IS NULL THEN RETURN NEW; END IF;
  IF NEW.pai_id = NEW.id
     OR (TG_OP = 'UPDATE' AND EXISTS (SELECT 1 FROM equipes_fecho WHERE ancestral_id = NEW.id AND descendente_id = NEW.pai_id)) THEN
    RAISE EXCEPTION 'equipe_ciclo' USING ERRCODE = 'NE001';
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER equipes_ciclo BEFORE INSERT OR UPDATE OF pai_id ON equipes
  FOR EACH ROW EXECUTE FUNCTION app_equipes_ciclo();

-- Depois de gravar: equipe nova entra no fechamento (ela mesma e todas as ancestrais do pai); equipe que trocou de pai leva a subárvore
-- junto: sai das ancestrais antigas e entra nas novas, somando as profundidades.
-- +goose StatementBegin
CREATE FUNCTION app_equipes_fecho() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'INSERT' THEN
    INSERT INTO equipes_fecho (tenant_id, ancestral_id, descendente_id, profundidade) VALUES (NEW.tenant_id, NEW.id, NEW.id, 0);
    IF NEW.pai_id IS NOT NULL THEN
      INSERT INTO equipes_fecho (tenant_id, ancestral_id, descendente_id, profundidade)
        SELECT NEW.tenant_id, ancestral_id, NEW.id, profundidade + 1 FROM equipes_fecho WHERE descendente_id = NEW.pai_id;
    END IF;
    RETURN NULL;
  END IF;
  -- UPDATE OF pai_id (o gatilho só dispara quando o pai mudou)
  DELETE FROM equipes_fecho
   WHERE descendente_id IN (SELECT descendente_id FROM equipes_fecho WHERE ancestral_id = NEW.id)
     AND ancestral_id IN (SELECT ancestral_id FROM equipes_fecho WHERE descendente_id = NEW.id AND ancestral_id <> NEW.id);
  IF NEW.pai_id IS NOT NULL THEN
    INSERT INTO equipes_fecho (tenant_id, ancestral_id, descendente_id, profundidade)
      SELECT NEW.tenant_id, sup.ancestral_id, sub.descendente_id, sup.profundidade + sub.profundidade + 1
        FROM equipes_fecho sup CROSS JOIN equipes_fecho sub
       WHERE sup.descendente_id = NEW.pai_id AND sub.ancestral_id = NEW.id;
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER equipes_fecho_nova AFTER INSERT ON equipes FOR EACH ROW EXECUTE FUNCTION app_equipes_fecho();
CREATE TRIGGER equipes_fecho_move AFTER UPDATE OF pai_id ON equipes
  FOR EACH ROW WHEN (OLD.pai_id IS DISTINCT FROM NEW.pai_id) EXECUTE FUNCTION app_equipes_fecho();

-- Quem as equipes alcançam faz parte da política da empresa (§5.3, §8.1): árvore, ativação e integrantes sobem a versão para o cache
-- do motor de acesso (1600) refazer a política crua de todo supervisor afetado. Mudar só o nome ou a loja não muda o alcance.
CREATE TRIGGER equipes_politica AFTER INSERT OR DELETE ON equipes FOR EACH ROW EXECUTE FUNCTION app_politica_sobe();
CREATE TRIGGER equipes_politica_muda AFTER UPDATE OF pai_id, ativa ON equipes
  FOR EACH ROW WHEN (OLD.pai_id IS DISTINCT FROM NEW.pai_id OR OLD.ativa IS DISTINCT FROM NEW.ativa) EXECUTE FUNCTION app_politica_sobe();
CREATE TRIGGER equipe_membros_politica AFTER INSERT OR DELETE OR UPDATE ON equipe_membros FOR EACH ROW EXECUTE FUNCTION app_politica_sobe();

-- Fecho para equipe que já existisse não há (tabelas novas); a regra do 0006 cria as FKs compostas (tenant_id, coluna).
SELECT app_fk_tenant();

-- +goose Down
DROP TRIGGER equipe_membros_politica ON equipe_membros;
DROP TRIGGER equipes_politica_muda ON equipes;
DROP TRIGGER equipes_politica ON equipes;
DROP TRIGGER equipes_fecho_move ON equipes;
DROP TRIGGER equipes_fecho_nova ON equipes;
DROP FUNCTION app_equipes_fecho();
DROP TRIGGER equipes_ciclo ON equipes;
DROP FUNCTION app_equipes_ciclo();
DROP TABLE equipes_fecho;
DROP TABLE equipe_membros;
DROP TABLE equipes;
