package estoque

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/fechamento"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/devolucao"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// ---------- Devolução ao fornecedor (OE-20) ----------
// Itens de uma compra lançada voltam ao fornecedor: o estoque sai pelo custo da compra (movimento.Aplicar, origem
// "devolucao_compra", desfazendo também a parte do custo médio, como o estorno da compra), o valor abate as contas a pagar em aberto
// da compra e o que já foi pago vira uma conta a receber do fornecedor. É o molde da devolução de venda (vendas/devolucoes.go).

const (
	permDevCompraCriar = "estoque.compras.devolver"
	permDevCompraVer   = "estoque.compras.ver"

	// Sem chave vinculada, a emissão depende do XML de origem.
	avisoNotaDevolucao = "Para gerar a NF-e de devolução, vincule à compra o XML do fornecedor. A emissão em produção estará disponível em breve, após a homologação fiscal (X-08)."
)

type DevolucaoCompraItemInput struct {
	Ordem      int    `json:"ordem" minimum:"1" doc:"Nº da linha na compra (campo ordem da linha devolvível)"`
	Quantidade string `json:"quantidade" doc:"Quantidade que volta, na unidade da compra (até o comprado menos o já devolvido)"`
}

type DevolucaoCompraInput struct {
	Itens      []DevolucaoCompraItemInput `json:"itens" minItems:"1" maxItems:"1000" jsonschema:"produtos devolvidos (ao menos 1)"`
	Observacao string                     `json:"observacao,omitempty" required:"false" maxLength:"300" jsonschema:"observações da devolução, opcional"`
}

type LinhaCompraDevolvivel struct {
	Ordem      int        `json:"ordem"`
	ItemID     string     `json:"item_id"`
	Codigo     string     `json:"codigo"`
	Nome       string     `json:"nome"`
	Unidade    string     `json:"unidade"`
	Comprado   string     `json:"comprado" doc:"Quantidade da linha na compra (unidade da compra)"`
	Devolvido  string     `json:"devolvido" doc:"Já devolvido ao fornecedor em outras devoluções"`
	Disponivel string     `json:"disponivel" doc:"Ainda pode voltar: comprado menos devolvido"`
	Fator      string     `json:"fator" doc:"Unidades de estoque por unidade comprada"`
	ValorUnit  string     `json:"valor_unit" doc:"Crédito por unidade comprada, já com o desconto do cabeçalho e o rateio de frete e impostos da linha" sensivel:"custo"`
	Valor      string     `json:"valor" doc:"Valor líquido da linha toda" sensivel:"custo"`
	FotoID     *uuid.UUID `json:"foto_id,omitempty" doc:"Foto principal do produto"`
}

type CompraParaDevolucao struct {
	CompraID       uuid.UUID               `json:"compra_id"`
	Numero         int64                   `json:"numero"`
	Data           string                  `json:"data"`
	FornecedorID   uuid.UUID               `json:"fornecedor_id"`
	FornecedorNome string                  `json:"fornecedor_nome"`
	LojaID         uuid.UUID               `json:"loja_id"`
	LojaNome       string                  `json:"loja_nome"`
	SituacaoNome   string                  `json:"situacao_nome"`
	Total          string                  `json:"total" sensivel:"custo"`
	JaDevolvido    string                  `json:"ja_devolvido" doc:"Valor já devolvido em outras devoluções" sensivel:"custo"`
	PodeDevolver   bool                    `json:"pode_devolver"`
	Motivo         string                  `json:"motivo" doc:"Por que não é possível devolver (quando pode_devolver é falso)"`
	NotaDevolucao  string                  `json:"nota_devolucao" doc:"Orientação para gerar a NF-e de devolução ao fornecedor"`
	Itens          []LinhaCompraDevolvivel `json:"itens"`
}

type DevolucaoCompraItem struct {
	Ordem       int        `json:"ordem"`
	CompraOrdem int        `json:"compra_ordem" doc:"Linha da compra"`
	ItemID      uuid.UUID  `json:"item_id"`
	Codigo      string     `json:"codigo"`
	Nome        string     `json:"nome"`
	Unidade     string     `json:"unidade"`
	Quantidade  string     `json:"quantidade"`
	Valor       string     `json:"valor" sensivel:"custo"`
	FotoID      *uuid.UUID `json:"foto_id,omitempty" doc:"Foto principal do produto"`
}

