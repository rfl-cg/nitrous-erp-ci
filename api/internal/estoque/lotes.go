package estoque

import (
	"context"
	"fmt"
	"nitrous/api/internal/estoque/lotesql"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/db"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/perms"
)

// ---------- Lote e validade (OE-26) ----------
// O saldo por lote mora em item_lote_lojas e muda só por movimento.Aplicar. Aqui ficam a leitura (estoque por lote, «A vencer»,
// sugestão de saída), a correção das datas de um lote e os auxiliares das entradas que informam lote.

const permLotesVer = "estoque.movimentacoes.ver|relatorios.estoque.ver|estoque.ajustes.ver"

// LoteSaldo é o saldo de um lote numa loja.
type LoteSaldo struct {
	AtualizadoEm   time.Time  `json:"atualizado_em"`
	ID             uuid.UUID  `json:"id"`
	ItemID         uuid.UUID  `json:"item_id"`
	ItemCodigo     string     `json:"item_codigo"`
	ItemNome       string     `json:"item_nome"`
	Unidade        string     `json:"unidade"`
	Grupo          string     `json:"grupo"`
	Codigo         string     `json:"codigo" doc:"Código do lote"`
	Fabricacao     string     `json:"fabricacao" doc:"AAAA-MM-DD, vazio se não informada"`
	Validade       string     `json:"validade" doc:"AAAA-MM-DD, vazio se o lote não tem validade"`
	DiasParaVencer *int       `json:"dias_para_vencer" doc:"Negativo = venceu há tantos dias; vazio sem validade"`
	Situacao       string     `json:"situacao" enum:"vencido,vence_logo,ok,sem_validade" doc:"vence_logo: dentro do prazo de aviso do produto"`
	LojaID         uuid.UUID  `json:"loja_id"`
	LojaNome       string     `json:"loja_nome"`
	Saldo          string     `json:"saldo"`
	AlertaDias     int        `json:"alerta_dias"`
	CustoUnit      string     `json:"custo_unit" doc:"Vazio sem relatorios.custos.ver (S-08)" sensivel:"custo"`
	Valor          string     `json:"valor" doc:"Saldo × custo; vazio sem relatorios.custos.ver (S-08)"`
	FotoID         *uuid.UUID `json:"foto_id,omitempty" required:"false" doc:"Foto principal do produto"`
}

// ResumoLotes são os cartões da tela «A vencer» (a loja e o grupo filtrados, sem o prazo).
type ResumoLotes struct {
	Vencidos      int    `json:"vencidos" doc:"Lotes vencidos com saldo"`
	VencidosQtd   string `json:"vencidos_qtd"`
	VencidosValor string `json:"vencidos_valor" doc:"Vazio sem relatorios.custos.ver"`
	Vencem30      int    `json:"vencem_30" doc:"Lotes que vencem em até 30 dias (ainda não vencidos)"`
	Vencem30Qtd   string `json:"vencem_30_qtd"`
	Vencem30Valor string `json:"vencem_30_valor"`
	Vencem60      int    `json:"vencem_60" doc:"Lotes que vencem em até 60 dias (inclui os de 30)"`
	Vencem60Qtd   string `json:"vencem_60_qtd"`
	Vencem60Valor string `json:"vencem_60_valor"`
	ValorEmRisco  string `json:"valor_em_risco" doc:"Vencidos mais os que vencem em até 60 dias; vazio sem relatorios.custos.ver"`
	ControlamLote int    `json:"controlam_lote" doc:"Produtos que controlam lote (0 = o estado vazio da tela)"`
}

type ListaLotes struct {
	Items   []LoteSaldo `json:"items"`
	Total   int         `json:"total"`
	Page    int         `json:"page"`
	PerPage int         `json:"per_page"`
	Resumo  ResumoLotes `json:"resumo"`
}

