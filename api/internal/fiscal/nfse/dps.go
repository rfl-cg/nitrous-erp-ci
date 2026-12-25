// Package nfse implementa o Emissor Público Nacional, sem banco ou dependência HTTP/MCP do ERP.
package nfse

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/beevik/etree"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
)

const Namespace = "http://www.sped.fazenda.gov.br/nfse"

// Os dois leiautes em uso (Documentação Atual do portal, 18/12/2026): o 1.01 (NT 004 e 007) é o padrão; o 1.02 (NT 009) é escolhido
// por loja e ambiente, e é o único que a produção restrita lista.
const (
	Versao    = "1.01"
	Versao102 = "1.02"
)
const versaoAplicativo = "Nitrous_1.0"

// TSDateTimeUTC exige fuso numérico, inclusive +00:00 para horários UTC.
const formatoDataHora = "2006-01-02T15:04:05-07:00"

var cnpjRE = regexp.MustCompile(`^[0-9A-Z]{12}[0-9]{2}$`)
var dinheiroRE = regexp.MustCompile(`^(0|[1-9][0-9]{0,14})(\.[0-9]{1,2})?$`)
var percentualRE = regexp.MustCompile(`^(0|[1-9][0-9]?)(\.[0-9]{1,2})?$`)

var chaveRE = regexp.MustCompile(`^[0-9]{6}[0-9A-Z]{14}[0-9]{30}$`)

// chave102RE é o TSChaveNFSe do XSD 1.02: a inscrição começa na posição 10 e o código aleatório (posições 46 a 49) pode ter letras
// (NT 009 §2.17).
var chave102RE = regexp.MustCompile(`^[0-9]{9}[0-9A-Z]{14}[0-9]{22}[0-9A-Z]{4}[0-9]$`)

// chaveValida confere a chave pelo leiaute do documento; o padrão novo vale só para o 1.02.
func chaveValida(chave, leiaute string) bool {
	if leiaute == Versao102 {
		return chave102RE.MatchString(chave)
	}
	return chaveRE.MatchString(chave)
}

var idDPSRE = regexp.MustCompile(`^DPS[0-9]{7}(1[0-9]{14}|2[0-9A-Z]{14})[0-9]{20}$`)

func documento(s string) bool { return br.DigitosExatos(s, 11) || cnpjRE.MatchString(s) }

// versaoDe devolve a versão do leiaute pedida ("" é o padrão 1.01).
func versaoDe(leiaute string) (string, error) {
	switch leiaute {
	case "", Versao:
		return Versao, nil
	case Versao102:
		return Versao102, nil
	}
	return "", fmt.Errorf("leiaute NFS-e não suportado")
}

// Esquema é o nome do XSD do documento («DPS», «NFSe» ou «pedRegEvento») no leiaute pedido.
func Esquema(documento, leiaute string) string {
	if leiaute != Versao102 {
		leiaute = Versao
	}
	return documento + "_v" + leiaute + ".xsd"
}

// LeiauteDoXML lê a versão do atributo «versao» da raiz (NFSe, DPS ou pedRegEvento). Sem ele, ou ilegível, vale o padrão 1.01.
func LeiauteDoXML(b []byte) string {
	dec := xml.NewDecoder(bytes.NewReader(b))
	for {
		tok, err := dec.Token()
		if err != nil {
			return Versao
		}
		if el, ok := tok.(xml.StartElement); ok {
			for _, a := range el.Attr {
				if a.Name.Local == "versao" && a.Value == Versao102 {
					return Versao102
				}
			}
			return Versao
		}
	}
}

// IdDPS segue TSIdDPS: DPS + IBGE(7) + tipo(1) + CPF/CNPJ(14) + série(5) + número(15).
func IdDPS(n fiscal.DPS) (string, error) {
	if !br.DigitosExatos(n.MunicipioEmissao, 7) || !documento(n.Prestador.Documento) || n.Serie < 1 || n.Serie > 89999 || n.Numero < 1 || n.Numero > 999999999999999 {
		return "", fmt.Errorf("DPS exige município IBGE, CPF/CNPJ, série de 1 a 89999 e número de 1 a 999999999999999")
	}
	tp, doc := "2", n.Prestador.Documento
	if len(doc) == 11 {
		tp, doc = "1", "000"+doc
	}
	return fmt.Sprintf("DPS%s%s%s%05d%015d", n.MunicipioEmissao, tp, doc, n.Serie, n.Numero), nil
}

