package sefaz

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/beevik/etree"
	"nitrous/api/internal/fiscal"
)

// O envelope genérico aceita qualquer detEvento; é a segunda etapa (esquema do tipo) que barra o detalhe.
// Cada caso parte de um evento real do motor, válido nas duas etapas, e altera só o detEvento.
func TestXSDOficialReprovaDetEvento(t *testing.T) {
	ctx := context.Background()
	n := notaTeste()
	k, _, _ := GerarChave(n)
	ev := fiscal.Evento{Chave: k, CNPJ: n.Emitente.CNPJ, Protocolo: "135260000000001", Sequencia: 1, Data: n.Emissao, Justificativa: "Cancelamento de teste sem valor fiscal", Correcao: "Correção de teste sem valor fiscal"}
	var captura atomic.Value
	c, _ := clienteOficialCapturando(t, 55, ConfigNFCe{}, &captura)
	// envio devolve o envEvento exato enviado à SEFAZ (sem o envelope SOAP).
	envio := func(op func() (fiscal.Retorno, error)) []byte {
		t.Helper()
		captura.Store([]byte(nil))
		// O servidor falso responde sem resultado fiscal; só importa que o XSD tenha deixado o evento sair.
		_, err := op()
		corpo, _ := captura.Load().([]byte)
		if len(corpo) == 0 {
			t.Fatalf("evento válido não chegou ao servidor: %v", err)
		}
		d := etree.NewDocument()
		if err := d.ReadFromBytes(corpo); err != nil {
			t.Fatal(err)
		}
		env := find(d.Root(), "envEvento")
		if env == nil {
			t.Fatal("envEvento ausente no corpo enviado")
		}
		iso := etree.NewDocument()
		iso.SetRoot(env.Copy())
		b, err := iso.WriteToBytes()
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	canc := envio(func() (fiscal.Retorno, error) { return c.Cancelar(ctx, ev) })
	cce := envio(func() (fiscal.Retorno, error) { return c.CartaCorrecao(ctx, ev) })
	for nome, b := range map[string][]byte{"cancelamento": canc, "carta_correcao": cce} {
		if err := c.validarPayload(ctx, "Evento", b); err != nil {
			t.Fatalf("%s: evento íntegro deveria passar nas duas etapas: %v", nome, err)
		}
	}
	semXJust := regexp.MustCompile(`<xJust>[^<]*</xJust>`)
	xCondUso := regexp.MustCompile(`<xCondUso>[^<]*</xCondUso>`)
	casos := []struct {
		nome, esquema string
		base          []byte
		altera        func(string) string
	}{
		{"descEvento_errado", "e110111_v1.00.xsd", canc, func(s string) string {
			return strings.Replace(s, "<descEvento>Cancelamento</descEvento>", "<descEvento>Cancelamento indevido</descEvento>", 1)
		}},
		{"nProt_curto", "e110111_v1.00.xsd", canc, func(s string) string {
			return strings.Replace(s, "<nProt>135260000000001</nProt>", "<nProt>1352600</nProt>", 1)
		}},
		{"sem_xJust", "e110111_v1.00.xsd", canc, func(s string) string { return semXJust.ReplaceAllString(s, "") }},
		{"versao_do_detalhe", "e110111_v1.00.xsd", canc, func(s string) string {
			return strings.Replace(s, `<detEvento versao="1.00">`, `<detEvento versao="2.00">`, 1)
		}},
		{"xCondUso_alterado", "e110110_v1.00.xsd", cce, func(s string) string {
			return xCondUso.ReplaceAllString(s, "<xCondUso>condição qualquer</xCondUso>")
		}},
	}
	for _, cs := range casos {
		t.Run(cs.nome, func(t *testing.T) {
			alterado := cs.altera(string(cs.base))
			if alterado == string(cs.base) {
				t.Fatal("a alteração não mudou o XML")
			}
			err := c.validarPayload(ctx, "Evento", []byte(alterado))
			if err == nil {
				t.Fatal("detEvento alterado deveria ser reprovado")
			}
			// A mensagem cita o esquema que barrou: tem de ser o do tipo (segunda etapa), não o envelope.
			if !strings.Contains(err.Error(), cs.esquema) {
				t.Fatalf("reprovou na etapa errada: %v", err)
			}
		})
	}
}

// Sem DiretorioSchemas o motor usa o pacote embutido no binário: nada de volume na imagem.
func TestXSDOficialEmbutidoValidaSemDiretorio(t *testing.T) {
	exigeXMLLint(t)
	c := &Cliente{cfg: Config{UF: "SP", Modelo: 55, Ambiente: fiscal.Homologacao, Certificado: certificadoTeste(t)}}
	xml, _, err := c.AssinarNota(notaTeste())
	if err != nil {
		t.Fatal(err)
	}
	if err = c.validarXSD(context.Background(), "nfe_v4.00.xsd", xml); err != nil {
		t.Fatalf("o pacote embutido reprovou uma NF-e válida: %v", err)
	}
	if err = c.validarXSD(context.Background(), "nfe_v4.00.xsd", []byte(strings.Replace(string(xml), "<NCM>61091000</NCM>", "<NCM>6109</NCM>", 1))); err == nil {
		t.Fatal("o pacote embutido aceitou NCM de 4 dígitos")
	}
	// A pasta extraída tem o conjunto inteiro, inclusive as dependências transitivas.
	dir, err := diretorioEsquemasEmbutidos()
	if err != nil {
		t.Fatal(err)
	}
	embutidos, _ := esquemasEmbutidos.ReadDir("schemas")
	if len(embutidos) < 30 {
		t.Fatalf("pacote embutido incompleto: %d arquivos", len(embutidos))
	}
	for _, f := range embutidos {
		if _, err := os.Stat(filepath.Join(dir, f.Name())); err != nil {
			t.Errorf("%s não foi extraído: %v", f.Name(), err)
		}
	}
	// Se alguém apagar a pasta temporária, a próxima validação a recria.
	if err = os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err = c.validarXSD(context.Background(), "nfe_v4.00.xsd", xml); err != nil {
		t.Fatalf("não recriou os esquemas extraídos: %v", err)
	}
}

func TestQRCodeRecusaURLComQuery(t *testing.T) {
	cfg := ConfigNFCe{IDToken: 1, CSC: "SEGREDO-TESTE", URLQRCode: "https://consulta.nitrous.test/qr?versao=2"}
	_, err := montarQR("chave|2|2|1", fiscal.Homologacao, cfg)
	if err == nil || !strings.Contains(err.Error(), "query") {
		t.Fatalf("URL com ? deveria ser recusada com mensagem clara: %v", err)
	}
	cfg.URLQRCode = "https://consulta.nitrous.test/qr"
	qr, err := montarQR("chave|2|2|1", fiscal.Homologacao, cfg)
	if err != nil || !strings.HasPrefix(qr, "https://consulta.nitrous.test/qr?p=chave|2|2|1|") {
		t.Fatalf("URL base sem query deveria montar: %q %v", qr, err)
	}
}
