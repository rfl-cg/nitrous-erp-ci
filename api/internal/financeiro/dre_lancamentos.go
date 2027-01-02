package financeiro

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// LX-14a: a lista por trás de cada valor da DRE. Os filtros são os da DRE; `linha` e `mes` escolhem a célula. A conta é a
// própria DRE (`s.dre`), então permissão, lojas, rateio e arredondamento são os dela.

const (
	origemDRELancamento = "lancamento"
	origemDREBaixa      = "baixa"
	origemDRECartao     = "cartao"
	origemDREOculto     = "oculto"
)

type FiltroDRELancamentos struct {
	FiltroDRE
	Linha    string `query:"linha" doc:"Categoria da DRE da linha (grupo, conta ou totalizador). Vazio: o resultado inteiro"`
	Proprias bool   `query:"proprias" doc:"Com o id de um grupo: só a linha «Outras contas vinculadas ao grupo»"`
	Fora     bool   `query:"fora" doc:"A linha «Fora da DRE»"`
	Mes      string `query:"mes" doc:"Coluna (AAAA-MM). Vazio: o total do período"`
	Page     int    `query:"page" default:"1" minimum:"1"`
	PerPage  int    `query:"per_page" minimum:"1" maximum:"500"`
}

type DREParcela struct {
	Origem       string     `json:"origem" enum:"lancamento,baixa,cartao,oculto" doc:"lancamento = pela competência; baixa = pagamento ou recebimento; cartao = item de fatura do cartão; oculto = a soma do que está fora do seu alcance"`
	Componente   string     `json:"componente" doc:"valor, juros, desconto ou tarifa; vazio na linha «Fora do seu alcance»"`
	LancamentoID *uuid.UUID `json:"lancamento_id" doc:"Vazio no item de cartão e no que está fora do seu alcance"`
	Tipo         string     `json:"tipo" doc:"pagar ou receber; vazio na linha «Fora do seu alcance»"`
	Numero       int64      `json:"numero" doc:"Número do lançamento; 0 no item de cartão"`
	Descricao    string     `json:"descricao"`
	EntidadeNome string     `json:"entidade_nome"`
	ContaPlano   string     `json:"conta_plano" doc:"Conta do plano (código e nome) do lançamento, do rateio ou escolhida na baixa. Juros, desconto e tarifa que caem na categoria padrão da DRE mostram a conta do lançamento"`
	Data         string     `json:"data" doc:"Pela competência, a data de competência; pela movimentação, a da baixa ou do pagamento da fatura"`
	LojaNome     string     `json:"loja_nome"`
	Valor        string     `json:"valor" doc:"Com o sinal da DRE"`
}

type DRELancamentos struct {
	Items   []DREParcela `json:"items"`
	Total   int          `json:"total"`
	Page    int          `json:"page"`
	PerPage int          `json:"per_page"`
	Soma    string       `json:"soma" doc:"Soma de todos os lançamentos da célula (igual ao valor da DRE)"`
}

// categoriasDaLinha diz quais categorias somam numa linha, a partir da própria DRE montada: o grupo soma ele e as linhas dele;
// o totalizador, todos os grupos acima.
func categoriasDaLinha(linhas []DRELinha, linha uuid.UUID, proprias bool) (map[uuid.UUID]bool, bool) {
	acima := map[uuid.UUID]bool{}
	for i, l := range linhas {
		sintetica := l.Sintetica && l.GrupoID != nil && *l.GrupoID == linha
		if proprias {
			if sintetica {
				return map[uuid.UUID]bool{linha: true}, true
			}
			continue
		}
		do := map[uuid.UUID]bool{}
		switch {
		case l.Nivel == 1 && l.Tipo == "totalizador":
			if l.ID != nil && *l.ID == linha {
				return acima, true
			}
			continue
		case l.Nivel == 1 && l.ID != nil:
			do[*l.ID] = true
			for _, f := range linhas[i+1:] {
				if f.Nivel == 1 {
					break
				}
				if f.ID != nil {
					do[*f.ID] = true
				}
			}
			for id := range do {
				acima[id] = true
			}
		case l.ID != nil:
			do[*l.ID] = true
		}
		if l.ID != nil && *l.ID == linha {
			return do, true
		}
	}
	return nil, false
}

