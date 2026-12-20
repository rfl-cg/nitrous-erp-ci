package assistente

import (
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/num"
	"time"
)

func faixaIA(v decimal.Decimal, ia, doc acesso.LimiteEfetivo) (bool, error) {
	if ia.Classificar(v) != acesso.FaixaLivre || doc.Classificar(v) == acesso.FaixaNegado {
		return false, apperr.ConflictCode("perfil_ia_mudou", "O valor supera o limite de proposta do seu perfil de IA.")
	}
	return doc.Classificar(v) == acesso.FaixaAprovacao, nil
}
func (s *Service) conferirPropostaIA(ctx context.Context, tx pgx.Tx, n string, args map[string]any) (bool, error) {
	if err := acesso.ExigirFerramentaIA(ctx, acesso.IATipoProposta, n); err != nil {
		return false, err
	}
	if acesso.PerfilIADe(ctx) == nil {
		return false, nil
	}
	chave := ""
	switch n {
	case "criar_lancamento":
		chave = "financeiro.lancamento_valor"
	case "criar_orcamento":
		chave = "vendas.valor_max_pedido"
	case "fazer_ajuste_estoque":
	default:
		// proposta nova declara SemValor ou ganha um extrator abaixo; sem nenhum dos dois, com limite configurado, ela não passa
		if propostaSemValor(n) {
			return false, nil
		}
	}
	p := authctx.Atual(ctx)
	const teto = "ia.proposta_valor_max"
	ls, err := acesso.ResolverLimitesDaPessoa(ctx, tx, p.TenantID, p.DonoID(), p.LojaID, chavesLimite(teto, chave), time.Now())
	if err != nil {
		return false, err
	}
	if ls[teto].SemLimite() && ls[chave].SemLimite() {
		return false, nil
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return false, err
	}
	var valor decimal.Decimal
	switch n {
	case "criar_orcamento":
		t, ok := s.porNome["conferir_pedido_campo"]
		if !ok {
			return false, apperr.Conflict("Não foi possível conferir o pedido.")
		}
		out, err := t.Run(ctx, raw)
		if err != nil {
			return false, err
		}
		b, err := json.Marshal(out)
		if err != nil {
			return false, err
		}
		var r struct {
			Total string `json:"total"`
		}
		if err = json.Unmarshal(b, &r); err != nil {
			return false, err
		}
		valor, ok = num.Texto(r.Total)
		if !ok {
			return false, apperr.InvalidMsg("Total inválido.")
		}
	case "fazer_ajuste_estoque":
		if s.ValorAjuste == nil {
			return false, apperr.Conflict("Não foi possível conferir o ajuste.")
		}
		valor, err = s.ValorAjuste(ctx, tx, raw)
		if err != nil {
			return false, err
		}
	case "criar_lancamento":
		var ok bool
		valor, ok = num.DeJSON(sub(args, "campos")["valor"])
		if !ok {
			return false, apperr.InvalidMsg("Valor inválido.")
		}
	default:
		return false, apperr.ConflictCode("proposta_sem_conferencia", "Esta proposta não tem conferência de valor para o seu perfil de IA.")
	}
	return faixaIA(valor.Abs(), ls[teto], ls[chave])
}
func (s *Service) ConferirEscritaIA(ctx context.Context, n string, raw json.RawMessage) error {
	if acesso.PerfilIADe(ctx) == nil {
		return nil
	}
	if err := acesso.ExigirFerramentaIA(ctx, acesso.IATipoFerramenta, n); err != nil {
		return err
	}
	args, err := decodificarArgs(raw)
	if err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error { _, err := s.conferirPropostaIA(ctx, tx, n, args); return err })
}

func propostaSemValor(n string) bool {
	for _, x := range append(append([]permitida(nil), permitidas...), locais...) {
		if x.Nome == n {
			return x.SemValor
		}
	}
	return false
}

func chavesLimite(teto, chave string) []string {
	if chave == "" {
		return []string{teto}
	}
	return []string{teto, chave}
}