type DevolucaoCompra struct {
	NotaFiscalID       *uuid.UUID `json:"nota_fiscal_id,omitempty"`
	CompraAtualizadoEm *time.Time `json:"compra_atualizado_em,omitempty" doc:"Versão da compra após gravar a ação"`

	ID               uuid.UUID             `json:"id"`
	Codigo           int64                 `json:"codigo"`
	LojaID           uuid.UUID             `json:"loja_id"`
	LojaNome         string                `json:"loja_nome"`
	CompraID         uuid.UUID             `json:"compra_id"`
	CompraNumero     int64                 `json:"compra_numero"`
	FornecedorID     uuid.UUID             `json:"fornecedor_id"`
	FornecedorNome   string                `json:"fornecedor_nome"`
	Valor            string                `json:"valor" sensivel:"custo"`
	Abatido          string                `json:"abatido" doc:"Parte do valor que abateu contas a pagar em aberto da compra" sensivel:"custo"`
	AReceber         string                `json:"a_receber" doc:"Parte do valor que o fornecedor deve à empresa (a compra já estava paga): é lançada como conta a receber" sensivel:"custo"`
	Itens            []DevolucaoCompraItem `json:"itens"`
	EstoqueDevolvido bool                  `json:"estoque_devolvido" doc:"Houve saída de estoque"`
	LancouFinanceiro bool                  `json:"lancou_financeiro" doc:"O crédito a receber foi lançado no Financeiro"`
	Observacao       string                `json:"observacao"`
	AtorNome         string                `json:"ator_nome"`
	DevolvidoEm      time.Time             `json:"devolvido_em"`
	NotaDevolucao    string                `json:"nota_devolucao" doc:"Orientação para gerar a NF-e de devolução ao fornecedor"`
}

// ---------- Cálculo ----------

type linhaDevCompra struct {
	ordem                             int
	it                                CompraItem
	comprado, jaQtd, jaValor, liquido decimal.Decimal
	fator, recebido                   decimal.Decimal // recebido (OE-13): o que já chegou; só isso pode voltar ao fornecedor
}

func (l linhaDevCompra) disponivel() decimal.Decimal { return l.recebido.Sub(l.jaQtd) }

// valorDe: o valor de q unidades da linha. O que sobra da linha sai pelo valor que falta, para a soma das devoluções fechar com a compra.
func (l linhaDevCompra) valorDe(q decimal.Decimal) decimal.Decimal {
	// fecha pela comprada, não pelo disponível (o recebido pode ser menor que o comprado)
	return devolucao.ValorProporcional(l.liquido, l.jaValor, l.comprado, q, q.Equal(l.comprado.Sub(l.jaQtd)))
}

// regraDevolucaoCompra diz ao devolucao.EscolherLinhas como a compra enxerga as linhas. oculta (YT-10): a mensagem não revela o pedido.
func regraDevolucaoCompra(oculta bool) devolucao.Regra[linhaDevCompra] {
	return devolucao.Regra[linhaDevCompra]{
		NaoExiste:  "Esta linha não existe na compra.",
		Disponivel: linhaDevCompra.disponivel,
		Recusa: func(l linhaDevCompra, _ decimal.Decimal) string {
			if l.it.Tipo != "produto" {
				return fmt.Sprintf("%s é um serviço: não há mercadoria para devolver.", l.it.Nome)
			}
			return ""
		},
		Excede: func(l linhaDevCompra, _ decimal.Decimal) string {
			switch {
			case l.recebido.Equal(l.comprado):
				return fmt.Sprintf("%s: é possível devolver no máximo %s (comprado %s, já devolvido %s).", l.it.Nome, l.disponivel().String(), l.comprado.String(), l.jaQtd.String())
			case oculta: // OE-13: parte da compra ainda não chegou
				return fmt.Sprintf("%s: é possível devolver no máximo %s (o recebido, menos o já devolvido).", l.it.Nome, l.disponivel().String())
			default:
				return fmt.Sprintf("%s: é possível devolver no máximo %s (comprado %s, recebido %s, já devolvido %s).", l.it.Nome, l.disponivel().String(), l.comprado.String(), l.recebido.String(), l.jaQtd.String())
			}
		},
		Valor: func(l linhaDevCompra, q decimal.Decimal) decimal.Decimal { return l.valorDe(q) },
	}
}

