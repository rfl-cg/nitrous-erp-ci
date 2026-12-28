package plataforma

import (
	"testing"
	"time"
)

func TestChaveAlertaIgnoraContagem(t *testing.T) {
	a := alertaFilaComErro(3, "Mensagens")
	b := alertaFilaComErro(17, "Mensagens")
	if chaveAlerta(a) != chaveAlerta(b) {
		t.Fatalf("a contagem mudou a chave: %q vs %q", chaveAlerta(a), chaveAlerta(b))
	}
	if chaveAlerta(a) == chaveAlerta(alertaFilaComErro(3, "Webhooks")) {
		t.Fatal("filas diferentes precisam de chaves diferentes")
	}
	em30 := Fiscal{Certificados: []CertificadoVencendo{{Faixa: "30"}, {Faixa: "30"}}}.alertas()
	em7 := Fiscal{Certificados: []CertificadoVencendo{{Faixa: "7"}, {Faixa: "7"}}}.alertas()
	if chaveAlerta(em30[0]) == chaveAlerta(em7[0]) {
		t.Fatal("alertas distintos colidiram")
	}
}

// UX-71: o texto passou a ter singular e plural, mas a chave gravada em plataforma_alertas é a mesma de antes, byte a byte
// (senão o dono receberia de novo um alerta que já recebeu). As chaves esperadas são as que o banco já tem.
func TestChaveAlertaIgualAGravadaNoSingularENoPlural(t *testing.T) {
	casos := []struct {
		chave  string
		alerta func(n int) Alerta
		um     string
		dois   string
	}{
		{"empresas|# item(ns) com erro na fila «Mensagens»",
			func(n int) Alerta { return alertaFilaComErro(n, "Mensagens") },
			"1 item com erro na fila «Mensagens»", "2 itens com erro na fila «Mensagens»"},
		{"empresas|# integração(ões) com problema", alertaIntegracoes,
			"1 integração com problema", "2 integrações com problema"},
		{"empresas|# entrada(s) bloqueada(s) por senhas erradas nas últimas # h", alertaBloqueios,
			"1 entrada bloqueada por senhas erradas nas últimas 24 h", "2 entradas bloqueadas por senhas erradas nas últimas 24 h"},
		{"fiscal|# certificado(s) A# vencido(s) ou vencendo em # dias",
			func(n int) Alerta {
				return Fiscal{Certificados: certificadosEm7Dias(n)}.alertas()[0]
			},
			"1 certificado A1 vencido ou vencendo em 7 dias", "2 certificados A1 vencidos ou vencendo em 7 dias"},
		{"fiscal|# certificado(s) A# vencendo em até # dias",
			func(n int) Alerta {
				return Fiscal{Certificados: make([]CertificadoVencendo, n)}.alertas()[0]
			},
			"1 certificado A1 vencendo em até 30 dias", "2 certificados A1 vencendo em até 30 dias"},
		{"fiscal|# nota(s) em contingência",
			func(n int) Alerta { return Fiscal{Contingencia: n}.alertas()[0] },
			"1 nota em contingência", "2 notas em contingência"},
		{"fiscal|# empresa(s) sem CSC da NFC-e",
			func(n int) Alerta { return Fiscal{SemCSC: make([]EmpresaSemCSC, n)}.alertas()[0] },
			"1 empresa sem CSC da NFC-e", "2 empresas sem CSC da NFC-e"},
		{"vps|Domínio vence em # dias",
			func(n int) Alerta {
				vence := time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC)
				return (&Service{}).alertasVPS(VPS{Vencimentos: []Vencimento{{Titulo: "Domínio", Vence: &vence, Dias: &n}}})[0]
			},
			"Domínio vence em 1 dia", "Domínio vence em 2 dias"},
		{"ia|# empresa(s) no teto de IA hoje",
			func(n int) Alerta { return IAMensagens{NoTeto: make([]IAEmpresa, n)}.alertas()[0] },
			"1 empresa no teto de IA hoje", "2 empresas no teto de IA hoje"},
	}
	for _, c := range casos {
		for n, titulo := range map[int]string{1: c.um, 2: c.dois} {
			a := c.alerta(n)
			if a.Titulo != titulo {
				t.Errorf("título com %d = %q, esperava %q", n, a.Titulo, titulo)
			}
			if got := chaveAlerta(a); got != c.chave {
				t.Errorf("chave com %d = %q, esperava %q", n, got, c.chave)
			}
		}
	}
}

// LING-64: o título mudou de redação, a chave gravada não.
func TestChaveAlertaMantemOTituloAntigo(t *testing.T) {
	for chave, a := range map[string]Alerta{
		"empresas|O plano Pro dá prejuízo neste mês": alertaPlanoPrejuizo("pro"),
		"erros|Aviso de erro novo desligado":         alertaSemSetup([]string{"NITROUS_SENTRY_API_TOKEN"}),
	} {
		if got := chaveAlerta(a); got != chave {
			t.Errorf("chave de %q = %q, esperava %q", a.Titulo, got, chave)
		}
	}
}

func certificadosEm7Dias(n int) []CertificadoVencendo {
	c := make([]CertificadoVencendo, n)
	for i := range c {
		c[i].Faixa = "7"
	}
	return c
}