type FiltroLotes struct {
	LojaID    string `query:"loja_id" doc:"Padrão: loja atual"`
	ItemID    string `query:"item_id" doc:"Só os lotes deste produto"`
	GrupoID   string `query:"grupo_id" doc:"Só os produtos deste grupo"`
	Q         string `query:"q" doc:"Produto (nome, código) ou código do lote"`
	Situacao  string `query:"situacao" enum:"vencido,vence_logo,ok,sem_validade," doc:"Vazio: todas"`
	PrazoDias int    `query:"prazo_dias" default:"-1" minimum:"-1" maximum:"3650" doc:"Somente os que vencem no prazo informado em dias (e os vencidos); -1 = sem limite"`
	Todos     bool   `query:"todos" doc:"Inclui os lotes sem saldo na loja (LOT-02: localizar o lote já vendido para rastreamento)"`
	Page      int    `query:"page" default:"1" minimum:"1"`
	PerPage   int    `query:"per_page" minimum:"1" maximum:"500"`
}

const sqlSituacaoLote = `CASE WHEN l.validade IS NULL THEN 'sem_validade' WHEN l.validade < $1::date THEN 'vencido'
	WHEN l.validade - $1::date <= i.lote_alerta_dias THEN 'vence_logo' ELSE 'ok' END`

// ListarLotes devolve o saldo por lote da loja (só lotes com saldo), do que vence primeiro ao que vence por último.
func (s *Service) ListarLotes(ctx context.Context, fl FiltroLotes) (ListaLotes, error) {
	if err := perms.Require(ctx, permLotesVer); err != nil {
		return ListaLotes{}, err
	}
	page, per := s.paginar(ctx, fl.Page, fl.PerPage)
	out := ListaLotes{Items: []LoteSaldo{}, Page: page, PerPage: per}
	custos := perms.PodeVerCustos(ctx)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := lojaDe(ctx, tx, fl.LojaID)
		if err != nil {
			return err
		}
		hoje := br.Hoje()
		f := apperr.Fields{}
		item, grupo := db.IDPtrFiltro(f, "item_id", fl.ItemID), db.IDPtrFiltro(f, "grupo_id", fl.GrupoID)
		if err := f.Err(); err != nil {
			return err
		}
		q := strings.TrimSpace(fl.Q)
		base := ` FROM ` + lotesql.De + `
			LEFT JOIN unidades u ON u.id = i.unidade_id LEFT JOIN grupos_produtos g ON g.id = i.grupo_id
			WHERE ll.loja_id = $2 AND (ll.atual > 0 OR $10) AND ` + lotesql.Ativo + ` AND ($3::uuid IS NULL OR i.id = $3) AND ($4::uuid IS NULL OR i.grupo_id = $4)
			AND ($5 = '' OR i.busca LIKE $7 OR upper(l.codigo) LIKE upper($6))`
		args := []any{hoje, loja, item, grupo, br.Normalize(q), db.Contem(q), db.Contem(br.Normalize(q))}
		filtro := fmt.Sprintf(` AND ($8 = '' OR %s = $8) AND ($9 < 0 OR l.validade <= $1::date + $9)`, sqlSituacaoLote)
		fargs := append(append([]any{}, args...), fl.Situacao, fl.PrazoDias, fl.Todos)
		if err := tx.QueryRow(ctx, `SELECT count(*)`+base+filtro, fargs...).Scan(&out.Total); err != nil {
			return err
		}
		// x:ok sql: sqlSituacaoLote é constante do pacote; filtro é literal com $n; janela por inteiros
		rows, err := tx.Query(ctx, fmt.Sprintf(`SELECT l.id, i.id, i.codigo, i.nome, coalesce(u.sigla, ''), coalesce(g.nome, ''), l.codigo, l.fabricacao, l.validade,
				CASE WHEN l.validade IS NULL THEN NULL ELSE l.validade - $1::date END, %s, lo.id, lo.nome, ll.atual, i.lote_alerta_dias,
				`+movimento.CustoLojaSQL("lo.id")+", l.updated_at", sqlSituacaoLote)+base+filtro+
			` ORDER BY l.validade NULLS LAST, i.nome, l.codigo`+db.Janela{Page: page, Per: per}.SQL(), fargs...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var x LoteSaldo
			var fab, val *time.Time
			var saldo, custo decimal.Decimal
			if err := rows.Scan(&x.ID, &x.ItemID, &x.ItemCodigo, &x.ItemNome, &x.Unidade, &x.Grupo, &x.Codigo, &fab, &val, &x.DiasParaVencer, &x.Situacao,
				&x.LojaID, &x.LojaNome, &saldo, &x.AlertaDias, &custo, &x.AtualizadoEm); err != nil {
				return err
			}
			x.Fabricacao, x.Validade, x.Saldo = dstr(fab), dstr(val), saldo.String()
			if custos {
				x.CustoUnit, x.Valor = custo.StringFixed(2), saldo.Mul(custo).StringFixed(2)
			}
			out.Items = append(out.Items, x)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if err := anexo.PreencherFotos(ctx, tx, out.Items, func(l *LoteSaldo) (uuid.UUID, **uuid.UUID) { return l.ItemID, &l.FotoID }); err != nil {
			return err
		}
		return resumirLotes(ctx, tx, args, custos, &out.Resumo)
	})
	return out, err
}

