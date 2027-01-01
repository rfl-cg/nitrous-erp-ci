package notas

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/fiscal/ibscbs"
	"nitrous/api/internal/fiscal/nfexml"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

// A tentativa normal substituída pelo servidor reserva conta quando está autorizada ou sem conclusão (como em notaAtivaVendaSQL).
const notaDevolucaoAtiva = " AND deleted_at IS NULL AND status NOT IN ('cancelada','denegada','inutilizada') AND (contingencia_substituta_id IS NULL OR status='autorizada' OR (modelo=55 AND emissao_incerta))"

type devolucaoFiscal struct {
	loja, documento uuid.UUID
	pessoa          *uuid.UUID
	codigo          int64
	motivo          string
	documentoPessoa string
}

type linhaDevolucaoFiscal struct {
	item             uuid.UUID
	ordem, posicao   int
	qtd, qtdOriginal decimal.Decimal
	codigo, ean      string
	nItemXML         *int
	nItensVinculados []int
}

type itemFiscalOrigem struct {
	NotaItem
	chave        string
	completa     bool
	destinatario *NotaDestinatario
}

func bloquearDevolucao(ctx context.Context, tx pgx.Tx, tipo string, id uuid.UUID) (devolucaoFiscal, string, error) {
	var d devolucaoFiscal
	q, coluna := "SELECT loja_id,pedido_id,cliente_id,codigo,coalesce(observacao,''),coalesce((SELECT documento FROM pessoas WHERE id=cliente_id AND deleted_at IS NULL),'') FROM devolucoes WHERE id=$1 FOR UPDATE", "devolucao_venda_id"
	if tipo == "compra" {
		q, coluna = "SELECT loja_id,compra_id,fornecedor_id,codigo,coalesce(observacao,''),'' FROM devolucoes_compra WHERE id=$1 FOR UPDATE", "devolucao_compra_id"
	}
	err := tx.QueryRow(ctx, q, id).Scan(&d.loja, &d.documento, &d.pessoa, &d.codigo, &d.motivo, &d.documentoPessoa)
	if err == pgx.ErrNoRows {
		err = apperr.NotFound("Devolução")
	}
	return d, coluna, err
}

func linhasDevolucao(ctx context.Context, tx pgx.Tx, tipo string, id, documento uuid.UUID) ([]linhaDevolucaoFiscal, error) {
	q := `WITH produtos AS (
		SELECT ordem, quantidade, row_number() OVER (ORDER BY ordem)::int AS posicao
		FROM pedido_itens WHERE pedido_id=$2 AND tipo='produto'
	)
	SELECT d.item_id,d.pedido_ordem,p.posicao,d.quantidade,p.quantidade,i.codigo,coalesce(i.codigo_barras,''),NULL::int,NULL::int[]
	FROM devolucao_itens d JOIN produtos p ON p.ordem=d.pedido_ordem JOIN itens i ON i.id=d.item_id
	WHERE d.devolucao_id=$1 ORDER BY d.ordem`
	if tipo == "compra" {
		q = `WITH linhas AS (
			SELECT ordem, item_id, n_item_xml,
				sum(quantidade) OVER (PARTITION BY n_item_xml, CASE WHEN n_item_xml IS NULL THEN item_id END) AS qtd_original
			FROM compra_itens WHERE compra_id=$2 AND tipo='produto'
		)
		SELECT d.item_id,d.compra_ordem,c.ordem,d.quantidade,c.qtd_original,i.codigo,coalesce(i.codigo_barras,''),c.n_item_xml,
			(SELECT array_agg(DISTINCT n_item_xml) FILTER (WHERE n_item_xml IS NOT NULL) FROM linhas)
		FROM devolucao_compra_itens d JOIN linhas c ON c.ordem=d.compra_ordem AND c.item_id=d.item_id
		JOIN itens i ON i.id=d.item_id WHERE d.devolucao_id=$1 ORDER BY d.ordem`
	}
	rows, err := tx.Query(ctx, q, id, documento)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (linhaDevolucaoFiscal, error) {
		var l linhaDevolucaoFiscal
		err := r.Scan(&l.item, &l.ordem, &l.posicao, &l.qtd, &l.qtdOriginal, &l.codigo, &l.ean, &l.nItemXML, &l.nItensVinculados)
		return l, err
	})
}