func (s *Service) DRELancamentos(ctx context.Context, fl FiltroDRELancamentos) (DRELancamentos, error) {
	f := apperr.Fields{}
	var linha uuid.UUID
	if v := strings.TrimSpace(fl.Linha); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			f.Add("linha", "Identificador inválido.")
		}
		linha = id
	}
	jan := s.db.Janela(ctx, fl.Page, fl.PerPage, 500)
	out := DRELancamentos{Items: []DREParcela{}, Page: jan.Page, PerPage: jan.Per, Soma: "0.00"}
	_, err := s.dre(ctx, fl.FiltroDRE, func(tx pgx.Tx, d DRE, parcelas []parcelaDRE) error {
		mes := -1
		if v := strings.TrimSpace(fl.Mes); v != "" {
			mes = slices.IndexFunc(d.Meses, func(m DREMes) bool { return m.Chave == v })
			if mes < 0 {
				f.Add("mes", "Escolha um mês do período (AAAA-MM).")
			}
		}
		var cats map[uuid.UUID]bool // nil = o resultado inteiro
		switch {
		case fl.Fora:
			cats = map[uuid.UUID]bool{uuid.Nil: true}
		case linha != uuid.Nil:
			var ok bool
			if cats, ok = categoriasDaLinha(d.Linhas, linha, fl.Proprias); !ok {
				f.Add("linha", "Essa linha não está na DRE.")
			}
		}
		if err := f.Err(); err != nil {
			return err
		}

		type chave struct {
			origem, componente string
			id, plano          uuid.UUID
		}
		soma := map[chave]decimal.Decimal{}
		total := decimal.Zero
		for _, p := range parcelas {
			if (mes >= 0 && p.mes != mes) || (cats == nil && p.cat == uuid.Nil) || (cats != nil && !cats[p.cat]) {
				continue
			}
			k := chave{p.origem, p.componente, p.id, p.plano}
			soma[k] = soma[k].Add(p.v)
			total = total.Add(p.v)
		}
		out.Soma = num.S2(total)
		if len(soma) == 0 {
			return nil
		}

		ids := map[string][]uuid.UUID{}
		for k := range soma {
			ids[k.origem] = append(ids[k.origem], k.id)
		}
		base, err := origensDRE(ctx, tx, ids[origemDRELancamento], ids[origemDREBaixa], ids[origemDRECartao], fl.BuscarPor == "competencia")
		if err != nil {
			return err
		}
		planos := map[uuid.UUID]string{}
		rows, err := tx.Query(ctx, `SELECT id, codigo || ' ' || nome FROM plano_contas`)
		if err != nil {
			return err
		}
		var pid uuid.UUID
		var nome string
		if _, err := pgx.ForEachRow(rows, []any{&pid, &nome}, func() error { planos[pid] = nome; return nil }); err != nil {
			return err
		}

		oculta, err := foraDoAlcance(ctx, tx, base)
		if err != nil {
			return err
		}
		type item struct {
			k chave
			p DREParcela
		}
		itens := make([]item, 0, len(soma))
		var escondido *decimal.Decimal // uma linha só: o que está fora do alcance não mostra quantos são, nem quando, nem onde
		for k, v := range soma {
			if oculta[k.id] {
				if escondido == nil {
					escondido = &decimal.Decimal{}
				}
				*escondido = escondido.Add(v)
				continue
			}
			p := base[k.id]
			p.Origem, p.Componente, p.ContaPlano, p.Valor = k.origem, k.componente, planos[k.plano], num.S2(v)
			itens = append(itens, item{k, p})
		}
		slices.SortFunc(itens, func(a, b item) int {
			return cmp.Or(cmp.Compare(a.p.Data, b.p.Data), cmp.Compare(a.p.Numero, b.p.Numero), cmp.Compare(a.k.id.String(), b.k.id.String()),
				cmp.Compare(a.k.componente, b.k.componente), cmp.Compare(a.p.ContaPlano, b.p.ContaPlano))
		})
		if escondido != nil {
			itens = append(itens, item{p: DREParcela{Origem: origemDREOculto, Descricao: "Fora do seu alcance", Valor: num.S2(*escondido)}})
		}
		out.Total = len(itens)
		de := min(jan.Offset(), len(itens))
		for _, it := range itens[de:min(de+jan.Per, len(itens))] {
			out.Items = append(out.Items, it.p)
		}
		return nil
	})
	return out, err
}

