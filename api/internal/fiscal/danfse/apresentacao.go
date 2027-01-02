package danfse

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/qr"
	"nitrous/api/internal/platform/texto"
)

// consultaPublica é a base fixa da consulta pública nacional (a mesma em todos os ambientes, como no gerador da Receita).
const consultaPublica = "https://www.nfse.gov.br/ConsultaPublica/?tpc=1&chave="

// URLConsulta é o endereço da consulta pública nacional de uma NFS-e pela chave de acesso.
func URLConsulta(chave string) string { return consultaPublica + url.QueryEscape(chave) }

// Limites da NT 008 v1.02: texto acima disso sai com reticências, para o documento caber em uma página A4.
const (
	maxDescricao = 1300
	maxCompl     = 2000
)

// Mun é um município por nome e UF (o XML da Sefin traz só o código IBGE nos endereços).
type Mun struct{ Nome, UF string }

// Pessoa é o prestador como o banco o conhece: serve só quando o XML não traz o grupo emit (NFS-e do emissor simulado).
type Pessoa struct {
	Nome, Documento, IM, Telefone, Email               string
	Logradouro, Numero, Complemento, Bairro, CMun, CEP string
	Municipio, UF                                      string
}

// Apoio é o que o banco sabe e completa o documento: nunca sobrepõe o que o XML autorizado diz, exceto a situação local
// (cancelada). Campos vazios são ignorados.
type Apoio struct {
	Chave, NumeroNFSe                       string
	ProcessadaEm                            string // ISO, quando o XML não tem dhProc
	Ambiente                                int    // 1 produção, 2 homologação, quando o XML não tem tpAmb
	Simulada                                bool   // emitida pelo emissor simulado: nunca chegou à Sefin
	Cancelada                               bool
	CanceladaEm                             string // já formatada
	Substituida                             bool
	Emitente                                Pessoa
	BC, ISS, Aliquota, TotalRetido, Liquido string         // valores da nota, se o XML não traz infNFSe/valores
	Incidencia                              Mun            // município de incidência do ISS, se o XML não traz xLocIncid
	Municipios                              map[string]Mun // código IBGE → município
	Logo                                    template.URL
	// InfoComplementar substitui o xInfComp da DPS quando o XML não traz nenhum.
	InfoComplementar string
}

// Campo é um par rótulo-valor; Larg é quantas das 4 colunas ele ocupa (0 = 1).
type Campo struct {
	Rotulo, Valor string
	Larg          int
}

// Cls é a classe de largura do campo no grid de 4 colunas.
func (c Campo) Cls() string {
	if c.Larg < 1 || c.Larg > 4 {
		return "s1"
	}
	return "s" + string(rune('0'+c.Larg))
}

// Secao é um bloco com título; Mensagem substitui os campos quando o grupo não existe na nota.
type Secao struct {
	Titulo   string
	Campos   []Campo
	Mensagem string
}

// Documento é o modelo de apresentação do DANFSe: tudo já formatado, sem lógica no template.
type Documento struct {
	Numero        string // número da NFS-e, ou "DPS n" sem NFS-e
	Marca         string // marca d'água: CANCELADA, SUBSTITUÍDA, SEM VALOR FISCAL (homologação) ou vazio
	MarcaClasse   string // cancelada, substituida ou homolog: a cor da marca d água
	AvisoHomolog  string // NT 008: «NFS-e SEM VALIDADE JURÍDICA» quando tpAmb=2
	AvisoSimulada string
	Municipio     string
	Ambiente      string
	Chave         string
	QRURL         string
	QR            template.HTML
	QRMatriz      qr.Matriz // o mesmo QR, para o PDF
	Logo          template.URL
	Acesso        []Campo
	Partes        []Secao
	Servico       []Campo
	Municipal     Secao
	Federal       Secao
	IBSCBS        *Secao
	Totais        []Campo
	InfoCompl     string
	Tributos      string
}

