package vendas

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/flex"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/acesso/consumo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/token"
)

// Pedido de campo (VC-04): o que o vendedor precisa saber ANTES de enviar. Nenhuma regra nova: a conferência roda o
// mesmo `gravar` de `Criar` (desconto e código de gerente, preços, estoque, pagamento, vales) dentro de uma transação
// que sempre desfaz, então o que o campo mostra como «ponto para conferir» é exatamente o que o envio recusaria.

// RegrasCampo é o que a tela precisa para limitar o que o vendedor digita; a regra continua valendo no servidor.
type RegrasCampo struct {
	DescontoMaxPct *string `json:"desconto_max_pct" doc:"Teto de desconto do usuário, em %. Vazio = sem teto. Acima dele, só com o código de gerente (ou com saldo flex)"`
	SaldoFlex      *string `json:"saldo_flex" doc:"CRM-G11: saldo flex do mês, em R$. Vazio = flex desligado ou sem cadastro de funcionário. O servidor confere de novo no envio"`
	// REG-01: as demais regras de venda do funcionário (vazio = sem regra), para a tela avisar antes de enviar
	PedidoMinimo *string     `json:"pedido_minimo" doc:"Valor mínimo do pedido, em R$. Vazio = sem mínimo"`
	PrecoTravado bool        `json:"preco_travado" doc:"O vendedor não altera o valor unitário da tabela"`
	MaxParcelas  *int        `json:"max_parcelas" doc:"Máximo de parcelas. Vazio = sem limite"`
	Formas       []uuid.UUID `json:"formas" doc:"Formas de pagamento permitidas. Vazio = todas"`
	Tabelas      []uuid.UUID `json:"tabelas" doc:"Tabelas de preço permitidas. Vazio = todas"`
	// PERM-09: os demais limites da própria pessoa, em palavras (só os dos módulos em modo «ativo»)
	Limites []acesso.LimiteDoVendedor `json:"limites" doc:"Os limites de valor do vendedor, em palavras"`
	// PERM-16b: só quando a empresa liga o crédito pré-autorizado e há saldo
	Creditos []consumo.CreditoPre `json:"creditos,omitempty" required:"false" doc:"Crédito de aprovação pré-autorizado que o vendedor ainda pode usar"`
	// campo-54: o que o aparelho precisa para mostrar o preço «de/por» sem sinal; o servidor calcula de novo ao gravar
	Promocoes     []itens.PromocaoAparelho `json:"promocoes" doc:"Promoções ativas da loja atual, com a vigência: as de hoje e as que ainda vão começar"`
	RegrasDePreco bool                     `json:"regras_de_preco" doc:"A empresa tem regra de preço: preço diferente do da tabela conta como digitado à mão e não recebe promoção"`
}

// ConferenciaCampo é o resultado de uma conferência que passou em todas as regras do servidor.
type ConferenciaCampo struct {
	Total       string           `json:"total" doc:"Total que o servidor calculou para o pedido"`
	DescontoPct string           `json:"desconto_pct" doc:"Desconto total (linhas e geral) sobre o bruto, em %"`
	Flex        *flex.FlexEfeito `json:"flex,omitempty" required:"false" doc:"CRM-G11: com o flex ligado, o que este pedido consumiria e geraria do saldo do vendedor (nada é gravado)"`
	Aviso       string           `json:"aviso,omitempty" required:"false" doc:"PERM-09: o que passa dos limites da pessoa e vai precisar de aprovação para virar venda"`
	Credito     string           `json:"credito_usado,omitempty" required:"false" doc:"PERM-16b: quanto do crédito pré-autorizado este pedido usaria, em R$"`
	// campo-54: o envio anterior chegou e a resposta se perdeu: o aparelho dá o rascunho por enviado em vez de conferi-lo
	Enviado      *Pedido `json:"enviado,omitempty" required:"false" doc:"O pedido que este rascunho (offline_id) já criou; nada foi conferido"`
	EnviadoIgual bool    `json:"enviado_igual,omitempty" required:"false" doc:"O que veio agora é o mesmo que criou o pedido de «enviado»"`
}

