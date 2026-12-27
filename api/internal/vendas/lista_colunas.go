package vendas

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/devolucao"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Colunas opcionais da lista de orçamentos e vendas (Rafael, 02/12/2026). A lista só calcula o que o parâmetro `colunas`
// pede, e cada coluna é uma consulta em lote pelos ids da página (índices por pedido_id), sem mexer na consulta principal.
const (
	colNota      = "nfe"
	colPagamento = "pagamento"
	colEntrega   = "separacao"
	colOrigem    = "origem"
	colItens     = "itens"
	colMargem    = "margem"
	colAtividade = "atividade"
)

type colunasPedido map[string]bool

// lerColunas separa a lista (ex.: "nfe,pagamento"); o que não existe é ignorado. A margem só vale para quem vê custo.
func lerColunas(ctx context.Context, csv string) colunasPedido {
	out := colunasPedido{}
	for _, c := range strings.Split(csv, ",") {
		switch c = strings.TrimSpace(c); c {
		case colNota, colPagamento, colEntrega, colOrigem, colItens, colMargem, colAtividade:
			out[c] = true
		}
	}
	if out[colMargem] && !podeVerCusto(ctx) {
		delete(out, colMargem) // OE-03: custo, lucro e margem só com relatorios.custos.ver
	}
	return out
}

// NotaListaPedido é a nota fiscal (NF-e ou NFC-e) ligada ao pedido, para a coluna da lista.
type NotaListaPedido struct {
	ID     uuid.UUID `json:"id"`
	Modelo int       `json:"modelo" enum:"55,65" doc:"55 = NF-e, 65 = NFC-e"`
	Serie  int       `json:"serie"`
	Numero int64     `json:"numero"`
	Status string    `json:"status" enum:"rascunho,processando,autorizada,rejeitada,cancelada,denegada,inutilizada"`
	Rotulo string    `json:"rotulo"`
	// X-33: mesmo selo das telas de notas.
	ComAlerta bool `json:"com_alerta" doc:"Autorizada com alerta da SEFAZ (cStat 120): a situação continua autorizada"`
}

// PagamentoListaPedido resume o recebimento: pelos lançamentos do financeiro da venda, ou, sem eles, pelas parcelas do documento.
type PagamentoListaPedido struct {
	Situacao string   `json:"situacao" enum:"pago,parcial,aberto,previsto" doc:"previsto = apenas as parcelas combinadas (orçamento)"`
	Total    string   `json:"total"`
	Pago     string   `json:"pago"`
	Restante string   `json:"restante"`
	Formas   []string `json:"formas"`
	Parcelas int      `json:"parcelas"`
	NoFinanc bool     `json:"no_financeiro" doc:"Os valores vêm dos lançamentos do Financeiro (e não apenas das parcelas do documento)"`
}

// EntregaListaPedido é a situação da separação e da entrega (carga do módulo Entregas) da venda.
type EntregaListaPedido struct {
	Status    string    `json:"status" enum:"a_separar,separado,em_rota,entregue,nao_entregue"`
	Rotulo    string    `json:"rotulo"`
	EntregaID uuid.UUID `json:"entrega_id"`
	Numero    int64     `json:"numero"`
}

// AtividadeListaPedido é o último fato registrado do pedido (auditoria, envios ao cliente, aceite e abertura do link da proposta).
type AtividadeListaPedido struct {
	Tipo  string    `json:"tipo" doc:"criado, editado, situacao, venda_gerada, enviado, falha_envio, assinado, aberto, agrupado, outro"`
	Verbo string    `json:"verbo" doc:"Ex.: editado, enviado ao cliente, cliente assinou"`
	Ator  string    `json:"ator" doc:"Responsável (vazio para o cliente ou o sistema)"`
	Em    time.Time `json:"em"`
}

// ---------- carga em lote ----------

