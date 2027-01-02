package vendas

import (
	"context"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/fechamento"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/acesso/consumo"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/devolucao"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// ---------- Trocas e devoluções ----------
// A devolução volta itens de uma venda: devolve o estoque (movimento.Aplicar, origem "devolucao") e devolve o valor
// em dinheiro (estorno, que sai como lançamento no Financeiro) ou em vale-compra. A troca é uma devolução cujo valor vira vale,
// pronto para pagar a venda nova. No financeiro (V-01b), o valor abate as contas a receber em aberto
// da venda e o estorno em dinheiro vira um lançamento de saída.

const (
	permDevVer   = "vendas.devolucoes.ver"
	permDevCriar = "vendas.devolucoes.criar"
)

type DevolucaoItemInput struct {
	Ordem      int    `json:"ordem" minimum:"1" doc:"Nº da linha na venda (campo ordem da linha devolvível)"`
	Quantidade string `json:"quantidade" doc:"Quantidade que volta (até o vendido menos o já devolvido)"`
}

type DevolucaoInput struct {
	CodigoGerente string               `json:"codigo_gerente,omitempty" required:"false" writeOnly:"true" doc:"Apenas no estorno em dinheiro: autoriza o valor que excede o seu teto diário de pagamentos (módulo de permissões ativo)"`
	PedidoID      uuid.UUID            `json:"pedido_id" doc:"Venda de onde os itens voltam"`
	Tipo          string               `json:"tipo" enum:"devolucao,troca" doc:"troca: o valor é convertido em vale-compra para pagar a nova venda" jsonschema:"Valores: devolucao ou troca. Troca: o valor é convertido em vale-compra para pagar a nova venda"`
	Itens         []DevolucaoItemInput `json:"itens" minItems:"1" maxItems:"500" jsonschema:"itens devolvidos (ao menos 1)"`
	Destino       string               `json:"destino,omitempty" required:"false" enum:"estorno,vale," doc:"estorno = devolve em dinheiro (lançamento de saída no Financeiro); vale = gera vale-compra. Na troca, é sempre vale"`
	Observacao    string               `json:"observacao,omitempty" required:"false" maxLength:"300" jsonschema:"observações da devolução, opcional"`
}

type LinhaDevolvivel struct {
	Ordem      int        `json:"ordem"`
	ItemID     string     `json:"item_id"`
	Codigo     string     `json:"codigo"`
	Nome       string     `json:"nome"`
	Variacao   string     `json:"variacao"`
	Unidade    string     `json:"unidade"`
	Tipo       string     `json:"tipo" enum:"produto,servico"`
	Vendido    string     `json:"vendido"`
	Devolvido  string     `json:"devolvido"`
	Disponivel string     `json:"disponivel"`
	ValorUnit  string     `json:"valor_unit" doc:"Valor de venda por unidade, já com os descontos da linha e da venda"`
	Valor      string     `json:"valor" doc:"Valor líquido da linha toda"`
	FotoID     *uuid.UUID `json:"foto_id,omitempty" doc:"Foto principal do produto"`
}

type VendaParaDevolucao struct {
	PedidoID       uuid.UUID         `json:"pedido_id"`
	Numero         int64             `json:"numero"`
	Data           string            `json:"data"`
	ClienteID      *uuid.UUID        `json:"cliente_id"`
	ClienteNome    string            `json:"cliente_nome"`
	LojaID         uuid.UUID         `json:"loja_id"`
	LojaNome       string            `json:"loja_nome"`
	SituacaoNome   string            `json:"situacao_nome"`
	Total          string            `json:"total"`
	EstoqueLancado bool              `json:"estoque_lancado" doc:"A venda baixou o estoque: a devolução devolve"`
	JaDevolvido    string            `json:"ja_devolvido" doc:"Valor já devolvido em outras devoluções"`
	PodeDevolver   bool              `json:"pode_devolver"`
	Motivo         string            `json:"motivo" doc:"Por que não é possível devolver (quando pode_devolver é falso)"`
	Itens          []LinhaDevolvivel `json:"itens"`
}

type DevolucaoItem struct {
	Ordem       int        `json:"ordem"`
	PedidoOrdem int        `json:"pedido_ordem" doc:"Linha da venda"`
	ItemID      uuid.UUID  `json:"item_id"`
	Codigo      string     `json:"codigo"`
	Nome        string     `json:"nome"`
	Unidade     string     `json:"unidade"`
	Quantidade  string     `json:"quantidade"`
	ValorUnit   string     `json:"valor_unit" doc:"Valor líquido por unidade, o mesmo de «Valor un.» na venda que se devolve"`
	Valor       string     `json:"valor"`
	FotoID      *uuid.UUID `json:"foto_id,omitempty" doc:"Foto principal do produto"`
}

type Devolucao struct {
	NotaFiscalID     *uuid.UUID      `json:"nota_fiscal_id,omitempty"`
	ID               uuid.UUID       `json:"id"`
	Codigo           int64           `json:"codigo"`
	LojaID           uuid.UUID       `json:"loja_id"`
	LojaNome         string          `json:"loja_nome"`
	PedidoID         uuid.UUID       `json:"pedido_id"`
	PedidoNumero     int64           `json:"pedido_numero"`
	ClienteID        *uuid.UUID      `json:"cliente_id"`
	ClienteNome      string          `json:"cliente_nome"`
	Tipo             string          `json:"tipo" enum:"devolucao,troca"`
	Destino          string          `json:"destino" enum:"estorno,vale"`
	Situacao         string          `json:"situacao" enum:"concluida"`
	Valor            string          `json:"valor"`
	Abatido          string          `json:"abatido" doc:"Parte do valor que abateu contas a receber em aberto da venda (não volta ao cliente)"`
	ADevolver        string          `json:"a_devolver" doc:"Parte do valor que volta ao cliente, em dinheiro ou vale (valor menos abatido)"`
	Itens            []DevolucaoItem `json:"itens"`
	ValeID           *uuid.UUID      `json:"vale_id"`
	ValeCodigo       string          `json:"vale_codigo"`
	ValeSaldo        string          `json:"vale_saldo"`
	EstoqueDevolvido bool            `json:"estoque_devolvido"`
	LancouFinanceiro bool            `json:"lancou_financeiro" doc:"O estorno em dinheiro gerou um lançamento de saída no Financeiro"`
	Observacao       string          `json:"observacao"`
	AtorNome         string          `json:"ator_nome"`
	DevolvidoEm      time.Time       `json:"devolvido_em"`
}

type DevolucaoResumo struct {
	ID           uuid.UUID `json:"id"`
	Codigo       int64     `json:"codigo"`
	PedidoID     uuid.UUID `json:"pedido_id"`
	PedidoNumero int64     `json:"pedido_numero"`
	ClienteNome  string    `json:"cliente_nome"`
	Tipo         string    `json:"tipo" enum:"devolucao,troca"`
	Destino      string    `json:"destino" enum:"estorno,vale"`
	Situacao     string    `json:"situacao" enum:"concluida"`
	Valor        string    `json:"valor"`
	ValeCodigo   string    `json:"vale_codigo"`
	LojaNome     string    `json:"loja_nome"`
	DevolvidoEm  time.Time `json:"devolvido_em"`
}

type FiltroDevolucoes struct {
	Q            string `query:"q" doc:"Cliente, código da devolução ou número da venda"`
	LojaID       string `query:"loja_id" doc:"Padrão: loja atual"`
	PedidoNumero int64  `query:"pedido_numero" doc:"Número da venda"`
	ClienteID    string `query:"cliente_id" doc:"Devoluções das vendas deste cliente"`
	Tipo         string `query:"tipo" enum:"devolucao,troca,"`
	De           string `query:"de" doc:"Devolvido a partir de (AAAA-MM-DD)"`
	Ate          string `query:"ate" doc:"Devolvido até (AAAA-MM-DD)"`
	ValorDe      string `query:"valor_de"`
	ValorAte     string `query:"valor_ate"`
	Page         int    `query:"page" default:"1" minimum:"1"`
	PerPage      int    `query:"per_page" minimum:"1" maximum:"200"`
}

type PaginaDevolucoes struct {
	Items   []DevolucaoResumo `json:"items"`
	Total   int               `json:"total"`
	Soma    string            `json:"soma" doc:"Soma dos valores filtrados"`
	Page    int               `json:"page"`
	PerPage int               `json:"per_page"`
}

type FiltroBuscaVenda struct {
	Por    string `query:"por" default:"venda" enum:"venda,nfe,nfce" doc:"Forma de localização da venda: pelo número da venda ou pela nota fiscal autorizada (NF-e ou NFC-e)"`
	Numero string `query:"numero" doc:"Número da venda; com por=nfe ou nfce, o número da nota (aceita número/série) ou a chave de acesso de 44 caracteres"`
	Serie  string `query:"serie" doc:"Série da nota, quando o mesmo número existe em mais de uma série"`
	LojaID string `query:"loja_id" doc:"Padrão: loja atual"`
}

// ---------- Ajudas usadas por pedidos.go ----------

// semDevolucao impede estornar ou refazer o estoque de uma venda que já teve itens devolvidos (seria devolver duas vezes).
func semDevolucao(ctx context.Context, tx pgx.Tx, pedido uuid.UUID, numero int64) error {
	var tem bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM devolucoes WHERE pedido_id = $1)`, pedido).Scan(&tem); err != nil {
		return err
	}
	if tem {
		return apperr.Conflict(fmt.Sprintf("A venda nº %d já tem devolução registrada: o estoque dela não pode mais ser estornado ou refeito.", numero))
	}
	return nil
}

// liberarVales devolve aos vales o que a venda gastou (ao excluir a venda).
func liberarVales(ctx context.Context, tx pgx.Tx, p Pedido) error {
	if err := aplicarVales(ctx, tx, p.ID, p.Numero(), nil); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE pedido_parcelas SET vale_id = NULL, forma_id = NULL WHERE pedido_id = $1 AND vale_id IS NOT NULL`, p.ID)
	return err
}

