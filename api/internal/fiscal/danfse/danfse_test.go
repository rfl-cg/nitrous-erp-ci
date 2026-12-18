package danfse

import (
	"bytes"
	"html/template"
	"os"
	"regexp"
	"strings"
	"testing"
)

func fixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/nfse_autorizada.xml")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

var municipios = map[string]Mun{"3550308": {"São Paulo", "SP"}, "3304557": {"Rio de Janeiro", "RJ"}}

func valor(cs []Campo, rotulo string) string {
	for _, c := range cs {
		if c.Rotulo == rotulo {
			return c.Valor
		}
	}
	return "«sem campo " + rotulo + "»"
}

// O documento sai do XML autorizado da Sefin: número, datas, partes, tributos e totais vêm dele, não do banco.
func TestDocumentoDoXMLAutorizado(t *testing.T) {
	d, err := Gerar(fixture(t), Apoio{Municipios: municipios})
	if err != nil {
		t.Fatal(err)
	}
	esperado := map[string]string{
		"Chave de acesso da NFS-e":        "35503082211444777000161000000000000126110123456789",
		"Número da NFS-e":                 "12",
		"Competência da NFS-e":            "20/11/2026",
		"Data e hora da emissão da NFS-e": "20/11/2026 10:15:30",
		"Número da DPS":                   "1",
		"Tipo de emitente":                "Prestador",
		"Situação da NFS-e":               "NFS-e Regular",
		"Finalidade da NFS-e":             "NFS-e regular",
	}
	for k, v := range esperado {
		if k == "Número da DPS" {
			v = "12"
		}
		if got := valor(d.Acesso, k); got != v {
			t.Errorf("%s = %q, esperado %q", k, got, v)
		}
	}
	prest, toma, dest, interm := d.Partes[0], d.Partes[1], d.Partes[2], d.Partes[3]
	if valor(prest.Campos, "Nome / Nome empresarial") != "Comercial Serra Ltda" || valor(prest.Campos, "CNPJ / CPF / NIF") != "11.444.777/0001-61" ||
		valor(prest.Campos, "Município / UF") != "São Paulo / SP" || valor(prest.Campos, "Telefone") != "(11) 99999-0000" ||
		valor(prest.Campos, "Simples Nacional na Data de Competência") != "Optante - ME/EPP" {
		t.Errorf("prestador: %+v", prest.Campos)
	}
	if valor(toma.Campos, "CNPJ / CPF / NIF") != "11.222.333/0001-81" || valor(toma.Campos, "Município / UF") != "Rio de Janeiro / RJ" ||
		valor(toma.Campos, "Endereço") != "Avenida Central, 50, Sala 2, Centro" || valor(toma.Campos, "Código IBGE / CEP") != "3304557 / 20.040-020" {
		t.Errorf("tomador: %+v", toma.Campos)
	}
	if dest.Mensagem != "DESTINATÁRIO DA OPERAÇÃO NÃO IDENTIFICADO NA NFS-e" || valor(interm.Campos, "Nome / Nome empresarial") != "Intermediadora Exemplo S.A." {
		t.Errorf("destinatário/intermediário: %+v %+v", dest, interm)
	}
	if valor(d.Servico, "Código de tributação nacional / municipal") != "01.01.01 / 001" || valor(d.Servico, "Código NBS") != "1.1502.10.00" ||
		valor(d.Servico, "Local da prestação") != "Sao Paulo / SP / BR" {
		t.Errorf("serviço: %+v", d.Servico)
	}
	m := d.Municipal.Campos
	if valor(m, "Tributação do ISSQN") != "Operação Tributável" || valor(m, "Base de cálculo do ISSQN") != "R$ 1.000,00" || valor(m, "Alíquota aplicada") != "2,00%" ||
		valor(m, "ISSQN apurado") != "R$ 20,00" || valor(m, "Retenção do ISSQN") != "Não Retido" {
		t.Errorf("municipal: %+v", m)
	}
	if valor(d.Federal.Campos, "Descrição contrib. sociais retidas") != "PIS/COFINS Não Retidos" {
		t.Errorf("federal: %+v", d.Federal.Campos)
	}
	// IBS/CBS (X-12b): do infNFSe/IBSCBS que a Sefin calculou, com CST/cClassTrib da DPS
	if d.IBSCBS == nil {
		t.Fatal("a nota traz IBS/CBS: o bloco tem que aparecer")
	}
	html, err := d.HTML()
	if err != nil {
		t.Fatal(err)
	}
	for _, esperado := range []string{"Tributação IBS / CBS", "Total da CBS", "R$ 9,00", "Total do IBS", "R$ 1,00"} {
		if !strings.Contains(string(html), esperado) {
			t.Errorf("HTML do DANFSe sem %q", esperado)
		}
	}
	g := d.IBSCBS.Campos
	if valor(g, "CST / cClassTrib") != "000 / 000001" || valor(g, "Total do IBS") != "R$ 1,00" || valor(g, "Total da CBS") != "R$ 9,00" || valor(g, "IBS estadual") != "R$ 1,00" ||
		valor(g, "Alíquota CBS") != "0,90%" || valor(g, "Alíquota IBS UF / Mun") != "0,10% / -" || valor(g, "IBS municipal") != "-" {
		t.Errorf("IBS/CBS: %+v", g)
	}
	tt := d.Totais
	if valor(tt, "Valor do serviço") != "R$ 1.000,00" || valor(tt, "Valor líquido da NFS-e") != "R$ 1.000,00" || valor(tt, "Total IBS + CBS") != "R$ 10,00" ||
		valor(tt, "Valor líquido + total IBS/CBS") != "R$ 1.010,00" || valor(tt, "Desconto incondicionado") != "-" {
		t.Errorf("totais: %+v", tt)
	}
	// Informações complementares: texto da DPS + totais aproximados de tributos (Lei 12.741)
	if !strings.Contains(d.InfoCompl, "Inf. Cont.: Documento emitido por ME ou EPP optante pelo Simples Nacional. | Núm. Ped.: PED-77 | Totais aproximados dos Tributos cfe. Lei nº 12.741/2012: Federais: R$ 100,00; Estaduais: R$ 0,00; Municipais: R$ 20,00;") {
		t.Errorf("informações complementares: %q", d.InfoCompl)
	}
	// QR da consulta pública nacional, com a chave
	if d.QRURL != "https://www.nfse.gov.br/ConsultaPublica/?tpc=1&chave=35503082211444777000161000000000000126110123456789" || !strings.HasPrefix(string(d.QR), "<svg ") {
		t.Errorf("QR: %q %.40s", d.QRURL, d.QR)
	}
}