// linhasDevolviveis calcula, para cada linha da compra, o comprado, o já devolvido e o valor líquido: o subtotal com o desconto do
// cabeçalho rateado proporcionalmente, mais o frete e os impostos já rateados à linha (OE-02). O frete avulso não volta.
func linhasDevolviveis(ctx context.Context, tx pgx.Tx, c Compra) ([]linhaDevCompra, decimal.Decimal, error) {
	rows, err := tx.Query(ctx, `SELECT di.compra_ordem, sum(di.quantidade), sum(di.valor) FROM devolucao_compra_itens di
		JOIN devolucoes_compra d ON d.id = di.devolucao_id WHERE d.compra_id = $1 GROUP BY di.compra_ordem`, c.ID)
	if err != nil {
		return nil, decimal.Zero, err
	}
	type ja struct{ q, v decimal.Decimal }
	jaPor := map[int]ja{}
	for rows.Next() {
		var o int
		var x ja
		if err := rows.Scan(&o, &x.q, &x.v); err != nil {
			rows.Close()
			return nil, decimal.Zero, err
		}
		jaPor[o] = x
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, decimal.Zero, err
	}
	bruto, _ := decimal.NewFromString(c.TotalItens)
	desc, _ := decimal.NewFromString(c.Desconto)
	if c.DescontoTipo == "percentual" {
		desc = bruto.Mul(desc).Div(decimal.NewFromInt(100)).Round(2)
	}
	liquidoItens := decimal.Max(bruto.Sub(desc).Round(2), decimal.Zero)
	// Arredonda o acumulado e tira a diferença de cada linha: o resíduo fica distribuído e a soma fecha com o líquido.
	acumulado, rateado, totalJa := decimal.Zero, decimal.Zero, decimal.Zero
	out := make([]linhaDevCompra, 0, len(c.Itens))
	for i, it := range c.Itens {
		q, st, rat, fator, rec := it.Numeros()
		if !fator.IsPositive() {
			fator = decimal.NewFromInt(1)
		}
		acumulado = acumulado.Add(st)
		ateAqui := decimal.Zero
		if bruto.IsPositive() {
			ateAqui = acumulado.Mul(liquidoItens).Div(bruto).Round(2)
		}
		x := jaPor[i+1]
		// OE-13: só o que entrou pode voltar. No produto, Recebida já é a quantidade toda quando a situação lançou de uma vez, ou
		// mais, com a sobra recebida antes (REC-03)
		receb := q
		if it.Tipo == "produto" || !c.EstoqueLancado {
			receb = rec
		}
		out = append(out, linhaDevCompra{ordem: i + 1, it: it, comprado: q, jaQtd: x.q, jaValor: x.v, liquido: ateAqui.Sub(rateado).Add(rat), fator: fator, recebido: receb})
		rateado = ateAqui
		totalJa = totalJa.Add(x.v)
	}
	return out, totalJa, nil
}

