package app_test

// CD-32, CD-10 e SAAS-08: assinaturas, receita, resultado dos cupons e simulação de preço no console.

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// contrato grava uma assinatura direto na base, para os números terem valores conhecidos.
func contrato(t *testing.T, h *harness, empresa uuid.UUID, plano, ciclo string, valor int, estado, contratada string, pagoAte any) {
	t.Helper()
	execSys(t, h, `INSERT INTO plataforma_assinaturas (empresa_id, ciclo, plano, valor, estado, contratada_em, pago_ate)
		VALUES ($1, $2, $3, $4, $5, $6::timestamptz, $7::date)`, empresa, ciclo, plano, valor, estado, contratada+" 12:00:00+00", pagoAte)
	execSys(t, h, `UPDATE tenants SET plano = $2, situacao = $3, cobranca_status = 'em_dia' WHERE id = $1`, empresa, plano, map[bool]string{true: "ativa", false: "teste"}[estado == "ativa"])
}

func faturaGravada(t *testing.T, h *harness, empresa uuid.UUID, competencia, fim string, valor int, vencimento, estado string, pagoEm any) {
	t.Helper()
	execSys(t, h, `INSERT INTO plataforma_faturas (id, empresa_id, tipo, competencia, periodo_fim, descricao, valor_cheio, valor, vencimento, estado, pago_em)
		VALUES (gen_random_uuid(), $1, 'mensalidade', $2::date, $3::date, 'Mensalidade', $4, $4, $5::date, $6, $7::timestamptz)`,
		empresa, competencia, fim, valor, vencimento, estado, pagoEm)
}

func confere(t *testing.T, o map[string]any, esperado map[string]string) {
	t.Helper()
	for campo, v := range esperado {
		if got := fmt.Sprint(o[campo]); got != v {
			t.Errorf("%s: esperava %s, veio %s", campo, v, got)
		}
	}
}

