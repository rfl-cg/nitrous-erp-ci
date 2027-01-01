package acesso

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso/casar"
	"nitrous/api/internal/platform/authctx"
)

// PERM-25 (permissoes-v2.md §18 item 2): quem recebe uma delegação não ganha mais do que o delegante tem. A ação delegada vale com o ESCOPO de
// registro e os LIMITES do delegante («a carteira do João» é o `proprio` do João), nunca com os do delegado. Este arquivo reaproveita o motor
// de escopo (escopo.go) e o de limites (limites.go): só resolve de novo para o delegante e combina. Só vale com o módulo do domínio em «ativo»;
// em compatível a regra de hoje é a mesma para toda pessoa e nada muda.

// prefixoDaAcao liga o domínio de registro às ações do catálogo de permissões (o prefixo de «vendas.vendas.ver» é «vendas.vendas.»).
var prefixoDaAcao = map[Dominio]string{
	DomClientes: "cadastros.clientes.", DomOrcamentos: "vendas.orcamentos.", DomVendas: "vendas.vendas.", DomDevolucoes: "vendas.devolucoes.",
	DomReceber: "financeiro.receber.", DomComissoes: "vendas.comissoes.", DomMetas: "vendas.metas.", DomAgenda: "agenda.", DomEntregas: "vendas.entregas.",
	DomVisitas: "rotas.", DomProspeccao: "prospeccao.", DomCarteiraCRM: "rotas.", DomCompras: "estoque.compras.", DomCotacoes: "estoque.cotacoes.",
}

func verbosDe(op Operacao) []string {
	if op == OpVer {
		return []string{"ver"}
	}
	return []string{"criar", "editar", "excluir"}
}

func algumaCobre(concessoes []string, acao string) bool {
	for _, g := range concessoes {
		if casar.Concessao(g, acao) {
			return true
		}
	}
	return false
}

// delegantesNoDominio devolve as delegações vigentes que dão ao principal alguma ação do domínio e da operação.
func delegantesNoDominio(p authctx.Principal, d Dominio, op Operacao) (vig []authctx.DelegacaoVigente, proprio bool) {
	pref, ok := prefixoDaAcao[d]
	if p.Delegacao == nil || !ok {
		return nil, false
	}
	for _, v := range p.Delegacao.Vigentes {
		for _, verbo := range verbosDe(op) {
			if algumaCobre(v.Acoes, pref+verbo) {
				vig = append(vig, v)
				break
			}
		}
	}
	for _, verbo := range verbosDe(op) {
		proprio = proprio || algumaCobre(p.Delegacao.Proprias, pref+verbo)
	}
	return vig, proprio
}

// comDelegados troca/une o predicado do principal pelo do delegante nas ações que só existem por delegação. Sem delegação no domínio, devolve o
// predicado como veio (o caminho de todas as empresas hoje).
func comDelegados(ctx context.Context, tx pgx.Tx, d Dominio, op Operacao, pred Predicado) (Predicado, error) {
	p, ok := authctx.From(ctx)
	dono, tem := donos[d]
	if !ok || !tem || p.Delegacao == nil || p.Tipo == "contador" || forcarCompat.Load() || legado.Load() || compiladaDe(p).modoDe(dono.Modulo) != ModoAtivo {
		return pred, nil
	}
	vig, proprio := delegantesNoDominio(p, d, op)
	if len(vig) == 0 {
		return pred, nil
	}
	saida := Predicado{dom: d, nivel: NivelNada, restrito: true, funcs: []uuid.UUID{}, users: []uuid.UUID{}}
	if proprio {
		saida = pred
		saida.funcs, saida.users = append([]uuid.UUID{}, pred.funcs...), append([]uuid.UUID{}, pred.users...)
	}
	for _, v := range vig {
		regras, err := lerRegras(ctx, tx, d, v.DeID)
		if err != nil {
			return pred, err
		}
		opLeg := op
		if _, tem := regraLegada(d, opLeg); !tem {
			opLeg = OpVer
		}
		nivel := ResolverNivel(regras, op, nivelCom(d, opLeg, func(a Acao) bool { return algumaCobre(v.PermsDe, string(a)) }))
		pr, err := construirPara(ctx, tx, d, nivel, v.DeID)
		if err != nil {
			return pred, err
		}
		if !pr.restrito {
			return Predicado{dom: d, nivel: max(nivel, pred.nivel)}, nil
		}
		saida.nivel = max(saida.nivel, nivel)
		saida.users = append(saida.users, pr.users...)
		saida.funcs = append(saida.funcs, pr.funcs...)
	}
	if proprio && !pred.restrito {
		return pred, nil
	}
	return saida, nil
}