// ---------- Leitura ----------

type linhaDev struct {
	ordem                            int
	it                               PedidoItem
	vendido, jaQtd, jaValor, liquido decimal.Decimal
}

func (l linhaDev) disponivel() decimal.Decimal { return l.vendido.Sub(l.jaQtd) }

// valorDe: o valor de q unidades da linha. O que sobra da linha sai pelo valor que falta, para a soma das devoluções fechar com a venda.
func (l linhaDev) valorDe(q decimal.Decimal) decimal.Decimal {
	return devolucao.ValorProporcional(l.liquido, l.jaValor, l.vendido, q, q.Equal(l.disponivel()))
}

// regraDevolucaoVenda diz ao devolucao.EscolherLinhas como a venda enxerga as linhas.
var regraDevolucaoVenda = devolucao.Regra[linhaDev]{
	NaoExiste:  "Esta linha não existe na venda.",
	Disponivel: linhaDev.disponivel,
	Excede: func(l linhaDev, _ decimal.Decimal) string {
		return fmt.Sprintf("%s: é possível devolver no máximo %s (vendido %s, já devolvido %s).", l.it.Nome, l.disponivel().String(), l.vendido.String(), l.jaQtd.String())
	},
	Valor: func(l linhaDev, q decimal.Decimal) decimal.Decimal { return l.valorDe(q) },
}