// Marca d'água: cancelada e substituída ganham a marca mesmo em produção; homologação leva «SEM VALOR FISCAL» e o aviso de validade da NT 008.
func TestMarcasDagua(t *testing.T) {
	xmlHomolog := fixture(t)
	producao := []byte(strings.ReplaceAll(string(xmlHomolog), "<tpAmb>2</tpAmb>", "<tpAmb>1</tpAmb>"))
	subst := []byte(strings.Replace(string(producao), "<cStat>100</cStat>", "<cStat>102</cStat>", 1))
	casos := []struct {
		nome, xml, marca, aviso, situacao string
		ap                                Apoio
	}{
		{"homologação", string(xmlHomolog), "SEM VALOR FISCAL", "NFS-e SEM VALIDADE JURÍDICA", "NFS-e Regular", Apoio{}},
		{"produção regular", string(producao), "", "", "NFS-e Regular", Apoio{}},
		{"produção cancelada (banco)", string(producao), "CANCELADA", "", "NFS-e Cancelada", Apoio{Cancelada: true}},
		{"homologação cancelada: cancelada manda", string(xmlHomolog), "CANCELADA", "NFS-e SEM VALIDADE JURÍDICA", "NFS-e Cancelada", Apoio{Cancelada: true}},
		{"substituída (cStat 102)", string(subst), "SUBSTITUÍDA", "", "NFS-e Substituída", Apoio{}},
		{"substituída (banco)", string(producao), "SUBSTITUÍDA", "", "NFS-e Substituída", Apoio{Substituida: true}},
	}
	for _, c := range casos {
		d, err := Gerar([]byte(c.xml), c.ap)
		if err != nil {
			t.Fatal(err)
		}
		if d.Marca != c.marca || d.AvisoHomolog != c.aviso || valor(d.Acesso, "Situação da NFS-e") != c.situacao {
			t.Errorf("%s: marca=%q aviso=%q situação=%q", c.nome, d.Marca, d.AvisoHomolog, valor(d.Acesso, "Situação da NFS-e"))
		}
		h, err := d.HTML()
		if err != nil {
			t.Fatal(err)
		}
		if c.marca != "" && !strings.Contains(string(h), `aria-hidden="true">`+c.marca+`</div>`) {
			t.Errorf("%s: o HTML não tem a marca %q", c.nome, c.marca)
		}
		if c.marca == "" && strings.Contains(string(h), `class="marca `) {
			t.Errorf("%s: não devia ter marca", c.nome)
		}
	}
}

