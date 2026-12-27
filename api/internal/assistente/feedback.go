package assistente

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/iagasto"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
)

// IA-V2-08: joinha por resposta. O voto é de quem conversou; o resumo da empresa (por ferramenta) não leva o texto das conversas.

const diasResumoJoinha = 30

// IAVotoInput é o voto numa resposta. «nenhum» retira o voto.
type IAVotoInput struct {
	Voto   string `json:"voto" enum:"positivo,negativo,nenhum"`
	Motivo string `json:"motivo,omitempty" required:"false" maxLength:"300" doc:"Por que a resposta não ajudou (opcional)"`
}

// IAVoto é o voto da pessoa numa resposta.
type IAVoto struct {
	MensagemID uuid.UUID `json:"mensagem_id"`
	Voto       string    `json:"voto" enum:"positivo,negativo,nenhum"`
	Motivo     string    `json:"motivo"`
}

// IAJoinhaFerramenta é o resumo de uma ferramenta; «» (sem ferramenta) agrupa as respostas dadas sem consultar nada.
type IAJoinhaFerramenta struct {
	Ferramenta string `json:"ferramenta"`
	Positivos  int    `json:"positivos"`
	Negativos  int    `json:"negativos"`
}

// IAJoinhaResumo é o resumo dos votos da empresa nos últimos 30 dias.
type IAJoinhaResumo struct {
	Dias          int                  `json:"dias"`
	Positivos     int                  `json:"positivos"`
	Negativos     int                  `json:"negativos"`
	PorFerramenta []IAJoinhaFerramenta `json:"por_ferramenta"`
}

// IAJoinhaLinha é um voto para o conjunto de avaliação (IA-V2-10): sem o texto da conversa, que é de cada pessoa.
type IAJoinhaLinha struct {
	Dia         string   `json:"dia"`
	Voto        string   `json:"voto" enum:"positivo,negativo"`
	Motivo      string   `json:"motivo"`
	Ferramentas []string `json:"ferramentas"`
}

func nomeVoto(v int) string {
	switch v {
	case 1:
		return "positivo"
	case -1:
		return "negativo"
	}
	return "nenhum"
}

// Votar grava, troca ou retira o voto da pessoa numa resposta dela.
func (s *Service) Votar(ctx context.Context, mensagem uuid.UUID, in IAVotoInput) (IAVoto, error) {
	if err := perms.Require(ctx, "ia.usar"); err != nil {
		return IAVoto{}, err
	}
	if !s.recursos(ctx).tem(iagasto.RecursoJoinha) {
		return IAVoto{}, apperr.ConflictCode("ia_joinha_desligado", "A avaliação das respostas não está ativada nesta empresa.")
	}
	pr := authctx.Atual(ctx)
	motivo := limpar(strings.TrimSpace(ai.RemoverDadosPessoais(in.Motivo)), 300)
	out := IAVoto{MensagemID: mensagem, Voto: in.Voto, Motivo: motivo}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// só a resposta do assistente, numa conversa da própria pessoa: de outra pessoa ou de outra empresa «não existe»
		var existe bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ia_mensagens m JOIN ia_conversas c ON c.id = m.conversa_id WHERE m.id = $1 AND m.papel = 'assistente' AND c.usuario_id = $2)`, mensagem, pr.UserID).Scan(&existe); err != nil {
			return err
		}
		if !existe {
			return apperr.NotFound("Resposta")
		}
		if in.Voto == "nenhum" {
			out.Motivo = ""
			_, err := tx.Exec(ctx, `DELETE FROM ia_feedback WHERE mensagem_id = $1 AND usuario_id = $2`, mensagem, pr.UserID)
			return err
		}
		v := 1
		if in.Voto == "negativo" {
			v = -1
		} else {
			out.Motivo = "" // o motivo é de quem desaprova
		}
		if _, err := tx.Exec(ctx, `INSERT INTO ia_feedback (id, tenant_id, mensagem_id, usuario_id, voto, motivo) VALUES ($1, app_tenant(), $2, $3, $4, $5)
			ON CONFLICT (mensagem_id, usuario_id) DO UPDATE SET voto = EXCLUDED.voto, motivo = EXCLUDED.motivo, atualizado_em = now()`, uuid.Must(uuid.NewV7()), mensagem, pr.UserID, v, out.Motivo); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "ia", pr.UserID, "joinha", map[string]any{"voto": in.Voto})
	})
	return out, err
}

// ResumoJoinha soma os votos da empresa nos últimos 30 dias, por ferramenta que a resposta usou.
func (s *Service) ResumoJoinha(ctx context.Context) (IAJoinhaResumo, error) {
	if err := perms.Require(ctx, "config.ia|ia.ver"); err != nil {
		return IAJoinhaResumo{}, err
	}
	out := IAJoinhaResumo{Dias: diasResumoJoinha, PorFerramenta: []IAJoinhaFerramenta{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE voto = 1), count(*) FILTER (WHERE voto = -1) FROM ia_feedback WHERE atualizado_em > now() - make_interval(days => $1)`, diasResumoJoinha).Scan(&out.Positivos, &out.Negativos); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT COALESCE(f.nome, ''), count(*) FILTER (WHERE v.voto = 1), count(*) FILTER (WHERE v.voto = -1)
			FROM ia_feedback v JOIN ia_mensagens m ON m.id = v.mensagem_id
			LEFT JOIN LATERAL (SELECT DISTINCT jsonb_array_elements_text(
				CASE WHEN jsonb_typeof(m.ferramentas) = 'array' THEN m.ferramentas ELSE '[]'::jsonb END)) f(nome) ON true
			WHERE v.atualizado_em > now() - make_interval(days => $1)
			GROUP BY 1 ORDER BY count(*) FILTER (WHERE v.voto = -1) DESC, 1`, diasResumoJoinha)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var f IAJoinhaFerramenta
			if err := rows.Scan(&f.Ferramenta, &f.Positivos, &f.Negativos); err != nil {
				return err
			}
			out.PorFerramenta = append(out.PorFerramenta, f)
		}
		return rows.Err()
	})
	return out, err
}

// ExportarJoinha lista os votos dos últimos 30 dias para montar o conjunto de avaliação (só quem configura a IA, só pessoa logada).
// Não leva a pergunta nem a resposta: as conversas são de cada pessoa. O motivo passa pela remoção de dados pessoais.
func (s *Service) ExportarJoinha(ctx context.Context) ([]IAJoinhaLinha, error) {
	if err := perms.RequireHumano(ctx, "config.ia", "Somente um usuário conectado pode exportar as avaliações."); err != nil {
		return nil, err
	}
	out := []IAJoinhaLinha{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT (v.atualizado_em AT TIME ZONE 'America/Sao_Paulo')::date::text, v.voto, v.motivo, m.ferramentas
			FROM ia_feedback v JOIN ia_mensagens m ON m.id = v.mensagem_id
			WHERE v.atualizado_em > now() - make_interval(days => $1) ORDER BY v.atualizado_em DESC LIMIT 1000`, diasResumoJoinha)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var l IAJoinhaLinha
			var voto int
			var f []byte
			if err := rows.Scan(&l.Dia, &voto, &l.Motivo, &f); err != nil {
				return err
			}
			l.Voto = nomeVoto(voto)
			l.Motivo = ai.RemoverDadosPessoais(l.Motivo)
			if err := db.DecodificarJSON(f, &l.Ferramentas, "ia_mensagens.ferramentas"); err != nil {
				return err
			}
			if l.Ferramentas == nil {
				l.Ferramentas = []string{}
			}
			out = append(out, l)
		}
		return rows.Err()
	})
	return out, err
}
