package vendas

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// ORC-01: revisões do orçamento. «Nova revisão» guarda um retrato do orçamento (itens, preços, descontos, parcelas, validade,
// observações) e o pedido segue sendo o mesmo documento: mesmo número, mesmo link público. O retrato é lido pelas funções de
// leitura do pedido (`obterPedido`); a escrita do pedido não é tocada: restaurar uma revisão chama o `Atualizar` de sempre.
// A revisão é imutável e restaurar grava uma nova (nada é apagado).

// RetratoItem é uma linha do orçamento no momento da revisão.
type RetratoItem struct {
	ItemID       uuid.UUID `json:"item_id"`
	Codigo       string    `json:"codigo"`
	Nome         string    `json:"nome"`
	Variacao     string    `json:"variacao"`
	Quantidade   string    `json:"quantidade"`
	Unidade      string    `json:"unidade"`
	ValorUnit    string    `json:"valor_unit"`
	Desconto     string    `json:"desconto"`
	DescontoTipo string    `json:"desconto_tipo"`
	Subtotal     string    `json:"subtotal"`
}

// RetratoParcela é uma parcela do orçamento no momento da revisão.
type RetratoParcela struct {
	Numero     int    `json:"numero"`
	Vencimento string `json:"vencimento"`
	Valor      string `json:"valor"`
	FormaNome  string `json:"forma_nome"`
	Observacao string `json:"observacao"`
}

// Retrato é o que a tela mostra de uma revisão (sem custo, lucro nem margem).
type Retrato struct {
	ClienteNome   string           `json:"cliente_nome"`
	Validade      string           `json:"validade"`
	ValidadeAte   string           `json:"validade_ate"`
	PrazoEntrega  string           `json:"prazo_entrega"`
	Desconto      string           `json:"desconto"`
	DescontoTipo  string           `json:"desconto_tipo"`
	Frete         string           `json:"frete"`
	TotalProdutos string           `json:"total_produtos"`
	TotalServicos string           `json:"total_servicos"`
	Total         string           `json:"total"`
	Condicao      string           `json:"condicao"`
	Introducao    string           `json:"introducao"`
	Observacoes   string           `json:"observacoes"`
	Itens         []RetratoItem    `json:"itens"`
	Parcelas      []RetratoParcela `json:"parcelas"`
}

// dadosRevisao é o que fica no jsonb: o retrato para exibir e a entrada para restaurar pelo `Atualizar`.
type dadosRevisao struct {
	Retrato Retrato     `json:"retrato"`
	Entrada PedidoInput `json:"entrada"`
}

// RevisaoResumo é uma linha do histórico.
type RevisaoResumo struct {
	ID        uuid.UUID `json:"id"`
	Numero    int       `json:"numero" doc:"Sequencial por orçamento, a partir de 1, sem buracos"`
	Motivo    string    `json:"motivo"`
	CriadaPor string    `json:"criada_por"`
	CriadaEm  time.Time `json:"criada_em"`
	Total     string    `json:"total"`
	Linhas    int       `json:"linhas" doc:"Quantidade de linhas de item na revisão"`
}

// Revisao é uma revisão com o retrato completo.
type Revisao struct {
	RevisaoResumo
	Retrato Retrato `json:"retrato"`
}

// CampoDiferente é um campo do orçamento que mudou entre as duas revisões.
type CampoDiferente struct {
	Campo  string `json:"campo" doc:"Chave do campo (ex.: total, validade_ate, parcela_1)"`
	Rotulo string `json:"rotulo"`
	Antes  string `json:"antes"`
	Depois string `json:"depois"`
}