// errConferido encerra a transação da conferência: o pedido foi validado e nada é gravado.
var errConferido = errors.New("pedido conferido")

func (s *Service) RegrasCampo(ctx context.Context) (RegrasCampo, error) {
	if err := perms.Require(ctx, "vendas.orcamentos.ver|vendas.vendas.ver"); err != nil {
		return RegrasCampo{}, err
	}
	var out RegrasCampo
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		out.Formas, out.Tabelas, out.Limites = []uuid.UUID{}, []uuid.UUID{}, []acesso.LimiteDoVendedor{}
		var err error
		if out.SaldoFlex, err = flexSaldoDe(ctx, tx); err != nil {
			return err
		}
		r, err := cadastros.RegrasVendaDoUsuario(ctx, tx, authctx.Atual(ctx).Beneficiado())
		if err != nil {
			return err
		}
		if r != nil {
			out.PedidoMinimo, out.PrecoTravado, out.MaxParcelas, out.Formas, out.Tabelas = r.PedidoMinimo, r.PrecoTravado, r.MaxParcelas, r.Formas, r.Tabelas
		}
		if out.Promocoes, err = itens.PromocoesDoAparelhoTx(ctx, tx, authctx.Atual(ctx).LojaID); err != nil {
			return err
		}
		if out.Promocoes, err = soAlvosVisiveis(ctx, tx, authctx.Atual(ctx).LojaID, out.Promocoes); err != nil {
			return err
		}
		if out.RegrasDePreco, err = itens.TemRegrasPreco(ctx, tx); err != nil {
			return err
		}
		if err := limitesNasRegras(ctx, tx, &out); err != nil {
			return err
		}
		out.Creditos, err = consumo.MeusCreditos(ctx, tx, authctx.Atual(ctx).Beneficiado())
		return err
	})
	return out, err
}

// soAlvosVisiveis tira das promoções os produtos que a pessoa não vê no catálogo do campo (a mesma consulta, `campoCTE`): o id e o
// preço fixo deles não saem do servidor. No combo o lugar do componente fica vazio, e ele continua sem fechar no aparelho; promoção
// que fica sem alvo sai. Alvo de grupo e promoção do pedido inteiro ficam como estão. Quem vê o catálogo inteiro recebe tudo.
func soAlvosVisiveis(ctx context.Context, tx pgx.Tx, loja uuid.UUID, promos []itens.PromocaoAparelho) ([]itens.PromocaoAparelho, error) {
	var alvos []uuid.UUID
	for _, p := range promos {
		for _, a := range p.Alvos {
			if a.ItemID != nil {
				alvos = append(alvos, *a.ItemID)
			}
		}
	}
	if len(alvos) == 0 || perms.Has(ctx, permVisaoCompleta) {
		return promos, nil
	}
	cfg, err := lerConfigCampo(ctx, tx)
	if err != nil {
		return nil, err
	}
	q := campoCTE("", loja, nil, nil, cfg.FiltrarEstoque, itens.PodeLerAlternativos(ctx))
	ps := (&db.Condicoes{}).ComArgs(q.args...)
	ids := ps.Param(alvos)
	// x:ok sql: cte é constante da consulta e os ids vão por parâmetro
	rows, err := tx.Query(ctx, q.cte+`SELECT i.id FROM b JOIN itens i ON i.id = b.id OR i.pai_id = b.id
		WHERE b.visivel AND b.id = ANY(ARRAY(SELECT coalesce(pai_id, id) FROM itens WHERE id = ANY(`+ids+`)))
			AND i.id = ANY(`+ids+`) AND i.deleted_at IS NULL AND i.ativo`, ps.Args...)
	if err != nil {
		return nil, err
	}
	visiveis := map[uuid.UUID]bool{}
	var id uuid.UUID
	if _, err := pgx.ForEachRow(rows, []any{&id}, func() error { visiveis[id] = true; return nil }); err != nil {
		return nil, err
	}
	out := promos[:0]
	for _, p := range promos {
		if len(p.Alvos) == 0 {
			out = append(out, p)
			continue
		}
		ficam, algum := p.Alvos[:0], false
		for _, a := range p.Alvos {
			switch {
			case a.ItemID == nil || visiveis[*a.ItemID]:
				ficam, algum = append(ficam, a), true
			case p.Tipo == "combo":
				ficam = append(ficam, itens.PromocaoAparelhoAlvo{Qtd: a.Qtd})
			}
		}
		if p.Alvos = ficam; algum {
			out = append(out, p)
		}
	}
	return out, nil
}

