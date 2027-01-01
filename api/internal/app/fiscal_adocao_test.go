package app_test

// X-09d: «Adotar» na conciliação da chave divergente (539). O XML da outra chave vem da SEFAZ (distribuição por chave) e só vira a nota
// se, depois de remontado a partir do infNFe conferido, for idêntico ao que o Nitrous geraria (fora Id/cNF/cDV/dhEmi/dhSaiEnt/tpEmis/
// dhCont/xJust/infRespTec), estiver assinado com o A1 da loja e bater com o protocolo da consulta. Cada ataque das revisões da X-09c
// tem um teste aqui; nenhuma chamada vai à SEFAZ real.

import (
	"context"
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/beevik/etree"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/br"
)

// roteiroAdocao é a SEFAZ roteirizada que também entrega o XML pela chave (distribuição).
type roteiroAdocao struct {
	*sefazRoteiro
	baixar   func(cnpj, chave string) (fiscal.Distribuicao, error)
	baixadas atomic.Int32
}

func (r *roteiroAdocao) BaixarXMLPorChave(_ context.Context, cnpj, chave string) (fiscal.Distribuicao, error) {
	r.baixadas.Add(1)
	if r.baixar != nil {
		return r.baixar(cnpj, chave)
	}
	return fiscal.Distribuicao{CStat: 137, Motivo: "Nenhum documento localizado"}, nil
}

const cscAdocao = "12345678901234567890123456789012"

type adocao struct {
	t      *testing.T
	h      *harness
	c      *client
	x      cenarioFiscal
	f      *roteiroAdocao
	cert   *sefaz.Certificado
	modelo int
	id     string
	n99    fiscal.Nota // a nota enviada, com o cNF da "outra chave"
	chave  string      // a chave que a SEFAZ diz ter
	// consulta é o que a SEFAZ responde à consulta da outra chave.
	consulta   fiscal.Retorno
	recebidoEm string
	protocolo  string
}

func novaAdocao(t *testing.T, nome string, modelo int) *adocao {
	t.Helper()
	a := &adocao{t: t, modelo: modelo, f: &roteiroAdocao{sefazRoteiro: novoRoteiro()}, protocolo: "135260000009999", recebidoEm: time.Now().Add(-2 * time.Minute).Format(time.RFC3339)}
	fab := func(sefaz.Config) (fiscal.Emissor, error) { return a.f, nil }
	a.h, a.c, a.x = cenarioEmissao(t, nome, fab, false)
	senha := "senha-adocao-77"
	pfx := certificadoA1(t, cnpjLoja, senha)
	expect(t, a.c.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": base64.StdEncoding.EncodeToString(pfx), "senha": senha}), 200)
	var err error
	if a.cert, err = sefaz.CarregarA1(pfx, senha); err != nil {
		t.Fatal(err)
	}
	a.h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Fabrica: fab, Mail: a.h.app.Mail, AppURL: "https://erp.nitrous.test", IntervaloAdocao: -1})
	if modelo == 65 {
		expect(t, a.c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"csc": cscAdocao})), 200)
	}
	a.f.autorizarFn = func(n fiscal.Nota) (fiscal.Retorno, error) {
		n.CodigoNumerico = "99999999"
		a.n99 = n
		a.chave, _, _ = sefaz.GerarChave(n)
		a.consulta = fiscal.Retorno{CStat: 100, Chave: a.chave, Protocolo: a.protocolo}
		a.f.consultarFn = func(k string) (fiscal.Retorno, error) {
			if k != a.chave {
				return fiscal.Retorno{CStat: 217, Chave: k}, nil
			}
			return a.consulta, nil
		}
		return fiscal.Retorno{CStat: 539, XMotivo: "Duplicidade [chNFe:" + a.chave + "]"}, nil
	}
	if modelo == 65 {
		r := a.c.do("POST", "/v1/fiscal/nfce", map[string]any{"natureza_id": a.x.natureza["Venda balcão"], "itens": []map[string]any{{"item_id": a.x.arroz, "quantidade": "2", "valor_unit": "20,00"}}, "pagamentos": []map[string]any{{"meio": "01", "valor": "40.00"}}})
		expect(t, r, 201)
		a.id = r.M()["id"].(string)
	} else {
		a.id = novaNFe(t, a.c, a.x, nil)["id"].(string)
	}
	rota := "/v1/fiscal/nfe/"
	if modelo == 65 {
		rota = "/v1/fiscal/nfce/"
	}
	expect(t, a.c.do("POST", rota+a.id+"/emitir", nil), 409)
	n := a.nota()
	if dv, _ := n["divergencia"].(map[string]any); n["emissao_incerta"] != true || dv == nil || dv["chave_sefaz"] != a.chave {
		t.Fatalf("a nota deveria esperar a conciliação com a chave %s: %v", a.chave, n)
	}
	return a
}

func (a *adocao) rota() string {
	if a.modelo == 65 {
		return "/v1/fiscal/nfce/"
	}
	return "/v1/fiscal/nfe/"
}

func (a *adocao) nota() map[string]any {
	a.t.Helper()
	r := a.c.do("GET", a.rota()+a.id, nil)
	expect(a.t, r, 200)
	return r.M()
}

func (a *adocao) adotar() resp {
	return a.c.do("POST", a.rota()+a.id+"/conciliar", map[string]any{"acao": "adotar"})
}