// carregarColunas preenche, nos resumos da página, as colunas pedidas. Uma consulta por coluna, todas por pedido_id.
func carregarColunas(ctx context.Context, tx pgx.Tx, etapa string, cols colunasPedido, itens []PedidoResumo) error {
	if len(cols) == 0 || len(itens) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(itens))
	pos := make(map[uuid.UUID]int, len(itens))
	for i, it := range itens {
		ids[i], pos[it.ID] = it.ID, i
	}
	if cols[colNota] && etapa == Venda {
		m, err := notasDosPedidos(ctx, tx, ids)
		if err != nil {
			return err
		}
		for id, n := range m {
			itens[pos[id]].Notas = n
		}
	}
	if cols[colPagamento] {
		m, err := pagamentosDosPedidos(ctx, tx, ids)
		if err != nil {
			return err
		}
		for id, p := range m {
			p := p
			itens[pos[id]].Pagamento = &p
		}
	}
	if cols[colEntrega] && etapa == Venda {
		m, err := entregasDosPedidos(ctx, tx, ids)
		if err != nil {
			return err
		}
		for id, e := range m {
			e := e
			itens[pos[id]].Entrega = &e
		}
	}
	if cols[colOrigem] {
		rows, err := tx.Query(ctx, `SELECT p.id, coalesce(c.nome, ''), p.canal_origem FROM pedidos p LEFT JOIN canais_venda c ON c.id = p.canal_id WHERE p.id = ANY($1)`, ids)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id uuid.UUID
			var nome, origem string
			if err := rows.Scan(&id, &nome, &origem); err != nil {
				rows.Close()
				return err
			}
			itens[pos[id]].CanalNome, itens[pos[id]].CanalOrigem = nome, origem
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}
	if cols[colItens] || cols[colMargem] {
		if err := itensEMargem(ctx, tx, ids, pos, cols[colItens], cols[colMargem], itens); err != nil {
			return err
		}
	}
	if cols[colAtividade] {
		m, err := atividadesDosPedidos(ctx, tx, ids)
		if err != nil {
			return err
		}
		for id, a := range m {
			a := a
			itens[pos[id]].Atividade = &a
		}
	}
	return nil
}

func rotuloNota(status string, processando bool) (string, string) {
	if status == "rascunho" && processando {
		return "processando", "em processamento"
	}
	r := map[string]string{"rascunho": "rascunho", "autorizada": "autorizada", "rejeitada": "rejeitada", "cancelada": "cancelada", "denegada": "denegada", "inutilizada": "inutilizada"}[status]
	return status, r
}

