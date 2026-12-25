package nfse

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/beevik/etree"
	dsig "github.com/russellhaering/goxmldsig"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
	"software.sslmate.com/src/go-pkcs12"
)

func dpsTeste() fiscal.DPS {
	dh := time.Date(2026, 11, 9, 12, 0, 0, 0, time.FixedZone("BRT", -10800))
	return fiscal.DPS{Ambiente: fiscal.Homologacao, Serie: 1, Numero: 1, Emissao: dh, Competencia: dh, MunicipioEmissao: "3550308",
		Prestador: fiscal.PrestadorNFSe{PessoaNFSe: fiscal.PessoaNFSe{Documento: "12345678000195", InscricaoMunicipal: "123", Nome: "PRESTADOR TESTE"}, Regime: fiscal.RegimeNFSe{SimplesNacional: 3, Apuracao: 1}},
		Tomador:   &fiscal.PessoaNFSe{Documento: "12345678909", Nome: "TOMADOR TESTE", Email: "tomador@nitrous.test", Endereco: &fiscal.Endereco{CodigoMunicipio: "3550308", CEP: "01001000", Logradouro: "Rua de Teste", Numero: "1", Bairro: "Centro"}},
		Servico:   fiscal.ServicoNFSe{CodigoTributacaoNacional: "010101", CodigoTributacaoMunicipal: "001", NBS: "115010000", Descricao: "Serviço de teste & suporte", MunicipioPrestacao: "3550308"},
		Valores:   fiscal.ValoresNFSe{Servicos: "100.00", DescontoIncondicionado: "1.00", DeducaoReducao: "2.00", NaoInformarTributos: true}, ISSQN: fiscal.ISSQNNFSe{Tributacao: 1, Retencao: 1, Aliquota: "2.00"}}
}

func chaveTeste() string {
	return "3550308" + "2" + "2" + "12345678000195" + "0000000000001" + "2611" + "123456789" + "0"
}
func eventoTeste() fiscal.CancelamentoNFSe {
	return fiscal.CancelamentoNFSe{Chave: chaveTeste(), DocumentoAutor: "12345678000195", Motivo: 1, Justificativa: "Erro nos dados do serviço de teste", Data: dpsTeste().Emissao}
}

func certificadoTeste(t *testing.T) (*sefaz.Certificado, *x509.Certificate) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "a1.nitrous.test"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}, IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pfx, err := pkcs12.Modern.Encode(key, cert, nil, "senha-teste")
	if err != nil {
		t.Fatal(err)
	}
	c, err := sefaz.CarregarA1(pfx, "senha-teste")
	if err != nil {
		t.Fatal(err)
	}
	return c, cert
}

// Verificação criptográfica independente do assinador (referência ao filho da raiz).
func verificarAssinatura(b []byte, cert *x509.Certificate) error {
	d := etree.NewDocument()
	if err := d.ReadFromBytes(b); err != nil {
		return err
	}
	sig := d.Root().FindElement("Signature")
	if sig == nil {
		return fmt.Errorf("assinatura ausente")
	}
	si := sig.FindElement("SignedInfo")
	ref := si.FindElement("Reference")
	id := strings.TrimPrefix(ref.SelectAttrValue("URI", ""), "#")
	var alvo *etree.Element
	for _, el := range d.Root().ChildElements() {
		if el.SelectAttrValue("Id", "") == id {
			alvo = el
		}
	}
	if alvo == nil {
		return fmt.Errorf("referência ausente")
	}
	can := dsig.MakeC14N10RecCanonicalizer()
	data, err := can.Canonicalize(alvo)
	if err != nil {
		return err
	}
	hash := sha1.Sum(data)
	if ref.FindElement("DigestValue").Text() != base64.StdEncoding.EncodeToString(hash[:]) {
		return fmt.Errorf("digest divergente")
	}
	data, err = can.Canonicalize(si)
	if err != nil {
		return err
	}
	hash = sha1.Sum(data)
	assinatura, err := base64.StdEncoding.DecodeString(sig.FindElement("SignatureValue").Text())
	if err != nil {
		return err
	}
	return rsa.VerifyPKCS1v15(cert.PublicKey.(*rsa.PublicKey), crypto.SHA1, hash[:], assinatura)
}