// Gerar lê o XML autorizado e monta o documento. Erro quando o XML não é uma NFS-e (raiz NFSe com infNFSe).
func Gerar(xmlNFSe []byte, ap Apoio) (*Documento, error) {
	var n nfse
	if len(bytes.TrimSpace(xmlNFSe)) == 0 {
		return nil, errors.New("danfse: XML da NFS-e vazio")
	}
	if err := xml.Unmarshal(xmlNFSe, &n); err != nil {
		return nil, fmt.Errorf("danfse: XML da NFS-e ilegível: %w", err)
	}
	if n.XMLName.Local != "NFSe" {
		return nil, errors.New("danfse: o XML não é uma NFS-e")
	}
	return apresentar(n, ap), nil
}

func apresentar(n nfse, ap Apoio) *Documento {
	inf, d := n.Inf, n.Inf.DPS.Inf
	mun := func(cod, nome, uf string) (string, string) {
		if nome != "" && uf != "" {
			return nome, uf
		}
		if m, ok := ap.Municipios[cod]; ok {
			return texto.Primeiro(nome, m.Nome), texto.Primeiro(uf, m.UF)
		}
		return nome, uf
	}
	chave := texto.Primeiro(strings.TrimPrefix(inf.ID, "NFS"), ap.Chave)
	doc := &Documento{Chave: chave, Logo: ap.Logo}

	amb := d.TpAmb
	if amb == 0 {
		amb = ap.Ambiente
	}
	homolog := amb == 2 || ap.Simulada
	cstat := inf.CStat
	switch {
	case ap.Cancelada || cstat == "101":
		cstat = "101"
		doc.Marca, doc.MarcaClasse = "CANCELADA", "cancelada"
	case ap.Substituida || cstat == "102":
		cstat = "102"
		doc.Marca, doc.MarcaClasse = "SUBSTITUÍDA", "substituida"
	case homolog:
		doc.Marca, doc.MarcaClasse = "SEM VALOR FISCAL", "homolog"
	}
	if cstat == "" {
		cstat = "100"
	}
	if homolog {
		doc.AvisoHomolog = "NFS-e SEM VALIDADE JURÍDICA"
	}
	if ap.Simulada {
		doc.AvisoSimulada = "SEM VALIDADE FISCAL: emitida pelo emissor simulado, não chegou à Sefin Nacional."
	}
	if chave != "" {
		doc.QRURL = URLConsulta(chave)
		if m, err := qr.Gerar(doc.QRURL); err == nil {
			doc.QRMatriz = m
			doc.QR = template.HTML(m.SVG(96, "QR Code da consulta pública da NFS-e")) // #nosec G203 — SVG gerado aqui, só com números
		} else {
			// Montagem pura do documento, sem contexto de requisição: fica no teto de scripts/check-registro.teto.json.
			slog.Warn("danfse: QR Code da consulta pública não gerado; a nota sai sem o QR", "erro", err)
		}
	}
	numero := texto.Primeiro(inf.NNFSe, ap.NumeroNFSe)
	if numero == "" {
		doc.Numero = "DPS " + d.NDPS
	} else {
		doc.Numero = numero
	}

	// Cabeçalho e acesso
	emit := inf.Emit
	if emit.XNome == "" && ap.Emitente.Nome != "" {
		e := ap.Emitente
		emit = emitente{CNPJ: e.Documento, IM: e.IM, XNome: e.Nome, Fone: e.Telefone, Email: e.Email,
			EnderNac: endereco{XLgr: e.Logradouro, Nro: e.Numero, XCpl: e.Complemento, XBairro: e.Bairro, CMun: e.CMun, CEP: e.CEP, XMun: e.Municipio, UF: e.UF}}
	}
	emunNome, emunUF := mun(emit.EnderNac.CMun, emit.EnderNac.XMun, emit.EnderNac.UF)
	doc.Municipio = municipioUF(texto.Primeiro(inf.XLocEmi, emunNome), emunUF)
	doc.Ambiente = mapear(mapaAmbiente, inf.AmbGer)
	finalidade := "-"
	switch {
	case d.IBSCBS != nil && d.IBSCBS.FinNFSe != nil:
		finalidade = mapear(mapaFinalidade, *d.IBSCBS.FinNFSe)
	case d.FinNFSe != nil:
		finalidade = mapear(mapaFinalidade, *d.FinNFSe)
	}
	emitidaEm := texto.Primeiro(inf.DhProc, ap.ProcessadaEm)
	doc.Acesso = []Campo{
		{"Chave de acesso da NFS-e", traco(chave), 4},
		{"Número da NFS-e", traco(numero), 1},
		{"Competência da NFS-e", data(d.DCompet), 1},
		{"Data e hora da emissão da NFS-e", dataHora(emitidaEm), 1},
		{"Número da DPS", traco(d.NDPS), 1},
		{"Série da DPS", traco(d.Serie), 1},
		{"Data e hora da emissão da DPS", dataHora(d.DhEmi), 1},
		{"Tipo de emitente", mapear(mapaTipoEmitente, d.TpEmit), 1},
		{"Situação da NFS-e", situacao(cstat, ap.CanceladaEm), 1},
		{"Finalidade da NFS-e", finalidade, 1},
	}

	// Partes
	sn, regSN := "-", "-"
	if d.Prest != nil {
		sn = mapear(mapaOpcaoSN, d.Prest.RegTrib.OpSimpNac)
		regSN = mapear(mapaRegimeApuracao, d.Prest.RegTrib.RegApTribSN)
	}
	doc.Partes = []Secao{
		{Titulo: "Prestador / Fornecedor", Campos: parteCampos(emit.XNome, texto.Primeiro(emit.CNPJ, emit.CPF, emit.NIF), emit.IM, emit.Fone, emit.Email,
			emit.EnderNac.XLgr, emit.EnderNac.Nro, emit.EnderNac.XCpl, emit.EnderNac.XBairro, emit.EnderNac.CMun, emunNome, emunUF, emit.EnderNac.CEP,
			Campo{"Simples Nacional na Data de Competência", sn, 2}, Campo{"Regime de Apuração Tributária pelo SN", regSN, 2})},
		pessoaSecao("Tomador / Adquirente", d.Toma, "TOMADOR/ADQUIRENTE DA OPERAÇÃO NÃO IDENTIFICADO NA NFS-e", mun),
	}
	dest := d.Dest
	if dest == nil && d.IBSCBS != nil {
		dest = d.IBSCBS.Dest
	}
	switch {
	case dest != nil && d.Toma != nil && mesmoDoc(d.Toma, dest):
		doc.Partes = append(doc.Partes, Secao{Titulo: "Destinatário da operação", Mensagem: "O DESTINATÁRIO É O PRÓPRIO TOMADOR/ADQUIRENTE DA OPERAÇÃO"})
	default:
		doc.Partes = append(doc.Partes, pessoaSecao("Destinatário da operação", dest, "DESTINATÁRIO DA OPERAÇÃO NÃO IDENTIFICADO NA NFS-e", mun))
	}
	doc.Partes = append(doc.Partes, pessoaSecao("Intermediário da operação", d.Interm, "INTERMEDIÁRIO DA OPERAÇÃO NÃO IDENTIFICADO NA NFS-e", mun))

	// Serviço
	cs := d.Serv.CServ
	prestNome, prestUF := mun(d.Serv.LocPrest.CLocPrestacao, "", "")
	local := juntar(" / ", texto.Primeiro(inf.XLocPrestacao, prestNome), prestUF, pais(d.Serv.LocPrest.CPaisPrestacao))
	cod := juntar(" / ", codigoTribNacional(cs.CTribNac), cs.CTribMun)
	desc := strings.TrimSpace(cs.XDescServ)
	doc.Servico = []Campo{
		{"Código de tributação nacional / municipal", cod, 1},
		{"Código NBS", traco(nbs(cs.CNBS)), 1},
		{"Local da prestação", local, 2},
		{"Descrição do código de tributação nacional", traco(texto.Primeiro(inf.XTribMun, inf.XTribNac)), 4},
		{"Descrição do serviço", traco(truncar(desc, maxDescricao-3)), 4},
	}

	// No 1.02 o total dos ajustes soma o declarado na DPS e o calculado pela Sefin (NT 008 v1.03.01); no 1.01 segue o vDR.
	deducao := d.Valores.VDR
	if d.Valores.VAju != "" || inf.Valores.VAjusteISS != "" {
		deducao = num.DecOuZero(d.Valores.VAju).Add(num.DecOuZero(inf.Valores.VAjusteISS)).String()
	}

	// Tributação municipal
	tm := d.Valores.Trib.Mun
	incidNome, incidUF := mun(inf.CLocIncid, inf.XLocIncid, "")
	if incidNome == "" {
		incidNome, incidUF = ap.Incidencia.Nome, ap.Incidencia.UF
	}
	bc, iss, aliq, liq, totRet := inf.Valores.VBC, inf.Valores.VISSQN, inf.Valores.PAliqAplic, inf.Valores.VLiq, inf.Valores.VTotalRet
	if bc == "" && iss == "" && liq == "" {
		bc, iss, aliq, liq, totRet = ap.BC, ap.ISS, ap.Aliquota, ap.Liquido, ap.TotalRetido
	}
	doc.Municipal = Secao{Titulo: "Tributação municipal (ISSQN)"}
	if tm == nil {
		doc.Municipal.Mensagem = "TRIBUTAÇÃO MUNICIPAL (ISSQN) - OPERAÇÃO NÃO SUJEITA AO ISSQN"
	} else {
		regEsp := 0
		if d.Prest != nil {
			regEsp = d.Prest.RegTrib.RegEspTrib
		}
		calcBM := texto.Primeiro(inf.Valores.VCalcBM, tm.BM.VRedBCBM)
		opcionais := inf.Valores.TpBM > 0 || !num.DecOuZero(inf.Valores.VCalcBM).IsZero() || !num.DecOuZero(deducao).IsZero() || !num.DecOuZero(d.Valores.Desc.VDescIncond).IsZero()
		beneficio, calcBMs, ded, descInc := "-", "-", "-", "-"
		if opcionais {
			beneficio, calcBMs, ded, descInc = mapear(mapaBeneficio, inf.Valores.TpBM), reaisOuTraco(calcBM), reaisOuTraco(deducao), reaisOuTraco(d.Valores.Desc.VDescIncond)
		}
		doc.Municipal.Campos = []Campo{
			{"Tributação do ISSQN", mapear(mapaTributacaoISSQN, tm.TribISSQN), 2},
			{"Município de incidência do ISSQN", juntar(" / ", incidNome, incidUF, pais(tm.CPaisResult)), 2},
			{"Regime especial de tributação", mapear(mapaRegimeEspecial, regEsp), 2},
			{"Tipo de imunidade", mapear(mapaImunidade, tm.TpImunidade), 2},
			{"Suspensão da exigibilidade do ISSQN", mapear(mapaSuspensao, tm.ExigSusp.TpSusp), 2},
			{"Nº do processo de suspensão", traco(tm.ExigSusp.NProcesso), 2},
			{"Benefício municipal", beneficio, 2},
			{"Cálculo do BM", calcBMs, 2},
			{"Total de deduções/reduções", ded, 1},
			{"Desconto incondicionado", descInc, 1},
			{"Base de cálculo do ISSQN", reaisOuTraco(bc), 1},
			{"Alíquota aplicada", pct(aliq), 1},
			{"Retenção do ISSQN", mapear(mapaRetencaoISS, tm.TpRetISSQN), 2},
			{"ISSQN apurado", reaisOuTraco(iss), 2},
		}
	}

	// Tributação federal
	doc.Federal = Secao{Titulo: "Tributação federal"}
	var irrf, cp, csll, pisD, cofinsD, descRet = "-", "-", "-", "-", "-", "-"
	if f := d.Valores.Trib.Fed; f != nil {
		irrf, cp, csll = reaisOuTraco(f.VRetIRRF), reaisOuTraco(f.VRetCP), reaisOuTraco(f.VRetCSLL)
		if pc := f.PisCofins; pc != nil {
			descRet = mapear(mapaRetPisCofins, pc.TpRetPisCofins)
			if pc.TpRetPisCofins == 1 { // NT 008 §2.4.5: PIS/COFINS retidos zeram os próprios e somam na contribuição social retida
				pisD, cofinsD = reais("0"), reais("0")
				csll = reais(num.DecOuZero(f.VRetCSLL).Add(num.DecOuZero(pc.VPis)).Add(num.DecOuZero(pc.VCofins)).String())
			} else {
				pisD, cofinsD = reaisOuTraco(pc.VPis), reaisOuTraco(pc.VCofins)
			}
		}
	}
	doc.Federal.Campos = []Campo{{"IRRF", irrf, 1}, {"Contribuição previdenciária retida", cp, 1}, {"Contribuições sociais retidas", csll, 1}}
	if exibirPisCofins(d.DCompet) { // NT 008: PIS/COFINS saem do documento para competência a partir de 2027
		doc.Federal.Campos = append(doc.Federal.Campos, Campo{"PIS - débito apuração própria", pisD, 1}, Campo{"COFINS - débito apuração própria", cofinsD, 1},
			Campo{"Descrição contrib. sociais retidas", descRet, 4})
	}

	// IBS/CBS: só quando a Sefin calculou (infNFSe/IBSCBS)
	if g := inf.IBSCBS; g != nil {
		cst, cclass, indOp := "-", "-", "-"
		if d.IBSCBS != nil {
			cst = traco(texto.Primeiro(d.IBSCBS.Valores.CST, d.IBSCBS.Valores.CSTDireto))
			cclass = traco(texto.Primeiro(d.IBSCBS.Valores.CClassTrib, d.IBSCBS.Valores.CClassTribDireto))
			indOp = traco(d.IBSCBS.CIndOp)
		}
		v := g.Valores
		locNome, locUF := mun(g.CLocalidadeIncid, g.XLocalidadeIncid, g.UF)
		excl := num.DecOuZero(d.Valores.Desc.VDescIncond).Add(num.DecOuZero(iss)).Add(num.DecOuZero(texto.Primeiro(inf.Valores.VCalcDR, inf.Valores.VAjusteISS))).Add(num.DecOuZero(texto.Primeiro(v.VCalcReeRepRes, v.VAjusteIBSCBS)))
		if f := d.Valores.Trib.Fed; f != nil && f.PisCofins != nil {
			excl = excl.Add(num.DecOuZero(f.PisCofins.VPis)).Add(num.DecOuZero(f.PisCofins.VCofins))
		}
		doc.IBSCBS = &Secao{Titulo: "Tributação IBS / CBS", Campos: []Campo{
			{"CST / cClassTrib", juntar(" / ", cst, cclass), 2},
			{"Indicador da operação / localidade de incidência", juntar(" / ", indOp, g.CLocalidadeIncid, locNome, locUF), 2},
			{"Exclusões/reduções da BC", reaisOuTraco(excl.String()), 1},
			{"BC IBS/CBS após exclusões", reaisOuTraco(v.VBC), 1},
			{"Redução de alíquota IBS UF / Mun / CBS", juntar(" / ", pct(v.PRedAliqUF), pct(v.PRedAliqMun), pct(v.PRedAliqCBS)), 2},
			{"Alíquota IBS UF / Mun", juntar(" / ", pct(v.PIBSUF), pct(v.PIBSMun)), 1},
			{"Alíquota efetiva IBS Mun", pct(v.PAliqEfetMun), 1},
			{"IBS municipal", reaisOuTraco(g.Tot.VIBSMun), 1},
			{"Alíquota efetiva IBS UF", pct(v.PAliqEfetUF), 1},
			{"IBS estadual", reaisOuTraco(g.Tot.VIBSUF), 1},
			{"Total do IBS", reaisOuTraco(g.Tot.VIBSTot), 1},
			{"Alíquota CBS", pct(v.PCBS), 1},
			{"Alíquota efetiva CBS", pct(v.PAliqEfetCBS), 1},
			{"Total da CBS", reaisOuTraco(g.Tot.VCBS), 1},
		}}
	}

	// Totais
	doc.Totais = []Campo{
		{"Valor do serviço", reais(d.Valores.VServ), 1},
		{"Desconto incondicionado", reaisOuTraco(d.Valores.Desc.VDescIncond), 1},
		{"Desconto condicionado", reaisOuTraco(d.Valores.Desc.VDescCond), 1},
		{"Total das retenções", reaisOuTraco(totRet), 1},
		{"Valor líquido da NFS-e", reais(liq), 1},
	}
	if g := inf.IBSCBS; g != nil {
		soma := num.DecOuZero(g.Tot.VIBSTot).Add(num.DecOuZero(g.Tot.VCBS))
		totIBS := "-"
		if !soma.IsZero() {
			totIBS = reais(soma.String())
		}
		doc.Totais = append(doc.Totais, Campo{"Total IBS + CBS", totIBS, 1}, Campo{"Valor líquido + total IBS/CBS", reaisOuTraco(g.Tot.VTotNF), 1})
	}

	// Informações complementares + totais aproximados de tributos (Lei 12.741)
	doc.Tributos = linhaTributos(d.Valores.Trib.TotTrib)
	base := textoCompl(d, ap)
	doc.InfoCompl = truncarCompl(base, doc.Tributos)
	return doc
}

