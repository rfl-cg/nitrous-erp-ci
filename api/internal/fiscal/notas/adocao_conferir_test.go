package notas

import (
	"crypto/sha1" // Mesmo SHA-1 do QR Code v2 da NFC-e e do digest do XMLDSig (exigência do fisco); aqui só calcula o valor esperado.
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/beevik/etree"
	dsig "github.com/russellhaering/goxmldsig"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/apperr"
)

// TEST-120: a adoção do XML de uma NF-e autorizada fora do sistema (fiscal/notas/adocao.go) sem banco. Os XMLs são SINTÉTICOS
// (testdata/adocao): CNPJ de teste 11222333000181, e-mails @nitrous.test, nada de cliente (regra 10). Fixa o que o código faz hoje.

// Chaves de teste, com o dígito verificador conferido à mão (módulo 11) e o mês 2501 (janeiro de 2025: passado, sem depender do relógio).
const (
	adocChave          = "29250111222333000181550010000001231123456785" // BA, 2501, CNPJ, mod 55, série 1, nº 123, tpEmis 1, cNF 12345678
	adocChaveOutra     = "29250111222333000181550010000001241123456782" // o mesmo, nº 124
	adocChaveEmis6     = "29250111222333000181550010000001236123456786" // tpEmis 6 (contingência)
	adocChaveFutura    = "29991211222333000181550010000001231123456786" // 2099-12
	adocChaveNFCe      = "29250111222333000181650010000000451876543213" // mod 65, nº 45
	adocChaveNFCeOutra = "29250111222333000181650010000000461876543210" // mod 65, nº 46
)

const (
	adocProtocolo = "129250000000001"
	adocURLQR     = "https://qr.sefaz.invalid/nfce/qrcode"
	adocURLChave  = "https://consulta.sefaz.invalid/nfce/chave"
)

func adocFixture(t *testing.T, nome string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "adocao", nome))
	if err != nil {
		t.Fatalf("ler testdata/adocao/%s: %v", nome, err)
	}
	return string(b)
}

// adocTroca troca todas as ocorrências de velho por novo e falha se não houver nenhuma: um caso que não muda nada não testa nada.
func adocTroca(t *testing.T, s, velho, novo string) string {
	t.Helper()
	if !strings.Contains(s, velho) {
		t.Fatalf("o XML de teste não tem %q", velho)
	}
	return strings.ReplaceAll(s, velho, novo)
}

// adocCorta remove de s o trecho que vai de ini até fim (inclusive).
func adocCorta(t *testing.T, s, ini, fim string) string {
	t.Helper()
	i := strings.Index(s, ini)
	if i < 0 {
		t.Fatalf("o XML de teste não tem %q", ini)
	}
	j := strings.Index(s[i:], fim)
	if j < 0 {
		t.Fatalf("o XML de teste não tem %q depois de %q", fim, ini)
	}
	return s[:i] + s[i+j+len(fim):]
}

func adocElemento(t *testing.T, xml string) *etree.Element {
	t.Helper()
	d := etree.NewDocument()
	if err := d.ReadFromString(xml); err != nil {
		t.Fatalf("XML de teste inválido: %v", err)
	}
	return d.Root()
}

// adocEntrada é o que a conferência recebe: o XML adotado, o que o Nitrous geraria e a resposta da consulta.
type adocEntrada struct {
	proc, consulta string
	c              conferenciaAdocao
}

// adocBase monta a entrada que passa: NF-e 55 nº 123 de 2025-01-15 na homologação, no simulador (que não assina).
func adocBase(t *testing.T) adocEntrada {
	t.Helper()
	consulta := adocFixture(t, "consulta_autorizada.xml")
	return adocEntrada{
		proc:     adocFixture(t, "nfeproc_autorizado.xml"),
		consulta: consulta,
		c: conferenciaAdocao{
			nota:     NotaFiscal{Modelo: NFe, Serie: 1, Numero: 123, Ambiente: 2},
			cnpj:     "11222333000181",
			uf:       "BA",
			chave:    adocChave,
			local:    adocElemento(t, adocFixture(t, "infnfe_local.xml")),
			consulta: fiscal.Retorno{CStat: 100, Protocolo: adocProtocolo, XMLResposta: []byte(consulta)},
			simulado: true,
		},
	}
}

func (e adocEntrada) conferir() (adocaoVerificada, *recusaAdocao) {
	e.c.consulta.XMLResposta = []byte(e.consulta)
	return conferirAdocao([]byte(e.proc), e.c)
}

// adocDigest refaz o digest do infNFe como o código faz (NFe remontado fora do nfeProc e canonicalizado): serve para os casos com
// digVal preenchido.
func adocDigest(t *testing.T, proc string) string {
	t.Helper()
	nfe := adocElemento(t, proc).SelectElement("NFe")
	nova := etree.NewDocument().CreateElement("NFe")
	nova.CreateAttr("xmlns", nsNFe)
	for _, f := range nfe.ChildElements() {
		nova.AddChild(f.Copy())
	}
	canon, err := dsig.MakeC14N10RecCanonicalizer().Canonicalize(nova.SelectElement("infNFe"))
	if err != nil {
		t.Fatalf("canonicalizar: %v", err)
	}
	h := sha1.Sum(canon)
	return base64.StdEncoding.EncodeToString(h[:])
}