func TestDPSRegimesXSD(t *testing.T) {
	c, cert := certificadoTeste(t)
	for _, amb := range []fiscal.Ambiente{fiscal.Producao, fiscal.Homologacao} {
		for _, reg := range []int{1, 3} {
			for _, ret := range []int{1, 2} {
				t.Run(fmt.Sprintf("ambiente_%d_regime_%d_retencao_%d", amb, reg, ret), func(t *testing.T) {
					n := dpsTeste()
					n.Ambiente = amb
					n.Prestador.Regime.SimplesNacional = reg
					if reg == 1 {
						n.Prestador.Regime.Apuracao = 0
					}
					n.ISSQN.Retencao = ret
					b, id, err := GerarDPS(n)
					if err != nil {
						t.Fatal(err)
					}
					if id != "DPS355030821234567800019500001000000000000001" {
						t.Fatal(id)
					}
					b, err = c.Assinar(b, "infDPS")
					if err != nil {
						t.Fatal(err)
					}
					if err = verificarAssinatura(b, cert); err != nil {
						t.Fatal(err)
					}
					if err = ValidarXSD(t.Context(), amb, "DPS_v1.01.xsd", b, ""); err != nil {
						t.Fatal(err)
					}
					if bytes.Contains(b, []byte("<finNFSe>")) != (amb == fiscal.Homologacao) {
						t.Fatal("leiaute de outro ambiente")
					}
					if !bytes.Contains(b, []byte(fmt.Sprintf("<tpRetISSQN>%d</tpRetISSQN>", ret))) {
						t.Fatal("retenção incorreta")
					}
					if err = verificarAssinatura(bytes.Replace(b, []byte("100.00"), []byte("101.00"), 1), cert); err == nil {
						t.Fatal("aceitou adulteração")
					}
					// X-18: a mesma conferência, no verificador do motor (o que roda dentro de Assinar).
					if err = sefaz.VerificarAssinatura(b, "infDPS", cert); err != nil {
						t.Fatal(err)
					}
					if err = sefaz.VerificarAssinatura(bytes.Replace(b, []byte("100.00"), []byte("101.00"), 1), "infDPS", cert); !errors.Is(err, sefaz.ErrAssinatura) {
						t.Fatalf("a adulteração do DPS deveria derrubar a autoverificação: %v", err)
					}
				})
			}
		}
	}
}

