package app_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"nitrous/api/internal/fiscal/notas"
)

func prepararHomologacao(t *testing.T, nome string, crt int) (*harness, *client, map[string]any) {
	t.Helper()
	h := setup(t)
	c := empresaHomologacao(t, h, nome)
	montarFiscal(t, c)
	senha := "senha-teste-homologacao"
	expect(t, c.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": base64.StdEncoding.EncodeToString(certificadoA1(t, cnpjLoja, senha)), "senha": senha}), 200)
	h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Simulado: true, Mail: h.app.Mail, AppURL: "https://erp.nitrous.test"})
	cfg := configBody(map[string]any{"uf": "BA", "cidade": "Salvador", "codigo_municipio": "2927408", "crt": crt, "csc_homologacao": cscAdocao, "csc_producao": "98765432109876543210987654321098"})
	cfg["nfce"].(map[string]any)["id_token_producao"] = "000002"
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
	return h, c, cfg
}

func empresaHomologacao(t *testing.T, h *harness, nome string) *client {
	t.Helper()
	r := h.anon().do("POST", "/v1/auth/cadastro?modo=token", map[string]any{"empresa": nome, "nome": "Admin homologação", "email": fmt.Sprintf("homologacao%d@nitrous.test", seq.Add(1)), "senha": "senha-forte-123"})
	expect(t, r, 200)
	return &client{h: h, token: r.M()["access_token"].(string)}
}

func TestFiscalHomologacaoRoteiroCompleto(t *testing.T) {
	for _, crt := range []int{1, 3} {
		t.Run(string(rune('0'+crt)), func(t *testing.T) {
			_, c, _ := prepararHomologacao(t, "Roteiro completo", crt)
			r := c.do("POST", "/v1/fiscal/homologacao/pre-checagem", nil)
			expect(t, r, 200)
			var ch notas.ChecagemHomologacao
			r.JSON(&ch)
			if !ch.Pronto || len(ch.Servicos) != 2 {
				t.Fatalf("pré-checagem: %s", r.Body)
			}
			r = c.do("POST", "/v1/fiscal/homologacao", nil)
			expect(t, r, 200)
			var out notas.RoteiroHomologacao
			r.JSON(&out)
			if out.Status != "concluido" || !out.Simulado || len(out.Passos) != 9 {
				t.Fatalf("roteiro: %s", r.Body)
			}
			for i, p := range out.Passos {
				if p.Status != "concluido" || p.CStat == nil || p.Hora == nil || p.Motivo == "" {
					t.Fatalf("passo %d: %+v", i, p)
				}
			}
			if *out.Passos[3].CStat != 100 || out.Passos[3].Protocolo == "" || out.Passos[8].Nome != "Consultar distribuição DF-e" {
				t.Fatalf("consulta de protocolo/distribuição: %+v", out)
			}
			for _, i := range []int{5, 7} {
				p := out.Passos[i]
				if p.CStat == nil || *p.CStat != 135 || !strings.HasPrefix(p.Protocolo, "SIMULADO-C") {
					t.Fatalf("resultado do cancelamento: %+v", p)
				}
				base := "/v1/fiscal/nfe/"
				if p.Modelo == 65 {
					base = "/v1/fiscal/nfce/"
				}
				n := c.do("GET", base+p.NotaID.String(), nil)
				expect(t, n, 200)
				if n.M()["status"] != "cancelada" || !strings.Contains(string(n.Body), "TESTE DO ROTEIRO") {
					t.Fatalf("nota: %s", n.Body)
				}
			}
			r = c.do("GET", "/v1/fiscal/homologacao", nil)
			expect(t, r, 200)
			var estado notas.EstadoHomologacao
			r.JSON(&estado)
			if estado.Ultimo == nil || estado.Ultimo.ID != out.ID {
				t.Fatalf("resultado não persistido: %s", r.Body)
			}
			// Repetir usa novos números. Distribuição conserva o próprio cursor/cooldown.
			r = c.do("POST", "/v1/fiscal/homologacao", nil)
			expect(t, r, 200)
			var repetido notas.RoteiroHomologacao
			r.JSON(&repetido)
			if repetido.Passos[2].Numero <= out.Passos[2].Numero || repetido.Passos[6].Numero <= out.Passos[6].Numero {
				t.Fatalf("numeração reutilizada: %s", r.Body)
			}
		})
	}
}

