package movimento

// OE-26: lote e validade. O produto que controla lote guarda o saldo por lote e por loja (item_lote_lojas), que sempre soma
// o saldo da loja em item_lojas. Quem muda o saldo continua chamando Aplicar; o lote é decidido aqui, na mesma transação:
//   - entrada: o lote informado (Lote ou Lotes), o do documento que está sendo desfeito (DeDoc) ou o lote INICIAL, sem validade;
//   - saída: os lotes escolhidos (Lotes), os do documento que está sendo desfeito (DeDoc) ou, sem escolha, o que vence
//     primeiro (FEFO) ou o que chegou primeiro (FIFO), conforme o produto. A venda não sai de lote vencido quando o produto bloqueia.
// Produto que não controla lote passa por aqui sem mudar nada.

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/ordem"
)

// LoteInicial é o lote que recebe o saldo sem lote informado (o saldo de antes do controle e a entrada sem lote).
const LoteInicial = "INICIAL"

// LoteQtd é uma quantidade de um lote.
type LoteQtd struct {
	LoteID uuid.UUID       `json:"lote_id"`
	Qtd    decimal.Decimal `json:"quantidade"`
}

// JuntarLotes soma as entradas do mesmo lote, na ordem da primeira ocorrência (ROB-129). Lote que aparece uma vez só sai como
// entrou. Não muda a lista recebida.
func JuntarLotes(ls []LoteQtd) []LoteQtd {
	out := make([]LoteQtd, 0, len(ls))
	pos := make(map[uuid.UUID]int, len(ls))
	for _, l := range ls {
		if i, ok := pos[l.LoteID]; ok {
			out[i].Qtd = out[i].Qtd.Add(l.Qtd)
			continue
		}
		pos[l.LoteID] = len(out)
		out = append(out, l)
	}
	return out
}

// NovoLote é o lote que uma entrada informa; nasce na primeira entrada e as datas informadas depois o corrigem.
type NovoLote struct {
	Codigo     string
	Fabricacao *time.Time
	Validade   *time.Time
}

// InfoLote é como o produto trata o lote.
type InfoLote struct {
	Controla            bool
	AlertaDias          int
	Saida               string // fefo | fifo
	Vencido             string // bloquear | avisar
	ValidadeObrigatoria bool
}

// NormalizarCodigo deixa o código do lote em maiúsculas e sem espaços nas pontas.
func NormalizarCodigo(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

// CodigoLoteMax é o tamanho máximo do código do lote, em caracteres: o mesmo do CHECK (length(codigo) BETWEEN 1 AND 40) da migration 0094.
const CodigoLoteMax = 40

// CodigoLoteLongo diz se o código (já normalizado) passa do limite. Conta caracteres (runas), como o length() do banco, e não bytes:
// 21 letras acentuadas são 42 bytes, mas cabem (ROB-114).
func CodigoLoteLongo(codigo string) bool { return utf8.RuneCountInString(codigo) > CodigoLoteMax }

// InfoLotes lê o controle de lote dos produtos (quem não existe fica fora do mapa).
func InfoLotes(ctx context.Context, tx pgx.Tx, ids ...uuid.UUID) (map[uuid.UUID]InfoLote, error) {
	out := map[uuid.UUID]InfoLote{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, `SELECT id, controla_lote, lote_alerta_dias, lote_saida, lote_vencido, lote_validade_obrigatoria FROM itens WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var il InfoLote
		if err := rows.Scan(&id, &il.Controla, &il.AlertaDias, &il.Saida, &il.Vencido, &il.ValidadeObrigatoria); err != nil {
			return nil, err
		}
		out[id] = il
	}
	return out, rows.Err()
}

// alocar decide os lotes do movimento e os aplica (saldo por lote e vínculo com o movimento).
func alocarLotes(ctx context.Context, tx pgx.Tx, movID uuid.UUID, m Mov, il InfoLote, nome string) error {
	var aloc []LoteQtd
	var err error
	if m.Tipo == Entrada {
		aloc, err = alocarEntrada(ctx, tx, m, il, nome)
	} else {
		aloc, err = alocarSaida(ctx, tx, m, il, nome)
	}
	if err != nil {
		return err
	}
	if m.Alocados != nil {
		*m.Alocados = aloc
	}
	doc := m.DocID
	if doc == nil {
		doc = m.OrigemID
	}
	for _, a := range aloc {
		if err := moverLote(ctx, tx, a, m); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO estoque_movimento_lotes (tenant_id, movimento_id, lote_id, quantidade, doc_id, ref_id)
			VALUES (app_tenant(), $1, $2, $3::numeric, $4, $5)`, movID, a.LoteID, a.Qtd.String(), doc, m.RefID); err != nil {
			return err
		}
	}
	return nil
}