func TestDPSMEICPFECNPJAlfanumerico(t *testing.T) {
	for _, doc := range []string{"12345678909", "12ABCDEF000195"} {
		t.Run(doc, func(t *testing.T) {
			n := dpsTeste()
			n.Prestador.Documento = doc
			n.Prestador.Regime = fiscal.RegimeNFSe{SimplesNacional: 2}
			b, id, err := GerarDPS(n)
			if err != nil {
				t.Fatal(err)
			}
			if !idDPSRE.MatchString(id) {
				t.Fatal(id)
			}
			if err = ValidarXSD(t.Context(), n.Ambiente, "DPS_v1.01.xsd", b, ""); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestDPSTributosFederais(t *testing.T) {
	n := dpsTeste()
	n.Emissao = n.Emissao.UTC()
	ret := 3
	n.Federais = fiscal.TributosFederaisNFSe{PISCOFINS: &fiscal.PISCOFINSNFSe{CST: "01", Base: "100.00", AliquotaPIS: "0.65", AliquotaCOFINS: "3.00", PIS: "0.65", COFINS: "3.00", TipoRetencao: &ret}, INSS: "11.00", IRRF: "1.50", CSLL: "1.00"}
	n.Valores.NaoInformarTributos = false
	n.Valores.TotaisTributos = &fiscal.TotaisTributosNFSe{Federal: "15.00", Estadual: "0.00", Municipal: "2.00"}
	b, _, err := GerarDPS(n)
	if err != nil {
		t.Fatal(err)
	}
	if err = ValidarXSD(t.Context(), n.Ambiente, "DPS_v1.01.xsd", b, ""); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b, []byte("2026-11-09T15:00:00+00:00")) {
		t.Fatal("UTC não foi serializado com fuso numérico exigido pelo XSD")
	}
	for _, campo := range []string{"vRetCP", "vRetIRRF", "vRetCSLL", "pAliqPis", "vCofins", "vTotTribMun"} {
		if !bytes.Contains(b, []byte("<"+campo+">")) {
			t.Fatal(campo)
		}
	}
}

func TestDPSRejeitaDadosInvalidos(t *testing.T) {
	casos := []struct {
		nome    string
		alterar func(*fiscal.DPS)
	}{
		{"numero", func(n *fiscal.DPS) { n.Numero = 0 }}, {"ambiente", func(n *fiscal.DPS) { n.Ambiente = 3 }}, {"competencia", func(n *fiscal.DPS) { n.Competencia = time.Time{} }},
		{"apuracao", func(n *fiscal.DPS) { n.Prestador.Regime.Apuracao = 0 }}, {"regime", func(n *fiscal.DPS) { n.Prestador.Regime.SimplesNacional = 4 }},
		{"decimal", func(n *fiscal.DPS) { n.Valores.Servicos = "100,00" }}, {"tribNac", func(n *fiscal.DPS) { n.Servico.CodigoTributacaoNacional = "0101" }},
		{"retencao_sem_tomador", func(n *fiscal.DPS) { n.ISSQN.Retencao = 2; n.Tomador = nil }}, {"imunidade", func(n *fiscal.DPS) { n.ISSQN.Tributacao = 2 }},
		{"totais_ambiguos", func(n *fiscal.DPS) { n.Valores.PercentualSimples = "6.00" }}, {"rtc", func(n *fiscal.DPS) { n.IBSCBS = &fiscal.IBSCBSDPS{} }},
		{"substituicao", func(n *fiscal.DPS) { n.Substituicao = &fiscal.SubstituicaoNFSe{Chave: "invalida", Motivo: "99"} }},
	}
	for _, tc := range casos {
		t.Run(tc.nome, func(t *testing.T) {
			n := dpsTeste()
			tc.alterar(&n)
			if _, _, err := GerarDPS(n); err == nil {
				t.Fatal("aceitou DPS inválida")
			}
		})
	}
}

func TestXSDBloqueiaLeiauteIncorreto(t *testing.T) {
	n := dpsTeste()
	b, _, _ := GerarDPS(n)
	for _, xml := range [][]byte{bytes.Replace(b, []byte("<nDPS>1</nDPS>"), nil, 1), bytes.Replace(b, []byte("<finNFSe>0</finNFSe>"), nil, 1), append([]byte(`<!DOCTYPE DPS [<!ENTITY x SYSTEM "file:///etc/passwd">]>`), b...)} {
		if err := ValidarXSD(t.Context(), n.Ambiente, "DPS_v1.01.xsd", xml, ""); err == nil {
			t.Fatal("aceitou XML inválido")
		}
	}
	if err := ValidarXSD(t.Context(), fiscal.Producao, "DPS_v1.01.xsd", b, ""); err == nil {
		t.Fatal("aceitou pacote de homologação em produção")
	}
	if err := ValidarXSD(t.Context(), n.Ambiente, "DPS_v1.01.xsd", b, "/executavel/inexistente"); err == nil {
		t.Fatal("aceitou runtime ausente")
	}
}

func TestCancelamentoAssinadoXSD(t *testing.T) {
	c, cert := certificadoTeste(t)
	for _, amb := range []fiscal.Ambiente{fiscal.Producao, fiscal.Homologacao} {
		t.Run(fmt.Sprint(amb), func(t *testing.T) {
			ev := eventoTeste()
			ev.Data = ev.Data.UTC()
			b, id, err := GerarCancelamento(amb, ev)
			if err != nil {
				t.Fatal(err)
			}
			if len(id) != 59 {
				t.Fatal(id)
			}
			b, err = c.Assinar(b, "infPedReg")
			if err != nil {
				t.Fatal(err)
			}
			if err = verificarAssinatura(b, cert); err != nil {
				t.Fatal(err)
			}
			if err = ValidarXSD(t.Context(), amb, "pedRegEvento_v1.01.xsd", b, ""); err != nil {
				t.Fatal(err)
			}
			if err = sefaz.VerificarAssinatura(b, "infPedReg", cert); err != nil {
				t.Fatal(err)
			}
			if err = sefaz.VerificarAssinatura(bytes.Replace(b, []byte("<tpAmb>"), []byte("<tpAmb> "), 1), "infPedReg", cert); !errors.Is(err, sefaz.ErrAssinatura) {
				t.Fatalf("a adulteração do pedido de registro deveria derrubar a autoverificação: %v", err)
			}
		})
	}
	ev := eventoTeste()
	ev.Justificativa = "curta"
	if _, _, err := GerarCancelamento(fiscal.Homologacao, ev); err == nil {
		t.Fatal("aceitou justificativa curta")
	}
}

func xmlNota(t *testing.T, id string) []byte {
	t.Helper()
	d := raiz("NFSe")
	inf := d.Root().CreateElement("infNFSe")
	inf.CreateAttr("Id", "NFS"+chaveTeste())
	tag(inf, "cLocIncid", "3550308")
	n := dpsTeste()
	b, _, err := GerarDPS(n)
	if err != nil {
		t.Fatal(err)
	}
	dd := etree.NewDocument()
	if err = dd.ReadFromBytes(b); err != nil {
		t.Fatal(err)
	}
	dd.Root().FindElement("infDPS").CreateAttr("Id", id)
	inf.AddChild(dd.Root())
	b, _ = d.WriteToBytes()
	return b
}

func TestClienteTLSMutuo(t *testing.T) {
	c, cert := certificadoTeste(t)
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	var chamadas atomic.Int32
	var modo atomic.Int32
	id, _ := IdDPS(dpsTeste())
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chamadas.Add(1)
		if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 {
			t.Error("cliente sem A1 validado")
		}
		w.Header().Set("Content-Type", "application/json")
		var body map[string]string
		if r.Method == http.MethodPost {
			if r.Header.Get("Content-Type") != "application/json" {
				t.Error("não usou JSON")
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
		}
		if modo.Load() == 1 {
			w.WriteHeader(422)
			_ = json.NewEncoder(w).Encode(resposta{TipoAmbiente: 2, IdDPS: id, Erros: []fiscal.ErroNFSe{{Codigo: "E1235", Descricao: "Falha no esquema XML do DF-e"}}})
			return
		}
		if modo.Load() == 2 {
			w.WriteHeader(401)
			_ = json.NewEncoder(w).Encode(resposta{TipoAmbiente: 2})
			return
		}
		if modo.Load() == 3 {
			http.Redirect(w, r, "https://outra.nitrous.test", http.StatusFound)
			return
		}
		if modo.Load() == 4 {
			_ = json.NewEncoder(w).Encode(resposta{TipoAmbiente: 2, Chave: chaveTeste(), XML: "base64-invalido"})
			return
		}
		if modo.Load() == 5 {
			_ = json.NewEncoder(w).Encode(resposta{TipoAmbiente: 1})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/eventos") {
			b, err := descompactar(body["pedidoRegistroEventoXmlGZipB64"])
			if err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			if err = verificarAssinatura(b, cert); err != nil {
				t.Error(err)
			}
			if err = ValidarXSD(r.Context(), 2, "pedRegEvento_v1.01.xsd", b, ""); err != nil {
				t.Error(err)
			}
			d := raiz("evento")
			inf := d.Root().CreateElement("infEvento")
			inf.CreateAttr("Id", "EVT"+chaveTeste()+"101101001")
			pedido := etree.NewDocument()
			_ = pedido.ReadFromBytes(b)
			inf.AddChild(pedido.Root())
			b, _ = d.WriteToBytes()
			gz, _ := compactar(b)
			_ = json.NewEncoder(w).Encode(resposta{TipoAmbiente: 2, Evento: gz})
			return
		}
		if strings.Contains(r.URL.Path, "/dps/") {
			_ = json.NewEncoder(w).Encode(resposta{TipoAmbiente: 2, IdDPS: id, Chave: chaveTeste()})
			return
		}
		if r.Method == http.MethodPost {
			b, err := descompactar(body["dpsXmlGZipB64"])
			if err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			if err = verificarAssinatura(b, cert); err != nil {
				t.Error(err)
			}
			if err = ValidarXSD(r.Context(), 2, "DPS_v1.01.xsd", b, ""); err != nil {
				t.Error(err)
			}
			if modo.Load() == 6 && !bytes.Contains(b, []byte("<chSubstda>"+chaveTeste()+"</chSubstda>")) {
				t.Error("substituição não enviada na DPS")
			}
		}
		gz, _ := compactar(xmlNota(t, id))
		_ = json.NewEncoder(w).Encode(resposta{TipoAmbiente: 2, IdDPS: id, Chave: chaveTeste(), XML: gz})
	}))
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS12, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool}
	srv.StartTLS()
	defer srv.Close()
	raizes := x509.NewCertPool()
	raizes.AddCert(srv.Certificate())
	cli, err := Novo(Config{Ambiente: 2, Certificado: c, URLBase: srv.URL + "/SefinNacional", Raizes: raizes})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	t.Run("emitir", func(t *testing.T) {
		r, err := cli.Emitir(t.Context(), dpsTeste())
		if err != nil || !r.Aceita() || r.Simulado || r.IdDPS != id || r.MunicipioIncidencia != "3550308" {
			t.Fatal(r, err)
		}
	})
	t.Run("rejeitar", func(t *testing.T) {
		modo.Store(1)
		defer modo.Store(0)
		r, err := cli.Emitir(t.Context(), dpsTeste())
		if err != nil || r.Aceita() || !strings.Contains(r.Mensagem(), "E1235") {
			t.Fatal(r, err)
		}
	})
	t.Run("consultar", func(t *testing.T) {
		r, err := cli.Consultar(t.Context(), chaveTeste())
		if err != nil || !r.Aceita() {
			t.Fatal(r, err)
		}
	})
	t.Run("consultar_DPS", func(t *testing.T) {
		r, err := cli.ConsultarDPS(t.Context(), id)
		if err != nil || r.Chave != chaveTeste() {
			t.Fatal(r, err)
		}
	})
	t.Run("baixar_XML", func(t *testing.T) {
		b, err := cli.BaixarXML(t.Context(), chaveTeste())
		if err != nil || !bytes.Contains(b, []byte("<NFSe")) {
			t.Fatal(string(b), err)
		}
	})
	t.Run("cancelar", func(t *testing.T) {
		r, err := cli.Cancelar(t.Context(), eventoTeste())
		if err != nil || !r.Aceita() || r.IdEvento == "" {
			t.Fatal(r, err)
		}
	})
	t.Run("substituir", func(t *testing.T) {
		modo.Store(6)
		defer modo.Store(0)
		r, err := cli.Substituir(t.Context(), dpsTeste(), fiscal.SubstituicaoNFSe{Chave: chaveTeste(), Motivo: "99", Justificativa: "Correção dos dados do serviço de teste"})
		if err != nil || !r.Aceita() {
			t.Fatal(r, err)
		}
	})
	for nome, m := range map[string]int32{"acesso_negado": 2, "redirect": 3, "gzip_invalido": 4, "outro_ambiente": 5} {
		t.Run(nome, func(t *testing.T) {
			modo.Store(m)
			defer modo.Store(0)
			if _, err := cli.Consultar(t.Context(), chaveTeste()); err == nil {
				t.Fatal("aceitou falha do protocolo")
			}
		})
	}
	t.Run("bloquear_antes_HTTP", func(t *testing.T) {
		antes := chamadas.Load()
		n := dpsTeste()
		n.Ambiente = fiscal.Producao
		if _, err := cli.Emitir(t.Context(), n); err == nil {
			t.Fatal("ambiente divergente")
		}
		n = dpsTeste()
		n.Tomador.Endereco.CEP = "cep-invalido"
		if _, err := cli.Emitir(t.Context(), n); err == nil {
			t.Fatal("XSD não bloqueou")
		}
		if chamadas.Load() != antes {
			t.Fatal("enviou XML inválido")
		}
		if _, err := cli.BaixarDANFSe(t.Context(), chaveTeste()); !errors.Is(err, ErrDANFSeIndisponivel) {
			t.Fatal(err)
		}
		if chamadas.Load() != antes {
			t.Fatal("DANFSe acessou API descontinuada")
		}
	})
	t.Run("validar_servidor", func(t *testing.T) {
		semRaizes, err := Novo(Config{Ambiente: 2, Certificado: c, URLBase: srv.URL})
		if err != nil {
			t.Fatal(err)
		}
		defer semRaizes.Close()
		if _, err = semRaizes.Consultar(t.Context(), chaveTeste()); err == nil {
			t.Fatal("aceitou servidor não confiável")
		}
	})
}