func TestAdocaoConferirAceitaONFeAutorizado(t *testing.T) {
	v, rec := adocBase(t).conferir()
	if rec != nil {
		t.Fatalf("a nota deveria ser adotada: %v %v", rec, rec.diferencas)
	}
	if v.chave != adocChave || v.cnf != "12345678" || v.protocolo != adocProtocolo || v.cstat != 100 || v.motivo != "Autorizado o uso da NF-e" {
		t.Fatalf("dados da adoção errados: %+v", v)
	}
	if got := v.emissao.UTC().Format("2006-01-02T15:04:05Z"); got != "2025-01-15T13:00:00Z" {
		t.Fatalf("emissão = %s, quer 2025-01-15T13:00:00Z (10h no fuso -03:00)", got)
	}
	if v.dataSaida == nil || v.dataSaida.UTC().Format("15:04") != "14:30" {
		t.Fatalf("dataSaida = %v, quer 11h30 no fuso -03:00 (14:30 UTC)", v.dataSaida)
	}
	if got := v.recebidoEm.UTC().Format("15:04:05"); got != "13:00:05" {
		t.Fatalf("recebidoEm = %s, quer 13:00:05 UTC", got)
	}

	// O que se grava é um nfeProc remontado: a NFe sem o xmlns próprio e o protNFe da CONSULTA.
	d := etree.NewDocument()
	if err := d.ReadFromBytes(v.proc); err != nil {
		t.Fatalf("o proc remontado não é XML: %v", err)
	}
	raiz := d.Root()
	if raiz.Tag != "nfeProc" || raiz.SelectAttrValue("xmlns", "") != nsNFe || raiz.SelectAttrValue("versao", "") != "4.00" {
		t.Fatalf("raiz do proc remontado errada: %s", v.proc)
	}
	if rec := filhosExatos(raiz, "NFe", "protNFe"); rec != nil {
		t.Fatalf("proc remontado: %v", rec)
	}
	if raiz.SelectElement("NFe").SelectAttr("xmlns") != nil {
		t.Fatal("a NFe dentro do nfeProc não deveria repetir o xmlns")
	}
	if textoDe(raiz, "protNFe", "infProt", "nProt") != adocProtocolo {
		t.Fatalf("o protocolo do proc remontado não é o da consulta: %s", v.proc)
	}
	if !strings.HasPrefix(string(v.proc), `<?xml version="1.0" encoding="UTF-8"?>`) {
		t.Fatalf("falta a declaração XML: %.60s", v.proc)
	}
}

// O que a SEFAZ pode ter diferente (Id, cNF, cDV, datas, tpEmis, infRespTec) não conta como diferença: o XML de amostra já traz
// dhSaiEnt e infRespTec que a nota local não tem, e o caso acima passa.
func TestAdocaoConferirDigestDoProtocolo(t *testing.T) {
	e := adocBase(t)
	digest := adocDigest(t, e.proc)
	com := func(dv string) adocEntrada {
		x := e
		x.proc = adocTroca(t, e.proc, "</infProt>", "<digVal>"+dv+"</digVal></infProt>")
		x.consulta = adocTroca(t, e.consulta, "</infProt>", "<digVal>"+dv+"</digVal></infProt>")
		return x
	}
	if _, rec := com(digest).conferir(); rec != nil {
		t.Fatalf("o digVal igual ao digest do infNFe deveria passar: %v", rec)
	}
	// Digest diferente (o XML foi adulterado depois da autorização, ou o protocolo é de outro documento).
	if _, rec := com("AAAAAAAAAAAAAAAAAAAAAAAAAAA=").conferir(); rec == nil || !strings.Contains(rec.motivo, "o digest do protocolo da SEFAZ não é o do infNFe recebido") {
		t.Fatalf("digest diferente deveria ser recusado: %v", rec)
	}
	// Mudar um byte do infNFe muda o digest e o protocolo deixa de valer (a mudança é do mesmo valor ignorado: Id/cNF não, só texto
	// que a comparação aceita, como o nome do responsável técnico).
	x := com(digest)
	x.proc = adocTroca(t, x.proc, "Contato de teste", "Contato alterado")
	if _, rec := x.conferir(); rec == nil || !strings.Contains(rec.motivo, "digest") {
		t.Fatalf("infNFe alterado com o digVal antigo deveria ser recusado pelo digest: %v", rec)
	}
	// O que veio junto do XML tem de coincidir com a consulta, digVal inclusive.
	x = com(digest)
	x.proc = adocTroca(t, x.proc, "<digVal>"+digest+"</digVal>", "<digVal>AAAAAAAAAAAAAAAAAAAAAAAAAAA=</digVal>")
	if _, rec := x.conferir(); rec == nil || !strings.Contains(rec.motivo, "difere do confirmado pela SEFAZ (digVal)") {
		t.Fatalf("digVal do XML diferente do da consulta deveria ser recusado: %v", rec)
	}
}