// ConferirCampo valida o pedido como `Criar` validaria (orçamento entregue pelo app de campo) e desfaz tudo. Erros de regra voltam como 422 por campo.
func (s *Service) ConferirCampo(ctx context.Context, in PedidoInput) (ConferenciaCampo, error) {
	return s.conferir(ctx, Orcamento, true, in)
}

// ConferirFormulario confere o documento novo do computador pela mesma gravação que o «Salvar» dele faz (orçamento ou venda), e desfaz
// tudo: o crédito que ele diz usar é o que salvar consome (no orçamento, o limite por item só avisa; na venda, entra o teto do mês).
func (s *Service) ConferirFormulario(ctx context.Context, etapa string, in PedidoInput) (ConferenciaCampo, error) {
	if err := etapaValida(etapa); err != nil {
		return ConferenciaCampo{}, err
	}
	return s.conferir(ctx, etapa, false, in)
}

func (s *Service) conferir(ctx context.Context, etapa string, doCampo bool, in PedidoInput) (ConferenciaCampo, error) {
	if err := perms.Require(ctx, perm(etapa, "criar")); err != nil {
		return ConferenciaCampo{}, err
	}
	// antes do código de gerente: perguntar por um pedido que já subiu não gasta tentativa
	var ja *Pedido
	var igual bool
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		ja, igual, err = pedidoDoRascunho(ctx, tx, in.OfflineID, conteudoDoEnvio(in))
		return err
	}); err != nil {
		return ConferenciaCampo{}, err
	}
	if ja != nil {
		paraSaida(ctx, ja)
		s.preencherLink(ctx, ja)
		return ConferenciaCampo{Total: ja.Total, DescontoPct: descontoPct(*ja).StringFixed(2), Enviado: ja, EnviadoIgual: igual}, nil
	}
	ctx, err := s.autorizacaoGerente(ctx, in.CodigoGerente)
	if err != nil {
		return ConferenciaCampo{}, err
	}
	var out Pedido
	var credito decimal.Decimal
	if doCampo {
		ctx = context.WithValue(ctx, chegadaDoCampo{}, true) // PERM-16b: o que o envio faria
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if out, _, err = s.gravar(ctx, tx, etapa, uuid.Nil, in, nil); err != nil {
			return err
		}
		if consumo.CreditoPossivel(ctx) {
			if err := tx.QueryRow(ctx, `SELECT coalesce(sum(valor), 0) FROM credito_preautorizado_usos WHERE pedido_id = $1 AND ativo`, out.ID).Scan(&credito); err != nil {
				return err
			}
		}
		return errConferido
	})
	if err != nil && !errors.Is(err, errConferido) {
		return ConferenciaCampo{}, err
	}
	c := ConferenciaCampo{Total: out.Total, DescontoPct: descontoPct(out).StringFixed(2), Flex: out.Flex, Aviso: out.AvisoAprovacao}
	if credito.IsPositive() {
		c.Credito = credito.StringFixed(2)
	}
	return c, nil
}

// idDoRascunho é o identificador a gravar no pedido (nulo quando não veio um).
func idDoRascunho(id *uuid.UUID) *uuid.UUID {
	if id == nil || *id == uuid.Nil {
		return nil
	}
	return id
}