func montarCompraParaDevolucao(ctx context.Context, tx pgx.Tx, c Compra) (CompraParaDevolucao, []linhaDevCompra, error) {
	linhas, ja, err := linhasDevolviveis(ctx, tx, c)
	if err != nil {
		return CompraParaDevolucao{}, nil, err
	}
	precisao, err := num.LerPrecisao(ctx, tx)
	if err != nil {
		return CompraParaDevolucao{}, nil, err
	}
	v := CompraParaDevolucao{CompraID: c.ID, Numero: c.Numero, Data: c.DataEmissao, FornecedorID: c.FornecedorID, FornecedorNome: c.FornecedorNome,
		LojaID: c.LojaID, LojaNome: c.LojaNome, SituacaoNome: c.Situacao.Nome, Total: c.Total, JaDevolvido: num.S2(ja), PodeDevolver: true,
		NotaDevolucao: avisoNotaDevolucao, Itens: make([]LinhaCompraDevolvivel, 0, len(linhas))}
	if c.NFeChave != "" {
		v.NotaDevolucao = avisoNotaComXML
	}
	switch {
	case c.Tipo != "produto":
		v.PodeDevolver, v.Motivo = false, "Só compras de produtos têm mercadoria para devolver."
	case !c.EstoqueLancado && !c.TemRecebimento:
		v.PodeDevolver, v.Motivo = false, fmt.Sprintf("A compra está em %s, que não dá entrada no estoque: nada foi recebido para devolver.", c.Situacao.Nome)
	}
	tem := false
	for _, l := range linhas {
		un := devolucao.ValorUnitario(l.liquido, l.comprado)
		v.Itens = append(v.Itens, LinhaCompraDevolvivel{Ordem: l.ordem, ItemID: l.it.ItemID.String(), Codigo: l.it.Codigo, Nome: l.it.Nome, Unidade: l.it.Unidade,
			Comprado: l.comprado.String(), Devolvido: l.jaQtd.String(), Disponivel: l.disponivel().String(), Fator: l.fator.String(), ValorUnit: precisao.UnitarioTexto(un), Valor: num.S2(l.liquido)})
		if l.it.Tipo == "produto" && l.disponivel().IsPositive() {
			tem = true
		}
	}
	if v.PodeDevolver && !tem {
		v.PodeDevolver, v.Motivo = false, "Todos os itens desta compra já foram devolvidos."
	}
	if err := anexo.PreencherFotos(ctx, tx, v.Itens, func(l *LinhaCompraDevolvivel) (uuid.UUID, **uuid.UUID) {
		id, _ := uuid.Parse(l.ItemID)
		return id, &l.FotoID
	}); err != nil {
		return v, nil, err
	}
	return v, linhas, nil
}

// ---------- Leitura ----------

// DevolucaoDaCompra mostra o que ainda dá para devolver de uma compra.
func (s *Service) DevolucaoDaCompra(ctx context.Context, compraID uuid.UUID) (CompraParaDevolucao, error) {
	if err := perms.Require(ctx, permDevCompraCriar+"|"+permDevCompraVer); err != nil {
		return CompraParaDevolucao{}, err
	}
	var out CompraParaDevolucao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := obterCompra(ctx, tx, compraID, false)
		if err != nil {
			return err
		}
		var linhas []linhaDevCompra
		if out, linhas, err = montarCompraParaDevolucao(ctx, tx, c); err != nil {
			return err
		}
		// YT-10: conferência cega: só o que já chegou, sem o pedido nem os valores
		oculta, err := compraCegaOculta(ctx, tx, c)
		if err != nil || !oculta {
			return err
		}
		out.Total, out.JaDevolvido = "", ""
		for i := range out.Itens {
			out.Itens[i].Comprado, out.Itens[i].ValorUnit, out.Itens[i].Valor = linhas[i].recebido.String(), "", ""
		}
		return nil
	})
	return out, err
}

const avisoNotaComXML = "O rascunho da NF-e pode ser gerado após registrar a devolução."

const devCompraCols = `d.id, d.codigo, d.loja_id, l.nome, d.compra_id, c.numero, d.fornecedor_id, coalesce(p.razao_social, p.nome), d.valor, d.abatido, d.a_receber,
	d.estoque_devolvido, coalesce(d.observacao,''), coalesce(d.ator_nome,''), d.created_at,
	EXISTS (SELECT 1 FROM lancamentos x WHERE x.origem = 'devolucao_compra' AND x.origem_id = d.id AND x.deleted_at IS NULL),
  (SELECT id FROM notas_fiscais n WHERE n.devolucao_compra_id=d.id AND n.deleted_at IS NULL AND n.status NOT IN ('cancelada','denegada','inutilizada') AND (n.contingencia_substituta_id IS NULL OR n.status='autorizada') ORDER BY n.contingencia_substituta_id IS NOT NULL LIMIT 1), coalesce(c.nfe_chave,'') <> ''`
