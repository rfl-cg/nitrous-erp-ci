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
	"strings"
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
		acesso.AnotarRecusaIA(ctx, acesso.IATipoProposta, n, err)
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
	case "criar_lancamento":
		var ok bool
		if valor, ok = devidoLancamento(sub(args, "campos")); !ok {
			return false, apperr.InvalidMsg("Valor inválido.")
		}
	default:
		extrai, ok := s.ValorProposta[n]
		if !ok || extrai == nil {
			return false, apperr.ConflictCode("proposta_sem_conferencia", "Esta proposta não tem conferência de valor para o seu perfil de IA.")
		}
		if valor, err = extrai(ctx, tx, raw); err != nil {
			return false, err
		}
	}
	return faixaIA(valor.Abs(), ls[teto], ls[chave])
}
func (s *Service) ConferirEscritaIA(ctx context.Context, n string, raw json.RawMessage) error {
	if acesso.PerfilIADe(ctx) == nil {
		return nil
	}
	if err := acesso.ExigirFerramentaIA(ctx, acesso.IATipoFerramenta, n); err != nil {
		acesso.AnotarRecusaIA(ctx, acesso.IATipoFerramenta, n, err)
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

// devidoLancamento é o que o lançamento cobra: valor + juros − desconto. O valor base sozinho deixaria passar um lançamento pequeno com
// juros enormes. ok=false quando valor, juros ou desconto vieram e não são número.
func devidoLancamento(c map[string]any) (decimal.Decimal, bool) {
	valor, ok := num.DeJSON(c["valor"])
	if !ok {
		return decimal.Zero, false
	}
	juros, ok := valorOpcional(c, "juros")
	if !ok {
		return decimal.Zero, false
	}
	desconto, ok := valorOpcional(c, "desconto")
	if !ok {
		return decimal.Zero, false
	}
	return valor.Abs().Add(juros.Abs()).Sub(desconto.Abs()), true
}

// valorOpcional lê um valor que pode faltar (falta = zero); ok=false só quando veio e não é número.
func valorOpcional(m map[string]any, k string) (decimal.Decimal, bool) {
	if m[k] == nil {
		return decimal.Zero, true
	}
	if s, ok := m[k].(string); ok && strings.TrimSpace(s) == "" {
		return decimal.Zero, true
	}
	return num.DeJSON(m[k])
}

func chavesLimite(teto, chave string) []string {
	if chave == "" {
		return []string{teto}
	}
	return []string{teto, chave}
}
