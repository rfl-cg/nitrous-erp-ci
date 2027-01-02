package itens

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
)

// IT-01: histórico de valores da ficha do item. Só leitura, sem tabela nova: junta o de/para da auditoria (OE-07: preço de cada
// tabela e custo do cadastro; «preço ajustado em massa» e «cadastrado» incluídos) com o razão do custo por loja (OE-21,
// custo_historico: compra, devolução, transferência, reavaliação). O custo só sai para quem tem relatorios.custos.ver (S-08).

// OrigemImportacao marca o cadastro vindo de uma planilha importada (vai na auditoria do «criado»).
const OrigemImportacao = "importacao"

type origemKey struct{}

func comOrigem(ctx context.Context, o string) context.Context {
	return context.WithValue(ctx, origemKey{}, o)
}

func origemDe(ctx context.Context) string {
	o, _ := ctx.Value(origemKey{}).(string)
	return o
}

// PontoValor é uma mudança de valor numa série.
type PontoValor struct {
	Em      time.Time `json:"em"`
	De      string    `json:"de,omitempty" required:"false" doc:"Valor de antes; vazio na primeira"`
	Para    string    `json:"para" doc:"Valor a partir deste momento"`
	Por     string    `json:"por" doc:"Responsável pela alteração; «Sistema» quando originada de movimentação sem usuário"`
	Origem  string    `json:"origem" enum:"inicial,tabela,ficha,ajuste_em_massa,importacao,compra,estorno_compra,devolucao_compra,transferencia,devolucao,estorno_venda,reavaliacao" doc:"Origem da alteração"`
	Detalhe string    `json:"detalhe,omitempty" required:"false" doc:"Ex.: Compra nº 912, ou o motivo da reavaliação"`
	Canal   string    `json:"canal,omitempty" required:"false" doc:"api, web ou mcp (agente de IA)"`
}

// SerieValor é a evolução de um valor: o preço de uma tabela, o custo do cadastro ou o custo de uma loja.
type SerieValor struct {
	ID     string       `json:"id" doc:"Id da tabela de preço ou da loja; «cadastro» para o custo do cadastro"`
	Nome   string       `json:"nome"`
	Atual  string       `json:"atual"`
	Pontos []PontoValor `json:"pontos" doc:"Do mais antigo para o mais recente"`
}

// HistoricoValores é a aba «Histórico» da ficha: preço por tabela e custo ao longo do tempo.
type HistoricoValores struct {
	ItemID       uuid.UUID    `json:"item_id"`
	Precos       []SerieValor `json:"precos"`
	Custos       []SerieValor `json:"custos" doc:"Vazio sem a permissão de custos"`
	PodeVerCusto bool         `json:"pode_ver_custo"`
	Truncado     bool         `json:"truncado" doc:"Há alterações anteriores além do limite; use desde ou um limite maior"`
}

// FiltroHistoricoValores limita o que volta: as mudanças mais recentes de cada série, a partir de uma data.
type FiltroHistoricoValores struct {
	Limite int    `query:"limite" default:"200" minimum:"1" maximum:"1000" doc:"Máximo de alterações por série (as mais recentes)"`
	Desde  string `query:"desde" doc:"Apenas alterações a partir desta data (AAAA-MM-DD)"`
}

