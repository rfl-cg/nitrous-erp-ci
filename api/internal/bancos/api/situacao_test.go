package api

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// TEST-100: os mapas de situação traduzem o texto do banco para a situação da cobrança. Um texto novo ou escrito de outro jeito cai
// no padrão sem aviso; estas tabelas fixam o que cada um devolve hoje (inclusive para o vazio e o desconhecido).

type casoSituacao struct{ entrada, esperado string }

func conferirSituacao(t *testing.T, f func(string) string, casos []casoSituacao) {
	t.Helper()
	for _, c := range casos {
		if got := f(c.entrada); got != c.esperado {
			t.Errorf("%q: veio %q, esperava %q", c.entrada, got, c.esperado)
		}
	}
}

func TestSituacaoBradesco(t *testing.T) {
	conferirSituacao(t, situacaoBradesco, []casoSituacao{
		{"Liquidado", CobRecebida}, {"liquidado", CobRecebida}, {"LIQUIDADO", CobRecebida}, {"  Liquidado  ", CobRecebida},
		{"Pago", CobRecebida},
		{"Não pago", CobAReceber}, {"Não liquidado", CobAReceber}, // ROB-113: negação não baixa a conta
		{"Baixado", CobCancelada}, {"Cancelado", CobCancelada},
		{"Expirado", CobExpirada},
		{"Protestado", CobProtesto},
		{"Rejeitado", CobFalha},
		{"Vencido", CobAtrasada},
		{"Em aberto", CobAReceber},
		{"", CobEmitindo}, {"   ", CobEmitindo}, // aparada: só espaços é vazio
		{"situação nova do banco", CobAReceber}, // desconhecido cai em a receber, sem aviso
	})
}

func TestSituacaoC6(t *testing.T) {
	conferirSituacao(t, situacaoC6, []casoSituacao{
		{"PAID", CobRecebida}, {"paid", CobRecebida}, {"PAGO", CobRecebida}, {"LIQUIDADO", CobRecebida},
		{"UNPAID", CobAReceber}, {"NOT_PAID", CobAReceber}, {"NAO_PAGO", CobAReceber}, {"Não pago", CobAReceber}, // ROB-113: negação não baixa a conta
		{"CANCELED", CobCancelada}, {"CANCELADO", CobCancelada},
		{"EXPIRED", CobExpirada}, {"EXPIRADO", CobExpirada},
		{"OVERDUE", CobAtrasada}, {"VENCIDO", CobAtrasada}, {"ATRASADO", CobAtrasada},
		{"REJECTED", CobFalha}, {"FAILED", CobFalha},
		{"PROCESSING", CobEmitindo}, {"PENDING", CobEmitindo},
		{"", CobEmitindo},
		{"OPEN", CobAReceber}, {"EMABERTO", CobAReceber},
		{"situacao_nova", CobAReceber}, // desconhecido
		{"  paid  ", CobRecebida},      // o C6 não apara, mas procura o trecho: espaço e minúscula não mudam nada
	})
}

func TestSituacaoCobrancaInter(t *testing.T) {
	conferirSituacao(t, situacaoCobranca, []casoSituacao{
		{"RECEBIDO", CobRecebida}, {"recebido", CobRecebida},
		{"MARCADO_RECEBIDO", CobMarcada},
		{"CANCELADO", CobCancelada},
		{"EXPIRADO", CobExpirada},
		{"ATRASADO", CobAtrasada},
		{"FALHA_EMISSAO", CobFalha},
		{"PROTESTO", CobProtesto},
		{"EM_PROCESSAMENTO", CobEmitindo}, {"", CobEmitindo},
		{"A_RECEBER", CobAReceber}, {"EMITIDA", CobAReceber},
		{"VALOR_NOVO", CobAReceber}, // desconhecido
		{" RECEBIDO ", CobAReceber}, // o Inter compara o texto inteiro: com espaço não é «RECEBIDO»
		{"RECEBIDO_X", CobAReceber}, // nem por prefixo
		{"MARCADO RECEBIDO", CobAReceber},
	})
}

func TestSituacaoItau(t *testing.T) {
	conferirSituacao(t, situacaoItau, []casoSituacao{
		{"Paga", CobRecebida}, {"Pago", CobRecebida}, {"Liquidado", CobRecebida}, {"PAGO", CobRecebida}, {"Pagamento efetuado", CobRecebida},
		// ROB-113: espera e negação não baixam a conta a receber (antes viravam «recebida» pelo «pag»/«liquid» solto)
		{"A pagar", CobAReceber}, {"Aguardando pagamento", CobAReceber}, {"Pagamento pendente", CobAReceber}, {"Não pago", CobAReceber},
		{"Não liquidado", CobAReceber},
		{"Baixada", CobCancelada}, {"Cancelada", CobCancelada},
		{"Protestada", CobProtesto},
		{"Vencida", CobAtrasada}, {"Atrasada", CobAtrasada},
		{"Em processamento", CobEmitindo}, {"", CobEmitindo},
		{"Em aberto", CobAReceber},
		{"situação nova", CobAReceber},
	})
}

