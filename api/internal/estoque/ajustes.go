package estoque

import (
	"context"
	"encoding/json"
	"fmt"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/edicao"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/fechamento"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/ordem"
	"nitrous/api/internal/platform/perms"
)

// ---------- Ajustes de estoque ----------

type ItemQtdInput struct {
	ItemID     uuid.UUID `json:"item_id" jsonschema:"id (uuid) do produto"`
	Quantidade string    `json:"quantidade" doc:"Aceita vírgula: 2,5"`
	CustoUnit  string    `json:"custo_unit,omitempty" required:"false" doc:"Vazio: custo do cadastro do produto"`
	// OE-26: só para produto que controla lote
	LoteID     *uuid.UUID `json:"lote_id,omitempty" required:"false" doc:"Saída: retira do lote escolhido (vazio: o sistema escolhe, FEFO ou FIFO do produto)"`
	Lote       string     `json:"lote,omitempty" required:"false" maxLength:"40" doc:"Entrada: código do lote (obrigatório se o produto controla lote)"`
	Validade   string     `json:"validade,omitempty" required:"false" doc:"Entrada: validade do lote, AAAA-MM-DD (obrigatória se o produto exige)"`
	Fabricacao string     `json:"fabricacao,omitempty" required:"false" doc:"Entrada: fabricação do lote, AAAA-MM-DD"`
}

type AjusteInput struct {
	Tipo        string `json:"tipo" enum:"entrada,saida" doc:"Entrada soma ao estoque da loja; saída retira" jsonschema:"Entrada soma ao estoque da loja; saída retira. Valores: entrada, saida"`
	Frete       string `json:"frete,omitempty" required:"false" jsonschema:"frete em reais, texto decimal, ex.: 12.50 (vírgula também é aceita; no máximo 2 casas)"`
	Observacoes string `json:"observacoes,omitempty" required:"false" maxLength:"2000" jsonschema:"observações do ajuste (até 2000 caracteres)"`
	// CorrecaoIntegridade (EST-03): o ajuste vem do «Gerar ajuste» da Integridade do estoque; os movimentos ficam marcados e o relatório não os soma.
	CorrecaoIntegridade bool           `json:"correcao_integridade,omitempty" required:"false" doc:"Marca o ajuste como correção do relatório Integridade do estoque (os movimentos não entram na soma do razão)" jsonschema:"Marca o ajuste como correção do relatório Integridade do estoque (os movimentos não entram na soma do razão)"`
	Itens               []ItemQtdInput `json:"itens" minItems:"1" maxItems:"500" jsonschema:"produtos e quantidades do ajuste (de 1 a 500)"`
}

type ItemMovido struct {
	ItemID     uuid.UUID  `json:"item_id"`
	FotoID     *uuid.UUID `json:"foto_id,omitempty" doc:"Foto principal do produto (GET /campo/foto/{id})"`
	Nome       string     `json:"nome"`
	Unidade    string     `json:"unidade"`
	Tipo       string     `json:"tipo,omitempty" required:"false"`
	Quantidade string     `json:"quantidade"`
	CustoUnit  string     `json:"custo_unit" sensivel:"custo"`
	Subtotal   string     `json:"subtotal"`
	// EST-02 (só nas transferências em dois passos)
	Ordem       int    `json:"ordem,omitempty" required:"false" doc:"Posição da linha na transferência"`
	QtdRecebida string `json:"qtd_recebida,omitempty" required:"false" doc:"Quantidade conferida no recebimento"`
	Motivo      string `json:"motivo,omitempty" required:"false" doc:"Motivo da divergência no recebimento"`
}

type Ajuste struct {
	ID          uuid.UUID    `json:"id"`
	Numero      int64        `json:"numero"`
	LojaID      uuid.UUID    `json:"loja_id"`
	LojaNome    string       `json:"loja_nome"`
	Tipo        string       `json:"tipo" enum:"entrada,saida,zerar"`
	MotivoPerda string       `json:"motivo_perda,omitempty" required:"false" doc:"OE-09: motivo, quando o ajuste é uma perda (saída por quebra, vencimento, furto, amostra ou uso interno)"`
	Frete       string       `json:"frete"`
	Total       string       `json:"total"`
	Observacoes string       `json:"observacoes"`
	FeitoPor    string       `json:"feito_por"`
	QtdItens    int          `json:"qtd_itens"`
	Itens       []ItemMovido `json:"itens,omitempty" required:"false"`
	CriadoEm    time.Time    `json:"criado_em"`
}