// LinhaDiferente é uma linha de item adicionada, removida ou alterada.
type LinhaDiferente struct {
	ItemID         uuid.UUID  `json:"item_id"`
	Nome           string     `json:"nome"`
	FotoID         *uuid.UUID `json:"foto_id,omitempty" doc:"Foto principal do produto (GET /campo/foto/{id})"`
	Unidade        string     `json:"unidade"`
	Mudanca        string     `json:"mudanca" enum:"adicionada,removida,alterada"`
	QuantidadeDe   string     `json:"quantidade_de"`
	QuantidadePara string     `json:"quantidade_para"`
	ValorDe        string     `json:"valor_de"`
	ValorPara      string     `json:"valor_para"`
	DescontoDe     string     `json:"desconto_de"`
	DescontoPara   string     `json:"desconto_para"`
	SubtotalDe     string     `json:"subtotal_de"`
	SubtotalPara   string     `json:"subtotal_para"`
}

// Comparacao é o resultado de comparar duas revisões (ou uma revisão com o orçamento atual).
type Comparacao struct {
	De         Revisao          `json:"de"`
	Para       Revisao          `json:"para" doc:"Com numero 0, é o orçamento atual (ainda sem revisão)"`
	Campos     []CampoDiferente `json:"campos"`
	Linhas     []LinhaDiferente `json:"linhas"`
	TotalDe    string           `json:"total_de"`
	TotalPara  string           `json:"total_para"`
	Diferenca  string           `json:"diferenca" doc:"total_para menos total_de"`
	SemMudanca bool             `json:"sem_mudanca"`
}

// ---------- retrato ----------

func retratoDe(p Pedido) Retrato {
	r := Retrato{ClienteNome: p.ClienteNome, Validade: p.Validade, ValidadeAte: p.ValidadeAte, PrazoEntrega: p.PrazoEntrega,
		Desconto: p.Desconto, DescontoTipo: p.DescontoTipo, Frete: p.Frete, TotalProdutos: p.TotalProdutos, TotalServicos: p.TotalServicos,
		Total: p.Total, Condicao: p.Condicao, Introducao: p.Introducao, Observacoes: p.Observacoes,
		Itens: []RetratoItem{}, Parcelas: []RetratoParcela{}}
	for _, it := range p.Itens {
		r.Itens = append(r.Itens, RetratoItem{ItemID: it.ItemID, Codigo: it.Codigo, Nome: it.Nome, Variacao: it.Variacao, Quantidade: it.Quantidade,
			Unidade: it.Unidade, ValorUnit: it.ValorUnit, Desconto: it.Desconto, DescontoTipo: it.DescontoTipo, Subtotal: it.Subtotal})
	}
	for _, pc := range p.Parcelas {
		r.Parcelas = append(r.Parcelas, RetratoParcela{Numero: pc.Numero, Vencimento: pc.Vencimento, Valor: pc.Valor, FormaNome: pc.FormaNome, Observacao: pc.Observacao})
	}
	return r
}

// entradaDe refaz a entrada completa do orçamento (para restaurar): o `inputDe` de sempre, com o que ele não leva (data,
// validade em data, condição de pagamento, parcelas com desconto por antecipação e lotes escolhidos).
func entradaDe(p Pedido) PedidoInput {
	in := inputDe(p)
	in.Data = p.DataOrcamento
	if p.ValidadeAte != "" {
		v := p.ValidadeAte
		in.ValidadeAte = &v
	}
	in.CondicaoPagamentoID = p.CondicaoPagamentoID
	in.Parcelas = nil
	for _, pc := range p.Parcelas {
		in.Parcelas = append(in.Parcelas, parcelaInputDe(pc))
	}
	for i, it := range p.Itens {
		in.Itens[i].Lotes = lotesInput(it.lotesEscolhidos)
	}
	return in
}

func dadosDe(p Pedido) dadosRevisao {
	return dadosRevisao{Retrato: retratoDe(p), Entrada: entradaDe(p)}
}

// fatoresDaRevisao recupera do retrato (quantidade na unidade base ÷ quantidade de embalagens) o fator que a revisão anterior ao
// campo «fator» não guardou na entrada: restaurar volta à caixa daquela versão (fator-61b).
func fatoresDaRevisao(in *PedidoInput, r Retrato) {
	if len(r.Itens) != len(in.Itens) {
		return
	}
	for i := range in.Itens {
		it := &in.Itens[i]
		if it.Fator != "" || it.EmbalagemID == nil {
			continue
		}
		if caixas := num.DecOuZero(it.Quantidade); caixas.IsPositive() {
			it.Fator = num.DecOuZero(r.Itens[i].Quantidade).Div(caixas).Round(6).String()
		}
	}
}