// notasDosPedidos traz, por pedido, a nota mais relevante de cada modelo (a ativa antes das canceladas, denegadas e inutilizadas).
func notasDosPedidos(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID][]NotaListaPedido, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON (n.pedido_id, n.modelo) n.pedido_id, n.id, n.modelo::int, n.serie, n.numero, n.status,
			(n.transmitindo_desde IS NOT NULL AND n.transmitindo_desde > now() - interval '3 minutes'), `+notas.ComAlertaSQL+`
		FROM notas_fiscais n WHERE n.pedido_id = ANY($1) AND n.deleted_at IS NULL
		ORDER BY n.pedido_id, n.modelo, (n.status IN ('cancelada', 'denegada', 'inutilizada')), n.created_at DESC`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID][]NotaListaPedido{}
	for rows.Next() {
		var pid uuid.UUID
		var n NotaListaPedido
		var proc bool
		if err := rows.Scan(&pid, &n.ID, &n.Modelo, &n.Serie, &n.Numero, &n.Status, &proc, &n.ComAlerta); err != nil {
			return nil, err
		}
		n.Status, n.Rotulo = rotuloNota(n.Status, proc)
		out[pid] = append(out[pid], n)
	}
	return out, rows.Err()
}

// pagamentosDosPedidos: com lançamentos de recebimento da venda no Financeiro, vale o que foi baixado; sem eles, as parcelas combinadas
// (menos na venda cancelada: não há o que receber, e «Em aberto» enganaria).
func pagamentosDosPedidos(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]PagamentoListaPedido, error) {
	out := map[uuid.UUID]PagamentoListaPedido{}
	rows, err := tx.Query(ctx, `SELECT l.origem_id, sum(l.valor + l.juros - l.desconto), sum(least(l.valor_pago, l.valor + l.juros - l.desconto)), count(*)::int,
			coalesce(array_agg(DISTINCT f.nome ORDER BY f.nome), '{}')
		FROM lancamentos l JOIN formas_pagamento f ON f.id = l.forma_pagamento_id
		WHERE l.origem = 'venda' AND l.origem_id = ANY($1) AND l.tipo = 'receber' AND l.deleted_at IS NULL AND l.cancelado_em IS NULL
		GROUP BY l.origem_id`, ids)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id uuid.UUID
		var total, pago decimal.Decimal
		var p PagamentoListaPedido
		if err := rows.Scan(&id, &total, &pago, &p.Parcelas, &p.Formas); err != nil {
			rows.Close()
			return nil, err
		}
		p.NoFinanc = true
		p.Total, p.Pago, p.Restante = num.S2(total), num.S2(pago), num.S2(total.Sub(pago))
		switch {
		case pago.GreaterThanOrEqual(total):
			p.Situacao = "pago"
		case pago.IsPositive():
			p.Situacao = "parcial"
		default:
			p.Situacao = "aberto"
		}
		out[id] = p
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `SELECT p.pedido_id, p.etapa, sum(p.valor), count(*)::int, coalesce(array_agg(DISTINCT f.nome ORDER BY f.nome) FILTER (WHERE f.nome IS NOT NULL), '{}')
		FROM (SELECT pa.pedido_id, pe.etapa, pa.valor, pa.forma_id FROM pedido_parcelas pa JOIN pedidos pe ON pe.id = pa.pedido_id
			LEFT JOIN situacoes_pedido sv ON sv.id = pe.situacao_venda_id
			WHERE pa.pedido_id = ANY($1) AND NOT (pe.etapa = 'venda' AND coalesce(sv.cancela, false))) p
		LEFT JOIN formas_pagamento f ON f.id = p.forma_id GROUP BY p.pedido_id, p.etapa`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var etapa string
		var total decimal.Decimal
		var p PagamentoListaPedido
		if err := rows.Scan(&id, &etapa, &total, &p.Parcelas, &p.Formas); err != nil {
			return nil, err
		}
		if _, ok := out[id]; ok {
			continue
		}
		p.Total, p.Pago, p.Restante = num.S2(total), "0.00", num.S2(total)
		p.Situacao = "previsto"
		if etapa == Venda {
			p.Situacao = "aberto"
		}
		out[id] = p
	}
	return out, rows.Err()
}

var rotuloEntrega = map[string]string{"a_separar": "a separar", "separado": "separado", "em_rota": "em rota", "entregue": "entregue", "nao_entregue": "não entregue"}

// entregasDosPedidos usa a carga (entregas) mais recente que não foi cancelada: separando, pronta, em rota ou concluída.
func entregasDosPedidos(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]EntregaListaPedido, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON (pa.pedido_id) pa.pedido_id, e.id, e.numero, e.status, pa.status
		FROM entrega_paradas pa JOIN entregas e ON e.id = pa.entrega_id
		WHERE pa.pedido_id = ANY($1) AND e.status <> 'cancelada'
		ORDER BY pa.pedido_id, e.created_at DESC`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]EntregaListaPedido{}
	for rows.Next() {
		var id uuid.UUID
		var e EntregaListaPedido
		var st, parada string
		if err := rows.Scan(&id, &e.EntregaID, &e.Numero, &st, &parada); err != nil {
			return nil, err
		}
		switch {
		case parada == "entregue":
			e.Status = "entregue"
		case parada == "nao_entregue" || parada == "adiada":
			e.Status = "nao_entregue"
		case st == "em_rota":
			e.Status = "em_rota"
		case st == "pronta":
			e.Status = "separado"
		case st == "concluida":
			e.Status = "nao_entregue"
		default:
			e.Status = "a_separar"
		}
		e.Rotulo = rotuloEntrega[e.Status]
		out[id] = e
	}
	return out, rows.Err()
}

// linhaNoTotalSQL é a regra de contaNoTotal para as linhas gravadas (apelido `pi`): a opcional só entra depois de aceita (ORC-03).
const linhaNoTotalSQL = `(NOT pi.opcional OR pi.opcional_aceito IS TRUE)`