type FiltroAjustes struct {
	Periodo
	LojaID  string `query:"loja_id" doc:"Padrão: loja atual"`
	Tipo    string `query:"tipo" enum:"entrada,saida,zerar,"`
	Page    int    `query:"page" default:"1" minimum:"1"`
	PerPage int    `query:"per_page" minimum:"1" maximum:"500"`
}

// medidas lê os mesmos valores na proposta da IA e na gravação do ajuste.
func (in AjusteInput) medidas(f apperr.Fields, precisao num.Precisao) (decimal.Decimal, []uuid.UUID, []decimal.Decimal) {
	frete := dec(f, "frete", in.Frete)
	ids := make([]uuid.UUID, 0, len(in.Itens))
	qtds := make([]decimal.Decimal, len(in.Itens))
	for i, it := range in.Itens {
		ids = append(ids, it.ItemID)
		qtds[i] = precisao.QuantidadePositiva(f, fmt.Sprintf("itens.%d.quantidade", i), it.Quantidade)
	}
	return frete, ids, qtds
}

func (it ItemQtdInput) custoAjuste(f apperr.Fields, precisao num.Precisao, i int, padrao decimal.Decimal) decimal.Decimal {
	if strings.TrimSpace(it.CustoUnit) == "" {
		return padrao
	}
	return precisao.Unitario(f, fmt.Sprintf("itens.%d.custo_unit", i), it.CustoUnit)
}

// RecusarCustoAjuste barra o custo unitário preenchido por quem não vê o custo (entrada, saída e perda). Em branco vale o do cadastro.
func RecusarCustoAjuste(ctx context.Context, itens []ItemQtdInput) error {
	custos := make([]string, len(itens))
	for i, it := range itens {
		custos[i] = it.CustoUnit
	}
	return acesso.RecusarCusto(acesso.CustoOculto(ctx), custos...)
}

func (s *Service) CriarAjuste(ctx context.Context, in AjusteInput, conferir ...edicao.Conferencia) (Ajuste, error) {
	return s.criarAjuste(ctx, in, nil, conferir...)
}