// Variações: o ajuste em massa de preços grava auditoria só no produto pai (a variação não tem histórico próprio), então o histórico da variação não mostra essa mudança.
func (s *Service) HistoricoValores(ctx context.Context, tipo Tipo, id uuid.UUID, fl FiltroHistoricoValores) (HistoricoValores, error) {
	if fl.Limite <= 0 || fl.Limite > 1000 {
		fl.Limite = 200
	}
	var desde *time.Time
	if fl.Desde != "" {
		f := apperr.Fields{}
		d, ok := br.ParseDataMsg(f, "desde", fl.Desde, br.MsgDataNoFormato)
		if !ok {
			return HistoricoValores{}, f.Err()
		}
		desde = &d
	}
	if err := perms.Require(ctx, tipo.perm("ver")); err != nil {
		return HistoricoValores{}, err
	}
	out := HistoricoValores{ItemID: id, Precos: []SerieValor{}, Custos: []SerieValor{}, PodeVerCusto: perms.PodeVerCustos(ctx)}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var criado time.Time
		var custoCad decimal.Decimal
		var valorVenda *decimal.Decimal
		err := tx.QueryRow(ctx, `SELECT created_at, custo, CASE WHEN tipo = 'servico' THEN valor_venda END FROM itens WHERE id = $1 AND tipo = $2 AND deleted_at IS NULL`, id, string(tipo)).Scan(&criado, &custoCad, &valorVenda)
		if err == pgx.ErrNoRows {
			return apperr.NotFound(tipo.nome())
		}
		if err != nil {
			return err
		}
		eventos, trunc, err := eventosDeValor(ctx, tx, string(tipo), id, fl.Limite, desde)
		if err != nil {
			return err
		}
		out.Truncado = trunc

		// preços atuais por tabela
		type tab struct {
			nome  string
			atual string
			desde time.Time
		}
		tabelas := map[string]*tab{}
		var ordem []string
		rows, err := tx.Query(ctx, `SELECT t.id, t.nome, p.valor, t.created_at FROM item_precos p JOIN tabelas_preco t ON t.id = p.tabela_id WHERE p.item_id = $1 ORDER BY t.padrao DESC, t.nome`, id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var tid uuid.UUID
			var t tab
			var v decimal.Decimal
			if err := rows.Scan(&tid, &t.nome, &v, &t.desde); err != nil {
				rows.Close()
				return err
			}
			t.atual = v.StringFixed(2)
			tabelas[tid.String()] = &t
			ordem = append(ordem, tid.String())
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		series := map[string]*SerieValor{}
		var removidas []string
		serie := func(chave, id, nome, atual string) *SerieValor {
			if x, ok := series[chave]; ok {
				return x
			}
			x := &SerieValor{ID: id, Nome: nome, Atual: atual, Pontos: []PontoValor{}}
			series[chave] = x
			return x
		}
		for _, tid := range ordem {
			t := tabelas[tid]
			serie("preco:"+tid, tid, t.nome, t.atual)
		}
		if valorVenda != nil { // serviço: o preço é um só
			serie("valor_venda", "valor_venda", "Preço de venda", valorVenda.StringFixed(2))
		}
		var cadastro *SerieValor
		if out.PodeVerCusto {
			cadastro = serie("custo", "cadastro", "Custo do cadastro", custoCad.StringFixed(2))
		}

		for _, e := range eventos {
			var d struct {
				Mudancas map[string]audit.Mudanca `json:"mudancas"`
				Origem   string                   `json:"origem"`
				TabelaID string                   `json:"tabela_id"`
				Valor    string                   `json:"valor"`
			}
			if len(e.Dados) > 0 {
				if err := db.DecodificarJSON(e.Dados, &d, "audit_log.dados"); err != nil {
					return err
				}
			}
			base := PontoValor{Em: e.CriadoEm, Por: nomeAtor(e.AtorNome), Canal: e.Canal}
			switch e.Acao {
			case "preco_ajustado":
				if x := series["preco:"+d.TabelaID]; x != nil {
					p := base
					p.Origem, p.Para = "ajuste_em_massa", d.Valor
					empilha(x, p)
				}
			case "criado", "atualizado":
				origem := "ficha"
				if e.Acao == "criado" {
					origem = "inicial"
					if d.Origem == OrigemImportacao {
						origem = "importacao"
					}
				}
				for k, m := range d.Mudancas {
					x := series[k]
					if x == nil && k == "custo" {
						continue
					}
					if x == nil { // preço de uma tabela que saiu do item
						if len(k) > 6 && k[:6] == "preco:" {
							x = serie(k, k[6:], m.Rotulo+" (tabela removida)", "")
							removidas = append(removidas, k)
						} else {
							continue
						}
					}
					p := base
					p.Origem, p.De, p.Para = origem, txt(m.De), txt(m.Para)
					empilha(x, p)
				}
			}
		}

		// preço sem nenhum registro: veio da criação da tabela de preço
		for _, tid := range ordem {
			x := series["preco:"+tid]
			if len(x.Pontos) == 0 {
				x.Pontos = append(x.Pontos, PontoValor{Em: maxTempo(criado, tabelas[tid].desde), Para: x.Atual, Por: "Sistema", Origem: "tabela"})
			}
		}
		if valorVenda != nil {
			x := series["valor_venda"]
			if len(x.Pontos) == 0 {
				x.Pontos = append(x.Pontos, PontoValor{Em: criado, Para: x.Atual, Por: "Sistema", Origem: "inicial"})
			}
			out.Precos = append(out.Precos, *x)
		}
		for _, tid := range ordem {
			out.Precos = append(out.Precos, *series["preco:"+tid])
		}
		for _, k := range removidas { // tabela que saiu do item: o último valor registrado
			x := series[k]
			x.Atual = x.Pontos[len(x.Pontos)-1].Para
			out.Precos = append(out.Precos, *x)
		}
		for i := range out.Precos {
			dois(&out.Precos[i])
		}
		if cadastro == nil {
			return nil
		}
		if len(cadastro.Pontos) == 0 {
			cadastro.Pontos = append(cadastro.Pontos, PontoValor{Em: criado, Para: cadastro.Atual, Por: "Sistema", Origem: "inicial"})
		}
		out.Custos = append(out.Custos, *cadastro)
		dois(cadastro)
		out.Custos[0] = *cadastro
		return custosPorLoja(ctx, tx, id, fl.Limite, desde, &out)
	})
	return out, err
}