func resumirLotes(ctx context.Context, tx pgx.Tx, args []any, custos bool, r *ResumoLotes) error {
	base := ` FROM item_lote_lojas ll JOIN item_lotes l ON l.id = ll.lote_id JOIN itens i ON i.id = l.item_id
		WHERE ll.loja_id = $2 AND ` + lotesql.ComSaldo + ` AND ($3::uuid IS NULL OR i.id = $3) AND ($4::uuid IS NULL OR i.grupo_id = $4)
		AND ($5 = '' OR i.busca LIKE $7 OR upper(l.codigo) LIKE upper($6)) AND l.validade IS NOT NULL`
	valor := `ll.atual * ` + movimento.CustoLojaSQL("ll.loja_id") // OE-21: pelo custo da loja
	var vq, v30q, v60q, vv, v30v, v60v decimal.Decimal
	err := tx.QueryRow(ctx, `SELECT
		count(*) FILTER (WHERE l.validade < $1::date), coalesce(sum(ll.atual) FILTER (WHERE l.validade < $1::date), 0), coalesce(sum(`+valor+`) FILTER (WHERE l.validade < $1::date), 0),
		count(*) FILTER (WHERE l.validade >= $1::date AND l.validade <= $1::date + 30), coalesce(sum(ll.atual) FILTER (WHERE l.validade >= $1::date AND l.validade <= $1::date + 30), 0),
		coalesce(sum(`+valor+`) FILTER (WHERE l.validade >= $1::date AND l.validade <= $1::date + 30), 0),
		count(*) FILTER (WHERE l.validade >= $1::date AND l.validade <= $1::date + 60), coalesce(sum(ll.atual) FILTER (WHERE l.validade >= $1::date AND l.validade <= $1::date + 60), 0),
		coalesce(sum(`+valor+`) FILTER (WHERE l.validade >= $1::date AND l.validade <= $1::date + 60), 0)`+base, args...).
		Scan(&r.Vencidos, &vq, &vv, &r.Vencem30, &v30q, &v30v, &r.Vencem60, &v60q, &v60v)
	if err != nil {
		return err
	}
	r.VencidosQtd, r.Vencem30Qtd, r.Vencem60Qtd = vq.String(), v30q.String(), v60q.String()
	if custos {
		r.VencidosValor, r.Vencem30Valor, r.Vencem60Valor = vv.StringFixed(2), v30v.StringFixed(2), v60v.StringFixed(2)
		r.ValorEmRisco = vv.Add(v60v).StringFixed(2)
	}
	return tx.QueryRow(ctx, `SELECT count(*) FROM itens WHERE controla_lote AND deleted_at IS NULL`).Scan(&r.ControlamLote)
}

// ---------- Sugestão de saída (FEFO ou FIFO) ----------

