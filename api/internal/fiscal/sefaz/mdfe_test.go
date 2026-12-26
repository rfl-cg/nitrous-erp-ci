package sefaz

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"nitrous/api/internal/platform/br"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/beevik/etree"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/fiscal"
)

var brtMDFe = time.FixedZone("BRT", -3*3600)

func chaveNFeMDFe(n int) string {
	base := fmt.Sprintf("2926111234567800019555001%09d1%08d", n, 10000000+n)
	dv, _ := DigitoVerificador(base)
	return fmt.Sprintf("%s%d", base, dv)
}

func mdfeBase() MDFe {
	return MDFe{
		UF: "BA", Ambiente: fiscal.Homologacao, Serie: 1, Numero: 17, CodigoNumerico: "48213977",
		Emissao: time.Date(2026, 12, 2, 8, 30, 0, 0, brtMDFe), VersaoAplic: "Nitrous-1.0",
		UFInicio: "BA", UFFim: "BA",
		Carregamento: []MDFeMunicipio{{Codigo: "2927408", Nome: "SALVADOR"}},
		CNPJ:         "12345678000195", IE: "123456789", Nome: "EMPRESA DE TESTE LTDA", Fantasia: "TESTE",
		Endereco:   MDFeEndereco{Logradouro: "Rua de Teste", Numero: "10", Bairro: "Centro", CodMunicipio: "2927408", Municipio: "SALVADOR", CEP: "40000000", UF: "BA", Fone: "7133334444", Email: "fiscal@nitrous.test"},
		Tracao:     MDFeVeiculo{Placa: "ABC1D23", TaraKG: 1800, CapKG: 1200, TipoRodado: "05", TipoCarroceria: "02", UF: "BA"},
		Condutores: []MDFeCondutor{{Nome: "JOAO DA SILVA", CPF: "12345678909"}},
		Descargas:  []MDFeDescarga{{Municipio: MDFeMunicipio{Codigo: "2927408", Nome: "SALVADOR"}, ChavesNFe: []string{chaveNFeMDFe(1)}}},
		ValorCarga: decimal.RequireFromString("350.00"), PesoCarga: decimal.RequireFromString("12.5"), UnidadeKG: true,
	}
}

func mdfeCargas() map[string]MDFe {
	um := mdfeBase()

	tres := mdfeBase()
	tres.UFFim = "BA"
	tres.Descargas = []MDFeDescarga{
		{Municipio: MDFeMunicipio{Codigo: "2927408", Nome: "SALVADOR"}, ChavesNFe: []string{chaveNFeMDFe(2), chaveNFeMDFe(3)}},
		{Municipio: MDFeMunicipio{Codigo: "2919207", Nome: "LAURO DE FREITAS"}, ChavesNFe: []string{chaveNFeMDFe(4)}},
		{Municipio: MDFeMunicipio{Codigo: "2910800", Nome: "FEIRA DE SANTANA"}, ChavesNFe: []string{chaveNFeMDFe(5)}},
	}

	completo := mdfeBase()
	completo.UFFim = "SE"
	ini := time.Date(2026, 12, 2, 9, 0, 0, 0, brtMDFe)
	completo.InicioViagem = &ini
	completo.RNTRC = "12345678"
	completo.Tracao.RENAVAM = "12345678901"
	completo.Tracao.CapM3 = 8
	completo.Reboques = []MDFeVeiculo{{Placa: "XYZ9876", TaraKG: 900, CapKG: 3000, TipoCarroceria: "01", UF: "BA"}}
	completo.Condutores = append(completo.Condutores, MDFeCondutor{Nome: "MARIA SOUZA", CPF: "98765432100"})
	completo.Lacres = []string{"L-001", "L-002"}
	completo.Seguro = &MDFeSeguro{RespSeg: "1", CNPJResp: "12345678000195", NomeSeguradora: "SEGURADORA TESTE", CNPJSeguradora: "98765432000198", Apolice: "AP123", Averbacoes: []string{"AV0001"}}
	completo.Descargas = []MDFeDescarga{{Municipio: MDFeMunicipio{Codigo: "2800308", Nome: "ARACAJU"}, ChavesNFe: []string{chaveNFeMDFe(6)}}}
	completo.UnidadeKG = false
	completo.PesoCarga = decimal.RequireFromString("1.2345")
	completo.InfComplementar = "Entrega com veículo próprio"

	isento := mdfeBase()
	isento.Fantasia = ""
	isento.IE = "ISENTO"
	return map[string]MDFe{"um município": um, "três municípios": tres, "completo": completo, "isento e sem fantasia": isento}
}

