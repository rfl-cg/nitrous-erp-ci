package app_test

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// xmlNFSeTeste monta uma NFS-e autorizada (padrão nacional, sem assinatura) com dados fictícios. A chave segue o formato do Id (50 posições).
func xmlNFSeTeste(prestDoc, prestNome, tomaDoc, tomaNome string, nNFSe, nDPS int, ambiente int, vServ string) []byte {
	chave := fmt.Sprintf("355030%s%030d", prestDoc, nNFSe)
	tag := "CNPJ"
	if len(tomaDoc) == 11 {
		tag = "CPF"
	}
	return []byte(fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<NFSe xmlns="http://www.sped.fazenda.gov.br/nfse" versao="1.01"><infNFSe Id="NFS%s">
<xLocEmi>Sao Paulo</xLocEmi><nNFSe>%d</nNFSe><cLocIncid>3550308</cLocIncid><xLocIncid>Sao Paulo</xLocIncid><ambGer>%d</ambGer><cStat>100</cStat><dhProc>2026-11-20T10:15:30-03:00</dhProc>
<emit><CNPJ>%s</CNPJ><IM>123456</IM><xNome>%s</xNome><enderNac><xLgr>Rua das Flores</xLgr><nro>100</nro><xBairro>Centro</xBairro><cMun>3550308</cMun><UF>SP</UF><CEP>01001000</CEP></enderNac><email>fiscal@nitrous.test</email></emit>
<valores><vBC>%s</vBC><pAliqAplic>2.00</pAliqAplic><vISSQN>20.00</vISSQN><vTotalRet>0.00</vTotalRet><vLiq>%s</vLiq></valores>
<DPS versao="1.01"><infDPS Id="DPS%d"><tpAmb>%d</tpAmb><dhEmi>2026-11-20T10:15:00-03:00</dhEmi><serie>1</serie><nDPS>%d</nDPS><dCompet>2026-11-20</dCompet><tpEmit>1</tpEmit><cLocEmi>3550308</cLocEmi>
<prest><CNPJ>%s</CNPJ></prest>
<toma><%s>%s</%s><xNome>%s</xNome><end><endNac><cMun>3550308</cMun><CEP>01001000</CEP></endNac><xLgr>Avenida Central</xLgr><nro>50</nro><xBairro>Centro</xBairro></end><email>compras@nitrous.test</email></toma>
<serv><locPrest><cLocPrestacao>3550308</cLocPrestacao></locPrest><cServ><cTribNac>010101</cTribNac><xDescServ>Manutencao de sistemas sob demanda.</xDescServ></cServ></serv>
<valores><vServPrest><vServ>%s</vServ></vServPrest><trib><tribMun><tribISSQN>1</tribISSQN><tpRetISSQN>1</tpRetISSQN></tribMun></trib></valores>
</infDPS></DPS></infNFSe></NFSe>`, chave, nNFSe, ambiente, prestDoc, prestNome, vServ, vServ, nDPS, ambiente, nDPS, prestDoc, tag, tomaDoc, tag, tomaNome, vServ))
}

func zipDe(t *testing.T, arqs ...arquivoXML) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, a := range arqs {
		f, err := w.Create(a.nome)
		if err != nil {
			t.Fatal(err)
		}
		f.Write(a.dados)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func detalhes(t *testing.T, r resp) []map[string]any {
	t.Helper()
	var out struct{ Detalhes []map[string]any }
	r.JSON(&out)
	return out.Detalhes
}

func TestNFSeImportarXML(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Importar")
	x := montarNFSe(t, c)
	r := c.do("POST", "/v1/fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": "Consultoria Beta", "razao_social": "Beta Consultoria Ltda", "documento": "22333444000181"})
	expect(t, r, 201)
	forn := r.M()["id"].(string)

	tomada := xmlNFSeTeste("22333444000181", "Beta Consultoria Ltda", cnpjLoja, "Mercado Fiscal Ltda", 501, 7, 1, "300.00")
	emitida := xmlNFSeTeste(cnpjLoja, "Mercado Fiscal Ltda", "11444777000161", "Comercial Serra Ltda", 502, 40, 1, "1000.00")
	alheia := xmlNFSeTeste("22333444000181", "Beta Consultoria Ltda", "99888777000166", "Outra Empresa Ltda", 503, 8, 1, "50.00")

	// Vários arquivos de uma vez: cada um com o seu resultado
	r = c.uploadXMLs("/v1/fiscal/nfse/importar-xml", []arquivoXML{{"tomada.xml", tomada}, {"emitida.xml", emitida}, {"alheia.xml", alheia}, {"lixo.xml", []byte("nada")}, {"nota.txt", []byte("x")}})
	expect(t, r, 200)
	m := r.M()
	if m["arquivos"].(float64) != 5 || m["importadas"].(float64) != 2 || m["erros"].(float64) != 3 || m["duplicadas"].(float64) != 0 {
		t.Fatalf("resultado: %s", r.Body)
	}
	porNome := map[string]map[string]any{}
	for _, d := range detalhes(t, r) {
		porNome[d["arquivo"].(string)] = d
	}
	if d := porNome["tomada.xml"]; d["status"] != "importada" || d["sentido"] != "tomada" || d["numero"].(float64) != 501 {
		t.Fatalf("tomada: %v", d)
	}
	if d := porNome["emitida.xml"]; d["status"] != "importada" || d["sentido"] != "emitida" {
		t.Fatalf("emitida: %v", d)
	}
	if d := porNome["alheia.xml"]; d["status"] != "erro" || !strings.Contains(d["mensagem"].(string), "outra empresa") {
		t.Fatalf("alheia: %v", d)
	}
	if d := porNome["lixo.xml"]; d["status"] != "erro" || !strings.Contains(d["mensagem"].(string), "XML recusado") {
		t.Fatalf("lixo: %v", d)
	}
	if d := porNome["nota.txt"]; d["status"] != "erro" || !strings.Contains(d["mensagem"].(string), ".xml") {
		t.Fatalf("txt: %v", d)
	}
	// Sem assinatura: aviso e selo, não bloqueio
	if d := porNome["tomada.xml"]; d["verificacao_xml"].(map[string]any)["status"] != "sem_assinatura" {
		t.Fatalf("verificação: %v", d)
	}

	// A tomada entrou em Notas de compras (tipo NFS-e), com o fornecedor do cadastro
	var l struct {
		Total int
		Soma  string
		Items []map[string]any
	}
	c.do("GET", "/v1/fiscal/notas-compras?tipo=nfse", nil).JSON(&l)
	if l.Total != 1 || l.Soma != "300.00" || l.Items[0]["tipo"] != "nfse" || l.Items[0]["fornecedor_id"] != forn || l.Items[0]["numero"] != "501" || l.Items[0]["emissao"] != "2026-11-20" {
		t.Fatalf("notas de compras: %+v", l)
	}
	r = c.do("GET", "/v1/fiscal/notas-compras/"+l.Items[0]["id"].(string)+"/xml", nil)
	expect(t, r, 200)
	if !bytes.Equal(r.Body, tomada) {
		t.Fatal("o XML baixado não é o importado")
	}

	// A emitida entrou em Notas de serviços: aprovada, importada, sem ações de emissão
	var ns struct {
		Total int
		Items []map[string]any
	}
	c.do("GET", "/v1/fiscal/nfse", nil).JSON(&ns)
	if ns.Total != 1 || ns.Items[0]["origem"] != "importada" || ns.Items[0]["status"] != "aprovada" || ns.Items[0]["tomador_nome"] != "Comercial Serra Ltda" {
		t.Fatalf("notas de serviço: %+v", ns)
	}
	id := ns.Items[0]["id"].(string)
	r = c.do("GET", "/v1/fiscal/nfse/"+id, nil)
	expect(t, r, 200)
	n := r.M()
	if n["numero"].(float64) != 40 || n["numero_nfse"] != "502" || n["ambiente"].(float64) != 1 || n["valor_servicos"] != "1000.00" || n["pode_cancelar"] != false || n["pode_consultar"] != false ||
		n["editavel"] != false || n["tomador"].(map[string]any)["pessoa_id"] != x.cliente || n["totais"].(map[string]any)["iss"] != "20.00" || len(n["chave"].(string)) != 50 {
		t.Fatalf("nota importada: %s", r.Body)
	}
	expect(t, c.do("PUT", "/v1/fiscal/nfse/"+id, notaServicoBody(x, nil)), 409)
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+id+"/cancelar", map[string]any{"motivo": 2, "justificativa": "Serviço não prestado ao tomador"}), 409)
	expect(t, c.do("GET", "/v1/fiscal/nfse/"+id+"/xml", nil), 200)
	expect(t, c.do("GET", "/v1/fiscal/nfse/"+id+"/danfse", nil), 200)

	// Idempotente: reenviar não duplica, nem em outro sentido pedido
	r = c.uploadXMLs("/v1/fiscal/nfse/importar-xml", []arquivoXML{{"tomada.xml", tomada}, {"emitida.xml", emitida}})
	expect(t, r, 200)
	if r.M()["duplicadas"].(float64) != 2 || r.M()["importadas"].(float64) != 0 {
		t.Fatalf("duplicadas: %s", r.Body)
	}
	c.do("GET", "/v1/fiscal/notas-compras?tipo=nfse", nil).JSON(&l)
	c.do("GET", "/v1/fiscal/nfse", nil).JSON(&ns)
	if l.Total != 1 || ns.Total != 1 {
		t.Fatal("reimportar duplicou")
	}

	// Sentido forçado: a emitida não vale como tomada, e vice-versa
	r = c.uploadXMLs("/v1/fiscal/nfse/importar-xml?sentido=tomada", []arquivoXML{{"emitida.xml", emitida}})
	expect(t, r, 200)
	if d := detalhes(t, r)[0]; d["status"] != "erro" || !strings.Contains(d["mensagem"].(string), "tomador") {
		t.Fatalf("sentido tomada: %v", d)
	}
	r = c.uploadXMLs("/v1/fiscal/nfse/importar-xml?sentido=emitida", []arquivoXML{{"tomada.xml", tomada}})
	if d := detalhes(t, r)[0]; d["status"] != "erro" || !strings.Contains(d["mensagem"].(string), "prestador") {
		t.Fatalf("sentido emitida: %v", d)
	}
	expect(t, c.uploadXMLs("/v1/fiscal/nfse/importar-xml?sentido=qualquer", []arquivoXML{{"a.xml", tomada}}), 422)

	// Mesma série e nDPS com outra chave: conflito explicado
	outra := xmlNFSeTeste(cnpjLoja, "Mercado Fiscal Ltda", "11444777000161", "Comercial Serra Ltda", 599, 40, 1, "10.00")
	r = c.uploadXMLs("/v1/fiscal/nfse/importar-xml", []arquivoXML{{"outra.xml", outra}})
	if d := detalhes(t, r)[0]; d["status"] != "erro" || !strings.Contains(d["mensagem"].(string), "número de DPS 40") {
		t.Fatalf("conflito de DPS: %v", d)
	}

	// Homologação entra com aviso
	homolog := xmlNFSeTeste("22333444000181", "Beta Consultoria Ltda", cnpjLoja, "Mercado Fiscal Ltda", 504, 9, 2, "10.00")
	r = c.uploadXMLs("/v1/fiscal/nfse/importar-xml", []arquivoXML{{"homolog.xml", homolog}})
	d := detalhes(t, r)[0]
	if d["status"] != "importada" || !strings.Contains(fmt.Sprint(d["avisos"]), "homologação") {
		t.Fatalf("homologação: %v", d)
	}

	// Limites: sem arquivo, XML grande demais
	expect(t, c.uploadXMLs("/v1/fiscal/nfse/importar-xml", nil), 422)
	grande := append([]byte("<NFSe>"), bytes.Repeat([]byte("a"), 5<<20)...)
	r = c.uploadXMLs("/v1/fiscal/nfse/importar-xml", []arquivoXML{{"grande.xml", grande}})
	if d := detalhes(t, r)[0]; d["status"] != "erro" || !strings.Contains(d["mensagem"].(string), "5 MiB") {
		t.Fatalf("grande: %v", d)
	}
	// DTD/entidades recusados
	xxe := []byte(`<?xml version="1.0"?><!DOCTYPE NFSe [<!ENTITY a "b">]><NFSe xmlns="http://www.sped.fazenda.gov.br/nfse"/>`)
	r = c.uploadXMLs("/v1/fiscal/nfse/importar-xml", []arquivoXML{{"xxe.xml", xxe}})
	if d := detalhes(t, r)[0]; d["status"] != "erro" || !strings.Contains(d["mensagem"].(string), "DTD") {
		t.Fatalf("xxe: %v", d)
	}
}

func TestNFSeImportarZip(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Zip")
	montarNFSe(t, c)
	var dentro []arquivoXML
	for i := 0; i < 3; i++ {
		dentro = append(dentro, arquivoXML{fmt.Sprintf("notas/t%d.xml", i), xmlNFSeTeste("22333444000181", "Beta Consultoria Ltda", cnpjLoja, "Mercado Fiscal Ltda", 600+i, 100+i, 1, "10.00")})
	}
	dentro = append(dentro, arquivoXML{"notas/leiame.txt", []byte("oi")}, arquivoXML{"__MACOSX/notas/._t0.xml", []byte("lixo")}, arquivoXML{"notas/interno.zip", zipDe(t, arquivoXML{"a.xml", []byte("<a/>")})},
		arquivoXML{"notas/ruim.xml", []byte("<NFSe")})
	r := c.uploadXMLs("/v1/fiscal/nfse/importar-xml", []arquivoXML{{"lote.zip", zipDe(t, dentro...)}})
	expect(t, r, 200)
	m := r.M()
	// 3 importadas; leiame.txt, interno.zip e ruim.xml com erro; __MACOSX ignorado
	if m["importadas"].(float64) != 3 || m["erros"].(float64) != 3 || m["arquivos"].(float64) != 6 {
		t.Fatalf("zip: %s", r.Body)
	}
	if !strings.Contains(string(r.Body), "lote.zip/notas/t0.xml") {
		t.Fatalf("rótulo da entrada: %s", r.Body)
	}

	// .zip corrompido e .zip bomba (entrada declarada acima do limite)
	r = c.uploadXMLs("/v1/fiscal/nfse/importar-xml", []arquivoXML{{"quebrado.zip", []byte("PK\x03\x04quebrado")}})
	if d := detalhes(t, r)[0]; d["status"] != "erro" || !strings.Contains(d["mensagem"].(string), ".zip") {
		t.Fatalf("zip quebrado: %v", d)
	}
	bomba := zipDe(t, arquivoXML{"enorme.xml", bytes.Repeat([]byte{0}, 6<<20)})
	if len(bomba) > 100<<10 {
		t.Fatalf("a bomba de teste deveria compactar bem: %d", len(bomba))
	}
	r = c.uploadXMLs("/v1/fiscal/nfse/importar-xml", []arquivoXML{{"bomba.zip", bomba}})
	if d := detalhes(t, r)[0]; d["status"] != "erro" || !strings.Contains(d["mensagem"].(string), "5 MiB") {
		t.Fatalf("zip bomba: %v", d)
	}

	// Mais de 100 XMLs de uma vez: o excedente não é lido e o resultado diz isso
	var muitos []arquivoXML
	for i := 0; i < 105; i++ {
		muitos = append(muitos, arquivoXML{fmt.Sprintf("n%d.xml", i), []byte("<x/>")})
	}
	r = c.uploadXMLs("/v1/fiscal/nfse/importar-xml", []arquivoXML{{"muitos.zip", zipDe(t, muitos...)}})
	expect(t, r, 200)
	if m := r.M(); m["arquivos"].(float64) != 101 || !strings.Contains(string(r.Body), "limite de 100") {
		t.Fatalf("limite de XMLs: %s", r.Body)
	}
	// Mais de 50 arquivos no envio: 422
	var cinquenta []arquivoXML
	for i := 0; i < 51; i++ {
		cinquenta = append(cinquenta, arquivoXML{fmt.Sprintf("n%d.xml", i), []byte("<x/>")})
	}
	expect(t, c.uploadXMLs("/v1/fiscal/nfse/importar-xml", cinquenta), 422)
}

func TestNFSeImportarPermissoesEIsolamento(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("NFSe Importar A")
	b, _ := h.empresa("NFSe Importar B")
	x := montarNFSe(t, a)
	montarNFSe(t, b)
	tomada := xmlNFSeTeste("22333444000181", "Beta Consultoria Ltda", cnpjLoja, "Mercado Fiscal Ltda", 701, 1, 1, "30.00")
	emitida := xmlNFSeTeste(cnpjLoja, "Mercado Fiscal Ltda", "11444777000161", "Comercial Serra Ltda", 702, 2, 1, "40.00")
	expect(t, a.uploadXMLs("/v1/fiscal/nfse/importar-xml", []arquivoXML{{"t.xml", tomada}, {"e.xml", emitida}}), 200)

	// B (mesmo CNPJ de teste) não vê nada da A e importa as suas notas normalmente: a chave é por empresa
	var l struct{ Total int }
	b.do("GET", "/v1/fiscal/notas-compras?tipo=nfse", nil).JSON(&l)
	if l.Total != 0 {
		t.Fatal("B viu NFS-e tomada da A")
	}
	b.do("GET", "/v1/fiscal/nfse", nil).JSON(&l)
	if l.Total != 0 {
		t.Fatal("B viu NFS-e emitida da A")
	}
	r := b.uploadXMLs("/v1/fiscal/nfse/importar-xml", []arquivoXML{{"t.xml", tomada}, {"e.xml", emitida}})
	expect(t, r, 200)
	if r.M()["importadas"].(float64) != 2 || r.M()["duplicadas"].(float64) != 0 {
		t.Fatalf("B não deveria ver a chave da A como duplicada: %s", r.Body)
	}

	usuario := func(nome string, perms []string) *client {
		r := a.do("POST", "/v1/grupos-acesso", map[string]any{"nome": nome, "permissoes": perms})
		expect(t, r, 201)
		email := nome + "@nitrous.test"
		expect(t, a.do("POST", "/v1/funcionarios", map[string]any{"nome": nome, "email": email, "lojas": []string{x.b.loja}, "acesso": map[string]any{"permitir": true, "grupo_id": r.M()["id"], "senha": "atendente-123"}}), 201)
		l := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "atendente-123"})
		expect(t, l, 200)
		return &client{h: h, token: l.M()["access_token"].(string)}
	}
	sem := usuario("semimportar", []string{"fiscal.nfse.ver", "fiscal.compras.ver"})
	expect(t, sem.uploadXMLs("/v1/fiscal/nfse/importar-xml", []arquivoXML{{"t.xml", tomada}}), 403)

	// Quem só importa notas de compras não importa NFS-e emitida, e o contrário
	compras := usuario("soimportacompras", []string{"fiscal.compras.importar"})
	novaT := xmlNFSeTeste("22333444000181", "Beta Consultoria Ltda", cnpjLoja, "Mercado Fiscal Ltda", 711, 11, 1, "30.00")
	novaE := xmlNFSeTeste(cnpjLoja, "Mercado Fiscal Ltda", "11444777000161", "Comercial Serra Ltda", 712, 12, 1, "40.00")
	r = compras.uploadXMLs("/v1/fiscal/nfse/importar-xml", []arquivoXML{{"t.xml", novaT}, {"e.xml", novaE}})
	expect(t, r, 200)
	if r.M()["importadas"].(float64) != 1 || r.M()["erros"].(float64) != 1 || !strings.Contains(string(r.Body), "fiscal.nfse.criar") {
		t.Fatalf("permissão por sentido: %s", r.Body)
	}
}

func TestMCPImportarXMLNFSe(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado MCP Importar NFSe")
	montarNFSe(t, c)
	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"})
	leitura := h.sessaoMCP(t, c)
	escrita := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	ctx := context.Background()
	tomada := string(xmlNFSeTeste("22333444000181", "Beta Consultoria Ltda", cnpjLoja, "Mercado Fiscal Ltda", 801, 1, 1, "30.00"))
	args := map[string]any{"arquivos": []map[string]any{{"nome": "t.xml", "xml": tomada}, {"xml": "lixo"}}}

	res, _ := leitura.CallTool(ctx, &mcp.CallToolParams{Name: "importar_xml_nfse", Arguments: args})
	if !res.IsError {
		t.Fatalf("importar_xml_nfse sem mcp:write deveria falhar: %s", textoMCP(res))
	}
	res, _ = escrita.CallTool(ctx, &mcp.CallToolParams{Name: "importar_xml_nfse", Arguments: args})
	if res.IsError || !strings.Contains(textoMCP(res), `"importadas":1`) || !strings.Contains(textoMCP(res), `"erros":1`) || !strings.Contains(textoMCP(res), `"sentido":"tomada"`) {
		t.Fatalf("importar_xml_nfse: %s", textoMCP(res))
	}
	res, _ = escrita.CallTool(ctx, &mcp.CallToolParams{Name: "importar_xml_nfse", Arguments: args})
	if res.IsError || !strings.Contains(textoMCP(res), `"duplicadas":1`) {
		t.Fatalf("idempotência: %s", textoMCP(res))
	}
	res, _ = escrita.CallTool(ctx, &mcp.CallToolParams{Name: "importar_xml_nfse", Arguments: map[string]any{"arquivos": []map[string]any{}}})
	if !res.IsError {
		t.Fatal("sem arquivos deveria falhar")
	}
}

// Como na NF-e emitida: o tomador que não está cadastrado vira cliente (interruptor «clientes», ligado por padrão); desligado, a nota entra sem cadastro.
func TestNFSeImportarCadastraCliente(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Cliente")
	montarNFSe(t, c)
	conta := func(doc string) int {
		var l struct{ Total int }
		c.do("GET", "/v1/clientes?q="+doc, nil).JSON(&l)
		return l.Total
	}
	desligado := xmlNFSeTeste(cnpjLoja, "Mercado Fiscal Ltda", "55666777000181", "Cliente Sem Cadastro Ltda", 901, 51, 1, "100.00")
	r := c.uploadXMLs("/v1/fiscal/nfse/importar-xml?sentido=emitida&clientes=false", []arquivoXML{{"a.xml", desligado}})
	expect(t, r, 200)
	if d := detalhes(t, r)[0]; d["status"] != "importada" || len(d["criados"].([]any)) != 0 || conta("55666777000181") != 0 {
		t.Fatalf("com clientes=false não cadastra: %s", r.Body)
	}
	ligado := xmlNFSeTeste(cnpjLoja, "Mercado Fiscal Ltda", "66777888000181", "Outro Cliente Ltda", 902, 52, 1, "100.00")
	r = c.uploadXMLs("/v1/fiscal/nfse/importar-xml?sentido=emitida", []arquivoXML{{"b.xml", ligado}})
	expect(t, r, 200)
	d := detalhes(t, r)[0]
	if d["status"] != "importada" || len(d["criados"].([]any)) != 1 || !strings.HasPrefix(d["criados"].([]any)[0].(string), "cliente: ") || conta("66777888000181") != 1 {
		t.Fatalf("por padrão cadastra o tomador: %s", r.Body)
	}
}