func TestPlataformaReceitaEAssinaturasComCenarioFixo(t *testing.T) {
	x := setupCobranca(t, consoleCfg)
	h := x.h
	execSys(t, h, `TRUNCATE plataforma_auditoria, plataforma_sessoes, plataforma_cupom_usos, plataforma_cupons`)
	t.Cleanup(func() { execSys(t, h, `TRUNCATE plataforma_cupom_usos, plataforma_cupons`) })
	// relógio no passado: a sessão do console (hora real) continua válida
	x.agora.Store(time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC).Unix())
	dono := donoComDuasEtapas(t, h)
	execSys(t, h, `UPDATE tenants SET plano = 'pro' WHERE id = (SELECT tenant_id FROM users WHERE email = $1)`, emailDono)

	a := x.tenant
	_, b, _ := x.empresa("Loja Anual")
	_, c, _ := x.empresa("Loja Atrasada")
	_, d, _ := x.empresa("Loja Cancelada")
	_, e, _ := x.empresa("Loja Isenta")
	contrato(t, h, a, "essencial", "mensal", 100, "ativa", "2025-12-01", "2026-03-31")
	execSys(t, h, `UPDATE plataforma_assinaturas SET cancela_no_fim = true WHERE empresa_id = $1`, a)
	contrato(t, h, b, "essencial", "anual", 1200, "ativa", "2026-03-05", "2027-03-04")
	contrato(t, h, c, "pro", "mensal", 300, "ativa", "2026-01-10", "2026-02-28")
	contrato(t, h, d, "essencial", "mensal", 100, "cancelada", "2025-12-01", "2026-03-10")
	execSys(t, h, `UPDATE plataforma_assinaturas SET cancelada_em = '2026-03-02 12:00:00+00' WHERE empresa_id = $1`, d)
	contrato(t, h, e, "essencial", "mensal", 100, "ativa", "2025-12-01", nil)
	execSys(t, h, `UPDATE tenants SET cobranca_status = 'nenhuma' WHERE id = $1`, e)

	faturaGravada(t, h, a, "2026-02-01", "2026-02-28", 100, "2026-02-02", "paga", "2026-02-02 12:00:00+00")
	faturaGravada(t, h, a, "2026-03-01", "2026-03-31", 100, "2026-03-02", "paga", "2026-03-02 12:00:00+00")
	faturaGravada(t, h, b, "2026-03-05", "2027-03-04", 1200, "2026-03-05", "paga", "2026-03-05 12:00:00+00")
	faturaGravada(t, h, c, "2026-02-01", "2026-02-28", 300, "2026-02-02", "paga", "2026-02-02 12:00:00+00")
	faturaGravada(t, h, c, "2026-03-01", "2026-03-31", 300, "2026-03-05", "vencida", nil)

	r := dono.do("GET", "/v1/plataforma/receita", nil)
	expect(t, r, 200)
	m := r.M()
	confere(t, m, map[string]string{"mes": "2026-03", "tem_dados": "true", "recorrente": "500.00", "recorrente_mes_anterior": "400.00", "pagantes": "3",
		"valor_medio": "166.67", "recebido_mes": "1300.00", "mensalidades_pagas": "2", "mensalidades": "3", "em_atraso": "300.00",
		"empresas_em_atraso": "1", "cancelamentos": "1", "cancelamento_pct": "33.3"})
	serie := m["serie"].([]any)
	if len(serie) != 8 {
		t.Fatalf("série: %v", serie)
	}
	confere(t, serie[7].(map[string]any), map[string]string{"mes": "2026-03", "existentes": "400.00", "novos": "100.00"})
	confere(t, serie[6].(map[string]any), map[string]string{"mes": "2026-02", "existentes": "0.00", "novos": "400.00"})
	previsao := m["previsao"].([]any)
	if len(previsao) != 3 {
		t.Fatalf("previsão: %v", previsao)
	}
	confere(t, previsao[0].(map[string]any), map[string]string{"mes": "2026-04", "valor": "400.00"})

	r = dono.do("GET", "/v1/plataforma/assinaturas?filtro=atraso", nil)
	expect(t, r, 200)
	itens := r.M()["items"].([]any)
	if len(itens) != 1 {
		t.Fatalf("em atraso: %s", r.Body)
	}
	confere(t, itens[0].(map[string]any), map[string]string{"empresa": "Loja Atrasada", "dias_atraso": "10", "valor": "300.00", "estado": "vencida", "vencimento": "2026-03-05"})
	r = dono.do("GET", "/v1/plataforma/assinaturas?q=anual", nil)
	expect(t, r, 200)
	confere(t, r.M(), map[string]string{"total": "1"})
	r = dono.do("GET", "/v1/plataforma/assinaturas?per_page=2&page=3", nil)
	expect(t, r, 200)
	if n := len(r.M()["items"].([]any)); n != 1 || fmt.Sprint(r.M()["total"]) != "5" {
		t.Fatalf("página: %s", r.Body)
	}
	r = dono.do("GET", "/v1/plataforma/assinaturas/"+e.String(), nil)
	expect(t, r, 200)
	confere(t, r.M(), map[string]string{"isenta": "true", "valor": "100.00"})
	expect(t, dono.do("GET", "/v1/plataforma/assinaturas/"+uuid.NewString(), nil), 404)

	// SAAS-08: cupom já encerrado, com desconto na fatura do mês
	cupom := uuid.New()
	execSys(t, h, `INSERT INTO plataforma_cupons (id, codigo, tipo, percentual, parceiro) VALUES ($1, 'PARCEIRO10', 'percentual', 10, 'Contador Exemplo')`, cupom)
	execSys(t, h, `INSERT INTO plataforma_cupom_usos (id, cupom_id, empresa_id, unico, acumulavel, origem, beneficio, em, inicio, fim)
		VALUES (gen_random_uuid(), $1, $2, true, false, 'console', '{"tipo":"percentual","percentual":"10"}', '2026-02-01 12:00:00+00', '2026-02-01', '2026-02-28')`, cupom, a)
	execSys(t, h, `UPDATE plataforma_faturas SET desconto = 10, cupom_id = gen_random_uuid() WHERE empresa_id = $1 AND competencia = '2026-03-01'`, a)
	r = dono.do("GET", "/v1/plataforma/cupons/resultado", nil)
	expect(t, r, 200)
	m = r.M()
	confere(t, m, map[string]string{"desconto_mes": "10.00", "beneficios_encerrados": "1", "contratou_depois": "1"})
	confere(t, m["por_cupom"].([]any)[0].(map[string]any), map[string]string{"nome": "PARCEIRO10", "empresas": "1", "receita": "200.00"})
	confere(t, m["por_parceiro"].([]any)[0].(map[string]any), map[string]string{"nome": "Contador Exemplo", "receita": "200.00"})

	// SAAS-08: simulação; a anual sem preço anual novo fica pelo contratado, e nada é gravado
	r = dono.do("POST", "/v1/plataforma/planos/simular", map[string]any{"plano": "essencial", "preco_mensal": "120"})
	expect(t, r, 200)
	confere(t, r.M(), map[string]string{"assinaturas": "2", "receita_atual": "200.00", "receita_com_preco_novo": "220.00",
		"sem_assinatura": "1", "potencial_atual": "100.00", "potencial_novo": "120.00"})
	if p := x.texto(`SELECT preco_mensal::text FROM plataforma_planos WHERE codigo = 'essencial'`); p != "100.00" && p != "100" {
		t.Fatalf("a simulação gravou o preço: %s", p)
	}
	expect(t, dono.do("POST", "/v1/plataforma/planos/simular", map[string]any{"plano": "essencial"}), 422)
	expect(t, dono.do("POST", "/v1/plataforma/planos/simular", map[string]any{"plano": "essencial", "preco_mensal": "-1"}), 422)

	// SAAS-08: do plano ao pagamento
	r = dono.do("GET", "/v1/plataforma/funil?dias=90", nil)
	expect(t, r, 200)
	if l := r.M()["cobranca"].([]any); len(l) != 4 {
		t.Fatalf("funil da cobrança: %s", r.Body)
	}
}