// linhasDevolviveis calcula, para cada linha da venda, o vendido, o já devolvido e o valor líquido
// (com o desconto da venda rateado proporcionalmente; o frete não volta).
func linhasDevolviveis(ctx context.Context, tx pgx.Tx, p Pedido) ([]linhaDev, decimal.Decimal, error) {
	rows, err := tx.Query(ctx, `SELECT di.pedido_ordem, sum(di.quantidade), sum(di.valor) FROM devolucao_itens di
		JOIN devolucoes d ON d.id = di.devolucao_id WHERE d.pedido_id = $1 GROUP BY di.pedido_ordem`, p.ID)
	if err != nil {
		return nil, decimal.Zero, err
	}
	ja2 := map[int]jaDevolvidoLinha{}
	for rows.Next() {
		var o int
		var x jaDevolvidoLinha
		if err := rows.Scan(&o, &x.q, &x.v); err != nil {
			rows.Close()
			return nil, decimal.Zero, err
		}
		ja2[o] = x
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, decimal.Zero, err
	}
	linhas, totalJa := ratearLinhas(p, ja2)
	return linhas, totalJa, nil
}

// jaDevolvidoLinha é a quantidade e o valor já devolvidos de uma linha.
type jaDevolvidoLinha struct{ q, v decimal.Decimal }

// ratearLinhas é a parte pura de linhasDevolviveis (a comissão usa só o líquido das linhas e não lê as devoluções aqui).
func ratearLinhas(p Pedido, ja2 map[int]jaDevolvidoLinha) ([]linhaDev, decimal.Decimal) {
	tp, _ := decimal.NewFromString(p.TotalProdutos)
	ts, _ := decimal.NewFromString(p.TotalServicos)
	dv, _ := decimal.NewFromString(p.DescontoValor)
	bruto := tp.Add(ts)
	liquido := decimal.Max(bruto.Sub(dv).Round(2), decimal.Zero)
	// Arredonda o acumulado e tira a diferença de cada linha. Assim o resíduo
	// fica distribuído sem valores negativos e a soma fecha com o líquido.
	acumulado, rateado := decimal.Zero, decimal.Zero
	out := make([]linhaDev, 0, len(p.Itens))
	totalJa := decimal.Zero
	for i, it := range p.Itens {
		q, _ := decimal.NewFromString(it.Quantidade)
		st, _ := decimal.NewFromString(it.Subtotal)
		acumulado = acumulado.Add(st)
		ateAqui := decimal.Zero
		if bruto.IsPositive() {
			ateAqui = acumulado.Mul(liquido).Div(bruto).Round(2)
		}
		x := ja2[i+1]
		out = append(out, linhaDev{ordem: i + 1, it: it, vendido: q, jaQtd: x.q, jaValor: x.v, liquido: ateAqui.Sub(rateado)})
		rateado = ateAqui
		totalJa = totalJa.Add(x.v)
	}
	return out, totalJa
}

// linhaSemUnidades acha a primeira linha com valor e sem unidades (ROB-123): quantidade que arredondou para zero depois do fator
// da embalagem, ou pedido migrado. O cliente pagou por ela e não há quantidade para devolver; em vez de a devolução dizer «já
// devolvidos» e deixar o valor sem volta, a tela avisa.
func linhaSemUnidades(linhas []linhaDev) (linhaDev, bool) {
	for _, l := range linhas {
		if !l.vendido.IsPositive() && l.liquido.IsPositive() {
			return l, true
		}
	}
	return linhaDev{}, false
}