func origensDevolucaoVenda(ctx context.Context, tx pgx.Tx, d devolucaoFiscal, ambiente int) ([]itemFiscalOrigem, error) {
	// Uma NF-e e uma NFC-e podem coexistir. Se ambas cobrem a mesma linha, o service exige uma origem inequívoca.
	rows, err := tx.Query(ctx, `SELECT n.chave,i.ordem,i.item_id,i.codigo,i.ean,i.descricao,i.ncm,i.cest,i.cfop,i.unidade,
		i.quantidade::text,i.valor_unit::text,i.subtotal::text,i.desconto::text,i.frete::text,i.seguro::text,i.outras::text,i.tributos,n.destinatario,
		(count(*) OVER (PARTITION BY n.id) = (SELECT count(*) FROM pedido_itens p WHERE p.pedido_id=$1 AND p.tipo='produto'))
		FROM notas_fiscais n JOIN nota_itens i ON i.nota_id=n.id
		WHERE n.pedido_id=$1 AND n.loja_id=$2 AND n.ambiente=$3 AND n.status='autorizada' AND n.finalidade=1
		  AND n.tipo_operacao=1 AND n.deleted_at IS NULL AND n.chave IS NOT NULL
		  AND NOT (n.contingencia_substituta_id IS NOT NULL AND EXISTS (
		    SELECT 1 FROM notas_fiscais s WHERE s.id=n.contingencia_substituta_id AND s.status='autorizada' AND s.deleted_at IS NULL))`,
		d.documento, d.loja, ambiente)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (itemFiscalOrigem, error) {
		var o itemFiscalOrigem
		err := r.Scan(&o.chave, &o.Ordem, &o.ItemID, &o.Codigo, &o.EAN, &o.Descricao, &o.NCM, &o.CEST, &o.CFOP, &o.Unidade,
			&o.Quantidade, &o.ValorUnit, &o.Subtotal, &o.Desconto, &o.Frete, &o.Seguro, &o.Outras, &o.Impostos, &o.destinatario, &o.completa)
		return o, err
	})
}