func TestSituacaoSicoob(t *testing.T) {
	conferirSituacao(t, situacaoSicoob, []casoSituacao{
		{"Liquidado", CobRecebida}, {"LIQUIDADO", CobRecebida}, {"Liquidação", CobRecebida},
		{"Não liquidado", CobAReceber}, {"Aguardando liquidação", CobAReceber}, // ROB-113: negação e espera não baixam a conta
		{"Pago", CobAReceber}, // o Sicoob só diz «liquidado» (sem mudar o que já era)
		{"Em Aberto", CobAReceber}, {"Baixado", CobCancelada}, {"Protestado", CobProtesto}, {"Rejeitado", CobFalha}, {"Vencido", CobAtrasada}, {"", CobEmitindo},
	})
}

func TestResultadoSicoob(t *testing.T) {
	const msg = "resposta do Sicoob inválida"
	t.Run("envelope em objeto", func(t *testing.T) {
		m, err := resultadoSicoob([]byte(`{"resultado":{"nossoNumero":123,"valor":10.5}}`))
		if err != nil || m["nossoNumero"] == nil || m["valor"] == nil {
			t.Fatalf("%v %v", m, err)
		}
	})
	t.Run("envelope em lista usa o primeiro item", func(t *testing.T) {
		m, err := resultadoSicoob([]byte(`{"resultado":[{"nossoNumero":1},{"nossoNumero":2}]}`))
		if err != nil || m["nossoNumero"] == nil || m["nossoNumero"].(interface{ String() string }).String() != "1" {
			t.Fatalf("%v %v", m, err)
		}
	})
	t.Run("título dentro de «boleto» é aberto", func(t *testing.T) {
		m, err := resultadoSicoob([]byte(`{"resultado":[{"boleto":{"nossoNumero":7}}]}`))
		if err != nil || m["nossoNumero"] == nil || m["boleto"] != nil {
			t.Fatalf("%v %v", m, err)
		}
	})
	for nome, corpo := range map[string]string{
		"sem resultado":       `{"outro":{"a":1}}`,
		"objeto vazio":        `{}`,
		"lista vazia":         `{"resultado":[]}`,
		"lista de não objeto": `{"resultado":[1,2]}`,
		"resultado texto":     `{"resultado":"x"}`,
		"não é JSON":          `<html>erro 502 do cliente 123.456.789-09</html>`,
		"vazio":               ``,
		"JSON torto":          `{"resultado":{"a":`,
	} {
		t.Run(nome, func(t *testing.T) {
			m, err := resultadoSicoob([]byte(corpo))
			var eb *ErroBanco
			if err == nil || !errors.As(err, &eb) || eb.Mensagem != msg || eb.Status != 200 || m != nil {
				t.Fatalf("m=%v err=%v", m, err)
			}
			// o corpo pode trazer dado do cliente: não vai para a mensagem
			if strings.Contains(err.Error(), "123.456") || strings.Contains(err.Error(), "html") || strings.Contains(err.Error(), "outro") {
				t.Fatalf("o erro traz pedaço do corpo: %v", err)
			}
		})
	}
	t.Run("resultado null é recusado como a falta de resultado", func(t *testing.T) {
		m, err := resultadoSicoob([]byte(`{"resultado":null}`))
		var eb *ErroBanco
		if err == nil || !errors.As(err, &eb) || eb.Mensagem != msg || eb.Status != 200 || m != nil {
			t.Fatalf("m=%v err=%v", m, err)
		}
	})
}

// «a vencer» contém «venc», mas é título ainda no prazo (a_receber); só «vencid...» e «atras...» são atrasados. O Itaú, o C6, o Bradesco
// e o Sicoob usam o mesmo critério (`textoVencido`).
func TestSituacaoAVencerEhAReceber(t *testing.T) {
	conferirSituacao(t, situacaoItau, []casoSituacao{{"A vencer", CobAReceber}, {"a vencer", CobAReceber}, {"Vencido", CobAtrasada}, {"vencida", CobAtrasada}})
	conferirSituacao(t, situacaoC6, []casoSituacao{{"A VENCER", CobAReceber}, {"VENCIDO", CobAtrasada}, {"vencida", CobAtrasada}, {"OVERDUE", CobAtrasada}})
	conferirSituacao(t, situacaoBradesco, []casoSituacao{{"A vencer", CobAReceber}, {"Vencido", CobAtrasada}})
	conferirSituacao(t, situacaoSicoob, []casoSituacao{{"A vencer", CobAReceber}, {"Vencido", CobAtrasada}})
}