func TestFiscalHomologacaoBahiaEmiteComSaltoSemInutilizar(t *testing.T) {
	h, c, cfg := prepararHomologacao(t, "Homologacao com salto", 1)
	cfg["nfe"].(map[string]any)["ultimo"] = 10
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)

	r := c.do("POST", "/v1/fiscal/homologacao", nil)
	expect(t, r, 200)
	var out notas.RoteiroHomologacao
	r.JSON(&out)
	if out.Status != "concluido" || len(out.Passos) != 9 || out.Passos[2].Numero != 11 {
		t.Fatalf("roteiro com salto: %s", r.Body)
	}
	var total int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM fiscal_inutilizacoes`).Scan(&total); err != nil || total != 0 {
		t.Fatalf("inutilizações no roteiro com salto: %d (%v)", total, err)
	}
}

func TestFiscalHomologacaoRecusaProducao(t *testing.T) {
	h, c, cfg := prepararHomologacao(t, "Homologacao produção", 1)
	for _, modelo := range []string{"nfe", "nfce"} {
		cfg[modelo].(map[string]any)["ambiente"] = 1
		expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
		r := c.do("POST", "/v1/fiscal/homologacao", nil)
		expect(t, r, 409)
		if !strings.Contains(string(r.Body), "tpAmb=2") {
			t.Fatal(string(r.Body))
		}
		cfg[modelo].(map[string]any)["ambiente"] = 2
	}
	var n int
	if e := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM fiscal_homologacoes`).Scan(&n); e != nil || n != 0 {
		t.Fatalf("produção criou execução: %d %v", n, e)
	}
}

func TestFiscalHomologacaoParaNoPrimeiroErro(t *testing.T) {
	_, c, cfg := prepararHomologacao(t, "Homologacao rejeicao", 1)
	cfg["razao_social"] = "SIMULAR REJEICAO HOMOLOGACAO"
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
	r := c.do("POST", "/v1/fiscal/homologacao", nil)
	expect(t, r, 200)
	var out notas.RoteiroHomologacao
	r.JSON(&out)
	if out.Status != "erro" || out.Passos[2].Status != "erro" || out.Passos[2].CStat == nil || *out.Passos[2].CStat != 778 {
		t.Fatalf("rejeição: %s", r.Body)
	}
	for _, p := range out.Passos[3:] {
		if p.Status != "aguardando" || p.Hora != nil {
			t.Fatalf("executou depois do erro: %+v", p)
		}
	}
	if !strings.Contains(out.Passos[2].Motivo, "Rejeição simulada") {
		t.Fatal(out.Passos[2])
	}
}

func TestFiscalHomologacaoPreChecagemSemCertificado(t *testing.T) {
	h := setup(t)
	c := empresaHomologacao(t, h, "Homologacao incompleta")
	r := c.do("POST", "/v1/fiscal/homologacao/pre-checagem", nil)
	expect(t, r, 200)
	var out notas.ChecagemHomologacao
	r.JSON(&out)
	if out.Pronto || len(out.Pendencias) < 5 || len(out.Servicos) != 0 {
		t.Fatalf("pré-checagem: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/homologacao", nil), 422)
}

func TestIsolamentoFiscalHomologacao(t *testing.T) {
	h, a, _ := prepararHomologacao(t, "Homologacao A", 1)
	expect(t, a.do("POST", "/v1/fiscal/homologacao", nil), 200)
	b := empresaHomologacao(t, h, "Homologacao B")
	r := b.do("GET", "/v1/fiscal/homologacao", nil)
	expect(t, r, 200)
	if r.M()["ultimo"] != nil {
		t.Fatalf("B viu A: %s", r.Body)
	}
	var tenantA, tenantB string
	ctx := context.Background()
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome='Homologacao A'`).Scan(&tenantA)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome='Homologacao B'`).Scan(&tenantB)
	for _, tenant := range []string{tenantA, tenantB, ""} {
		tx, e := h.db.App.Begin(ctx)
		if e != nil {
			t.Fatal(e)
		}
		if tenant != "" {
			_, e = tx.Exec(ctx, `SELECT set_config('app.tenant_id',$1,true)`, tenant)
			if e != nil {
				t.Fatal(e)
			}
		}
		for _, tabela := range []string{"fiscal_homologacoes"} {
			var n int
			e = tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n)
			if e != nil || (tenant == tenantA && n != 1) || (tenant != tenantA && n != 0) {
				t.Fatalf("RLS %s %s: %d %v", tabela, tenant, n, e)
			}
		}
		tx.Rollback(ctx)
	}
}