// ---------- leitura ----------

// pedidoDeOrcamento lê o pedido (com a trava da linha, se pedida) e confere que ele é, ou foi, um orçamento da empresa.
func pedidoDeOrcamento(ctx context.Context, tx pgx.Tx, id uuid.UUID, lock bool) (Pedido, error) {
	p, err := obterPedido(ctx, tx, id, lock)
	if err != nil {
		return p, err
	}
	if p.NumeroOrcamento == nil {
		return Pedido{}, apperr.NotFound("Orçamento")
	}
	return p, nil
}

func (s *Service) ListarRevisoes(ctx context.Context, id uuid.UUID) ([]RevisaoResumo, error) {
	if err := perms.Require(ctx, perm(Orcamento, "ver")); err != nil {
		return nil, err
	}
	out := []RevisaoResumo{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := pedidoDeOrcamento(ctx, tx, id, false); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, revisaoSelect+` WHERE r.pedido_id = $1 ORDER BY r.numero DESC`, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			r, _, err := lerRevisao(rows)
			if err != nil {
				return err
			}
			out = append(out, r.RevisaoResumo)
		}
		return rows.Err()
	})
	return out, err
}

func (s *Service) ObterRevisao(ctx context.Context, id uuid.UUID, numero int) (Revisao, error) {
	if err := perms.Require(ctx, perm(Orcamento, "ver")); err != nil {
		return Revisao{}, err
	}
	var out Revisao
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		if _, err = pedidoDeOrcamento(ctx, tx, id, false); err != nil {
			return err
		}
		out, _, err = revisaoDoPedido(ctx, tx, id, numero)
		return err
	})
	return out, err
}

const revisaoSelect = `SELECT r.id, r.numero, r.motivo, coalesce(u.nome, ''), r.criada_em, r.dados
	FROM pedido_revisoes r LEFT JOIN users u ON u.id = r.criada_por`

func lerRevisao(row pgx.Row) (Revisao, dadosRevisao, error) {
	var r Revisao
	var raw []byte
	if err := row.Scan(&r.ID, &r.Numero, &r.Motivo, &r.CriadaPor, &r.CriadaEm, &raw); err != nil {
		return r, dadosRevisao{}, err
	}
	var d dadosRevisao
	if err := json.Unmarshal(raw, &d); err != nil {
		return r, d, err
	}
	r.Retrato = d.Retrato
	r.Total, r.Linhas = d.Retrato.Total, len(d.Retrato.Itens)
	return r, d, nil
}

func revisaoDoPedido(ctx context.Context, tx pgx.Tx, id uuid.UUID, numero int) (Revisao, dadosRevisao, error) {
	r, d, err := lerRevisao(tx.QueryRow(ctx, revisaoSelect+` WHERE r.pedido_id = $1 AND r.numero = $2`, id, numero))
	if err == pgx.ErrNoRows {
		return r, d, apperr.NotFound("Revisão")
	}
	return r, d, err
}

// ---------- gravação ----------

// gravarRevisao guarda o retrato do pedido como a próxima revisão. O pedido precisa estar travado (`FOR UPDATE`) na transação:
// é a trava que mantém a numeração sem buraco nem repetição quando duas pessoas pedem ao mesmo tempo.
func gravarRevisao(ctx context.Context, tx pgx.Tx, p Pedido, motivo string) (Revisao, error) {
	d := dadosDe(p)
	raw, err := json.Marshal(d)
	if err != nil {
		return Revisao{}, err
	}
	var numero int
	if err := tx.QueryRow(ctx, `SELECT coalesce(max(numero), 0) + 1 FROM pedido_revisoes WHERE pedido_id = $1`, p.ID).Scan(&numero); err != nil {
		return Revisao{}, err
	}
	var por *uuid.UUID
	if u := authctx.Atual(ctx).UserID; u != uuid.Nil {
		por = &u
	}
	id := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `INSERT INTO pedido_revisoes (id, pedido_id, numero, dados, motivo, criada_por) VALUES ($1, $2, $3, $4, $5, $6)`,
		id, p.ID, numero, raw, motivo, por); err != nil {
		return Revisao{}, err
	}
	r, _, err := lerRevisao(tx.QueryRow(ctx, revisaoSelect+` WHERE r.id = $1`, id))
	return r, err
}