func clienteMDFe(t *testing.T, urls map[string]string, raizes *x509.CertPool) *Cliente {
	t.Helper()
	exigeXMLLint(t)
	c, err := Novo(Config{UF: "BA", Ambiente: fiscal.Homologacao, Modelo: ModeloMDFe, Certificado: certificadoTeste(t), URLs: urls, Raizes: raizes})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

// O XML dos MDF-e de vários formatos de carga é aprovado pelo pacote oficial (documento e modal) e a assinatura confere.
func TestMDFeXMLContraXSDOficial(t *testing.T) {
	cli := clienteMDFe(t, nil, nil)
	for nome, m := range mdfeCargas() {
		t.Run(nome, func(t *testing.T) {
			xml, chave, err := GerarXMLMDFe(m)
			if err != nil {
				t.Fatal(err)
			}
			if len(chave) != 44 || chave[20:22] != "58" || chave[:2] != "29" {
				t.Fatalf("chave inesperada %s", chave)
			}
			if err = ValidarChave(chave); err != nil {
				t.Fatal(err)
			}
			assinado, err := cli.AssinarMDFe(xml, chave)
			if err != nil {
				t.Fatal(err)
			}
			if err = cli.validarMDFeAssinado(context.Background(), assinado); err != nil {
				t.Fatalf("XSD recusou: %v\n%s", err, assinado)
			}
			if err = VerificarAssinatura(assinado, "infMDFe", cli.cfg.Certificado.Folha()); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(assinado), "<qrCodMDFe>"+strings.ReplaceAll(QRCodeMDFe(chave, fiscal.Homologacao), "&", "&amp;")+"</qrCodMDFe>") {
				t.Fatal("QR Code ausente")
			}
			// idempotente: um XML já assinado volta igual
			again, err := cli.AssinarMDFe(assinado, chave)
			if err != nil || string(again) != string(assinado) {
				t.Fatal("assinar duas vezes alterou o XML", err)
			}
		})
	}
}

func TestMDFeRegrasAntesDoXML(t *testing.T) {
	casos := map[string]func(*MDFe){
		"placa":           func(m *MDFe) { m.Tracao.Placa = "12" },
		"sem condutor":    func(m *MDFe) { m.Condutores = nil },
		"cpf do condutor": func(m *MDFe) { m.Condutores[0].CPF = "123" },
		"sem NF-e":        func(m *MDFe) { m.Descargas[0].ChavesNFe = nil },
		"NFC-e no manifesto": func(m *MDFe) {
			m.Descargas[0].ChavesNFe = []string{strings.Replace(chaveNFeMDFe(1), "55001", "65001", 1)}
		},
		"NF-e repetida":                  func(m *MDFe) { m.Descargas[0].ChavesNFe = []string{chaveNFeMDFe(1), chaveNFeMDFe(1)} },
		"4 reboques":                     func(m *MDFe) { m.Reboques = make([]MDFeVeiculo, 4) },
		"peso zero":                      func(m *MDFe) { m.PesoCarga = decimal.Zero },
		"cMDF igual ao nMDF":             func(m *MDFe) { m.CodigoNumerico = "00000017" },
		"UF inválida":                    func(m *MDFe) { m.UFFim = "XX" },
		"percurso sem divisa":            func(m *MDFe) { m.UFFim = "SP"; m.Descargas[0].Municipio.Codigo = "3550308" },
		"UF de entrega fora do percurso": func(m *MDFe) { m.Descargas[0].Municipio.Codigo = "3550308" },
		"RENAVAM curto":                  func(m *MDFe) { m.Tracao.RENAVAM = "123" },
		"CNPJ alfanumérico":              func(m *MDFe) { m.CNPJ = "12ABC34501DE35" },
	}
	for nome, alterar := range casos {
		m := mdfeBase()
		alterar(&m)
		if _, _, err := GerarXMLMDFe(m); err == nil {
			t.Errorf("%s: aceitou", nome)
		}
	}
}