func TestMCPFiscalHomologacao(t *testing.T) {
	h, c, _ := prepararHomologacao(t, "Homologacao MCP", 1)
	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"}) // P-01b: o padrão fiscal é bloquear; aqui a empresa libera para testar a ferramenta
	for _, escrita := range []bool{false, true} {
		escopos := []string{"mcp:read"}
		if escrita {
			escopos = append(escopos, "mcp:write")
		}
		r := c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Homologação", "escopos": escopos})
		expect(t, r, 201)
		sess, e := mcpSession(t, h, r.M()["chave"].(string))
		if e != nil {
			t.Fatal(e)
		}
		res, e := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "rodar_homologacao", Arguments: map[string]any{}})
		if e != nil || res == nil {
			t.Fatalf("MCP: %v", e)
		}
		if !escrita && !res.IsError {
			t.Fatal("chave de leitura executou roteiro")
		}
		if escrita {
			b, _ := json.Marshal(res)
			if res.IsError || !strings.Contains(string(b), `concluido`) {
				t.Fatalf("MCP: %s", b)
			}
		}
		sess.Close()
	}
}

// A ferramenta MCP da numeração de produção grava pelo mesmo service da tela.
func TestMCPNumeracaoDeProducao(t *testing.T) {
	h, c, _ := prepararHomologacao(t, "Numeracao MCP", 1)
	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"})
	r := c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Numeração", "escopos": []string{"mcp:read", "mcp:write"}})
	expect(t, r, 201)
	sess, e := mcpSession(t, h, r.M()["chave"].(string))
	if e != nil {
		t.Fatal(e)
	}
	defer sess.Close()
	res, e := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "salvar_numeracao_producao", Arguments: map[string]any{"nfe": map[string]any{"proximo": 250}}})
	if e != nil || res == nil || res.IsError {
		t.Fatalf("MCP: %v %s", e, textoMCP(res))
	}
	r = c.do("GET", "/v1/fiscal/config", nil)
	expect(t, r, 200)
	if n := r.M()["numeracao"].(map[string]any)["nfe_producao"]; n != float64(249) {
		t.Fatalf("último de produção: %v", n)
	}
}