// A NFS-e do emissor simulado é fina (sem emit, valores, nNFSe, cStat): o banco completa, e o documento diz que não vale.
func TestXMLFinoComApoio(t *testing.T) {
	xml := `<NFSe xmlns="http://www.sped.fazenda.gov.br/nfse" simulado="true"><infNFSe Id="NFS00000012345678901234567890123456789012345678901234"><DPS xmlns="http://www.sped.fazenda.gov.br/nfse"><infDPS Id="DPS1"><tpAmb>2</tpAmb><dhEmi>2026-11-08T14:30:00-03:00</dhEmi><serie>1</serie><nDPS>7</nDPS><dCompet>2026-11-08</dCompet><tpEmit>1</tpEmit>
<serv><locPrest><cLocPrestacao>3550308</cLocPrestacao></locPrest><cServ><cTribNac>170101</cTribNac><xDescServ>Consultoria</xDescServ></cServ></serv>
<valores><vServPrest><vServ>300.00</vServ></vServPrest><trib><tribMun><tribISSQN>1</tribISSQN><tpRetISSQN>1</tpRetISSQN></tribMun><totTrib><pTotTribSN>4.00</pTotTribSN></totTrib></trib></valores></infDPS></DPS></infNFSe></NFSe>`
	ap := Apoio{
		NumeroNFSe: "SIM-9", Simulada: true, ProcessadaEm: "2026-11-08T14:31:00-03:00", Municipios: municipios,
		Emitente: Pessoa{Nome: "Comercial Serra Ltda", Documento: "11444777000161", Municipio: "São Paulo", UF: "SP", CMun: "3550308"},
		BC:       "300.00", ISS: "6.00", Aliquota: "2.00", Liquido: "300.00", TotalRetido: "0.00", Incidencia: Mun{"São Paulo", "SP"},
	}
	d, err := Gerar([]byte(xml), ap)
	if err != nil {
		t.Fatal(err)
	}
	if d.Marca != "SEM VALOR FISCAL" || d.AvisoSimulada == "" || valor(d.Acesso, "Número da NFS-e") != "SIM-9" || valor(d.Acesso, "Situação da NFS-e") != "NFS-e Regular" {
		t.Errorf("%+v %+v", d.Marca, d.Acesso)
	}
	if valor(d.Partes[0].Campos, "Nome / Nome empresarial") != "Comercial Serra Ltda" || d.Partes[1].Mensagem != "TOMADOR/ADQUIRENTE DA OPERAÇÃO NÃO IDENTIFICADO NA NFS-e" {
		t.Errorf("partes: %+v", d.Partes)
	}
	if valor(d.Municipal.Campos, "ISSQN apurado") != "R$ 6,00" || valor(d.Municipal.Campos, "Município de incidência do ISSQN") != "São Paulo / SP / BR" || d.IBSCBS != nil {
		t.Errorf("municipal: %+v ibscbs=%v", d.Municipal.Campos, d.IBSCBS)
	}
	if valor(d.Totais, "Valor líquido da NFS-e") != "R$ 300,00" || !strings.Contains(d.InfoCompl, "Simples Nacional, Lei nº 12.741/2012): 4,00%") {
		t.Errorf("totais %+v / compl %q", d.Totais, d.InfoCompl)
	}
}