type LoteOpcao struct {
	ID             uuid.UUID `json:"id"`
	Codigo         string    `json:"codigo"`
	Validade       string    `json:"validade"`
	DiasParaVencer *int      `json:"dias_para_vencer"`
	Situacao       string    `json:"situacao" enum:"vencido,vence_logo,ok,sem_validade"`
	Saldo          string    `json:"saldo"`
	Bloqueado      bool      `json:"bloqueado" doc:"Vencido e o produto bloqueia a venda: não pode ser escolhido"`
	Sugerido       string    `json:"sugerido" doc:"Quantidade sugerida deste lote (0 = nenhuma)"`
}

type SugestaoLotes struct {
	Controla   bool        `json:"controla" doc:"O produto controla lote; falso = não há o que escolher"`
	ItemNome   string      `json:"item_nome"`
	Saida      string      `json:"saida" enum:"fefo,fifo,"`
	Vencido    string      `json:"vencido" enum:"bloquear,avisar,"`
	Quantidade string      `json:"quantidade"`
	Lotes      []LoteOpcao `json:"lotes" doc:"Lotes com saldo na loja, na ordem de saída do produto"`
	Sugerido   string      `json:"sugerido" doc:"Total sugerido"`
	Falta      string      `json:"falta" doc:"Quantidade não coberta pela sugestão"`
	Aviso      string      `json:"aviso" doc:"Por que a sugestão não cobre tudo (lote vencido bloqueado, saldo insuficiente)"`
}

type FiltroSugestaoLotes struct {
	ItemID     string `query:"item_id"`
	LojaID     string `query:"loja_id" doc:"Padrão: loja atual"`
	Quantidade string `query:"quantidade" doc:"Quantidade a sair (vazio: só listar os lotes)"`
	Uso        string `query:"uso" enum:"venda,saida," default:"venda" doc:"venda bloqueia lote vencido conforme o produto; saida (ajuste, perda) não"`
}

