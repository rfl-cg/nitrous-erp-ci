package sefaz

import (
	"bytes"
	"context"
	"crypto/x509"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"nitrous/api/internal/fiscal"
)

// Estes testes usam os XSD oficiais do Portal Nacional da NF-e (schemas/, origem e SHA-256 em
// schemas/ORIGEM.md), ao contrário de schemasTeste, que só prova que a barreira existe.
// O que o motor monta tem de passar nos esquemas sem afrouxá-los.

func esquemasOficiais(t *testing.T) string {
	t.Helper()
	exigeXMLLint(t)
	dir, err := filepath.Abs("schemas")
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// detalheXSD repete a validação mostrando a mensagem do xmllint, que o motor não devolve.
// Só roda em teste, com XML de teste.
func detalheXSD(esquema string, xml []byte) string {
	cmd := exec.Command("xmllint", "--nonet", "--noout", "--schema", esquema, "-")
	cmd.Stdin = bytes.NewReader(xml)
	var saida bytes.Buffer
	cmd.Stderr = &saida
	if err := cmd.Run(); err != nil {
		return saida.String()
	}
	return ""
}

// clienteOficial devolve um cliente com os esquemas oficiais e um servidor SEFAZ falso que só conta
// as chamadas: se o XSD barrar o payload, o servidor nunca é chamado e o erro cita "XSD".
func clienteOficial(t *testing.T, modelo int, nfce ConfigNFCe) (*Cliente, *atomic.Int32) {
	t.Helper()
	return clienteOficialCapturando(t, modelo, nfce, nil)
}

// clienteOficialCapturando faz o mesmo e, se captura não for nil, guarda nela o corpo da última requisição.
func clienteOficialCapturando(t *testing.T, modelo int, nfce ConfigNFCe, captura *atomic.Value) (*Cliente, *atomic.Int32) {
	t.Helper()
	chamadas := new(atomic.Int32)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chamadas.Add(1)
		if captura != nil {
			b, _ := io.ReadAll(r.Body)
			captura.Store(b)
		}
		fmt.Fprint(w, `<soap12:Envelope xmlns:soap12="http://www.w3.org/2003/05/soap-envelope"><soap12:Body/></soap12:Envelope>`)
	}))
	t.Cleanup(srv.Close)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	urls := map[string]string{}
	for s := range servicos {
		urls[s] = srv.URL
	}
	c, err := Novo(Config{UF: "SP", Modelo: modelo, Ambiente: fiscal.Homologacao, Certificado: certificadoTeste(t), DiretorioSchemas: esquemasOficiais(t), Raizes: roots, URLs: urls, NFCe: nfce})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c, chamadas
}

// passou confere que a operação chegou ao servidor, isto é, atravessou a validação XSD.
func passou(t *testing.T, chamadas *atomic.Int32, antes int32, err error, detalhe func() string) {
	t.Helper()
	if err != nil && strings.Contains(err.Error(), "XSD") {
		t.Fatalf("esquema oficial reprovou o XML do motor: %v\n%s", err, detalhe())
	}
	if chamadas.Load() != antes+1 {
		t.Fatalf("o payload não chegou ao servidor (erro: %v)", err)
	}
}

