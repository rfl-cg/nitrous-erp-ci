// Package adquirentestest é a suíte de contrato comum dos adaptadores de adquirente (CON-01b): o que todo adaptador (Stone, Cielo,
// Rede…) precisa cumprir ao ler um arquivo, sem rede e sem banco. Cada adaptador chama Contrato com um arquivo válido dele.
package adquirentestest

import (
	"bytes"
	"compress/gzip"
	"strings"
	"testing"

	"nitrous/api/internal/adquirentes"
)

// Contrato confere o que o Financeiro espera de um adaptador: identidade estável, arquivo válido lido igual (puro ou gzip, repetido),
// chaves únicas e preenchidas, valores sem sinal negativo nas vendas, lixo recusado em português e sem devolver o conteúdo.
func Contrato(t *testing.T, a adquirentes.Adquirente, id string, valido []byte) {
	t.Helper()
	if a.ID() != id || a.Nome() == "" {
		t.Fatalf("identidade: %q %q", a.ID(), a.Nome())
	}
	t.Run("lê o arquivo válido", func(t *testing.T) {
		arq, err := a.Ler("extrato.txt", valido)
		if err != nil {
			t.Fatal(err)
		}
		if arq.Adquirente != id || arq.Layout == "" || arq.DataReferencia.IsZero() || (len(arq.Transacoes) == 0 && len(arq.Pagamentos) == 0) {
			t.Fatalf("arquivo: %+v", arq)
		}
		vistas := map[string]bool{}
		for _, tr := range arq.Transacoes {
			if tr.Chave == "" || vistas[tr.Chave] {
				t.Fatalf("chave vazia ou repetida: %q", tr.Chave)
			}
			vistas[tr.Chave] = true
			for _, p := range tr.Parcelas {
				if p.Numero < 1 || p.Bruto.IsNegative() || p.Liquido.IsNegative() || p.Taxa().IsNegative() {
					t.Fatalf("parcela inválida: %+v", p)
				}
			}
			for _, e := range tr.Eventos {
				if e.Chave == "" || e.Valor.IsNegative() {
					t.Fatalf("evento inválido: %+v", e)
				}
			}
		}
		for _, p := range arq.Pagamentos {
			if p.Chave == "" || !p.Valor.IsPositive() || p.Data.IsZero() {
				t.Fatalf("pagamento inválido: %+v", p)
			}
		}
	})
	t.Run("ler duas vezes dá o mesmo resultado", func(t *testing.T) {
		x, _ := a.Ler("a.txt", valido)
		y, _ := a.Ler("a.txt", valido)
		if len(x.Transacoes) != len(y.Transacoes) || len(x.Pagamentos) != len(y.Pagamentos) {
			t.Fatal("leitura não é determinística")
		}
		for i := range x.Transacoes {
			if x.Transacoes[i].Chave != y.Transacoes[i].Chave {
				t.Fatal("ordem diferente")
			}
		}
	})
	t.Run("aceita gzip", func(t *testing.T) {
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		zw.Write(valido)
		zw.Close()
		x, err := a.Ler("a.gz", valido)
		if err != nil {
			t.Fatal(err)
		}
		y, err := a.Ler("a.gz", buf.Bytes())
		if err != nil || len(x.Transacoes) != len(y.Transacoes) || len(x.Pagamentos) != len(y.Pagamentos) {
			t.Fatalf("gzip: %v", err)
		}
	})
	t.Run("recusa o que não é do adaptador", func(t *testing.T) {
		segredo := "SEGREDO-NAO-DEVE-VAZAR-0123456789"
		for nome, b := range map[string][]byte{"vazio": nil, "texto": []byte(segredo), "binário": {0x00, 0x01, 0x02, 0xff}, "gzip quebrado": {0x1f, 0x8b, 1, 2, 3}, "html": []byte("<html><body>" + segredo + "</body></html>")} {
			_, err := a.Ler("x", b)
			if err == nil {
				t.Fatalf("%s: deveria falhar", nome)
			}
			if strings.Contains(err.Error(), segredo) || strings.TrimSpace(err.Error()) == "" {
				t.Fatalf("%s: erro vazio ou com o conteúdo do arquivo: %q", nome, err)
			}
		}
	})
	t.Run("arquivo grande demais", func(t *testing.T) {
		if _, err := a.Ler("x", make([]byte, adquirentes.MaxBytes+1)); err == nil {
			t.Fatal("deveria recusar")
		}
	})
}

// Por procura uma transação pela chave e devolve o valor zero se não encontrar.
func Por(a *adquirentes.Arquivo, chave string) adquirentes.Transacao {
	for _, t := range a.Transacoes {
		if t.Chave == chave {
			return t
		}
	}
	return adquirentes.Transacao{}
}