// CriarRevisao guarda o orçamento como está agora. Só vale para orçamento: venda concretizada não tem revisão (a auditoria
// do pedido guarda o resto).
func (s *Service) CriarRevisao(ctx context.Context, id uuid.UUID, motivo string) (Revisao, error) {
	if err := perms.Require(ctx, perm(Orcamento, "editar")); err != nil {
		return Revisao{}, err
	}
	motivo = strings.TrimSpace(motivo)
	if len([]rune(motivo)) > 300 {
		return Revisao{}, apperr.Invalid(map[string]string{"motivo": "Use até 300 caracteres."})
	}
	var out Revisao
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		defer func() {
			if err == nil {
				// ID próprio: ver Anotar (aprovações)
				err = audit.Log(ctx, tx, "pedido_revisao", uuid.Must(uuid.NewV7()), "criada", map[string]any{"pedido_id": id, "numero": out.Numero})
			}
		}()
		p, err := pedidoDeOrcamento(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if err := soOrcamento(p); err != nil {
			return err
		}
		out, err = gravarRevisao(ctx, tx, p, motivo)
		return err
	})
	return out, err
}

func soOrcamento(p Pedido) error {
	if p.Etapa != Orcamento {
		return apperr.Conflict("Este orçamento já foi convertido em venda: não recebe novas revisões.")
	}
	return nil
}

// RestaurarRevisao devolve ao orçamento o conteúdo de uma revisão e grava o resultado como uma revisão nova. Tudo numa só
// transação, com o pedido travado: se o orçamento mudou desde a última revisão, o estado atual é guardado antes (para não
// perder o que ainda não tinha revisão), mas só se a gravação deu certo. `versao` (atualizado_em lido pela tela) vale como
// na edição: se o orçamento mudou, 409 e nada é gravado.
func (s *Service) RestaurarRevisao(ctx context.Context, id uuid.UUID, numero int, versao *time.Time) (Revisao, error) {
	if err := perms.Require(ctx, perm(Orcamento, "editar")); err != nil {
		return Revisao{}, err
	}
	var out Revisao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		p, err := pedidoDeOrcamento(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if err := soOrcamento(p); err != nil {
			return err
		}
		_, alvo, err := revisaoDoPedido(ctx, tx, id, numero)
		if err != nil {
			return err
		}
		var ultima []byte
		semRevisao := false
		if err := tx.QueryRow(ctx, `SELECT dados FROM pedido_revisoes WHERE pedido_id = $1 ORDER BY numero DESC LIMIT 1`, id).Scan(&ultima); err == pgx.ErrNoRows {
			semRevisao = true
		} else if err != nil {
			return err
		}
		atual, err := json.Marshal(dadosDe(p))
		if err != nil {
			return err
		}
		antes := semRevisao || !jsonIgual(atual, ultima)
		entrada := alvo.Entrada
		entrada.versao = versao
		fatoresDaRevisao(&entrada, alvo.Retrato)
		entrada.ManterCaixas()
		// o mesmo `gravar` da edição (trava, versão, regras), dentro desta transação: se falhar, nada fica gravado
		if _, _, err := s.gravar(ctx, tx, Orcamento, id, entrada, nil); err != nil {
			return err
		}
		if antes {
			if _, err := gravarRevisao(ctx, tx, p, fmt.Sprintf("Antes de restaurar a revisão %d", numero)); err != nil {
				return err
			}
		}
		novo, err := obterPedido(ctx, tx, id, false)
		if err != nil {
			return err
		}
		out, err = gravarRevisao(ctx, tx, novo, fmt.Sprintf("Restaurada a revisão %d", numero))
		return err
	})
	return out, err
}