func TestXSDOficialNFe(t *testing.T) {
	alfa := func(n *fiscal.Nota) {
		n.Emitente.CNPJ = "12ABC34501DE35"
		n.Destinatario.Documento = "98XYZ76501AB54"
	}
	casos := []struct {
		nome string
		ajus func(n *fiscal.Nota)
	}{
		{"simples_csosn102", func(n *fiscal.Nota) {}},
		{"simples_csosn500", func(n *fiscal.Nota) { n.Itens[0].ICMS.CSOSN = "500" }},
		{"normal_cst00", func(n *fiscal.Nota) {
			n.Emitente.CRT = 3
			n.Itens[0].ICMS = fiscal.ICMS{CST: "00", Base: "10.00", Aliquota: "18.00", Valor: "1.80"}
			n.Totais.BaseICMS, n.Totais.ICMS = "10.00", "1.80"
		}},
		{"normal_cst60", func(n *fiscal.Nota) {
			n.Emitente.CRT = 3
			n.Itens[0].ICMS = fiscal.ICMS{CST: "60"}
		}},
		{"cnpj_alfanumerico", alfa},
		{"destinatario_cnpj_numerico", func(n *fiscal.Nota) { n.Destinatario.Documento = "11444777000161" }},
		{"intermediador_0_sem_grupo", func(n *fiscal.Nota) { n.Presenca, n.IndIntermed = 2, intPtr(0) }},
		{"intermediador_1_com_grupo", func(n *fiscal.Nota) {
			n.Presenca, n.IndIntermed = 2, intPtr(1)
			n.Intermediador = &fiscal.Intermediador{CNPJ: "03007331000141", IDCadastro: "VENDEDOR-12345"}
		}},
		{"intermediador_1_cnpj_alfanumerico", func(n *fiscal.Nota) {
			n.Presenca, n.IndIntermed = 9, intPtr(1)
			n.Intermediador = &fiscal.Intermediador{CNPJ: "12ABC34501DE35", IDCadastro: "ab"}
		}},
		{"autxml", func(n *fiscal.Nota) { n.AutorizadosXML = []string{"11444777000161", "52998224725"} }},
	}
	c, chamadas := clienteOficial(t, 55, ConfigNFCe{})
	for _, cs := range casos {
		t.Run(cs.nome, func(t *testing.T) {
			n := notaTeste()
			cs.ajus(&n)
			xml, _, err := c.AssinarNota(n)
			if err != nil {
				t.Fatal(err)
			}
			if err = c.validarXSD(context.Background(), "nfe_v4.00.xsd", xml); err != nil {
				t.Fatalf("nfe_v4.00.xsd reprovou a NF-e: %v\n%s", err, detalheXSD(filepath.Join("schemas", "nfe_v4.00.xsd"), xml))
			}
			antes := chamadas.Load()
			_, err = c.Autorizar(context.Background(), n)
			passou(t, chamadas, antes, err, func() string { return detalheXSD(filepath.Join("schemas", "enviNFe_v4.00.xsd"), xml) })
		})
	}
}

func intPtr(v int) *int { return &v }

// CV-02: indIntermed em ide (depois de indPres) e infIntermed depois de pag, nos esquemas oficiais.
func TestXSDOficialIntermediadorEmXML(t *testing.T) {
	cfg := ConfigNFCe{IDToken: 1, CSC: "SEGREDO-TESTE", URLQRCode: "https://consulta.nitrous.test/qr", URLConsulta: "https://consulta.nitrous.test/chave"}
	c, _ := clienteOficial(t, 65, cfg)
	n := notaTeste()
	n.Modelo, n.Destinatario, n.Presenca = 65, &fiscal.Destinatario{Documento: "52998224725", Nome: "CLIENTE", IndicadorIE: 9, Endereco: &fiscal.Endereco{Logradouro: "Rua A", Numero: "1", Bairro: "Centro", CodigoMunicipio: "3550308", Municipio: "Sao Paulo", UF: "SP", CEP: "01001000"}}, 4
	n.IndIntermed, n.Intermediador = intPtr(1), &fiscal.Intermediador{CNPJ: "03007331000141", IDCadastro: "LOJA-9988"}
	xml, _, err := c.AssinarNota(n)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.validarXSD(context.Background(), "nfe_v4.00.xsd", xml); err != nil {
		t.Fatalf("NFC-e com intermediador reprovada no XSD: %v\n%s", err, detalheXSD(filepath.Join("schemas", "nfe_v4.00.xsd"), xml))
	}
	texto := string(xml)
	i, j, k, l := strings.Index(texto, "<indPres>4</indPres><indIntermed>1</indIntermed>"), strings.Index(texto, "</pag><infIntermed><CNPJ>03007331000141</CNPJ><idCadIntTran>LOJA-9988</idCadIntTran></infIntermed>"), strings.Index(texto, "<procEmi>"), strings.Index(texto, "<infAdic>")
	if i < 0 || j < 0 || (l >= 0 && l < j) || k < i {
		t.Fatalf("indIntermed ou infIntermed fora do lugar: %s", texto)
	}
	// Sem indicador, nada é escrito (nota anterior à NT).
	n.Presenca, n.IndIntermed, n.Intermediador = 5, nil, nil
	xml, _, err = c.AssinarNota(n)
	if err != nil || strings.Contains(string(xml), "Intermed") {
		t.Fatalf("sem indicador não deve escrever indIntermed nem infIntermed: %v", err)
	}
}