func TestAdocaoConferirRecusas(t *testing.T) {
	casos := []struct {
		nome   string
		ajusta func(t *testing.T, e *adocEntrada)
		espera string
	}{
		// Leitura e estrutura do nfeProc.
		{"arquivo vazio", func(t *testing.T, e *adocEntrada) { e.proc = "" }, "vazio ou é grande demais"},
		{"não é XML", func(t *testing.T, e *adocEntrada) { e.proc = "<nfeProc><NFe></nfeProc>" }, "não é um XML válido"},
		{"raiz errada", func(t *testing.T, e *adocEntrada) { e.proc = adocTroca(t, e.proc, "nfeProc", "procNFe") }, "a raiz do XML não é o nfeProc da NF-e"},
		{"namespace errado", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, `xmlns="http://www.portalfiscal.inf.br/nfe"`, `xmlns="http://www.portalfiscal.inf.br/nfe/outro"`)
		}, "a raiz do XML não é o nfeProc da NF-e"},
		{"raiz sem namespace", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, ` xmlns="http://www.portalfiscal.inf.br/nfe"`, "")
		}, "a raiz do XML não é o nfeProc da NF-e"},
		{"atributo inesperado no nfeProc", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, "<nfeProc ", `<nfeProc extra="1" `)
		}, "o elemento nfeProc tem o atributo inesperado extra"},
		{"atributo repetido no nfeProc", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, `versao="4.00">`+"\n  <NFe>", `versao="4.00" versao="4.00">`+"\n  <NFe>")
		}, "o elemento nfeProc repete o atributo versao"},
		{"atributo repetido no infNFe", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, `<infNFe Id="NFe`+adocChave+`" versao="4.00">`, `<infNFe Id="NFe`+adocChave+`" versao="4.00" Id="NFeOutra">`)
		}, "o elemento infNFe repete o atributo Id"},
		{"atributo inesperado no NFe", func(t *testing.T, e *adocEntrada) { e.proc = adocTroca(t, e.proc, "<NFe>", `<NFe foo="1">`) }, "o elemento NFe tem o atributo inesperado foo"},
		{"atributo inesperado no infNFe", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, `versao="4.00">`+"\n      <ide>", `versao="4.00" foo="1">`+"\n      <ide>")
		}, "o elemento infNFe tem o atributo inesperado foo"},
		{"namespace estranho no meio da árvore", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, "<NFe>", `<NFe xmlns="http://example.org/x">`)
		}, "o elemento NFe declara um namespace não permitido"},
		{"prefixo de namespace declarado", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, "<NFe>", `<NFe xmlns:n="http://www.portalfiscal.inf.br/nfe">`)
		}, "o elemento NFe declara um namespace não permitido"},
		{"comentário dentro do XML", func(t *testing.T, e *adocEntrada) { e.proc = adocTroca(t, e.proc, "<NFe>", "<NFe><!-- oculto -->") }, "traz comentário ou instrução de processamento"},
		{"texto solto ao lado de elementos", func(t *testing.T, e *adocEntrada) { e.proc = adocTroca(t, e.proc, "<emit>", "<emit>texto solto") }, "o elemento emit mistura texto com elementos"},
		{"protocolo ausente no XML", func(t *testing.T, e *adocEntrada) { e.proc = adocCorta(t, e.proc, "<protNFe", "</protNFe>") },
			"o grupo nfeProc deveria ter exatamente [NFe, protNFe] e tem [NFe]"},
		{"filho a mais no nfeProc", func(t *testing.T, e *adocEntrada) { e.proc = adocTroca(t, e.proc, "</nfeProc>", "<extra/></nfeProc>") },
			"o grupo nfeProc deveria ter exatamente [NFe, protNFe] e tem [NFe, protNFe, extra]"},
		{"assinatura no simulador", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, "</NFe>", `<Signature xmlns="http://www.w3.org/2000/09/xmldsig#"/></NFe>`)
		}, "o grupo NFe deveria ter exatamente [infNFe] e tem [infNFe, Signature]"},
		{"sem assinatura fora do simulador", func(t *testing.T, e *adocEntrada) { e.c.simulado = false },
			"o grupo NFe deveria ter exatamente [infNFe, Signature] e tem [infNFe]"},
		{"assinatura sem o certificado da loja", func(t *testing.T, e *adocEntrada) {
			e.c.simulado = false
			e.proc = adocTroca(t, e.proc, "</NFe>", `<Signature xmlns="http://www.w3.org/2000/09/xmldsig#"/></NFe>`)
		}, "o certificado da loja não está disponível"},
		{"NFC-e sem o infNFeSupl", func(t *testing.T, e *adocEntrada) { e.c.nota.Modelo = NFCe },
			"o grupo NFe deveria ter exatamente [infNFe, infNFeSupl] e tem [infNFe]"},

		// Versão e chave.
		{"versão desconhecida", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, `Id="NFe`+adocChave+`" versao="4.00"`, `Id="NFe`+adocChave+`" versao="3.10"`)
		}, "a versão do leiaute não é a 4.00"},
		{"Id sem o prefixo NFe", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, `Id="NFe`+adocChave+`"`, `Id="`+adocChave+`"`)
		}, "o Id do infNFe não é uma chave de acesso válida"},
		{"Id com dígito verificador errado", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, `Id="NFe`+adocChave+`"`, `Id="NFe29250111222333000181550010000001231123456780"`)
		}, "o Id do infNFe não é uma chave de acesso válida"},
		{"Id curto", func(t *testing.T, e *adocEntrada) { e.proc = adocTroca(t, e.proc, `Id="NFe`+adocChave+`"`, `Id="NF"`) }, "o Id do infNFe não é uma chave de acesso válida"},
		{"chave diferente da consulta", func(t *testing.T, e *adocEntrada) { e.c.chave = adocChaveOutra },
			"a chave do XML (" + adocChave + ") não é a que a SEFAZ tem para a numeração (" + adocChaveOutra + ")"},
		{"chave de outro número", func(t *testing.T, e *adocEntrada) { e.c.nota.Numero = 124 }, "a chave é de outra UF, empresa, modelo, série ou número"},
		{"chave de outra empresa", func(t *testing.T, e *adocEntrada) { e.c.cnpj = "99888777000166" }, "a chave é de outra UF, empresa, modelo, série ou número"},
		{"chave de outra UF", func(t *testing.T, e *adocEntrada) { e.c.uf = "SP" }, "a chave é de outra UF, empresa, modelo, série ou número"},
		{"chave de outra série", func(t *testing.T, e *adocEntrada) { e.c.nota.Serie = 2 }, "a chave é de outra UF, empresa, modelo, série ou número"},
		{"chave de contingência", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, adocChave, adocChaveEmis6)
			e.consulta = adocTroca(t, e.consulta, adocChave, adocChaveEmis6)
			e.c.chave = adocChaveEmis6
		}, "só se adota nota de emissão normal (tpEmis 1)"},
		{"tpEmis do XML de contingência", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, "<tpEmis>1</tpEmis>", "<tpEmis>6</tpEmis>")
		},
			"só se adota nota de emissão normal (tpEmis 1)"},
		{"data de contingência", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, "</tpEmis>", "</tpEmis><dhCont>2025-01-15T09:00:00-03:00</dhCont>")
		}, "a nota traz data e justificativa de contingência"},
		{"justificativa de contingência", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, "</tpEmis>", "</tpEmis><xJust>Falha de teste na internet da loja</xJust>")
		}, "a nota traz data e justificativa de contingência"},
		{"cNF diferente da chave", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, "<cNF>12345678</cNF>", "<cNF>11111111</cNF>")
		},
			"o cNF ou o dígito verificador do XML não são os da chave"},
		{"cDV diferente da chave", func(t *testing.T, e *adocEntrada) { e.proc = adocTroca(t, e.proc, "<cDV>5</cDV>", "<cDV>9</cDV>") },
			"o cNF ou o dígito verificador do XML não são os da chave"},
		{"modelo do XML", func(t *testing.T, e *adocEntrada) { e.proc = adocTroca(t, e.proc, "<mod>55</mod>", "<mod>65</mod>") },
			"modelo, série, número ou CNPJ do emitente não são os da nota"},
		{"série do XML", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, "<serie>1</serie>", "<serie>2</serie>")
		},
			"modelo, série, número ou CNPJ do emitente não são os da nota"},
		{"número do XML", func(t *testing.T, e *adocEntrada) { e.proc = adocTroca(t, e.proc, "<nNF>123</nNF>", "<nNF>124</nNF>") },
			"modelo, série, número ou CNPJ do emitente não são os da nota"},
		{"CNPJ do emitente do XML", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, "<CNPJ>11222333000181</CNPJ>", "<CNPJ>99888777000166</CNPJ>")
		}, "modelo, série, número ou CNPJ do emitente não são os da nota"},
		{"ambiente do XML", func(t *testing.T, e *adocEntrada) { e.c.nota.Ambiente = 1 }, "o ambiente do XML não é o da nota"},

		// Datas.
		{"data de emissão inválida", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, "<dhEmi>2025-01-15T10:00:00-03:00</dhEmi>", "<dhEmi>15/01/2025</dhEmi>")
		}, "a data de emissão do XML é inválida"},
		{"mês da emissão diferente da chave", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, "<dhEmi>2025-01-15T10:00:00-03:00</dhEmi>", "<dhEmi>2025-02-15T10:00:00-03:00</dhEmi>")
		}, "o mês da chave não é o da data de emissão do XML"},
		{"emissão no futuro", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, adocChave, adocChaveFutura)
			e.proc = adocTroca(t, e.proc, "<cDV>5</cDV>", "<cDV>6</cDV>")
			e.proc = adocTroca(t, e.proc, "<dhEmi>2025-01-15T10:00:00-03:00</dhEmi>", "<dhEmi>2099-12-15T10:00:00-03:00</dhEmi>")
			e.consulta = adocTroca(t, e.consulta, adocChave, adocChaveFutura)
			e.c.chave = adocChaveFutura
		}, "a data de emissão do XML está no futuro"},
		{"data de saída inválida", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, "<dhSaiEnt>2025-01-15T11:30:00-03:00</dhSaiEnt>", "<dhSaiEnt>amanhã</dhSaiEnt>")
		}, "a data de saída do XML é inválida"},

		// Protocolo da consulta.
		{"cStat diferente de autorizado", func(t *testing.T, e *adocEntrada) { e.c.consulta.CStat = 101 },
			"a SEFAZ não confirma esta chave como autorizada na consulta (cStat 101)"},
		{"cStat 217 (nota não consta)", func(t *testing.T, e *adocEntrada) { e.c.consulta.CStat = 217 },
			"a SEFAZ não confirma esta chave como autorizada na consulta (cStat 217)"},
		{"consulta sem o número do protocolo", func(t *testing.T, e *adocEntrada) { e.c.consulta.Protocolo = "" },
			"a consulta da SEFAZ não traz o número do protocolo"},
		{"resposta da consulta inválida", func(t *testing.T, e *adocEntrada) { e.consulta = "<retConsSitNFe>" }, "a resposta da consulta é inválida"},
		{"resposta da consulta vazia", func(t *testing.T, e *adocEntrada) { e.consulta = "" }, "a resposta da consulta é inválida"},
		{"consulta sem protNFe", func(t *testing.T, e *adocEntrada) { e.consulta = adocCorta(t, e.consulta, "<protNFe", "</protNFe>") },
			"a resposta da consulta deveria trazer um protocolo (protNFe) e trouxe 0"},
		{"consulta com dois protNFe", func(t *testing.T, e *adocEntrada) {
			bloco := e.consulta[strings.Index(e.consulta, "<protNFe") : strings.Index(e.consulta, "</protNFe>")+len("</protNFe>")]
			e.consulta = adocTroca(t, e.consulta, "</retConsSitNFe>", bloco+"</retConsSitNFe>")
		}, "a resposta da consulta deveria trazer um protocolo (protNFe) e trouxe 2"},
		{"protNFe da consulta sem infProt", func(t *testing.T, e *adocEntrada) {
			e.consulta = adocCorta(t, e.consulta, "<infProt>", "</infProt>")
		}, "o protocolo da consulta não tem infProt"},
		{"protNFe da consulta com comentário", func(t *testing.T, e *adocEntrada) {
			e.consulta = adocTroca(t, e.consulta, "<infProt>", "<infProt><!-- x -->")
		}, "o protocolo da consulta é inválido"},
		{"protocolo da consulta de outra chave", func(t *testing.T, e *adocEntrada) {
			e.consulta = adocTroca(t, e.consulta, "<chNFe>"+adocChave+"</chNFe>\n      <dhRecbto>", "<chNFe>"+adocChaveOutra+"</chNFe>\n      <dhRecbto>")
		}, "o protocolo da consulta não é desta chave"},
		{"protocolo da consulta com outro número", func(t *testing.T, e *adocEntrada) {
			e.consulta = adocTroca(t, e.consulta, "<nProt>"+adocProtocolo+"</nProt>", "<nProt>129250000000999</nProt>")
		}, "o protocolo da consulta não é desta chave"},
		{"protocolo da consulta de outro ambiente", func(t *testing.T, e *adocEntrada) {
			e.consulta = adocTroca(t, e.consulta, "<tpAmb>2</tpAmb>\n      <verAplic>", "<tpAmb>1</tpAmb>\n      <verAplic>")
		}, "o protocolo da consulta não é desta chave"},
		{"protocolo da consulta com outro cStat", func(t *testing.T, e *adocEntrada) {
			e.consulta = adocTroca(t, e.consulta, "<cStat>100</cStat>\n      <xMotivo>Autorizado o uso da NF-e</xMotivo>\n    </infProt>", "<cStat>150</cStat>\n      <xMotivo>x</xMotivo>\n    </infProt>")
		}, "o protocolo da consulta não é desta chave"},

		// Protocolo que veio junto do XML.
		{"protocolo do XML sem infProt", func(t *testing.T, e *adocEntrada) { e.proc = adocCorta(t, e.proc, "<infProt>", "</infProt>") },
			"o protocolo recebido junto do XML não tem infProt"},
		{"dhRecbto forjado no XML", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, "<dhRecbto>2025-01-15T10:00:05-03:00</dhRecbto>", "<dhRecbto>2025-01-15T10:00:06-03:00</dhRecbto>")
		}, "o protocolo que veio no XML difere do confirmado pela SEFAZ (dhRecbto)"},
		{"nProt do XML diferente", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, "<nProt>"+adocProtocolo+"</nProt>", "<nProt>129250000000999</nProt>")
		}, "o protocolo que veio no XML difere do confirmado pela SEFAZ (nProt)"},
		{"chNFe do protocolo do XML diferente", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, "<chNFe>"+adocChave+"</chNFe>", "<chNFe>"+adocChaveOutra+"</chNFe>")
		}, "o protocolo que veio no XML difere do confirmado pela SEFAZ (chNFe)"},
		{"cStat do protocolo do XML diferente", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, "<cStat>100</cStat>", "<cStat>150</cStat>")
		}, "o protocolo que veio no XML difere do confirmado pela SEFAZ (cStat)"},
		{"digVal só no XML", func(t *testing.T, e *adocEntrada) {
			e.proc = adocTroca(t, e.proc, "</infProt>", "<digVal>AAAAAAAAAAAAAAAAAAAAAAAAAAA=</digVal></infProt>")
		}, "o protocolo que veio no XML difere do confirmado pela SEFAZ (digVal)"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			e := adocBase(t)
			c.ajusta(t, &e)
			v, rec := e.conferir()
			if rec == nil {
				t.Fatalf("deveria recusar com %q, mas adotou a nota %s", c.espera, v.chave)
			}
			if !strings.Contains(rec.motivo, c.espera) {
				t.Fatalf("motivo = %q, quer conter %q", rec.motivo, c.espera)
			}
			if len(v.proc) != 0 {
				t.Fatal("uma recusa não pode devolver o nfeProc remontado")
			}
		})
	}
}