type srvMDFe struct {
	mu       sync.Mutex
	servicos []string
	stat     map[string]int // serviço -> cStat de resposta
	enviado  map[string][]byte
}

// novoSVRSFalso sobe um SVRS de mentira (TLS mútuo) que responde cada serviço do MDF-e como o leiaute 3.00.
func novoSVRSFalso(t *testing.T, cert *Certificado, f *srvMDFe) (map[string]string, *x509.CertPool) {
	t.Helper()
	pool := x509.NewCertPool()
	pool.AddCert(cert.folha)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 {
			t.Error("cliente sem certificado")
		}
		b, _ := io.ReadAll(r.Body)
		d := etree.NewDocument()
		if err := d.ReadFromBytes(b); err != nil {
			t.Error(err)
			return
		}
		msg := find(d.Root(), "mdfeDadosMsg")
		if msg == nil || !strings.HasPrefix(msg.SelectAttrValue("xmlns", ""), namespaceMDFe+"/wsdl/") {
			t.Errorf("envelope sem mdfeDadosMsg: %s", b)
			return
		}
		ws := strings.TrimPrefix(msg.SelectAttrValue("xmlns", ""), namespaceMDFe+"/wsdl/")
		acao := r.Header.Get("Content-Type")
		if !strings.Contains(acao, namespaceMDFe+"/wsdl/"+ws+"/") {
			t.Errorf("SOAPAction inesperada: %s", acao)
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.servicos = append(f.servicos, ws)
		var res string
		switch ws {
		case "MDFeRecepcaoSinc":
			xml, err := descomprimirMDFe([]byte(strings.TrimSpace(msg.Text())))
			if err != nil {
				t.Error(err)
				return
			}
			f.enviado[ws] = xml
			if err = VerificarAssinatura(xml, "infMDFe", cert.folha); err != nil {
				t.Error(err)
			}
			md := etree.NewDocument()
			_ = md.ReadFromBytes(xml)
			chave := strings.TrimPrefix(find(md.Root(), "infMDFe").SelectAttrValue("Id", ""), "MDFe")
			if cs := f.stat[ws]; cs == 100 {
				res = fmt.Sprintf(`<mdfeRecepcaoResult xmlns="%s/wsdl/MDFeRecepcaoSinc"><retMDFe xmlns="%s" versao="3.00"><tpAmb>2</tpAmb><cUF>29</cUF><verAplic>RS20260101</verAplic><cStat>100</cStat><xMotivo>Autorizado o uso do MDF-e</xMotivo><protMDFe versao="3.00"><infProt><tpAmb>2</tpAmb><verAplic>RS20260101</verAplic><chMDFe>%s</chMDFe><dhRecbto>2026-12-02T08:31:00-03:00</dhRecbto><nProt>929260000000017</nProt><digVal>abc=</digVal><cStat>100</cStat><xMotivo>Autorizado o uso do MDF-e</xMotivo></infProt></protMDFe></retMDFe></mdfeRecepcaoResult>`, namespaceMDFe, namespaceMDFe, chave)
			} else {
				res = fmt.Sprintf(`<retMDFe xmlns="%s" versao="3.00"><tpAmb>2</tpAmb><cUF>29</cUF><verAplic>RS20260101</verAplic><cStat>%d</cStat><xMotivo>Rejeicao: teste</xMotivo></retMDFe>`, namespaceMDFe, cs)
			}
		case "MDFeConsulta":
			chave := texto(find(d.Root(), "consSitMDFe"), "chMDFe")
			cs := f.stat[ws]
			extra := ""
			if cs == 132 {
				extra = `<procEventoMDFe versao="3.00"><eventoMDFe versao="3.00"><infEvento><tpEvento>110112</tpEvento><nSeqEvento>1</nSeqEvento></infEvento></eventoMDFe><retEventoMDFe versao="3.00"><infEvento><cStat>135</cStat><nProt>929260000000018</nProt></infEvento></retEventoMDFe></procEventoMDFe>`
			}
			res = fmt.Sprintf(`<retConsSitMDFe xmlns="%s" versao="3.00"><tpAmb>2</tpAmb><verAplic>RS</verAplic><cStat>%d</cStat><xMotivo>Consulta</xMotivo><cUF>29</cUF><protMDFe versao="3.00"><infProt><chMDFe>%s</chMDFe><dhRecbto>2026-12-02T08:31:00-03:00</dhRecbto><nProt>929260000000017</nProt><cStat>100</cStat></infProt></protMDFe>%s</retConsSitMDFe>`, namespaceMDFe, cs, chave, extra)
		case "MDFeStatusServico":
			res = fmt.Sprintf(`<retConsStatServMDFe xmlns="%s" versao="3.00"><tpAmb>2</tpAmb><cStat>107</cStat><xMotivo>Servico em operacao</xMotivo></retConsStatServMDFe>`, namespaceMDFe)
		case "MDFeConsNaoEnc":
			res = fmt.Sprintf(`<retConsMDFeNaoEnc xmlns="%s" versao="3.00"><tpAmb>2</tpAmb><cStat>111</cStat><xMotivo>Consulta realizada</xMotivo><infMDFe><chMDFe>%s</chMDFe><nProt>929260000000017</nProt></infMDFe></retConsMDFeNaoEnc>`, namespaceMDFe, chaveNFeMDFe(1))
		case "MDFeRecepcaoEvento":
			ev := find(d.Root(), "eventoMDFe")
			doc := etree.NewDocument()
			doc.SetRoot(ev.Copy())
			xml, _ := doc.WriteToBytes()
			tipo := texto(find(ev, "infEvento"), "tpEvento")
			f.enviado[tipo] = xml
			if err := VerificarAssinatura(xml, "infEvento", cert.folha); err != nil {
				t.Error(err)
			}
			inf := find(ev, "infEvento")
			res = fmt.Sprintf(`<retEventoMDFe xmlns="%s" versao="3.00"><infEvento><tpAmb>2</tpAmb><verAplic>RS</verAplic><cOrgao>29</cOrgao><cStat>%d</cStat><xMotivo>Evento registrado e vinculado a MDF-e</xMotivo><chMDFe>%s</chMDFe><tpEvento>%s</tpEvento><nSeqEvento>%s</nSeqEvento><nProt>929260000000099</nProt></infEvento></retEventoMDFe>`, namespaceMDFe, f.stat[ws], texto(inf, "chMDFe"), tipo, texto(inf, "nSeqEvento"))
		default:
			t.Errorf("serviço inesperado %s", ws)
		}
		w.Header().Set("Content-Type", "application/soap+xml")
		fmt.Fprintf(w, `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body>%s</s:Body></s:Envelope>`, res)
	}))
	srv.TLS = &tls.Config{ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool, MinVersion: tls.VersionTLS12}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	urls := map[string]string{}
	for s := range servicosMDFe {
		urls[s] = srv.URL
	}
	return urls, roots
}