// SugerirLotes lista os lotes de um produto na loja e diz, para a quantidade, de que lotes a saída sai (FEFO ou FIFO do produto).
func (s *Service) SugerirLotes(ctx context.Context, fl FiltroSugestaoLotes) (SugestaoLotes, error) {
	if err := perms.Require(ctx, permLotesVer+"|vendas.vendas.ver|vendas.orcamentos.ver|vendas.vendas.criar|vendas.orcamentos.criar"); err != nil {
		return SugestaoLotes{}, err
	}
	out := SugestaoLotes{Lotes: []LoteOpcao{}, Quantidade: "0", Sugerido: "0", Falta: "0"}
	var item uuid.UUID
	var qtd decimal.Decimal
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// a loja vem antes de qualquer outra validação: quem não tem acesso a ela não descobre nada do produto
		loja, err := lojaDe(ctx, tx, fl.LojaID)
		if err != nil {
			return err
		}
		item, err = uuid.Parse(fl.ItemID)
		if err != nil {
			return apperr.Invalid(map[string]string{"item_id": "Produto inválido."})
		}
		f := apperr.Fields{}
		qtd = dec(f, "quantidade", fl.Quantidade)
		if err := f.Err(); err != nil {
			return err
		}
		infos, err := movimento.InfoLotes(ctx, tx, item)
		if err != nil {
			return err
		}
		il, ok := infos[item]
		if !ok {
			return apperr.NotFound("Produto")
		}
		nome, achou, err := db.NomeDeComExcluidos(ctx, tx, "itens", item)
		if err == nil && !achou {
			err = pgx.ErrNoRows
		}
		if err != nil {
			return err
		}
		out.ItemNome = nome
		out.Controla = il.Controla
		if !il.Controla {
			return nil
		}
		out.Saida, out.Vencido, out.Quantidade = il.Saida, il.Vencido, qtd.String()
		ordem := "l.validade NULLS LAST, l.created_at, l.codigo"
		if il.Saida == "fifo" {
			ordem = "l.created_at, l.codigo"
		}
		// x:ok sql: sqlSituacaoLote é constante do pacote; ordem escolhida entre dois literais (fifo ou validade)
		rows, err := tx.Query(ctx, fmt.Sprintf(`SELECT l.id, l.codigo, l.validade, CASE WHEN l.validade IS NULL THEN NULL ELSE l.validade - $3::date END, %s, ll.atual,
				l.validade IS NOT NULL AND l.validade < $3::date
			FROM item_lote_lojas ll JOIN item_lotes l ON l.id = ll.lote_id JOIN itens i ON i.id = l.item_id
			WHERE l.item_id = $1 AND ll.loja_id = $2 AND ll.atual > 0 ORDER BY `+ordem, strings.ReplaceAll(sqlSituacaoLote, "$1", "$3")), item, loja, br.Hoje())
		if err != nil {
			return err
		}
		defer rows.Close()
		restante, soma := qtd, decimal.Zero
		bloqueia := fl.Uso != "saida" && il.Vencido == "bloquear"
		pulado := ""
		for rows.Next() {
			var o LoteOpcao
			var val *time.Time
			var saldo decimal.Decimal
			var vencido bool
			if err := rows.Scan(&o.ID, &o.Codigo, &val, &o.DiasParaVencer, &o.Situacao, &saldo, &vencido); err != nil {
				return err
			}
			o.Validade, o.Saldo, o.Sugerido = dstr(val), saldo.String(), "0"
			if bloqueia && vencido {
				o.Bloqueado = true
				if pulado == "" {
					pulado = o.Codigo
				}
			} else if restante.IsPositive() {
				q := decimal.Min(restante, saldo)
				o.Sugerido = q.String()
				restante, soma = restante.Sub(q), soma.Add(q)
			}
			out.Lotes = append(out.Lotes, o)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		out.Sugerido, out.Falta = soma.String(), restante.String()
		if restante.IsPositive() {
			if pulado != "" {
				out.Aviso = fmt.Sprintf("Lote %s vencido: venda bloqueada pela regra do produto. Escolha outro lote ou dê baixa como perda.", pulado)
			} else {
				out.Aviso = fmt.Sprintf("Os lotes têm apenas %s: faltam %s.", soma.String(), restante.String())
			}
		}
		return nil
	})
	return out, err
}

// ---------- Corrigir as datas de um lote ----------

type LoteDatasInput struct {
	edicao.Precondicao
	Fabricacao string `json:"fabricacao,omitempty" required:"false" doc:"AAAA-MM-DD; vazio remove"`
	Validade   string `json:"validade,omitempty" required:"false" doc:"AAAA-MM-DD; vazio remove (o produto pode exigir validade)"`
}

type LoteDatas struct {
	AtualizadoEm time.Time `json:"atualizado_em"`
	ID           uuid.UUID `json:"id"`
	ItemID       uuid.UUID `json:"item_id"`
	Codigo       string    `json:"codigo"`
	Fabricacao   string    `json:"fabricacao"`
	Validade     string    `json:"validade"`
}