// criarAjuste é o ajuste de entrada ou saída. Com motivo, é uma perda (OE-09): saída com origem "perda" e o motivo guardado.
func (s *Service) criarAjuste(ctx context.Context, in AjusteInput, motivo *uuid.UUID, conferir ...edicao.Conferencia) (Ajuste, error) {
	if err := perms.Require(ctx, "estoque.ajustes.criar"); err != nil {
		return Ajuste{}, err
	}
	if err := RecusarCustoAjuste(ctx, in.Itens); err != nil {
		return Ajuste{}, err
	}
	marca := in.CorrecaoIntegridade && motivo == nil
	if marca { // a marca tira o movimento da soma do razão: só quem vê o diagnóstico a usa, e a conferência abaixo exige a diferença
		if err := perms.Require(ctx, "relatorios.estoque.ver"); err != nil {
			return Ajuste{}, err
		}
	}
	loja := authctx.Atual(ctx).LojaID
	var out Ajuste
	err := idempotencia.Tx(ctx, s.db, &out, func(tx pgx.Tx) error {
		if err := fechamento.ConferirDia(ctx, tx, fechamento.Estoque, br.Hoje()); err != nil {
			return err
		}
		if err := edicao.ConferirTudo(ctx, tx, conferir); err != nil {
			return err
		}
		f := apperr.Fields{}
		precisao, err := num.LerPrecisao(ctx, tx)
		if err != nil {
			return err
		}
		frete, ids, qtds := in.medidas(f, precisao)
		if err := confere(ctx, tx, f, "itens", "produtos", ids...); err != nil {
			return err
		}
		var motivoNome string
		if motivo != nil {
			if err := confere(ctx, tx, f, "motivo_id", "motivos_perda_estoque", *motivo); err != nil {
				return err
			}
			if f["motivo_id"] == "" {
				if err := tx.QueryRow(ctx, `SELECT nome FROM motivos_perda_estoque WHERE id = $1`, *motivo).Scan(&motivoNome); err != nil {
					return err
				}
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		if marca {
			if err := conferirCorrecaoIntegridade(ctx, tx, loja, in.Tipo, ids, qtds); err != nil {
				return err
			}
		}
		info, err := carregarItensLoja(ctx, tx, loja, ids) // OE-21: o custo vigente da loja
		if err != nil {
			return err
		}
		lotes, err := lotesDosItens(ctx, tx, f, in.Tipo, in.Itens, qtds, ids)
		if err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		negativo, err := movimento.PermiteNegativo(ctx, tx)
		if err != nil {
			return err
		}
		numero, err := proximoNumero(ctx, tx, "ajuste", loja)
		if err != nil {
			return err
		}
		id := uuid.Must(uuid.NewV7())
		p := authctx.Atual(ctx)
		if _, err := tx.Exec(ctx, `INSERT INTO estoque_ajustes (id, tenant_id, loja_id, numero, tipo, frete, observacoes, created_by, ator_nome, motivo_id)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9)`, id, loja, numero, in.Tipo, frete, num.Nz(in.Observacoes), p.AtorID(), p.Nome, motivo); err != nil {
			return err
		}
		total := frete
		desc := map[string]string{"entrada": "Entrada realizada manualmente", "saida": "Saída realizada manualmente"}[in.Tipo]
		origem := "ajuste"
		if motivo != nil {
			desc, origem = "Perda ("+motivoNome+")", "perda"
		}
		if marca {
			desc += " (correção de integridade)"
		}
		if o := strings.TrimSpace(in.Observacoes); o != "" {
			desc += ": " + strings.SplitN(o, "\n", 2)[0]
		}
		variacao := decimal.Zero
		for i, it := range in.Itens {
			custo := it.custoAjuste(f, precisao, i, info[it.ItemID].custo)
			total = total.Add(qtds[i].Mul(custo))
			if _, err := tx.Exec(ctx, `INSERT INTO estoque_ajuste_itens (tenant_id, ajuste_id, ordem, item_id, tipo, quantidade, custo_unit) VALUES (app_tenant(), $1, $2, $3, $4, $5::numeric, $6::numeric)`,
				id, i+1, it.ItemID, in.Tipo, qtds[i].String(), custo.String()); err != nil {
				return err
			}
			saldo, err := movimento.Aplicar(ctx, tx, movimento.Mov{LojaID: loja, ItemID: it.ItemID, Tipo: in.Tipo, Qtd: qtds[i], Custo: custo,
				Origem: origem, OrigemID: &id, Numero: numero, Desc: desc, PermiteNegativo: negativo,
				Lotes: lotes[i].lotes, Lote: lotes[i].novo, ExigeLote: in.Tipo == movimento.Entrada, CorrecaoIntegridade: marca})
			if err != nil {
				return err
			}
			antes := saldo.Sub(qtds[i])
			if in.Tipo == movimento.Saida {
				antes = saldo.Add(qtds[i])
			}
			pct := decimal.NewFromInt(100)
			if !antes.IsZero() {
				pct = acesso.Percentual(qtds[i], antes.Abs())
			}
			variacao = decimal.Max(variacao, pct)
		}
		if err := f.Err(); err != nil {
			return err
		}
		if err := conferirAjuste(ctx, tx, loja, id, total, variacao); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE estoque_ajustes SET total = $2 WHERE id = $1`, id, total.Round(2)); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "ajuste_estoque", id, "criado", map[string]any{"numero": numero, "tipo": in.Tipo, "itens": len(in.Itens), "correcao_integridade": marca}); err != nil {
			return err
		}
		out, err = obterAjuste(ctx, tx, id)
		return err
	})
	return out, err
}

// ZerarEstoqueInput é o corpo de «zerar o estoque da loja».
type ZerarEstoqueInput struct {
	Observacoes string `json:"observacoes,omitempty" required:"false" maxLength:"2000" doc:"Observação do ajuste (até 2000 caracteres)"`
}

// ZerarEstoque cria um ajuste que leva todos os produtos da loja a saldo zero.
func (s *Service) ZerarEstoque(ctx context.Context, observacoes string) (Ajuste, error) {
	if err := perms.Require(ctx, "estoque.ajustes.zerar"); err != nil {
		return Ajuste{}, err
	}
	loja := authctx.Atual(ctx).LojaID
	var out Ajuste
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := fechamento.ConferirDia(ctx, tx, fechamento.Estoque, br.Hoje()); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT il.item_id, il.atual, `+movimento.CustoLojaSQL("il.loja_id")+`
			FROM item_lojas il JOIN itens i ON i.id = il.item_id
			WHERE il.loja_id = $1 AND il.atual <> 0 AND i.deleted_at IS NULL AND i.tipo = 'produto' AND NOT i.possui_variacoes ORDER BY i.nome FOR UPDATE OF il`, loja)
		if err != nil {
			return err
		}
		type linha struct {
			id           uuid.UUID
			atual, custo decimal.Decimal
		}
		var ls []linha
		for rows.Next() {
			var l linha
			if err := rows.Scan(&l.id, &l.atual, &l.custo); err != nil {
				rows.Close()
				return err
			}
			ls = append(ls, l)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(ls) == 0 {
			return apperr.Conflict("Todos os produtos desta loja já estão com estoque zero.")
		}
		numero, err := proximoNumero(ctx, tx, "ajuste", loja)
		if err != nil {
			return err
		}
		id := uuid.Must(uuid.NewV7())
		p := authctx.Atual(ctx)
		obs := strings.TrimSpace(observacoes)
		if obs == "" {
			obs = "Estoque zerado"
		}
		if _, err := tx.Exec(ctx, `INSERT INTO estoque_ajustes (id, tenant_id, loja_id, numero, tipo, observacoes, created_by, ator_nome)
			VALUES ($1, app_tenant(), $2, $3, 'zerar', $4, $5, $6)`, id, loja, numero, obs, p.AtorID(), p.Nome); err != nil {
			return err
		}
		total := decimal.Zero
		variacao := decimal.NewFromInt(100)
		for i, l := range ls {
			tipo := movimento.Saida
			if l.atual.IsNegative() {
				tipo = movimento.Entrada
			}
			q := l.atual.Abs()
			total = total.Add(q.Mul(l.custo))
			if _, err := tx.Exec(ctx, `INSERT INTO estoque_ajuste_itens (tenant_id, ajuste_id, ordem, item_id, tipo, quantidade, custo_unit) VALUES (app_tenant(), $1, $2, $3, $4, $5::numeric, $6::numeric)`,
				id, i+1, l.id, tipo, q.String(), l.custo.String()); err != nil {
				return err
			}
			if _, err := movimento.Aplicar(ctx, tx, movimento.Mov{LojaID: loja, ItemID: l.id, Tipo: tipo, Qtd: q, Custo: l.custo,
				Origem: "zerar", OrigemID: &id, Numero: numero, Desc: "Estoque zerado", PermiteNegativo: true}); err != nil {
				return err
			}
		}
		if err := conferirAjuste(ctx, tx, loja, id, total, variacao); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE estoque_ajustes SET total = $2 WHERE id = $1`, id, total.Round(2)); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "ajuste_estoque", id, "estoque_zerado", map[string]any{"numero": numero, "itens": len(ls)}); err != nil {
			return err
		}
		out, err = obterAjuste(ctx, tx, id)
		return err
	})
	return out, err
}

const ajusteCols = `a.id, a.numero, a.loja_id, l.nome, a.tipo, a.frete, a.total, coalesce(a.observacoes,''), coalesce(a.ator_nome,''),
	(SELECT count(*) FROM estoque_ajuste_itens x WHERE x.ajuste_id = a.id), a.created_at`

func scanAjuste(r pgx.Row) (Ajuste, error) {
	var a Ajuste
	var frete, total decimal.Decimal
	err := r.Scan(&a.ID, &a.Numero, &a.LojaID, &a.LojaNome, &a.Tipo, &frete, &total, &a.Observacoes, &a.FeitoPor, &a.QtdItens, &a.CriadoEm)
	a.Frete, a.Total = s2(frete), s2(total)
	return a, err
}

// ocultarCustosAjuste tira o custo unitário, o subtotal e o total do ajuste de quem não tem relatorios.custos.ver (S-08).
// Vale sempre, digitado ou vindo do catálogo (custo vazio = custo do cadastro, e o total o revelaria); o valor gravado
// não muda e a valorização do estoque segue usando-o.
func ocultarCustosAjuste(ctx context.Context, a *Ajuste) {
	if perms.PodeVerCustos(ctx) {
		return
	}
	a.Total = ""
	for i := range a.Itens {
		a.Itens[i].CustoUnit, a.Itens[i].Subtotal = "", ""
	}
}

func obterAjuste(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Ajuste, error) {
	a, err := scanAjuste(tx.QueryRow(ctx, `SELECT `+ajusteCols+` FROM estoque_ajustes a JOIN lojas l ON l.id = a.loja_id WHERE a.id = $1`, id))
	if err == pgx.ErrNoRows {
		return a, apperr.NotFound("Ajuste")
	}
	if err != nil {
		return a, err
	}
	if err := perms.RequireLoja(ctx, tx, a.LojaID); err != nil {
		return a, err
	}
	if err := tx.QueryRow(ctx, `SELECT coalesce(m.nome, '') FROM estoque_ajustes a LEFT JOIN motivos_perda_estoque m ON m.id = a.motivo_id WHERE a.id = $1`, id).Scan(&a.MotivoPerda); err != nil {
		return a, err
	}
	precisao, err := num.LerPrecisao(ctx, tx)
	if err != nil {
		return a, err
	}
	rows, err := tx.Query(ctx, `SELECT x.item_id, i.nome, coalesce(u.sigla,''), x.tipo, x.quantidade, x.custo_unit, `+anexo.FotoItem("i.id", "i.pai_id")+`
		FROM estoque_ajuste_itens x JOIN itens i ON i.id = x.item_id LEFT JOIN unidades u ON u.id = i.unidade_id WHERE x.ajuste_id = $1 ORDER BY x.ordem`, id)
	if err != nil {
		return a, err
	}
	a.Itens, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ItemMovido, error) {
		var it ItemMovido
		var q, c decimal.Decimal
		err := r.Scan(&it.ItemID, &it.Nome, &it.Unidade, &it.Tipo, &q, &c, &it.FotoID)
		it.Quantidade, it.CustoUnit, it.Subtotal = q.String(), precisao.UnitarioTexto(c), s2(q.Mul(c))
		return it, err
	})
	ocultarCustosAjuste(ctx, &a)
	return a, err
}

func (s *Service) ObterAjuste(ctx context.Context, id uuid.UUID) (Ajuste, error) {
	if err := perms.Require(ctx, "estoque.ajustes.ver"); err != nil {
		return Ajuste{}, err
	}
	var a Ajuste
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) { a, err = obterAjuste(ctx, tx, id); return })
	return a, err
}

func (s *Service) ListarAjustes(ctx context.Context, fl FiltroAjustes) (Pagina[Ajuste], error) {
	if err := perms.Require(ctx, "estoque.ajustes.ver"); err != nil {
		return Pagina[Ajuste]{}, err
	}
	page, per := s.paginar(ctx, fl.Page, fl.PerPage)
	out := Pagina[Ajuste]{Items: []Ajuste{}, Page: page, PerPage: per}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := lojaDe(ctx, tx, fl.LojaID)
		if err != nil {
			return err
		}
		de, ate, err := fl.limites()
		if err != nil {
			return err
		}
		base := ` FROM estoque_ajustes a JOIN lojas l ON l.id = a.loja_id WHERE a.loja_id = $1 AND ($2 = '' OR a.tipo = $2)`
		per := ` AND ($3::date IS NULL OR a.created_at >= $3::date) AND ($4::date IS NULL OR a.created_at < $4::date)`
		if err := tx.QueryRow(ctx, `SELECT count(*)`+base+per, loja, fl.Tipo, de, ate).Scan(&out.Total); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT max(a.created_at)`+base, loja, fl.Tipo).Scan(&out.UltimoEm); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+ajusteCols+base+per+` ORDER BY a.created_at DESC`+db.Janela{Page: page, Per: out.PerPage}.SQL(), loja, fl.Tipo, de, ate)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Ajuste, error) {
			a, err := scanAjuste(r)
			ocultarCustosAjuste(ctx, &a)
			return a, err
		})
		return err
	})
	return out, err
}