const devCompraFrom = ` FROM devolucoes_compra d JOIN lojas l ON l.id = d.loja_id JOIN compras c ON c.id = d.compra_id JOIN pessoas p ON p.id = d.fornecedor_id`

func lerDevolucoesCompra(ctx context.Context, tx pgx.Tx, onde string, arg any) ([]DevolucaoCompra, error) {
	// x:ok sql: onde/where é literal com $n passado pelos chamadores do pacote (todos constantes); valor em arg
	rows, err := tx.Query(ctx, `SELECT `+devCompraCols+devCompraFrom+` WHERE `+onde+` ORDER BY d.created_at DESC, d.codigo DESC`, arg)
	if err != nil {
		return nil, err
	}
	lista, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (DevolucaoCompra, error) {
		var d DevolucaoCompra
		var valor, abatido, receber decimal.Decimal
		var temChave bool
		err := r.Scan(&d.ID, &d.Codigo, &d.LojaID, &d.LojaNome, &d.CompraID, &d.CompraNumero, &d.FornecedorID, &d.FornecedorNome, &valor, &abatido, &receber,
			&d.EstoqueDevolvido, &d.Observacao, &d.AtorNome, &d.DevolvidoEm, &d.LancouFinanceiro, &d.NotaFiscalID, &temChave)
		d.Valor, d.Abatido, d.AReceber = num.S2(valor), num.S2(abatido), num.S2(receber)
		d.NotaDevolucao = avisoNotaDevolucao
		if temChave {
			d.NotaDevolucao = avisoNotaComXML
		}
		return d, err
	})
	if err != nil {
		return nil, err
	}
	for i := range lista {
		if err := perms.RequireLoja(ctx, tx, lista[i].LojaID); err != nil {
			return nil, err
		}
		rows, err := tx.Query(ctx, `SELECT x.ordem, x.compra_ordem, x.item_id, i.codigo, i.nome, coalesce(u.sigla,''), x.quantidade, x.valor, `+anexo.FotoItem("i.id", "i.pai_id")+`
			FROM devolucao_compra_itens x JOIN itens i ON i.id = x.item_id
			LEFT JOIN unidades u ON u.id = coalesce(i.unidade_id, (SELECT y.unidade_id FROM itens y WHERE y.id = i.pai_id))
			WHERE x.devolucao_id = $1 ORDER BY x.ordem`, lista[i].ID)
		if err != nil {
			return nil, err
		}
		lista[i].Itens, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (DevolucaoCompraItem, error) {
			var it DevolucaoCompraItem
			var q, v decimal.Decimal
			err := r.Scan(&it.Ordem, &it.CompraOrdem, &it.ItemID, &it.Codigo, &it.Nome, &it.Unidade, &q, &v, &it.FotoID)
			it.Quantidade, it.Valor = q.String(), num.S2(v)
			return it, err
		})
		if err != nil {
			return nil, err
		}
	}
	return lista, nil
}

// DevolucoesDaCompra lista as devoluções ao fornecedor de uma compra (histórico da compra).
func (s *Service) DevolucoesDaCompra(ctx context.Context, compraID uuid.UUID) ([]DevolucaoCompra, error) {
	if err := perms.Require(ctx, permDevCompraVer); err != nil {
		return nil, err
	}
	out := []DevolucaoCompra{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := obterCompra(ctx, tx, compraID, false); err != nil { // 404 se não for desta empresa; confere a loja
			return err
		}
		var err error
		out, err = lerDevolucoesCompra(ctx, tx, `d.compra_id = $1`, compraID)
		return err
	})
	if out == nil {
		out = []DevolucaoCompra{}
	}
	return out, err
}

