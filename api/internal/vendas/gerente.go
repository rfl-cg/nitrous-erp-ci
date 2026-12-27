package vendas

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/limite"
)

// Código de gerente: libera desconto acima do limite do vendedor. Três regras:
//   - o código do próprio vendedor que pede o desconto não vale (ele não se autoriza);
//   - erros seguidos travam o vendedor por um tempo (o código é curto, o limite impede adivinhar);
//   - o Argon2id roda ANTES da transação (autorizacaoGerente), nunca segurando conexão do pool.
const (
	gerenteMaxErros = 5
	gerenteJanela   = 15 * time.Minute
)

// A reserva é confirmada antes do Argon2. Acertar só libera tentativas anteriores à própria.
func novoLimiteGerente() *limite.Limitador {
	return limite.NovoLimitador(gerenteMaxErros, gerenteJanela)
}

func (s *Service) reservarTentativa(ctx context.Context, usuario uuid.UUID) (time.Time, error) {
	var agora time.Time
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var recentes []time.Time
		if err := tx.QueryRow(ctx, `SELECT statement_timestamp(),ARRAY(SELECT t FROM unnest(tentativas_gerente) t WHERE t>statement_timestamp()-$2::interval ORDER BY t) FROM users WHERE id=$1 FOR UPDATE`, usuario, gerenteJanela).Scan(&agora, &recentes); err != nil {
			return err
		}
		if len(recentes) >= gerenteMaxErros {
			return apperr.TooManyRequestsCode(apperr.CodigoGerenteExigido, "Muitas tentativas de código de gerente. Aguarde alguns minutos e tente novamente.", recentes[0].Add(gerenteJanela).Sub(agora))
		}
		_, err := tx.Exec(ctx, `UPDATE users SET tentativas_gerente=$2 WHERE id=$1`, usuario, append(recentes, agora))
		return err
	})
	return agora, err
}

// codigoConferido é o veredito da conferência prévia, levado no contexto até o conferirDesconto.
type codigoConferido struct {
	codigo  string
	ok      bool
	gerente string // nome de quem tem o código (OE-06: vai para o registro da liberação do limite)
	// funcionario é o gerente cujo hash conferiu (GER-01: «quem liberou»); lib acumula o que o código liberou nesta chamada.
	funcionario uuid.UUID
	lib         *liberacoesPendentes
	// pelaAprovacao: quem libera é o gerente que aprovou o pedido do agente (Q14); o solicitante é quem pediu, não quem aprova.
	pelaAprovacao bool
}

// codigoEfetivo devolve o código de gerente da gravação: o informado ou, quando um gerente libera pela aprovação (Q14), o dele,
// no lugar do que o agente tiver mandado.
func codigoEfetivo(ctx context.Context, codigo string) string {
	if _, _, interno, ok := aprovacao.GerenteAprovador(ctx); ok {
		return interno
	}
	return codigo
}

type chaveGerente struct{}

// autorizacaoGerente confere o código de gerente informado (se houver) fora de qualquer transação e devolve o
// contexto com o veredito. Cada tentativa gasta uma vaga do limite do usuário; o acerto devolve todas.
// Sem código, devolve o contexto como veio.
func (s *Service) autorizacaoGerente(ctx context.Context, codigo string) (context.Context, error) {
	codigo = strings.TrimSpace(codigo)
	p := authctx.Atual(ctx)
	if f, nome, interno, ok := aprovacao.GerenteAprovador(ctx); ok && codigo == interno {
		return context.WithValue(ctx, chaveGerente{}, codigoConferido{codigo, true, nome, f, &liberacoesPendentes{}, true}), nil
	}
	if codigo == "" || p.UserID == uuid.Nil {
		return ctx, nil
	}
	// Com as aprovações v2 desligadas tudo segue como antes (limitador em memória, qualquer principal com usuário). Ligadas, a pessoa
	// precisa estar logada e as tentativas ficam no banco, valendo entre instâncias.
	v2 := aprovacao.Ativa(ctx, aprovacao.Venda)
	var tentativa time.Time
	var err error
	if v2 {
		if p.Tipo != "usuario" {
			return ctx, apperr.Forbidden("Somente um usuário conectado pode solicitar a liberação presencial.")
		}
		if tentativa, err = s.reservarTentativa(ctx, p.UserID); err != nil {
			return ctx, err
		}
	} else if espera, ok := s.gerenteErros.Permitir(p.UserID.String()); !ok {
		// ROB-64: leva o código da exigência de gerente (a tela volta ao pagamento por ele, não pela frase)
		return ctx, apperr.TooManyRequestsCode(apperr.CodigoGerenteExigido, "Muitas tentativas de código de gerente. Aguarde alguns minutos e tente novamente.", espera)
	}
	var hashes []struct {
		hash, nome string
		id         uuid.UUID
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT codigo_gerente_hash, nome, id FROM funcionarios
			WHERE codigo_gerente_hash IS NOT NULL AND deleted_at IS NULL AND ativo AND user_id IS DISTINCT FROM $1`, p.UserID)
		if err != nil {
			return err
		}
		hashes, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (h struct {
			hash, nome string
			id         uuid.UUID
		}, err error) {
			err = r.Scan(&h.hash, &h.nome, &h.id)
			return
		})
		return err
	})
	if err != nil {
		return ctx, err
	}
	ok, gerente, gerenteID := false, "", uuid.Nil
	for _, h := range hashes {
		certo, err := iam.ConfereSenha(ctx, h.hash, codigo)
		if err != nil {
			return ctx, err
		}
		if certo {
			ok, gerente, gerenteID = true, h.nome, h.id
			break
		}
	}
	if ok && !v2 {
		s.gerenteErros.Zerar(p.UserID.String())
	} else if ok {
		if err = s.db.Tx(ctx, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE users SET tentativas_gerente=ARRAY(SELECT t FROM unnest(tentativas_gerente) t WHERE t>$2) WHERE id=$1`, p.UserID, tentativa)
			return err
		}); err != nil {
			return ctx, err
		}
	}
	return context.WithValue(ctx, chaveGerente{}, codigoConferido{codigo, ok, gerente, gerenteID, &liberacoesPendentes{}, false}), nil
}

// codigoGerenteValido diz se o código informado passou na conferência prévia. Sem conferência prévia, não vale.
// pecaGerente é o fim da mensagem de violação: a chave de API não aceita código de gerente (SEG-20).
func pecaGerente(ctx context.Context) string {
	if authctx.Atual(ctx).Tipo == "chave_api" {
		return "(a chave de API não aceita código de gerente)."
	}
	return "Solicite o código de gerente."
}

func codigoGerenteValido(ctx context.Context, codigo string) bool {
	v, ok := ctx.Value(chaveGerente{}).(codigoConferido)
	return ok && v.ok && v.codigo == strings.TrimSpace(codigo)
}