// TestTextoPago (ROB-113): o texto só vale como «pago» quando traz o trecho de pagamento do banco e nenhuma negação ou espera, por palavra
// inteira. «recebida» baixa a conta a receber (pagamentoBoletoAPI): a dúvida cai em a receber.
func TestTextoPago(t *testing.T) {
	pag := []string{"pag", "liquid"}
	casos := []struct {
		texto string
		pago  bool
	}{
		{"Pago", true}, {"PAGO", true}, {"Paga", true}, {"Pagamento efetuado", true}, {"Liquidado", true}, {"LIQUIDAÇÃO", true}, {"liquidado pix", true},
		{"Pago a menor", true}, // pagamento parcial segue como antes (o valor é conferido adiante)
		{"Não pago", false}, {"NÃO PAGO", false}, {"Nao pago", false}, {"NAO_PAGO", false}, {"Não liquidado", false}, {"Nunca pago", false},
		{"Sem pagamento", false}, {"Pagamento pendente", false}, {"Aguardando pagamento", false}, {"Aguardando liquidação", false}, {"A pagar", false},
		{"Pagto pendente", false}, {"Pagamento não efetuado", false}, {"Impago", false},
		{"na\u0303o pago", false}, {"NA\u0303O LIQUIDADO", false}, {"Não-pago", false}, {"Não-liquidado", false}, // til solto (NFD) e hífen
		{"UNPAID", false}, {"unpaid", false}, {"NOT_PAID", false}, {"Not paid", false}, {"PENDING_PAID", false}, {"awaiting payment pag", false},
		{"", false}, {"   ", false}, {"Em aberto", false}, {"A vencer", false}, {"Vencido", false},
	}
	for _, c := range casos {
		if got := textoPago(c.texto, pag...); got != c.pago {
			t.Errorf("textoPago(%q) = %v, esperava %v", c.texto, got, c.pago)
		}
	}
	// a palavra é inteira: «unpaid» não vira «paid» e «sem» dentro de outra palavra não nega.
	for texto, pago := range map[string]bool{"paid": true, "UNPAID": false, "semanal liquidado": true, "nao_paid": false, "prepaid": true} {
		if got := textoPago(texto, "paid", "liquid"); got != pago {
			t.Errorf("textoPago(%q, paid) = %v, esperava %v", texto, got, pago)
		}
	}
	// sem trechos de pagamento nada é pago.
	if textoPago("Pago") {
		t.Error("sem radicais, textoPago devia ser falso")
	}
}

// radicaisPagoNaMao acha, no código (sem comentários) de um mapa de situação, `strings.Contains(x, "pag…"|"paid…"|"liquid…")` com o trecho
// de pagamento escrito direto: é o ramo «recebida» sem passar por textoPago (ROB-113).
var radicaisPagoNaMao = regexp.MustCompile(`(?i)strings\.(Contains|Index)\(\s*[^,"]+,\s*"(pag|paid|liquid)[^"]*"\s*\)`)

func achadosPagoNaMao(src []byte) []string {
	var out []string
	for i, linha := range strings.Split(string(arqtest.SemComentarios(src)), "\n") {
		if radicaisPagoNaMao.MatchString(linha) {
			out = append(out, fmt.Sprintf("linha %d: %s", i+1, strings.TrimSpace(linha)))
		}
	}
	return out
}

// TestMapaDeSituacaoNaoBaixaPorPalavraSolta (ROB-113): nenhum arquivo do pacote decide «recebida» com `strings.Contains(s, "pag"|"pago"|
// "paid"|"liquid")`; o ramo passa por textoPago, que recusa negação e espera. O teto é zero.
func TestMapaDeSituacaoNaoBaixaPorPalavraSolta(t *testing.T) {
	arqs, err := filepath.Glob("*.go")
	if err != nil || len(arqs) == 0 {
		t.Fatalf("sem fontes: %v", err)
	}
	for _, a := range arqs {
		if strings.HasSuffix(a, "_test.go") {
			continue
		}
		src, err := os.ReadFile(a)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range achadosPagoNaMao(src) {
			t.Errorf("%s %s: use textoPago(s, ...) (banco.go) no ramo «recebida»; o trecho solto baixa conta de título em aberto (ROB-113)", a, m)
		}
	}
}

// A guarda enxerga o caso plantado e ignora o comentário.
func TestGuardaPagoNaMaoReconheceOCasoPlantado(t *testing.T) {
	ruim := "func situacaoX(s string) string {\n\tswitch {\n\tcase strings.Contains(s, \"PAID\"), strings.Contains(s, \"LIQUID\"):\n\t\treturn CobRecebida\n\t}\n\treturn \"\"\n}\n"
	if n := len(achadosPagoNaMao([]byte(ruim))); n != 1 {
		t.Errorf("achados = %d, esperava 1 linha", n)
	}
	for _, rodeio := range []string{`strings.Contains(strings.ToLower(s), "liquid")`, `strings.Contains(t, "pago")`, `strings.Index(s, "paid") >= 0`} {
		if n := len(achadosPagoNaMao([]byte("func f(s string) bool { return " + rodeio + " }\n"))); n != 1 {
			t.Errorf("a guarda deixou passar %s", rodeio)
		}
	}
	bom := "// strings.Contains(s, \"pag\") era assim\nfunc situacaoX(s string) string { return textoPago(s, \"pag\") }\n"
	if n := len(achadosPagoNaMao([]byte(bom))); n != 0 {
		t.Errorf("achados = %d, esperava 0", n)
	}
}