// AtualizarLote corrige a fabricação e a validade de um lote (o código não muda: movimentos e documentos o referenciam).
func (s *Service) AtualizarLote(ctx context.Context, id uuid.UUID, in LoteDatasInput) (LoteDatas, error) {
	if err := perms.Require(ctx, "estoque.ajustes.criar"); err != nil {
		return LoteDatas{}, err
	}
	var out LoteDatas
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		f := apperr.Fields{}
		fab, val := data(f, "fabricacao", in.Fabricacao, false), data(f, "validade", in.Validade, false)
		if fab != nil && val != nil && val.Before(*fab) {
			f.Add("validade", "A validade não pode ser antes da fabricação.")
		}
		var obrig bool
		var fabAntes, valAntes *time.Time
		err := tx.QueryRow(ctx, `SELECT l.item_id, l.codigo, i.lote_validade_obrigatoria, l.fabricacao, l.validade, l.updated_at FROM item_lotes l JOIN itens i ON i.id = l.item_id WHERE l.id = $1 FOR UPDATE OF l`, id).
			Scan(&out.ItemID, &out.Codigo, &obrig, &fabAntes, &valAntes, &out.AtualizadoEm)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Lote")
		}
		if err != nil {
			return err
		}
		if err := exigirLojaDoLote(ctx, tx, id, out.ItemID); err != nil {
			return err
		}
		if err := edicao.Conferir(in.Versao, out.AtualizadoEm); err != nil {
			return err
		}
		if obrig && val == nil && strings.TrimSpace(in.Validade) == "" && f["validade"] == "" {
			f.Add("validade", "Este produto exige validade no lote.")
		}
		if err := f.Err(); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `UPDATE item_lotes SET fabricacao = $2, validade = $3 WHERE id = $1 RETURNING updated_at`, id, fab, val).Scan(&out.AtualizadoEm); err != nil {
			return err
		}
		out.ID, out.Fabricacao, out.Validade = id, dstr(fab), dstr(val)
		// de/para (OE-07): só as datas que mudaram
		mud := map[string]audit.Mudanca{}
		if dstr(fabAntes) != out.Fabricacao {
			mud["fabricacao"] = audit.Mudanca{De: dstr(fabAntes), Para: out.Fabricacao}
		}
		if dstr(valAntes) != out.Validade {
			mud["validade"] = audit.Mudanca{De: dstr(valAntes), Para: out.Validade}
		}
		return audit.Log(ctx, tx, "lote", id, "editado", map[string]any{"codigo": out.Codigo, "fabricacao": out.Fabricacao, "validade": out.Validade, "mudancas": mud})
	})
	return out, err
}

// exigirLojaDoLote recusa (403) quem não tem acesso a nenhuma das lojas em que o lote tem saldo (S-04); um lote sem saldo em loja
// nenhuma vale pelas lojas do produto.
func exigirLojaDoLote(ctx context.Context, tx pgx.Tx, loteID, itemID uuid.UUID) error {
	permitidas, todas, err := perms.Lojas(ctx, tx)
	if err != nil || todas {
		return err
	}
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT CASE WHEN EXISTS (SELECT 1 FROM item_lote_lojas WHERE lote_id = $1 AND atual > 0)
			THEN EXISTS (SELECT 1 FROM item_lote_lojas WHERE lote_id = $1 AND atual > 0 AND loja_id = ANY($3))
			ELSE EXISTS (SELECT 1 FROM item_lojas WHERE item_id = $2 AND loja_id = ANY($3)) END`, loteID, itemID, permitidas).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return apperr.SemAcessoLoja()
	}
	return nil
}

// ---------- Auxiliares das entradas que informam lote ----------

// loteInformado lê, de uma linha de entrada (compra, recebimento, ajuste, XML), o lote que o usuário digitou. Só vale para produto que
// controla lote; com `exige`, falta de lote ou de validade (se o produto a exige) vira erro no campo. campo é o prefixo (ex.: "itens.2.").
func loteInformado(f apperr.Fields, campo string, il movimento.InfoLote, exige bool, codigo, validade, fabricacao string) *movimento.NovoLote {
	if !il.Controla {
		return nil
	}
	cod := movimento.NormalizarCodigo(codigo)
	val, fab := data(f, campo+"validade", validade, false), data(f, campo+"fabricacao", fabricacao, false)
	if cod == "" {
		if exige {
			f.Add(campo+"lote", "Informe o lote.")
		}
		return nil
	}
	if movimento.CodigoLoteLongo(cod) {
		f.Add(campo+"lote", "O lote tem no máximo 40 caracteres.")
	}
	if exige && il.ValidadeObrigatoria && val == nil && f[campo+"validade"] == "" {
		f.Add(campo+"validade", "Informe a validade.")
	}
	if fab != nil && val != nil && val.Before(*fab) {
		f.Add(campo+"validade", "A validade não pode ser antes da fabricação.")
	}
	return &movimento.NovoLote{Codigo: cod, Fabricacao: fab, Validade: val}
}