// ---- limites ----

// delegantesDoModulo devolve os delegantes cujas ações delegadas tocam o módulo da chave de limite.
func delegantesDoModulo(ctx context.Context, usuario uuid.UUID, chave string) []authctx.DelegacaoVigente {
	p, ok := authctx.From(ctx)
	if !ok || p.Delegacao == nil || usuario != p.DonoID() {
		return nil
	}
	modulo := ModuloDoLimite(chave)
	usada := p.Delegacao.Usada() // só vale quando a requisição exerce uma ação que o delegado tem POR DELEGAÇÃO: o que ele faz por conta própria fica como sempre
	if usada == uuid.Nil {
		return nil
	}
	var out []authctx.DelegacaoVigente
	for _, v := range p.Delegacao.Vigentes {
		if v.ID != usada {
			continue
		}
		for _, a := range v.Acoes {
			if a == "*" || ModuloDe(Acao(a)) == modulo || strings.HasPrefix(modulo, strings.TrimSuffix(a, ".*")) && strings.HasSuffix(a, ".*") {
				out = append(out, v)
				break
			}
		}
	}
	return out
}

// maisRestrito junta duas faixas do mesmo limite, lado a lado (livre e teto), ficando com a mais restritiva.
func (e LimiteEfetivo) maisRestrito(o LimiteEfetivo) LimiteEfetivo {
	d := e.Direcao
	if d == "" {
		d = DirecaoMax
	}
	escolher := func(a, b *decimal.Decimal, fa, fb FonteLimite) (*decimal.Decimal, FonteLimite) {
		if emPerm(d, b).comparar(emPerm(d, a)) < 0 {
			return b, fb
		}
		return a, fa
	}
	e.Livre, e.FonteLivre = escolher(e.Livre, o.Livre, e.FonteLivre, o.FonteLivre)
	e.Teto, e.FonteTeto = escolher(e.Teto, o.Teto, e.FonteTeto, o.FonteTeto)
	return e
}

// comLimitesDosDelegantes aplica aos limites numéricos do principal o mais restritivo entre o dele e o de cada delegante do módulo.
func comLimitesDosDelegantes(ctx context.Context, q ConsultaLimites, tenant, usuario, loja uuid.UUID, agora time.Time, out map[string]LimiteEfetivo) error {
	chaves := make([]string, 0, len(out))
	for chave := range out {
		chaves = append(chaves, chave)
	}
	slices.Sort(chaves) // ordem fixa: o primeiro erro devolvido não depende do sorteio do mapa
	for _, chave := range chaves {
		atual := out[chave]
		for _, v := range delegantesDoModulo(ctx, usuario, chave) {
			m, err := ResolverLimitesDaPessoa(ctx, q, tenant, v.DeID, loja, []string{chave}, agora)
			if err != nil {
				return err
			}
			atual = atual.maisRestrito(m[chave])
			if atual, err = comLimiteProprio(atual, v, chave); err != nil {
				return err
			}
		}
		out[chave] = atual
	}
	return nil
}

// comLimiteProprio aplica o limite da própria delegação (PERM-25b), que só aperta. Os dois motores (documentos e limite em vigor) passam aqui.
func comLimiteProprio(atual LimiteEfetivo, v authctx.DelegacaoVigente, chave string) (LimiteEfetivo, error) {
	texto, ok := v.Limites[chave]
	if !ok {
		return atual, nil
	}
	valor, err := decimal.NewFromString(texto)
	if err != nil {
		return atual, err
	}
	return atual.maisRestrito(LimiteEfetivo{Chave: chave, Direcao: atual.Direcao, Livre: &valor, FonteLivre: FonteLimite{Tipo: "usuario", Nome: "Delegação"}}), nil
}