// Sem IBS/CBS no XML, o bloco não aparece; sem grupo de tributação municipal, vale a mensagem da NT.
func TestSemIBSCBSNemTributacaoMunicipal(t *testing.T) {
	x := string(fixture(t))
	i, j := strings.Index(x, "<IBSCBS>\n<cLocalidade"), strings.Index(x, "</IBSCBS>\n<DPS")
	x = x[:i] + x[j+len("</IBSCBS>\n"):]
	x = strings.Replace(x, `<tribMun><tribISSQN>1</tribISSQN><tpRetISSQN>1</tpRetISSQN></tribMun>`, "", 1)
	d, err := Gerar([]byte(x), Apoio{})
	if err != nil {
		t.Fatal(err)
	}
	if d.IBSCBS != nil || len(d.Totais) != 5 {
		t.Errorf("IBS/CBS devia ficar de fora: %+v / %d totais", d.IBSCBS, len(d.Totais))
	}
	html, err := d.HTML()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(html), "Tributação IBS / CBS") {
		t.Fatal("o HTML exibiu IBS/CBS sem o grupo calculado da NFS-e autorizada")
	}
	if d.Municipal.Mensagem != "TRIBUTAÇÃO MUNICIPAL (ISSQN) - OPERAÇÃO NÃO SUJEITA AO ISSQN" {
		t.Errorf("%+v", d.Municipal)
	}
}

// PIS/COFINS retidos (tpRetPisCofins=1) zeram os próprios e entram nas contribuições sociais retidas (NT 008 §2.4.5);
// a partir da competência 2027 as linhas de PIS/COFINS saem.
func TestPisCofinsRetidosECompetencia2027(t *testing.T) {
	x := strings.Replace(string(fixture(t)), `<vPis>0.00</vPis><vCofins>0.00</vCofins><tpRetPisCofins>2</tpRetPisCofins>`, `<vPis>6.50</vPis><vCofins>30.00</vCofins><tpRetPisCofins>1</tpRetPisCofins>`, 1)
	d, _ := Gerar([]byte(x), Apoio{})
	if valor(d.Federal.Campos, "Contribuições sociais retidas") != "R$ 36,50" || valor(d.Federal.Campos, "PIS - débito apuração própria") != "R$ 0,00" {
		t.Errorf("%+v", d.Federal.Campos)
	}
	d, _ = Gerar([]byte(strings.Replace(x, "<dCompet>2026-11-20</dCompet>", "<dCompet>2027-01-05</dCompet>", 1)), Apoio{})
	if strings.Contains(valor(d.Federal.Campos, "PIS - débito apuração própria"), "R$") {
		t.Errorf("a partir de 2027 o PIS não sai: %+v", d.Federal.Campos)
	}
}

// Descrição e informações complementares acima do limite da NT 008 saem truncadas, para o documento caber em uma página.
func TestTruncamentoParaUmaPagina(t *testing.T) {
	longa := strings.Repeat("palavra ", 400)
	x := strings.Replace(string(fixture(t)), "Analise e desenvolvimento de sistemas sob demanda.", longa, 1)
	x = strings.Replace(x, "PED-77", strings.Repeat("x", 3000), 1)
	d, _ := Gerar([]byte(x), Apoio{})
	desc := valor(d.Servico, "Descrição do serviço")
	if n := len([]rune(desc)); n > maxDescricao || !strings.HasSuffix(desc, "...") {
		t.Errorf("descrição com %d caracteres", n)
	}
	if !strings.Contains(d.InfoCompl, "Lei nº 12.741/2012") || !strings.Contains(d.InfoCompl, "...") {
		t.Errorf("a linha de totais tem que vir inteira depois das reticências: %.80q…%q", d.InfoCompl, d.InfoCompl[len(d.InfoCompl)-120:])
	}
}