// nfeAssinada monta o <NFe> da outra chave: o mesmo documento que o Nitrous enviaria (cNF 99999999), alterado por mutar ANTES de assinar,
// assinado por cert (e, na NFC-e, com o infNFeSupl feito com o CSC dado).
func (a *adocao) nfeAssinada(mutar func(inf *etree.Element), cert *sefaz.Certificado, csc string) *etree.Element {
	a.t.Helper()
	xml, _, err := sefaz.GerarXML(a.n99)
	if err != nil {
		a.t.Fatal(err)
	}
	doc := etree.NewDocument()
	if err := doc.ReadFromBytes(xml); err != nil {
		a.t.Fatal(err)
	}
	if mutar != nil {
		mutar(doc.Root().SelectElement("infNFe"))
	}
	b, _ := doc.WriteToBytes()
	assinado, err := cert.Assinar(b, "infNFe")
	if err != nil {
		a.t.Fatal(err)
	}
	d2 := etree.NewDocument()
	if err := d2.ReadFromBytes(assinado); err != nil {
		a.t.Fatal(err)
	}
	nfe := d2.Root()
	if a.modelo == 65 {
		qrURL, consURL, err := sefaz.URLsConsultaNFCe("SP", fiscal.Homologacao)
		if err != nil {
			a.t.Fatal(err)
		}
		qr, err := sefaz.QRCode(a.chave, fiscal.Homologacao, sefaz.ConfigNFCe{IDToken: 1, CSC: csc, URLQRCode: qrURL, URLConsulta: consURL})
		if err != nil {
			a.t.Fatal(err)
		}
		sup := etree.NewElement("infNFeSupl")
		sup.CreateElement("qrCode").SetText(qr)
		sup.CreateElement("urlChave").SetText(consURL)
		nfe.InsertChildAt(1, sup)
	}
	return nfe
}

func (a *adocao) digest(nfe *etree.Element) string {
	d := nfe.FindElement("./Signature/SignedInfo/Reference/DigestValue")
	if d == nil {
		a.t.Fatal("sem DigestValue")
	}
	return d.Text()
}

func (a *adocao) protXML(digVal, dhRecbto, motivo string) string {
	return `<protNFe versao="4.00"><infProt><tpAmb>2</tpAmb><verAplic>SVRS</verAplic><chNFe>` + a.chave + `</chNFe><dhRecbto>` + dhRecbto + `</dhRecbto><nProt>` + a.protocolo +
		`</nProt><digVal>` + digVal + `</digVal><cStat>100</cStat><xMotivo>` + motivo + `</xMotivo></infProt></protNFe>`
}

func xmlDe(e *etree.Element) string {
	d := etree.NewDocument()
	d.SetRoot(e.Copy())
	s, _ := d.WriteToString()
	return s
}

func procDe(nfe *etree.Element, prot string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><nfeProc xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00">` + xmlDe(nfe) + prot + `</nfeProc>`
}

// servir faz a distribuição entregar proc e a consulta confirmar a chave com o protocolo consultaProt.
func (a *adocao) servir(proc, consultaProt string) {
	a.f.baixar = func(cnpj, chave string) (fiscal.Distribuicao, error) {
		if chave != a.chave || cnpj != cnpjLoja {
			a.t.Errorf("a distribuição foi pedida com cnpj %s e chave %s", cnpj, chave)
		}
		return fiscal.Distribuicao{CStat: 138, Documentos: []fiscal.DocumentoDFe{{NSU: "000000000000001", Schema: "procNFe_v4.00.xsd", XML: []byte(proc)}}}, nil
	}
	a.consulta.XMLResposta = []byte(`<retConsSitNFe xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00">` + consultaProt + `</retConsSitNFe>`)
}

// legitima serve o documento correto (mutar mexe no infNFe antes da assinatura, ex.: dhEmi e dhSaiEnt).
func (a *adocao) legitima(mutar func(*etree.Element)) *etree.Element {
	nfe := a.nfeAssinada(mutar, a.cert, cscAdocao)
	prot := a.protXML(a.digest(nfe), a.recebidoEm, "Autorizado o uso da NF-e")
	a.servir(procDe(nfe, prot), prot)
	return nfe
}

// recusada confere 422 com o texto esperado e que a nota continua esperando a conciliação, sem nada gravado.
func (a *adocao) recusada(trecho string) resp {
	a.t.Helper()
	r := a.adotar()
	expect(a.t, r, 422)
	if !strings.Contains(string(r.Body), trecho) {
		a.t.Fatalf("a recusa deveria citar %q: %s", trecho, r.Body)
	}
	a.intacta()
	return r
}

func (a *adocao) intacta() {
	a.t.Helper()
	esperaNenhumProcGravado(a.t, a.h, a.id)
	n := a.nota()
	if n["status"] != "rascunho" || n["emissao_incerta"] != true || n["divergencia"] == nil || n["chave"] == a.chave {
		a.t.Fatalf("a nota deveria continuar aguardando a conciliação, com a chave original: %v", n)
	}
}

func setTexto(inf *etree.Element, caminho, valor string) {
	e := inf.FindElement(caminho)
	if e == nil {
		panic("sem " + caminho)
	}
	e.SetText(valor)
}

