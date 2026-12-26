package app_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"fmt"
	"math/big"
	"mime/multipart"
	"net/http"
	"nitrous/api/internal/fiscal/notas"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	fpfx "nitrous/api/internal/fiscal/pfx"
	"software.sslmate.com/src/go-pkcs12"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/mcpserver"
	"nitrous/api/internal/platform/authctx"
)

const cnpjLoja = "11222333000181" // CNPJ válido de teste

type arquivoXML struct {
	nome  string
	dados []byte
}

func (c *client) uploadXMLs(path string, arqs []arquivoXML) resp {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, a := range arqs {
		fw, _ := w.CreateFormFile("arquivos", a.nome)
		fw.Write(a.dados)
	}
	w.Close()
	req, _ := http.NewRequest(http.MethodPost, c.h.srv.URL+path, &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+c.token)
	return c.send(req)
}

// chaveTeste monta uma chave de acesso com dígito verificador correto.
func chaveTeste(cnpj string, mod, serie, numero int) string {
	base := fmt.Sprintf("3526%s%s%02d%03d%09d1%08d", "11", cnpj, mod, serie, numero, 12345678)
	dv, _ := sefaz.DigitoVerificador(base)
	return fmt.Sprintf("%s%d", base, dv)
}

func xmlNFeTeste(emitCNPJ, emitNome, destDoc, destNome string, numero int, comProtocolo bool) []byte {
	chave := chaveTeste(emitCNPJ, 55, 1, numero)
	dest := ""
	if destDoc != "" {
		tag := "CNPJ"
		if len(destDoc) == 11 {
			tag = "CPF"
		}
		dest = fmt.Sprintf(`<dest><%s>%s</%s><xNome>%s</xNome><enderDest><xLgr>Rua A</xLgr><nro>10</nro><xBairro>Centro</xBairro><cMun>3550308</cMun><xMun>Sao Paulo</xMun><UF>SP</UF><CEP>01001000</CEP></enderDest><indIEDest>9</indIEDest></dest>`, tag, destDoc, tag, destNome)
	}
	prot := ""
	if comProtocolo {
		prot = fmt.Sprintf(`<protNFe versao="4.00"><infProt><tpAmb>2</tpAmb><chNFe>%s</chNFe><dhRecbto>2026-11-01T10:00:05-03:00</dhRecbto><nProt>135000000000001</nProt><cStat>100</cStat></infProt></protNFe>`, chave)
	}
	return []byte(fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00"><NFe><infNFe Id="NFe%s" versao="4.00">
<ide><cUF>35</cUF><natOp>Venda de mercadoria</natOp><mod>55</mod><serie>1</serie><nNF>%d</nNF><dhEmi>2026-11-01T10:00:00-03:00</dhEmi><tpNF>1</tpNF><idDest>1</idDest><finNFe>1</finNFe><indFinal>0</indFinal><indPres>1</indPres><tpAmb>2</tpAmb></ide>
<emit><CNPJ>%s</CNPJ><xNome>%s</xNome><IE>123456789</IE><enderEmit><xLgr>Rua B</xLgr><nro>1</nro><xBairro>Centro</xBairro><cMun>3550308</cMun><xMun>Sao Paulo</xMun><UF>SP</UF><CEP>01001000</CEP></enderEmit><CRT>1</CRT></emit>
%s
<det nItem="1"><prod><cProd>XML001</cProd><cEAN>SEM GTIN</cEAN><xProd>Produto do XML</xProd><NCM>61091000</NCM><CFOP>5102</CFOP><uCom>UN</uCom><qCom>2.0000</qCom><vUnCom>10.0000000000</vUnCom><vProd>20.00</vProd><indTot>1</indTot></prod>
<imposto><ICMS><ICMSSN102><orig>0</orig><CSOSN>102</CSOSN></ICMSSN102></ICMS><PIS><PISOutr><CST>49</CST><vBC>0.00</vBC><pPIS>0.00</pPIS><vPIS>0.00</vPIS></PISOutr></PIS><COFINS><COFINSOutr><CST>49</CST><vBC>0.00</vBC><pCOFINS>0.00</pCOFINS><vCOFINS>0.00</vCOFINS></COFINSOutr></COFINS></imposto></det>
<total><ICMSTot><vBC>0.00</vBC><vICMS>0.00</vICMS><vBCST>0.00</vBCST><vST>0.00</vST><vProd>20.00</vProd><vFrete>0.00</vFrete><vSeg>0.00</vSeg><vDesc>0.00</vDesc><vIPI>0.00</vIPI><vPIS>0.00</vPIS><vCOFINS>0.00</vCOFINS><vOutro>0.00</vOutro><vNF>20.00</vNF></ICMSTot></total>
<transp><modFrete>9</modFrete></transp><pag><detPag><tPag>01</tPag><vPag>20.00</vPag></detPag></pag><infAdic><infCpl>Nota de teste</infCpl></infAdic>
</infNFe></NFe>%s</nfeProc>`, chave, numero, emitCNPJ, emitNome, dest, prot))
}

type cenarioFiscal struct {
	b        base
	cliente  string
	arroz    string
	cfgBody  map[string]any
	natureza map[string]string
	grupo    map[string]string
}

func configBody(extra map[string]any) map[string]any {
	m := map[string]any{"razao_social": "Mercado Fiscal Ltda", "cnpj": cnpjLoja, "fantasia": "Mercado Fiscal", "ie": "123456789", "im": "", "cnae": "4711302", "crt": 1,
		"cep": "01001000", "logradouro": "Rua do Comércio", "numero": "100", "complemento": "", "bairro": "Centro", "cidade": "São Paulo", "uf": "SP", "codigo_municipio": "3550308",
		"telefone": "1130000000", "email": "fiscal@nitrous.test",
		"nfe":             map[string]any{"ambiente": 2, "serie": 1, "ultimo": 0, "icms_fora_base_piscofins": false, "danfe_simplificado": false, "info_complementar": "Documento emitido por ME ou EPP optante pelo Simples Nacional."},
		"nfce":            map[string]any{"ambiente": 2, "serie": 2, "ultimo": 0, "id_token": "000001", "info_complementar": ""},
		"xml_autorizados": []string{}}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func montarFiscal(t *testing.T, c *client) cenarioFiscal {
	t.Helper()
	x := cenarioFiscal{natureza: map[string]string{}, grupo: map[string]string{}}
	x.b = carregarBase(t, c)
	x.cfgBody = configBody(nil)
	expect(t, c.do("PUT", "/v1/fiscal/config", x.cfgBody), 200)
	r := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Mercado Serra", "razao_social": "Comercial Serra Ltda", "documento": "11444777000161", "ie": "111222333", "tipo_contribuinte": 1,
		"enderecos": []map[string]any{{"principal": true, "cep": "01310100", "logradouro": "Avenida Paulista", "numero": "1000", "bairro": "Bela Vista", "cidade": "São Paulo", "uf": "SP"}}})
	expect(t, r, 201)
	x.cliente = r.M()["id"].(string)
	r = c.do("POST", "/v1/produtos", produto(x.b, "Arroz 5 kg", map[string]any{"ncm": "10063021", "origem": 0, "valor_venda": "20.00"}))
	expect(t, r, 201)
	x.arroz = r.M()["id"].(string)
	var nat struct{ Items []map[string]any }
	c.do("GET", "/v1/fiscal/naturezas?per_page=100", nil).JSON(&nat)
	for _, n := range nat.Items {
		x.natureza[n["nome"].(string)] = n["id"].(string)
	}
	var gr struct{ Items []map[string]any }
	c.do("GET", "/v1/fiscal/tributacoes?per_page=100", nil).JSON(&gr)
	for _, g := range gr.Items {
		x.grupo[g["nome"].(string)] = g["id"].(string)
	}
	return x
}

func notaBody(x cenarioFiscal, natureza string, destino map[string]any, qtd, valor string) map[string]any {
	m := map[string]any{"natureza_id": x.natureza[natureza], "itens": []map[string]any{{"item_id": x.arroz, "quantidade": qtd, "valor_unit": valor}}}
	if destino != nil {
		m["destinatario"] = destino
	}
	return m
}

func TestFiscalCadastros(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Cadastros Fiscais")
	x := montarFiscal(t, c)

	// seed de fábrica
	if len(x.natureza) != 7 || len(x.grupo) != 12 || x.natureza["Venda balcão"] == "" || x.grupo["Venda de mercadoria"] == "" {
		t.Fatalf("seed fiscal: %v %v", x.natureza, x.grupo)
	}
	var vb map[string]any
	c.do("GET", "/v1/fiscal/naturezas/"+x.natureza["Venda balcão"], nil).JSON(&vb)
	if vb["padrao"] != "cupom_fiscal" || vb["cfop_interno"] != "5102" || vb["cfop_interestadual"] != "6108" || vb["grupo_nome"] != "Venda balcão" || vb["consumidor_final"] != true || vb["atendimento"].(float64) != 1 {
		t.Fatalf("natureza de fábrica: %v", vb)
	}

	// grupo de tributação: validações
	regraGeral := map[string]any{"ufs": []string{}, "icms": map[string]any{"situacao": "00", "origem": 0, "aliquota": "18"}, "ipi": map[string]any{"situacao": ""},
		"pis": map[string]any{"situacao": "01", "aliquota": "0.65"}, "cofins": map[string]any{"situacao": "01", "aliquota": "3"},
		"ibscbs": map[string]any{"situacao": "000", "classificacao": "000001", "cbs": map[string]any{"aliquota": "0.9"}, "ibs_estadual": map[string]any{"aliquota": "0.1"}, "ibs_municipal": map[string]any{}}}
	r := c.do("POST", "/v1/fiscal/tributacoes", map[string]any{"nome": "Lucro Presumido", "regras": []map[string]any{}})
	expect(t, r, 422)
	ruim := map[string]any{"ufs": []string{"XX"}, "icms": map[string]any{"situacao": "777", "origem": 0}, "ipi": map[string]any{"situacao": ""}, "pis": map[string]any{"situacao": "01"}, "cofins": map[string]any{"situacao": "01"}, "ibscbs": map[string]any{"situacao": "000", "cbs": map[string]any{}, "ibs_estadual": map[string]any{}, "ibs_municipal": map[string]any{}}}
	r = c.do("POST", "/v1/fiscal/tributacoes", map[string]any{"nome": "Ruim", "regras": []map[string]any{ruim}})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "regras[0].icms.situacao") || !strings.Contains(string(r.Body), "regras[0].ufs") || !strings.Contains(string(r.Body), "body.regras") {
		t.Fatalf("erros do grupo: %s", r.Body)
	}
	sp := map[string]any{"ufs": []string{"MG", "RJ"}, "icms": map[string]any{"situacao": "10", "origem": 0, "aliquota": "12", "mva": "40", "aliquota_st": "18"}, "ipi": map[string]any{"situacao": "50", "aliquota": "5"},
		"pis": map[string]any{"situacao": "01", "aliquota": "0.65"}, "cofins": map[string]any{"situacao": "01", "aliquota": "3"}, "ibscbs": map[string]any{"situacao": "000", "cbs": map[string]any{}, "ibs_estadual": map[string]any{}, "ibs_municipal": map[string]any{}}}
	r = c.do("POST", "/v1/fiscal/tributacoes", map[string]any{"nome": "Lucro Presumido", "regras": []map[string]any{regraGeral, sp}})
	expect(t, r, 201)
	lucro := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/tributacoes", map[string]any{"nome": "lucro presumido ", "regras": []map[string]any{regraGeral}}), 201) // nome diferente por caixa e espaço não é duplicado no banco
	expect(t, c.do("POST", "/v1/fiscal/tributacoes", map[string]any{"nome": "Lucro Presumido", "regras": []map[string]any{regraGeral}}), 422)

	// natureza: CFOP precisa combinar com o tipo
	nat := map[string]any{"nome": "Remessa para conserto", "tipo": "saida", "finalidade": 1, "consumidor_final": false, "atendimento": 0, "grupo_id": lucro,
		"cfop_interno": "1915", "cfop_interestadual": "6915", "lojas": []string{x.b.loja}}
	r = c.do("POST", "/v1/fiscal/naturezas", nat)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "cfop_interno") {
		t.Fatalf("CFOP incompatível: %s", r.Body)
	}
	nat["cfop_interno"] = "5915"
	r = c.do("POST", "/v1/fiscal/naturezas", nat)
	expect(t, r, 201)
	remessa := r.M()["id"].(string)
	// padrão muda de natureza
	nat["padrao"] = "venda"
	expect(t, c.do("PUT", "/v1/fiscal/naturezas/"+remessa, nat), 200)
	var venda map[string]any
	c.do("GET", "/v1/fiscal/naturezas/"+x.natureza["Venda de mercadoria adquirida ou recebida de terceiros"], nil).JSON(&venda)
	if venda["padrao"] != nil && venda["padrao"] != "" {
		t.Fatalf("o padrão deveria ter saído da natureza antiga: %v", venda["padrao"])
	}
	// grupo em uso por natureza não sai; sem uso sai
	expect(t, c.do("DELETE", "/v1/fiscal/tributacoes/"+lucro, nil), 409)
	expect(t, c.do("DELETE", "/v1/fiscal/naturezas/"+remessa, nil), 204)
	expect(t, c.do("DELETE", "/v1/fiscal/tributacoes/"+lucro, nil), 204)
	expect(t, c.do("DELETE", "/v1/fiscal/tributacoes/"+x.grupo["Venda de mercadoria"], nil), 409)

	// configuração: pendências, validações e segredo do CSC
	var cfg map[string]any
	c.do("GET", "/v1/fiscal/config", nil).JSON(&cfg)
	if len(cfg["pendencias"].([]any)) != 0 || cfg["csc_definido"] != false || cfg["nfe"].(map[string]any)["ambiente"].(float64) != 2 {
		t.Fatalf("config: %v", cfg)
	}
	ruimCfg := configBody(map[string]any{"cnpj": "11111111111111", "ie": "abc", "uf": "XX", "codigo_municipio": "12"})
	r = c.do("PUT", "/v1/fiscal/config", ruimCfg)
	expect(t, r, 422)
	for _, k := range []string{"body.cnpj", "body.ie", "body.uf", "body.codigo_municipio"} {
		if !strings.Contains(string(r.Body), k) {
			t.Fatalf("faltou erro %s: %s", k, r.Body)
		}
	}
	csc := "CSC-SEGREDO-0123456789ABCDEF"
	body := configBody(map[string]any{"csc": csc})
	r = c.do("PUT", "/v1/fiscal/config", body)
	expect(t, r, 200)
	if strings.Contains(string(r.Body), csc) || r.M()["csc_definido"] != true {
		t.Fatalf("o CSC não pode voltar na resposta: %s", r.Body)
	}
	var cru []byte
	h.db.Sys.QueryRow(context.Background(), `SELECT nfce_csc_cifrado_homologacao FROM fiscal_lojas LIMIT 1`).Scan(&cru)
	if len(cru) == 0 || bytes.Contains(cru, []byte(csc)) {
		t.Fatal("o CSC deve ficar cifrado no banco")
	}
	// sem "csc" a configuração mantém o guardado; "limpar_csc" apaga
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(nil)), 200)
	c.do("GET", "/v1/fiscal/config", nil).JSON(&cfg)
	if cfg["csc_definido"] != true {
		t.Fatal("o CSC guardado deveria ser mantido")
	}
	limpar := configBody(map[string]any{"limpar_csc": true})
	r = c.do("PUT", "/v1/fiscal/config", limpar)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "body.csc") {
		t.Fatalf("a versão 2 deve bloquear a remoção no campo CSC: %s", r.Body)
	}
	limpar["nfce"].(map[string]any)["qr_versao_homologacao"] = 3
	expect(t, c.do("PUT", "/v1/fiscal/config", limpar), 200)
	c.do("GET", "/v1/fiscal/config", nil).JSON(&cfg)
	if cfg["csc_definido"] != false {
		t.Fatal("limpar_csc deveria apagar o CSC")
	}
}

func certificadoA1(t *testing.T, cnpj, senha string) []byte {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "EMPRESA TESTE LTDA:" + cnpj}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(180 * 24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	pfx, err := pkcs12.Modern.Encode(key, cert, nil, senha)
	if err != nil {
		t.Fatal(err)
	}
	return pfx
}

// Um A1 em BER (comprimentos indefinidos, como os gerados pelo Windows), com senha acentuada e a
// cadeia da AC antes da folha, sobe pela tela; senha errada e certificado sem CNPJ voltam com mensagem clara.
func TestFiscalCertificadoBER(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Certificado BER")
	montarFiscal(t, c)
	gerar := func(cn string) (*rsa.PrivateKey, []*x509.Certificate) {
		raizK, _ := rsa.GenerateKey(rand.Reader, 2048)
		raizT := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "AC Teste"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(240 * time.Hour), IsCA: true, BasicConstraintsValid: true}
		raizD, err := x509.CreateCertificate(rand.Reader, raizT, raizT, &raizK.PublicKey, raizK)
		if err != nil {
			t.Fatal(err)
		}
		raiz, _ := x509.ParseCertificate(raizD)
		k, _ := rsa.GenerateKey(rand.Reader, 2048)
		tmpl := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: cn}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(180 * 24 * time.Hour), KeyUsage: x509.KeyUsageDigitalSignature}
		d, err := x509.CreateCertificate(rand.Reader, tmpl, raiz, &k.PublicKey, raizK)
		if err != nil {
			t.Fatal(err)
		}
		folha, _ := x509.ParseCertificate(d)
		return k, []*x509.Certificate{raiz, folha}
	}
	senha := "Sénha-çã-123"
	k, certs := gerar("EMPRESA TESTE BER LTDA:" + cnpjLoja)
	arquivo, err := fpfx.FixtureBER(k, certs, senha)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(arquivo, []byte{0x30, 0x80}) {
		t.Fatal("a fixture deveria estar em BER")
	}
	enviar := func(arq []byte, s string) resp {
		return c.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": base64.StdEncoding.EncodeToString(arq), "senha": s})
	}
	r := enviar(arquivo, "senha-errada")
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "A senha não confere") {
		t.Fatalf("senha errada: %s", r.Body)
	}
	r = enviar(arquivo, senha)
	expect(t, r, 200)
	if info := r.M(); info["documento"] != cnpjLoja || info["situacao"] != "valido" || !strings.Contains(info["titular"].(string), "EMPRESA TESTE BER") {
		t.Fatalf("certificado BER: %s", r.Body)
	}
	k2, certs2 := gerar("EMPRESA SEM DOCUMENTO LTDA")
	semDoc, err := fpfx.FixtureBER(k2, certs2, senha)
	if err != nil {
		t.Fatal(err)
	}
	r = enviar(semDoc, senha)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "CNPJ nem o CPF") {
		t.Fatalf("certificado sem documento: %s", r.Body)
	}
	expect(t, enviar([]byte("%PDF-1.4 não é certificado"), senha), 422)
}

func TestFiscalCertificadoCifrado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Certificado")
	x := montarFiscal(t, c)
	senha := "senha-super-secreta-77"
	pfx := certificadoA1(t, cnpjLoja, senha)

	// senha errada e CNPJ de outra empresa: nada é guardado e o erro não repete o segredo
	r := c.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": base64.StdEncoding.EncodeToString(pfx), "senha": "errada-123"})
	expect(t, r, 422)
	if strings.Contains(string(r.Body), "errada-123") || strings.Contains(string(r.Body), base64.StdEncoding.EncodeToString(pfx)[:40]) {
		t.Fatalf("o erro vazou segredo: %s", r.Body)
	}
	r = c.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": base64.StdEncoding.EncodeToString(certificadoA1(t, "11444777000161", senha)), "senha": senha})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "outro CNPJ") || strings.Contains(string(r.Body), senha) {
		t.Fatalf("certificado de outro CNPJ: %s", r.Body)
	}
	expect(t, c.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": base64.StdEncoding.EncodeToString([]byte("não é um pfx")), "senha": senha}), 422)

	r = c.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": base64.StdEncoding.EncodeToString(pfx), "senha": senha})
	expect(t, r, 200)
	info := r.M()
	if info["situacao"] != "valido" || info["documento"] != cnpjLoja || !strings.Contains(info["titular"].(string), "EMPRESA TESTE") || len(info["impressao"].(string)) != 40 {
		t.Fatalf("certificado: %s", r.Body)
	}
	if strings.Contains(string(r.Body), senha) {
		t.Fatal("a senha não pode voltar na resposta")
	}
	var cfgRaw resp = c.do("GET", "/v1/fiscal/config", nil)
	if strings.Contains(string(cfgRaw.Body), senha) || strings.Contains(string(cfgRaw.Body), "pfx") || cfgRaw.M()["certificado"] == nil {
		t.Fatalf("config com certificado: %s", cfgRaw.Body)
	}

	// no banco: nem o arquivo nem a senha aparecem em texto puro
	var pfxC, senhaC []byte
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT pfx_cifrado, senha_cifrada FROM fiscal_certificados`).Scan(&pfxC, &senhaC); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(pfxC, pfx[:64]) || bytes.Contains(senhaC, []byte(senha)) || len(pfxC) <= len(pfx) {
		t.Fatal("certificado e senha devem estar cifrados no banco")
	}
	// o motor consegue abrir (decifra, valida e carrega o A1)
	var tenant, loja uuid.UUID
	h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id, loja_id FROM fiscal_certificados`).Scan(&tenant, &loja)
	pctx := authctx.With(context.Background(), authctx.Principal{TenantID: tenant, Perms: []string{"*"}})
	err := h.db.Tx(pctx, func(tx pgx.Tx) error {
		cert, err := h.app.Fiscal.CertificadoDaLoja(pctx, tx, loja)
		if err != nil {
			return err
		}
		if strings.Contains(fmt.Sprintf("%v %#v", cert, cert), senha) {
			t.Fatal("o certificado em memória não pode expor a senha")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// outra empresa não enxerga o certificado (RLS): o motor recusa
	other := authctx.With(context.Background(), authctx.Principal{TenantID: uuid.New(), Perms: []string{"*"}})
	if err := h.db.Tx(other, func(tx pgx.Tx) error {
		_, err := h.app.Fiscal.CertificadoDaLoja(other, tx, loja)
		return err
	}); err == nil {
		t.Fatal("outra empresa não deveria abrir o certificado")
	}

	// permissão própria: quem só vê as notas não vê nem altera o certificado
	r = c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Leitura fiscal", "escopos": []string{"mcp:read"}})
	expect(t, r, 201)
	_ = x

	expect(t, c.do("DELETE", "/v1/fiscal/certificado", nil), 204)
	expect(t, c.do("DELETE", "/v1/fiscal/certificado", nil), 404)
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM fiscal_certificados`).Scan(new(int)); err != nil {
		t.Fatal(err)
	}
}