func jsonIgual(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	xa, _ := json.Marshal(x)
	yb, _ := json.Marshal(y)
	return bytes.Equal(xa, yb)
}

// ---------- comparação ----------

// CompararRevisoes compara a revisão `de` com a revisão `para`; `para` = 0 compara com o orçamento como está agora.
func (s *Service) CompararRevisoes(ctx context.Context, id uuid.UUID, de, para int) (Comparacao, error) {
	if err := perms.Require(ctx, perm(Orcamento, "ver")); err != nil {
		return Comparacao{}, err
	}
	var a, b Revisao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// o orçamento (e a loja dele, S-04) vem antes da validação dos números: quem não tem a loja recebe 403, não 422
		p, err := pedidoDeOrcamento(ctx, tx, id, false)
		if err != nil {
			return err
		}
		if de <= 0 || para < 0 {
			return apperr.Invalid(map[string]string{"de": "Informe o número de uma revisão."})
		}
		if a, _, err = revisaoDoPedido(ctx, tx, id, de); err != nil {
			return err
		}
		if para == 0 {
			b = Revisao{RevisaoResumo: RevisaoResumo{Numero: 0, Motivo: "Orçamento atual", CriadaEm: p.AtualizadoEm, Total: p.Total, Linhas: len(p.Itens)}, Retrato: retratoDe(p)}
			return nil
		}
		b, _, err = revisaoDoPedido(ctx, tx, id, para)
		return err
	})
	if err != nil {
		return Comparacao{}, err
	}
	out := comparar(a, b)
	return out, s.db.Tx(ctx, func(tx pgx.Tx) error {
		return anexo.PreencherFotos(ctx, tx, out.Linhas, func(l *LinhaDiferente) (uuid.UUID, **uuid.UUID) { return l.ItemID, &l.FotoID })
	})
}

func comparar(a, b Revisao) Comparacao {
	c := Comparacao{De: a, Para: b, Campos: []CampoDiferente{}, Linhas: []LinhaDiferente{}, TotalDe: a.Retrato.Total, TotalPara: b.Retrato.Total}
	c.Diferenca = diferencaValor(a.Retrato.Total, b.Retrato.Total)
	x, y := a.Retrato, b.Retrato
	campo := func(chave, rotulo, antes, depois string) {
		if antes != depois {
			c.Campos = append(c.Campos, CampoDiferente{Campo: chave, Rotulo: rotulo, Antes: antes, Depois: depois})
		}
	}
	campo("cliente_nome", "Cliente", x.ClienteNome, y.ClienteNome)
	campo("validade", "Validade", x.Validade, y.Validade)
	campo("validade_ate", "Válido até", x.ValidadeAte, y.ValidadeAte)
	campo("prazo_entrega", "Prazo de entrega", x.PrazoEntrega, y.PrazoEntrega)
	campo("desconto", "Desconto geral", descontoTexto(x.Desconto, x.DescontoTipo), descontoTexto(y.Desconto, y.DescontoTipo))
	campo("frete", "Frete", x.Frete, y.Frete)
	campo("condicao", "Condição de pagamento", x.Condicao, y.Condicao)
	campo("introducao", "Introdução", x.Introducao, y.Introducao)
	campo("observacoes", "Observações", x.Observacoes, y.Observacoes)
	campo("total_produtos", "Total de produtos", x.TotalProdutos, y.TotalProdutos)
	campo("total_servicos", "Total de serviços", x.TotalServicos, y.TotalServicos)
	campo("total", "Total", x.Total, y.Total)
	n := len(x.Parcelas)
	if len(y.Parcelas) > n {
		n = len(y.Parcelas)
	}
	for i := 0; i < n; i++ {
		var antes, depois string
		if i < len(x.Parcelas) {
			antes = parcelaTexto(x.Parcelas[i])
		}
		if i < len(y.Parcelas) {
			depois = parcelaTexto(y.Parcelas[i])
		}
		campo(fmt.Sprintf("parcela_%d", i+1), fmt.Sprintf("Parcela %d", i+1), antes, depois)
	}
	c.Linhas = compararLinhas(x.Itens, y.Itens)
	c.SemMudanca = len(c.Campos) == 0 && len(c.Linhas) == 0
	return c
}