func TestMDFeSVRSFalsoAutorizaRejeitaConsultaEEventos(t *testing.T) {
	exigeXMLLint(t)
	cert := certificadoTeste(t)
	f := &srvMDFe{stat: map[string]int{"MDFeRecepcaoSinc": 100, "MDFeConsulta": 100, "MDFeRecepcaoEvento": 135}, enviado: map[string][]byte{}}
	urls, roots := novoSVRSFalso(t, cert, f)
	cli, err := Novo(Config{UF: "BA", Ambiente: fiscal.Homologacao, Modelo: ModeloMDFe, Certificado: cert, URLs: urls, Raizes: roots})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	ctx := context.Background()
	xml, chave, err := GerarXMLMDFe(mdfeCargas()["completo"])
	if err != nil {
		t.Fatal(err)
	}

	// status do serviço
	if r, err := cli.StatusMDFe(ctx); err != nil || r.CStat != 107 {
		t.Fatalf("status: %+v %v", r, err)
	}

	// rejeição: sem mdfeProc, com o cStat e o motivo da SEFAZ
	f.stat["MDFeRecepcaoSinc"] = 539
	r, err := cli.AutorizarMDFe(ctx, xml, chave)
	if err != nil || r.CStat != 539 || len(r.XMLProc) != 0 || !strings.Contains(r.XMotivo, "Rejeicao") {
		t.Fatalf("rejeição: %+v %v", r, err)
	}

	// autorização: protocolo e mdfeProc com a assinatura que confere
	f.stat["MDFeRecepcaoSinc"] = 100
	r, err = cli.AutorizarMDFe(ctx, xml, chave)
	if err != nil || r.CStat != 100 || r.Protocolo != "929260000000017" || r.Chave != chave {
		t.Fatalf("autorização: %+v %v", r, err)
	}
	if err = VerificarAssinatura(r.XMLProc, "infMDFe", cert.folha); err != nil {
		t.Fatal(err)
	}
	if r.Autorizado.IsZero() || !strings.Contains(string(r.XMLProc), "<mdfeProc") || !strings.Contains(string(r.XMLProc), "<protMDFe") {
		t.Fatalf("mdfeProc incompleto: %s", r.XMLProc)
	}

	// consulta: autorizado e encerrado (com o evento registrado)
	if c, err := cli.ConsultarMDFe(ctx, chave); err != nil || c.CStat != 100 || c.Protocolo != "929260000000017" {
		t.Fatalf("consulta: %+v %v", c, err)
	}
	f.stat["MDFeConsulta"] = 132
	if c, err := cli.ConsultarMDFe(ctx, chave); err != nil || c.CStat != CStatMDFeEncerrado || len(c.Eventos) != 1 || c.Eventos[0].Tipo != "110112" || c.Eventos[0].Protocolo != "929260000000018" {
		t.Fatalf("consulta encerrado: %+v %v", c, err)
	}

	// encerramento (110112), cancelamento (110111) e inclusão de condutor (110114): XSD do evento e do detalhe, assinatura e resposta
	agora := time.Date(2026, 12, 2, 18, 0, 0, 0, brtMDFe)
	enc := EventoMDFe{Chave: chave, Tipo: "110112", Sequencia: 1, Data: agora, Protocolo: "929260000000017", DataEncerramento: agora, UFEncerramento: "SE", MunEncerramento: "2800308"}
	if r, err = cli.EventoMDFe(ctx, enc); err != nil || r.CStat != 135 || r.Protocolo != "929260000000099" || len(r.XMLProc) == 0 {
		t.Fatalf("encerramento: %+v %v", r, err)
	}
	canc := EventoMDFe{Chave: chave, Tipo: "110111", Sequencia: 1, Data: agora, Protocolo: "929260000000017", Justificativa: "Manifesto emitido com dados incorretos"}
	if r, err = cli.EventoMDFe(ctx, canc); err != nil || r.CStat != 135 {
		t.Fatalf("cancelamento: %+v %v", r, err)
	}
	cond := EventoMDFe{Chave: chave, Tipo: "110114", Sequencia: 2, Data: agora, CondutorNome: "PEDRO ALVES", CondutorCPF: "11144477735"}
	if r, err = cli.EventoMDFe(ctx, cond); err != nil || r.CStat != 135 {
		t.Fatalf("condutor: %+v %v", r, err)
	}
	if !strings.Contains(string(f.enviado["110114"]), `Id="ID110114`+chave+`02"`) {
		t.Fatalf("Id do evento: %s", f.enviado["110114"])
	}
	// evento recusado pela SEFAZ volta o cStat sem XMLProc
	f.stat["MDFeRecepcaoEvento"] = 218
	if r, err = cli.EventoMDFe(ctx, canc); err != nil || r.CStat != 218 || len(r.XMLProc) != 0 {
		t.Fatalf("evento recusado: %+v %v", r, err)
	}

	// não encerrados
	if r, ks, err := cli.NaoEncerradosMDFe(ctx, "12345678000195"); err != nil || r.CStat != 111 || len(ks) != 1 {
		t.Fatalf("não encerrados: %+v %v %v", r, ks, err)
	}

	// regras do evento antes de ir ao ar
	ruim := canc
	ruim.Justificativa = "curta"
	if _, err = cli.EventoMDFe(ctx, ruim); err == nil {
		t.Fatal("aceitou justificativa curta")
	}
	ruim = enc
	ruim.MunEncerramento = "2927408" // município da BA com UF SE
	if _, err = cli.EventoMDFe(ctx, ruim); err == nil {
		t.Fatal("aceitou município de outra UF")
	}
	ruim = enc
	ruim.Chave = strings.Replace(chave, "BA", "00", 1)
	if _, err = cli.EventoMDFe(ctx, EventoMDFe{Chave: chave[:43] + "0", Tipo: "110112"}); err == nil {
		t.Fatal("aceitou chave com DV errado")
	}
}