// O cStat 120 e o 150 também são autorizados (CStatAutorizado): a adoção grava o do protocolo da consulta.
func TestAdocaoConferirCStatsAutorizados(t *testing.T) {
	for _, cs := range []int{120, 150} {
		e := adocBase(t)
		novo := fmt.Sprintf("<cStat>%d</cStat>", cs)
		e.proc = adocTroca(t, e.proc, "<cStat>100</cStat>", novo)
		e.consulta = adocTroca(t, e.consulta, "<cStat>100</cStat>", novo)
		e.c.consulta.CStat = cs
		v, rec := e.conferir()
		if rec != nil || v.cstat != cs {
			t.Fatalf("cStat %d: cstat=%d rec=%v", cs, v.cstat, rec)
		}
	}
}

// ---------- Diferenças entre o infNFe local e o da SEFAZ ----------

func TestAdocaoConferirListaAsDiferencasDoInfNFe(t *testing.T) {
	t.Run("campo a mais no XML da SEFAZ", func(t *testing.T) {
		e := adocBase(t)
		e.proc = adocTroca(t, e.proc, "<infRespTec>", "<infAdic><infCpl>Observação de teste</infCpl></infAdic><infRespTec>")
		_, rec := e.conferir()
		if rec == nil || rec.motivo != "1 diferença entre o XML autorizado e a nota daqui" {
			t.Fatalf("motivo = %v", rec)
		}
		if got := fmt.Sprint(rec.diferencas); got != "[infNFe/infAdic: existe só no XML da SEFAZ]" {
			t.Fatalf("diferenças = %s", got)
		}
	})
	t.Run("campo a menos no XML da SEFAZ", func(t *testing.T) {
		e := adocBase(t)
		e.proc = adocCorta(t, e.proc, "<xNome>", "</xNome>")
		_, rec := e.conferir()
		if rec == nil || len(rec.diferencas) != 1 || rec.diferencas[0] != "infNFe/emit/xNome: existe só na nota local" {
			t.Fatalf("recusa = %+v", rec)
		}
	})
	t.Run("item a menos: o pareamento é por posição", func(t *testing.T) {
		e := adocBase(t)
		// Sem o 2º det: na posição 4 o local tem det e a SEFAZ, total; o total local fica sem par.
		e.proc = adocCorta(t, e.proc, `<det nItem="2">`, "</det>")
		_, rec := e.conferir()
		if rec == nil || rec.motivo != "2 diferenças entre o XML autorizado e a nota daqui" {
			t.Fatalf("recusa = %+v", rec)
		}
		want := []string{
			"infNFe/det[2]: local tem <det>, SEFAZ tem <total> nesta posição",
			"infNFe/total: existe só na nota local",
		}
		if fmt.Sprint(rec.diferencas) != fmt.Sprint(want) {
			t.Fatalf("diferenças = %q, quer %q", rec.diferencas, want)
		}
	})
	t.Run("valor, atributo e caminho com ordinal", func(t *testing.T) {
		e := adocBase(t)
		e.proc = adocTroca(t, e.proc, "<vProd>10.00</vProd>\n        </prod>\n      </det>\n      <total>", "<vProd>11.00</vProd>\n        </prod>\n      </det>\n      <total>")
		e.proc = adocTroca(t, e.proc, `<det nItem="1">`, `<det nItem="9">`)
		_, rec := e.conferir()
		want := []string{
			"infNFe/det[1]@nItem: local «1», SEFAZ «9»",
			"infNFe/det[2]/prod/vProd: local «10.00», SEFAZ «11.00»",
		}
		if rec == nil || fmt.Sprint(rec.diferencas) != fmt.Sprint(want) {
			t.Fatalf("recusa = %+v, quer %q", rec, want)
		}
	})
}