func TestFiscalAdotarNFeConfereTudoERemontaOProc(t *testing.T) {
	a := novaAdocao(t, "Mercado Adotar NFe", 55)
	dhEmi := time.Now().In(br.Fuso).Add(-30 * time.Second).Format(time.RFC3339)
	dhSai := time.Now().In(br.Fuso).Add(2 * time.Hour).Format(time.RFC3339)
	nfe := a.nfeAssinada(func(inf *etree.Element) {
		ide := inf.SelectElement("ide")
		ide.SelectElement("dhEmi").SetText(dhEmi)
		sai := etree.NewElement("dhSaiEnt")
		sai.SetText(dhSai)
		for i, tk := range ide.Child {
			if e, ok := tk.(*etree.Element); ok && e.Tag == "dhEmi" {
				ide.InsertChildAt(i+1, sai)
				break
			}
		}
	}, a.cert, cscAdocao)
	// O arquivo recebido traz um protocolo cujo texto livre difere do da consulta e um nfeProc com atributo/enfeites: nada disso é gravado.
	protConsulta := a.protXML(a.digest(nfe), a.recebidoEm, "Autorizado o uso da NF-e")
	protArquivo := a.protXML(a.digest(nfe), a.recebidoEm, "TEXTO DO ARQUIVO")
	a.servir(procDe(nfe, protArquivo), protConsulta)

	antes := a.nota()
	r := a.adotar()
	expect(t, r, 200)
	n := r.M()["nota"].(map[string]any)
	if n["status"] != "autorizada" || n["chave"] != a.chave || n["protocolo"] != a.protocolo || n["emissao_incerta"] != false || n["numero"] != antes["numero"] || n["divergencia"] != nil || n["cstat"] != float64(100) {
		t.Fatalf("a nota deveria ser a da outra chave, mesma numeração: %s", r.Body)
	}
	if !strings.Contains(r.M()["orientacao"].(string), a.chave) {
		t.Fatalf("a orientação deveria citar a chave: %s", r.Body)
	}
	// emissão e saída vêm do XML; o recebimento, da consulta
	var emissao, saida, recebida time.Time
	var xml, simulado any
	var recibo *string
	if err := a.h.db.Sys.QueryRow(context.Background(), `SELECT emissao, data_saida, autorizada_em, xml, simulado, xml_enviado FROM notas_fiscais WHERE id=$1`, a.id).Scan(&emissao, &saida, &recebida, &xml, &simulado, &recibo); err != nil {
		t.Fatal(err)
	}
	if esperado, _ := time.Parse(time.RFC3339, dhEmi); !emissao.Equal(esperado) {
		t.Fatalf("a emissão deveria ser a do XML: %v != %v", emissao, esperado)
	}
	if esperado, _ := time.Parse(time.RFC3339, dhSai); !saida.Equal(esperado) {
		t.Fatalf("a saída deveria ser a do XML: %v != %v", saida, esperado)
	}
	if esperado, _ := time.Parse(time.RFC3339, a.recebidoEm); !recebida.Equal(esperado) {
		t.Fatalf("o recebimento deveria ser o da consulta: %v != %v", recebida, esperado)
	}
	if recibo != nil || simulado != false {
		t.Fatalf("recibo/xml enviado deveriam ter sido limpos (%v) e a nota não é simulada (%v)", recibo, simulado)
	}
	// o XML guardado é o remontado: protocolo da consulta, sem o texto livre do arquivo, e se reconfere sozinho
	guardado := xml.(string)
	if !strings.Contains(guardado, "Autorizado o uso da NF-e") || strings.Contains(guardado, "TEXTO DO ARQUIVO") || strings.Contains(guardado, "<!--") || strings.Count(guardado, "<protNFe") != 1 || !strings.Contains(guardado, "<nfeProc") {
		t.Fatalf("nfeProc remontado inesperado: %s", guardado)
	}
	d := etree.NewDocument()
	if err := d.ReadFromBytes([]byte(guardado)); err != nil || len(d.Root().ChildElements()) != 2 {
		t.Fatalf("o XML guardado deveria ter só NFe e protNFe: %v", err)
	}
	// o DANFE e o XML da API refletem a nota adotada
	var danfe map[string]any
	expect(t, a.c.do("GET", "/v1/fiscal/nfe/"+a.id+"/danfe", nil), 200)
	a.c.do("GET", "/v1/fiscal/nfe/"+a.id+"/danfe", nil).JSON(&danfe)
	emitida, err := time.Parse(time.RFC3339, danfe["emissao"].(string))
	if danfe["chave"] != a.chave || danfe["protocolo"] != a.protocolo || danfe["status"] != "autorizada" || err != nil || emitida.In(br.Fuso).Format(time.RFC3339) != dhEmi {
		t.Fatalf("o DANFE deveria refletir a nota adotada: %v", danfe)
	}
	if !slices.Contains(acoesDaNota(t, a.c, a.id), "conciliada_adotada") {
		t.Fatal("a adoção deveria ficar na auditoria")
	}
	// já resolvida
	expect(t, a.adotar(), 409)
	expect(t, a.c.do("POST", "/v1/fiscal/nfe/"+a.id+"/conciliar", map[string]any{"acao": "desistir"}), 409)
}