// itensEMargem conta as linhas que entram no total e calcula a margem pela mesma conta do documento (preencherMargem),
// montando de cada pedido só o que essa conta usa.
func itensEMargem(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, pos map[uuid.UUID]int, itensCol, margemCol bool, out []PedidoResumo) error {
	rows, err := tx.Query(ctx, `SELECT pi.pedido_id, pi.quantidade, pi.custo_unit, pi.subtotal, pi.opcional, pi.opcional_aceito,
			p.desconto, p.desconto_tipo, p.total_produtos, p.total_servicos
		FROM pedido_itens pi JOIN pedidos p ON p.id = pi.pedido_id WHERE pi.pedido_id = ANY($1)`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	docs := map[uuid.UUID]*Pedido{}
	for rows.Next() {
		var id uuid.UUID
		var q, custo, sub, desc, prod, serv decimal.Decimal
		var it PedidoItem
		var tipo string
		if err := rows.Scan(&id, &q, &custo, &sub, &it.Opcional, &it.OpcionalAceito, &desc, &tipo, &prod, &serv); err != nil {
			return err
		}
		d := docs[id]
		if d == nil {
			descValor, _ := totalDoDocumento(prod, serv, desc, tipo, decimal.Zero)
			d = &Pedido{DescontoValor: num.S2(descValor)}
			docs[id] = d
		}
		it.Quantidade, it.CustoUnit, it.Subtotal = q.String(), custo.String(), sub.String()
		d.Itens = append(d.Itens, it)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for id, d := range docs {
		r := &out[pos[id]]
		if itensCol {
			n := 0
			for _, it := range d.Itens {
				if it.contaNoTotal() {
					n++
				}
			}
			r.ItensQtd = &n
		}
		if margemCol {
			preencherMargem(d)
			r.MargemPct = d.MargemPct
		}
	}
	return nil
}

// atividadesDosPedidos pega o fato mais recente entre a auditoria do pedido, os envios ao cliente, o aceite e a abertura do link da proposta (CRM-G12).
func atividadesDosPedidos(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]AtividadeListaPedido, error) {
	rows, err := tx.Query(ctx, `SELECT p.id, a.acao, a.ator, a.em, a.extra
		FROM unnest($1::uuid[]) AS p(id), LATERAL (
			(SELECT acao, coalesce(ator_nome, '') AS ator, created_at AS em, coalesce(dados ->> 'para', '') AS extra FROM audit_log
				WHERE entidade = 'pedido' AND entidade_id = p.id ORDER BY created_at DESC LIMIT 1)
			UNION ALL
			(SELECT 'envio_' || `+mensageria.SituacaoNoHistorico+`, coalesce(e.ator_nome, ''), e.created_at, e.canal FROM pedido_envios e WHERE e.pedido_id = p.id ORDER BY e.created_at DESC LIMIT 1)
			UNION ALL
			(SELECT 'aceite', '', created_at, '' FROM assinaturas WHERE pedido_id = p.id ORDER BY created_at DESC LIMIT 1)
			UNION ALL
			(SELECT 'aberto', '', ultima_em, '' FROM pedido_aberturas WHERE pedido_id = p.id ORDER BY ultima_em DESC LIMIT 1)
			ORDER BY em DESC LIMIT 1) a`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]AtividadeListaPedido{}
	for rows.Next() {
		var id uuid.UUID
		var acao, extra string
		var a AtividadeListaPedido
		if err := rows.Scan(&id, &acao, &a.Ator, &a.Em, &extra); err != nil {
			return nil, err
		}
		a.Tipo, a.Verbo = verboAtividade(acao, extra)
		if a.Tipo == "assinado" || strings.HasPrefix(acao, "envio_") {
			a.Ator = "" // o aceite é do cliente; no envio o nome vai no histórico
		}
		out[id] = a
	}
	return out, rows.Err()
}

func verboAtividade(acao, extra string) (tipo, verbo string) {
	canal := map[string]string{"email": "por e-mail", "whatsapp": "por WhatsApp", "sms": "por SMS"}[extra]
	switch acao {
	case "criado":
		return "criado", "criado"
	case "atualizado":
		return "editado", "editado"
	case "situacao_alterada":
		if extra != "" {
			return "situacao", "situação alterada para " + extra
		}
		return "situacao", "situação alterada"
	case "venda_gerada":
		return "venda_gerada", "venda gerada"
	case "agrupado":
		return "agrupado", "agrupado"
	case "assinado", "aceite":
		return "assinado", "cliente assinou"
	case "aberto":
		return "aberto", "cliente abriu o link"
	case "envio_enviado":
		return "enviado", strings.TrimSpace("enviado ao cliente " + canal)
	case "envio_retido":
		return "falha_envio", strings.TrimSpace("envio ao cliente retido " + canal)
	case "envio_falhou":
		return "falha_envio", strings.TrimSpace("falha ao enviar ao cliente " + canal)
	}
	return "outro", "atualizado"
}

// ---------- prévia rápida ----------

type PreviaItemPedido struct {
	Nome       string     `json:"nome"`
	Quantidade string     `json:"quantidade"`
	Unidade    string     `json:"unidade"`
	ValorUnit  string     `json:"valor_unit" doc:"Preço unitário líquido da linha (subtotal ÷ quantidade)"`
	Subtotal   string     `json:"subtotal"`
	FotoID     *uuid.UUID `json:"foto_id,omitempty" doc:"Foto principal do produto (GET /campo/foto/{id})"`
}

// PreviaPedido é o cartão da prévia rápida da lista (passar o mouse ou segurar o dedo no número).
type PreviaPedido struct {
	ID          uuid.UUID             `json:"id"`
	Etapa       string                `json:"etapa"`
	Numero      int64                 `json:"numero"`
	ClienteNome string                `json:"cliente_nome"`
	Situacao    SituacaoPedidoResumo  `json:"situacao"`
	Total       string                `json:"total"`
	Itens       []PreviaItemPedido    `json:"itens" doc:"As cinco primeiras linhas que entram no total (opcional não aceito não é incluído)"`
	ItensTotal  int                   `json:"itens_total"`
	ItensMais   int                   `json:"itens_mais" doc:"Quantidade de linhas não incluídas"`
	Pagamento   *PagamentoListaPedido `json:"pagamento,omitempty" required:"false"`
	Notas       []NotaListaPedido     `json:"notas,omitempty" required:"false"`
	Entrega     *EntregaListaPedido   `json:"entrega,omitempty" required:"false"`
}

const previaLinhas = 5

// Previa traz o resumo de um documento para o cartão da lista, sem carregar o documento inteiro.
func (s *Service) Previa(ctx context.Context, etapa string, id uuid.UUID) (PreviaPedido, error) {
	if err := perms.Require(ctx, perm(etapa, "ver")); err != nil {
		return PreviaPedido{}, err
	}
	out := PreviaPedido{ID: id, Etapa: etapa, Itens: []PreviaItemPedido{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := exigirLojaDoPedido(ctx, tx, id); err != nil {
			return err
		}
		// o mesmo recorte de Obter: a venda é só o que está na etapa venda; o orçamento, o que tem número de orçamento
		sit, numCol, daEtapa := "p.situacao_venda_id", "p.numero_venda", CondicaoEtapaVendaSQL
		if etapa == Orcamento {
			sit, numCol, daEtapa = "p.situacao_orcamento_id", "p.numero_orcamento", "p.numero_orcamento IS NOT NULL"
		}
		var total decimal.Decimal
		err := tx.QueryRow(ctx, `SELECT coalesce(`+numCol+`, 0), coalesce(c.razao_social, c.nome, ''), s.id, s.nome, s.cor, p.total
			FROM pedidos p JOIN situacoes_pedido s ON s.id = `+sit+` LEFT JOIN pessoas c ON c.id = p.cliente_id
			WHERE p.id = $1 AND p.deleted_at IS NULL AND `+daEtapa, id).
			Scan(&out.Numero, &out.ClienteNome, &out.Situacao.ID, &out.Situacao.Nome, &out.Situacao.Cor, &total)
		if err == pgx.ErrNoRows {
			return apperr.NotFound(nomeEtapa(etapa))
		}
		if err != nil {
			return err
		}
		out.Total = num.S2(total)
		precisao, err := num.LerPrecisao(ctx, tx)
		if err != nil {
			return err
		}
		// x:ok sql: linhaNoTotalSQL e previaLinhas são constantes deste arquivo
		rows, err := tx.Query(ctx, fmt.Sprintf(`SELECT i.nome, pi.quantidade, pi.unidade, pi.subtotal, %s
			FROM pedido_itens pi JOIN itens i ON i.id = pi.item_id WHERE pi.pedido_id = $1 AND %s ORDER BY pi.ordem LIMIT %d`, anexo.FotoItem("i.id", "i.pai_id"), linhaNoTotalSQL, previaLinhas), id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var l PreviaItemPedido
			var q, sub decimal.Decimal
			if err := rows.Scan(&l.Nome, &q, &l.Unidade, &sub, &l.FotoID); err != nil {
				rows.Close()
				return err
			}
			l.Quantidade, l.ValorUnit, l.Subtotal = num.TextoComCasas(q, 3), precisao.UnitarioTexto(devolucao.ValorUnitario(sub, q)), num.S2(sub)
			out.Itens = append(out.Itens, l)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM pedido_itens pi WHERE pi.pedido_id = $1 AND `+linhaNoTotalSQL, id).Scan(&out.ItensTotal); err != nil {
			return err
		}
		out.ItensMais = max(out.ItensTotal-len(out.Itens), 0)
		um := []PedidoResumo{{ID: id}}
		cols := colunasPedido{colPagamento: true, colNota: true, colEntrega: true}
		if err := carregarColunas(ctx, tx, etapa, cols, um); err != nil {
			return err
		}
		out.Pagamento, out.Notas, out.Entrega = um[0].Pagamento, um[0].Notas, um[0].Entrega
		return nil
	})
	return out, err
}