func TestRespostaVinculadaELimites(t *testing.T) {
	ret := fiscal.RetornoNFSe{Erros: []fiscal.ErroNFSe{{Codigo: "E999", Mensagem: "Requisição de teste rejeitada"}}}
	if ret.Aceita() || !strings.Contains(ret.Mensagem(), "Requisição de teste rejeitada") {
		t.Fatal("não apresentou mensagem estruturada da API")
	}
	ret.Erros[0].Mensagem = ""
	if !strings.Contains(ret.Mensagem(), "Requisição rejeitada pelo Sistema Nacional") {
		t.Fatal("erro sem descrição ficou sem orientação")
	}
	id, _ := IdDPS(dpsTeste())
	gz, _ := compactar(xmlNota(t, id))
	ok := resposta{IdDPS: id, Chave: chaveTeste(), XML: gz}
	if _, err := preencherNota(ok, chaveTeste(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := preencherNota(ok, strings.Repeat("1", 50), id); err == nil {
		t.Fatal("chave divergente")
	}
	if _, err := preencherNota(ok, "", strings.Replace(id, "DPS", "DPS0", 1)); err == nil {
		t.Fatal("DPS divergente")
	}
	xml := bytes.Replace(xmlNota(t, id), []byte("NFS"+chaveTeste()), []byte("NFS"+strings.Repeat("1", 50)), 1)
	ok.XML, _ = compactar(xml)
	if _, err := preencherNota(ok, "", id); err == nil {
		t.Fatal("XML de outra chave")
	}
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	_, _ = w.Write(bytes.Repeat([]byte("x"), limiteResposta+1))
	_ = w.Close()
	if _, err := descompactar(base64.StdEncoding.EncodeToString(b.Bytes())); err == nil {
		t.Fatal("aceitou GZip acima do limite")
	}
	if _, err := lerXML([]byte(`<!DOCTYPE NFSe><NFSe xmlns="`+Namespace+`"/>`), "NFSe"); err == nil {
		t.Fatal("aceitou DTD")
	}
}

func TestSimuladoConcorrenciaESubstituicao(t *testing.T) {
	s := &Simulado{}
	n := dpsTeste()
	r, err := s.Emitir(t.Context(), n)
	if err != nil || !r.Simulado || !r.Aceita() {
		t.Fatal(r, err)
	}
	original := r.Chave
	r.XML[0] = 'x'
	consultada, err := s.Consultar(t.Context(), original)
	if err != nil || consultada.XML[0] != '<' {
		t.Fatal("estado exposto", err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Go(func() {
			if _, err := s.ConsultarDPS(t.Context(), r.IdDPS); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	n.Numero++
	substituta, err := s.Substituir(t.Context(), n, fiscal.SubstituicaoNFSe{Chave: original, Motivo: "99", Justificativa: "Substituição do serviço de teste"})
	if err != nil || !substituta.Aceita() || substituta.Chave == original {
		t.Fatal(substituta, err)
	}
	r, err = s.Consultar(t.Context(), original)
	if err != nil || r.IdEvento != "SIM_SUBSTITUICAO" {
		t.Fatal(r, err)
	}
	ev := eventoTeste()
	ev.Chave = substituta.Chave
	r, err = s.Cancelar(t.Context(), ev)
	if err != nil || r.IdEvento != "SIM_CANCELAMENTO" {
		t.Fatal(r, err)
	}
	if _, err = s.Cancelar(t.Context(), ev); err == nil {
		t.Fatal("cancelamento repetido")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = s.Emitir(ctx, n); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

// As informações complementares saem em infoCompl/xInfComp, logo depois de cServ, e passam no XSD oficial dos dois ambientes.
func TestInformacoesComplementaresNaDPS(t *testing.T) {
	for _, amb := range []fiscal.Ambiente{fiscal.Producao, fiscal.Homologacao} {
		n := dpsTeste()
		n.Ambiente = amb
		n.Servico.InformacoesComplementares = "Documento emitido por ME ou EPP optante pelo Simples Nacional.\nPedido 123 & <teste>"
		b, _, err := GerarDPS(n)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "</cServ><infoCompl><xInfComp>Documento emitido por ME ou EPP optante pelo Simples Nacional. Pedido 123 &amp; &lt;teste&gt;</xInfComp></infoCompl></serv>") {
			t.Fatalf("xInfComp fora do lugar: %s", b)
		}
		if err = ValidarXSD(t.Context(), amb, "DPS_v1.01.xsd", b, ""); err != nil {
			t.Fatalf("ambiente %d: %v", amb, err)
		}
		n.Servico.InformacoesComplementares = strings.Repeat("x", 2001)
		if _, _, err = GerarDPS(n); err == nil {
			t.Fatal("aceitou mais de 2000 caracteres")
		}
		// O XSD de produção só aceita Latin-1 em xInfComp; o de homologação aceita qualquer caractere.
		n.Servico.InformacoesComplementares = "Prazo de pagamento – 30 dias"
		if _, _, err = GerarDPS(n); (err != nil) != (amb == fiscal.Producao) {
			t.Fatalf("ambiente %d, caractere fora do Latin-1: %v", amb, err)
		}
		n.Servico.InformacoesComplementares = "  "
		if b, _, err = GerarDPS(n); err != nil || strings.Contains(string(b), "xInfComp") {
			t.Fatalf("só espaços não gera o elemento: %v", err)
		}
	}
}

// Só um código que a Sefin devolveu decide o destino da nota: erro de transporte e códigos desconhecidos não.
func TestCodigosEstruturados(t *testing.T) {
	s := &Simulado{}
	r, err := s.ConsultarDPS(t.Context(), "DPS355030821234567800019500001000000000000009")
	if err != nil || !DPSNaoEncontrada(r) || DPSDuplicada(r) {
		t.Fatalf("o simulado responde com código, não com erro de transporte: %+v %v", r, err)
	}
	if DPSNaoEncontrada(fiscal.RetornoNFSe{Erros: []fiscal.ErroNFSe{{Codigo: "E9999", Descricao: "DPS não encontrada"}}}) {
		t.Fatal("o texto não decide: só o código")
	}
	dup, err := func() (fiscal.RetornoNFSe, error) {
		d := dpsTeste()
		if _, err := s.Emitir(t.Context(), d); err != nil {
			return fiscal.RetornoNFSe{}, err
		}
		return s.Emitir(t.Context(), d)
	}()
	if err != nil || !DPSDuplicada(dup) {
		t.Fatalf("DPS repetida: %+v %v", dup, err)
	}
}

// IBS/CBS na DPS de homologação (infDPS/IBSCBS); em produção, sem a liberação da loja, é recusado.
func TestDPSIBSCBSHomologacaoXSD(t *testing.T) {
	n := dpsTeste()
	n.Ambiente = fiscal.Homologacao
	n.IBSCBS = &fiscal.IBSCBSDPS{FinalidadeConsumo: 0, IndicadorOperacao: "010101", IndicadorDestino: 0, CST: "000", Classificacao: "000001"}
	b, _, err := GerarDPS(n)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b, []byte("<IBSCBS>")) || !bytes.Contains(b, []byte("<cClassTrib>000001</cClassTrib>")) {
		t.Fatalf("grupo IBSCBS ausente: %s", b)
	}
	if err := ValidarXSD(t.Context(), fiscal.Homologacao, "DPS_v1.01.xsd", b, ""); err != nil {
		t.Fatalf("o XSD de homologação reprovou a DPS com IBS/CBS: %v", err)
	}
	// Em produção o motor recusa antes de gerar quando a loja não liberou o envio.
	n.Ambiente = fiscal.Producao
	if _, _, err := GerarDPS(n); err == nil || !bytes.Contains([]byte(err.Error()), []byte("produção")) {
		t.Fatalf("produção devia bloquear IBS/CBS: %v", err)
	}
	// Dados inválidos.
	n.Ambiente = fiscal.Homologacao
	for _, g := range []fiscal.IBSCBSDPS{{IndicadorOperacao: "1", CST: "000", Classificacao: "000001"}, {IndicadorOperacao: "010101", CST: "00", Classificacao: "000001"}, {IndicadorOperacao: "010101", CST: "000", Classificacao: "1"}, {IndicadorOperacao: "010101", CST: "000", Classificacao: "000001", IndicadorDestino: 2}} {
		g := g
		n.IBSCBS = &g
		if _, _, err := GerarDPS(n); err == nil {
			t.Errorf("aceitou %+v", g)
		}
	}
}

// rtc-55: com a loja liberada, a DPS de produção leva o IBSCBS na estrutura do XSD 1.01 de produção (finNFSe dentro do grupo e
// CST/cClassTrib em valores/trib/gIBSCBS), diferente da homologação.
func TestDPSIBSCBSProducaoXSD(t *testing.T) {
	n := dpsTeste()
	n.Ambiente = fiscal.Producao
	semGrupo, _, err := GerarDPS(n)
	if err != nil {
		t.Fatal(err)
	}
	for _, consumo := range []int{0, 1} {
		n.IBSCBS = &fiscal.IBSCBSDPS{FinalidadeConsumo: consumo, IndicadorOperacao: "100301", CST: "000", Classificacao: "000001", LiberadoProducao: true}
		b, _, err := GerarDPS(n)
		if err != nil {
			t.Fatal(err)
		}
		if err := ValidarXSD(t.Context(), fiscal.Producao, "DPS_v1.01.xsd", b, ""); err != nil {
			t.Fatalf("o XSD de produção reprovou a DPS com IBS/CBS: %v\n%s", err, b)
		}
		x := string(b)
		for _, trecho := range []string{"<IBSCBS><finNFSe>0</finNFSe>", "<cIndOp>100301</cIndOp>", "<trib><gIBSCBS><CST>000</CST><cClassTrib>000001</cClassTrib></gIBSCBS></trib>"} {
			if !strings.Contains(x, trecho) {
				t.Errorf("falta %s: %s", trecho, x)
			}
		}
		if strings.Count(x, "<finNFSe>") != 1 || strings.Contains(x, "<indFinal>1</indFinal>") != (consumo == 1) {
			t.Errorf("finNFSe ou indFinal fora do lugar: %s", x)
		}
		ini, fim := strings.Index(x, "<IBSCBS>"), strings.Index(x, "</IBSCBS>")
		if ini < 0 || fim < 0 || x[:ini]+x[fim+len("</IBSCBS>"):] != string(semGrupo) {
			t.Errorf("o grupo mudou mais que o próprio IBSCBS: %s", x)
		}
	}
}