// origensDRE lê o que identifica cada origem (lançamento, baixa e item de cartão), pelo id da origem. A data do item de cartão
// é a que o pôs na coluna: a competência dele ou o pagamento da fatura.
func origensDRE(ctx context.Context, tx pgx.Tx, lancamentos, baixas, cartao []uuid.UUID, porCompetencia bool) (map[uuid.UUID]DREParcela, error) {
	const doLancamento = `l.id, l.tipo, l.numero, l.descricao, coalesce(p.razao_social, p.nome, fu.nome, ''), lj.nome`
	const juncoes = ` JOIN lojas lj ON lj.id = l.loja_id LEFT JOIN pessoas p ON p.id = l.pessoa_id LEFT JOIN funcionarios fu ON fu.id = l.funcionario_id`
	out := map[uuid.UUID]DREParcela{}
	rows, err := tx.Query(ctx, `SELECT l.id, `+doLancamento+`, l.competencia FROM lancamentos l`+juncoes+` WHERE l.id = ANY($1)
		UNION ALL SELECT b.id, `+doLancamento+`, b.data FROM lancamento_baixas b JOIN lancamentos l ON l.id = b.lancamento_id`+juncoes+` WHERE b.id = ANY($2)
		UNION ALL SELECT i.id, NULL, CASE i.natureza WHEN 'estorno' THEN 'receber' ELSE 'pagar' END, 0, i.descricao, coalesce(p.razao_social, p.nome, c.nome, ''), lj.nome,
				CASE WHEN $4 THEN i.competencia ELSE coalesce(f.paga_em, i.competencia) END
			FROM cartao_itens i JOIN cartoes c ON c.id = i.cartao_id JOIN cartao_faturas f ON f.id = i.fatura_id JOIN lojas lj ON lj.id = i.loja_id
			LEFT JOIN pessoas p ON p.id = i.pessoa_id WHERE i.id = ANY($3)`,
		lancamentos, baixas, cartao, porCompetencia)
	if err != nil {
		return nil, err
	}
	var id uuid.UUID
	var p DREParcela
	var data time.Time
	_, err = pgx.ForEachRow(rows, []any{&id, &p.LancamentoID, &p.Tipo, &p.Numero, &p.Descricao, &p.EntidadeNome, &p.LojaNome, &data}, func() error {
		p.Data = data.Format("2006-01-02")
		out[id] = p
		p = DREParcela{}
		return nil
	})
	return out, err
}

// foraDoAlcance diz quais origens a pessoa não pode identificar. A DRE soma a empresa (ou as lojas) inteira, mas quem só vê a
// própria carteira em Contas a receber (PERM-05) não vê de quem é o resto, e quem não vê contas a pagar não vê as compras do
// cartão da empresa (a tela do cartão pede a mesma permissão). O valor continua, numa linha só, para a soma bater.
func foraDoAlcance(ctx context.Context, tx pgx.Tx, origens map[uuid.UUID]DREParcela) (map[uuid.UUID]bool, error) {
	pred, err := acesso.Escopo(ctx, tx, acesso.DomReceber, acesso.OpVer)
	if err != nil {
		return nil, err
	}
	verCartao := perms.Has(ctx, "financeiro.pagar.ver")
	out := map[uuid.UUID]bool{}
	var ids []uuid.UUID
	for id, p := range origens {
		switch {
		case p.LancamentoID == nil: // item de cartão
			out[id] = !verCartao
		case p.Tipo == Receber:
			ids = append(ids, *p.LancamentoID)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	c := db.NovasCondicoes()
	c.Add("l.id = ANY(?)", ids)
	pred.Aplicar(c, "l")
	rows, err := tx.Query(ctx, `SELECT l.id FROM lancamentos l WHERE `+strings.Join(c.Onde, " AND "), c.Args...)
	if err != nil {
		return nil, err
	}
	vistos := map[uuid.UUID]bool{}
	var id uuid.UUID
	if _, err := pgx.ForEachRow(rows, []any{&id}, func() error { vistos[id] = true; return nil }); err != nil {
		return nil, err
	}
	for id, p := range origens {
		if p.LancamentoID != nil && p.Tipo == Receber && !vistos[*p.LancamentoID] {
			out[id] = true
		}
	}
	return out, nil
}