func moverLote(ctx context.Context, tx pgx.Tx, a LoteQtd, m Mov) error {
	if m.Tipo == Entrada {
		_, err := tx.Exec(ctx, `INSERT INTO item_lote_lojas (tenant_id, lote_id, loja_id, atual) VALUES (app_tenant(), $1, $2, $3::numeric)
			ON CONFLICT (lote_id, loja_id) DO UPDATE SET atual = item_lote_lojas.atual + EXCLUDED.atual`, a.LoteID, m.LojaID, a.Qtd.String())
		return err
	}
	if m.LoteNegativoTemp {
		_, err := tx.Exec(ctx, `INSERT INTO item_lote_lojas (tenant_id, lote_id, loja_id, atual) VALUES (app_tenant(), $1, $2, -$3::numeric)
			ON CONFLICT (lote_id, loja_id) DO UPDATE SET atual = item_lote_lojas.atual - $3::numeric`, a.LoteID, m.LojaID, a.Qtd.String())
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE item_lote_lojas SET atual = atual - $3::numeric WHERE lote_id = $1 AND loja_id = $2 AND atual >= $3::numeric`, a.LoteID, m.LojaID, a.Qtd.String())
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var codigo, nome string
		var saldo decimal.Decimal
		err := tx.QueryRow(ctx, `SELECT l.codigo, i.nome, coalesce((SELECT atual FROM item_lote_lojas WHERE lote_id = l.id AND loja_id = $2), 0)
			FROM item_lotes l JOIN itens i ON i.id = l.item_id WHERE l.id = $1`, a.LoteID, m.LojaID).Scan(&codigo, &nome, &saldo)
		if err != nil {
			return err
		}
		return apperr.Conflict(fmt.Sprintf("O lote %s de %s tem apenas %s nesta loja: não é possível retirar %s.", codigo, nome, saldo.String(), a.Qtd.String()))
	}
	return nil
}

// lotesDoItem confere que os lotes são do produto e que a soma bate com a quantidade.
func lotesDoItem(ctx context.Context, tx pgx.Tx, m Mov, nome string) ([]LoteQtd, error) {
	soma := decimal.Zero
	for _, l := range m.Lotes {
		if !l.Qtd.IsPositive() {
			return nil, apperr.InvalidMsg("A quantidade de cada lote precisa ser maior que zero.")
		}
		soma = soma.Add(l.Qtd)
	}
	if !soma.Equal(m.Qtd) {
		return nil, apperr.InvalidMsg(fmt.Sprintf("%s: a soma dos lotes (%s) precisa ser igual à quantidade (%s).", nome, soma.String(), m.Qtd.String()))
	}
	out := JuntarLotes(m.Lotes)
	ids := make([]uuid.UUID, len(out))
	for i, l := range out {
		ids[i] = l.LoteID
	}
	var n int
	// x:ok confere: os lotes precisam ser do produto do movimento (item_id = $1), filtro com parâmetro que o catálogo não tem
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM item_lotes WHERE item_id = $1 AND id = ANY($2)`, m.ItemID, ids).Scan(&n); err != nil {
		return nil, err
	}
	if n != len(ids) {
		return nil, apperr.InvalidMsg(fmt.Sprintf("%s: algum lote escolhido não existe ou é de outro produto.", nome))
	}
	return out, nil
}