func TestPlataformaAssinaturasAcoesExigemMotivoCodigoEAuditoria(t *testing.T) {
	x := setupCobranca(t, consoleCfg)
	h := x.h
	execSys(t, h, `TRUNCATE plataforma_auditoria, plataforma_sessoes`)
	x.agora.Store(time.Now().Unix())
	execSys(t, h, `UPDATE tenants SET teste_ate = now() - interval '2 days' WHERE id = $1`, x.tenant)
	dono := cadastroComEmail(t, h, "Empresa do Dono", emailDono)
	segredo, _ := ligarDuasEtapas(t, h, dono)
	o := x.contratar()
	if o.FaturaAberta == nil {
		t.Fatalf("sem fatura: %+v", o)
	}
	empresa := x.tenant.String()
	base := "/v1/plataforma/assinaturas/" + empresa
	venc := time.Now().AddDate(0, 0, 10).Format("2006-01-02")

	prova := func(mais map[string]any) map[string]any {
		m := map[string]any{"motivo": "ação conferida no teste", "codigo_autenticador": codigoNovo(t, h, segredo)}
		for k, v := range mais {
			m[k] = v
		}
		return m
	}
	auditadas := func(acao string) string {
		return x.texto(`SELECT count(*)::text FROM plataforma_auditoria WHERE acao = $1`, acao)
	}
	avulsa := map[string]any{"empresa": empresa, "valor": "50.00", "vencimento": venc, "descricao": "Implantação assistida"}

	// motivo curto e código errado: nada é criado
	r := dono.do("POST", "/v1/plataforma/faturas", prova(map[string]any{"empresa": empresa, "valor": "50.00", "vencimento": venc, "descricao": "Implantação", "motivo": "curto"}))
	expect(t, r, 422)
	r = dono.do("POST", "/v1/plataforma/faturas", prova(map[string]any{"empresa": empresa, "valor": "50.00", "vencimento": venc, "descricao": "Implantação", "codigo_autenticador": "000000"}))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "codigo_autenticador") {
		t.Fatalf("o erro aponta o campo: %s", r.Body)
	}
	if n := x.texto(`SELECT count(*)::text FROM plataforma_faturas WHERE tipo = 'avulsa'`); n != "0" || auditadas("cobranca.avulsa") != "0" {
		t.Fatalf("recusada não grava: %s", n)
	}
	comum, _ := h.empresa("Loja Sem Console")
	expect(t, comum.do("POST", "/v1/plataforma/faturas", prova(avulsa)), 404)
	expect(t, comum.do("GET", base, nil), 404)

	r = dono.do("POST", "/v1/plataforma/faturas", prova(avulsa))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if auditadas("cobranca.avulsa") != "1" {
		t.Fatal("avulsa sem auditoria")
	}
	expect(t, dono.do("POST", "/v1/plataforma/faturas/"+id+"/reenviar", prova(nil)), 200)
	r = dono.do("POST", "/v1/plataforma/faturas/"+id+"/cancelar", prova(nil))
	expect(t, r, 200)
	confere(t, r.M(), map[string]string{"estado": "cancelada"})

	r = dono.do("POST", base+"/desconto", prova(map[string]any{"percentual": "10"}))
	expect(t, r, 200)
	confere(t, r.M(), map[string]string{"desconto_percentual": "10"})
	expect(t, dono.do("POST", base+"/conferir", prova(nil)), 200)

	fatura := o.FaturaAberta.ID
	x.pagar(x.texto(`SELECT pagamento_externo FROM plataforma_faturas WHERE id = $1`, fatura))
	expect(t, dono.do("POST", "/v1/plataforma/faturas/"+fatura+"/estornar", prova(nil)), 200)

	r = dono.do("PUT", "/v1/plataforma/cobranca/regua", prova(map[string]any{"aviso_antes_dias": 2, "aviso_depois_dias": 4, "restringir_dias": 20}))
	expect(t, r, 200)
	confere(t, r.M()["regua"].(map[string]any), map[string]string{"restringir_dias": "20"})
	expect(t, dono.do("PUT", "/v1/plataforma/cobranca/regua", prova(map[string]any{"aviso_antes_dias": 2, "aviso_depois_dias": 4, "restringir_dias": 3})), 422)

	for _, acao := range []string{"cobranca.reenviar", "cobranca.cancelar", "cobranca.desconto", "cobranca.conferir", "cobranca.estornar", "cobranca.regua"} {
		if auditadas(acao) != "1" {
			t.Errorf("%s: %s registros de auditoria", acao, auditadas(acao))
		}
	}
	if n := x.texto(`SELECT count(*)::text FROM plataforma_auditoria WHERE acao LIKE 'cobranca.%' AND motivo <> 'ação conferida no teste'`); n != "0" {
		t.Fatalf("auditoria sem o motivo: %s", n)
	}

	// o código vale uma vez só
	m := prova(nil)
	expect(t, dono.do("POST", base+"/conferir", m), 200)
	expect(t, dono.do("POST", base+"/conferir", m), 422)

	// troca de plano pela ação de empresas e cortesia pela liberação manual, cada uma com a auditoria dela
	antes := x.texto(`SELECT count(*)::text FROM plataforma_auditoria`)
	expect(t, dono.do("POST", base+"/plano", prova(map[string]any{"plano": "pro"})), 200)
	if p := x.texto(`SELECT plano FROM tenants WHERE id = $1`, x.tenant); p != "pro" || x.texto(`SELECT count(*)::text FROM plataforma_auditoria`) == antes {
		t.Fatalf("troca de plano: %s", p)
	}
	expect(t, dono.do("POST", base+"/cortesia", prova(map[string]any{"servico": "*", "ate": "2000-01-01"})), 422)
	r = dono.do("POST", base+"/cortesia", prova(map[string]any{"servico": "*"}))
	expect(t, r, 200)
	confere(t, r.M(), map[string]string{"isenta": "true"})
	if auditadas("liberacao.conceder") != "1" {
		t.Fatalf("cortesia: %s", auditadas("liberacao.conceder"))
	}
}

