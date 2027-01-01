package app_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// CON-69C: a janela aberta antes de outra gravação é recusada; gravar um plano não muda a versão dos custos.
func TestConsoleCustosETesteConferemAVersao(t *testing.T) {
	h := setupConsole(t)
	limpaCatalogo(t, h)
	dono := donoComDuasEtapas(t, h)
	t.Cleanup(func() { execSys(t, h, `DELETE FROM plataforma_config WHERE chave IN ('custos', 'teste_dias')`) })
	motivo := "ajuste de valores para o teste"
	versaoCustos := func() string {
		r := dono.do("GET", "/v1/plataforma/custos", nil)
		expect(t, r, 200)
		v, ok := r.M()["versao"].(string)
		if !ok {
			t.Fatalf("custos sem versão: %s", r.Body)
		}
		return v
	}
	salvar := func(versao string, cotacao float64) resp {
		return dono.do("PUT", "/v1/plataforma/custos", map[string]any{"motivo": motivo, "versao": versao,
			"config": map[string]any{"fixos": []any{}, "usd_brl": cotacao, "gb_brl": 0, "mensagem_brl": 0, "planos_brl": map[string]any{}}})
	}
	recusada := func(r resp) {
		t.Helper()
		if r.Status != http.StatusConflict || !strings.Contains(string(r.Body), "versao_desatualizada") {
			t.Fatalf("janela antiga: %d %s", r.Status, r.Body)
		}
	}

	aberta := versaoCustos()
	expect(t, dono.do("PUT", "/v1/plataforma/planos/rede", planoCorpo("Rede", motivo, 20, "100", nil)), 200)
	if versaoCustos() != aberta {
		t.Fatal("gravar um plano mudou a versão dos custos")
	}
	expect(t, salvar(aberta, 5.4), 200)
	recusada(salvar(aberta, 9))
	if got := dono.do("GET", "/v1/plataforma/custos", nil).M()["config"].(map[string]any)["usd_brl"]; got != 5.4 {
		t.Fatalf("a janela antiga gravou por cima: %v", got)
	}
	depois := versaoCustos()
	expect(t, dono.do("PUT", "/v1/plataforma/planos/rede", planoCorpo("Rede", motivo, 20, "120", nil)), 200)
	expect(t, salvar(depois, 5.6), 200)

	dias := func() (float64, string) {
		m := dono.do("GET", "/v1/plataforma/planos", nil).M()
		v, ok := m["teste_dias_versao"].(string)
		if !ok {
			t.Fatalf("dias de teste sem versão: %v", m["teste_dias"])
		}
		return m["teste_dias"].(float64), v
	}
	salvarDias := func(versao string, n int) resp {
		return dono.do("PUT", "/v1/plataforma/teste-dias", map[string]any{"dias": n, "versao": versao, "motivo": motivo})
	}
	_, lida := dias()
	expect(t, salvarDias(lida, 21), 200)
	recusada(salvarDias(lida, 45))
	if n, _ := dias(); n != 21 {
		t.Fatalf("a janela antiga gravou por cima: %v", n)
	}
}

// CON-69D: o pedido de plano não sobra quando a empresa é apagada.
func TestConsoleApagarEmpresaApagaOPedidoDePlano(t *testing.T) {
	h := setupConsole(t)
	id := uuid.New()
	execSys(t, h, `INSERT INTO tenants (id, nome, situacao, plano, teste_ate) VALUES ($1, 'Apagada', 'teste', 'essencial', now() + interval '14 days')`, id)
	execSys(t, h, `INSERT INTO plataforma_assinatura_pedidos (empresa_id, plano, ciclo, criado_em) VALUES ($1, 'essencial', 'mensal', now())`, id)
	execSys(t, h, `DELETE FROM tenants WHERE id = $1`, id)
	var sobra int
	if err := h.db.Sys.QueryRow(t.Context(), `SELECT count(*) FROM plataforma_assinatura_pedidos WHERE empresa_id = $1`, id).Scan(&sobra); err != nil || sobra != 0 {
		t.Fatalf("pedido órfão: %d %v", sobra, err)
	}
}

// CON-70D: o cadastro limita os códigos errados como a prévia.
func TestCuponsCadastroLimitaOsCodigosErrados(t *testing.T) {
	c := setupCupons(t)
	ligarEscolhaDePlano(t, c.h)
	c.cupom(map[string]any{"tipo": "teste_ampliado", "dias": 45, "codigo": "CERTO-45", "um_por_cnpj": false})
	cadastrar := func(cupom string) resp {
		return pedirCadastro(c.h, emailDePlano("limite"), "", map[string]any{"plano": "essencial", "ciclo": "mensal", "cupom": cupom})
	}
	for range 5 {
		expect(t, cadastrar("ERRADO"), 422)
	}
	expect(t, cadastrar("ERRADO"), 429)
	expect(t, cadastrar("CERTO-45"), 429)
	expect(t, cadastrar(""), 200) // sem cupom, o cadastro continua
}

// CON-70D: o teste mudado depois do cupom fica como está na retirada.
func TestCuponsRetirarSemRestaurarOTesteMudado(t *testing.T) {
	c := setupCupons(t)
	_, email := c.h.empresa("Teste Mudado")
	empresa := c.empresaDe(email)
	cupom := c.cupom(map[string]any{"tipo": "teste_ampliado", "dias": 30, "codigo": "MUDADO-30", "publico": "todas", "um_por_cnpj": false})
	expect(t, c.aplicar(cupom, empresa, ""), 200)
	execSys(t, c.h, `UPDATE tenants SET teste_ate = teste_ate + interval '3 days' WHERE id = $1`, empresa)
	antes := c.texto(`SELECT teste_ate::text FROM tenants WHERE id = $1`, empresa)
	if got := c.retirarUltimoUso(empresa, cupom); got["situacao_restaurada"] != false {
		t.Fatalf("retirada: %v", got)
	}
	if got := c.texto(`SELECT teste_ate::text FROM tenants WHERE id = $1`, empresa); got != antes {
		t.Fatalf("o período mudado à mão foi desfeito: %s, quero %s", got, antes)
	}
}