// Um XML autêntico e assinado por nós, mas de OUTRA operação, é recusado com o resumo do que difere (os achados das três revisões).
func TestFiscalAdotarRecusaOutroCabecalhoEImpostos(t *testing.T) {
	a := novaAdocao(t, "Mercado Adotar Diferencas", 55)
	casos := []struct {
		nome, trecho string
		mutar        func(*etree.Element)
	}{
		{"natOp", "ide/natOp", func(i *etree.Element) { setTexto(i, "ide/natOp", "Outra operação") }},
		{"tpNF", "ide/tpNF", func(i *etree.Element) { setTexto(i, "ide/tpNF", "0") }},
		{"CST/CSOSN", "ICMS", func(i *etree.Element) {
			if e := i.FindElement("det/imposto/ICMS/*/CSOSN"); e != nil {
				e.SetText("500")
			} else {
				setTexto(i, "det/imposto/ICMS/*/CST", "40")
			}
		}},
		{"pagamento", "pag", func(i *etree.Element) { setTexto(i, "pag/detPag/tPag", "17") }},
		{"transporte", "transp/modFrete", func(i *etree.Element) { setTexto(i, "transp/modFrete", "1") }},
		{"informações adicionais", "infAdic/infCpl", func(i *etree.Element) {
			i.FindElement("infAdic/infCpl").SetText(i.FindElement("infAdic/infCpl").Text() + " EXTRA")
		}},
		{"destinatário", "dest/xNome", func(i *etree.Element) { setTexto(i, "dest/xNome", "Outro Destinatario SA") }},
		{"emitente", "emit/IE", func(i *etree.Element) { setTexto(i, "emit/IE", "999888777") }},
		{"total", "total/ICMSTot/vNF", func(i *etree.Element) { setTexto(i, "total/ICMSTot/vNF", "99.00") }},
		{"grupo a mais", "existe só no XML da SEFAZ", func(i *etree.Element) { i.CreateElement("infIntermed") }},
	}
	for _, cs := range casos {
		nfe := a.nfeAssinada(cs.mutar, a.cert, cscAdocao)
		prot := a.protXML(a.digest(nfe), a.recebidoEm, "Autorizado o uso da NF-e")
		a.servir(procDe(nfe, prot), prot)
		r := a.recusada(cs.trecho)
		if !strings.Contains(string(r.Body), "diferenca_01") || !strings.Contains(string(r.Body), "SEFAZ") {
			t.Fatalf("%s: a recusa deveria trazer o resumo das diferenças: %s", cs.nome, r.Body)
		}
	}
	// vários campos de uma vez: todos aparecem no resumo
	nfe := a.nfeAssinada(func(i *etree.Element) {
		setTexto(i, "ide/natOp", "Outra")
		setTexto(i, "ide/tpNF", "0")
		setTexto(i, "pag/detPag/tPag", "17")
	}, a.cert, cscAdocao)
	prot := a.protXML(a.digest(nfe), a.recebidoEm, "Autorizado o uso da NF-e")
	a.servir(procDe(nfe, prot), prot)
	r := a.recusada("3 diferenças")
	for _, c := range []string{"ide/natOp", "ide/tpNF", "pag/detPag/tPag"} {
		if !strings.Contains(string(r.Body), c) {
			t.Fatalf("o resumo deveria citar %s: %s", c, r.Body)
		}
	}
	if !slices.Contains(acoesDaNota(t, a.c, a.id), "adocao_recusada") {
		t.Fatal("a recusa deveria ficar na auditoria")
	}
	// o que pode diferir não impede a adoção: o mesmo documento, só com outro cNF, dhEmi e infRespTec, é aceito
	nfe = a.nfeAssinada(func(i *etree.Element) {
		i.SelectElement("ide").SelectElement("dhEmi").SetText(time.Now().In(br.Fuso).Add(-time.Minute).Format(time.RFC3339))
		rt := i.CreateElement("infRespTec")
		rt.CreateElement("CNPJ").SetText("11444777000161")
		rt.CreateElement("xContato").SetText("Outro responsavel")
		rt.CreateElement("email").SetText("rt@nitrous.test")
		rt.CreateElement("fone").SetText("1130000000")
	}, a.cert, cscAdocao)
	prot = a.protXML(a.digest(nfe), a.recebidoEm, "Autorizado o uso da NF-e")
	a.servir(procDe(nfe, prot), prot)
	expect(t, a.adotar(), 200)
}

// Conteúdo fora do infNFe: comentário (inclusive um qrCode escondido), segunda raiz, protNFe a mais, DTD, dhRecbto forjado e digVal trocado.
func TestFiscalAdotarRecusaConteudoForaDoInfNFe(t *testing.T) {
	a := novaAdocao(t, "Mercado Adotar Fora", 55)
	nfe := a.nfeAssinada(nil, a.cert, cscAdocao)
	dig := a.digest(nfe)
	prot := a.protXML(dig, a.recebidoEm, "Autorizado o uso da NF-e")
	ok := procDe(nfe, prot)

	// comentário com um qrCode "oficial" dentro do nfeProc, do NFe e do infNFe
	a.servir(strings.Replace(ok, "</nfeProc>", "<!-- <qrCode>https://falso/qr?p=1</qrCode> --></nfeProc>", 1), prot)
	a.recusada("comentário")
	c1 := a.nfeAssinada(nil, a.cert, cscAdocao)
	c1.AddChild(etree.NewComment(" <qrCode>forjado</qrCode> "))
	a.servir(procDe(c1, prot), prot)
	a.recusada("comentário")
	c2 := a.nfeAssinada(func(i *etree.Element) { i.AddChild(etree.NewComment("<qrCode>forjado</qrCode>")) }, a.cert, cscAdocao)
	p2 := a.protXML(a.digest(c2), a.recebidoEm, "Autorizado o uso da NF-e")
	a.servir(procDe(c2, p2), p2)
	a.recusada("comentário")

	// segunda raiz
	a.servir(ok+`<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00"><NFe/></nfeProc>`, prot)
	a.recusada("mais de uma raiz")
	// protNFe extra (o primeiro, forjado)
	forjado := a.protXML(dig, time.Now().Add(-time.Hour).Format(time.RFC3339), "FORJADO")
	a.servir(strings.Replace(ok, prot, forjado+prot, 1), prot)
	a.recusada("exatamente")
	// dhRecbto forjado no protocolo que veio no arquivo
	a.servir(procDe(nfe, a.protXML(dig, time.Now().Add(-48*time.Hour).Format(time.RFC3339), "Autorizado o uso da NF-e")), prot)
	a.recusada("dhRecbto")
	// protocolo de outro número
	a.servir(strings.Replace(ok, "<nProt>"+a.protocolo+"</nProt>", "<nProt>999999999999999</nProt>", 1), prot)
	a.recusada("nProt")
	// DTD / entidade
	a.servir(strings.Replace(ok, "<nfeProc", `<!DOCTYPE nfeProc [<!ENTITY x "y">]><nfeProc`, 1), prot)
	a.recusada("DTD")
	// protocolo da consulta com digVal de outro documento: a SEFAZ não vincula este infNFe
	a.servir(ok, a.protXML("AAAAAAAAAAAAAAAAAAAAAAAAAAA=", a.recebidoEm, "Autorizado o uso da NF-e"))
	a.recusada("digest do protocolo")
	// raiz errada e filhos soltos
	a.servir(strings.Replace(strings.Replace(ok, "<nfeProc", "<outraRaiz", 1), "</nfeProc>", "</outraRaiz>", 1), prot)
	a.recusada("raiz")
	a.servir(strings.Replace(ok, "</nfeProc>", "<extra/></nfeProc>", 1), prot)
	a.recusada("exatamente")
	// prefixo de namespace
	a.servir(strings.Replace(strings.Replace(ok, "<NFe ", "<n:NFe ", 1), "</NFe>", "</n:NFe>", 1), prot)
	a.recusada("")

	// a correta continua sendo aceita depois de todas as recusas
	a.servir(ok, prot)
	expect(t, a.adotar(), 200)
}

