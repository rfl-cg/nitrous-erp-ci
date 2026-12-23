package app_test

import (
	"context"
	"encoding/base64"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/sefaz"
)

// sefazAmbientes registra o ambiente de cada emissor criado e de cada nota enviada.
type sefazAmbientes struct {
	sefazFalsa
	aoAutorizar func()
	notasProd   atomic.Int32
}

func (f *sefazAmbientes) Autorizar(ctx context.Context, n fiscal.Nota) (fiscal.Retorno, error) {
	if n.Ambiente != fiscal.Homologacao {
		f.notasProd.Add(1)
	}
	if f.aoAutorizar != nil {
		f.aoAutorizar()
	}
	return f.sefazFalsa.Autorizar(ctx, n)
}

func cenarioHomologacaoFalsa(t *testing.T, nome string, f *sefazAmbientes, prod *atomic.Int32) (*harness, *client, map[string]any) {
	t.Helper()
	h := setup(t)
	c := empresaHomologacao(t, h, nome)
	montarFiscal(t, c)
	senha := "senha-teste-homologacao"
	expect(t, c.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": base64.StdEncoding.EncodeToString(certificadoA1(t, cnpjLoja, senha)), "senha": senha}), 200)
	h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Mail: h.app.Mail, AppURL: "https://erp.nitrous.test", Fabrica: func(sc sefaz.Config) (fiscal.Emissor, error) {
		if sc.Ambiente != fiscal.Homologacao {
			prod.Add(1)
		}
		return f, nil
	}})
	cfg := configBody(map[string]any{"uf": "BA", "cidade": "Salvador", "codigo_municipio": "2927408", "crt": 1, "csc": "12345678901234567890123456789012"})
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
	return h, c, cfg
}

// Revisão X-08a: a loja vai para Produção enquanto a NF-e de teste está em voo.
func TestRevisaoHomologacaoTrocaParaProducaoNoMeio(t *testing.T) {
	var prod atomic.Int32
	f := &sefazAmbientes{}
	h, c, _ := cenarioHomologacaoFalsa(t, "Homologacao troca", f, &prod)
	var uma sync.Once
	f.aoAutorizar = func() {
		uma.Do(func() {
			if _, e := h.db.Sys.Exec(context.Background(), `UPDATE fiscal_lojas SET nfe_ambiente=1, nfce_ambiente=1`); e != nil {
				t.Error(e)
			}
		})
	}
	r := c.do("POST", "/v1/fiscal/homologacao", nil)
	expect(t, r, 200)
	var out notas.RoteiroHomologacao
	r.JSON(&out)
	if out.Status != "erro" || out.Passos[3].Status != "erro" {
		t.Fatalf("seguiu em produção: %s", r.Body)
	}
	if prod.Load() != 0 || f.notasProd.Load() != 0 || f.cancelar.Load() != 0 || f.carta.Load() != 0 || f.inutilizar.Load() != 0 {
		t.Fatalf("emissor de produção: emissores=%d notas=%d canc=%d cce=%d inut=%d", prod.Load(), f.notasProd.Load(), f.cancelar.Load(), f.carta.Load(), f.inutilizar.Load())
	}
}

// Revisão X-08a: duas execuções simultâneas na mesma loja.
func TestRevisaoHomologacaoConcorrente(t *testing.T) {
	var prod atomic.Int32
	f := &sefazAmbientes{}
	f.segura = make(chan struct{})
	_, c, _ := cenarioHomologacaoFalsa(t, "Homologacao concorrente", f, &prod)
	codigos := make(chan int, 2)
	for range 2 {
		go func() { codigos <- c.do("POST", "/v1/fiscal/homologacao", nil).Status }()
	}
	// A segunda requisição precisa ser recusada enquanto a primeira segura a NF-e.
	var primeiro int
	select {
	case primeiro = <-codigos:
	case <-time.After(60 * time.Second):
		t.Fatal("nenhuma requisição terminou")
	}
	close(f.segura)
	segundo := <-codigos
	if primeiro != 409 || segundo != 200 {
		t.Fatalf("códigos: %d %d", primeiro, segundo)
	}
	if f.autorizar.Load() != 2 { // NF-e + NFC-e de UMA execução
		t.Fatalf("autorizações: %d", f.autorizar.Load())
	}
}

// Revisão X-08a: depois do roteiro a loja vai para Produção na mesma série.
// A SEFAZ separa a base de homologação da de produção: os números usados no
// ensaio nunca existiram em produção. X-58: a Bahia deixou de receber a inutilização (Ajuste SINIEF 38/2026 e 40/2026, desde 11/11/2026),
// então a API recusa a faixa com a orientação do relatório de números pulados; o contador de Produção continua separado.
func TestRevisaoHomologacaoNumeracaoAoIrParaProducao(t *testing.T) {
	_, c, cfg := prepararHomologacao(t, "Homologacao numeracao", 1)
	r := c.do("POST", "/v1/fiscal/homologacao", nil)
	expect(t, r, 200)
	var out notas.RoteiroHomologacao
	r.JSON(&out)
	ini, fim := out.Passos[2].Numero, out.Passos[2].Numero
	t.Logf("NF-e de ensaio: %d..%d; NFC-e: %d", ini, fim, out.Passos[6].Numero)
	for _, m := range []string{"nfe", "nfce"} {
		cfg[m].(map[string]any)["ambiente"] = 1
	}
	// O contador "continuando de onde o sistema anterior parou" (PRODUCAO.md §11).
	cfg["nfe"].(map[string]any)["ultimo"] = ini - 1
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
	// O contador de Produção é separado do de homologação: guarda o que o contador informou, não o do ensaio.
	var salva struct {
		NFe struct {
			Ambiente int   `json:"ambiente"`
			Ultimo   int64 `json:"ultimo"`
		} `json:"nfe"`
	}
	rc := c.do("GET", "/v1/fiscal/config", nil)
	expect(t, rc, 200)
	rc.JSON(&salva)
	if salva.NFe.Ambiente != 1 || salva.NFe.Ultimo != ini-1 {
		t.Errorf("contador de Produção deveria ser %d, veio ambiente %d último %d", ini-1, salva.NFe.Ambiente, salva.NFe.Ultimo)
	}
	r = c.do("POST", "/v1/fiscal/nfe/inutilizar", map[string]any{"serie": 1, "inicial": ini, "final": fim, "justificativa": "Numeros usados apenas em homologacao"})
	t.Logf("inutilizar em produção a faixa do ensaio: %d %s", r.Status, r.Body)
	if r.Status != 422 || !strings.Contains(string(r.Body), "Ajuste SINIEF 38/2026 e 40/2026") {
		t.Errorf("a Bahia não aceita mais inutilizar (%d..%d): %d %s", ini, fim, r.Status, r.Body)
	}
}
