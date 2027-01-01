package nfse

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
	"testing"

	"nitrous/api/internal/fiscal"
)

// Chave no formato do 1.02 com CNPJ alfanumérico (posições 10 a 23) e código aleatório com letras.
const chave102 = "3550308" + "2" + "2" + "12ABC34501DE35" + "0000000000001" + "2611" + "00001" + "A2B3" + "0"

// Os XSD 1.02 são os do pacote oficial 20261208 (produção e produção restrita publicam os mesmos bytes).
func TestEsquemas102SaoOsOficiais(t *testing.T) {
	for nome, hash := range map[string]string{
		"CNC_v1.00.xsd":            "eec2bfbf7b00e1b098f72d097a2d7a1bb103340ccd760bdfea1d539a5f7b6826",
		"DPS_v1.02.xsd":            "9a63a03fc220eb1859075354fd32e7acd96c0903ee905c5dd0ca928074c25a07",
		"evento_v1.02.xsd":         "72152f2610bc515d3b7a7ea51def03b2786c09c3c8d57487e7c62493e5de9e38",
		"NFSe_v1.02.xsd":           "c0ff9343af22ba9672882eddffa1f0c8a5718da6aa00e644dfbb436088898d90",
		"pedRegEvento_v1.02.xsd":   "4577cd8b7ecfa97cf7feb48b34be9c03c67732895768528cc7d7833f37357a03",
		"tiposCnc_v1.02.xsd":       "9c71b0764f40c4e0265ce4175e31b8f1654880fbd2f5739fc7c2b44981b709f8",
		"tiposComplexos_v1.02.xsd": "e54883863f2add2dd7e14586cfc56519e2a79422e0d8bca113e962b921effe77",
		"tiposEventos_v1.02.xsd":   "4e9ddebf9b88fc1841bda6658d8fce74a86041609372eb73b2add73bfc20faf0",
		"tiposSimples_v1.02.xsd":   "62b3de90b9678a587b00da737866399157c11368e3a673686d6ea65f275b9a6a",
		"xmldsig-core-schema.xsd":  "8c9792a056aedcadfc95bf16f2d7448a35da40df71533e20aea37d0329980c48",
	} {
		b, err := os.ReadFile("schemas/v1.02/" + nome)
		if err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprintf("%x", sha256.Sum256(b)); got != hash {
			t.Errorf("%s: %s", nome, got)
		}
	}
}

// casos102 são os XML 1.02 dos dois ambientes, com o nome do documento de cada um.
func casos102(t *testing.T) (xmls [][]byte, documentos []string) {
	t.Helper()
	imune := 2
	for _, amb := range []fiscal.Ambiente{fiscal.Producao, fiscal.Homologacao} {
		base := func() fiscal.DPS {
			n := dpsTeste()
			n.Ambiente, n.Leiaute = amb, Versao102
			return n
		}
		grupo := base()
		grupo.IBSCBS = &fiscal.IBSCBSDPS{FinalidadeConsumo: 1, IndicadorOperacao: "100301", CST: "000", Classificacao: "000001", TipoEnteGov: 2, LiberadoProducao: true}
		isenta := base()
		isenta.IBSCBS = &fiscal.IBSCBSDPS{SemIndicador: true, CST: "410", Classificacao: "410001", LiberadoProducao: true}
		cheia := base()
		cheia.Substituicao = &fiscal.SubstituicaoNFSe{Chave: chave102, Motivo: "99", Justificativa: "Valor do serviço informado errado"}
		cheia.Servico.CodigoTributacaoNacional = "070202"
		cheia.Servico.Obra = &fiscal.ObraNFSe{InscricaoImobiliaria: "123456", CIB: "A1B2C3D4"}
		cheia.Servico.InformacoesComplementares = "Primeira linha\nsegunda linha"
		cheia.ISSQN.Tributacao, cheia.ISSQN.Aliquota, cheia.ISSQN.TipoImunidade = 2, "", &imune
		mei := base()
		mei.Prestador.Regime = fiscal.RegimeNFSe{SimplesNacional: 2}
		for _, n := range []fiscal.DPS{grupo, isenta, cheia, mei} {
			b, _, err := GerarDPS(n)
			if err != nil {
				t.Fatal(err)
			}
			xmls, documentos = append(xmls, b), append(documentos, "DPS")
		}
		ev := eventoTeste()
		ev.Leiaute, ev.Chave = Versao102, chave102
		b, _, err := GerarCancelamento(amb, ev)
		if err != nil {
			t.Fatal(err)
		}
		xmls, documentos = append(xmls, b), append(documentos, "pedRegEvento")
	}
	return xmls, documentos
}