func alocarEntrada(ctx context.Context, tx pgx.Tx, m Mov, il InfoLote, nome string) ([]LoteQtd, error) {
	switch {
	case len(m.Lotes) > 0:
		return lotesDoItem(ctx, tx, m, nome)
	case m.Lote != nil && NormalizarCodigo(m.Lote.Codigo) != "":
		if m.ExigeLote && il.ValidadeObrigatoria && m.Lote.Validade == nil {
			return nil, apperr.InvalidMsg(fmt.Sprintf("Informe a validade do lote %s de %s.", NormalizarCodigo(m.Lote.Codigo), nome))
		}
		id, err := ObterLote(ctx, tx, m.ItemID, *m.Lote)
		if err != nil {
			return nil, err
		}
		return []LoteQtd{{LoteID: id, Qtd: m.Qtd}}, nil
	case m.ExigeLote:
		return nil, apperr.InvalidMsg(fmt.Sprintf("Informe o lote e a validade de %s.", nome))
	}
	restante := m.Qtd
	var out []LoteQtd
	if m.DeDoc && m.docDe() != nil {
		lotes, err := LotesLiquidos(ctx, tx, *m.docDe(), m.ItemID, m.LojaID, m.RefID, Saida)
		if err != nil {
			return nil, err
		}
		for _, l := range lotes {
			if !restante.IsPositive() {
				break
			}
			q := decimal.Min(restante, l.Qtd)
			out = append(out, LoteQtd{LoteID: l.LoteID, Qtd: q})
			restante = restante.Sub(q)
		}
	}
	if restante.IsPositive() {
		id, err := ObterLote(ctx, tx, m.ItemID, NovoLote{Codigo: LoteInicial})
		if err != nil {
			return nil, err
		}
		out = append(out, LoteQtd{LoteID: id, Qtd: restante})
	}
	return out, nil
}

func (m Mov) docDe() *uuid.UUID {
	if m.DocID != nil {
		return m.DocID
	}
	return m.OrigemID
}