func validar(n fiscal.DPS) error {
	if _, err := IdDPS(n); err != nil {
		return err
	}
	if n.Ambiente != fiscal.Producao && n.Ambiente != fiscal.Homologacao {
		return fmt.Errorf("ambiente NFS-e inválido")
	}
	versao, err := versaoDe(n.Leiaute)
	if err != nil {
		return err
	}
	if n.Emissao.IsZero() || n.Competencia.IsZero() {
		return fmt.Errorf("informe emissão e competência da DPS")
	}
	if g := n.IBSCBS; g != nil {
		// Em produção o grupo só sai com a liberação da loja (rtc-55), na estrutura do pacote XSD de produção.
		if n.Ambiente == fiscal.Producao && !g.LiberadoProducao {
			return fmt.Errorf("IBS/CBS da NFS-e em produção exige a liberação da loja; emissão bloqueada")
		}
		if (g.FinalidadeConsumo != 0 && g.FinalidadeConsumo != 1) || (g.IndicadorDestino != 0 && g.IndicadorDestino != 1) || (g.SemIndicador && versao != Versao102) || (!g.SemIndicador && !br.DigitosExatos(g.IndicadorOperacao, 6)) || !br.DigitosExatos(g.CST, 3) || !br.DigitosExatos(g.Classificacao, 6) || g.TipoEnteGov < 0 || g.TipoEnteGov > 4 {
			return fmt.Errorf("IBS/CBS da NFS-e exige indFinal 0/1, indDest 0/1, cIndOp de 6 dígitos, CST de 3 e cClassTrib de 6")
		}
	}
	r := n.Prestador.Regime
	if r.SimplesNacional < 1 || r.SimplesNacional > 3 || (r.Especial < 0 || (r.Especial > 6 && r.Especial != 9)) {
		return fmt.Errorf("regime tributário NFS-e inválido")
	}
	if (r.SimplesNacional == 3 && (r.Apuracao < 1 || r.Apuracao > 3)) || (r.SimplesNacional != 3 && r.Apuracao != 0) {
		return fmt.Errorf("apuração de tributos deve ser de 1 a 3 somente para ME/EPP do Simples Nacional")
	}
	s := n.Servico
	if !br.DigitosExatos(s.CodigoTributacaoNacional, 6) || (s.CodigoTributacaoMunicipal != "" && !br.DigitosExatos(s.CodigoTributacaoMunicipal, 3)) || (s.NBS != "" && !br.DigitosExatos(s.NBS, 9)) || !br.DigitosExatos(s.MunicipioPrestacao, 7) || strings.TrimSpace(s.Descricao) == "" || utf8.RuneCountInString(s.Descricao) > 2000 {
		return fmt.Errorf("serviço exige cTribNac de 6 dígitos, cTribMun opcional de 3 dígitos, NBS opcional de 9 dígitos, município e descrição de até 2000 caracteres")
	}
	if x := informacoesComplementares(s.InformacoesComplementares); utf8.RuneCountInString(x) > 2000 {
		return fmt.Errorf("informações complementares de até 2000 caracteres")
	} else if (n.Ambiente == fiscal.Producao || versao == Versao102) && strings.ContainsFunc(x, func(r rune) bool { return r > 0xFF }) {
		return fmt.Errorf("informações complementares só aceitam caracteres Latin-1 (letras, números e pontuação comuns) na produção e no leiaute 1.02")
	}
	if n.Tomador != nil && (!documento(n.Tomador.Documento) || strings.TrimSpace(n.Tomador.Nome) == "") {
		return fmt.Errorf("tomador exige CPF/CNPJ e nome")
	}
	i := n.ISSQN
	if i.Tributacao < 1 || i.Tributacao > 4 || i.Tributacao == 3 {
		return fmt.Errorf("tributação do ISSQN inválida ou exportação ainda não suportada")
	}
	if i.Retencao < 1 || i.Retencao > 2 || (i.Retencao == 2 && n.Tomador == nil) {
		return fmt.Errorf("retenção do ISSQN exige tipo 1 (não retido) ou 2 (tomador identificado)")
	}
	if (i.Tributacao == 2) != (i.TipoImunidade != nil) || (i.TipoImunidade != nil && (*i.TipoImunidade < 1 || *i.TipoImunidade > 5)) {
		return fmt.Errorf("imunidade exige tipo de 1 a 5, exclusivamente para operação imune")
	}
	if i.Suspensao != nil && (i.Tributacao != 1 || i.Suspensao.Tipo < 1 || i.Suspensao.Tipo > 2 || strings.TrimSpace(i.Suspensao.Processo) == "") {
		return fmt.Errorf("suspensão do ISSQN exige operação tributável, tipo e número do processo")
	}
	v := n.Valores
	if !dinheiroRE.MatchString(v.Servicos) {
		return fmt.Errorf("valor dos serviços inválido; use decimal com ponto e até duas casas")
	}
	for _, s := range []string{v.DescontoCondicionado, v.DescontoIncondicionado, v.DeducaoReducao, n.Federais.CSLL, n.Federais.IRRF, n.Federais.INSS} {
		if s != "" && !dinheiroRE.MatchString(s) {
			return fmt.Errorf("valor monetário inválido na DPS")
		}
	}
	for _, s := range []string{i.Aliquota, v.PercentualSimples} {
		if s != "" && !percentualRE.MatchString(s) {
			return fmt.Errorf("alíquota inválida na DPS")
		}
	}
	if v.PercentualSimples != "" && r.SimplesNacional != 3 {
		return fmt.Errorf("percentual do Simples exige ME/EPP optante")
	}
	alternativas := 0
	if v.NaoInformarTributos {
		alternativas++
	}
	if v.PercentualSimples != "" {
		alternativas++
	}
	if v.TotaisTributos != nil {
		alternativas++
		for _, s := range []string{v.TotaisTributos.Federal, v.TotaisTributos.Estadual, v.TotaisTributos.Municipal} {
			if !dinheiroRE.MatchString(s) {
				return fmt.Errorf("totais aproximados de tributos inválidos")
			}
		}
	}
	if alternativas != 1 {
		return fmt.Errorf("escolha uma única forma de informar os tributos aproximados")
	}
	if p := n.Federais.PISCOFINS; p != nil {
		if !br.DigitosExatos(p.CST, 2) {
			return fmt.Errorf("CST PIS/COFINS inválido")
		}
		for _, s := range []string{p.Base, p.PIS, p.COFINS} {
			if s != "" && !dinheiroRE.MatchString(s) {
				return fmt.Errorf("valor PIS/COFINS inválido")
			}
		}
		for _, s := range []string{p.AliquotaPIS, p.AliquotaCOFINS} {
			if s != "" && !percentualRE.MatchString(s) {
				return fmt.Errorf("alíquota PIS/COFINS inválida")
			}
		}
		if p.TipoRetencao != nil && (*p.TipoRetencao < 0 || *p.TipoRetencao > 9) {
			return fmt.Errorf("retenção PIS/COFINS inválida")
		}
	}
	if s := n.Substituicao; s != nil {
		if !chaveValida(s.Chave, versao) || !strings.Contains("|01|02|03|04|05|99|", "|"+s.Motivo+"|") || len(s.Motivo) != 2 || (s.Motivo == "99" && utf8.RuneCountInString(strings.TrimSpace(s.Justificativa)) < 15) {
			return fmt.Errorf("substituição exige chave nacional, motivo válido e justificativa de pelo menos 15 caracteres para outros motivos")
		}
	}
	return nil
}