// loteLinha é o lote de uma linha de ajuste ou transferência (OE-26).
type loteLinha struct {
	lotes []movimento.LoteQtd
	novo  *movimento.NovoLote
}

// lotesDosItens valida e monta, por linha, o lote que o usuário escolheu (saída) ou digitou (entrada). Produto que não controla lote
// ignora os campos de lote; os erros vão no campo da linha (itens.N.lote, itens.N.validade).
func lotesDosItens(ctx context.Context, tx pgx.Tx, f apperr.Fields, tipo string, itens []ItemQtdInput, qtds []decimal.Decimal, ids []uuid.UUID) ([]loteLinha, error) {
	infos, err := movimento.InfoLotes(ctx, tx, ids...)
	if err != nil {
		return nil, err
	}
	out := make([]loteLinha, len(itens))
	for i, it := range itens {
		il := infos[it.ItemID]
		if !il.Controla {
			continue
		}
		campo := fmt.Sprintf("itens.%d.", i)
		if tipo == movimento.Entrada {
			out[i].novo = loteInformado(f, campo, il, true, it.Lote, it.Validade, it.Fabricacao)
			continue
		}
		if it.LoteID != nil {
			out[i].lotes = []movimento.LoteQtd{{LoteID: *it.LoteID, Qtd: qtds[i]}}
		}
	}
	return out, nil
}