func montarVendaParaDevolucao(ctx context.Context, tx pgx.Tx, p Pedido) (VendaParaDevolucao, []linhaDev, error) {
	linhas, ja, err := linhasDevolviveis(ctx, tx, p)
	if err != nil {
		return VendaParaDevolucao{}, nil, err
	}
	precisao, err := num.LerPrecisao(ctx, tx)
	if err != nil {
		return VendaParaDevolucao{}, nil, err
	}
	v := VendaParaDevolucao{PedidoID: p.ID, Numero: p.Numero(), Data: p.DataVenda, ClienteID: p.ClienteID, ClienteNome: p.ClienteNome,
		LojaID: p.LojaID, LojaNome: p.LojaNome, SituacaoNome: p.Situacao.Nome, Total: p.Total, EstoqueLancado: p.EstoqueLancado, JaDevolvido: num.S2(ja),
		PodeDevolver: true, Itens: make([]LinhaDevolvivel, 0, len(linhas))}
	if p.Etapa != Venda {
		v.PodeDevolver, v.Motivo = false, "Só vendas podem ter devolução."
	} else if p.Importado {
		v.PodeDevolver, v.Motivo = false, "Esta venda foi importada de planilha: é apenas histórico, sem estoque nem financeiro. Não há itens a devolver."
	} else if !p.Situacao.LancaEstoque && !p.Situacao.LancaFinanceiro && !p.EstoqueLancado {
		v.PodeDevolver, v.Motivo = false, fmt.Sprintf("A venda está em %s, que ainda não concretiza a venda: não há baixa nem recebimento registrado.", p.Situacao.Nome)
	}
	if sem, ok := linhaSemUnidades(linhas); ok && v.PodeDevolver {
		v.PodeDevolver, v.Motivo = false, fmt.Sprintf("A linha %d (%s) está com quantidade zero mas tem valor de %s: não é possível devolver pela quantidade. Corrija a quantidade da linha antes de devolver.", sem.ordem, sem.it.Nome, br.Reais(sem.liquido))
	}
	tem := false
	for _, l := range linhas {
		un := devolucao.ValorUnitario(l.liquido, l.vendido)
		v.Itens = append(v.Itens, LinhaDevolvivel{Ordem: l.ordem, ItemID: l.it.ItemID.String(), Codigo: l.it.Codigo, Nome: l.it.Nome, Variacao: l.it.Variacao, Unidade: l.it.Unidade,
			Tipo: l.it.Tipo, Vendido: l.vendido.String(), Devolvido: l.jaQtd.String(), Disponivel: l.disponivel().String(), ValorUnit: precisao.UnitarioTexto(un), Valor: num.S2(l.liquido)})
		if l.disponivel().IsPositive() {
			tem = true
		}
	}
	if v.PodeDevolver && !tem {
		v.PodeDevolver, v.Motivo = false, "Todos os itens desta venda já foram devolvidos."
	}
	if err := anexo.PreencherFotos(ctx, tx, v.Itens, func(l *LinhaDevolvivel) (uuid.UUID, **uuid.UUID) {
		id, _ := uuid.Parse(l.ItemID)
		return id, &l.FotoID
	}); err != nil {
		return v, nil, err
	}
	return v, linhas, nil
}

// BuscarVenda acha a venda que volta para a loja e mostra o que ainda dá para devolver.
func (s *Service) BuscarVenda(ctx context.Context, fl FiltroBuscaVenda) (VendaParaDevolucao, error) {
	if err := perms.Require(ctx, permDevCriar+"|"+permDevVer); err != nil {
		return VendaParaDevolucao{}, err
	}
	por := fl.Por
	if por == "" {
		por = "venda"
	}
	if por != "venda" && por != "nfe" && por != "nfce" {
		return VendaParaDevolucao{}, apperr.Invalid(map[string]string{"por": "Busque pelo número da venda, da NF-e ou da NFC-e."})
	}
	var n int64
	if por == "venda" {
		var err error
		if n, err = strconv.ParseInt(strings.TrimSpace(fl.Numero), 10, 64); err != nil || n <= 0 {
			return VendaParaDevolucao{}, apperr.Invalid(map[string]string{"numero": "Informe o número da venda."})
		}
	}
	var out VendaParaDevolucao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := perms.LojaDoFiltro(ctx, tx, fl.LojaID)
		if err != nil {
			return err
		}
		var id uuid.UUID
		if por != "venda" {
			if id, err = pedidoDaNota(ctx, tx, loja, por, fl); err != nil {
				return err
			}
		} else if err := tx.QueryRow(ctx, `SELECT id FROM pedidos WHERE loja_id = $1 AND numero_venda = $2 AND etapa = 'venda' AND deleted_at IS NULL`, loja, n).Scan(&id); err == pgx.ErrNoRows {
			return apperr.Invalid(map[string]string{"numero": fmt.Sprintf("Não há venda nº %d nesta loja.", n)})
		} else if err != nil {
			return err
		}
		p, err := obterPedido(ctx, tx, id, false)
		if err != nil {
			return err
		}
		out, _, err = montarVendaParaDevolucao(ctx, tx, p)
		return err
	})
	return out, err
}