// paraErro vira o 422 da tela: o motivo na mensagem e cada diferença no campo diferenca_NN.
func TestAdocaoRecusaViraErro422ComCamposOrdenaveis(t *testing.T) {
	r := recusa("%d diferenças entre o XML autorizado e a nota daqui", 2)
	r.diferencas = []string{"infNFe/a: x", "infNFe/b: y"}
	var ae *apperr.Error
	if err := r.paraErro(); !errors.As(err, &ae) {
		t.Fatalf("paraErro devolveu %T", err)
	}
	if ae.Kind != apperr.KindInvalid || ae.Code != "adocao_recusada" || ae.Msg != "O XML da outra chave não é desta nota: 2 diferenças entre o XML autorizado e a nota daqui." {
		t.Fatalf("erro = %+v", ae)
	}
	if len(ae.Fields) != 2 || ae.Fields["diferenca_01"] != "infNFe/a: x" || ae.Fields["diferenca_02"] != "infNFe/b: y" {
		t.Fatalf("campos = %v", ae.Fields)
	}
}

func TestAdocaoCompararInfNFeLimitaEmDozeDiferencas(t *testing.T) {
	local := adocElemento(t, `<infNFe><a>1</a></infNFe>`)
	var b strings.Builder
	b.WriteString(`<infNFe><a>1</a>`)
	for i := 1; i <= 15; i++ {
		fmt.Fprintf(&b, "<extra%02d/>", i)
	}
	b.WriteString(`</infNFe>`)
	difs, total := compararInfNFe(local, adocElemento(t, b.String()))
	if total != 15 {
		t.Fatalf("total = %d, quer 15 (a linha de resumo não conta)", total)
	}
	if len(difs) != 13 {
		t.Fatalf("12 diferenças e a linha de resumo; veio %d: %q", len(difs), difs)
	}
	if difs[0] != "infNFe/extra01: existe só no XML da SEFAZ" || difs[11] != "infNFe/extra12: existe só no XML da SEFAZ" {
		t.Fatalf("primeira/última listada erradas: %q ... %q", difs[0], difs[11])
	}
	if difs[12] != "…e mais 3 diferenças" {
		t.Fatalf("resumo = %q", difs[12])
	}

	// Exatamente 12: sem a linha «…e mais».
	var c strings.Builder
	c.WriteString(`<infNFe><a>1</a>`)
	for i := 1; i <= 12; i++ {
		fmt.Fprintf(&c, "<extra%02d/>", i)
	}
	c.WriteString(`</infNFe>`)
	if difs, total := compararInfNFe(local, adocElemento(t, c.String())); total != 12 || len(difs) != 12 || strings.HasPrefix(difs[11], "…") {
		t.Fatalf("12 diferenças deveriam caber sem resumo: %q", difs)
	}
}

