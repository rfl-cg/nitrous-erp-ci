package sefaz

import (
	"context"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/beevik/etree"
	"nitrous/api/internal/fiscal"
)

var descricoesManifestacao = map[string]string{
	"210210": "Ciencia da Operacao", "210200": "Confirmacao da Operacao",
	"210220": "Desconhecimento da Operacao", "210240": "Operacao nao Realizada",
}

// A manifestação do destinatário é validada como os demais eventos: envelope genérico (envEvento) mais
// o esquema oficial do detEvento de cada tipo.
func TestXSDOficialManifestacao(t *testing.T) {
	ctx := context.Background()
	n := notaTeste()
	k, _, _ := GerarChave(n)
	alfa := notaTeste()
	alfa.Emitente.CNPJ = "12ABC34501DE35"
	ka, _, _ := GerarChave(alfa)
	var captura atomic.Value
	c, chamadas := clienteOficialCapturando(t, 55, ConfigNFCe{}, &captura)
	envEnviado := func() []byte {
		t.Helper()
		corpo, _ := captura.Load().([]byte)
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
	enviados := map[string][]byte{}
	for tipo, desc := range descricoesManifestacao {
		for nome, chave := range map[string]string{"chave_numerica": k, "chave_alfanumerica": ka} {
			t.Run(tipo+"_"+nome, func(t *testing.T) {
				captura.Store([]byte(nil))
				antes := chamadas.Load()
				cnpj := chave[6:20]
				// O destinatário que manifesta não é o emitente da nota: usa outro CNPJ.
				_, err := c.Manifestar(ctx, fiscal.Evento{Chave: chave, CNPJ: "11222333000181", Sequencia: 1, Data: n.Emissao, Justificativa: "Mercadoria recusada na entrega"}, tipo)
				passou(t, chamadas, antes, err, func() string { return cnpj })
				b := envEnviado()
				if !strings.Contains(string(b), "<descEvento>"+desc+"</descEvento>") {
					t.Fatalf("descEvento inesperado: %s", b)
				}
				if has := strings.Contains(string(b), "<xJust>"); has != (tipo == "210240") {
					t.Fatalf("xJust deve existir só no 210240: %s", b)
				}
				if err := c.validarPayload(ctx, "Manifestacao", b); err != nil {
					t.Fatalf("esquema oficial reprovou a manifestação: %v", err)
				}
				enviados[tipo] = b
			})
		}
	}
	semXJust := regexp.MustCompile(`<xJust>[^<]*</xJust>`)
	reprova := func(t *testing.T, tipo string, b []byte, esquema string) {
		t.Helper()
		err := c.validarPayload(ctx, "Manifestacao", b)
		if err == nil {
			t.Fatal("manifestação alterada deveria ser reprovada")
		}
		if !strings.Contains(err.Error(), esquema) {
			t.Fatalf("reprovou na etapa errada: %v", err)
		}
	}
	for tipo, desc := range descricoesManifestacao {
		base := enviados[tipo]
		if base == nil {
			t.Fatalf("%s: sem XML de base", tipo)
		}
		esquema := "e" + tipo + "_v1.00.xsd"
		t.Run(tipo+"_descEvento_errado", func(t *testing.T) {
			s := strings.Replace(string(base), "<descEvento>"+desc+"</descEvento>", "<descEvento>"+desc+" indevida</descEvento>", 1)
			if s == string(base) {
				t.Fatal("a alteração não mudou o XML")
			}
			reprova(t, tipo, []byte(s), esquema)
		})
		t.Run(tipo+"_versao_do_detalhe", func(t *testing.T) {
			reprova(t, tipo, []byte(strings.Replace(string(base), `<detEvento versao="1.00">`, `<detEvento versao="2.00">`, 1)), esquema)
		})
		if tipo == "210240" {
			t.Run(tipo+"_sem_xJust", func(t *testing.T) {
				reprova(t, tipo, []byte(semXJust.ReplaceAllString(string(base), "")), esquema)
			})
			t.Run(tipo+"_xJust_curto", func(t *testing.T) {
				reprova(t, tipo, []byte(semXJust.ReplaceAllString(string(base), "<xJust>curto</xJust>")), esquema)
			})
		} else if tipo == "210220" {
			// No desconhecimento a justificativa é opcional, mas, se vier, tem de ter 15 a 255 caracteres.
			t.Run(tipo+"_xJust_curto", func(t *testing.T) {
				s := strings.Replace(string(base), "</descEvento>", "</descEvento><xJust>curto</xJust>", 1)
				reprova(t, tipo, []byte(s), esquema)
			})
		} else {
			t.Run(tipo+"_xJust_indevido", func(t *testing.T) {
				s := strings.Replace(string(base), "</descEvento>", "</descEvento><xJust>Justificativa que este evento não aceita</xJust>", 1)
				reprova(t, tipo, []byte(s), esquema)
			})
		}
	}
}

// A consulta de distribuição que o motor monta passa no esquema oficial (CNPJ numérico e alfanumérico).
func TestXSDOficialDistribuicao(t *testing.T) {
	c, chamadas := clienteOficial(t, 55, ConfigNFCe{})
	for nome, cnpj := range map[string]string{"cnpj_numerico": "11222333000181", "cnpj_alfanumerico": "12ABC34501DE35"} {
		t.Run(nome, func(t *testing.T) {
			antes := chamadas.Load()
			_, err := c.Distribuir(context.Background(), cnpj, "000000000000000")
			passou(t, chamadas, antes, err, func() string { return "(use xmllint em schemas/distDFeInt_v1.01.xsd)" })
		})
	}
}