// pedidoDaNota acha a venda da nota fiscal autorizada (NF-e modelo 55 ou NFC-e modelo 65) da loja. O campo aceita a chave de 44
// caracteres (leitor de código de barras, colagem; o dígito verificador vem de fiscal.ValidarChave) ou o número da nota, com a
// série opcional («123/2» ou o campo série). Mesmo número em séries diferentes pede a série.
func pedidoDaNota(ctx context.Context, tx pgx.Tx, loja uuid.UUID, por string, fl FiltroBuscaVenda) (uuid.UUID, error) {
	modelo, rotulo := 55, "NF-e"
	if por == "nfce" {
		modelo, rotulo = 65, "NFC-e"
	}
	erro := func(campo, msg string) error { return apperr.Invalid(map[string]string{campo: msg}) }
	// o leitor e a colagem trazem espaços, pontos e traços: ficam só letras, números e a barra da série («12-1» vale «12/1»)
	campo := strings.Map(func(r rune) rune {
		switch {
		case r == '-':
			return '/'
		case r == '/' || (r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z'):
			return r
		case r >= 'a' && r <= 'z':
			return r - 32
		}
		return -1
	}, fl.Numero)
	if semBarra := strings.ReplaceAll(campo, "/", ""); len(semBarra) >= 40 {
		campo = semBarra // chave colada com traços
	}
	if campo == "" {
		return uuid.Nil, erro("numero", "Informe o número ou a chave de acesso da "+rotulo+".")
	}
	where, args := "", []any{loja, modelo}
	if len(campo) >= 40 { // número de nota tem no máximo 9 dígitos: isto é uma chave (ou um erro de leitura)
		if err := fiscal.ValidarChave(campo); err != nil {
			return uuid.Nil, erro("numero", "Chave de acesso inválida: "+strings.TrimPrefix(err.Error(), "chave de acesso ")+".")
		}
		if m := campo[20:22]; m != fmt.Sprint(modelo) && (m == "55" || m == "65") {
			outro := map[string]string{"55": "NF-e", "65": "NFC-e"}[m]
			return uuid.Nil, erro("numero", "Esta chave é de "+outro+": escolha "+outro+" em «Buscar por».")
		}
		where, args = ` AND chave = $3`, append(args, campo)
	} else {
		numTxt, serTxt, _ := strings.Cut(campo, "/")
		if s := strings.TrimSpace(fl.Serie); s != "" {
			serTxt = s
		}
		n, err := strconv.ParseInt(numTxt, 10, 64)
		if err != nil || n <= 0 {
			return uuid.Nil, erro("numero", "Informe o número ou a chave de acesso (44 caracteres) da "+rotulo+".")
		}
		where, args = ` AND numero = $3`, append(args, n)
		if serTxt != "" {
			ser, err := strconv.Atoi(serTxt)
			if err != nil || ser < 0 {
				return uuid.Nil, erro("serie", "Série inválida.")
			}
			where, args = where+` AND serie = $4`, append(args, ser)
		}
	}
	rows, err := tx.Query(ctx, `SELECT serie, numero, status, pedido_id FROM notas_fiscais
		WHERE loja_id = $1 AND modelo = $2 AND deleted_at IS NULL AND finalidade = 1 AND tipo_operacao = 1
		  AND ambiente = coalesce((SELECT CASE WHEN $2 = 65 THEN f.nfce_ambiente ELSE f.nfe_ambiente END FROM fiscal_lojas f WHERE f.loja_id = $1), 2)`+where+` ORDER BY serie, numero, (status = 'autorizada') DESC`, args...)
	if err != nil {
		return uuid.Nil, err
	}
	type nota struct {
		serie, numero int64
		status        string
		pedido        *uuid.UUID
	}
	notas, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (nota, error) {
		var x nota
		return x, r.Scan(&x.serie, &x.numero, &x.status, &x.pedido)
	})
	if err != nil {
		return uuid.Nil, err
	}
	if len(notas) == 0 {
		return uuid.Nil, erro("numero", "Não há "+rotulo+" com este número ou chave nesta loja.")
	}
	series := map[int64]bool{}
	for _, x := range notas {
		series[x.serie] = true
	}
	if len(series) > 1 {
		return uuid.Nil, erro("serie", fmt.Sprintf("Há %s de mesmo número em mais de uma série. Informe a série.", rotulo))
	}
	x := notas[0] // a autorizada vem primeiro
	if x.status != "autorizada" {
		motivo := map[string]string{"cancelada": "foi cancelada", "denegada": "foi denegada", "inutilizada": "foi inutilizada"}[x.status]
		if motivo == "" {
			motivo = "não foi autorizada"
		}
		return uuid.Nil, erro("numero", fmt.Sprintf("Esta nota não é uma venda válida: a %s nº %d %s.", rotulo, x.numero, motivo))
	}
	if x.pedido == nil {
		return uuid.Nil, erro("numero", fmt.Sprintf("A %s nº %d não está vinculada a uma venda.", rotulo, x.numero))
	}
	return *x.pedido, nil
}

const devCols = `d.id, d.codigo, d.loja_id, l.nome, d.pedido_id, coalesce(p.numero_venda, 0), d.cliente_id, coalesce(c.razao_social, c.nome, ''), d.tipo, d.destino, d.situacao, d.valor, d.abatido,
	d.vale_id, coalesce(v.codigo,''), coalesce(v.saldo, 0), d.estoque_devolvido, coalesce(d.observacao,''), coalesce(d.ator_nome,''), d.created_at,
	EXISTS (SELECT 1 FROM lancamentos x WHERE x.origem = 'devolucao' AND x.origem_id = d.id AND x.deleted_at IS NULL),
  (SELECT id FROM notas_fiscais n WHERE n.devolucao_venda_id=d.id AND n.deleted_at IS NULL AND n.status NOT IN ('cancelada','denegada','inutilizada') AND (n.contingencia_substituta_id IS NULL OR n.status='autorizada') ORDER BY n.contingencia_substituta_id IS NOT NULL LIMIT 1)`
const devFrom = ` FROM devolucoes d JOIN lojas l ON l.id = d.loja_id JOIN pedidos p ON p.id = d.pedido_id
	LEFT JOIN pessoas c ON c.id = d.cliente_id LEFT JOIN vales_compra v ON v.id = d.vale_id`