func TestAdocaoCompararInfNFeIgnoraOQuePodeDiferir(t *testing.T) {
	local := adocElemento(t, `<infNFe Id="NFe1" versao="4.00"><ide><cNF>11111111</cNF><cDV>1</cDV><dhEmi>a</dhEmi><tpEmis>1</tpEmis><nNF>5</nNF></ide></infNFe>`)
	recebido := adocElemento(t, `<infNFe Id="NFe2" versao="4.00"><ide><cNF>22222222</cNF><cDV>2</cDV><dhEmi>b</dhEmi><dhSaiEnt>c</dhSaiEnt><tpEmis>9</tpEmis><dhCont>d</dhCont><xJust>e</xJust><nNF>5</nNF></ide>`+
		`<infRespTec><CNPJ>99888777000166</CNPJ></infRespTec></infNFe>`)
	if difs, total := compararInfNFe(local, recebido); len(difs) != 0 || total != 0 {
		t.Fatalf("Id, cNF, cDV, dhEmi, dhSaiEnt, tpEmis, dhCont, xJust e infRespTec não contam: %q", difs)
	}
	// O que não está na lista conta, mesmo ao lado dos ignorados.
	recebido = adocElemento(t, `<infNFe Id="NFe2" versao="4.00"><ide><cNF>22222222</cNF><nNF>6</nNF></ide></infNFe>`)
	if difs, total := compararInfNFe(local, recebido); fmt.Sprint(difs) != "[infNFe/ide/nNF: local «5», SEFAZ «6»]" || total != 1 {
		t.Fatalf("diferenças = %q", difs)
	}
}

func TestAdocaoCompararNo(t *testing.T) {
	roda := func(a, b string) []string {
		var difs []string
		compararNo(adocElemento(t, a), adocElemento(t, b), "raiz", func(s string) { difs = append(difs, s) })
		return difs
	}
	casos := []struct{ nome, a, b, quer string }{
		{"iguais", `<g x="1"><a>1</a><b>2</b></g>`, `<g x="1"><a>1</a><b>2</b></g>`, "[]"},
		{"texto diferente", `<g><a>1</a></g>`, `<g><a>2</a></g>`, "[raiz/a: local «1», SEFAZ «2»]"},
		{"atributo diferente", `<g x="1"/>`, `<g x="2"/>`, "[raiz@x: local «1», SEFAZ «2»]"},
		{"atributo só no local", `<g x="1"/>`, `<g/>`, "[raiz@x: local «1», SEFAZ «»]"},
		{"atributo só na SEFAZ", `<g/>`, `<g y="2"/>`, "[raiz@y: local sem o atributo, SEFAZ «2»]"},
		{"ordem dos filhos", `<g><a/><b/></g>`, `<g><b/><a/></g>`,
			"[raiz/a: local tem <a>, SEFAZ tem <b> nesta posição raiz/b: local tem <b>, SEFAZ tem <a> nesta posição]"},
		{"grupo só no local", `<g><a><x>1</x></a></g>`, `<g><a>t</a></g>`, "[raiz/a: o grupo existe só de um lado (local 1, SEFAZ 0 elementos)]"},
		{"grupo só na SEFAZ", `<g><a/></g>`, `<g><a><x/><y/></a></g>`, "[raiz/a: o grupo existe só de um lado (local 0, SEFAZ 2 elementos)]"},
		{"filho a mais no fim", `<g><a/></g>`, `<g><a/><b/></g>`, "[raiz/b: existe só no XML da SEFAZ]"},
		{"filho a menos no fim", `<g><a/><b/></g>`, `<g><a/></g>`, "[raiz/b: existe só na nota local]"},
		{"repetidos ganham ordinal", `<g><d>1</d><d>2</d></g>`, `<g><d>1</d><d>3</d></g>`, "[raiz/d[2]: local «2», SEFAZ «3»]"},
		{"repetido só na SEFAZ ganha ordinal", `<g><d>1</d></g>`, `<g><d>1</d><d>2</d></g>`, "[raiz/d: existe só no XML da SEFAZ]"},
		// A diferença é detectada (o texto é comparado sem aparar), mas valorCurto apara na mensagem: sai «1» dos dois lados.
		{"espaço no texto conta", `<g><a>1</a></g>`, `<g><a>1 </a></g>`, "[raiz/a: local «1», SEFAZ «1»]"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := fmt.Sprint(roda(c.a, c.b)); got != c.quer {
				t.Fatalf("diferenças = %s\nquer          %s", got, c.quer)
			}
		})
	}
}

func TestAdocaoValorCurtoCortaEmSessentaRunas(t *testing.T) {
	longo := strings.Repeat("é", 70)
	var difs []string
	compararNo(adocElemento(t, `<a>`+longo+`</a>`), adocElemento(t, `<a>curto</a>`), "a", func(s string) { difs = append(difs, s) })
	quer := "a: local «" + strings.Repeat("é", 60) + "…», SEFAZ «curto»"
	if len(difs) != 1 || difs[0] != quer {
		t.Fatalf("difs = %q, quer %q", difs, quer)
	}
	if got := valorCurto("  texto  "); got != "«texto»" {
		t.Fatalf("valorCurto aparou errado: %q", got)
	}
}