// DPS e evento 1.02 assinados passam no XSD 1.02 nos dois ambientes; o golden guarda o XML gerado (GRAVAR_GOLDEN=1 o regrava).
func TestDPS102XSDEGolden(t *testing.T) {
	cert, _ := certificadoTeste(t)
	xmls, documentos := casos102(t)
	for i, b := range xmls {
		tag := "infDPS"
		if documentos[i] == "pedRegEvento" {
			tag = "infPedReg"
		}
		assinado, err := cert.Assinar(b, tag)
		if err != nil {
			t.Fatal(err)
		}
		amb := fiscal.Homologacao
		if i < len(xmls)/2 {
			amb = fiscal.Producao
		}
		if err := ValidarXSD(t.Context(), amb, Esquema(documentos[i], Versao102), assinado, ""); err != nil {
			t.Fatalf("caso %d: %v\n%s", i, err, b)
		}
		if v := LeiauteDoXML(assinado); v != Versao102 {
			t.Fatalf("caso %d: versão %q", i, v)
		}
	}
	saida := append(bytes.Join(xmls, []byte("\n")), '\n')
	if os.Getenv("GRAVAR_GOLDEN") == "1" {
		if err := os.WriteFile("testdata/dps_102_completa.golden", saida, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	antes, err := os.ReadFile("testdata/dps_102_completa.golden")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(antes, saida) {
		t.Fatalf("o XML 1.02 mudou:\n%s", saida)
	}
	isenta, mei := string(xmls[1]), string(xmls[3])
	if strings.Contains(isenta, "cIndOp") || strings.Contains(isenta, "gIBSCBS") || !strings.Contains(isenta, "<CST>410</CST>") {
		t.Fatalf("CST sem tributação vai sem cIndOp e sem gIBSCBS: %s", isenta)
	}
	if strings.Contains(mei, "cTribMun") || !strings.Contains(mei, "<indDest>0</indDest>") {
		t.Fatalf("MEI sem cTribMun, indDest sempre: %s", mei)
	}
}

// NFS-e autorizada no 1.02 (a mesma do DANFSe): confere com o XSD 1.02 e é lida como a 1.01.
func TestNFSe102Autorizada(t *testing.T) {
	b, err := os.ReadFile("../danfse/testdata/nfse_autorizada_102.xml")
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := certificadoTeste(t)
	assinado, err := cert.Assinar(b, "infNFSe")
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidarXSD(t.Context(), fiscal.Homologacao, Esquema("NFSe", LeiauteDoXML(assinado)), assinado, ""); err != nil {
		t.Fatal(err)
	}
	l, err := Ler(assinado)
	if err != nil {
		t.Fatal(err)
	}
	if l.VDeducao != "100.00" || l.VBC != "850.00" || !l.Assinada {
		t.Fatalf("%+v", l)
	}
}

func TestLeiaute102NoEmissor(t *testing.T) {
	cert, _ := certificadoTeste(t)
	for _, c := range []struct {
		amb     fiscal.Ambiente
		leiaute string
		url     string
	}{
		{fiscal.Producao, "", "https://sefin.nfse.gov.br/SefinNacional"},
		{fiscal.Producao, Versao102, "https://sefin.nfse.gov.br/v2"},
		{fiscal.Homologacao, Versao102, "https://sefin.producaorestrita.nfse.gov.br/API/SefinNacional"},
	} {
		cli, err := Novo(Config{Ambiente: c.amb, Certificado: cert, Leiaute: c.leiaute})
		if err != nil {
			t.Fatal(err)
		}
		if cli.cfg.URLBase != c.url {
			t.Errorf("%v %q: %s", c.amb, c.leiaute, cli.cfg.URLBase)
		}
		n := dpsTeste()
		n.Ambiente = c.amb
		if c.leiaute == "" {
			n.Leiaute = Versao102
		}
		if _, _, err := cli.prepararDPS(t.Context(), n); err == nil || !strings.Contains(err.Error(), "leiaute") {
			t.Errorf("DPS de outro leiaute: %v", err)
		}
		cli.Close()
	}
	n := dpsTeste()
	n.Leiaute = "1.03"
	if _, _, err := GerarDPS(n); err == nil {
		t.Error("aceitou leiaute desconhecido")
	}
	n = dpsTeste()
	n.IBSCBS = &fiscal.IBSCBSDPS{SemIndicador: true, CST: "410", Classificacao: "410001"}
	if _, _, err := GerarDPS(n); err == nil {
		t.Error("o 1.01 não sai sem cIndOp")
	}
}

// A chave com letras é só do 1.02: com o 1.01 vale o padrão de sempre, na geração do evento e na leitura do XML.
func TestChavePorLeiaute(t *testing.T) {
	ev := eventoTeste()
	ev.Chave = chave102
	if _, _, err := GerarCancelamento(fiscal.Homologacao, ev); err == nil {
		t.Error("o 1.01 aceitou a chave do 1.02")
	}
	ev.Leiaute = Versao102
	if _, _, err := GerarCancelamento(fiscal.Homologacao, ev); err != nil {
		t.Errorf("o 1.02 recusou a própria chave: %v", err)
	}
	b, err := os.ReadFile("../danfse/testdata/nfse_autorizada_102.xml")
	if err != nil {
		t.Fatal(err)
	}
	com102 := strings.Replace(string(b), "NFS35503082211444777000161000000000000126110123456789", "NFS"+chave102, 1)
	if l, err := Ler([]byte(com102)); err != nil || l.Chave != chave102 {
		t.Errorf("leitura 1.02: %v", err)
	}
	if _, err := Ler([]byte(strings.ReplaceAll(com102, `versao="1.02"`, `versao="1.01"`))); err == nil {
		t.Error("a leitura 1.01 aceitou a chave com letras")
	}
}