// semDevolucaoCompra impede mexer em uma compra que já voltou em parte ao fornecedor: editar, excluir ou trocar para uma situação que
// estorna o estoque ou o financeiro refaria tudo pelo valor original e devolveria duas vezes.
func semDevolucaoCompra(ctx context.Context, tx pgx.Tx, compra uuid.UUID, numero int64, acao string) error {
	var tem bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM devolucoes_compra WHERE compra_id = $1)`, compra).Scan(&tem); err != nil {
		return err
	}
	if tem {
		return apperr.Conflict(fmt.Sprintf("A compra nº %d já tem devolução ao fornecedor: não é mais possível %s (o estoque e o financeiro dela já foram ajustados pela devolução).", numero, acao))
	}
	return nil
}

// ---------- Registrar ----------

func (s *Service) RegistrarDevolucaoCompra(ctx context.Context, compraID uuid.UUID, in DevolucaoCompraInput) (_ DevolucaoCompra, falha error) {
	defer func() { falha = acesso.SemQuantias(ctx, falha) }()
	if err := perms.Require(ctx, permDevCompraCriar); err != nil {
		return DevolucaoCompra{}, err
	}
	if len(in.Itens) == 0 {
		return DevolucaoCompra{}, apperr.Invalid(map[string]string{"itens": "Informe pelo menos um item para devolver."})
	}
	var out DevolucaoCompra
	err := idempotencia.Tx(ctx, s.db, &out, func(tx pgx.Tx) error {
		// a compra fica travada: duas devoluções ao mesmo tempo esperam uma pela outra e nunca passam do comprado
		c, err := obterCompra(ctx, tx, compraID, true)
		if err != nil {
			return err
		}
		// a devolução mexe no estoque e no financeiro da compra: vale a mesma trava da situação (grupo bloqueado, sem edição)
		if err := travaDaSituacao(ctx, tx, c, "devolver ao fornecedor"); err != nil {
			return err
		}
		info, linhas, err := montarCompraParaDevolucao(ctx, tx, c)
		if err != nil {
			return err
		}
		if !info.PodeDevolver {
			return apperr.Conflict(info.Motivo)
		}
		f := apperr.Fields{}
		oculta, err := compraCegaOculta(ctx, tx, c) // YT-10: a mensagem não revela o pedido
		if err != nil {
			return err
		}
		precisao, e := num.LerPrecisao(ctx, tx)
		if e != nil {
			return e
		}
		itens := make([]devolucao.ItemDevolver, len(in.Itens))
		for i, it := range in.Itens {
			itens[i] = devolucao.ItemDevolver{Ordem: it.Ordem, Quantidade: it.Quantidade}
		}
		escolhas, total := devolucao.EscolherLinhas(f, itens, linhas, regraDevolucaoCompra(oculta), precisao.Quantidades)
		if err := f.Err(); err != nil {
			return err
		}
		// o estoque de hoje pode estar fechado (mesma regra do ajuste de estoque e da devolução de venda)
		if err := fechamento.ConferirDia(ctx, tx, fechamento.Estoque, br.Hoje()); err != nil {
			return err
		}
		loja := c.LojaID
		codigo, err := db.NextCodigo(ctx, tx, "devolucao_compra:"+loja.String())
		if err != nil {
			return err
		}
		id := uuid.Must(uuid.NewV7())
		p := authctx.Atual(ctx)
		if _, err := tx.Exec(ctx, `INSERT INTO devolucoes_compra (id, tenant_id, loja_id, codigo, compra_id, fornecedor_id, valor, estoque_devolvido, observacao, ator_nome, created_by)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, true, $7, $8, $9)`, id, loja, codigo, c.ID, c.FornecedorID, total, num.Nz(in.Observacao), num.Nz(p.Nome), p.AtorID()); err != nil {
			return err
		}
		for i, e := range escolhas {
			if _, err := tx.Exec(ctx, `INSERT INTO devolucao_compra_itens (tenant_id, devolucao_id, ordem, compra_ordem, item_id, quantidade, valor) VALUES (app_tenant(), $1, $2, $3, $4, $5::numeric, $6::numeric)`,
				id, i+1, e.Linha.ordem, e.Linha.it.ItemID, e.Qtd.String(), e.Valor.String()); err != nil {
				return err
			}
		}
		// estoque: sai pelo custo da compra (o mesmo da entrada) e o custo médio perde a parte que a entrada trouxe
		negativo, err := movimento.PermiteNegativo(ctx, tx)
		if err != nil {
			return err
		}
		for _, e := range escolhas {
			q, sub, rat, _, _ := e.Linha.it.Numeros()
			entrada := entradaDe(q, sub, rat, e.Linha.fator, e.Linha.it.ItemID)
			m := movCompra{itemID: e.Linha.it.ItemID, qtd: e.Qtd.Mul(e.Linha.fator), custo: entrada.custo, medio: e.Linha.it.medioAplicado}
			if _, err := movimento.Aplicar(ctx, tx, movimento.Mov{LojaID: loja, ItemID: m.itemID, Tipo: movimento.Saida, Qtd: m.qtd, Custo: m.custo, Origem: "devolucao_compra", OrigemID: &id,
				Numero: codigo, Entidade: c.FornecedorFantasia, Desc: fmt.Sprintf("Devolução nº %d ao fornecedor (compra nº %d)", codigo, c.Numero),
				SoSeMovimenta: true, PermiteNegativo: negativo, DocID: &c.ID, DeDoc: true}); err != nil { // OE-26: volta dos lotes da compra
				return err
			}
			if err := reverterCustoMedio(ctx, tx, loja, m, movimento.Mudanca{Origem: movimento.CustoDevolucaoCompr, OrigemID: &id, Numero: codigo, Desc: fmt.Sprintf("Devolução nº %d ao fornecedor (compra nº %d)", codigo, c.Numero)}); err != nil {
				return err
			}
		}
		// financeiro: o valor abate as contas a pagar em aberto; o que já foi pago vira crédito a receber do fornecedor
		abatido, aReceber := decimal.Zero, decimal.Zero
		pago, n, err := financeiro.PagoDaOrigem(ctx, tx, "compra", c.ID)
		if err != nil {
			return err
		}
		if n > 0 {
			rotulo := fmt.Sprintf("Devolução nº %d ao fornecedor (compra nº %d)", codigo, c.Numero)
			if abatido, err = financeiro.AbaterPagamentos(ctx, tx, "compra", c.ID, rotulo, total); err != nil {
				return err
			}
			var creditado decimal.Decimal
			if err := tx.QueryRow(ctx, `SELECT coalesce(sum(a_receber), 0) FROM devolucoes_compra WHERE compra_id = $1 AND id <> $2`, c.ID, id).Scan(&creditado); err != nil {
				return err
			}
			// só o que a empresa realmente pagou e ainda não recebeu de volta vira crédito
			aReceber = decimal.Min(total.Sub(abatido), decimal.Max(pago.Sub(creditado), decimal.Zero))
			if aReceber.IsPositive() {
				cr := financeiro.CreditoDevolucaoCompra{DevolucaoID: id, LojaID: loja, Codigo: codigo, CompraNumero: c.Numero, Valor: aReceber, FornecedorID: c.FornecedorID}
				if err := financeiro.LancarCreditoDevolucaoCompra(ctx, tx, cr); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE devolucoes_compra SET abatido = $2, a_receber = $3 WHERE id = $1`, id, abatido, aReceber); err != nil {
			return err
		}
		dados := map[string]any{"devolucao": codigo, "valor": num.S2(total), "abatido": num.S2(abatido), "a_receber": num.S2(aReceber)}
		versao, err := tocarCompra(ctx, tx, c.ID)
		if err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "compra", c.ID, "devolucao_registrada", dados); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "devolucao_compra", id, "criada", map[string]any{"codigo": codigo, "compra": c.Numero, "valor": num.S2(total), "abatido": num.S2(abatido), "a_receber": num.S2(aReceber)}); err != nil {
			return err
		}
		lista, err := lerDevolucoesCompra(ctx, tx, `d.id = $1`, id)
		if err != nil {
			return err
		}
		out = lista[0]
		out.CompraAtualizadoEm = &versao
		return nil
	})
	return out, err
}