func TestFiscalAdotarRecusaAssinaturaInvalida(t *testing.T) {
	a := novaAdocao(t, "Mercado Adotar Assinatura", 55)

	// o conteúdo mudou depois de assinado, em um campo que a comparação ignora (dhEmi): o digest não confere
	nfe := a.nfeAssinada(nil, a.cert, cscAdocao)
	prot := a.protXML(a.digest(nfe), a.recebidoEm, "Autorizado o uso da NF-e")
	nfe.FindElement("./infNFe/ide/dhEmi").SetText(time.Now().In(br.Fuso).Add(-2 * time.Minute).Format(time.RFC3339)) // no fuso da chave: à noite, no fim do mês, em UTC já é o mês seguinte
	a.servir(procDe(nfe, prot), prot)
	a.recusada("digest de infNFe não confere")

	// SignatureValue adulterado
	nfe = a.nfeAssinada(nil, a.cert, cscAdocao)
	sv := nfe.FindElement("./Signature/SignatureValue")
	v := sv.Text()
	troca := "A"
	if v[:1] == "A" {
		troca = "B"
	}
	sv.SetText(troca + v[1:])
	prot = a.protXML(a.digest(nfe), a.recebidoEm, "Autorizado o uso da NF-e")
	a.servir(procDe(nfe, prot), prot)
	a.recusada("RSA do SignedInfo não confere")

	// assinada por outro A1 (de outra empresa/chave), com o resto perfeito
	senha := "outra-senha-55"
	outro, err := sefaz.CarregarA1(certificadoA1(t, "44555666000199", senha), senha)
	if err != nil {
		t.Fatal(err)
	}
	nfe = a.nfeAssinada(nil, outro, cscAdocao)
	prot = a.protXML(a.digest(nfe), a.recebidoEm, "Autorizado o uso da NF-e")
	a.servir(procDe(nfe, prot), prot)
	a.recusada("não é o A1 da loja")

	// sem assinatura
	nfe = a.nfeAssinada(nil, a.cert, cscAdocao)
	nfe.RemoveChild(nfe.SelectElement("Signature"))
	a.servir(procDe(nfe, prot), prot)
	a.recusada("exatamente")

	// referência a outro Id
	nfe = a.nfeAssinada(nil, a.cert, cscAdocao)
	nfe.FindElement("./Signature/SignedInfo/Reference").CreateAttr("URI", "#NFe"+chaveTeste("22333444000181", 55, 1, 9001))
	a.servir(procDe(nfe, prot), prot)
	a.recusada("assinatura")
}

func TestFiscalAdotarOutrasRecusasDaSefaz(t *testing.T) {
	a := novaAdocao(t, "Mercado Adotar Sefaz", 55)
	a.legitima(nil)

	// a distribuição não entrega o documento
	ok := a.f.baixar
	a.f.baixar = func(string, string) (fiscal.Distribuicao, error) {
		return fiscal.Distribuicao{CStat: 656, Motivo: "Consumo indevido"}, nil
	}
	expect(t, a.adotar(), 409)
	a.intacta()
	a.f.baixar = func(string, string) (fiscal.Distribuicao, error) {
		return fiscal.Distribuicao{}, fmt.Errorf("falha de rede")
	}
	expect(t, a.adotar(), 409)
	a.intacta()
	a.f.baixar = ok

	// a consulta já não a dá como autorizada (cancelada) ou falha
	guardada := a.consulta
	a.consulta = fiscal.Retorno{CStat: 101, Chave: a.chave, Protocolo: a.protocolo}
	expect(t, a.adotar(), 409)
	a.intacta()
	a.consulta = guardada

	// protocolo da consulta de outra chave
	a.consulta.XMLResposta = []byte(strings.Replace(string(a.consulta.XMLResposta), "<chNFe>"+a.chave, "<chNFe>"+chaveTeste("22333444000181", 55, 1, 9001), 1))
	a.recusada("protocolo da consulta")
	a.legitima(nil)

	// com tudo no lugar, adota (e repetir a distribuição não é mais preciso)
	expect(t, a.adotar(), 200)
}