// ---------- Leitura e higiene ----------

func TestAdocaoLerXMLRecusas(t *testing.T) {
	casos := []struct{ nome, xml, espera string }{
		{"vazio", "", "vazio ou é grande demais"},
		{"grande demais", "<a>" + strings.Repeat("x", tamanhoMaxXMLAdocao) + "</a>", "vazio ou é grande demais"},
		{"DTD", `<!DOCTYPE a [<!ENTITY e "x">]><a/>`, "traz DTD ou entidade"},
		{"entidade em minúsculas", `<!entity e "x"><a/>`, "traz DTD ou entidade"},
		{"malformado", "<a><b></a>", "não é um XML válido"},
		{"texto fora da raiz", "<a/>sobra", "há texto fora da raiz do XML"},
		{"instrução de processamento", `<?xml version="1.0"?><?pi dados?><a/>`, "traz instrução de processamento"},
		{"comentário fora da raiz", "<!-- c --><a/>", "comentário ou diretiva fora da raiz"},
		{"duas raízes", "<a/><b/>", "mais de uma raiz"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			d, rec := lerXMLAdocao([]byte(c.xml))
			if rec == nil || !strings.Contains(rec.motivo, c.espera) || d != nil {
				t.Fatalf("recusa = %v, quer %q", rec, c.espera)
			}
		})
	}
	// Declaração XML e espaços ao redor passam.
	if d, rec := lerXMLAdocao([]byte("\n<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<a/>\n")); rec != nil || d.Root().Tag != "a" {
		t.Fatalf("declaração XML e espaços deveriam ler: %v", rec)
	}
}

func TestAdocaoHigieneRecusas(t *testing.T) {
	casos := []struct{ nome, xml, espera string }{
		{"prefixo", `<n:NFe xmlns:n="http://www.portalfiscal.inf.br/nfe"/>`, "usa prefixo de namespace"},
		{"atributo com namespace", `<infNFe xmlns:x="http://www.portalfiscal.inf.br/nfe" x:Id="1"/>`, "declara um namespace não permitido"},
		{"namespace da NF-e fora do lugar", `<infNFe xmlns="http://www.portalfiscal.inf.br/nfe"/>`, "declara um namespace não permitido"},
		{"namespace do XMLDSig fora da Signature", `<NFe xmlns="http://www.w3.org/2000/09/xmldsig#"/>`, "declara um namespace não permitido"},
		{"instrução dentro do elemento", `<a><?pi x?></a>`, "traz comentário ou instrução de processamento"},
		{"texto misturado", `<a>x<b/></a>`, "mistura texto com elementos"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			d, rec := lerXMLAdocao([]byte(c.xml))
			if rec != nil {
				t.Fatalf("o XML de teste deveria ler: %v", rec)
			}
			if r := higiene(d.Root(), false); r == nil || !strings.Contains(r.motivo, c.espera) {
				t.Fatalf("higiene = %v, quer %q", r, c.espera)
			}
		})
	}
	// Namespaces permitidos: o da NF-e na raiz, no NFe e no protNFe; o do XMLDSig na Signature; espaço entre elementos.
	d, rec := lerXMLAdocao([]byte(`<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00">
  <NFe xmlns="http://www.portalfiscal.inf.br/nfe"><Signature xmlns="http://www.w3.org/2000/09/xmldsig#"/></NFe>
  <protNFe xmlns="http://www.portalfiscal.inf.br/nfe"/>
</nfeProc>`))
	if rec != nil {
		t.Fatal(rec)
	}
	if r := higiene(d.Root(), true); r != nil {
		t.Fatalf("namespaces do leiaute deveriam passar: %v", r)
	}
}

func TestAdocaoFilhosExatosEOrdemDosGrupos(t *testing.T) {
	e := adocElemento(t, `<g><a/><b/></g>`)
	if r := filhosExatos(e, "a", "b"); r != nil {
		t.Fatalf("a ordem certa deveria passar: %v", r)
	}
	if r := filhosExatos(e, "b", "a"); r == nil || r.motivo != "o grupo g deveria ter exatamente [b, a] e tem [a, b]" {
		t.Fatalf("a ordem importa: %v", r)
	}
	if r := filhosExatos(e); r == nil || !strings.Contains(r.motivo, "deveria ter exatamente [] e tem [a, b]") {
		t.Fatalf("grupo vazio esperado: %v", r)
	}
}

// ---------- QR Code da NFC-e ----------

func adocSupl(t *testing.T, qr, url string) *etree.Element {
	t.Helper()
	return adocElemento(t, "<infNFeSupl><qrCode>"+qr+"</qrCode><urlChave>"+url+"</urlChave></infNFeSupl>")
}

// adocQRv2 monta o QR Code v2 da NFC-e como o fisco manda: p = chave|2|ambiente|idToken e SHA-1 maiúsculo de p+CSC.
func adocQRv2(chave string, amb, idToken int, csc string) string {
	p := fmt.Sprintf("%s|2|%d|%d", chave, amb, idToken)
	return fmt.Sprintf("%s?p=%s|%X", adocURLQR, p, sha1.Sum([]byte(p+csc)))
}