func TestPlataformaAssinaturasComACobrancaDesligada(t *testing.T) {
	h := setupConsole(t)
	execSys(t, h, `TRUNCATE plataforma_faturas, plataforma_assinaturas, plataforma_cobranca_eventos`)
	dono := cadastroComEmail(t, h, "Empresa do Dono", emailDono)
	segredo, _ := ligarDuasEtapas(t, h, dono)

	r := dono.do("GET", "/v1/plataforma/cobranca/estado", nil)
	expect(t, r, 200)
	confere(t, r.M()["estado"].(map[string]any), map[string]string{"modo": "desligada"})
	r = dono.do("GET", "/v1/plataforma/receita", nil)
	expect(t, r, 200)
	m := r.M()
	if m["tem_dados"] != false || m["recorrente"] != nil || m["em_atraso"] != nil || len(m["serie"].([]any)) != 0 {
		t.Fatalf("sem dados não há números: %s", r.Body)
	}
	r = dono.do("GET", "/v1/plataforma/assinaturas", nil)
	expect(t, r, 200)
	confere(t, r.M(), map[string]string{"total": "0"})
	var empresa string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id::text FROM users WHERE email = $1`, emailDono).Scan(&empresa); err != nil {
		t.Fatal(err)
	}
	expect(t, dono.do("POST", "/v1/plataforma/faturas", map[string]any{"empresa": empresa, "valor": "50.00",
		"vencimento": time.Now().AddDate(0, 0, 10).Format("2006-01-02"), "descricao": "Implantação", "motivo": "cobrança desligada",
		"codigo_autenticador": codigoNovo(t, h, segredo)}), 409)
}