func parcelaTexto(p RetratoParcela) string {
	t := p.Vencimento + " · " + p.Valor
	if p.FormaNome != "" {
		t += " · " + p.FormaNome
	}
	return t
}

func descontoTexto(valor, tipo string) string {
	if valor == "" || valor == "0" || valor == "0.00" {
		return ""
	}
	if tipo == "percentual" {
		return valor + "%"
	}
	return valor
}

// chaveLinha distingue duas linhas do mesmo item pela ordem em que aparecem.
func chaveLinhas(ls []RetratoItem) ([]string, map[string]RetratoItem) {
	vistos := map[uuid.UUID]int{}
	ordem := make([]string, 0, len(ls))
	m := make(map[string]RetratoItem, len(ls))
	for _, l := range ls {
		vistos[l.ItemID]++
		k := fmt.Sprintf("%s#%d", l.ItemID, vistos[l.ItemID])
		ordem = append(ordem, k)
		m[k] = l
	}
	return ordem, m
}

func compararLinhas(antes, depois []RetratoItem) []LinhaDiferente {
	out := []LinhaDiferente{}
	ordemA, ma := chaveLinhas(antes)
	ordemB, mb := chaveLinhas(depois)
	for _, k := range ordemA {
		a := ma[k]
		b, ok := mb[k]
		switch {
		case !ok:
			out = append(out, LinhaDiferente{ItemID: a.ItemID, Nome: nomeLinha(a), Unidade: a.Unidade, Mudanca: "removida", QuantidadeDe: a.Quantidade, ValorDe: a.ValorUnit, DescontoDe: descontoTexto(a.Desconto, a.DescontoTipo), SubtotalDe: a.Subtotal})
		case a.Quantidade != b.Quantidade || a.ValorUnit != b.ValorUnit || descontoTexto(a.Desconto, a.DescontoTipo) != descontoTexto(b.Desconto, b.DescontoTipo) || a.Subtotal != b.Subtotal:
			out = append(out, LinhaDiferente{ItemID: a.ItemID, Nome: nomeLinha(b), Unidade: b.Unidade, Mudanca: "alterada",
				QuantidadeDe: a.Quantidade, QuantidadePara: b.Quantidade, ValorDe: a.ValorUnit, ValorPara: b.ValorUnit,
				DescontoDe: descontoTexto(a.Desconto, a.DescontoTipo), DescontoPara: descontoTexto(b.Desconto, b.DescontoTipo),
				SubtotalDe: a.Subtotal, SubtotalPara: b.Subtotal})
		}
	}
	for _, k := range ordemB {
		if _, ok := ma[k]; !ok {
			b := mb[k]
			out = append(out, LinhaDiferente{ItemID: b.ItemID, Nome: nomeLinha(b), Unidade: b.Unidade, Mudanca: "adicionada", QuantidadePara: b.Quantidade, ValorPara: b.ValorUnit, DescontoPara: descontoTexto(b.Desconto, b.DescontoTipo), SubtotalPara: b.Subtotal})
		}
	}
	return out
}

// diferencaValor devolve depois − antes, em texto (valores vazios contam como zero).
func diferencaValor(antes, depois string) string {
	a := num.DecOuZero(antes)
	b := num.DecOuZero(depois)
	return dinheiro(b.Sub(a))
}

func nomeLinha(l RetratoItem) string {
	if l.Variacao != "" {
		return l.Nome + " · " + l.Variacao
	}
	return l.Nome
}