func obterDevolucao(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Devolucao, error) {
	var d Devolucao
	var valor, abatido, saldo decimal.Decimal
	err := tx.QueryRow(ctx, `SELECT `+devCols+devFrom+` WHERE d.id = $1`, id).Scan(&d.ID, &d.Codigo, &d.LojaID, &d.LojaNome, &d.PedidoID, &d.PedidoNumero, &d.ClienteID, &d.ClienteNome,
		&d.Tipo, &d.Destino, &d.Situacao, &valor, &abatido, &d.ValeID, &d.ValeCodigo, &saldo, &d.EstoqueDevolvido, &d.Observacao, &d.AtorNome, &d.DevolvidoEm, &d.LancouFinanceiro, &d.NotaFiscalID)
	if err == pgx.ErrNoRows {
		return d, apperr.NotFound("Devolução")
	}
	if err != nil {
		return d, err
	}
	if err := perms.RequireLoja(ctx, tx, d.LojaID); err != nil {
		return d, err
	}
	if err := acesso.ExigirRegistro(ctx, tx, acesso.DomDevolucoes, acesso.OpVer, id, "Devolução"); err != nil { // PERM-05
		return d, err
	}
	d.Valor, d.Abatido, d.ADevolver, d.ValeSaldo = num.S2(valor), num.S2(abatido), num.S2(valor.Sub(abatido)), num.S2(saldo)
	precisao, err := num.LerPrecisao(ctx, tx)
	if err != nil {
		return d, err
	}
	rows, err := tx.Query(ctx, `SELECT x.ordem, x.pedido_ordem, x.item_id, i.codigo, i.nome, coalesce(u.sigla,''), x.quantidade, x.valor, `+anexo.FotoItem("i.id", "i.pai_id")+`
		FROM devolucao_itens x JOIN itens i ON i.id = x.item_id
		LEFT JOIN unidades u ON u.id = coalesce(i.unidade_id, (SELECT y.unidade_id FROM itens y WHERE y.id = i.pai_id))
		WHERE x.devolucao_id = $1 ORDER BY x.ordem`, id)
	if err != nil {
		return d, err
	}
	d.Itens, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (DevolucaoItem, error) {
		var it DevolucaoItem
		var q, v decimal.Decimal
		err := r.Scan(&it.Ordem, &it.PedidoOrdem, &it.ItemID, &it.Codigo, &it.Nome, &it.Unidade, &q, &v, &it.FotoID)
		it.Quantidade, it.Valor = q.String(), num.S2(v)
		it.ValorUnit = precisao.UnitarioTexto(devolucao.ValorUnitario(v, q))
		return it, err
	})
	return d, err
}

func (s *Service) ObterDevolucao(ctx context.Context, id uuid.UUID) (Devolucao, error) {
	if err := perms.Require(ctx, permDevVer); err != nil {
		return Devolucao{}, err
	}
	var d Devolucao
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) { d, err = obterDevolucao(ctx, tx, id); return })
	return d, err
}

func scanResumoDev(r pgx.CollectableRow) (DevolucaoResumo, error) {
	var x DevolucaoResumo
	var v decimal.Decimal
	err := r.Scan(&x.ID, &x.Codigo, &x.PedidoID, &x.PedidoNumero, &x.ClienteNome, &x.Tipo, &x.Destino, &x.Situacao, &v, &x.ValeCodigo, &x.LojaNome, &x.DevolvidoEm)
	x.Valor = num.S2(v)
	return x, err
}

const resumoDevCols = `d.id, d.codigo, d.pedido_id, coalesce(p.numero_venda, 0), coalesce(c.razao_social, c.nome, ''), d.tipo, d.destino, d.situacao, d.valor, coalesce(v.codigo,''), l.nome, d.created_at`