func TestAdocaoConferirQRCode(t *testing.T) {
	v2 := &sefaz.ConfigNFCe{IDToken: 1, CSC: "CSC-DE-TESTE-0001", URLQRCode: adocURLQR, URLConsulta: adocURLChave}
	v3 := &sefaz.ConfigNFCe{QRVersao3: true, URLQRCode: adocURLQR, URLConsulta: adocURLChave}
	conf := func(cfg *sefaz.ConfigNFCe) conferenciaAdocao {
		return conferenciaAdocao{nota: NotaFiscal{Modelo: NFCe, Ambiente: 2}, nfce: cfg}
	}

	// QR v3 (NT 2025.001): URL da UF + ?p=chave|3|ambiente, sem CSC. Valor escrito à mão.
	quer3 := adocURLQR + "?p=" + adocChaveNFCe + "|3|2"
	if esperado, err := sefaz.QRCodeV3(adocChaveNFCe, fiscal.Homologacao, adocURLQR); err != nil || esperado != quer3 {
		t.Fatalf("o valor esperado do QR v3 mudou: %q %v", esperado, err)
	}
	casos := []struct {
		nome   string
		sup    *etree.Element
		cfg    *sefaz.ConfigNFCe
		chave  string
		espera string // vazio: passa
	}{
		{"v3 confere", adocSupl(t, quer3, adocURLChave), v3, adocChaveNFCe, ""},
		{"v3 com a chave de outra nota", adocSupl(t, adocURLQR+"?p="+adocChaveNFCeOutra+"|3|2", adocURLChave), v3, adocChaveNFCe,
			"o QR Code v3 não confere com a chave, o ambiente e a URL da UF"},
		{"v3 de outro ambiente", adocSupl(t, adocURLQR+"?p="+adocChaveNFCe+"|3|1", adocURLChave), v3, adocChaveNFCe,
			"o QR Code v3 não confere com a chave, o ambiente e a URL da UF"},
		{"v3 de outra URL", adocSupl(t, "https://outro.sefaz.invalid/qr?p="+adocChaveNFCe+"|3|2", adocURLChave), v3, adocChaveNFCe,
			"o QR Code v3 não confere com a chave, o ambiente e a URL da UF"},
		{"v2 confere", adocSupl(t, adocQRv2(adocChaveNFCe, 2, 1, v2.CSC), adocURLChave), v2, adocChaveNFCe, ""},
		{"v2 com a chave de outra nota", adocSupl(t, adocQRv2(adocChaveNFCeOutra, 2, 1, v2.CSC), adocURLChave), v2, adocChaveNFCe,
			"o QR Code não confere com o CSC desta loja"},
		{"v2 com outro CSC", adocSupl(t, adocQRv2(adocChaveNFCe, 2, 1, "OUTRO-CSC"), adocURLChave), v2, adocChaveNFCe,
			"o QR Code não confere com o CSC desta loja"},
		{"v2 com outro idToken", adocSupl(t, adocQRv2(adocChaveNFCe, 2, 2, v2.CSC), adocURLChave), v2, adocChaveNFCe,
			"o QR Code não confere com o CSC desta loja"},
		{"QR vazio", adocSupl(t, "", adocURLChave), v2, adocChaveNFCe, "o QR Code não confere com o CSC desta loja"},
		{"urlChave de outra UF", adocSupl(t, quer3, "https://outra-uf.sefaz.invalid/nfce"), v3, adocChaveNFCe,
			"a URL de consulta do QR Code não é a da UF"},
		{"v2 com chave de NF-e (não dá para refazer)", adocSupl(t, "x", adocURLChave), v2, adocChave, "não foi possível refazer o QR Code desta nota"},
		{"sem a configuração da NFC-e", adocSupl(t, quer3, adocURLChave), nil, adocChaveNFCe, "não foi possível conferir o QR Code desta nota (falta o CSC)"},
		{"infNFeSupl sem o urlChave", adocElemento(t, "<infNFeSupl><qrCode>"+quer3+"</qrCode></infNFeSupl>"), v3, adocChaveNFCe,
			"o grupo infNFeSupl deveria ter exatamente [qrCode, urlChave] e tem [qrCode]"},
		{"infNFeSupl na ordem trocada", adocElemento(t, "<infNFeSupl><urlChave>"+adocURLChave+"</urlChave><qrCode>"+quer3+"</qrCode></infNFeSupl>"), v3, adocChaveNFCe,
			"o grupo infNFeSupl deveria ter exatamente [qrCode, urlChave] e tem [urlChave, qrCode]"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			rec := conferirQRCode(c.sup, c.chave, conf(c.cfg))
			if c.espera == "" {
				if rec != nil {
					t.Fatalf("deveria passar: %v", rec)
				}
				return
			}
			if rec == nil || !strings.Contains(rec.motivo, c.espera) {
				t.Fatalf("recusa = %v, quer %q", rec, c.espera)
			}
		})
	}
}

// O v3 sem CSC e o v2 com CSC convivem: com QRVersao3 e CSC preenchido (loja de transição), o QR v2 antigo ainda é aceito.
func TestAdocaoConferirQRCodeVersao3ComCSCAceitaOV2(t *testing.T) {
	cfg := &sefaz.ConfigNFCe{QRVersao3: true, IDToken: 1, CSC: "CSC-DE-TESTE-0001", URLQRCode: adocURLQR, URLConsulta: adocURLChave}
	c := conferenciaAdocao{nota: NotaFiscal{Modelo: NFCe, Ambiente: 2}, nfce: cfg}
	if rec := conferirQRCode(adocSupl(t, adocQRv2(adocChaveNFCe, 2, 1, cfg.CSC), adocURLChave), adocChaveNFCe, c); rec != nil {
		t.Fatalf("o v2 deveria ser aceito quando há CSC: %v", rec)
	}
	if rec := conferirQRCode(adocSupl(t, adocQRv2(adocChaveNFCeOutra, 2, 1, cfg.CSC), adocURLChave), adocChaveNFCe, c); rec == nil ||
		!strings.Contains(rec.motivo, "o QR Code não confere com o CSC desta loja") {
		t.Fatalf("v2 de outra nota deveria ser recusado: %v", rec)
	}
}

// TestAdocaoMotivoContaTodasAsDiferencas: com mais de 12 diferenças, o motivo diz o total real (15), não o tamanho da lista (as 12
// listadas mais a linha «…e mais N»). Antes era o defeito conhecido «13 diferença(s)» (TEST-120).
func TestAdocaoMotivoContaTodasAsDiferencas(t *testing.T) {
	// 15 campos a mais, todos no mesmo nível do infNFe: 15 diferenças, uma por campo.
	e := adocBase(t)
	var extras strings.Builder
	for i := 1; i <= 15; i++ {
		fmt.Fprintf(&extras, "<extra%02d/>", i)
	}
	e.proc = adocTroca(t, e.proc, "</total>", "</total>"+extras.String())
	_, rec := e.conferir()
	if rec == nil {
		t.Fatal("deveria recusar")
	}
	if rec.motivo != "15 diferenças entre o XML autorizado e a nota daqui" {
		t.Fatalf("motivo = %q, quer 15 diferenças", rec.motivo)
	}
	if len(rec.diferencas) != 13 || rec.diferencas[12] != "…e mais 3 diferenças" {
		t.Fatalf("diferenças = %q", rec.diferencas)
	}
}