func origensDevolucaoCompra(ctx context.Context, tx pgx.Tx, d devolucaoFiscal, cfg FiscalConfig) ([]itemFiscalOrigem, *NotaDestinatario, error) {
	var chave, xml, documento string
	err := tx.QueryRow(ctx, `SELECT coalesce(c.nfe_chave,''),coalesce(c.xml_nfe_origem,n.xml,''),coalesce(p.documento,'')
		FROM compras c JOIN pessoas p ON p.id=$3 LEFT JOIN notas_compras n ON n.chave=c.nfe_chave AND n.loja_id=c.loja_id AND n.tipo='nfe' AND n.deleted_at IS NULL
		WHERE c.id=$1 AND c.loja_id=$2`, d.documento, d.loja, d.pessoa).Scan(&chave, &xml, &documento)
	if err != nil {
		return nil, nil, err
	}
	if xml == "" {
		return nil, nil, apperr.InvalidMsg("Importe no Fiscal o XML da NF-e do fornecedor vinculada à compra.")
	}
	lida, err := lerNFeXML([]byte(xml))
	if err != nil {
		return nil, nil, err
	}
	inf := lida.nfe.InfNFe
	if lida.chave != chave || lida.ide.Mod != NFe || lida.ide.TpNF != 1 || lida.ide.TpAmb != cfg.NFe.Ambiente ||
		br.Doc(inf.Emit.CNPJ+inf.Emit.CPF) != br.Doc(documento) || br.Doc(inf.Dest.CNPJ+inf.Dest.CPF) != br.Doc(cfg.CNPJ) {
		return nil, nil, apperr.InvalidMsg("O XML de origem deve corresponder à chave, ao fornecedor, à loja e ao ambiente fiscal da devolução.")
	}
	e := inf.Emit.End
	// o endereço vem do XML do fornecedor (nro vai a 60 caracteres): corta no teto da entrada, para o rascunho continuar editável (SEG-36)
	lgr, nro, cpl, bairro, cidade := enderecoNoTeto(e.Lgr, e.Nro, e.Cpl, e.Bairro, e.XMun)
	dest := &NotaDestinatario{PessoaID: d.pessoa, Documento: documento, Nome: inf.Emit.XNome, IE: inf.Emit.IE, Logradouro: lgr, Numero: nro,
		Complemento: cpl, Bairro: bairro, Cidade: cidade, UF: e.UF, CEP: e.CEP, CodigoMunicipio: e.CMun}
	var origens []itemFiscalOrigem
	for i, dt := range inf.Det {
		p := dt.Prod
		nItem := lida.nItens[i]
		imp := impostosDoXML(dt.Imposto)
		if rt := dt.Imposto.IBSCBS; rt != nil {
			imp.IBSCBS.Situacao, imp.IBSCBS.Classificacao = rt.CST, rt.Classificacao
			imp.IBSCBS.Estado, imp.IBSCBS.Emite = string(ibscbs.Calculado), true
			if len(inf.Ide.DhEmi) >= 10 {
				imp.IBSCBS.DataFatoGerador = inf.Ide.DhEmi[:10]
			}
			if g := rt.Grupo; g != nil {
				imp.IBSCBS.Grupo, imp.IBSCBS.Base = true, g.Base
				imp.IBSCBS.IBSUF = tributoRTCDoXML(g.IBSUF, "IBSUF")
				imp.IBSCBS.IBSMun = tributoRTCDoXML(g.IBSMun, "IBSMun")
				imp.IBSCBS.CBS = tributoRTCDoXML(g.CBS, "CBS")
				imp.IBSCBS.ValorIBSUF, imp.IBSCBS.ValorIBSMun, imp.IBSCBS.ValorCBS = imp.IBSCBS.IBSUF.Valor, imp.IBSCBS.IBSMun.Valor, imp.IBSCBS.CBS.Valor
				imp.IBSCBS.ValorIBS = num.S2(num.DecOuZero(imp.IBSCBS.ValorIBSUF).Add(num.DecOuZero(imp.IBSCBS.ValorIBSMun)))
			}
		}
		ic := folhas(dt.Imposto.ICMS.Inner)
		imp.Parametros = &ParametrosTributarios{Regra: RegraTributacao{ICMS: RegraICMS{
			Reducao: taxa(ic, "pRedBC"), ReducaoST: taxa(ic, "pRedBCST"), MVA: taxa(ic, "pMVAST"),
			AliquotaFCP: taxa(ic, "pFCP"), Diferimento: taxa(ic, "pDif"),
		}}}
		if _, ok := ic["vBCSTRet"]; !ok {
			imp.ICMS.BaseSTRetida = ""
		}
		if taxa, ok := ic["pST"]; ok && imp.ICMS.BaseSTRetida != "" {
			imp.ICMS.AliquotaST = taxa
		}
		if nItem < 1 || nItem > 990 {
			return nil, nil, apperr.InvalidMsg(fmt.Sprintf("Número de item inválido no XML da NF-e %s.", chave))
		}
		origens = append(origens, itemFiscalOrigem{chave: chave, NotaItem: NotaItem{Ordem: nItem, Codigo: p.CProd, EAN: p.CEAN, Descricao: p.XProd, NCM: p.NCM, CEST: p.CEST,
			CFOP: p.CFOP, Unidade: p.UCom, Quantidade: p.QCom, ValorUnit: p.VUnCom, Subtotal: p.VProd, Desconto: p.VDesc, Frete: p.VFrete, Seguro: p.VSeg, Outras: p.VOutro,
			Impostos: imp}})
	}
	return origens, dest, nil
}

func tributoRTCDoXML(g nfexml.Bruto, nome string) *IBSCBSTributoItem {
	campos := folhas(g.Inner)
	tributo := &IBSCBSTributoItem{
		Aliquota: campos["p"+nome], Valor: dv(campos, "v"+nome),
		Reducao: campos["pRedAliq"], AliquotaEfetiva: campos["pAliqEfet"],
		Diferimento: campos["pDif"], ValorDiferido: campos["vDif"],
	}
	tributo.Calculado = num.S2(num.DecOuZero(tributo.Valor).Add(num.DecOuZero(tributo.ValorDiferido)))
	return tributo
}

func naturezaDaDevolucao(ctx context.Context, tx pgx.Tx, loja uuid.UUID, tipo string) (NaturezaOperacao, error) {
	padrao, direcao, nome := "devolucao", "entrada", "Devolução de venda"
	if tipo == "compra" {
		padrao, direcao, nome = "devolucao_compra", "saida", "Devolução de compra"
	}
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM fiscal_naturezas WHERE $1=ANY(lojas) AND finalidade=4 AND tipo=$2 AND NOT somente_homologacao
		AND (padrao=$3 OR (padrao='' AND nome=$4)) ORDER BY (padrao=$3) DESC LIMIT 1`, loja, direcao, padrao, nome).Scan(&id)
	if err == pgx.ErrNoRows {
		return NaturezaOperacao{}, apperr.InvalidMsg("Marque uma natureza de devolução compatível com a operação e disponível para esta loja em Fiscal › Impostos e certificado.")
	}
	if err != nil {
		return NaturezaOperacao{}, err
	}
	return obterNatureza(ctx, tx, id)
}