func situacao(cstat, canceladaEm string) string {
	s := mapear(mapaCStat, cstat)
	if cstat == "101" && canceladaEm != "" {
		return s + " em " + canceladaEm
	}
	return s
}

func parteCampos(nome, doc, im, fone, email, lgr, nro, cpl, bairro, cmun, xmun, uf, cepV string, extra ...Campo) []Campo {
	c := []Campo{
		{"Nome / Nome empresarial", traco(nome), 2},
		{"CNPJ / CPF / NIF", traco(documento(doc)), 1},
		{"Inscrição municipal", traco(im), 1},
		{"Endereço", endereco1(lgr, nro, cpl, bairro), 2},
		{"Município / UF", municipioUF(xmun, uf), 1},
		{"Código IBGE / CEP", ibgeCEP(cmun, cepV), 1},
		{"Telefone", traco(telefone(fone)), 1},
		{"E-mail", traco(email), 3},
	}
	return append(c, extra...)
}

func pessoaSecao(titulo string, p *pessoa, vazio string, mun func(cod, nome, uf string) (string, string)) Secao {
	if p == nil {
		return Secao{Titulo: titulo, Mensagem: vazio}
	}
	var cmun, xmun, uf, cepV string
	if e := p.End.EndNac; e != nil {
		xmun, uf = mun(e.CMun, e.XMun, e.UF)
		cmun, cepV = e.CMun, e.CEP
	}
	return Secao{Titulo: titulo, Campos: parteCampos(p.XNome, texto.Primeiro(p.CNPJ, p.CPF, p.NIF), p.IM, p.Fone, p.Email, p.End.XLgr, p.End.Nro, p.End.XCpl, p.End.XBairro, cmun, xmun, uf, cepV)}
}