// conteudoDoEnvio é o resumo (SHA-256) do que o vendedor mandou: o `offline_conteudo` do aparelho, que não depende do dia do envio nem
// do total confirmado; sem ele (app antigo), o próprio corpo, menos o código do gerente.
func conteudoDoEnvio(in PedidoInput) string {
	texto := []byte(in.OfflineConteudo)
	if len(texto) == 0 {
		in.CodigoGerente = ""
		texto, _ = json.Marshal(in)
	}
	return token.HashHexDe(texto)
}

// rascunhoRecusado: o rascunho que não vira pedido porque já virou um. É 422 no campo `offline_id`, e não 409: o app lê o 409 como
// «o mesmo envio ainda está rodando» e ficaria tentando para sempre, parando a fila.
func rascunhoRecusado(msg string) error { return apperr.Invalid(map[string]string{"offline_id": msg}) }

// pedidoDoRascunho devolve o pedido que a mesma pessoa já criou com este identificador de rascunho, ou nil, e se o conteúdo é o
// mesmo. Vale para sempre, ao contrário da chave de idempotência: o rascunho que ficou no aparelho nunca vira um segundo pedido.
func pedidoDoRascunho(ctx context.Context, tx pgx.Tx, offlineID *uuid.UUID, conteudo string) (*Pedido, bool, error) {
	if idDoRascunho(offlineID) == nil {
		return nil, false, nil
	}
	var id, loja uuid.UUID
	var excluido, igual bool
	achou, err := db.Opcional(tx.QueryRow(ctx, `SELECT id, loja_id, deleted_at IS NOT NULL, coalesce(offline_conteudo, '') = $3 FROM pedidos WHERE offline_id = $1 AND created_by = $2`, *offlineID, authctx.Atual(ctx).AtorID(), conteudo), &id, &loja, &excluido, &igual)
	if err != nil || !achou {
		return nil, false, err
	}
	if err := perms.RequireLoja(ctx, tx, loja); err != nil {
		return nil, false, err
	}
	if excluido {
		return nil, false, rascunhoRecusado("Este pedido já foi enviado e depois excluído no sistema. Descarte o rascunho.")
	}
	p, err := obterPedido(ctx, tx, id, false)
	if err != nil {
		return nil, false, err
	}
	return &p, igual, nil
}

// limitesNasRegras junta os limites novos (PERM-09) ao que o app de campo já recebe: o desconto efetivo, as formas e tabelas liberadas e o
// resumo em palavras. Com tudo em compat nada é lido.
func limitesNasRegras(ctx context.Context, tx pgx.Tx, out *RegrasCampo) error {
	p := authctx.Atual(ctx)
	ef, err := descontoEmVigor(ctx, tx, p.LojaID)
	if err != nil {
		return err
	}
	out.DescontoMaxPct = nil
	if ef.Livre != nil {
		v := ef.Livre.StringFixed(2)
		out.DescontoMaxPct = &v
	}
	l, err := carregarLimitesDoPedido(ctx, tx, p.LojaID)
	if err != nil || l == nil {
		return err
	}
	out.Limites = l.Resumo()
	for i, r := range out.Limites {
		if r.Chave == acesso.DescontoMensal || r.Chave == acesso.VendaDiaria {
			n, _ := l.Numero(r.Chave)
			saldo, err := consumo.SaldoLimite(ctx, tx, n, br.HojeData())
			if err != nil {
				return err
			}
			out.Limites[i].Texto += " Saldo em " + br.Hoje() + ": " + br.Reais(saldo) + "."
		}
	}
	if ids, ok := l.ConjuntoDe(acesso.LimiteFormas); ok && len(out.Formas) == 0 {
		out.Formas = ids
	}
	if ids, ok := l.ConjuntoDe(acesso.LimiteTabelas); ok && len(out.Tabelas) == 0 {
		out.Tabelas = ids
	}
	return nil
}