func TestFiscalAdotarEsperaEntreTentativas(t *testing.T) {
	a := novaAdocao(t, "Mercado Adotar Espera", 55)
	a.h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Fabrica: func(sefaz.Config) (fiscal.Emissor, error) { return a.f, nil }, Mail: a.h.app.Mail, AppURL: "https://erp.nitrous.test"})
	// sem documento: a primeira tentativa consulta a SEFAZ; a segunda, logo em seguida, nem chega a ela
	expect(t, a.adotar(), 409)
	if a.f.baixadas.Load() != 1 {
		t.Fatalf("a primeira tentativa deveria baixar uma vez: %d", a.f.baixadas.Load())
	}
	r := a.adotar()
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "aguarde") || a.f.baixadas.Load() != 1 {
		t.Fatalf("a segunda tentativa deveria esperar sem ir à SEFAZ: %s (baixadas %d)", r.Body, a.f.baixadas.Load())
	}
}

func TestFiscalAdotarNFCeConfereOQRCodeComOCSC(t *testing.T) {
	a := novaAdocao(t, "Mercado Adotar NFCe", 65)

	// CSC errado no qrCode
	nfe := a.nfeAssinada(nil, a.cert, "99999999999999999999999999999999")
	prot := a.protXML(a.digest(nfe), a.recebidoEm, "Autorizado o uso da NF-e")
	a.servir(procDe(nfe, prot), prot)
	a.recusada("QR Code não confere com o CSC")

	// qrCode forjado dentro de um comentário no suplemento
	nfe = a.nfeAssinada(nil, a.cert, cscAdocao)
	nfe.SelectElement("infNFeSupl").AddChild(etree.NewComment(" <qrCode>forjado</qrCode> "))
	prot = a.protXML(a.digest(nfe), a.recebidoEm, "Autorizado o uso da NF-e")
	a.servir(procDe(nfe, prot), prot)
	a.recusada("comentário")

	// sem o suplemento
	nfe = a.nfeAssinada(nil, a.cert, cscAdocao)
	nfe.RemoveChild(nfe.SelectElement("infNFeSupl"))
	a.servir(procDe(nfe, prot), prot)
	a.recusada("exatamente")

	// URL de consulta trocada
	nfe = a.nfeAssinada(nil, a.cert, cscAdocao)
	nfe.FindElement("./infNFeSupl/urlChave").SetText("https://golpe.example/consulta")
	a.servir(procDe(nfe, prot), prot)
	a.recusada("URL de consulta")

	// a correta: o DANFE sai com o QR Code do XML remontado
	nfe = a.legitima(nil)
	r := a.adotar()
	expect(t, r, 200)
	var danfe map[string]any
	a.c.do("GET", "/v1/fiscal/nfce/"+a.id+"/danfe", nil).JSON(&danfe)
	qr := nfe.FindElement("./infNFeSupl/qrCode").Text()
	if danfe["chave"] != a.chave || danfe["qrcode"] != qr || !strings.Contains(qr, a.chave) {
		t.Fatalf("o DANFE da NFC-e deveria usar o QR Code do documento adotado: %v", danfe)
	}
}

func TestFiscalAdotarNFCeQRCodeV2DepoisDaTrocaParaV3(t *testing.T) {
	a := novaAdocao(t, "Mercado Adotar NFCe v2 antiga", 65)
	cfg := configBody(nil)
	cfg["nfce"].(map[string]any)["qr_versao_homologacao"] = 3
	expect(t, a.c.do("PUT", "/v1/fiscal/config", cfg), 200)

	nfe := a.nfeAssinada(nil, a.cert, "99999999999999999999999999999999")
	prot := a.protXML(a.digest(nfe), a.recebidoEm, "Autorizado o uso da NF-e")
	a.servir(procDe(nfe, prot), prot)
	a.recusada("QR Code não confere com o CSC")

	a.legitima(nil)
	expect(t, a.adotar(), 200)
}

func TestFiscalAdotarNFCeQRCodeV3SemCSC(t *testing.T) {
	a := novaAdocao(t, "Mercado Adotar NFCe v3", 65)
	a.h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{
		NFCeQRVersaoTravada: 3, IntervaloAdocao: -1,
		Fabrica: func(cfg sefaz.Config) (fiscal.Emissor, error) {
			if !cfg.NFCe.QRVersao3 || cfg.NFCe.CSC != "" || cfg.NFCe.IDToken != 0 {
				t.Error("emissor da NFC-e v3 deve ser montado sem CSC nem token")
			}
			return a.f, nil
		},
	})
	cfg := configBody(map[string]any{"limpar_csc": true})
	cfg["nfce"].(map[string]any)["qr_versao_homologacao"] = 3
	expect(t, a.c.do("PUT", "/v1/fiscal/config", cfg), 200)
	nfe := a.nfeAssinada(nil, a.cert, cscAdocao)
	qrURL, _, err := sefaz.URLsConsultaNFCe("SP", fiscal.Homologacao)
	if err != nil {
		t.Fatal(err)
	}
	qr := qrURL + "?p=" + a.chave + "|3|2"
	el := nfe.FindElement("./infNFeSupl/qrCode")
	prot := a.protXML(a.digest(nfe), a.recebidoEm, "Autorizado o uso da NF-e")

	el.SetText(qr + "|123")
	a.servir(procDe(nfe, prot), prot)
	a.recusada("QR Code v3 não confere")

	el.SetText(qr)
	a.servir(procDe(nfe, prot), prot)
	expect(t, a.adotar(), 200)
	danfe := a.c.do("GET", a.rota()+a.id+"/danfe", nil)
	expect(t, danfe, 200)
	if danfe.M()["qrcode"] != qr {
		t.Fatal("o DANFE deve usar o QR v3 do XML adotado")
	}
	pdf := a.c.do("GET", a.rota()+a.id+"/danfe/pdf", nil)
	expect(t, pdf, 200)
	if !strings.HasPrefix(string(pdf.Body), "%PDF-") {
		t.Fatal("esperado PDF do DANFE com o QR v3")
	}
}