// informacoesComplementares tira as quebras de linha e os espaços repetidos: o XSD de produção usa TSString em xInfComp, que não aceita
// quebra de linha (o de homologação aceita, mas a nota tem de passar nos dois).
func informacoesComplementares(s string) string { return texto.Espacos(s) }

func tag(e *etree.Element, nome, valor string) { e.CreateElement(nome).SetText(valor) }
func opt(e *etree.Element, nome, valor string) {
	if valor != "" {
		tag(e, nome, valor)
	}
}
func num(e *etree.Element, nome string, valor int) { tag(e, nome, strconv.Itoa(valor)) }
func documentoXML(e *etree.Element, doc, sufixo string) {
	nome := "CNPJ"
	if len(doc) == 11 {
		nome = "CPF"
	}
	tag(e, nome+sufixo, doc)
}

// raiz é a raiz no leiaute 1.01; raizVersao, na versão pedida.
func raiz(nome string) *etree.Document { return raizVersao(nome, Versao) }

func raizVersao(nome, versao string) *etree.Document {
	d := etree.NewDocument()
	r := d.CreateElement(nome)
	r.CreateAttr("xmlns", Namespace)
	r.CreateAttr("versao", versao)
	return d
}
func pessoa(e *etree.Element, p fiscal.PessoaNFSe) {
	documentoXML(e, p.Documento, "")
	opt(e, "IM", p.InscricaoMunicipal)
	opt(e, "xNome", p.Nome)
	if a := p.Endereco; a != nil {
		end := e.CreateElement("end")
		nac := end.CreateElement("endNac")
		tag(nac, "cMun", a.CodigoMunicipio)
		tag(nac, "CEP", a.CEP)
		tag(end, "xLgr", a.Logradouro)
		tag(end, "nro", a.Numero)
		opt(end, "xCpl", a.Complemento)
		tag(end, "xBairro", a.Bairro)
	}
	opt(e, "fone", p.Telefone)
	opt(e, "email", p.Email)
}

