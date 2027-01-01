package notas

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

type GerarNFeDevolucaoInput struct {
	ID   uuid.UUID `json:"id" doc:"ID da devolução registrada"`
	Tipo string    `json:"tipo" enum:"venda,compra" doc:"Origem da devolução"`
}

func (s *Service) GerarDeDevolucao(ctx context.Context, in GerarNFeDevolucaoInput) (NotaFiscal, error) {
	var out NotaFiscal
	permissao := "vendas.devolucoes.ver"
	switch in.Tipo {
	case "venda":
	case "compra":
		permissao = "estoque.compras.ver"
	default:
		return out, apperr.InvalidMsg("Informe se a devolução é de venda ou de compra.")
	}
	if err := perms.Require(ctx, "fiscal.notas.criar"); err != nil {
		return out, err
	}
	if err := perms.Require(ctx, permissao); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		d, coluna, err := bloquearDevolucao(ctx, tx, in.Tipo, in.ID)
		if err != nil {
			return err
		}
		if err = perms.RequireLoja(ctx, tx, d.loja); err != nil {
			return err
		}
		var id uuid.UUID
		err = tx.QueryRow(ctx, `SELECT id FROM notas_fiscais WHERE `+coluna+`=$1`+notaDevolucaoAtiva+` ORDER BY status='autorizada' DESC, contingencia_substituta_id IS NOT NULL, created_at DESC LIMIT 1`, in.ID).Scan(&id)
		if err == nil {
			out, err = s.lerNota(ctx, tx, id, NFe)
			return err
		}
		if err != pgx.ErrNoRows {
			return err
		}
		cfg, err := lerConfig(ctx, tx, d.loja, false)
		if err != nil {
			return err
		}
		nat, err := naturezaDaDevolucao(ctx, tx, d.loja, in.Tipo)
		if err != nil {
			return err
		}
		linhas, err := linhasDevolucao(ctx, tx, in.Tipo, in.ID, d.documento)
		if err != nil {
			return err
		}
		if len(linhas) == 0 {
			return apperr.InvalidMsg("A devolução não tem itens vinculados ao documento de origem.")
		}
		semFrete := NotaTransporte{Modalidade: 9}
		nota := NotaInput{LojaID: &d.loja, NaturezaID: nat.ID, Transporte: &semFrete}
		var origens []itemFiscalOrigem
		if in.Tipo == "venda" {
			nota.devolucaoVendaID = &in.ID
			if d.pessoa != nil && d.documentoPessoa != "" {
				nota.Destinatario = &NotaDestinatario{PessoaID: d.pessoa}
			}
			origens, err = origensDevolucaoVenda(ctx, tx, d, cfg.NFe.Ambiente)
		} else {
			nota.devolucaoCompraID = &in.ID
			origens, nota.Destinatario, err = origensDevolucaoCompra(ctx, tx, d, cfg)
		}
		if err != nil {
			return err
		}
		agrupadas, chaves, err := vincularLinhas(linhas, origens, in.Tipo)
		if err != nil {
			return err
		}
		// Serializa as devoluções do mesmo documento: duas gerações simultâneas não podem ler o mesmo «já devolvido».
		if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('devolucao_nfe:' || $1::text, 0))`, d.documento); err != nil {
			return err
		}
		anteriores, err := s.devolvidoAntes(ctx, tx, in.Tipo, in.ID, d.documento, cfg.NFe.Ambiente, origens)
		if err != nil {
			return err
		}
		for _, a := range agrupadas {
			orig := a.origem
			if in.Tipo == "venda" && orig.destinatario != nil && orig.destinatario.Documento != "" && orig.destinatario.CodigoMunicipio != "" && (nota.Destinatario == nil || nota.Destinatario.CodigoMunicipio == "") {
				dest := *orig.destinatario
				dest.PessoaID = d.pessoa
				nota.Destinatario = &dest
			}
			nota.Itens = append(nota.Itens, itemDaDevolucao(a.linha, a.origem, a.ref, cfg.CRT, in.Tipo, anteriores[a.ref]))
		}
		referenciarDevolucao(&nota, chaves)
		texto := fmt.Sprintf("Devolução de %s nº %d. %s. %s", in.Tipo, d.codigo, strings.Join(chaves, ", "), d.motivo)
		nota.InfoComplementar = &texto
		return s.criarTx(ctx, tx, NFe, nota, "manual", nil, nil, &out)
	})
	return out, err
}

type linhaComOrigem struct {
	linha  linhaDevolucaoFiscal
	origem itemFiscalOrigem
	ref    fiscal.DFeReferenciado
}

// vincularLinhas liga cada linha da devolução ao item fiscal de origem, na ordem dos itens da NF-e de devolução.
func vincularLinhas(linhas []linhaDevolucaoFiscal, origens []itemFiscalOrigem, tipo string) ([]linhaComOrigem, []string, error) {
	var chaves []string
	var agrupadas []linhaComOrigem
	usados := map[fiscal.DFeReferenciado]int{}
	for _, l := range linhas {
		orig, err := selecionarOrigem(l, origens, tipo)
		if err != nil {
			return nil, nil, err
		}
		ref := fiscal.DFeReferenciado{ChaveAcesso: orig.chave, NItem: orig.Ordem}
		if err := ref.ValidarChave(); err != nil {
			return nil, nil, apperr.InvalidMsg("Chave da nota fiscal de origem inválida: " + err.Error() + ".")
		}
		if i, ok := usados[ref]; ok {
			anterior := &agrupadas[i].linha
			if tipo != "compra" || anterior.item != l.item ||
				(anterior.nItemXML == nil) != (l.nItemXML == nil) ||
				anterior.qtd.Add(l.qtd).GreaterThan(num.DecOuZero(orig.Quantidade)) {
				return nil, nil, apperr.InvalidMsg("Mais de uma linha da devolução aponta para o mesmo item fiscal. Confira o vínculo dos itens com o XML de origem.")
			}
			anterior.qtd = anterior.qtd.Add(l.qtd)
			continue
		}
		usados[ref] = len(agrupadas)
		agrupadas = append(agrupadas, linhaComOrigem{l, orig, ref})
		if !slices.Contains(chaves, orig.chave) {
			chaves = append(chaves, orig.chave)
		}
	}
	return agrupadas, chaves, nil
}

// devolvidoAntes soma, por item fiscal de origem, o que as NF-e ativas das outras devoluções do mesmo documento já devolveram.
type devolvidoAntes struct {
	qtd   decimal.Decimal
	itens []NotaItem
}

func (s *Service) devolvidoAntes(ctx context.Context, tx pgx.Tx, tipo string, id, documento uuid.UUID, ambiente int, origens []itemFiscalOrigem) (map[fiscal.DFeReferenciado]*devolvidoAntes, error) {
	q := `SELECT id, devolucao_venda_id FROM notas_fiscais WHERE devolucao_venda_id IN (SELECT id FROM devolucoes WHERE pedido_id=$1 AND id<>$2)`
	if tipo == "compra" {
		q = `SELECT id, devolucao_compra_id FROM notas_fiscais WHERE devolucao_compra_id IN (SELECT id FROM devolucoes_compra WHERE compra_id=$1 AND id<>$2)`
	}
	// Só conta o mesmo ambiente das notas de origem: devoluções emitidas em homologação não abatem as de produção.
	// Uma nota por devolução: a tentativa substituída e a do servidor reserva são o mesmo retorno (a autorizada primeiro).
	rows, err := tx.Query(ctx, q+` AND ambiente=$3`+notaDevolucaoAtiva+` ORDER BY status='autorizada' DESC, contingencia_substituta_id IS NOT NULL, created_at, id`, documento, id, ambiente)
	if err != nil {
		return nil, err
	}
	type notaDaDevolucao struct{ Nota, Devolucao uuid.UUID }
	notas, err := pgx.CollectRows(rows, pgx.RowToStructByPos[notaDaDevolucao])
	if err != nil {
		return nil, err
	}
	antes := map[fiscal.DFeReferenciado]*devolvidoAntes{}
	divergente := apperr.InvalidMsg("A NF-e de uma devolução anterior deste documento não corresponde mais aos itens de origem. Confira-a antes de gerar esta NF-e.")
	contadas := map[uuid.UUID]bool{}
	for _, nd := range notas {
		if contadas[nd.Devolucao] {
			continue
		}
		contadas[nd.Devolucao] = true
		linhas, err := linhasDevolucao(ctx, tx, tipo, nd.Devolucao, documento)
		if err != nil {
			return nil, err
		}
		vinculadas, _, err := vincularLinhas(linhas, origens, tipo)
		if err != nil {
			return nil, divergente
		}
		n, err := s.lerNota(ctx, tx, nd.Nota, NFe)
		if err != nil {
			return nil, err
		}
		if len(n.Itens) != len(vinculadas) {
			return nil, divergente
		}
		for i, it := range n.Itens {
			v := vinculadas[i]
			if it.ItemID == nil || *it.ItemID != v.linha.item || (it.DFeReferenciado != nil && *it.DFeReferenciado != v.ref) {
				return nil, divergente
			}
			a := antes[v.ref]
			if a == nil {
				a = &devolvidoAntes{}
				antes[v.ref] = a
			}
			a.qtd = a.qtd.Add(num.DecOuZero(it.Quantidade))
			a.itens = append(a.itens, it)
		}
	}
	return antes, nil
}

// rateioDevolucao reparte os valores do item de origem pela quantidade devolvida. O rateio é acumulado: a devolução fica com
// o valor proporcional a tudo o que já foi devolvido, menos o que as NF-e anteriores já levaram. Assim a soma das devoluções
// parciais nunca passa do original, e a última leva o resto dos centavos.
type rateioDevolucao struct {
	qtd, qtdOriginal decimal.Decimal
	antes            *devolvidoAntes
}

func (r rateioDevolucao) valor(total string, anterior func(NotaItem) string) string {
	v := num.DecOuZero(total)
	ate := r.qtd
	if r.antes != nil {
		ate = ate.Add(r.antes.qtd)
	}
	if ate.GreaterThan(r.qtdOriginal) {
		ate = r.qtdOriginal
	}
	parte := v.Mul(ate).DivRound(r.qtdOriginal, 2)
	if r.antes != nil {
		for _, it := range r.antes.itens {
			parte = parte.Sub(num.DecOuZero(anterior(it)))
		}
	}
	if !v.IsNegative() && parte.IsNegative() {
		parte = decimal.Zero
	}
	return num.S2(parte)
}

func selecionarOrigem(l linhaDevolucaoFiscal, origens []itemFiscalOrigem, tipo string) (itemFiscalOrigem, error) {
	var escolhida itemFiscalOrigem
	achou := false
	for _, o := range origens {
		if !num.DecOuZero(o.Quantidade).Equal(l.qtdOriginal) || l.qtd.GreaterThan(l.qtdOriginal) {
			continue
		}
		if tipo == "venda" {
			if o.ItemID == nil || *o.ItemID != l.item || (o.completa && o.Ordem != l.posicao) {
				continue
			}
		} else if l.nItemXML != nil {
			if o.Ordem != *l.nItemXML {
				continue
			}
		} else if slices.Contains(l.nItensVinculados, o.Ordem) || (o.Codigo != l.codigo && (l.ean == "" || l.ean != o.EAN)) {
			continue
		}
		if achou {
			return itemFiscalOrigem{}, apperr.InvalidMsg(fmt.Sprintf("A linha %d da devolução corresponde a mais de um item fiscal. Confira os documentos de origem.", l.ordem))
		}
		escolhida, achou = o, true
	}
	if !achou {
		return itemFiscalOrigem{}, apperr.InvalidMsg(fmt.Sprintf("A linha %d da devolução não tem item de origem compatível em uma NF-e ou NFC-e no ambiente da loja.", l.ordem))
	}
	return escolhida, nil
}

func referenciarDevolucao(nota *NotaInput, chaves []string) {
	if len(chaves) == 1 {
		nota.NFeReferenciadas = chaves
		for i := range nota.Itens {
			nota.Itens[i].DFeReferenciado = nil
		}
	}
}

func itemDaDevolucao(l linhaDevolucaoFiscal, o itemFiscalOrigem, ref fiscal.DFeReferenciado, crt int, tipo string, antes *devolvidoAntes) NotaItemInput {
	r := rateioDevolucao{qtd: l.qtd, qtdOriginal: num.DecOuZero(o.Quantidade), antes: antes}
	escala := func(v string, campo func(NotaItem) string) string { return r.valor(v, campo) }
	imp := tributosDaDevolucao(o.Impostos, crt, tipo, r)
	produtos := num.DecOuZero(escala(o.Subtotal, func(i NotaItem) string { return i.Subtotal }))
	return NotaItemInput{ItemID: &l.item, Codigo: o.Codigo, EAN: o.EAN, Descricao: o.Descricao, NCM: o.NCM, CEST: o.CEST,
		Unidade: o.Unidade, Origem: &imp.ICMS.Origem, Quantidade: l.qtd.String(), ValorUnit: o.ValorUnit,
		Desconto: escala(o.Desconto, func(i NotaItem) string { return i.Desconto }),
		Frete:    escala(o.Frete, func(i NotaItem) string { return i.Frete }),
		Seguro:   escala(o.Seguro, func(i NotaItem) string { return i.Seguro }),
		Outras:   escala(o.Outras, func(i NotaItem) string { return i.Outras }), DFeReferenciado: &ref,
		subtotalDevolucao: &produtos, impostosDevolucao: &imp, devolucaoST: devolucaoComST(o.Impostos.ICMS)}
}

func devolucaoComST(ic ICMSItem) bool {
	return num.DecOuZero(ic.BaseST).IsPositive() || num.DecOuZero(ic.BaseSTRetida).IsPositive() ||
		slices.Contains([]string{"10", "30", "60", "70", "201", "202", "203", "500"}, ic.Situacao)
}

func tributosDaDevolucao(orig ImpostosItem, crt int, tipo string, r rateioDevolucao) ImpostosItem {
	imp := orig
	if orig.Parametros != nil {
		p := *orig.Parametros
		imp.Parametros = &p
	} else {
		imp.Parametros = &ParametrosTributarios{}
	}
	imp.Parametros.CRT = crt
	imp.Parametros.Origem = orig.ICMS.Origem
	imp.Avisos = []string{}
	imp.BloqueiosEmissao = []string{}
	imp.DIFAL = nil
	ic := &imp.ICMS
	// Cada campo é lido da mesma posição nos tributos das NF-e anteriores, para acumular o rateio (rateioDevolucao).
	proporcional := func(campos ...func(*ImpostosItem) *string) {
		for _, campo := range campos {
			if c := campo(&imp); c != nil && *c != "" {
				*c = r.valor(*c, func(it NotaItem) string {
					if v := campo(&it.Impostos); v != nil {
						return *v
					}
					return ""
				})
			}
		}
	}
	if crt == 1 {
		ic.Situacao = "900"
		ic.AliquotaCredito, ic.ValorCredito = "", ""
	} else if tipo == "compra" {
		switch {
		case slices.Contains([]string{"101", "201"}, ic.Situacao) &&
			(num.DecOuZero(ic.AliquotaCredito).IsPositive() || num.DecOuZero(ic.ValorCredito).IsPositive()):
			imp.BloqueiosEmissao = append(imp.BloqueiosEmissao, "Solicite ao contador que revise o estorno do crédito de ICMS do Simples Nacional nesta devolução.")
		case ic.Situacao == "51":
			imp.BloqueiosEmissao = append(imp.BloqueiosEmissao, "Solicite ao contador que revise o ICMS diferido (CST 51) nesta devolução.")
		case num.DecOuZero(ic.BaseST).IsPositive():
			ic.Situacao = "90"
		case num.DecOuZero(ic.Base).IsPositive():
			ic.Situacao = "00"
		case ic.Situacao == "60" || ic.Situacao == "500":
			ic.Situacao = "60"
		default:
			ic.Situacao = "41"
		}
	} else if len(ic.Situacao) != 2 {
		imp.BloqueiosEmissao = append(imp.BloqueiosEmissao, "O documento de origem foi emitido em outro regime de ICMS. Confira o tratamento fiscal da devolução.")
	}
	if crt != 1 && tipo == "compra" {
		ic.AliquotaCredito, ic.ValorCredito = "", ""
	}
	imp.Parametros.Regra.ICMS.Situacao = ic.Situacao
	if ic.Situacao != "60" && ic.Situacao != "500" {
		ic.BaseSTRetida, ic.ValorSTRetido, ic.ValorSubstituto = "", "", ""
	}
	proporcional(
		func(i *ImpostosItem) *string { return &i.ICMS.Base }, func(i *ImpostosItem) *string { return &i.ICMS.Valor },
		func(i *ImpostosItem) *string { return &i.ICMS.BaseST }, func(i *ImpostosItem) *string { return &i.ICMS.ValorST },
		func(i *ImpostosItem) *string { return &i.ICMS.BaseSTRetida }, func(i *ImpostosItem) *string { return &i.ICMS.ValorSTRetido },
		func(i *ImpostosItem) *string { return &i.ICMS.ValorSubstituto }, func(i *ImpostosItem) *string { return &i.ICMS.ValorFCP },
		func(i *ImpostosItem) *string { return &i.ICMS.ValorDiferido }, func(i *ImpostosItem) *string { return &i.TributosAprox })
	for _, pc := range []func(*ImpostosItem) *PISCOFINSItem{
		func(i *ImpostosItem) *PISCOFINSItem { return &i.PIS }, func(i *ImpostosItem) *PISCOFINSItem { return &i.COFINS },
	} {
		c := pc(&imp)
		switch {
		case tipo == "compra":
			c.Situacao = "49"
		case crt == 1:
			c.Situacao = "98"
		case c.Situacao == "01" || c.Situacao == "02":
			c.Situacao = "50"
		case c.Situacao == "04":
			c.Situacao = "70"
		default:
			c.Situacao = "98"
		}
		proporcional(func(i *ImpostosItem) *string { return &pc(i).Base }, func(i *ImpostosItem) *string { return &pc(i).Valor })
	}
	if orig.IPI != nil && num.DecOuZero(orig.IPI.Valor).IsPositive() {
		ip := *orig.IPI
		ip.Situacao = "49"
		if tipo == "compra" {
			ip.PercentualDevolvido = num.S2(r.qtd.Shift(2).DivRound(r.qtdOriginal, 2))
		}
		imp.IPI = &ip
		ipi := func(campo func(*IPIItem) *string) func(*ImpostosItem) *string {
			return func(i *ImpostosItem) *string {
				if i.IPI == nil {
					return nil
				}
				return campo(i.IPI)
			}
		}
		proporcional(ipi(func(p *IPIItem) *string { return &p.Base }), ipi(func(p *IPIItem) *string { return &p.Valor }))
	} else {
		imp.IPI = nil
	}
	rtc := &imp.IBSCBS
	// O cálculo informativo da loja de origem nunca foi destacado no documento fiscal.
	if !rtc.Emite {
		*rtc = IBSCBSItem{}
	}
	proporcional(
		func(i *ImpostosItem) *string { return &i.IBSCBS.Base }, func(i *ImpostosItem) *string { return &i.IBSCBS.ValorCBS },
		func(i *ImpostosItem) *string { return &i.IBSCBS.ValorIBSUF }, func(i *ImpostosItem) *string { return &i.IBSCBS.ValorIBSMun })
	for _, tributo := range []func(*ImpostosItem) **IBSCBSTributoItem{
		func(i *ImpostosItem) **IBSCBSTributoItem { return &i.IBSCBS.IBSUF },
		func(i *ImpostosItem) **IBSCBSTributoItem { return &i.IBSCBS.IBSMun },
		func(i *ImpostosItem) **IBSCBSTributoItem { return &i.IBSCBS.CBS },
	} {
		if t := tributo(&imp); *t != nil {
			copia := **t
			*t = &copia
			campo := func(c func(*IBSCBSTributoItem) *string) func(*ImpostosItem) *string {
				return func(i *ImpostosItem) *string {
					if t := tributo(i); *t != nil {
						return c(*t)
					}
					return nil
				}
			}
			proporcional(campo(func(t *IBSCBSTributoItem) *string { return &t.Valor }),
				campo(func(t *IBSCBSTributoItem) *string { return &t.Calculado }),
				campo(func(t *IBSCBSTributoItem) *string { return &t.ValorDiferido }))
		}
	}
	if rtc.ValorIBS != "" {
		rtc.ValorIBS = num.S2(num.DecOuZero(rtc.ValorIBSUF).Add(num.DecOuZero(rtc.ValorIBSMun)))
	}
	if rtc.Emite && rtc.Simples != nil {
		// gTribSN emitido na origem (Simples, NT 2026.005 §2.4): a devolução espelha o grupo, na proporção da quantidade devolvida.
		// Rateio acumulado, como nos demais campos: as devoluções parciais somadas nunca passam do vIBSSN/vCBSSN da origem.
		sn := *rtc.Simples
		rtc.Simples = &sn
		simples := func(c func(*IBSCBSSimplesItem) *string) func(*ImpostosItem) *string {
			return func(i *ImpostosItem) *string {
				if i.IBSCBS.Simples == nil {
					return nil
				}
				return c(i.IBSCBS.Simples)
			}
		}
		proporcional(simples(func(s *IBSCBSSimplesItem) *string { return &s.ReceitaBruta }), simples(func(s *IBSCBSSimplesItem) *string { return &s.Base }),
			simples(func(s *IBSCBSSimplesItem) *string { return &s.ValorIBS }), simples(func(s *IBSCBSSimplesItem) *string { return &s.ValorCBS }),
			simples(func(s *IBSCBSSimplesItem) *string { return &s.IBSPendente }), simples(func(s *IBSCBSSimplesItem) *string { return &s.CBSPendente }))
		sn.Total, sn.Memoria = num.S2(num.DecOuZero(sn.ValorIBS).Add(num.DecOuZero(sn.ValorCBS))), ""
	} else {
		rtc.Simples = nil
	}
	return imp
}

// consumidorAnonimo diz se o rascunho de devolução de venda nasceu sem destinatário: NFC-e sem cliente identificado e sem
// documento no cadastro da devolução. Até a emissão, o destinatário pode ser trocado, e o destino e o CFOP acompanham a UF (X-51).
func consumidorAnonimo(ctx context.Context, tx pgx.Tx, anterior NotaFiscal) (bool, error) {
	if anterior.DevolucaoVendaID == nil {
		return false, nil
	}
	if anterior.Destinatario == nil {
		return true, nil
	}
	chaves := slices.Clone(anterior.NFeReferenciadas)
	for _, it := range anterior.Itens {
		if it.DFeReferenciado != nil && !slices.Contains(chaves, it.DFeReferenciado.ChaveAcesso) {
			chaves = append(chaves, it.DFeReferenciado.ChaveAcesso)
		}
	}
	// Mesmas condições de GerarDeDevolucao para preencher o destinatário: o documento do cliente ou o destinatário completo da origem.
	var identificado bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM devolucoes d JOIN pessoas p ON p.id=d.cliente_id AND p.deleted_at IS NULL
			WHERE d.id=$1 AND coalesce(p.documento,'')<>'')
		OR EXISTS (SELECT 1 FROM notas_fiscais WHERE chave=ANY($2) AND loja_id=$3 AND deleted_at IS NULL
			AND coalesce(destinatario->>'documento','')<>'' AND coalesce(destinatario->>'codigo_municipio','')<>'')`,
		*anterior.DevolucaoVendaID, chaves, anterior.LojaID).Scan(&identificado)
	return !identificado, err
}