func TestFiscalHomologacaoConfereRaizEValidadeA1(t *testing.T) {
	h, c, cfg := prepararHomologacao(t, "Homologacao certificado", 1)
	cfg["cnpj"] = "11222333000262" // filial válida, mesma raiz do A1 da matriz
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
	senha := "senha-teste-raiz"
	expect(t, c.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": base64.StdEncoding.EncodeToString(certificadoA1(t, cnpjLoja, senha)), "senha": senha}), 200)
	r := c.do("POST", "/v1/fiscal/homologacao/pre-checagem", nil)
	expect(t, r, 200)
	if r.M()["pronto"] != true {
		t.Fatalf("A1 da matriz recusado na filial: %s", r.Body)
	}
	cfg["cnpj"] = "11444777000161"
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
	r = c.do("POST", "/v1/fiscal/homologacao/pre-checagem", nil)
	expect(t, r, 200)
	if r.M()["pronto"] != false || !strings.Contains(string(r.Body), "mesma raiz") {
		t.Fatalf("raiz diferente aceita: %s", r.Body)
	}
	cfg["cnpj"] = cnpjLoja
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
	if _, e := h.db.Sys.Exec(context.Background(), `UPDATE fiscal_certificados SET valido_ate=now()-interval '1 day'`); e != nil {
		t.Fatal(e)
	}
	r = c.do("POST", "/v1/fiscal/homologacao/pre-checagem", nil)
	expect(t, r, 200)
	if r.M()["pronto"] != false || !strings.Contains(string(r.Body), "dentro da validade") {
		t.Fatalf("vencido aceito: %s", r.Body)
	}
}

func TestFiscalHomologacaoReservaDuplicadaEInterrompida(t *testing.T) {
	h, c, _ := prepararHomologacao(t, "Homologacao reserva", 1)
	r := c.do("POST", "/v1/fiscal/homologacao", nil)
	expect(t, r, 200)
	var out notas.RoteiroHomologacao
	r.JSON(&out)
	// Simula processo caído depois de persistir o início de um passo.
	out.Status = "executando"
	out.Passos[3].Status = "executando"
	b, _ := json.Marshal(out)
	ctx := context.Background()
	if _, e := h.db.Sys.Exec(ctx, `UPDATE fiscal_homologacoes SET status='executando',resultado=$2 WHERE id=$1`, out.ID, b); e != nil {
		t.Fatal(e)
	}
	expect(t, c.do("POST", "/v1/fiscal/homologacao", nil), 409)
	if _, e := h.db.Sys.Exec(ctx, `UPDATE fiscal_homologacoes SET updated_at=now()-interval '31 minutes' WHERE id=$1`, out.ID); e != nil {
		t.Fatal(e)
	}
	r = c.do("GET", "/v1/fiscal/homologacao", nil)
	expect(t, r, 200)
	var estado notas.EstadoHomologacao
	r.JSON(&estado)
	if estado.Ultimo.Status != "erro" || estado.Ultimo.Passos[3].Status != "erro" {
		t.Fatalf("queda não indicada: %s", r.Body)
	}
	r = c.do("POST", "/v1/fiscal/homologacao", nil)
	expect(t, r, 200)
	var novo notas.RoteiroHomologacao
	r.JSON(&novo)
	if novo.ID == out.ID || novo.Passos[2].Numero <= out.Passos[2].Numero {
		t.Fatalf("repetiu execução antiga: %s", r.Body)
	}
	var n int
	if e := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM fiscal_homologacoes`).Scan(&n); e != nil || n != 2 {
		t.Fatalf("histórico perdido: %d %v", n, e)
	}
}

func TestFiscalHomologacaoCNPJDestinatarioDeEnsaio(t *testing.T) {
	_, c, _ := prepararHomologacao(t, "Homologação destinatário", 1)
	const rota = "/v1/fiscal/homologacao"
	invalido := c.do("POST", rota, map[string]string{"cnpj_destinatario": "11.222.333/0001-00"})
	expect(t, invalido, 422)
	expect(t, c.do("POST", rota, map[string]string{"cpf_destinatario": "111.111.111-11"}), 422)
	expect(t, c.do("POST", rota, map[string]string{"cpf_destinatario": "123.456.789-09ABC"}), 422)
	expect(t, c.do("POST", rota, map[string]string{"cpf_destinatario": "123.456.789-09", "cnpj_destinatario": "12ABC34501DE35"}), 422)
	for _, caso := range []struct {
		body      any
		documento string
	}{
		{map[string]string{"cnpj_destinatario": "11.222.333/0002-62"}, "11222333000262"},
		{nil, "12ABC34501DE35"},
		{map[string]string{"cpf_destinatario": "123.456.789-09"}, "12345678909"},
	} {
		r := c.do("POST", rota, caso.body)
		expect(t, r, 200)
		var out notas.RoteiroHomologacao
		r.JSON(&out)
		if len(out.Passos) != 9 || out.Passos[2].Status != "concluido" || out.Passos[6].Status != "concluido" {
			t.Fatalf("roteiro: %s", r.Body)
		}
		for base, passo := range map[string]int{"nfe": 2, "nfce": 6} {
			n := c.do("GET", "/v1/fiscal/"+base+"/"+out.Passos[passo].NotaID.String(), nil)
			expect(t, n, 200)
			var nota notas.NotaFiscal
			n.JSON(&nota)
			if d := nota.Destinatario; d == nil || d.Documento != caso.documento || d.IndicadorIE != 9 {
				t.Fatalf("destinatário %s: %+v, esperado documento %s e indicador 9", base, d, caso.documento)
			}
		}
	}
}

// X-08: a loja que ainda não gerou o CSC homologa só a NF-e, sem emitir NFC-e.
func TestFiscalHomologacaoSomenteNFeSemCSC(t *testing.T) {
	h := setup(t)
	c := empresaHomologacao(t, h, "Homologacao somente NF-e")
	montarFiscal(t, c)
	senha := "senha-teste-homologacao"
	expect(t, c.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": base64.StdEncoding.EncodeToString(certificadoA1(t, cnpjLoja, senha)), "senha": senha}), 200)
	h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Simulado: true, Mail: h.app.Mail, AppURL: "https://erp.nitrous.test"})
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"uf": "BA", "cidade": "Salvador", "codigo_municipio": "2927408"})), 200)

	// Sem a opção, a falta do CSC continua barrando o roteiro completo.
	r := c.do("POST", "/v1/fiscal/homologacao", nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "CSC") {
		t.Fatalf("pendência do CSC: %s", r.Body)
	}
	r = c.do("POST", "/v1/fiscal/homologacao", map[string]any{"somente_nfe": true})
	expect(t, r, 200)
	var out notas.RoteiroHomologacao
	r.JSON(&out)
	nomes := []string{}
	for _, p := range out.Passos {
		nomes = append(nomes, p.Nome)
		if p.Status != "concluido" || p.Modelo == 65 {
			t.Fatalf("passo %+v", p)
		}
	}
	if out.Status != "concluido" || strings.Join(nomes, "|") != "Status do serviço NF-e|Emitir NF-e de teste|Consultar protocolo NF-e|Carta de correção NF-e|Cancelar NF-e|Consultar distribuição DF-e" {
		t.Fatalf("roteiro somente NF-e: %s", r.Body)
	}
	if *out.Passos[2].CStat != 100 || *out.Passos[4].CStat != 135 {
		t.Fatalf("consulta/cancelamento: %s", r.Body)
	}
	lista := c.do("GET", "/v1/fiscal/nfce", nil)
	expect(t, lista, 200)
	if strings.Contains(string(lista.Body), "TESTE DO ROTEIRO") {
		t.Fatalf("NFC-e emitida no roteiro somente NF-e: %s", lista.Body)
	}
}
