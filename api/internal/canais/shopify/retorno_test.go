package shopify

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"strings"
	"testing"
	"time"
)

// TEST-103: o retorno do OAuth da Shopify vem assinado (HMAC-SHA256 hexadecimal dos parâmetros ordenados, sem o hmac). O teste calcula a
// assinatura por conta própria, sem chamar AssinaturaRetorno, para o código e o teste não errarem juntos.

const segredoRetorno = "segredo-do-app-de-teste"

func assinar(segredo, mensagem string) string {
	m := hmac.New(sha256.New, []byte(segredo))
	m.Write([]byte(mensagem))
	return hex.EncodeToString(m.Sum(nil))
}

func novoRetorno(t *testing.T) *Conector {
	t.Helper()
	c, err := Novo(Config{ClientID: "id-teste", ClientSecret: segredoRetorno}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestRetornoAssinado(t *testing.T) {
	c := novoRetorno(t)
	// parâmetros em ordem alfabética: code, host, shop, state, timestamp
	msg := "code=abc123&host=YWRtaW4uc2hvcGlmeS5jb20vYWRtaW4=&shop=loja-teste.myshopify.com&state=xyz&timestamp=1800000000"
	sig := assinar(segredoRetorno, msg)
	// o host em base64 chega codificado na URL (= vira %3D) e é assinado DECODIFICADO
	base := "code=abc123&host=YWRtaW4uc2hvcGlmeS5jb20vYWRtaW4%3D&shop=loja-teste.myshopify.com&state=xyz&timestamp=1800000000"

	casos := []struct {
		nome, consulta, recebido string
		quer                     bool
	}{
		{"assinatura certa, sem hmac na consulta", base, sig, true},
		{"assinatura certa, hmac na consulta", base + "&hmac=" + sig, sig, true},
		{"parâmetros na ordem inversa", "timestamp=1800000000&state=xyz&shop=loja-teste.myshopify.com&host=YWRtaW4uc2hvcGlmeS5jb20vYWRtaW4%3D&code=abc123", sig, true},
		{"hmac no meio da consulta", "code=abc123&hmac=" + sig + "&host=YWRtaW4uc2hvcGlmeS5jb20vYWRtaW4%3D&shop=loja-teste.myshopify.com&state=xyz&timestamp=1800000000", sig, true},
		{"hmac em maiúsculas", base, strings.ToUpper(sig), true},
		{"espaços em volta da assinatura", base, "  " + sig + "\n", true},

		{"assinatura vazia", base, "", false},
		{"só espaços", base, "   ", false},
		{"um caractere trocado", base, sig[:len(sig)-1] + map[bool]string{true: "1", false: "0"}[sig[len(sig)-1] == '0'], false},
		{"assinatura cortada", base, sig[:len(sig)-2], false},
		{"assinatura longa demais", base, sig + "00", false},
		{"não é hexadecimal", base, strings.Repeat("zz", 32), false},
		{"assinatura de outro segredo", base, assinar("outro-segredo", msg), false},
		{"assinatura da mensagem sem ordenar", base, assinar(segredoRetorno, "shop=loja-teste.myshopify.com&code=abc123&host=YWRtaW4uc2hvcGlmeS5jb20vYWRtaW4=&state=xyz&timestamp=1800000000"), false},
		{"valor trocado", strings.Replace(base, "code=abc123", "code=outro", 1), sig, false},
		{"parâmetro a mais", base + "&extra=1", sig, false},
		{"parâmetro a menos", "code=abc123&shop=loja-teste.myshopify.com&state=xyz&timestamp=1800000000", sig, false},
		{"loja trocada", strings.Replace(base, "loja-teste", "outra-loja", 1), sig, false},
		{"sem a loja", "code=abc123&timestamp=1800000000", assinar(segredoRetorno, "code=abc123&timestamp=1800000000"), false},
		{"loja em branco", "code=abc123&shop=%20&timestamp=1800000000", assinar(segredoRetorno, "code=abc123&shop= &timestamp=1800000000"), false},
		{"consulta vazia", "", sig, false},
		{"escape inválido na consulta", "code=abc%zz&shop=loja-teste.myshopify.com", sig, false},
	}
	for _, x := range casos {
		t.Run(x.nome, func(t *testing.T) {
			if got := c.retornoAssinado(x.consulta, x.recebido); got != x.quer {
				t.Fatalf("retornoAssinado(%q, %q) = %v, quero %v", x.consulta, x.recebido, got, x.quer)
			}
		})
	}
}

// O resultado não pode mudar com a ordem dos parâmetros: toda permutação da consulta assinada continua valendo.
func TestRetornoAssinadoNaoDependeDaOrdemDosParametros(t *testing.T) {
	c := novoRetorno(t)
	pares := []string{"code=abc123", "shop=loja-teste.myshopify.com", "timestamp=1800000000", "state=xyz"}
	sig := assinar(segredoRetorno, "code=abc123&shop=loja-teste.myshopify.com&state=xyz&timestamp=1800000000")
	var perm func(a []string, i int)
	n := 0
	perm = func(a []string, i int) {
		if i == len(a) {
			n++
			if !c.retornoAssinado(strings.Join(a, "&")+"&hmac="+sig, sig) {
				t.Errorf("a ordem %v deixou de valer", a)
			}
			return
		}
		for j := i; j < len(a); j++ {
			a[i], a[j] = a[j], a[i]
			perm(a, i+1)
			a[i], a[j] = a[j], a[i]
		}
	}
	perm(append([]string(nil), pares...), 0)
	if n != 24 {
		t.Fatalf("permutações testadas = %d, quero 24", n)
	}
}

// Valor com «%», «+», «&» e «=» é assinado decodificado, como a Shopify faz.
func TestRetornoAssinadoValoresEspeciaisSaoDecodificados(t *testing.T) {
	c := novoRetorno(t)
	consulta := "shop=loja-teste.myshopify.com&state=" + url.QueryEscape("a b&c=d%e+f")
	sig := assinar(segredoRetorno, "shop=loja-teste.myshopify.com&state=a b&c=d%e+f")
	if !c.retornoAssinado(consulta, sig) {
		t.Fatal("o valor decodificado deveria validar")
	}
	// assinar o valor ainda codificado NÃO vale
	if c.retornoAssinado(consulta, assinar(segredoRetorno, "shop=loja-teste.myshopify.com&state="+url.QueryEscape("a b&c=d%e+f"))) {
		t.Fatal("a assinatura do valor codificado não deveria validar")
	}
}

// LIMITAÇÃO CONHECIDA, FIXADA E NÃO CORRIGIDA (PENDENCIAS.md, «TEST-103»): num parâmetro repetido só o primeiro valor entra na assinatura
// (url.Values.Get). Sem efeito hoje, porque o huma entrega ao service o primeiro valor de cada parâmetro escalar (o mesmo que o hmac
// protege); se o service passar a ler outra ocorrência do mesmo nome, o hmac deixa de proteger esse parâmetro.
func TestLimitacaoConhecidaRetornoAssinadoParametroRepetidoSoOPrimeiroValorEntra(t *testing.T) {
	c := novoRetorno(t)
	sig := assinar(segredoRetorno, "code=um&shop=loja-teste.myshopify.com")
	if !c.retornoAssinado("code=um&shop=loja-teste.myshopify.com&code=dois", sig) {
		t.Fatal("hoje o segundo valor do mesmo parâmetro não entra na assinatura")
	}
	if c.retornoAssinado("code=dois&shop=loja-teste.myshopify.com&code=um", sig) {
		t.Fatal("o primeiro valor mudou: a assinatura não pode valer")
	}
}

func TestCarimboRecente(t *testing.T) {
	c := novoRetorno(t)
	agora := time.Unix(1_800_000_000, 0)
	c.agora = func() time.Time { return agora }
	casos := []struct {
		nome, ts string
		quer     bool
	}{
		{"agora", "1800000000", true},
		{"10 minutos atrás, no limite", "1799999400", true},
		{"10 minutos e 1 s atrás", "1799999399", false},
		{"5 minutos no futuro, no limite", "1800000300", true},
		{"5 minutos e 1 s no futuro", "1800000301", false},
		{"espaços nas pontas", " 1800000000 ", true},
		{"vazio", "", false},
		{"não é número", "ontem", false},
		{"decimal", "1800000000.5", false},
	}
	for _, x := range casos {
		t.Run(x.nome, func(t *testing.T) {
			if got := c.carimboRecente(x.ts); got != x.quer {
				t.Fatalf("carimboRecente(%q) = %v, quero %v", x.ts, got, x.quer)
			}
		})
	}
}