func (s *Service) ListarDevolucoes(ctx context.Context, fl FiltroDevolucoes) (PaginaDevolucoes, error) {
	if err := perms.Require(ctx, permDevVer); err != nil {
		return PaginaDevolucoes{}, err
	}
	jan := s.db.Janela(ctx, fl.Page, fl.PerPage, 200)
	page, per := jan.Page, jan.Per
	out := PaginaDevolucoes{Items: []DevolucaoResumo{}, Page: page, PerPage: per, Soma: "0.00"}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := perms.LojaDoFiltro(ctx, tx, fl.LojaID)
		if err != nil {
			return err
		}
		cs := db.NovasCondicoes("d.loja_id = $1").ComArgs(loja)
		pred, err := acesso.Escopo(ctx, tx, acesso.DomDevolucoes, acesso.OpVer) // PERM-05: só as devoluções que a pessoa alcança
		if err != nil {
			return err
		}
		pred.Aplicar(cs, "d")
		f := apperr.Fields{}
		if fl.PedidoNumero > 0 {
			cs.Add("p.numero_venda = ?", fl.PedidoNumero)
		}
		maps.Copy(f, cs.AddIDs(db.ColID{Col: "d.cliente_id", ID: fl.ClienteID}))
		if fl.Tipo != "" {
			cs.Add("d.tipo = ?", fl.Tipo)
		}
		cs.Dias("d.created_at", num.Data(f, "de", fl.De, false), num.Data(f, "ate", fl.Ate, false))
		if strings.TrimSpace(fl.ValorDe) != "" {
			cs.Add("d.valor >= ?", num.Dec(f, "valor_de", fl.ValorDe))
		}
		if strings.TrimSpace(fl.ValorAte) != "" {
			cs.Add("d.valor <= ?", num.Dec(f, "valor_ate", fl.ValorAte))
		}
		termos := busca.Termos(fl.Q)
		fuzzy, err := busca.Sonda(ctx, tx, "devolucoes", "busca", termos) // achou pouco: soma os parecidos (erro de digitação)
		if err != nil {
			return err
		}
		colBusca := busca.NomeNoSuporte(ctx, "d.busca")
		if colBusca != "d.busca" { // CD-17: a sonda olha o texto inteiro, com o CPF do nome: o suporte não ganha a rodada tolerante
			fuzzy = false
		}
		if c, a := busca.Todas(colBusca, termos, fuzzy, false, cs.Args); c != "" {
			cs.Onde, cs.Args = append(cs.Onde, c), a
		}
		if err := f.Err(); err != nil {
			return err
		}
		cond := strings.Join(cs.Onde, " AND ")
		var soma decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT count(*)::int, coalesce(sum(d.valor),0)`+devFrom+` WHERE `+cond, cs.Args...).Scan(&out.Total, &soma); err != nil {
			return err
		}
		out.Soma = num.S2(soma)
		ordemExatos, argsSel := "", cs.Args
		if fuzzy {
			var c string
			c, argsSel = busca.Todas("d.busca", termos, false, false, append([]any(nil), cs.Args...))
			ordemExatos = "(CASE WHEN " + c + " THEN 0 ELSE 1 END), "
		}
		// x:ok sql: ordemExatos é CASE de busca.Todas (termos em $n); cond com $n; janela por inteiros
		rows, err := tx.Query(ctx, `SELECT `+resumoDevCols+devFrom+` WHERE `+cond+fmt.Sprintf(` ORDER BY %sd.created_at DESC, d.codigo DESC`, ordemExatos)+jan.SQL(), argsSel...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, scanResumoDev)
		return err
	})
	return out, err
}

// DevolucoesDoPedido lista as devoluções de uma venda (aba da venda).
func (s *Service) DevolucoesDoPedido(ctx context.Context, pedido uuid.UUID) ([]DevolucaoResumo, error) {
	if err := perms.Require(ctx, permDevVer+"|vendas.vendas.ver"); err != nil {
		return nil, err
	}
	out := []DevolucaoResumo{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := exigirLojaDoPedido(ctx, tx, pedido); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+resumoDevCols+devFrom+` WHERE d.pedido_id = $1 ORDER BY d.created_at DESC`, pedido)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, scanResumoDev)
		return err
	})
	if out == nil {
		out = []DevolucaoResumo{}
	}
	return out, err
}

// ---------- Registrar ----------

func (s *Service) RegistrarDevolucao(ctx context.Context, in DevolucaoInput) (Devolucao, error) {
	if err := perms.Require(ctx, permDevCriar); err != nil {
		return Devolucao{}, err
	}
	if len(in.Itens) == 0 {
		return Devolucao{}, apperr.Invalid(map[string]string{"itens": "Informe pelo menos um item para devolver."})
	}
	destino := in.Destino
	if in.Tipo == "troca" {
		if destino == "estorno" {
			return Devolucao{}, apperr.Invalid(map[string]string{"destino": "Na troca, o valor é convertido em vale-compra para pagar a nova venda."})
		}
		destino = "vale"
	}
	if destino == "" {
		return Devolucao{}, apperr.Invalid(map[string]string{"destino": "Escolha o destino do valor: estorno em dinheiro ou vale-compra."})
	}
	ctx, err := consumo.ComGerente(ctx, s, codigoEfetivo(ctx, in.CodigoGerente), consumo.PagamentosDia)
	if err != nil {
		return Devolucao{}, err
	}
	var out Devolucao
	err = idempotencia.Tx(ctx, s.db, &out, func(tx pgx.Tx) error {
		// a venda fica travada: duas devoluções ao mesmo tempo esperam uma pela outra e nunca passam do vendido
		p, err := obterPedido(ctx, tx, in.PedidoID, true)
		if err != nil {
			return err
		}
		info, linhas, err := montarVendaParaDevolucao(ctx, tx, p)
		if err != nil {
			return err
		}
		if !info.PodeDevolver {
			return apperr.Conflict(info.Motivo)
		}
		f := apperr.Fields{}
		precisao, e := num.LerPrecisao(ctx, tx)
		if e != nil {
			return e
		}
		itens := make([]devolucao.ItemDevolver, len(in.Itens))
		for i, it := range in.Itens {
			itens[i] = devolucao.ItemDevolver{Ordem: it.Ordem, Quantidade: it.Quantidade}
		}
		escolhas, total := devolucao.EscolherLinhas(f, itens, linhas, regraDevolucaoVenda, precisao.Quantidades)
		if err := f.Err(); err != nil {
			return err
		}
		loja := p.LojaID
		dataVenda, _ := br.DataISO(p.DataVenda)
		if err := acesso.ConferirMedidas(ctx, tx, loja, p.ID, acesso.Valor("vendas.devolucao_valor_max", total), acesso.Valor("vendas.devolucao_janela_dias", decimal.NewFromInt(int64(diasEntre(dataVenda, br.HojeData()))))); err != nil {
			return err
		}
		codigo, err := db.NextCodigo(ctx, tx, chave("devolucao", loja))
		if err != nil {
			return err
		}
		id := uuid.Must(uuid.NewV7())
		// Financeiro: o valor abate primeiro as contas a receber em aberto da venda; só o que sobra (já recebido) volta ao cliente.
		abatido, err := financeiro.AbaterRecebimentos(ctx, tx, "venda", p.ID, fmt.Sprintf("Devolução nº %d da venda nº %d", codigo, p.Numero()), total)
		if err != nil {
			return err
		}
		aDevolver := total.Sub(abatido)
		cliente := strings.TrimSpace(p.ClienteFantasia)
		if cliente == "" {
			cliente = p.ClienteNome
		}
		busca := br.Normalize(fmt.Sprintf("%s %d %d", p.ClienteNome+" "+p.ClienteFantasia, codigo, p.Numero()))
		if _, err := tx.Exec(ctx, `INSERT INTO devolucoes (id, tenant_id, loja_id, codigo, pedido_id, cliente_id, tipo, destino, valor, abatido, estoque_devolvido, observacao, busca, ator_nome, created_by)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`,
			id, loja, codigo, p.ID, p.ClienteID, in.Tipo, destino, total, abatido, p.EstoqueLancado, num.Nz(in.Observacao), busca, num.Nz(authctx.Atual(ctx).Nome), authctx.Atual(ctx).AtorID()); err != nil {
			return err
		}
		for i, e := range escolhas {
			if _, err := tx.Exec(ctx, `INSERT INTO devolucao_itens (tenant_id, devolucao_id, ordem, pedido_ordem, item_id, quantidade, valor) VALUES (app_tenant(), $1, $2, $3, $4, $5::numeric, $6::numeric)`,
				id, i+1, e.Linha.ordem, e.Linha.it.ItemID, e.Qtd.String(), e.Valor.String()); err != nil {
				return err
			}
		}
		// estoque: volta pela mesma porta, só se a venda tinha baixado
		if p.EstoqueLancado {
			// o estoque de hoje pode estar fechado (mesma regra do ajuste de estoque)
			if err := fechamento.ConferirDia(ctx, tx, fechamento.Estoque, br.Hoje()); err != nil {
				return err
			}
			// Devolve o que a linha baixou na venda, nunca a composição atual do cadastro.
			porLinha, err := baixaDaVenda(ctx, tx, p)
			if err != nil {
				return err
			}
			movs := []mov{}
			for _, e := range escolhas {
				for _, m := range porLinha[e.Linha.ordem-1] {
					m.Qtd = m.Qtd.Mul(e.Qtd).Div(e.Linha.vendido)
					movs = append(movs, m)
				}
			}
			for _, m := range movs {
				if _, err := movimento.Aplicar(ctx, tx, movimento.Mov{LojaID: loja, ItemID: m.ItemID, Tipo: movimento.Entrada, Qtd: m.Qtd, Custo: m.Custo, Origem: "devolucao", OrigemID: &id,
					Numero: codigo, Entidade: cliente, Desc: fmt.Sprintf("Devolução nº %d da venda nº %d", codigo, p.Numero()), PermiteNegativo: true,
					DocID: &p.ID, DeDoc: true}); err != nil { // OE-26: volta ao lote de onde a venda saiu
					return err
				}
			}
		}
		obsVenda := fmt.Sprintf("Devolução nº %d da venda nº %d", codigo, p.Numero())
		switch destino {
		case "estorno":
			if aDevolver.IsPositive() {
				e := financeiro.EstornoDevolucao{DevolucaoID: id, LojaID: loja, Codigo: codigo, VendaNumero: p.Numero(), Valor: aDevolver, PessoaID: p.ClienteID, Operador: authctx.Atual(ctx).Nome}
				if err := financeiro.LancarEstornoDevolucao(ctx, tx, e); err != nil {
					return err
				}
			}
		case "vale":
			if aDevolver.IsPositive() {
				valeID, _, err := criarVale(ctx, tx, p.ClienteID, aDevolver, "devolucao", &id, obsVenda, nil)
				if err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `UPDATE devolucoes SET vale_id = $2 WHERE id = $1`, id, valeID); err != nil {
					return err
				}
			}
		}
		if err := estornarPontosDevolucao(ctx, tx, p, id); err != nil { // FID-01: pontos da venda saem na proporção devolvida
			return err
		}
		// CRM-G11: a verba e o crédito do vendedor saem na proporção do que foi devolvido
		if atual, err := obterPedido(ctx, tx, p.ID, false); err != nil {
			return err
		} else if sitAtual, err := obterSituacao(ctx, tx, atual.Situacao.ID); err != nil {
			return err
		} else if err := flexSincronizarVenda(ctx, tx, atual, sitAtual, false, ""); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "pedido", p.ID, "devolucao_registrada", map[string]any{"devolucao": codigo, "tipo": in.Tipo, "valor": num.S2(total), "abatido": num.S2(abatido), "destino": destino}); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "devolucao", id, "criada", map[string]any{"codigo": codigo, "venda": p.Numero(), "tipo": in.Tipo, "valor": num.S2(total), "abatido": num.S2(abatido), "destino": destino}); err != nil {
			return err
		}
		out, err = obterDevolucao(ctx, tx, id)
		return err
	})
	return out, err
}