// GerarDPS gera XML sem assinatura. O cliente assina e valida pelo XSD oficial
// do ambiente antes de qualquer transmissão. XSD não substitui regras municipais.
func GerarDPS(n fiscal.DPS) ([]byte, string, error) {
	if err := validar(n); err != nil {
		return nil, "", err
	}
	id, _ := IdDPS(n)
	versao, _ := versaoDe(n.Leiaute)
	// Três estruturas: a de produção 1.01 (NT 004/007); a da produção restrita 1.01 e a do 1.02 (NT 009), que são quase a mesma.
	v102 := versao == Versao102
	producao101 := n.Ambiente == fiscal.Producao && !v102
	d := raizVersao("DPS", versao)
	inf := d.Root().CreateElement("infDPS")
	inf.CreateAttr("Id", id)
	num(inf, "tpAmb", int(n.Ambiente))
	tag(inf, "dhEmi", n.Emissao.Format(formatoDataHora))
	tag(inf, "verAplic", versaoAplicativo)
	num(inf, "serie", n.Serie)
	tag(inf, "nDPS", strconv.FormatInt(n.Numero, 10))
	tag(inf, "dCompet", n.Competencia.Format("2006-01-02"))
	num(inf, "tpEmit", 1)
	if !producao101 {
		num(inf, "finNFSe", 0)
	}
	tag(inf, "cLocEmi", n.MunicipioEmissao)
	if s := n.Substituicao; s != nil {
		e := inf.CreateElement("subst")
		tag(e, "chSubstda", s.Chave)
		tag(e, "cMotivo", s.Motivo)
		opt(e, "xMotivo", s.Justificativa)
	}
	p := inf.CreateElement("prest")
	pessoa(p, n.Prestador.PessoaNFSe)
	reg := p.CreateElement("regTrib")
	num(reg, "opSimpNac", n.Prestador.Regime.SimplesNacional)
	if n.Prestador.Regime.Apuracao != 0 {
		num(reg, "regApTribSN", n.Prestador.Regime.Apuracao)
	}
	num(reg, "regEspTrib", n.Prestador.Regime.Especial)
	if n.Tomador != nil {
		pessoa(inf.CreateElement("toma"), *n.Tomador)
	}
	if v102 { // obrigatório no 1.02, fora do grupo IBSCBS: 0 = o destinatário é o próprio tomador
		indDest := 0
		if n.IBSCBS != nil {
			indDest = n.IBSCBS.IndicadorDestino
		}
		num(inf, "indDest", indDest)
	}
	serv := inf.CreateElement("serv")
	loc := serv.CreateElement("locPrest")
	tag(loc, "cLocPrestacao", n.Servico.MunicipioPrestacao)
	c := serv.CreateElement("cServ")
	tag(c, "cTribNac", n.Servico.CodigoTributacaoNacional)
	if !v102 || n.Prestador.Regime.SimplesNacional != 2 { // no 1.02 o MEI não informa o código municipal (rejeição E0313)
		opt(c, "cTribMun", n.Servico.CodigoTributacaoMunicipal)
	}
	if !producao101 {
		opt(c, "cNBS", n.Servico.NBS)
	}
	tag(c, "xDescServ", n.Servico.Descricao)
	if producao101 {
		opt(c, "cNBS", n.Servico.NBS)
	}
	if o := n.Servico.Obra; o != nil { // depois de cServ (e de comExt, que não usamos)
		e := serv.CreateElement("obra")
		opt(e, "inscImobFisc", o.InscricaoImobiliaria)
		switch a := o.Endereco; {
		case o.CodigoObra != "":
			tag(e, "cObra", o.CodigoObra)
		case o.CIB != "":
			tag(e, "cCIB", o.CIB)
		case a != nil:
			end := e.CreateElement("end")
			tag(end, "CEP", a.CEP)
			tag(end, "xLgr", a.Logradouro)
			tag(end, "nro", a.Numero)
			opt(end, "xCpl", a.Complemento)
			tag(end, "xBairro", a.Bairro)
		}
	}
	if x := informacoesComplementares(n.Servico.InformacoesComplementares); x != "" { // infoCompl vem depois de cServ, de obra e de atvEvento (que não usamos)
		tag(serv.CreateElement("infoCompl"), "xInfComp", x)
	}
	v := inf.CreateElement("valores")
	tag(v.CreateElement("vServPrest"), "vServ", n.Valores.Servicos)
	if n.Valores.DescontoIncondicionado != "" || n.Valores.DescontoCondicionado != "" {
		e := v.CreateElement("vDescCondIncond")
		opt(e, "vDescIncond", n.Valores.DescontoIncondicionado)
		opt(e, "vDescCond", n.Valores.DescontoCondicionado)
	}
	if n.Valores.DeducaoReducao != "" {
		grupo, campo := "vDedRed", "vDR"
		if !producao101 {
			grupo, campo = "vAjusteBC", "vAjusteBCISSQN"
		}
		tag(v.CreateElement(grupo), campo, n.Valores.DeducaoReducao)
	}
	trib := v.CreateElement("trib")
	mun := trib.CreateElement("tribMun")
	num(mun, "tribISSQN", n.ISSQN.Tributacao)
	if n.ISSQN.TipoImunidade != nil {
		num(mun, "tpImunidade", *n.ISSQN.TipoImunidade)
	}
	if s := n.ISSQN.Suspensao; s != nil {
		e := mun.CreateElement("exigSusp")
		num(e, "tpSusp", s.Tipo)
		tag(e, "nProcesso", s.Processo)
	}
	num(mun, "tpRetISSQN", n.ISSQN.Retencao)
	opt(mun, "pAliq", n.ISSQN.Aliquota)
	f := n.Federais
	if f.PISCOFINS != nil || f.INSS != "" || f.IRRF != "" || f.CSLL != "" {
		e := trib.CreateElement("tribFed")
		if p := f.PISCOFINS; p != nil {
			pc := e.CreateElement("piscofins")
			tag(pc, "CST", p.CST)
			opt(pc, "vBCPisCofins", p.Base)
			opt(pc, "pAliqPis", p.AliquotaPIS)
			opt(pc, "pAliqCofins", p.AliquotaCOFINS)
			opt(pc, "vPis", p.PIS)
			opt(pc, "vCofins", p.COFINS)
			if p.TipoRetencao != nil {
				num(pc, "tpRetPisCofins", *p.TipoRetencao)
			}
		}
		opt(e, "vRetCP", f.INSS)
		opt(e, "vRetIRRF", f.IRRF)
		opt(e, "vRetCSLL", f.CSLL)
	}
	tot := trib.CreateElement("totTrib")
	switch {
	case n.Valores.NaoInformarTributos:
		num(tot, "indTotTrib", 0)
	case n.Valores.PercentualSimples != "":
		tag(tot, "pTotTribSN", n.Valores.PercentualSimples)
	case n.Valores.TotaisTributos != nil:
		e := tot.CreateElement("vTotTrib")
		t := n.Valores.TotaisTributos
		tag(e, "vTotTribFed", t.Federal)
		tag(e, "vTotTribEst", t.Estadual)
		tag(e, "vTotTribMun", t.Municipal)
	}
	if g := n.IBSCBS; g != nil {
		// infDPS/IBSCBS (TCRTCInfoIBSCBS): só a classificação; os valores de IBS e CBS são calculados e devolvidos pela Sefin.
		// Os dois pacotes v1.01 diferem: no de produção (09/02/2026, NT 004/007) o finNFSe fica dentro do grupo e o CST e o
		// cClassTrib dentro de valores/trib/gIBSCBS; no de produção restrita o finNFSe vem no infDPS e eles direto em trib. No 1.02
		// vale a segunda forma, com o indDest também no infDPS.
		e := inf.CreateElement("IBSCBS")
		if producao101 {
			num(e, "finNFSe", 0) // NFS-e regular
		}
		num(e, "indFinal", g.FinalidadeConsumo)
		if !g.SemIndicador {
			tag(e, "cIndOp", g.IndicadorOperacao)
		}
		if g.TipoEnteGov != 0 {
			num(e, "tpEnteGov", g.TipoEnteGov)
		}
		if !v102 {
			num(e, "indDest", g.IndicadorDestino)
		}
		t := e.CreateElement("valores").CreateElement("trib")
		if producao101 {
			t = t.CreateElement("gIBSCBS")
		}
		tag(t, "CST", g.CST)
		tag(t, "cClassTrib", g.Classificacao)
	}
	b, err := d.WriteToBytes()
	return b, id, err
}