func alocarSaida(ctx context.Context, tx pgx.Tx, m Mov, il InfoLote, nome string) ([]LoteQtd, error) {
	hoje := br.Hoje()
	if len(m.Lotes) > 0 {
		out, err := lotesDoItem(ctx, tx, m, nome)
		if err != nil {
			return nil, err
		}
		if m.BloqueiaVencido && il.Vencido == "bloquear" {
			for _, l := range out {
				var codigo string
				var vencido bool
				if err := tx.QueryRow(ctx, `SELECT codigo, validade IS NOT NULL AND validade < $2::date FROM item_lotes WHERE id = $1`, l.LoteID, hoje).Scan(&codigo, &vencido); err != nil {
					return nil, err
				}
				if vencido {
					return nil, apperr.Conflict(erroVencido(codigo))
				}
			}
		}
		return out, nil
	}
	restante := m.Qtd
	var out []LoteQtd
	if m.DeDoc && m.docDe() != nil {
		lotes, err := LotesLiquidos(ctx, tx, *m.docDe(), m.ItemID, m.LojaID, m.RefID, Entrada)
		if err != nil {
			return nil, err
		}
		for _, l := range lotes {
			if !restante.IsPositive() {
				break
			}
			q := decimal.Min(restante, l.Qtd)
			out = append(out, LoteQtd{LoteID: l.LoteID, Qtd: q})
			restante = restante.Sub(q)
		}
		// o lote do documento pode ter saído antes: o que já não está lá sai dos outros lotes, como na saída comum
		if !m.LoteNegativoTemp {
			for i := range out {
				var tem decimal.Decimal
				if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT atual FROM item_lote_lojas WHERE lote_id = $1 AND loja_id = $2), 0)`, out[i].LoteID, m.LojaID).Scan(&tem); err != nil {
					return nil, err
				}
				if tem.LessThan(out[i].Qtd) {
					restante = restante.Add(out[i].Qtd.Sub(tem))
					out[i].Qtd = tem
				}
			}
		}
		limpo := out[:0]
		for _, l := range out {
			if l.Qtd.IsPositive() {
				limpo = append(limpo, l)
			}
		}
		out = limpo
	}
	if !restante.IsPositive() {
		return out, nil
	}
	ordem := "l.validade NULLS LAST, l.created_at, l.codigo"
	if il.Saida == "fifo" {
		ordem = "l.created_at, l.codigo"
	}
	bloqueia := m.BloqueiaVencido && il.Vencido == "bloquear"
	rows, err := tx.Query(ctx, `SELECT l.id, l.codigo, ll.atual, l.validade IS NOT NULL AND l.validade < $3::date
		FROM item_lote_lojas ll JOIN item_lotes l ON l.id = ll.lote_id
		WHERE l.item_id = $1 AND ll.loja_id = $2 AND ll.atual > 0 ORDER BY `+ordem+` FOR UPDATE OF ll`, m.ItemID, m.LojaID, hoje)
	if err != nil {
		return nil, err
	}
	type cand struct {
		id      uuid.UUID
		codigo  string
		atual   decimal.Decimal
		vencido bool
	}
	cands, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (cand, error) {
		var c cand
		err := r.Scan(&c.id, &c.codigo, &c.atual, &c.vencido)
		return c, err
	})
	if err != nil {
		return nil, err
	}
	pulado := ""
	for _, c := range cands {
		if !restante.IsPositive() {
			break
		}
		if bloqueia && c.vencido {
			if pulado == "" {
				pulado = c.codigo
			}
			continue
		}
		// o lote que já deu parte da saída (do documento) não entra de novo além do que ainda tem
		ja := decimal.Zero
		for _, o := range out {
			if o.LoteID == c.id {
				ja = ja.Add(o.Qtd)
			}
		}
		disp := c.atual.Sub(ja)
		if !disp.IsPositive() {
			continue
		}
		q := decimal.Min(restante, disp)
		achou := false
		for i := range out {
			if out[i].LoteID == c.id {
				out[i].Qtd = out[i].Qtd.Add(q)
				achou = true
			}
		}
		if !achou {
			out = append(out, LoteQtd{LoteID: c.id, Qtd: q})
		}
		restante = restante.Sub(q)
	}
	if restante.IsPositive() {
		if pulado != "" {
			return nil, apperr.Conflict(erroVencido(pulado))
		}
		if m.LoteNegativoTemp {
			id, err := ObterLote(ctx, tx, m.ItemID, NovoLote{Codigo: LoteInicial})
			if err != nil {
				return nil, err
			}
			return append(out, LoteQtd{LoteID: id, Qtd: restante}), nil
		}
		return nil, apperr.Conflict(fmt.Sprintf("Estoque insuficiente nos lotes de %s: faltam %s.", nome, restante.String()))
	}
	return out, nil
}

func erroVencido(codigo string) string {
	return fmt.Sprintf("Não foi possível vender: lote %s vencido. Venda bloqueada pela regra do produto. Escolha outro lote ou dê baixa como perda.", codigo)
}

// ObterLote devolve o lote do produto com esse código, criando-o na primeira vez. As datas informadas só PREENCHEM o que o lote ainda
// não tem: uma data já guardada não é trocada por compra, recebimento ou ajuste. Mudar a data de um lote existente é «Corrigir datas»
// (estoque.AtualizarLote), que deixa o de/para na auditoria.
func ObterLote(ctx context.Context, tx pgx.Tx, itemID uuid.UUID, n NovoLote) (uuid.UUID, error) {
	codigo := NormalizarCodigo(n.Codigo)
	if codigo == "" || CodigoLoteLongo(codigo) {
		return uuid.Nil, apperr.InvalidMsg("O código do lote precisa ter de 1 a 40 caracteres.")
	}
	if n.Fabricacao != nil && n.Validade != nil && n.Validade.Before(*n.Fabricacao) {
		return uuid.Nil, apperr.InvalidMsg(fmt.Sprintf("Lote %s: a validade não pode ser antes da fabricação.", codigo))
	}
	var id uuid.UUID
	err := tx.QueryRow(ctx, `INSERT INTO item_lotes (id, tenant_id, item_id, codigo, fabricacao, validade) VALUES ($1, app_tenant(), $2, $3, $4, $5)
		ON CONFLICT (tenant_id, item_id, codigo) DO NOTHING RETURNING id`, uuid.Must(uuid.NewV7()), itemID, codigo, n.Fabricacao, n.Validade).Scan(&id)
	if err == nil {
		return id, nil
	}
	if err != pgx.ErrNoRows {
		return uuid.Nil, err
	}
	var fab, val *time.Time
	if err := tx.QueryRow(ctx, `SELECT id, fabricacao, validade FROM item_lotes WHERE item_id = $1 AND codigo = $2 FOR UPDATE`, itemID, codigo).Scan(&id, &fab, &val); err != nil {
		return uuid.Nil, err
	}
	novaFab, novaVal := fab, val
	if fab == nil {
		novaFab = n.Fabricacao
	}
	if val == nil {
		novaVal = n.Validade
	}
	if novaFab == fab && novaVal == val {
		return id, nil
	}
	if novaFab != nil && novaVal != nil && novaVal.Before(*novaFab) {
		return uuid.Nil, apperr.InvalidMsg(fmt.Sprintf("Lote %s: a validade não pode ser antes da fabricação do lote.", codigo))
	}
	_, err = tx.Exec(ctx, `UPDATE item_lotes SET fabricacao = $2, validade = $3 WHERE id = $1`, id, novaFab, novaVal)
	return id, err
}

// LotesLiquidos devolve o que o documento (compra, venda) ainda deixa em cada lote da loja, conforme o sentido do movimento original:
// Entrada = o que entrou e não saiu (a compra), Saida = o que saiu e não voltou (a venda). ref filtra uma parte do documento (um recebimento).
func LotesLiquidos(ctx context.Context, tx pgx.Tx, docID, itemID, lojaID uuid.UUID, ref *uuid.UUID, sentido string) ([]LoteQtd, error) {
	sinal, ordem := ">", "l.validade NULLS LAST, l.codigo"
	if sentido == Saida { // o que saiu: a devolução volta pelo lote que venceria por último
		sinal, ordem = "<", "l.validade DESC NULLS FIRST, l.codigo"
	}
	rows, err := tx.Query(ctx, `SELECT ml.lote_id, abs(sum(CASE WHEN em.tipo = 'entrada' THEN ml.quantidade ELSE -ml.quantidade END))
		FROM estoque_movimento_lotes ml JOIN estoque_movimentos em ON em.id = ml.movimento_id JOIN item_lotes l ON l.id = ml.lote_id
		WHERE ml.doc_id = $1 AND em.item_id = $2 AND em.loja_id = $3 AND ($4::uuid IS NULL OR ml.ref_id = $4)
		GROUP BY ml.lote_id, l.validade, l.codigo
		HAVING sum(CASE WHEN em.tipo = 'entrada' THEN ml.quantidade ELSE -ml.quantidade END) `+sinal+` 0
		ORDER BY `+ordem, docID, itemID, lojaID, ref)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (LoteQtd, error) {
		var l LoteQtd
		err := r.Scan(&l.LoteID, &l.Qtd)
		return l, err
	})
}

// ReconciliarLotes iguala o saldo por lote ao saldo da loja quando o produto passa a controlar lote (ou volta a controlar):
// o que sobra no saldo vai para o lote INICIAL; o que falta sai dos lotes, pelo que vence primeiro. Saldo negativo não tem lote.
func ReconciliarLotes(ctx context.Context, tx pgx.Tx, itemID uuid.UUID) error {
	nome, achou, err := db.NomeDeComExcluidos(ctx, tx, "itens", itemID)
	if err == nil && !achou {
		err = pgx.ErrNoRows
	}
	if err != nil {
		return err
	}
	lojas := map[uuid.UUID]decimal.Decimal{}
	rows, err := tx.Query(ctx, `SELECT loja_id, atual FROM item_lojas WHERE item_id = $1`, itemID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var loja uuid.UUID
		var atual decimal.Decimal
		if err := rows.Scan(&loja, &atual); err != nil {
			rows.Close()
			return err
		}
		lojas[loja] = atual
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = tx.Query(ctx, `SELECT DISTINCT ll.loja_id FROM item_lote_lojas ll JOIN item_lotes l ON l.id = ll.lote_id WHERE l.item_id = $1`, itemID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var loja uuid.UUID
		if err := rows.Scan(&loja); err != nil {
			rows.Close()
			return err
		}
		if _, ok := lojas[loja]; !ok {
			lojas[loja] = decimal.Zero
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, loja := range ordem.UUIDs(lojas) { // ordem fixa: baixa os lotes loja por loja, sempre na mesma ordem (ROB-79)
		atual := lojas[loja]
		if atual.IsNegative() {
			return apperr.Conflict(fmt.Sprintf("%s está com estoque negativo (%s): ajuste o saldo antes de controlar lote.", nome, atual.String()))
		}
		var soma decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT coalesce(sum(ll.atual), 0) FROM item_lote_lojas ll JOIN item_lotes l ON l.id = ll.lote_id WHERE l.item_id = $1 AND ll.loja_id = $2`, itemID, loja).Scan(&soma); err != nil {
			return err
		}
		diff := atual.Sub(soma)
		switch {
		case diff.IsPositive():
			id, err := ObterLote(ctx, tx, itemID, NovoLote{Codigo: LoteInicial})
			if err != nil {
				return err
			}
			if err := moverLote(ctx, tx, LoteQtd{LoteID: id, Qtd: diff}, Mov{Tipo: Entrada, LojaID: loja}); err != nil {
				return err
			}
		case diff.IsNegative():
			falta := diff.Neg()
			rs, err := tx.Query(ctx, `SELECT ll.lote_id, ll.atual FROM item_lote_lojas ll JOIN item_lotes l ON l.id = ll.lote_id
				WHERE l.item_id = $1 AND ll.loja_id = $2 AND ll.atual > 0 ORDER BY l.validade NULLS LAST, l.created_at FOR UPDATE OF ll`, itemID, loja)
			if err != nil {
				return err
			}
			cands, err := pgx.CollectRows(rs, func(r pgx.CollectableRow) (LoteQtd, error) {
				var l LoteQtd
				err := r.Scan(&l.LoteID, &l.Qtd)
				return l, err
			})
			if err != nil {
				return err
			}
			for _, c := range cands {
				if !falta.IsPositive() {
					break
				}
				q := decimal.Min(falta, c.Qtd)
				if err := moverLote(ctx, tx, LoteQtd{LoteID: c.LoteID, Qtd: q}, Mov{Tipo: Saida, LojaID: loja}); err != nil {
					return err
				}
				falta = falta.Sub(q)
			}
		}
	}
	return nil
}