func TestFiscalAdotarDenegadaESemEmissorQueBaixa(t *testing.T) {
	// chave denegada: não se adota
	d := novoDivergente(t, "Mercado Adotar Denegada", 302)
	d.emitirDivergente(t)
	expect(t, d.conciliar("adotar"), 409)
	// o emissor do roteiro simples não baixa XML pela chave
	d2 := novoDivergente(t, "Mercado Adotar Sem Baixa", 100)
	d2.emitirDivergente(t)
	r := d2.conciliar("adotar")
	expect(t, r, 409)
	if n := lerNotaJSON(t, d2.c, d2.id); n["status"] != "rascunho" || n["divergencia"] == nil {
		t.Fatalf("a nota deveria continuar aguardando: %v", n)
	}
	// e a ação continua aceitando só adotar/desistir
	expect(t, d2.conciliar("apagar"), 422)
}

func TestFiscalAdotarPermissaoIsolamentoEPessoa(t *testing.T) {
	a := novaAdocao(t, "Mercado Adotar Acesso", 55)
	a.legitima(nil)

	// outra empresa não enxerga a nota
	b, _ := a.h.empresa("Mercado Adotar Acesso B")
	expect(t, b.do("POST", "/v1/fiscal/nfe/"+a.id+"/conciliar", map[string]any{"acao": "adotar"}), 404)

	// usuário só com leitura
	loja := a.c.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"]
	g := a.c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Leitor fiscal adotar", "permissoes": []string{"fiscal.notas.ver"}})
	expect(t, g, 201)
	expect(t, a.c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Leitor Adotar", "email": "leitor-adotar@nitrous.test", "lojas": []any{loja}, "acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-leitor-adotar-1"}}), 201)
	l := a.h.anon().do("POST", "/v1/auth/login", map[string]any{"email": "leitor-adotar@nitrous.test", "senha": "senha-leitor-adotar-1"})
	expect(t, l, 200)
	leitor := &client{h: a.h, token: l.M()["access_token"].(string)}
	expect(t, leitor.do("POST", "/v1/fiscal/nfe/"+a.id+"/conciliar", map[string]any{"acao": "adotar"}), 403)

	// chave de API (mesmo com escopo de escrita e a permissão de emitir) e MCP não adotam
	regrasMCP(t, a.c, true, map[string]string{"fiscal": "liberar"}) // P-01b: o padrão fiscal é bloquear; aqui a empresa libera para testar a ferramenta
	r := a.c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Agente adotar", "escopos": []string{"mcp:read", "mcp:write"}})
	expect(t, r, 201)
	chave := r.M()["chave"].(string)
	porChave := &client{h: a.h, token: chave}
	if rr := porChave.do("POST", "/v1/fiscal/nfe/"+a.id+"/conciliar", map[string]any{"acao": "adotar"}); rr.Status != 403 && rr.Status != 401 {
		t.Fatalf("chave de API não adota: HTTP %d %s", rr.Status, rr.Body)
	}
	sessao, err := mcpSession(t, a.h, chave)
	if err != nil {
		t.Fatal(err)
	}
	defer sessao.Close()
	res, _ := sessao.CallTool(context.Background(), &mcp.CallToolParams{Name: "conciliar_nfe", Arguments: map[string]any{"id": a.id, "acao": "adotar"}})
	if res != nil && !res.IsError {
		t.Fatalf("o MCP não adota: %+v", res)
	}
	a.intacta()
	if a.f.baixadas.Load() != 0 {
		t.Fatalf("nenhuma recusa de acesso podia ir à SEFAZ: %d", a.f.baixadas.Load())
	}

	// a pessoa adota
	expect(t, a.adotar(), 200)
}

// O emissor simulado (E2E e demonstração) entrega a outra chave sem assinatura: o resto da conferência vale igual.
func TestFiscalAdotarNoEmissorSimulado(t *testing.T) {
	_, c, x := cenarioEmissao(t, "Mercado Adotar Simulado", nil, true)
	novaDivergenteSim := func(nome string) string {
		dest := map[string]any{}
		for k, v := range destCompleto {
			dest[k] = v
		}
		dest["nome"] = nome
		id := novaNFe(t, c, x, dest)["id"].(string)
		expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 409)
		return id
	}
	// outra operação na outra chave: recusa com a diferença
	id := novaDivergenteSim("SIMULAR CHAVE DIVERGENTE OUTRO DADO Ltda")
	r := c.do("POST", "/v1/fiscal/nfe/"+id+"/conciliar", map[string]any{"acao": "adotar"})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "ide/natOp") || !strings.Contains(string(r.Body), "Outra operação (simulada)") {
		t.Fatalf("a recusa deveria mostrar a natureza que difere: %s", r.Body)
	}
	if n := lerNotaJSON(t, c, id); n["status"] != "rascunho" || n["divergencia"] == nil {
		t.Fatalf("a nota deveria continuar aguardando: %v", n)
	}
	// a mesma operação: adota
	id = novaDivergenteSim("SIMULAR CHAVE DIVERGENTE Ltda")
	antes := lerNotaJSON(t, c, id)
	r = c.do("POST", "/v1/fiscal/nfe/"+id+"/conciliar", map[string]any{"acao": "adotar"})
	expect(t, r, 200)
	n := r.M()["nota"].(map[string]any)
	if n["status"] != "autorizada" || n["simulado"] != true || n["chave"] != antes["divergencia"].(map[string]any)["chave_sefaz"] || n["numero"] != antes["numero"] || !strings.HasPrefix(n["protocolo"].(string), "SIMULADO-") {
		t.Fatalf("a nota deveria ser a da outra chave (simulada): %s", r.Body)
	}
}