// A produção está travada no código: nem o ambiente 1, nem um endereço de produção em URLs, abrem o cliente ou deixam transmitir.
func TestMDFeSoHomologacao(t *testing.T) {
	cert := certificadoTeste(t)
	for _, urls := range []map[string]string{nil, {"MDFeAutorizacao": "https://mdfe.svrs.rs.gov.br/ws/MDFeRecepcaoSinc/MDFeRecepcaoSinc.asmx"}} {
		_, err := Novo(Config{UF: "BA", Ambiente: fiscal.Producao, Modelo: ModeloMDFe, Certificado: cert, URLs: urls})
		if !errors.Is(err, ErrMDFeProducaoBloqueada) {
			t.Fatalf("produção aberta: %v", err)
		}
	}
	// nenhum endereço de produção do MDF-e existe na tabela de URLs
	for k := range tabela {
		if strings.HasPrefix(k, "58/") && !strings.HasPrefix(k, "58/SVRS/2/") {
			t.Fatalf("endereço fora da homologação: %s", k)
		}
	}
	// com o ambiente trocado depois de criado, o envio também recusa (defesa em profundidade)
	cli, err := Novo(Config{UF: "BA", Ambiente: fiscal.Homologacao, Modelo: ModeloMDFe, Certificado: cert})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	cli.cfg.Ambiente = fiscal.Producao
	if _, err = cli.StatusMDFe(context.Background()); !errors.Is(err, ErrMDFeProducaoBloqueada) {
		t.Fatalf("status em produção: %v", err)
	}
	if _, err = cli.AssinarMDFe([]byte("<MDFe/>"), "x"); !errors.Is(err, ErrMDFeProducaoBloqueada) {
		t.Fatalf("assinatura em produção: %v", err)
	}
}