// ConferirLotes recusa a transação que deixaria algum lote com saldo negativo (a saída de estorno pode passar por zero no meio).
func ConferirLotes(ctx context.Context, tx pgx.Tx) error {
	var codigo, nome string
	var atual decimal.Decimal
	err := tx.QueryRow(ctx, `SELECT l.codigo, i.nome, ll.atual FROM item_lote_lojas ll JOIN item_lotes l ON l.id = ll.lote_id JOIN itens i ON i.id = l.item_id
		WHERE ll.atual < 0 LIMIT 1`).Scan(&codigo, &nome, &atual)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	return apperr.Conflict(fmt.Sprintf("O lote %s de %s ficaria com saldo negativo (%s): parte dele já teve saída, portanto esta alteração não pode ser feita.", codigo, nome, atual.String()))
}

// LiquidoLotePorPedidoSQL devolve a consulta que diz, para o lote `lote` (uma expressão SQL, ex.: «$1»), quanto cada venda levou e quanto
// voltou: o estorno da venda e a devolução de cliente (esta liga ao pedido por devolucoes). É a conta única da rastreabilidade (LOT-02):
// a tela de rastreio, a exportação e o público de Marketing «comprou o lote» usam a mesma, e ficam com o cliente as vendas com
// comprou − devolveu > 0. Colunas: pedido_id, comprou, devolveu. Não filtra loja (a tela filtra só o que mostra: uma devolução lançada em
// outra loja continua abatendo); o RLS vale como em qualquer consulta.
func LiquidoLotePorPedidoSQL(lote string) string {
	return `SELECT pedido_id, coalesce(sum(q) FILTER (WHERE venda), 0) AS comprou, coalesce(sum(q) FILTER (WHERE NOT venda), 0) AS devolveu FROM (
		SELECT m.origem_id AS pedido_id, ml.quantidade AS q, true AS venda
			FROM estoque_movimento_lotes ml JOIN estoque_movimentos m ON m.id = ml.movimento_id WHERE ml.lote_id = ` + lote + ` AND m.origem = 'venda'
		UNION ALL
		SELECT m.origem_id, ml.quantidade, false
			FROM estoque_movimento_lotes ml JOIN estoque_movimentos m ON m.id = ml.movimento_id WHERE ml.lote_id = ` + lote + ` AND m.origem = 'estorno_venda'
		UNION ALL
		SELECT d.pedido_id, ml.quantidade, false
			FROM estoque_movimento_lotes ml JOIN estoque_movimentos m ON m.id = ml.movimento_id JOIN devolucoes d ON d.id = m.origem_id
			WHERE ml.lote_id = ` + lote + ` AND m.origem = 'devolucao'
	) x WHERE pedido_id IS NOT NULL GROUP BY pedido_id`
}
