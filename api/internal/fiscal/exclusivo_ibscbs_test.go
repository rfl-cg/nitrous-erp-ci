package fiscal

import (
	"fmt"
	"strings"
	"testing"
)

func notaExclusivaValida() Nota {
	n := notaNFeSimples()
	n.Emitente.ExclusivoIBSCBS = true
	n.Emitente.IE = ""
	n.Emitente.CNPJ = "12345678000195"
	n.Itens[0].ICMS = ICMS{}
	n.Itens[0].IBSCBS = &IBSCBS{CST: "410", Classificacao: "410001"}
	return n
}

func errosExclusivo(n Nota) string {
	v := &validador{}
	v.exclusivoIBSCBS(n)
	return strings.Join(v.div, " | ")
}

func TestExclusivoIBSCBSRegrasLocais(t *testing.T) {
	casos := []struct {
		nome  string
		ajus  func(n *Nota)
		falta string
	}{
		{"valida", func(n *Nota) {}, ""},
		{"156 NFC-e sem IE", func(n *Nota) { n.Modelo = 65 }, "156"},
		{"157/158 sem CNPJ", func(n *Nota) { n.Emitente.CNPJ = "12345678909" }, "157"},
		{"161 ICMS", func(n *Nota) { n.Itens[0].ICMS = ICMS{CSOSN: "102"} }, "161"},
		{"161 ICMSUFDest", func(n *Nota) { n.Itens[0].DIFAL = &DIFAL{} }, "161"},
		{"162 sem IBSCBS", func(n *Nota) { n.Itens[0].IBSCBS = nil }, "162"},
		{"devolução dispensa", func(n *Nota) { n.Finalidade = 4; n.Itens[0].ICMS = ICMS{CSOSN: "102"}; n.Itens[0].IBSCBS = nil }, ""},
		{"crédito tipo 03 dispensa", func(n *Nota) { n.Finalidade = 5; n.TipoNotaCredito = "03"; n.Itens[0].IBSCBS = nil }, ""},
		{"crédito tipo 01 não dispensa", func(n *Nota) { n.Finalidade = 5; n.TipoNotaCredito = "01"; n.Itens[0].IBSCBS = nil }, "162"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			n := notaExclusivaValida()
			c.ajus(&n)
			got := errosExclusivo(n)
			if c.falta == "" && got != "" || c.falta != "" && !strings.Contains(got, c.falta) {
				t.Fatalf("esperava %q, veio %q", c.falta, got)
			}
		})
	}
}

// Loja normal: o perfil desligado não cria regra nenhuma.
func TestExclusivoIBSCBSDesligadoNaoMudaNada(t *testing.T) {
	n := notaNFeSimples()
	if e := errosExclusivo(n); e != "" {
		t.Fatalf("loja normal não pode ter regra do perfil: %s", e)
	}
}

// RV 159: com a lista oficial pendente (arquivo embutido sem os 84 códigos) a regra não bloqueia; com a lista completa, bloqueia o CFOP fora dela.
func TestExclusivoIBSCBSRV159(t *testing.T) {
	n := notaExclusivaValida()
	if !ListaCFOPExclusivoIBSCBSCompleta() {
		if e := errosExclusivo(n); strings.Contains(e, "159") {
			t.Fatalf("lista pendente não pode bloquear: %s", e)
		}
	}
	antes := cfopExclusivoIBSCBS
	t.Cleanup(func() { cfopExclusivoIBSCBS = antes })
	cheia := map[string]bool{"5933": true}
	for i := 0; len(cheia) < cfopExclusivoIBSCBSEsperados; i++ {
		cheia[fmt.Sprintf("1%03d", i)] = true
	}
	cfopExclusivoIBSCBS = cheia
	if !ListaCFOPExclusivoIBSCBSCompleta() {
		t.Fatalf("lista de teste devia ter %d códigos, tem %d", cfopExclusivoIBSCBSEsperados, len(cheia))
	}
	n.Itens[0].CFOP = "5933"
	if e := errosExclusivo(n); e != "" {
		t.Fatalf("CFOP da lista devia passar: %s", e)
	}
	n.Itens[0].CFOP = "5102"
	if e := errosExclusivo(n); !strings.Contains(e, "159") {
		t.Fatalf("CFOP fora da lista devia dar 159: %q", e)
	}
	n.Finalidade = 4
	if e := errosExclusivo(n); e != "" {
		t.Fatalf("devolução dispensa a 159: %s", e)
	}
}

// O arquivo embutido tem cabeçalho de origem e só linhas de 4 dígitos; quando completo, tem exatamente os 84 códigos do IT 2023.002 v2.00.
func TestListaCFOPExclusivoIBSCBSEmbutida(t *testing.T) {
	if !strings.Contains(cfopExclusivoIBSCBSTexto, "Informe Técnico 2023.002") {
		t.Fatal("falta a origem no cabeçalho do arquivo")
	}
	for k := range cfopExclusivoIBSCBS {
		if len(k) != 4 {
			t.Fatalf("CFOP inválido na lista: %q", k)
		}
	}
	if n := len(cfopExclusivoIBSCBS); n != 0 && n != cfopExclusivoIBSCBSEsperados {
		t.Fatalf("a lista deve estar vazia (pendente) ou ter os %d códigos oficiais; tem %d", cfopExclusivoIBSCBSEsperados, n)
	}
}