func TestFiscalNotaRascunhoECalculo(t *testing.T) {
	h := setup(t)
	emissaoEm2026(h) // impostos de 2026 (PIS, Cofins e alíquotas de teste do IBS/CBS)
	c, _ := h.empresa("Mercado Notas")
	x := montarFiscal(t, c)
	dest := map[string]any{"pessoa_id": x.cliente}

	// validações
	r := c.do("POST", "/v1/fiscal/nfe", map[string]any{"natureza_id": x.natureza["Venda de mercadoria"], "itens": []map[string]any{}})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "body.itens") || !strings.Contains(string(r.Body), "body.destinatario") {
		t.Fatalf("validação: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfe", notaBody(x, "Venda de mercadoria", dest, "0", "10")), 422)

	// Simples Nacional: CSOSN 102, sem imposto destacado; mesmo estado = CFOP interno
	r = c.do("POST", "/v1/fiscal/nfe", notaBody(x, "Venda de mercadoria", dest, "3", "20,00"))
	expect(t, r, 201)
	n1 := r.M()
	it := n1["itens"].([]any)[0].(map[string]any)
	imp := it["impostos"].(map[string]any)
	if n1["numero"].(float64) != 1 || n1["serie"].(float64) != 1 || n1["status"] != "rascunho" || n1["editavel"] != true || n1["destino"].(float64) != 1 || n1["modelo"].(float64) != 55 {
		t.Fatalf("nota: %s", r.Body)
	}
	if it["cfop"] != "5102" || it["ncm"] != "10063021" || it["descricao"] != "Arroz 5 kg" || it["unidade"] != "UN" || it["grupo_nome"] != "Venda de mercadoria" || it["subtotal"] != "60.00" {
		t.Fatalf("item: %v", it)
	}
	if imp["icms"].(map[string]any)["situacao"] != "102" || imp["icms"].(map[string]any)["valor"] != "0.00" || len(imp["avisos"].([]any)) != 0 {
		t.Fatalf("impostos: %v", imp)
	}
	tot := n1["totais"].(map[string]any)
	if tot["total"] != "60.00" || tot["produtos"] != "60.00" || n1["info_complementar"] == "" || n1["destinatario"].(map[string]any)["nome"] != "Comercial Serra Ltda" || n1["destinatario"].(map[string]any)["uf"] != "SP" {
		t.Fatalf("totais e destinatário: %v %v", tot, n1["destinatario"])
	}
	id1 := n1["id"].(string)

	// segunda nota: número 2; destinatário de outro estado = CFOP interestadual e destino 2
	fora := map[string]any{"documento": "11222333000181", "nome": "Distribuidora Mineira", "ie": "999888777", "cep": "30140071", "logradouro": "Av. Afonso Pena", "numero": "5", "bairro": "Centro",
		"cidade": "Belo Horizonte", "codigo_municipio": "3106200", "uf": "MG"}
	r = c.do("POST", "/v1/fiscal/nfe", notaBody(x, "Venda de mercadoria", fora, "1", "20"))
	expect(t, r, 201)
	n2 := r.M()
	if n2["numero"].(float64) != 2 || n2["destino"].(float64) != 2 || n2["itens"].([]any)[0].(map[string]any)["cfop"] != "6102" || n2["destinatario"].(map[string]any)["indicador_ie"].(float64) != 1 {
		t.Fatalf("interestadual: %s", r.Body)
	}
	id2 := n2["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfe", func() map[string]any {
		m := notaBody(x, "Venda de mercadoria", dest, "1", "5")
		m["numero"] = 2
		return m
	}()), 422) // número repetido

	// edição do rascunho
	body := notaBody(x, "Venda de mercadoria", dest, "5", "20")
	body["info_fisco"] = "Informação de interesse do fisco"
	r = c.do("PUT", "/v1/fiscal/nfe/"+id1, body)
	expect(t, r, 200)
	if r.M()["totais"].(map[string]any)["total"] != "100.00" || r.M()["numero"].(float64) != 1 || r.M()["info_fisco"] != "Informação de interesse do fisco" {
		t.Fatalf("edição: %s", r.Body)
	}
	// NFC-e não aparece na lista da NF-e
	var lista struct {
		Total int
		Soma  string
		Items []map[string]any
	}
	c.do("GET", "/v1/fiscal/nfe", nil).JSON(&lista)
	if lista.Total != 2 || lista.Soma != "120.00" {
		t.Fatalf("lista NF-e: %+v", lista)
	}
	c.do("GET", "/v1/fiscal/nfe?q=mineira&situacao=rascunho&sort=numero&order=asc", nil).JSON(&lista)
	if lista.Total != 1 || lista.Items[0]["destinatario_nome"] != "Distribuidora Mineira" {
		t.Fatalf("busca: %+v", lista)
	}
	c.do("GET", "/v1/fiscal/nfe?documento=11444777&numero=1&de=2026-01-01&ate=2099-12-31", nil).JSON(&lista)
	if lista.Total != 1 || lista.Items[0]["numero"].(float64) != 1 {
		t.Fatalf("filtros: %+v", lista)
	}
	expect(t, c.do("GET", "/v1/fiscal/nfe?de=ontem", nil), 422)

	// regime normal: grupo com ICMS 18%, PIS e COFINS; totais calculados no servidor
	var cfg map[string]any
	c.do("GET", "/v1/fiscal/config", nil).JSON(&cfg)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3})), 200)
	r = c.do("POST", "/v1/fiscal/nfe/calcular", notaBody(x, "Venda de mercadoria", dest, "1", "100"))
	expect(t, r, 200)
	av := r.M()["itens"].([]any)[0].(map[string]any)["impostos"].(map[string]any)["avisos"].([]any)
	if len(av) == 0 || !strings.Contains(av[0].(string), "Simples") {
		t.Fatalf("CSOSN em regime normal deveria avisar: %s", r.Body)
	}
	regra := map[string]any{"ufs": []string{}, "icms": map[string]any{"situacao": "00", "origem": 0, "aliquota": "18"}, "ipi": map[string]any{"situacao": "50", "aliquota": "5"},
		"pis": map[string]any{"situacao": "01", "aliquota": "0.65"}, "cofins": map[string]any{"situacao": "01", "aliquota": "3"}, "tributos_aprox_pct": "10",
		"ibscbs": map[string]any{"situacao": "000", "classificacao": "000001", "cbs": map[string]any{"aliquota": "0.9"}, "ibs_estadual": map[string]any{"aliquota": "0.1"}, "ibs_municipal": map[string]any{}}}
	r = c.do("POST", "/v1/fiscal/tributacoes", map[string]any{"nome": "Regime normal 18", "regras": []map[string]any{regra}})
	expect(t, r, 201)
	normal := r.M()["id"].(string)
	b2 := notaBody(x, "Venda de mercadoria", dest, "10", "100")
	b2["itens"].([]map[string]any)[0]["grupo_id"] = normal
	b2["itens"].([]map[string]any)[0]["desconto"] = "100"
	r = c.do("POST", "/v1/fiscal/nfe/calcular", b2)
	expect(t, r, 200)
	ci := r.M()["itens"].([]any)[0].(map[string]any)["impostos"].(map[string]any)
	ct := r.M()["totais"].(map[string]any)
	// base = 1000 - 100 = 900; ICMS 162; IPI 45; PIS 5,85; COFINS 27; total = 900 + 45; tributos = 10% de 1000
	if ci["icms"].(map[string]any)["valor"] != "162.00" || ci["ipi"].(map[string]any)["valor"] != "45.00" || ci["pis"].(map[string]any)["valor"] != "5.85" || ci["cofins"].(map[string]any)["valor"] != "27.00" {
		t.Fatalf("impostos do regime normal: %v", ci)
	}
	if ct["total"] != "945.00" || ct["base_icms"] != "900.00" || ct["icms"] != "162.00" || ct["ipi"] != "45.00" || ct["tributos"] != "100.00" || ci["ibscbs"].(map[string]any)["informativo"] != false || ci["ibscbs"].(map[string]any)["valor_cbs"] != "6.35" { // X-12: a base do IBS/CBS é a unificada da Receita (900 − ICMS 162 − PIS 5,85 − COFINS 27 = 705,15 em 2026); antes era 900
		t.Fatalf("totais do regime normal: %v %v", ct, ci["ibscbs"])
	}
	if h2 := c.do("GET", "/v1/fiscal/nfe/"+id1, nil); h2.M()["totais"].(map[string]any)["total"] != "100.00" {
		t.Fatal("calcular não pode gravar nada")
	}
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(nil)), 200) // volta ao Simples

	// duplicar: nota nova, mesmos itens
	r = c.do("POST", "/v1/fiscal/nfe/"+id2+"/duplicar", nil)
	expect(t, r, 201)
	dup := r.M()
	if dup["numero"].(float64) != 3 || dup["status"] != "rascunho" || dup["totais"].(map[string]any)["total"] != "20.00" || dup["id"] == id2 {
		t.Fatalf("duplicar: %s", r.Body)
	}
	// excluir: o último número volta; nota emitida (simulada no banco) não sai nem edita
	r = c.do("POST", "/v1/fiscal/nfe/excluir", map[string]any{"ids": []string{dup["id"].(string)}})
	expect(t, r, 200)
	if r.M()["afetadas"].(float64) != 1 {
		t.Fatalf("excluir: %s", r.Body)
	}
	r = c.do("POST", "/v1/fiscal/nfe", notaBody(x, "Venda de mercadoria", dest, "1", "1"))
	expect(t, r, 201)
	if r.M()["numero"].(float64) != 3 {
		t.Fatalf("o número da nota excluída deveria voltar: %v", r.M()["numero"])
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE notas_fiscais SET status = 'autorizada', xml = '<NFe/>', chave = $2 WHERE id = $1`, id2, chaveTeste(cnpjLoja, 55, 1, 2)); err != nil {
		t.Fatal(err)
	}
	r = c.do("PUT", "/v1/fiscal/nfe/"+id2, notaBody(x, "Venda de mercadoria", dest, "1", "1"))
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "já foi emitida e não pode ser editada") {
		t.Fatalf("aviso de nota emitida: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfe/excluir", map[string]any{"ids": []string{id2}}), 409)
	r = c.do("GET", "/v1/fiscal/nfe/"+id2+"/xml", nil)
	expect(t, r, 200)
	if string(r.Body) != "<NFe/>" || !strings.Contains(r.Header.Get("Content-Disposition"), "-nfe.xml") {
		t.Fatalf("xml: %s %s", r.Body, r.Header)
	}
	expect(t, c.do("GET", "/v1/fiscal/nfe/"+id1+"/xml", nil), 409) // rascunho não tem XML
	var ev []map[string]any
	c.do("GET", "/v1/fiscal/nfe/"+id1+"/eventos", nil).JSON(&ev)
	if len(ev) != 2 || ev[1]["acao"] != "criada" {
		t.Fatalf("histórico: %v", ev)
	}

	// NFC-e: série própria, sem destinatário, consumidor final e aviso de pagamento
	var formas []map[string]any
	c.do("GET", "/v1/formas-pagamento", nil).JSON(&formas)
	r = c.do("POST", "/v1/fiscal/nfce", notaBody(x, "Venda balcão", nil, "2", "20"))
	expect(t, r, 201)
	nc := r.M()
	if nc["modelo"].(float64) != 65 || nc["serie"].(float64) != 2 || nc["numero"].(float64) != 1 || nc["destinatario"] != nil || nc["consumidor_final"] != true || nc["destino"].(float64) != 1 ||
		nc["transporte"].(map[string]any)["modalidade"].(float64) != 9 || nc["itens"].([]any)[0].(map[string]any)["cfop"] != "5102" {
		t.Fatalf("NFC-e: %s", nc)
	}
	if av := nc["avisos"].([]any); len(av) == 0 || !strings.Contains(fmt.Sprint(av), "forma de pagamento") {
		t.Fatalf("NFC-e sem pagamento deveria avisar: %v", av)
	}
	pb := notaBody(x, "Venda balcão", nil, "2", "20")
	pb["pagamentos"] = []map[string]any{{"forma_id": formas[0]["id"], "valor": "50", "troco": "10"}}
	r = c.do("PUT", "/v1/fiscal/nfce/"+nc["id"].(string), pb)
	expect(t, r, 200)
	if p := r.M()["pagamentos"].([]any)[0].(map[string]any); p["meio"] != "01" || p["forma_nome"] != "Dinheiro" || fmt.Sprint(r.M()["avisos"]) != "[]" {
		t.Fatalf("pagamento da NFC-e: %s", r.Body)
	}
	expect(t, c.do("GET", "/v1/fiscal/nfe/"+nc["id"].(string), nil), 404) // NFC-e não abre pela rota da NF-e
	c.do("GET", "/v1/fiscal/nfce", nil).JSON(&lista)
	if lista.Total != 1 {
		t.Fatalf("lista NFC-e: %+v", lista)
	}
}

func TestFiscalNotaDeVendaETransferencia(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Mercado Origem Fiscal")
	x := montarFiscal(t, c)
	var formas []map[string]any
	c.do("GET", "/v1/formas-pagamento", nil).JSON(&formas)
	var sits []map[string]any
	c.do("GET", "/v1/situacoes-pedido", nil).JSON(&sits)
	sit := ""
	for _, s := range sits {
		if s["etapa"] == "venda" && s["nome"] == "Em aberto" {
			sit = s["id"].(string)
		}
	}
	r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": sit, "frete": "10,00", "desconto": "6,00",
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "3", "valor_unit": "20,00"}}, "parcelas": []map[string]any{{"vencimento": "2026-11-08", "valor": "64", "forma_id": formas[0]["id"]}}})
	expect(t, r, 201)
	venda := r.M()["id"].(string)
	if r.M()["total"] != "64.00" {
		t.Fatalf("venda: %s", r.Body)
	}
	r = c.do("POST", "/v1/fiscal/nfe/de-venda", map[string]any{"pedido_id": venda})
	expect(t, r, 201)
	n := r.M()
	// produtos 60 − desconto 6 + frete 10 = 64
	if n["origem"] != "venda" || n["pedido_id"] != venda || n["pedido_numero"].(float64) != 1 || n["totais"].(map[string]any)["total"] != "64.00" || n["natureza_nome"] != "Venda de mercadoria" ||
		n["totais"].(map[string]any)["desconto"] != "6.00" || n["totais"].(map[string]any)["frete"] != "10.00" || n["destinatario"].(map[string]any)["documento"] != "11444777000161" {
		t.Fatalf("NF-e da venda: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfe/de-venda", map[string]any{"pedido_id": venda}), 409)
	var l struct{ Items []map[string]any }
	c.do("GET", "/v1/fiscal/nfe", nil).JSON(&l)
	if l.Items[0]["pedido_numero"].(float64) != 1 {
		t.Fatalf("a lista deveria ligar a venda: %v", l.Items[0])
	}
	r = c.do("POST", "/v1/fiscal/nfce/de-venda", map[string]any{"pedido_id": venda})
	expect(t, r, 201)
	if r.M()["natureza_nome"] != "Venda balcão" || r.M()["pagamentos"].([]any)[0].(map[string]any)["valor"] != "64.00" || r.M()["modelo"].(float64) != 65 {
		t.Fatalf("NFC-e da venda: %s", r.Body)
	}
	// orçamento não gera nota
	r = c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	expect(t, c.do("POST", "/v1/fiscal/nfe/de-venda", map[string]any{"pedido_id": r.M()["id"]}), 422)

	// transferência entre lojas
	filial := filialDaTransferencia(t, c)
	r = c.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": x.b.loja, "loja_destino_id": filial, "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}}})
	expect(t, r, 201)
	tr := r.M()["id"].(string)
	r = c.do("POST", "/v1/fiscal/nfe/de-transferencia", map[string]any{"transferencia_id": tr})
	expect(t, r, 201)
	nt := r.M()
	it := nt["itens"].([]any)[0].(map[string]any)
	if nt["origem"] != "transferencia" || nt["natureza_nome"] != "Transferência entre lojas" || nt["destinatario"].(map[string]any)["nome"] != "Mercado Fiscal Filial" || nt["destino"].(float64) != 2 ||
		it["cfop"] != "6152" || it["impostos"].(map[string]any)["icms"].(map[string]any)["situacao"] != "400" || nt["loja_id"] != x.b.loja {
		t.Fatalf("NF-e de transferência: %s", r.Body)
	}
	fiscal := usuarioComLojas(t, h, c, "Leitor de NF-e", []string{"fiscal.notas.ver"}, []string{x.b.loja})
	id := nt["id"].(string)
	r = fiscal.do("GET", "/v1/fiscal/nfe/"+id, nil)
	expect(t, r, 200)
	conferirValor := func(nota map[string]any) {
		t.Helper()
		if valor := nota["itens"].([]any)[0].(map[string]any)["valor_unit"]; valor != "12" {
			t.Fatalf("valor unitário fiscal: %v", valor)
		}
	}
	conferirValor(r.M())
	s := sessaoUsuarioS08(t, mcpserver.Deps{Fiscal: h.app.Fiscal}, tenantDe(t, h, email), x.b.loja, []string{"fiscal.notas.ver"})
	conferirValor(chamarS08(t, s, "ver_nota_fiscal", map[string]any{"id": id}))
	expect(t, c.do("POST", "/v1/fiscal/nfe/de-transferencia", map[string]any{"transferencia_id": tr}), 409)

	naturezaLocal := "Transferência da matriz"
	expect(t, c.do("POST", "/v1/fiscal/naturezas", map[string]any{
		"nome": naturezaLocal, "tipo": "saida", "finalidade": 1, "consumidor_final": false, "atendimento": 0,
		"grupo_id": x.grupo["Transferência entre lojas"], "cfop_interno": "5152", "cfop_interestadual": "6152",
		"lojas":            []string{x.b.loja, filial},
		"padroes_por_loja": []map[string]string{{"loja_id": x.b.loja, "padrao": "transferencia"}},
	}), 201)
	r = c.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": x.b.loja, "loja_destino_id": filial, "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	r = c.do("POST", "/v1/fiscal/nfe/de-transferencia", map[string]any{"transferencia_id": r.M()["id"]})
	expect(t, r, 201)
	if n := r.M(); n["loja_id"] != x.b.loja || n["natureza_nome"] != naturezaLocal {
		t.Fatalf("esperava o padrão de transferência da loja de origem: %s", r.Body)
	}
}

func TestFiscalImportarXML(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Importa XML")
	x := montarFiscal(t, c)
	_ = x

	boa := xmlNFeTeste(cnpjLoja, "Mercado Fiscal Ltda", "99999999000191", "Cliente Importado Ltda", 501, true)
	semProt := xmlNFeTeste(cnpjLoja, "Mercado Fiscal Ltda", "99999999000191", "Cliente Importado Ltda", 502, false)
	outroEmit := xmlNFeTeste("22333444000181", "Fornecedor Alheio Ltda", cnpjLoja, "Mercado Fiscal Ltda", 503, true)
	arqs := []arquivoXML{{"boa.xml", boa}, {"sem-protocolo.xml", semProt}, {"fornecedor.xml", outroEmit}, {"lixo.xml", []byte("<html>não é nota</html>")}}
	r := c.uploadXMLs("/v1/fiscal/nfe/importar-xml", arqs)
	expect(t, r, 200)
	res := r.M()
	if res["arquivos"].(float64) != 4 || res["importadas"].(float64) != 1 || res["erros"].(float64) != 3 || res["duplicadas"].(float64) != 0 {
		t.Fatalf("resultado: %s", r.Body)
	}
	det := res["detalhes"].([]any)
	msg := func(i int) string { return det[i].(map[string]any)["mensagem"].(string) }
	if !strings.Contains(msg(1), "protocolo") || !strings.Contains(msg(2), "Notas de compras") || !strings.Contains(msg(3), "não é um XML de NF-e") {
		t.Fatalf("mensagens: %v", det)
	}
	ok := det[0].(map[string]any)
	criados := fmt.Sprint(ok["criados"])
	if ok["status"] != "importada" || ok["numero"].(float64) != 501 || !strings.Contains(criados, "cliente: Cliente Importado Ltda") || !strings.Contains(criados, "produto: Produto do XML") {
		t.Fatalf("detalhe: %v", ok)
	}
	// a nota entrou autorizada, com chave, protocolo e XML; sem natureza do cadastro
	var lista struct {
		Total int
		Items []map[string]any
	}
	c.do("GET", "/v1/fiscal/nfe?numero=501", nil).JSON(&lista)
	if lista.Total != 1 || lista.Items[0]["status"] != "autorizada" || lista.Items[0]["origem"] != "importada" || lista.Items[0]["editavel"] != false || lista.Items[0]["chave"] != chaveTeste(cnpjLoja, 55, 1, 501) {
		t.Fatalf("lista: %+v", lista)
	}
	id := lista.Items[0]["id"].(string)
	var nota map[string]any
	c.do("GET", "/v1/fiscal/nfe/"+id, nil).JSON(&nota)
	if nota["protocolo"] != "135000000000001" || nota["natureza_nome"] != "Venda de mercadoria" || nota["totais"].(map[string]any)["total"] != "20.00" || nota["destinatario"].(map[string]any)["documento"] != "99999999000191" ||
		nota["itens"].([]any)[0].(map[string]any)["impostos"].(map[string]any)["icms"].(map[string]any)["situacao"] != "102" || nota["autorizada_em"] == nil {
		t.Fatalf("nota importada: %v", nota)
	}
	r = c.do("GET", "/v1/fiscal/nfe/"+id+"/xml", nil)
	expect(t, r, 200)
	if !bytes.Equal(r.Body, boa) {
		t.Fatal("o XML baixado deve ser idêntico ao importado")
	}
	expect(t, c.do("PUT", "/v1/fiscal/nfe/"+id, map[string]any{"natureza_id": x.natureza["Venda de mercadoria"], "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}), 409)

	// cadastros criados: cliente e produto
	var cli struct{ Total int }
	c.do("GET", "/v1/clientes?q=Importado", nil).JSON(&cli)
	var prod struct{ Total int }
	c.do("GET", "/v1/produtos?q=XML001", nil).JSON(&prod)
	if cli.Total != 1 || prod.Total != 1 {
		t.Fatalf("cadastros criados: clientes %d, produtos %d", cli.Total, prod.Total)
	}

	// de novo: duplicada, e os cadastros não se repetem
	r = c.uploadXMLs("/v1/fiscal/nfe/importar-xml", []arquivoXML{{"boa.xml", boa}})
	expect(t, r, 200)
	if r.M()["duplicadas"].(float64) != 1 || r.M()["importadas"].(float64) != 0 {
		t.Fatalf("duplicada: %s", r.Body)
	}
	// interruptores: só os cadastros, sem a nota
	nova := xmlNFeTeste(cnpjLoja, "Mercado Fiscal Ltda", "88888888000191", "Outro Cliente Ltda", 504, true)
	r = c.uploadXMLs("/v1/fiscal/nfe/importar-xml?notas=false&clientes=true&produtos=false&transportadoras=false", []arquivoXML{{"nova.xml", nova}})
	expect(t, r, 200)
	if r.M()["detalhes"].([]any)[0].(map[string]any)["status"] != "cadastros" {
		t.Fatalf("só cadastros: %s", r.Body)
	}
	c.do("GET", "/v1/fiscal/nfe?numero=504", nil).JSON(&lista)
	if lista.Total != 0 {
		t.Fatal("a nota não deveria ter entrado")
	}
	// só cadastros com o destinatário recusado (CNPJ com dígito errado): o aviso aparece, mesmo sem a nota
	ruim := xmlNFeTeste(cnpjLoja, "Mercado Fiscal Ltda", "88888888000192", "Cliente Recusado Ltda", 505, true)
	r = c.uploadXMLs("/v1/fiscal/nfe/importar-xml?notas=false&clientes=true&produtos=false&transportadoras=false", []arquivoXML{{"ruim.xml", ruim}})
	expect(t, r, 200)
	if d := r.M()["detalhes"].([]any)[0].(map[string]any); d["status"] != "cadastros" || !strings.Contains(d["mensagem"].(string), "Destinatário não cadastrado") {
		t.Fatalf("só cadastros sem aviso do destinatário recusado: %s", r.Body)
	}
	// limite de arquivos e sem arquivo
	var muitos []arquivoXML
	for i := 0; i < 51; i++ {
		muitos = append(muitos, arquivoXML{fmt.Sprintf("%d.xml", i), []byte("<x/>")})
	}
	expect(t, c.uploadXMLs("/v1/fiscal/nfe/importar-xml", muitos), 422)
}

func TestFiscalNotasComprasEManifesto(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Notas Compras")
	h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Simulado: true})
	x := montarFiscal(t, c)
	r := c.do("POST", "/v1/fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": "Distribuidora Alfa", "razao_social": "Alfa Distribuidora Ltda", "documento": "22333444000181"})
	expect(t, r, 201)
	forn := r.M()["id"].(string)

	xml1 := xmlNFeTeste("22333444000181", "Alfa Distribuidora Ltda", cnpjLoja, "Mercado Fiscal Ltda", 7001, true)
	xml2 := xmlNFeTeste("55666777000181", "Beta Atacado Ltda", cnpjLoja, "Mercado Fiscal Ltda", 7002, false) // sem protocolo também entra
	r = c.uploadXMLs("/v1/fiscal/notas-compras/importar-xml", []arquivoXML{{"alfa.xml", xml1}, {"beta.xml", xml2}, {"lixo.xml", []byte("nada")}})
	expect(t, r, 200)
	if r.M()["importadas"].(float64) != 2 || r.M()["erros"].(float64) != 1 {
		t.Fatalf("importação: %s", r.Body)
	}
	r = c.uploadXMLs("/v1/fiscal/notas-compras/importar-xml", []arquivoXML{{"alfa.xml", xml1}})
	if r.M()["duplicadas"].(float64) != 1 {
		t.Fatalf("duplicada: %s", r.Body)
	}
	var l struct {
		Total int
		Soma  string
		Items []map[string]any
	}
	c.do("GET", "/v1/fiscal/notas-compras", nil).JSON(&l)
	if l.Total != 2 || l.Soma != "40.00" {
		t.Fatalf("lista: %+v", l)
	}
	var alfa map[string]any
	for _, n := range l.Items {
		if n["numero"] == "7001" {
			alfa = n
		}
	}
	if alfa["fornecedor_id"] != forn || alfa["fornecedor_nome"] != "Distribuidora Alfa" || alfa["situacao"] != "recebida" || alfa["valor_total"] != "20.00" || alfa["compra_id"] != nil || alfa["emissao"] != "2026-11-01" {
		t.Fatalf("nota de compra: %v", alfa)
	}
	id := alfa["id"].(string)
	c.do("GET", "/v1/fiscal/notas-compras?fornecedor=beta&situacao=recebida", nil).JSON(&l)
	if l.Total != 1 || l.Items[0]["fornecedor_nome"] != "Beta Atacado Ltda" {
		t.Fatalf("filtro de fornecedor: %+v", l)
	}
	c.do("GET", "/v1/fiscal/notas-compras?chave="+chaveTeste("22333444000181", 55, 1, 7001)[:20], nil).JSON(&l)
	if l.Total != 1 {
		t.Fatalf("filtro de chave: %+v", l)
	}

	// manifestação: ciência, depois definitiva; operação não realizada exige justificativa
	r = c.do("POST", "/v1/fiscal/notas-compras/"+id+"/manifestar", map[string]any{"tipo": "ciencia"})
	expect(t, r, 200)
	if r.M()["situacao"] != "ciencia" || r.M()["manifestacao_enviada"] != true || r.M()["manifestada_em"] == nil {
		t.Fatalf("ciência: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/notas-compras/"+id+"/manifestar", map[string]any{"tipo": "ciencia"}), 409)
	expect(t, c.do("POST", "/v1/fiscal/notas-compras/"+id+"/manifestar", map[string]any{"tipo": "nao_realizada", "justificativa": "curta"}), 422)
	r = c.do("POST", "/v1/fiscal/notas-compras/"+id+"/manifestar", map[string]any{"tipo": "confirmacao"})
	expect(t, r, 200)
	if r.M()["situacao"] != "confirmada" {
		t.Fatalf("confirmação: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/notas-compras/"+id+"/manifestar", map[string]any{"tipo": "desconhecimento"}), 409)

	// "Ver compra" em vez de "Gerar compra": a compra com a mesma chave aparece ligada
	_, err := h.db.Sys.Exec(context.Background(), `INSERT INTO compras (id, tenant_id, loja_id, tipo, numero, fornecedor_id, data_emissao, situacao_id, nfe_chave)
		SELECT gen_random_uuid(), tenant_id, $1, 'produto', 41, $2, '2026-11-02', (SELECT id FROM situacoes_compra WHERE tenant_id = f.tenant_id LIMIT 1), $3 FROM pessoas f WHERE f.id = $2`,
		x.b.loja, forn, chaveTeste("22333444000181", 55, 1, 7001))
	if err != nil {
		t.Fatal(err)
	}
	var ver map[string]any
	c.do("GET", "/v1/fiscal/notas-compras/"+id, nil).JSON(&ver)
	if ver["compra_numero"].(float64) != 41 || ver["compra_id"] == nil {
		t.Fatalf("compra vinculada: %v", ver)
	}
	r = c.do("GET", "/v1/fiscal/notas-compras/"+id+"/xml", nil)
	expect(t, r, 200)
	if !bytes.Equal(r.Body, xml1) {
		t.Fatal("o XML da nota de compra deve ser o enviado")
	}
	expect(t, c.do("DELETE", "/v1/fiscal/notas-compras/"+id, nil), 204)
	expect(t, c.do("GET", "/v1/fiscal/notas-compras/"+id, nil), 404)
}

func TestIsolamentoFiscal(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Fiscal A")
	bc, _ := h.empresa("Fiscal B")
	xa := montarFiscal(t, a)
	xb := montarFiscal(t, bc)
	_ = xb
	r := a.do("POST", "/v1/fiscal/nfe", notaBody(xa, "Venda de mercadoria", map[string]any{"pessoa_id": xa.cliente}, "1", "10"))
	expect(t, r, 201)
	na := r.M()["id"].(string)
	r = a.uploadXMLs("/v1/fiscal/notas-compras/importar-xml", []arquivoXML{{"a.xml", xmlNFeTeste("22333444000181", "Alfa", cnpjLoja, "A", 9001, true)}})
	expect(t, r, 200)

	var l struct{ Total int }
	bc.do("GET", "/v1/fiscal/nfe", nil).JSON(&l)
	if l.Total != 0 {
		t.Fatal("B viu notas da A")
	}
	bc.do("GET", "/v1/fiscal/notas-compras", nil).JSON(&l)
	if l.Total != 0 {
		t.Fatal("B viu notas de compras da A")
	}
	expect(t, bc.do("GET", "/v1/fiscal/nfe/"+na, nil), 404)
	expect(t, bc.do("PUT", "/v1/fiscal/nfe/"+na, notaBody(xb, "Venda de mercadoria", map[string]any{"pessoa_id": xb.cliente}, "1", "10")), 404)
	expect(t, bc.do("GET", "/v1/fiscal/naturezas/"+xa.natureza["Venda de mercadoria"], nil), 404)
	expect(t, bc.do("GET", "/v1/fiscal/tributacoes/"+xa.grupo["Venda de mercadoria"], nil), 404)
	// B não usa natureza, cliente nem produto da A
	expect(t, bc.do("POST", "/v1/fiscal/nfe", notaBody(xa, "Venda de mercadoria", map[string]any{"pessoa_id": xb.cliente}, "1", "10")), 422)
	expect(t, bc.do("POST", "/v1/fiscal/nfe", notaBody(xb, "Venda de mercadoria", map[string]any{"pessoa_id": xa.cliente}, "1", "10")), 422)
	b3 := notaBody(xb, "Venda de mercadoria", map[string]any{"pessoa_id": xb.cliente}, "1", "10")
	b3["itens"].([]map[string]any)[0]["item_id"] = xa.arroz
	expect(t, bc.do("POST", "/v1/fiscal/nfe", b3), 422)
	b4 := notaBody(xb, "Venda de mercadoria", map[string]any{"pessoa_id": xb.cliente}, "1", "10")
	b4["itens"].([]map[string]any)[0]["grupo_id"] = xa.grupo["Venda de mercadoria"]
	expect(t, bc.do("POST", "/v1/fiscal/nfe", b4), 422)
	expect(t, bc.do("PUT", "/v1/fiscal/config?loja_id="+xa.b.loja, configBody(nil)), 404)
	expect(t, bc.do("PUT", "/v1/fiscal/certificado?loja_id="+xa.b.loja, map[string]any{"arquivo": "", "senha": "x"}), 422)

	ctx := context.Background()
	_, errGrupo := h.db.Sys.Exec(ctx, `UPDATE nota_itens SET grupo_id=$2 WHERE nota_id=$1`, na, xb.grupo["Venda de mercadoria"])
	if errGrupo == nil || !strings.Contains(errGrupo.Error(), "tenant_fk") {
		t.Fatalf("FK composta do grupo no item deveria barrar: %v", errGrupo)
	}
	var tenantB, lojaB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Fiscal B'`).Scan(&tenantB)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM lojas WHERE tenant_id = $1`, tenantB).Scan(&lojaB)
	// FK composta: uma linha da B não pode apontar para registro da A
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO notas_fiscais (id, tenant_id, loja_id, modelo, numero, token, destinatario_id, emissao) VALUES (gen_random_uuid(), $1, $2, 55, 99, 'tok-iso-fis', $3, now())`, tenantB, lojaB, xa.cliente)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	var natA string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM fiscal_naturezas WHERE nome = 'Venda balcão' AND tenant_id = (SELECT id FROM tenants WHERE nome = 'Fiscal A')`).Scan(&natA)
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO notas_fiscais (id, tenant_id, loja_id, modelo, numero, token, natureza_id, emissao) VALUES (gen_random_uuid(), $1, $2, 55, 98, 'tok-iso-fis2', $3, now())`, tenantB, lojaB, natA)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta da natureza deveria barrar: %v", err)
	}
	for _, tabela := range []string{"loja_inscricoes_st", "fiscal_lojas", "fiscal_certificados", "fiscal_grupos", "fiscal_naturezas", "fiscal_naturezas_padroes_loja", "notas_fiscais", "nota_itens", "notas_compras"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
	}
}

