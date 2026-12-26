package sefaz

import (
	"fmt"
	"github.com/beevik/etree"
	"github.com/shopspring/decimal"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/br"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const namespace = "http://www.portalfiscal.inf.br/nfe"

func tag(p *etree.Element, k, v string) *etree.Element {
	e := p.CreateElement(k)
	e.SetText(v)
	return e
}
func numero(p *etree.Element, k string, v int) { tag(p, k, strconv.Itoa(v)) }
func dinheiro(p *etree.Element, k, v string) {
	if v == "" {
		v = "0.00"
	}
	tag(p, k, v)
}
func opcional(p *etree.Element, k, v string) {
	if v != "" {
		tag(p, k, v)
	}
}
func documento(p *etree.Element, v string) {
	if len(v) == 11 {
		tag(p, "CPF", v)
	} else {
		tag(p, "CNPJ", v)
	}
}
func endereco(p *etree.Element, e fiscal.Endereco) {
	tag(p, "xLgr", e.Logradouro)
	tag(p, "nro", e.Numero)
	opcional(p, "xCpl", e.Complemento)
	tag(p, "xBairro", e.Bairro)
	tag(p, "cMun", e.CodigoMunicipio)
	tag(p, "xMun", e.Municipio)
	tag(p, "UF", e.UF)
	opcional(p, "CEP", e.CEP)
	tag(p, "cPais", "1058")
	tag(p, "xPais", "BRASIL")
	opcional(p, "fone", e.Telefone)
}

// localXML escreve o TLocal (retirada ou entrega): CNPJ/CPF, xNome, endereço, e-mail e IE, na ordem do XSD.
func localXML(p *etree.Element, l fiscal.LocalNota) error {
	if !br.DigitosExatos(l.Documento, 11) && !cnpjNFe(l.Documento) {
		return fmt.Errorf("CPF ou CNPJ inválido")
	}
	documento(p, l.Documento)
	opcional(p, "xNome", l.Nome)
	endereco(p, l.Endereco)
	opcional(p, "email", l.Email)
	opcional(p, "IE", l.IE)
	return nil
}

var (
	decimalXML    = regexp.MustCompile(`^[0-9]{1,15}(\.[0-9]{1,10})?$`)
	ieEmitenteXML = regexp.MustCompile(`^[0-9]{2,14}$`)
)

// GerarXML monta o leiaute 4.00, ainda sem assinatura e sem suplemento NFC-e.
// Não calcula tributos nem substitui a validação das regras fiscais pela SEFAZ.
func GerarXML(n fiscal.Nota) ([]byte, string, error) {
	if err := fiscal.ValidarTributacaoModelo(n); err != nil {
		return nil, "", err
	}
	if err := ValidarCalculoDIFAL(n); err != nil {
		return nil, "", err
	}
	// X-17: aritmética e regras que o XSD não pega, antes de montar e assinar. Nota divergente nunca vai à SEFAZ.
	if err := fiscal.ValidarNota(n); err != nil {
		return nil, "", err
	}
	// A conferência aceita valores de IS, mas o emissor ainda não serializa IS/ISTot.
	if n.Totais.IS != "" {
		return nil, "", fmt.Errorf("a emissão com Imposto Seletivo ainda não está disponível")
	}
	for _, item := range n.Itens {
		if item.IS != nil {
			return nil, "", fmt.Errorf("a emissão com Imposto Seletivo ainda não está disponível")
		}
	}

	if n.TipoEmissao == 0 {
		n.TipoEmissao = 1
	}
	if err := fiscal.ValidarContingencia(n); err != nil {
		return nil, "", err
	}
	chave, cn, err := GerarChave(n)
	if err != nil {
		return nil, "", err
	}
	if n.Ambiente != fiscal.Producao && n.Ambiente != fiscal.Homologacao {
		return nil, "", fmt.Errorf("ambiente inválido")
	}
	if len(n.Itens) == 0 || len(n.Itens) > 990 || n.Emitente.Nome == "" || !br.DigitosExatos(n.CodigoMunicipio, 7) || n.NaturezaOperacao == "" {
		return nil, "", fmt.Errorf("identificação, emitente ou itens incompletos")
	}
	if n.Emitente.CRT < 1 || n.Emitente.CRT > 4 {
		return nil, "", fmt.Errorf("informe um regime tributário (CRT de 1 a 4) nos dados fiscais da loja")
	}
	ie := n.Emitente.IE
	if n.Emitente.ExclusivoIBSCBS {
		// X-41, NT 2026.007: NF-e do contribuinte exclusivo de IBS/CBS não leva IE (emit/IE passa a 0-1); exige CNPJ (157/158).
		if ie != "" || len(n.Emitente.CNPJ) != 14 || n.Modelo != 55 {
			return nil, "", fmt.Errorf("perfil exclusivo de IBS/CBS: só NF-e (modelo 55), com CNPJ e sem inscrição estadual do emitente")
		}
	} else if ie != "ISENTO" && (!ieEmitenteXML.MatchString(ie) || br.SoZeros(ie)) {
		return nil, "", fmt.Errorf("informe a inscrição estadual (IE) da loja, com 2 a 14 dígitos e sem usar um número todo zerado")
	}
	if !decimalXML.MatchString(n.Totais.Nota) {
		return nil, "", fmt.Errorf("valor total inválido")
	}
	d := etree.NewDocument()
	root := d.CreateElement("NFe")
	root.CreateAttr("xmlns", namespace)
	inf := root.CreateElement("infNFe")
	inf.CreateAttr("Id", "NFe"+chave)
	inf.CreateAttr("versao", "4.00")
	ide := inf.CreateElement("ide")
	tag(ide, "cUF", br.CodigoUF(n.UF))
	tag(ide, "cNF", cn)
	tag(ide, "natOp", n.NaturezaOperacao)
	numero(ide, "mod", n.Modelo)
	numero(ide, "serie", n.Serie)
	numero(ide, "nNF", n.Numero)
	tag(ide, "dhEmi", n.Emissao.Format(time.RFC3339))
	if n.Modelo == 55 && !n.DataSaida.IsZero() {
		tag(ide, "dhSaiEnt", n.DataSaida.Format(time.RFC3339))
	}
	numero(ide, "tpNF", n.TipoOperacao)
	if n.Destino == 0 {
		n.Destino = 1
	}
	numero(ide, "idDest", n.Destino)
	tag(ide, "cMunFG", n.CodigoMunicipio)
	if len(n.NFeReferenciadas) > 500 {
		return nil, "", fmt.Errorf("no máximo 500 notas referenciadas")
	}
	for _, k := range n.NFeReferenciadas {
		if err := ValidarChave(k); err != nil {
			return nil, "", fmt.Errorf("nota referenciada inválida: %w", err)
		}
	}
	tpImp := 1
	if n.Modelo == 65 {
		tpImp = 4
	}
	numero(ide, "tpImp", tpImp)
	numero(ide, "tpEmis", n.TipoEmissao)
	tag(ide, "cDV", chave[43:])
	numero(ide, "tpAmb", int(n.Ambiente))
	if n.Finalidade == 0 {
		n.Finalidade = 1
	}
	numero(ide, "finNFe", n.Finalidade)
	opcional(ide, "tpNFDebito", n.TipoNotaDebito)   // X-42, NT 2025.002: logo depois de finNFe
	opcional(ide, "tpNFCredito", n.TipoNotaCredito) // idem, depois de tpNFDebito
	numero(ide, "indFinal", n.ConsumidorFinal)
	numero(ide, "indPres", n.Presenca)
	if n.IndIntermed != nil {
		numero(ide, "indIntermed", *n.IndIntermed)
	}
	tag(ide, "procEmi", "0")
	tag(ide, "verProc", "Nitrous-1.0")
	if n.TipoEmissao != 1 {
		tag(ide, "dhCont", n.DataContingencia.Format(time.RFC3339))
		tag(ide, "xJust", n.JustificativaContingencia)
	}
	// O leiaute põe NFref depois de dhCont e xJust (antes ficava antes de tpImp e o esquema oficial reprovava a nota).
	for _, k := range n.NFeReferenciadas {
		tag(ide.CreateElement("NFref"), "refNFe", k)
	}
	if g := n.CompraGov; g != nil { // X-42: depois de NFref, no fim de ide
		e := ide.CreateElement("gCompraGov")
		numero(e, "tpEnteGov", g.TipoEnte)
		tag(e, "pRedutor", g.Redutor)
		numero(e, "tpOperGov", g.TipoOperacao)
		for _, k := range g.DFeAnteriores {
			tag(e, "refDFeAnt", k)
		}
	}
	if len(n.PagamentosAntecipados) > 0 {
		e := ide.CreateElement("gPagAntecipado")
		for _, k := range n.PagamentosAntecipados {
			tag(e, "refNFe", k)
		}
	}
	em := inf.CreateElement("emit")
	tag(em, "CNPJ", n.Emitente.CNPJ)
	tag(em, "xNome", n.Emitente.Nome)
	opcional(em, "xFant", n.Emitente.Fantasia)
	endereco(em.CreateElement("enderEmit"), n.Emitente.Endereco)
	if !n.Emitente.ExclusivoIBSCBS {
		tag(em, "IE", n.Emitente.IE)
	}
	numero(em, "CRT", n.Emitente.CRT)
	if regime := fiscal.RegimeIBSCBSNaEmissao(n.Emitente.RegimeIBSCBS, n.Emissao); regime != 0 {
		numero(em, "tpRegimeIBSCBS", regime) // C21a, NT 2026.005: logo depois do CRT
	}
	if n.Destinatario != nil {
		v := n.Destinatario
		if !br.DigitosExatos(v.Documento, 11) && !cnpjNFe(v.Documento) {
			return nil, "", fmt.Errorf("documento do destinatário inválido")
		}
		dest := inf.CreateElement("dest")
		documento(dest, v.Documento)
		nome := v.Nome
		if n.Ambiente == fiscal.Homologacao {
			nome = "NF-E EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL"
		}
		tag(dest, "xNome", nome)
		if v.Endereco != nil {
			endereco(dest.CreateElement("enderDest"), *v.Endereco)
		}
		numero(dest, "indIEDest", v.IndicadorIE)
		opcional(dest, "IE", v.IE)
		opcional(dest, "email", v.Email)
	}
	// X-39 (NT 2026.007): retirada e entrega logo depois de dest e antes de autXML, na ordem do XSD; sem local, nada é gerado.
	for _, g := range []struct {
		nome  string
		local *fiscal.LocalNota
	}{{"retirada", n.Retirada}, {"entrega", n.Entrega}} {
		igual := n.Emitente.CNPJ
		var end fiscal.Endereco = n.Emitente.Endereco
		if g.nome == "entrega" {
			igual, end = "", fiscal.Endereco{}
			if n.Destinatario != nil && n.Destinatario.Endereco != nil {
				igual, end = n.Destinatario.Documento, *n.Destinatario.Endereco
			}
		}
		if g.local != nil && !g.local.IgualA(igual, end) { // local igual ao emitente/destinatário: o grupo não é gerado
			if err := localXML(inf.CreateElement(g.nome), *g.local); err != nil {
				return nil, "", fmt.Errorf("local de %s: %w", g.nome, err)
			}
		}
	}
	if len(n.AutorizadosXML) > 10 {
		return nil, "", fmt.Errorf("a NF-e aceita no máximo 10 autorizados a baixar o XML (autXML)")
	}
	for _, d := range n.AutorizadosXML {
		if !br.DigitosExatos(d, 11) && !br.DigitosExatos(d, 14) {
			return nil, "", fmt.Errorf("documento inválido em autXML")
		}
		documento(inf.CreateElement("autXML"), d)
	}
	for i, it := range n.Itens {
		if it.Codigo == "" || it.Descricao == "" || !br.DigitosExatos(it.NCM, 8) || !br.DigitosExatos(it.CFOP, 4) || it.Unidade == "" || !decimalXML.MatchString(it.Quantidade) || !decimalXML.MatchString(it.ValorUnitario) || !decimalXML.MatchString(it.ValorTotal) {
			return nil, "", fmt.Errorf("produto %d incompleto ou valor inválido", i+1)
		}
		det := inf.CreateElement("det")
		det.CreateAttr("nItem", strconv.Itoa(i+1))
		p := det.CreateElement("prod")
		tag(p, "cProd", it.Codigo)
		ean := it.EAN
		if ean == "" {
			ean = "SEM GTIN"
		}
		tag(p, "cEAN", ean)
		descricao := it.Descricao
		if n.Modelo == 65 && n.Ambiente == fiscal.Homologacao && i == 0 {
			descricao = "NOTA FISCAL EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL"
		}
		tag(p, "xProd", descricao)
		tag(p, "NCM", it.NCM)
		opcional(p, "CEST", it.CEST)
		tag(p, "CFOP", it.CFOP)
		tag(p, "uCom", it.Unidade)
		tag(p, "qCom", it.Quantidade)
		tag(p, "vUnCom", it.ValorUnitario)
		tag(p, "vProd", it.ValorTotal)
		opcional(p, "vUnComLiq", it.ValorUnitarioLiquido)
		opcional(p, "vProdLiq", it.ValorTotalLiquido)
		tag(p, "cEANTrib", ean)
		tag(p, "uTrib", it.Unidade)
		tag(p, "qTrib", it.Quantidade)
		tag(p, "vUnTrib", it.ValorUnitario)
		opcional(p, "vFrete", it.Frete)
		opcional(p, "vSeg", it.Seguro)
		opcional(p, "vDesc", it.Desconto)
		opcional(p, "vOutro", it.OutrasDespesas)
		tag(p, "indTot", "1")
		opcional(p, "cAtivSN", it.AtividadeSN) // I17d, NT 2026.005: depois de indTot (e de indBemMovelUsado, que o motor não gera)
		imp := det.CreateElement("imposto")
		// X-41: no perfil exclusivo de IBS/CBS o ICMS é vedado (161); só sai se a nota o traz (devolução, que dispensa).
		if !n.Emitente.ExclusivoIBSCBS || it.ICMS.CST != "" || it.ICMS.CSOSN != "" || it.ICMS.Previsto {
			if err := icmsXML(imp, it.ICMS, n.Emitente.CRT); err != nil {
				return nil, "", err
			}
		}
		if it.IPI != nil {
			v := it.IPI
			ip := imp.CreateElement("IPI")
			tag(ip, "cEnq", v.Enquadramento)
			switch v.CST {
			case "00", "49", "50", "99":
				ip = ip.CreateElement("IPITrib")
				tag(ip, "CST", v.CST)
				dinheiro(ip, "vBC", v.Base)
				dinheiro(ip, "pIPI", v.Aliquota)
				dinheiro(ip, "vIPI", v.Valor)
			case "01", "02", "03", "04", "05", "51", "52", "53", "54", "55":
				ip = ip.CreateElement("IPINT")
				tag(ip, "CST", v.CST)
			default:
				return nil, "", fmt.Errorf("CST de IPI não suportado")
			}
		}
		// Nota de débito/crédito (finNFe 5 e 6) é só de IBS/CBS (B25-80): PIS e COFINS vazios ficam de fora. Também ficam de fora da nota
		// datada de 2027 em diante (extintos): o leiaute os tem como opcionais e a NT 2025.002 v1.61, exceção 2 de Q01-20 e S01-20, não
		// os exige mais.
		semPISCOFINS := (n.Finalidade == 5 || n.Finalidade == 6 || fiscal.PISCOFINSExtinto(n.Emissao)) && it.PIS.CST == "" && it.COFINS.CST == ""
		if !semPISCOFINS {
			if err := contribXML(imp, "PIS", it.PIS); err != nil {
				return nil, "", err
			}
			if err := contribXML(imp, "COFINS", it.COFINS); err != nil {
				return nil, "", err
			}
		}
		if v := it.DIFAL; v != nil {
			if n.Modelo != 55 || n.Destino != 2 || n.ConsumidorFinal != 1 || n.Destinatario == nil || n.Destinatario.IndicadorIE != 9 {
				return nil, "", fmt.Errorf("DIFAL incompatível com destinatário ou operação")
			}
			e := imp.CreateElement("ICMSUFDest")
			baseFCP := v.BaseFCP
			if baseFCP == "" {
				baseFCP = v.Base
			}
			for _, f := range [][2]string{{"vBCUFDest", v.Base}, {"vBCFCPUFDest", baseFCP}, {"pFCPUFDest", v.AliquotaFCP}, {"pICMSUFDest", v.AliquotaDestino}, {"pICMSInter", aliquotaInterXML(v.AliquotaInterestadual)}, {"pICMSInterPart", "100.0000"}, {"vFCPUFDest", v.ValorFCP}, {"vICMSUFDest", v.ValorDestino}, {"vICMSUFRemet", "0.00"}} {
				dinheiro(e, f[0], f[1])
			}
		}
		if it.IBSCBS != nil {
			if err := ibscbsItemXML(imp, it.IBSCBS); err != nil {
				return nil, "", err
			}
		}
		if devolvido := it.IPIDevolvido; devolvido != nil {
			e := det.CreateElement("impostoDevol")
			dinheiro(e, "pDevol", devolvido.Percentual)
			dinheiro(e.CreateElement("IPI"), "vIPIDevol", devolvido.Valor)
		}
		if ref := it.DFeReferenciado; ref != nil {
			e := det.CreateElement("DFeReferenciado")
			tag(e, "chaveAcesso", ref.ChaveAcesso)
			if ref.NItem != 0 {
				numero(e, "nItem", ref.NItem)
			}
		}
	}
	t := n.Totais
	totalEl := inf.CreateElement("total")
	opcional(totalEl, "vProdLiqTot", t.ProdutosLiquidos)
	tot := totalEl.CreateElement("ICMSTot")
	for _, v := range [][2]string{{"vBC", t.BaseICMS}, {"vICMS", t.ICMS}, {"vICMSDeson", t.ICMSDesonerado}, {"vFCP", t.FCP}, {"vBCST", t.BaseST}, {"vST", t.ST}, {"vFCPST", t.FCPST}, {"vFCPSTRet", t.FCPSTRetido}, {"vProd", t.Produtos}, {"vFrete", t.Frete}, {"vSeg", t.Seguro}, {"vDesc", t.Desconto}, {"vII", t.II}, {"vIPI", t.IPI}, {"vIPIDevol", t.IPIDevolvido}, {"vPIS", t.PIS}, {"vCOFINS", t.COFINS}, {"vOutro", t.OutrasDespesas}, {"vNF", t.Nota}} {
		dinheiro(tot, v[0], v[1])
	}
	// Os totais de DIFAL antecedem vFCP no leiaute.
	var destino, fcp decimal.Decimal
	for _, it := range n.Itens {
		if it.DIFAL != nil {
			d, _ := decimal.NewFromString(it.DIFAL.ValorDestino)
			f, _ := decimal.NewFromString(it.DIFAL.ValorFCP)
			destino = destino.Add(d)
			fcp = fcp.Add(f)
		}
	}
	if !destino.IsZero() || !fcp.IsZero() {
		anchor := tot.FindElement("vFCP")
		for _, v := range [][2]string{{"vFCPUFDest", fcp.StringFixed(2)}, {"vICMSUFDest", destino.StringFixed(2)}, {"vICMSUFRemet", "0.00"}} {
			e := etree.NewElement(v[0])
			e.SetText(v[1])
			tot.InsertChildAt(anchor.Index(), e)
		}
	}
	opcional(tot, "vTotTrib", t.Tributos)
	retTribXML(totalEl, t.Retencoes) // entre ICMSTot e ISTot/IBSCBSTot na ordem do XSD
	if t.IBSCBS != nil {
		if err := ibscbsTotalXML(totalEl, t.IBSCBS); err != nil {
			return nil, "", err
		}
	}
	tr := inf.CreateElement("transp")
	numero(tr, "modFrete", n.Transporte.ModalidadeFrete)
	if v := n.Transporte.Transportador; v != nil {
		e := tr.CreateElement("transporta")
		documento(e, v.Documento)
		opcional(e, "xNome", v.Nome)
		opcional(e, "IE", v.IE)
		opcional(e, "xEnder", v.Endereco)
		opcional(e, "xMun", v.Municipio)
		opcional(e, "UF", v.UF)
	}
	transporteExtraXML(tr, n.Transporte)
	if len(n.Pagamentos) == 0 {
		return nil, "", fmt.Errorf("informe pagamento ou meio 90 (sem pagamento)")
	}
	pag := inf.CreateElement("pag")
	for _, v := range n.Pagamentos {
		e := pag.CreateElement("detPag")
		tag(e, "tPag", v.Meio)
		if v.Meio == "99" { // descrição obrigatória no meio «outros» (a venda de canal usa este meio)
			tag(e, "xPag", "Outros")
		}
		dinheiro(e, "vPag", v.Valor)
		if v.Integracao != 0 {
			c := e.CreateElement("card")
			numero(c, "tpIntegra", v.Integracao)
			opcional(c, "CNPJ", br.DocCNPJ(v.CNPJCredenciadora))
			opcional(c, "tBand", v.Bandeira)
			opcional(c, "cAut", v.Autorizacao)
		}
	}
	opcional(pag, "vTroco", t.Troco)
	if n.IndIntermed != nil && *n.IndIntermed == 1 && n.Intermediador != nil {
		e := inf.CreateElement("infIntermed")
		tag(e, "CNPJ", br.DocCNPJ(n.Intermediador.CNPJ))
		tag(e, "idCadIntTran", strings.TrimSpace(n.Intermediador.IDCadastro))
	}
	if len(n.VinculosPagamento) > 0 { // YC: depois de infIntermed e antes de infAdic (X-36)
		g := inf.CreateElement("gPgtoVinc")
		for _, v := range n.VinculosPagamento {
			e := g.CreateElement("gPgto")
			e.CreateAttr("nPag", strconv.Itoa(v.NPag))
			e.CreateAttr("idTransacao", v.IDTransacao)
			tag(e, "tpMeioPgto", v.Meio)
			tag(e, "CNPJReceb", br.DocCNPJ(v.CNPJReceb))
			tag(e, "CNPJBasePSP", strings.ToUpper(strings.TrimSpace(v.CNPJBasePSP)))
		}
	}
	if n.InformacoesAdicionais != "" || n.InformacoesFisco != "" {
		e := inf.CreateElement("infAdic")
		opcional(e, "infAdFisco", n.InformacoesFisco)
		opcional(e, "infCpl", n.InformacoesAdicionais)
	}
	if v := n.Exportacao; v != nil { // ZA: depois de infAdic
		e := inf.CreateElement("exporta")
		tag(e, "UFSaidaPais", v.UFSaida)
		tag(e, "xLocExporta", v.LocalEmbarque)
		opcional(e, "xLocDespacho", v.LocalDespacho)
	}
	if v := n.ResponsavelTecnico; v != nil {
		e := inf.CreateElement("infRespTec")
		tag(e, "CNPJ", br.DocCNPJ(v.CNPJ))
		tag(e, "xContato", v.Contato)
		tag(e, "email", v.Email)
		tag(e, "fone", v.Telefone)
	}
	// Validação estrutural dos números também cobre campos tributários opcionais.
	for _, e := range inf.FindElements(".//*") {
		if len(e.Tag) > 1 && (e.Tag[0] == 'v' || e.Tag[0] == 'p' || e.Tag[0] == 'q') && e.Tag != "verProc" && e.Tag != "placa" && len(e.ChildElements()) == 0 {
			if !decimalXML.MatchString(e.Text()) {
				return nil, "", fmt.Errorf("valor decimal inválido no campo %s", e.Tag)
			}
		}
	}
	b, err := d.WriteToBytes()
	return b, chave, err
}

func icmsXML(p *etree.Element, v fiscal.ICMS, crt int) error {
	if v.Previsto { // NB01/NB02 (NT 2026.008): alternativa de ICMS sem CST/CSOSN, qualquer CRT
		if v.CST != "" || v.CSOSN != "" {
			return fmt.Errorf("o ICMS previsto no pagamento antecipado não leva CST nem CSOSN")
		}
		if !decimalXML.MatchString(v.ValorPrevisto) {
			return fmt.Errorf("valor do ICMS previsto inválido")
		}
		dinheiro(p.CreateElement("ICMS").CreateElement("ICMSPrevistoPagtoAntecip"), "vICMSPrevisto", v.ValorPrevisto)
		return nil
	}
	if (v.CST == "") == (v.CSOSN == "") {
		return fmt.Errorf("informe somente CST ou CSOSN de ICMS")
	}
	simples := crt == 1 || crt == 4
	if simples != (v.CSOSN != "") {
		return fmt.Errorf("CST/CSOSN incompatível com CRT")
	}
	if v.CSOSN == "900" && v.ValorFCP != "" && v.ValorFCP != "0.00" {
		return fmt.Errorf("FCP próprio incompatível com CSOSN 900")
	}
	codigo := v.CST
	nome := "ICMS" + codigo
	if simples {
		codigo = v.CSOSN
		nome = "ICMSSN" + codigo
		switch codigo {
		case "103", "300", "400":
			nome = "ICMSSN102"
		case "203":
			nome = "ICMSSN202"
		}
	} else if codigo == "41" || codigo == "50" {
		nome = "ICMS40"
	}
	switch codigo {
	case "00", "10", "20", "30", "40", "41", "50", "60", "70", "51", "90", "900", "101", "102", "103", "201", "202", "203", "300", "400", "500":
	default:
		return fmt.Errorf("ICMS %s ainda não suportado", codigo)
	}
	e := p.CreateElement("ICMS").CreateElement(nome)
	numero(e, "orig", v.Origem)
	if simples {
		tag(e, "CSOSN", codigo)
	} else {
		tag(e, "CST", codigo)
	}
	// Grupo da substituição tributária, na ordem do leiaute: modBCST, pMVAST, pRedBCST, vBCST, pICMSST, vICMSST.
	st := func() {
		m := v.ModalidadeBCST
		if m == "" {
			m = "4"
		}
		tag(e, "modBCST", m)
		if v.MVA != "" && v.MVA != "0" && v.MVA != "0.00" && v.MVA != "0.0000" {
			tag(e, "pMVAST", v.MVA)
		}
		if v.ReducaoST != "" && v.ReducaoST != "0" && v.ReducaoST != "0.00" && v.ReducaoST != "0.0000" {
			tag(e, "pRedBCST", v.ReducaoST)
		}
		dinheiro(e, "vBCST", v.BaseST)
		dinheiro(e, "pICMSST", v.AliquotaST)
		dinheiro(e, "vICMSST", v.ValorST)
	}
	switch codigo {
	case "00", "10", "20", "70", "51", "90", "900":
		m := v.ModalidadeBC
		if m == "" {
			m = "3"
		}
		tag(e, "modBC", m)
		if codigo == "20" || codigo == "70" || codigo == "51" {
			dinheiro(e, "pRedBC", v.Reducao)
		}
		dinheiro(e, "vBC", v.Base)
		if codigo == "90" || codigo == "900" {
			dinheiro(e, "pRedBC", v.Reducao)
		}
		dinheiro(e, "pICMS", v.Aliquota)
		if codigo == "51" {
			dinheiro(e, "vICMSOp", v.ValorOperacao)
			dinheiro(e, "pDif", v.Diferimento)
			dinheiro(e, "vICMSDif", v.ValorDiferido)
		}
		dinheiro(e, "vICMS", v.Valor)
		if v.ValorFCP != "" && v.ValorFCP != "0.00" {
			if codigo != "00" {
				dinheiro(e, "vBCFCP", v.BaseFCP)
			}
			dinheiro(e, "pFCP", v.AliquotaFCP)
			dinheiro(e, "vFCP", v.ValorFCP)
		}
		if codigo == "10" || codigo == "70" || ((codigo == "90" || codigo == "900") && v.BaseST != "" && v.BaseST != "0.00") {
			st()
		}
		if codigo == "900" {
			dinheiro(e, "pCredSN", v.AliquotaCredito)
			dinheiro(e, "vCredICMSSN", v.Credito)
		}
	case "30", "202", "203":
		st()
	case "201":
		st()
		dinheiro(e, "pCredSN", v.AliquotaCredito)
		dinheiro(e, "vCredICMSSN", v.Credito)
	case "60", "500":
		// Grupo opcional: sem os valores da aquisição, nada de zeros inventados.
		if v.BaseSTRetida != "" || v.ValorSTRetido != "" || v.ValorSubstituto != "" {
			dinheiro(e, "vBCSTRet", v.BaseSTRetida)
			dinheiro(e, "pST", v.AliquotaST)
			dinheiro(e, "vICMSSubstituto", v.ValorSubstituto)
			dinheiro(e, "vICMSSTRet", v.ValorSTRetido)
		}
	case "101":
		dinheiro(e, "pCredSN", v.AliquotaCredito)
		dinheiro(e, "vCredICMSSN", v.Credito)
	}
	return nil
}
func contribXML(p *etree.Element, nome string, v fiscal.Contribuicao) error {
	grupo := ""
	switch v.CST {
	case "01", "02":
		grupo = "Aliq"
	case "04", "05", "06", "07", "08", "09":
		grupo = "NT"
	case "49", "50", "51", "52", "53", "54", "55", "56", "60", "61", "62", "63", "64", "65", "66", "67", "70", "71", "72", "73", "74", "75", "98", "99":
		grupo = "Outr"
	default:
		return fmt.Errorf("CST de %s não suportado: %s", nome, v.CST)
	}
	e := p.CreateElement(nome).CreateElement(nome + grupo)
	tag(e, "CST", v.CST)
	if grupo != "NT" {
		dinheiro(e, "vBC", v.Base)
		dinheiro(e, "p"+nome, v.Aliquota)
		dinheiro(e, "v"+nome, v.Valor)
	}
	return nil
}

func aliquotaInterXML(s string) string {
	d, err := decimal.NewFromString(s)
	if err != nil {
		return s
	}
	return d.StringFixed(2)
}