// custosPorLoja acrescenta uma série por loja a partir do razão de custo (OE-21).
// Só as lojas que o usuário vê (perms.Lojas, como a tela «Custo por loja»); no máximo `limite` mudanças por loja, as mais recentes.
func custosPorLoja(ctx context.Context, tx pgx.Tx, id uuid.UUID, limite int, desde *time.Time, out *HistoricoValores) error {
	lojas, todas, err := perms.Lojas(ctx, tx)
	if err != nil {
		return err
	}
	var filtro []uuid.UUID
	if !todas {
		filtro = lojas
		if filtro == nil {
			filtro = []uuid.UUID{}
		}
	}
	rows, err := tx.Query(ctx, `SELECT loja_id, nome, created_at, custo_antes, custo_depois, origem, detalhe, ator, total > $3 FROM (
			SELECT h.loja_id, l.nome, h.created_at, h.id, h.custo_antes, h.custo_depois, h.origem, coalesce(nullif(h.motivo, ''), h.descricao, '') AS detalhe, coalesce(h.ator_nome, 'Sistema') AS ator,
				row_number() OVER (PARTITION BY h.loja_id ORDER BY h.created_at DESC, h.id DESC) AS pos, count(*) OVER (PARTITION BY h.loja_id) AS total
			FROM custo_historico h JOIN lojas l ON l.id = h.loja_id
			WHERE h.item_id = $1 AND ($2::uuid[] IS NULL OR h.loja_id = ANY($2)) AND ($4::timestamptz IS NULL OR h.created_at >= $4)) x
		WHERE pos <= $3 ORDER BY nome, loja_id, created_at, id`, id, filtro, limite, desde)
	if err != nil {
		return err
	}
	defer rows.Close()
	var atual *SerieValor
	var lojaAtual uuid.UUID
	for rows.Next() {
		var lj uuid.UUID
		var nome, origem, detalhe, por string
		var em time.Time
		var antes *decimal.Decimal
		var depois decimal.Decimal
		var corte bool
		if err := rows.Scan(&lj, &nome, &em, &antes, &depois, &origem, &detalhe, &por, &corte); err != nil {
			return err
		}
		out.Truncado = out.Truncado || corte
		if atual == nil || lj != lojaAtual {
			if atual != nil {
				out.Custos = append(out.Custos, *atual)
			}
			atual, lojaAtual = &SerieValor{ID: lj.String(), Nome: "Custo na loja " + nome, Pontos: []PontoValor{}}, lj
		}
		p := PontoValor{Em: em, Para: depois.StringFixed(4), Por: por, Origem: origem, Detalhe: detalhe}
		if antes != nil {
			p.De = antes.StringFixed(4)
		}
		atual.Pontos = append(atual.Pontos, p)
		atual.Atual = p.Para
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if atual != nil {
		out.Custos = append(out.Custos, *atual)
	}
	return nil
}

func empilha(x *SerieValor, p PontoValor) {
	if p.De == "" && len(x.Pontos) > 0 { // o «de» é o valor da mudança anterior
		p.De = x.Pontos[len(x.Pontos)-1].Para
	}
	x.Pontos = append(x.Pontos, p)
	if x.Atual == "" {
		x.Atual = p.Para
	}
}

func nomeAtor(n string) string {
	if n == "" {
		return "Sistema"
	}
	return n
}

func txt(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func maxTempo(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// dois deixa os valores de preço e custo do cadastro com 2 casas, como o Atual.
func dois(x *SerieValor) {
	f := func(v string) string {
		if d, err := decimal.NewFromString(v); err == nil {
			return d.StringFixed(2)
		}
		return v
	}
	x.Atual = f(x.Atual)
	for i := range x.Pontos {
		x.Pontos[i].Para = f(x.Pontos[i].Para)
		if x.Pontos[i].De != "" {
			x.Pontos[i].De = f(x.Pontos[i].De)
		}
	}
}

// eventosDeValor lê só as ações que mexem em valor, as `limite` mais recentes (desempate pelo id), e devolve do mais antigo ao mais recente.
func eventosDeValor(ctx context.Context, tx pgx.Tx, entidade string, id uuid.UUID, limite int, desde *time.Time) ([]audit.Evento, bool, error) {
	rows, err := tx.Query(ctx, `SELECT id, acao, ator_tipo, coalesce(ator_nome,''), canal, dados, created_at
		FROM audit_log WHERE entidade = $1 AND entidade_id = $2 AND ($4::timestamptz IS NULL OR created_at >= $4)
			AND (acao = 'preco_ajustado' OR (acao IN ('criado','atualizado') AND dados ? 'mudancas')) -- edição sem de/para de valor não gasta o limite
		ORDER BY created_at DESC, id DESC LIMIT $3`, entidade, id, limite+1, desde)
	if err != nil {
		return nil, false, err
	}
	evs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (audit.Evento, error) {
		var e audit.Evento
		err := r.Scan(&e.ID, &e.Acao, &e.AtorTipo, &e.AtorNome, &e.Canal, &e.Dados, &e.CriadoEm)
		return e, err
	})
	if err != nil {
		return nil, false, err
	}
	trunc := len(evs) > limite
	if trunc {
		evs = evs[:limite]
	}
	slices.Reverse(evs)
	return evs, trunc, nil
}