func mesmoDoc(a, b *pessoa) bool {
	for _, par := range [][2]string{{a.CNPJ, b.CNPJ}, {a.CPF, b.CPF}, {a.NIF, b.NIF}} {
		if strings.TrimSpace(par[0]) != "" && par[0] == par[1] {
			return true
		}
	}
	return false
}

func pais(cod string) string {
	if cod = strings.ToUpper(strings.TrimSpace(cod)); cod == "" {
		return "BR"
	}
	return cod
}

// exibirPisCofins: a NT 008 tira PIS e COFINS do documento para competência depois de 31/12/2026. Data vazia ou inválida mostra.
func exibirPisCofins(dCompet string) bool {
	t, ok := br.DataISO(dCompet)
	return !ok || !t.After(time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC))
}

func linhaTributos(t totTrib) string {
	const pre = "Totais aproximados dos Tributos cfe. Lei nº 12.741/2012: "
	switch {
	case !num.DecOuZero(t.VFed).IsZero() || !num.DecOuZero(t.VEst).IsZero() || !num.DecOuZero(t.VMun).IsZero():
		return pre + "Federais: " + reais(t.VFed) + "; Estaduais: " + reais(t.VEst) + "; Municipais: " + reais(t.VMun) + ";"
	case !num.DecOuZero(t.PFed).IsZero() || !num.DecOuZero(t.PEst).IsZero() || !num.DecOuZero(t.PMun).IsZero():
		return pre + "Federais: " + pct0(t.PFed) + "; Estaduais: " + pct0(t.PEst) + "; Municipais: " + pct0(t.PMun) + ";"
	case !num.DecOuZero(t.PSN).IsZero():
		return "Percentual aproximado dos tributos (Simples Nacional, Lei nº 12.741/2012): " + pct(t.PSN) + "."
	}
	return pre + "Federais: R$ 0,00; Estaduais: R$ 0,00; Municipais: R$ 0,00;"
}