func TestXSDOficialNFCe(t *testing.T) {
	cfg := ConfigNFCe{IDToken: 1, CSC: "SEGREDO-TESTE", URLQRCode: "https://consulta.nitrous.test/qr", URLConsulta: "https://consulta.nitrous.test/chave"}
	c, chamadas := clienteOficial(t, 65, cfg)
	n := notaTeste()
	n.Modelo = 65
	n.Destinatario = nil
	n.Presenca = 1
	xml, _, err := c.AssinarNota(n)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(xml), "<indPres>1</indPres><indIntermed>0</indIntermed>") {
		t.Fatalf("NFC-e presencial de saída normal leva indIntermed 0 (B25c-10): %s", xml)
	}
	if err = c.validarXSD(context.Background(), "nfe_v4.00.xsd", xml); err != nil {
		t.Fatalf("nfe_v4.00.xsd reprovou a NFC-e: %v\n%s", err, detalheXSD(filepath.Join("schemas", "nfe_v4.00.xsd"), xml))
	}
	antes := chamadas.Load()
	_, err = c.Autorizar(context.Background(), n)
	passou(t, chamadas, antes, err, func() string { return detalheXSD(filepath.Join("schemas", "nfe_v4.00.xsd"), xml) })

	// contingência offline (tpEmis 9): dhCont/xJust e QR v2 offline
	off := notaTeste()
	off.Modelo, off.Destinatario, off.TipoEmissao = 65, nil, 9
	off.DataContingencia, off.JustificativaContingencia = off.Emissao, "Indisponibilidade de comunicação com SEFAZ"
	doc, err := c.PrepararOffline(context.Background(), off)
	if err != nil {
		t.Fatalf("NFC-e offline reprovada: %v", err)
	}
	if !strings.Contains(string(doc.XML), "?p="+doc.Chave+"|2|2|08|10.00|") {
		t.Fatal("QR Code offline deve levar as barras verticais literais")
	}
}

func TestXSDOficialEventosEConsultas(t *testing.T) {
	c, chamadas := clienteOficial(t, 55, ConfigNFCe{})
	ctx := context.Background()
	n := notaTeste()
	k, _, _ := GerarChave(n)
	alfa := notaTeste()
	alfa.Emitente.CNPJ = "12ABC34501DE35"
	ka, _, _ := GerarChave(alfa)
	ev := func(chave, cnpj string) fiscal.Evento {
		return fiscal.Evento{Chave: chave, CNPJ: cnpj, Protocolo: "135260000000001", Sequencia: 1, Data: n.Emissao, Justificativa: "Cancelamento de teste sem valor fiscal", Correcao: "Correção de teste sem valor fiscal"}
	}
	operacoes := map[string]func() (fiscal.Retorno, error){
		"cancelamento":             func() (fiscal.Retorno, error) { return c.Cancelar(ctx, ev(k, n.Emitente.CNPJ)) },
		"cancelamento_cnpj_alfa":   func() (fiscal.Retorno, error) { return c.Cancelar(ctx, ev(ka, alfa.Emitente.CNPJ)) },
		"carta_correcao":           func() (fiscal.Retorno, error) { return c.CartaCorrecao(ctx, ev(k, n.Emitente.CNPJ)) },
		"carta_correcao_cnpj_alfa": func() (fiscal.Retorno, error) { return c.CartaCorrecao(ctx, ev(ka, alfa.Emitente.CNPJ)) },
		"inutilizacao": func() (fiscal.Retorno, error) {
			return c.Inutilizar(ctx, fiscal.Inutilizacao{CNPJ: n.Emitente.CNPJ, Ano: 26, Modelo: 55, Serie: 1, NumeroInicial: 124, NumeroFinal: 125, Justificativa: "Inutilização de teste sem valor fiscal"})
		},
		"inutilizacao_cnpj_alfa": func() (fiscal.Retorno, error) {
			return c.Inutilizar(ctx, fiscal.Inutilizacao{CNPJ: alfa.Emitente.CNPJ, Ano: 26, Modelo: 55, Serie: 1, NumeroInicial: 124, NumeroFinal: 125, Justificativa: "Inutilização de teste sem valor fiscal"})
		},
		"consulta_chave":      func() (fiscal.Retorno, error) { return c.Consultar(ctx, k) },
		"consulta_chave_alfa": func() (fiscal.Retorno, error) { return c.Consultar(ctx, ka) },
		"status_servico":      func() (fiscal.Retorno, error) { return c.StatusServico(ctx) },
		"consulta_recibo":     func() (fiscal.Retorno, error) { return c.ConsultarRecibo(ctx, "351000000000001") },
	}
	for nome, op := range operacoes {
		t.Run(nome, func(t *testing.T) {
			antes := chamadas.Load()
			_, err := op()
			passou(t, chamadas, antes, err, func() string { return "(use xmllint nos esquemas de schemas/ com o payload da operação)" })
		})
	}
}