// conferirCorrecaoIntegridade (EST-03): o ajuste marcado só vale para levar o saldo à soma do razão. Para cada produto, a diferença
// (saldo − soma dos movimentos sem marca, a mesma conta do relatório) precisa existir, a quantidade tem de ser igual a ela e o tipo
// acompanha o sinal (entrada quando o saldo está abaixo da soma). Sem isso a marca esconderia uma divergência de verdade.
func conferirCorrecaoIntegridade(ctx context.Context, tx pgx.Tx, loja uuid.UUID, tipo string, ids []uuid.UUID, qtds []decimal.Decimal) error {
	pedido := map[uuid.UUID]decimal.Decimal{}
	for i, id := range ids {
		pedido[id] = pedido[id].Add(qtds[i])
	}
	for _, id := range ordem.UUIDs(pedido) { // ordem fixa: trava os saldos (FOR UPDATE) sempre na mesma ordem, sem deadlock (ROB-79)
		q := pedido[id]
		var saldo decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT atual FROM item_lojas WHERE item_id = $1 AND loja_id = $2 FOR UPDATE`, id, loja).Scan(&saldo); err != nil {
			return apperr.InvalidMsg("A correção de integridade só vale para um produto com saldo e movimentos nesta loja.")
		}
		soma, n, err := movimento.SomaRazao(ctx, tx, loja, id)
		if err != nil {
			return err
		}
		dif := soma.Sub(saldo) // positivo: falta saldo (entrada); negativo: sobra (saída)
		if n == 0 || dif.IsZero() {
			return apperr.InvalidMsg("Não há diferença de integridade neste produto e loja: use o ajuste comum.")
		}
		if (dif.IsPositive() && tipo != movimento.Entrada) || (dif.IsNegative() && tipo != movimento.Saida) {
			return apperr.InvalidMsg("O tipo do ajuste não corresponde à diferença: a correção é uma " + map[bool]string{true: "entrada", false: "saída"}[dif.IsPositive()] + ".")
		}
		if !q.Equal(dif.Abs()) {
			return apperr.InvalidMsg("A quantidade da correção precisa ser igual à diferença do relatório (" + dif.Abs().String() + ").")
		}
	}
	return nil
}

// ValorAjuste calcula o valor a custo para conferir a alçada antes da gravação.
func ValorAjuste(ctx context.Context, tx pgx.Tx, raw json.RawMessage) (decimal.Decimal, error) {
	var in AjusteInput
	if err := json.Unmarshal(raw, &in); err != nil {
		return decimal.Zero, err
	}
	f := apperr.Fields{}
	precisao, err := num.LerPrecisao(ctx, tx)
	if err != nil {
		return decimal.Zero, err
	}
	frete, ids, qtds := in.medidas(f, precisao)
	if err := confere(ctx, tx, f, "itens", "produtos", ids...); err != nil {
		return decimal.Zero, err
	}
	if err := f.Err(); err != nil {
		return decimal.Zero, err
	}
	info, err := carregarItensLoja(ctx, tx, authctx.Atual(ctx).LojaID, ids)
	if err != nil {
		return decimal.Zero, err
	}
	// A alçada considera o valor absoluto de cada parcela, sem compensar sinais.
	total := frete.Abs()
	for i, it := range in.Itens {
		custo := it.custoAjuste(f, precisao, i, info[it.ItemID].custo)
		total = total.Add(qtds[i].Mul(custo.Abs()))
	}
	return total, f.Err()
}

func conferirAjuste(ctx context.Context, tx pgx.Tx, loja, id uuid.UUID, total, variacao decimal.Decimal) error {
	return acesso.ConferirMedidas(ctx, tx, loja, id, acesso.Valor("estoque.ajuste_valor", total.Round(2)), acesso.Valor("estoque.ajuste_qtd_pct", variacao))
}