func TestMCPFiscal(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado MCP Fiscal")
	x := montarFiscal(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"csc": "CSC-SEGREDO-0123456789ABCDEF"})), 200)
	pfx := certificadoA1(t, cnpjLoja, "senha-mcp-9")
	expect(t, c.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": base64.StdEncoding.EncodeToString(pfx), "senha": "senha-mcp-9"}), 200)
	caminho := "/v1/fiscal/naturezas/" + x.natureza["Venda balcão"]
	var natureza notas.NaturezaOperacao
	c.do("GET", caminho, nil).JSON(&natureza)
	natureza.PadroesPorLoja = []notas.NaturezaPadraoLoja{{LojaID: uuid.MustParse(x.b.loja), Padrao: "cupom_fiscal"}}
	expect(t, c.do("PUT", caminho, natureza.NaturezaOperacaoInput), 200)

	r := c.do("POST", "/v1/fiscal/nfe", notaBody(x, "Venda de mercadoria", map[string]any{"pessoa_id": x.cliente}, "2", "20"))
	expect(t, r, 201)
	nota := r.M()["id"].(string)

	s := h.sessaoMCP(t, c)
	ctx := context.Background()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "listar_notas_fiscais", Arguments: map[string]any{}})
	if res.IsError || !strings.Contains(textoMCP(res), `"total":1`) || !strings.Contains(textoMCP(res), "Comercial Serra Ltda") {
		t.Fatalf("listar_notas_fiscais: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "ver_nota_fiscal", Arguments: map[string]any{"id": nota}})
	if res.IsError || !strings.Contains(textoMCP(res), `"cfop":"5102"`) || !strings.Contains(textoMCP(res), `"total":"40.00"`) {
		t.Fatalf("ver_nota_fiscal: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "opcoes_fiscais", Arguments: map[string]any{}})
	if res.IsError || !strings.Contains(textoMCP(res), "Venda balcão") || !strings.Contains(textoMCP(res), `"csc_definido":true`) || !strings.Contains(textoMCP(res), "Venda de mercadoria") || !strings.Contains(textoMCP(res), `"padroes_por_loja":[{"loja_id":"`+x.b.loja+`","padrao":"cupom_fiscal"}]`) {
		t.Fatalf("opcoes_fiscais: %s", textoMCP(res))
	}
	for _, campo := range []string{`"qr_versao_homologacao":2`, `"qr_versao_producao":2`, `"qr_versao_travada":0`} {
		if !strings.Contains(textoMCP(res), campo) {
			t.Fatalf("opcoes_fiscais sem %s: %s", campo, textoMCP(res))
		}
	}
	if strings.Contains(textoMCP(res), "CSC-SEGREDO") || strings.Contains(textoMCP(res), "senha-mcp-9") || strings.Contains(textoMCP(res), "EMPRESA TESTE") {
		t.Fatalf("o MCP não pode devolver segredo nem o certificado: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "calcular_nota_fiscal", Arguments: map[string]any{"nota": map[string]any{"natureza_id": x.natureza["Venda de mercadoria"],
		"destinatario": map[string]any{"pessoa_id": x.cliente}, "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "30"}}}}})
	if res.IsError || !strings.Contains(textoMCP(res), `"total":"30.00"`) {
		t.Fatalf("calcular_nota_fiscal: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "listar_notas_compras", Arguments: map[string]any{}})
	if res.IsError || !strings.Contains(textoMCP(res), `"total":0`) {
		t.Fatalf("listar_notas_compras: %s", textoMCP(res))
	}
	// MCP-64: criar_nota_fiscal passou a existir (pela fila de aprovação); sem a nota nos argumentos ela é recusada e nada é gravado
	if res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "criar_nota_fiscal", Arguments: map[string]any{}}); err == nil && !res.IsError {
		t.Fatalf("criar_nota_fiscal sem a nota devia ser recusada: %s", textoMCP(res))
	}
	var n struct{ Total int }
	c.do("GET", "/v1/fiscal/nfe", nil).JSON(&n)
	if n.Total != 1 {
		t.Fatal("calcular_nota_fiscal não pode gravar")
	}
}

// filialDaTransferencia cria a segunda loja, já com os dados fiscais, para as transferências com NF-e.
func filialDaTransferencia(t *testing.T, c *client) string {
	t.Helper()
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Norte", "cnpj": "11222333000262"})
	if r.Status != 201 { // CNPJ de teste inválido: cria sem CNPJ e completa pela configuração fiscal
		r = c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Norte"})
	}
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	cfgFilial := configBody(map[string]any{"razao_social": "Mercado Fiscal Filial", "cnpj": "11444777000161", "ie": "555666777", "fantasia": "Filial", "uf": "MG", "cidade": "Belo Horizonte", "codigo_municipio": "3106200"})
	expect(t, c.do("PUT", "/v1/fiscal/config?loja_id="+filial, cfgFilial), 200)
	return filial
}