func GerarCancelamento(amb fiscal.Ambiente, ev fiscal.CancelamentoNFSe) ([]byte, string, error) {
	if amb != fiscal.Producao && amb != fiscal.Homologacao {
		return nil, "", fmt.Errorf("ambiente NFS-e inválido")
	}
	if !chaveValida(ev.Chave, ev.Leiaute) || !documento(ev.DocumentoAutor) || ev.Data.IsZero() || (ev.Motivo != 1 && ev.Motivo != 2 && ev.Motivo != 9) || utf8.RuneCountInString(strings.TrimSpace(ev.Justificativa)) < 15 || utf8.RuneCountInString(ev.Justificativa) > 255 {
		return nil, "", fmt.Errorf("cancelamento exige chave nacional, autor, data, motivo 1/2/9 e justificativa de 15 a 255 caracteres")
	}
	versao, err := versaoDe(ev.Leiaute)
	if err != nil {
		return nil, "", err
	}
	// O pedido não possui nSeqEvento; a sequência 001 é acrescentada pela Sefin
	// no Id do evento de retorno, não no identificador PRE de 59 posições.
	id := "PRE" + ev.Chave + "101101" // XSD vigente: 59 caracteres (sem sequência adicional).
	d := raizVersao("pedRegEvento", versao)
	inf := d.Root().CreateElement("infPedReg")
	inf.CreateAttr("Id", id)
	num(inf, "tpAmb", int(amb))
	tag(inf, "verAplic", versaoAplicativo)
	tag(inf, "dhEvento", ev.Data.Format(formatoDataHora))
	documentoXML(inf, ev.DocumentoAutor, "Autor")
	tag(inf, "chNFSe", ev.Chave)
	e := inf.CreateElement("e101101")
	tag(e, "xDesc", "Cancelamento de NFS-e")
	num(e, "cMotivo", ev.Motivo)
	tag(e, "xMotivo", ev.Justificativa)
	b, err := d.WriteToBytes()
	return b, id, err
}