// Esquemas que o motor ainda não usa, mas que a manifestação do destinatário e a distribuição de
// DF-e (X-05b) vão exigir, precisam compilar no conjunto montado.
func TestXSDOficialConjuntoCompila(t *testing.T) {
	dir := esquemasOficiais(t)
	arquivos, err := filepath.Glob(filepath.Join(dir, "*.xsd"))
	if err != nil || len(arquivos) == 0 {
		t.Fatalf("esquemas ausentes: %v", err)
	}
	for _, f := range arquivos {
		// `<x/>` nunca é válido; o que importa é o esquema compilar (erro de carga cita "failed to compile").
		cmd := exec.Command("xmllint", "--nonet", "--noout", "--schema", f, "-")
		cmd.Stdin = strings.NewReader("<x/>")
		var saida bytes.Buffer
		cmd.Stderr = &saida
		_ = cmd.Run()
		if strings.Contains(saida.String(), "failed to compile") || strings.Contains(saida.String(), "parser error") {
			t.Errorf("%s não compila: %s", filepath.Base(f), saida.String())
		}
	}
}

// Prova de que o conjunto oficial é estrito de verdade: NCM de 4 dígitos, chave com letra minúscula e
// evento com tipo fora do pacote são barrados.
func TestXSDOficialReprovaInvalido(t *testing.T) {
	c, chamadas := clienteOficial(t, 55, ConfigNFCe{})
	xml, _, err := c.AssinarNota(notaTeste())
	if err != nil {
		t.Fatal(err)
	}
	if err = c.validarXSD(context.Background(), "nfe_v4.00.xsd", []byte(strings.Replace(string(xml), "<NCM>61091000</NCM>", "<NCM>6109</NCM>", 1))); err == nil {
		t.Fatal("NCM de 4 dígitos deveria ser reprovado")
	}
	if err = c.validarXSD(context.Background(), "nfe_v4.00.xsd", []byte(strings.Replace(string(xml), "<NCM>61091000</NCM>", "", 1))); err == nil {
		t.Fatal("item sem NCM deveria ser reprovado")
	}
	if err = c.validarPayload(context.Background(), "Evento", []byte(`<envEvento xmlns="`+namespace+`" versao="1.00"><idLote>1</idLote><evento versao="1.00"><infEvento Id="x"><tpEvento>999999</tpEvento></infEvento></evento></envEvento>`)); err == nil {
		t.Fatal("evento sem esquema deveria ser barrado")
	}
	// Chave com letra minúscula: a chave aceita dígitos e letras maiúsculas (CNPJ alfanumérico), não minúsculas.
	chave := regexp.MustCompile(`Id="NFe([0-9A-Z]{44})"`).FindSubmatch(xml)
	if chave == nil {
		t.Fatal("XML sem a chave de acesso")
	}
	minuscula := bytes.ReplaceAll(xml, chave[1], append([]byte("ab"), chave[1][2:]...))
	if bytes.Equal(minuscula, xml) {
		t.Fatal("o teste não conseguiu pôr letra minúscula na chave")
	}
	if err = c.validarXSD(context.Background(), "nfe_v4.00.xsd", minuscula); err == nil {
		t.Fatal("chave com letra minúscula deveria ser reprovada")
	}
	if chamadas.Load() != 0 {
		t.Fatal("nada deveria ser transmitido")
	}
}