// pct0 é o percentual que mostra 0,00% em vez de traço (a linha de totais aproximados sempre traz os três).
func pct0(s string) string {
	return br.VirgulaDe(num.DecOuZero(s), 2) + "%"
}

// textoCompl monta as informações complementares na ordem e com os rótulos do gerador da Receita.
func textoCompl(d infDPS, ap Apoio) string {
	s := d.Serv
	insc := texto.Primeiro(s.Obra.InscImobFisc)
	if insc == "" && d.IBSCBS != nil {
		insc = strings.TrimSpace(d.IBSCBS.Imovel.InscImobFisc)
	}
	xinf := texto.Primeiro(s.InfoCompl.XInfComp, ap.InfoComplementar)
	type par struct{ rot, val string }
	var itens []string
	for _, x := range s.InfoCompl.ItensPed {
		if x = strings.TrimSpace(x); x != "" {
			itens = append(itens, x)
		}
	}
	var out []string
	for _, p := range []par{
		{"Inf. Cont.:", xinf}, {"NFS-e Subst.:", d.Subst.ChSubstda}, {"Doc. Ref.:", s.InfoCompl.DocRef},
		{"Cod. Obra:", s.Obra.CObra}, {"Insc. Imob.:", insc}, {"Cod. Evt.:", s.AtvEvento.IDAtvEvt}, {"Doc. Tec.:", s.InfoCompl.IDDocTec},
		{"Núm. Ped.:", s.InfoCompl.XPed}, {"Item Ped.:", strings.Join(itens, ", ")}, {"Inf. A. T. Mun.:", s.InfoCompl.XOutInf},
	} {
		if v := strings.TrimSpace(p.val); v != "" {
			out = append(out, p.rot+" "+v)
		}
	}
	return strings.Join(out, " | ")
}

// truncarCompl aplica a regra da NT 008: texto acima de 1.997 caracteres leva reticências e a linha de totais vem inteira depois.
func truncarCompl(base, tributos string) string {
	if base == "" {
		return tributos
	}
	return truncar(base, maxCompl-3) + " | " + tributos
}
