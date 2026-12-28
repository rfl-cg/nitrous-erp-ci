package cadastros

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/perms"
)

// SituacaoVendaInput é o corpo de «definir a situação de venda do cliente» (CAD-04): só o trio, sem reenviar a ficha.
type SituacaoVendaInput struct {
	Situacao string  `json:"situacao" enum:"liberado,em_espera,bloqueado" doc:"liberado, em espera (avisa na venda) ou bloqueado (impede gerar venda; o orçamento segue livre). Valores: liberado, em_espera, bloqueado"`
	Motivo   string  `json:"motivo,omitempty" required:"false" maxLength:"300" doc:"Obrigatório quando não é liberado"`
	LiberaEm *string `json:"libera_em,omitempty" required:"false" doc:"AAAA-MM-DD, depois de hoje: nessa data o cliente volta a liberado automaticamente (vazio: sem data)"`

	CodigoGerente string `json:"codigo_gerente,omitempty" required:"false" writeOnly:"true" doc:"Obrigatório para voltar a liberado quem estava em espera ou bloqueado (o mesmo código de gerente do desconto)"`
}

// exigirGerenteParaLiberar confere o código de gerente quando a mudança tira o cliente da espera ou do bloqueio. Devolve o nome do
// gerente ("" quando nada a conferir). `campo` é o nome do campo do código no erro. Roda antes da transação.
func (s *Service) exigirGerenteParaLiberar(ctx context.Context, id uuid.UUID, alvo *string, codigo, campo string) (string, error) {
	if alvo == nil || strings.TrimSpace(*alvo) != RestricaoLiberado {
		return "", nil
	}
	var atual Restricao
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		_, atual, err = LerRestricao(ctx, tx, id, "venda")
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil // não existe: o resto do fluxo devolve «não encontrado»
	}
	if err != nil || atual.Situacao == RestricaoLiberado {
		return "", err
	}
	if s.Gerente == nil || strings.TrimSpace(codigo) == "" {
		return "", apperr.Invalid(map[string]string{campo: "Informe o código de gerente para remover o cliente da espera ou do bloqueio."})
	}
	nome, err := s.Gerente.ConferirCodigoGerente(ctx, codigo)
	if err != nil {
		if e, ok := apperr.As(err); ok && e.Kind == apperr.KindInvalid {
			return "", apperr.Invalid(map[string]string{campo: "Código de gerente inválido."})
		}
		return "", err
	}
	return nome, nil
}

// DefinirSituacaoVenda muda só a situação de venda do cliente (mesma regra e mesma validação do campo na ficha) e grava o histórico.
func (s *Service) DefinirSituacaoVenda(ctx context.Context, id uuid.UUID, in SituacaoVendaInput) (Pessoa, error) {
	if err := perms.Require(ctx, Cliente.perm("editar")); err != nil {
		return Pessoa{}, err
	}
	f := apperr.Fields{}
	motivo := in.Motivo
	r, _ := ValidarRestricao(f, "", &in.Situacao, &motivo, in.LiberaEm)
	if err := f.Err(); err != nil {
		return Pessoa{}, err
	}
	gerente, err := s.exigirGerenteParaLiberar(ctx, id, &in.Situacao, in.CodigoGerente, "codigo_gerente")
	if err != nil {
		return Pessoa{}, err
	}
	var out Pessoa
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		antes, err := obter(ctx, tx, Cliente, id, true)
		if err != nil {
			return err
		}
		for _, c := range comandoRestricao(id, "venda", r, true) {
			if _, err := tx.Exec(ctx, c.sql, c.args...); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE pessoas SET updated_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		if out, err = obter(ctx, tx, Cliente, id, false); err != nil {
			return err
		}
		return audit.Log(ctx, tx, string(Cliente), id, "situacao_venda_alterada", map[string]any{
			"de": *antes.VendaSituacao, "para": r.Situacao, "motivo": r.Motivo, "libera_em": r.LiberaEm, "liberado_por": gerente})
	})
	return out, err
}