// Atributo repetido no infNFe da outra chave: recusado na higiene, antes de qualquer comparação ou conferência de assinatura.
func TestFiscalAdotarRecusaAtributoRepetido(t *testing.T) {
	a := novaAdocao(t, "Mercado Adotar Repetido", 55)
	nfe := a.nfeAssinada(nil, a.cert, cscAdocao)
	inf := nfe.SelectElement("infNFe")
	inf.Attr = append(inf.Attr, etree.Attr{Key: "versao", Value: "4.00"})
	prot := a.protXML(a.digest(nfe), a.recebidoEm, "Autorizado o uso da NF-e")
	a.servir(procDe(nfe, prot), prot)
	a.recusada("repete o atributo versao")
}

// Duas adoções ao mesmo tempo: a primeira fica presa na distribuição da SEFAZ; a segunda encontra a nota reservada e não vai à SEFAZ.
// Não depende do intervalo entre tentativas (desligado aqui): quem garante é a reserva da nota.
func TestFiscalAdotarChamadasSimultaneasUmaSoVaiASEFAZ(t *testing.T) {
	a := novaAdocao(t, "Mercado Adotar Simultaneo", 55)
	a.legitima(nil)
	entrou, liberar := make(chan struct{}), make(chan struct{})
	var primeira atomic.Bool
	baixar := a.f.baixar
	a.f.baixar = func(cnpj, chave string) (fiscal.Distribuicao, error) {
		if primeira.CompareAndSwap(false, true) {
			close(entrou)
			<-liberar
		}
		return baixar(cnpj, chave)
	}
	var consultas atomic.Int32
	consultar := a.f.consultarFn
	a.f.consultarFn = func(k string) (fiscal.Retorno, error) {
		consultas.Add(1)
		return consultar(k)
	}
	consultasAntes := consultas.Load()

	var primeiraResp resp
	feita := make(chan struct{})
	go func() {
		primeiraResp = a.adotar()
		close(feita)
	}()
	select {
	case <-entrou:
	case <-time.After(60 * time.Second):
		t.Fatal("a primeira adoção não chegou à distribuição da SEFAZ")
	}
	segunda := a.adotar()
	expect(t, segunda, 409)
	if !strings.Contains(string(segunda.Body), "em andamento") {
		t.Fatalf("a segunda adoção deveria encontrar o envio em andamento: %s", segunda.Body)
	}
	close(liberar)
	<-feita
	expect(t, primeiraResp, 200)
	if n := a.f.baixadas.Load(); n != 1 {
		t.Fatalf("só uma adoção pode baixar o XML da SEFAZ: %d", n)
	}
	if n := consultas.Load() - consultasAntes; n != 1 {
		t.Fatalf("só uma adoção pode consultar a chave na SEFAZ: %d", n)
	}
}

// Usuário com a permissão de emitir, mas sem acesso à loja da nota: adotar e desistir dão 403, e a nota fica como estava.
func TestFiscalAdotarUsuarioSemAcessoALoja(t *testing.T) {
	a := novaAdocao(t, "Mercado Adotar Loja", 55)
	a.legitima(nil)
	filial := a.c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Adotar"})
	expect(t, filial, 201)
	g := a.c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Emissor fiscal adotar", "permissoes": []string{"fiscal.notas.ver", "fiscal.notas.emitir"}})
	expect(t, g, 201)
	expect(t, a.c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Emissor Filial", "email": "emissor-filial-adotar@nitrous.test", "lojas": []any{filial.M()["id"]}, "acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-emissor-filial-1"}}), 201)
	l := a.h.anon().do("POST", "/v1/auth/login", map[string]any{"email": "emissor-filial-adotar@nitrous.test", "senha": "senha-emissor-filial-1"})
	expect(t, l, 200)
	restrito := &client{h: a.h, token: l.M()["access_token"].(string)}

	for _, acao := range []string{"adotar", "desistir"} {
		r := restrito.do("POST", a.rota()+a.id+"/conciliar", map[string]any{"acao": acao})
		expect(t, r, 403)
		if !strings.Contains(string(r.Body), "acesso a esta loja") {
			t.Fatalf("%s: a recusa deveria ser de loja: %s", acao, r.Body)
		}
	}
	a.intacta()
	if a.f.baixadas.Load() != 0 {
		t.Fatalf("a recusa de loja não podia ir à SEFAZ: %d", a.f.baixadas.Load())
	}
	expect(t, a.adotar(), 200)
}