func preservarDevolucao(in *NotaInput, anterior NotaFiscal, anonimo bool) error {
	if anterior.NaturezaID == nil {
		return apperr.InvalidMsg("A natureza da devolução foi excluída. Gere um novo rascunho com uma natureza disponível.")
	}
	in.NaturezaID = *anterior.NaturezaID
	in.TipoOperacao, in.Finalidade, in.Destino = &anterior.TipoOperacao, &anterior.Finalidade, &anterior.Destino
	in.devolucaoVendaID, in.devolucaoCompraID = anterior.DevolucaoVendaID, anterior.DevolucaoCompraID
	identificarConsumidor := anterior.DevolucaoVendaID != nil && anonimo
	if identificarConsumidor {
		in.Destino = nil
	}
	in.NFeReferenciadas = anterior.NFeReferenciadas
	in.Pagamentos = nil
	if !identificarConsumidor && in.Destinatario == nil {
		return apperr.InvalidMsg("Mantenha a UF do destinatário da devolução registrada.")
	}
	if len(in.Itens) != len(anterior.Itens) {
		return apperr.InvalidMsg("Os itens fiscais são definidos pela devolução registrada.")
	}
	if in.AjusteTotal != nil {
		return apperr.InvalidMsg("Produto, quantidade e valores são definidos pela devolução registrada.")
	}
	for i, item := range anterior.Itens {
		ii := &in.Itens[i]
		if ii.ItemID == nil || item.ItemID == nil || *ii.ItemID != *item.ItemID ||
			!num.DecOuZero(ii.Quantidade).Equal(num.DecOuZero(item.Quantidade)) || !num.DecOuZero(ii.ValorUnit).Equal(num.DecOuZero(item.ValorUnit)) ||
			!num.DecOuZero(ii.Desconto).Equal(num.DecOuZero(item.Desconto)) || !num.DecOuZero(ii.Frete).Equal(num.DecOuZero(item.Frete)) ||
			!num.DecOuZero(ii.Seguro).Equal(num.DecOuZero(item.Seguro)) || !num.DecOuZero(ii.Outras).Equal(num.DecOuZero(item.Outras)) {
			return apperr.InvalidMsg("Produto, quantidade e valores são definidos pela devolução registrada.")
		}
		subtotal, atividade := num.DecOuZero(item.Subtotal), strings.TrimSpace(ii.AtividadeSN)
		*ii = NotaItemInput{ItemID: item.ItemID, AtividadeSN: atividade, Codigo: item.Codigo, EAN: item.EAN, Descricao: item.Descricao,
			NCM: item.NCM, CEST: item.CEST, CFOP: item.CFOP, Unidade: item.Unidade, Origem: &item.Origem,
			Quantidade: item.Quantidade, ValorUnit: item.ValorUnit, Desconto: item.Desconto, Frete: item.Frete,
			Seguro: item.Seguro, Outras: item.Outras, DFeReferenciado: item.DFeReferenciado,
			subtotalDevolucao: &subtotal, impostosDevolucao: &item.Impostos, atualizarCFOPDevolucao: identificarConsumidor}
	}
	return nil
}