func TestMDFeURLsDeHomologacaoSVRS(t *testing.T) {
	cli, err := Novo(Config{UF: "BA", Ambiente: fiscal.Homologacao, Modelo: ModeloMDFe, Certificado: certificadoTeste(t)})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	for s, ws := range servicosMDFe {
		u, err := urlMDFe(cli, s)
		if err != nil || u != "https://mdfe-homologacao.svrs.rs.gov.br/ws/"+ws+"/"+ws+".asmx" {
			t.Fatalf("%s: %s %v", s, u, err)
		}
	}
}

func TestUFsVizinhasSimetricas(t *testing.T) {
	for a, vs := range ufsVizinhas {
		if br.CodigoUF(a) == "" {
			t.Fatalf("UF desconhecida %s", a)
		}
		for _, b := range vs {
			if !UFsVizinhas(b, a) {
				t.Fatalf("%s-%s não é simétrica", a, b)
			}
		}
	}
	if len(ufsVizinhas) != 27 {
		t.Fatal(len(ufsVizinhas))
	}
}

func TestPercursoSugeridoEValidado(t *testing.T) {
	// BA → SP: o caminho mais curto passa por MG
	p, fim := SugerirPercurso("BA", "SP", []string{"SP"})
	if fim != "SP" || len(p) != 1 || p[0] != "MG" {
		t.Fatalf("BA→SP: %v %s", p, fim)
	}
	if err := ValidarPercurso("BA", "SP", p, []string{"SP"}); err != nil {
		t.Fatal(err)
	}
	// vizinhas: percurso vazio
	if p, _ := SugerirPercurso("BA", "SE", []string{"SE"}); len(p) != 0 {
		t.Fatalf("BA→SE: %v", p)
	}
	// sem UF final, termina na última entrega visitada, passando pelas outras
	p, fim = SugerirPercurso("BA", "", []string{"SE", "AL"})
	if fim != "SE" || len(p) != 1 || p[0] != "AL" {
		t.Fatalf("BA→AL→SE: %v %s", p, fim)
	}
	if err := ValidarPercurso("BA", "SE", p, []string{"SE", "AL"}); err != nil {
		t.Fatal(err)
	}
	// volta ao ponto de partida (SP → MG → SP)
	p, fim = SugerirPercurso("SP", "SP", []string{"MG"})
	if fim != "SP" || len(p) != 1 || p[0] != "MG" || ValidarPercurso("SP", "SP", p, []string{"MG"}) != nil {
		t.Fatalf("SP→MG→SP: %v %s", p, fim)
	}
	// dentro da mesma UF
	if err := ValidarPercurso("SP", "SP", nil, []string{"SP"}); err != nil {
		t.Fatal(err)
	}
	for nome, c := range map[string]func() error{
		"sem divisa":    func() error { return ValidarPercurso("BA", "SP", nil, nil) },
		"fora de ordem": func() error { return ValidarPercurso("BA", "SP", []string{"RJ", "MG"}, nil) },
		"repetida":      func() error { return ValidarPercurso("BA", "SP", []string{"MG", "MG"}, nil) },
		"entrega fora":  func() error { return ValidarPercurso("BA", "SE", nil, []string{"AL"}) },
	} {
		if c() == nil {
			t.Errorf("%s: aceitou", nome)
		}
	}
	// o XML de um manifesto BA → SP com percurso por MG passa no esquema
	m := mdfeBase()
	m.UFFim = "SP"
	m.Percurso = []string{"MG"}
	m.Descargas = []MDFeDescarga{{Municipio: MDFeMunicipio{Codigo: "3550308", Nome: "SAO PAULO"}, ChavesNFe: []string{chaveNFeMDFe(9)}}}
	cli := clienteMDFe(t, nil, nil)
	xml, chave, err := GerarXMLMDFe(m)
	if err != nil {
		t.Fatal(err)
	}
	ass, err := cli.AssinarMDFe(xml, chave)
	if err != nil || cli.validarMDFeAssinado(context.Background(), ass) != nil || !strings.Contains(string(ass), "<infPercurso><UFPer>MG</UFPer></infPercurso>") {
		t.Fatalf("XSD do percurso: %v", err)
	}
}