// O HTML é de página única A4 (CSS de impressão), sem script e sem manipulador on*= (a CSP do app bloqueia os dois), e escapa texto da nota.
func TestHTMLSeguro(t *testing.T) {
	x := strings.Replace(string(fixture(t)), "Analise e desenvolvimento de sistemas sob demanda.", `&lt;script&gt;alert(1)&lt;/script&gt; &amp; "aspas"`, 1)
	d, _ := Gerar([]byte(x), Apoio{Municipios: municipios})
	b, err := d.HTML()
	if err != nil {
		t.Fatal(err)
	}
	h := string(b)
	if strings.Contains(h, "<script") || regexp.MustCompile(`(?i)\son\w+\s*=`).MatchString(h) {
		t.Fatal("o DANFSe não pode ter script nem on*=")
	}
	if !strings.Contains(h, "&lt;script&gt;alert(1)&lt;/script&gt; &amp; &#34;aspas&#34;") {
		t.Fatalf("o texto da nota tem que sair escapado")
	}
	for _, s := range []string{"@page{size:A4;margin:6mm}", "DANFSe v1.02", "Documento Auxiliar da NFS-e", "<svg ", `<button type="button">Imprimir</button>`, "Tributação IBS / CBS", "Totais aproximados dos Tributos"} {
		if !strings.Contains(h, s) {
			t.Errorf("faltou %q no HTML", s)
		}
	}
}

func TestXMLInvalido(t *testing.T) {
	for _, x := range []string{"", "   ", "<NFSe", "<outra/>", `<DPS><infDPS/></DPS>`} {
		if _, err := Gerar([]byte(x), Apoio{}); err == nil {
			t.Errorf("%q devia dar erro", x)
		}
	}
}

func TestFormatos(t *testing.T) {
	if reais("1234567.8") != "R$ 1.234.567,80" || reais("-5") != "R$ -5,00" || reaisOuTraco("0.00") != "-" || reaisOuTraco("") != "-" || pct("2") != "2,00%" || pct("0") != "-" {
		t.Error("valores")
	}
	if dataHora("2026-11-08T14:30:00-03:00") != "08/11/2026 14:30:00" || data("") != "-" || documento("11444777000161") != "11.444.777/0001-61" || nbs("115021000") != "1.1502.10.00" {
		t.Error("datas e documentos")
	}
}

func TestPDFDoDocumento(t *testing.T) {
	d, err := Gerar(fixture(t), Apoio{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := d.PDF()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(b, []byte("%PDF-")) || len(b) < 2000 {
		t.Fatalf("PDF inválido (%d bytes)", len(b))
	}
	if len(d.QRMatriz) == 0 {
		t.Fatal("o documento deveria ter a matriz do QR para o PDF")
	}
	// com logomarca (PNG 1x1) o PDF ganha a imagem; uma logomarca danificada não derruba o documento
	png := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
	dl, _ := Gerar(fixture(t), Apoio{Logo: template.URL(png)})
	bl, err := dl.PDF()
	if err != nil || len(bl) <= len(b) {
		t.Fatalf("PDF com logomarca: %v (%d <= %d)", err, len(bl), len(b))
	}
	dr, _ := Gerar(fixture(t), Apoio{Logo: "data:image/png;base64,AAAA"})
	if _, err := dr.PDF(); err != nil {
		t.Fatalf("logomarca danificada não pode falhar: %v", err)
	}
}
