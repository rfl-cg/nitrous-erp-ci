package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/fiscal"
)

func TestFiscalRevisaoX09cDesistirImpedeNovoEnvioDoMesmoNumero(t *testing.T) {
	d := novoDivergente(t, "Revisao Sol numero consumido", 100)
	antes := d.emitirDivergente(t)
	r := d.conciliar("desistir")
	expect(t, r, 200)
	novo := r.M()["nota"].(map[string]any)["numero"].(float64)
	antigo := antes["numero"].(float64)
	if novo == antigo {
		t.Fatal("desistir deve atribuir outro numero")
	}
	// a edição também recusa a numeração consumida, e outra nota da loja não a recebe
	body := notaBody(d.x, "Venda de mercadoria", destCompleto, "3", "20,00")
	body["numero"] = int(antigo)
	expect(t, d.c.do("PUT", "/v1/fiscal/nfe/"+d.id, body), 422)
	criar := notaBody(d.x, "Venda de mercadoria", destCompleto, "3", "20,00")
	criar["numero"] = int(antigo)
	expect(t, d.c.do("POST", "/v1/fiscal/nfe", criar), 422)
	// Simula uma alteracao direta que contorne as validacoes de edicao.
	if _, err := d.h.db.Sys.Exec(context.Background(), `UPDATE notas_fiscais SET numero=$2 WHERE id=$1`, d.id, int64(antigo)); err != nil {
		t.Fatal(err)
	}
	envios := d.f.autorizar.Load()
	r = d.c.do("POST", "/v1/fiscal/nfe/"+d.id+"/emitir", nil)
	if r.Status != 409 || d.f.autorizar.Load() != envios {
		t.Fatalf("numero consumido deveria ser bloqueado antes de enviar: HTTP %d, envios %d->%d", r.Status, envios, d.f.autorizar.Load())
	}
	if _, err := d.h.db.Sys.Exec(context.Background(), `UPDATE notas_fiscais SET numero=$2 WHERE id=$1`, d.id, int64(novo)); err != nil {
		t.Fatal(err)
	}
	d.f.autorizarFn = func(n fiscal.Nota) (fiscal.Retorno, error) { return autorizadaDe(n), nil }
	expect(t, d.c.do("POST", "/v1/fiscal/nfe/"+d.id+"/emitir", nil), 200)
	if d.f.autorizar.Load() != envios+1 {
		t.Fatal("novo numero deveria ser enviado")
	}
}

func TestFiscalRevisaoX09cPermissaoEIsolamento(t *testing.T) {
	d := novoDivergente(t, "Revisao Sol empresa A", 100)
	d.emitirDivergente(t)
	b, _ := d.h.empresa("Revisao Sol empresa B")
	expect(t, b.do("POST", "/v1/fiscal/nfe/"+d.id+"/conciliar", map[string]any{"acao": "desistir"}), 404)
	loja := d.c.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"]
	g := d.c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Leitor fiscal", "permissoes": []string{"fiscal.notas.ver"}})
	expect(t, g, 201)
	expect(t, d.c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Leitor Sol", "email": "leitor-sol@nitrous.test", "lojas": []any{loja}, "acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-leitor-sol-123"}}), 201)
	l := d.h.anon().do("POST", "/v1/auth/login", map[string]any{"email": "leitor-sol@nitrous.test", "senha": "senha-leitor-sol-123"})
	expect(t, l, 200)
	leitor := &client{h: d.h, token: l.M()["access_token"].(string)}
	expect(t, leitor.do("POST", "/v1/fiscal/nfe/"+d.id+"/conciliar", map[string]any{"acao": "desistir"}), 403)
	regrasMCP(t, b, true, map[string]string{"fiscal": "liberar"}) // P-01b: o padrão fiscal é bloquear; aqui a empresa libera para testar a ferramenta
	for _, c := range []*client{b, leitor} {
		r := c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Revisor Sol", "escopos": []string{"mcp:read", "mcp:write"}})
		if c == leitor {
			// Leitor não pode criar uma chave administrativa; a permissão do service foi conferida via HTTP.
			continue
		}
		expect(t, r, 201)
		sessao, err := mcpSession(t, d.h, r.M()["chave"].(string))
		if err != nil {
			t.Fatal(err)
		}
		defer sessao.Close()
		res, err := sessao.CallTool(context.Background(), &mcp.CallToolParams{Name: "conciliar_nfe", Arguments: map[string]any{"id": d.id, "acao": "desistir"}})
		if err == nil && (res == nil || !res.IsError) {
			t.Fatalf("MCP de outro tenant não pode conciliar: %+v", res)
		}
	}
	if n := lerNotaJSON(t, d.c, d.id); n["emissao_incerta"] != true || n["divergencia"] == nil {
		t.Fatalf("recusas alteraram nota: %v", n)
	}
}

func TestFiscalRevisaoX09cVendaEConcorrenciaDesistir(t *testing.T) {
	for _, acao := range []string{"desistir", "corrida"} {
		t.Run(acao, func(t *testing.T) {
			d := novoDivergente(t, "Revisao Sol venda "+acao, 100)
			formas := formasPorTipo(t, d.c)
			var sits []map[string]any
			d.c.do("GET", "/v1/situacoes-pedido", nil).JSON(&sits)
			var sit string
			for _, s := range sits {
				if s["etapa"] == "venda" && s["nome"] == "Concretizada" {
					sit = s["id"].(string)
				}
			}
			r := d.c.do("POST", "/v1/vendas", map[string]any{"cliente_id": d.x.cliente, "data": "2026-11-11", "situacao_id": sit,
				"itens": []map[string]any{{"item_id": d.x.arroz, "quantidade": "3", "valor_unit": "20,00"}}, "parcelas": []map[string]any{{"vencimento": "2026-12-10", "valor": "60", "forma_id": formas["boleto"]}}})
			expect(t, r, 201)
			venda := r.M()["id"].(string)
			r = d.c.do("POST", "/v1/fiscal/nfe/de-venda", map[string]any{"pedido_id": venda})
			expect(t, r, 201)
			d.id = r.M()["id"].(string)
			expect(t, d.c.do("PUT", "/v1/fiscal/nfe/"+d.id, notaBody(d.x, "Venda de mercadoria", destCompleto, "3", "20,00")), 200)
			d.emitirDivergente(t)
			snapshot := func() string {
				var s string
				err := d.h.db.Sys.QueryRow(context.Background(), `SELECT jsonb_build_object('venda', to_jsonb(p), 'itens', (SELECT jsonb_agg(to_jsonb(i)) FROM pedido_itens i WHERE i.pedido_id=p.id), 'estoque', (SELECT jsonb_agg(to_jsonb(m)) FROM estoque_movimentos m WHERE m.origem_id=p.id), 'financeiro', (SELECT jsonb_agg(to_jsonb(l)) FROM lancamentos l WHERE l.origem_id=p.id))::text FROM pedidos p WHERE p.id=$1`, venda).Scan(&s)
				if err != nil {
					t.Fatal(err)
				}
				return s
			}
			antes := snapshot()
			if len(contasDaOrigem(t, d.c, "receber", "venda", venda)) != 1 {
				t.Fatal("venda deve ter uma conta antes de conciliar")
			}
			if acao != "corrida" {
				expect(t, d.conciliar(acao), 200)
			} else {
				// duas desistências ao mesmo tempo: uma vence e a outra encontra a nota já resolvida
				resultado := make(chan resp, 2)
				for range 2 {
					go func() { resultado <- d.conciliar("desistir") }()
				}
				a, b := <-resultado, <-resultado
				if !(a.Status == 200 && b.Status == 409) && !(a.Status == 409 && b.Status == 200) {
					t.Fatalf("uma desistência deveria vencer e a outra dar 409: %d e %d", a.Status, b.Status)
				}
				if n := lerNotaJSON(t, d.c, d.id); n["status"] != "rejeitada" || n["emissao_incerta"] != false {
					t.Fatalf("a nota deveria ter desistido uma vez só: %v", n)
				}
			}
			if depois := snapshot(); antes != depois {
				t.Fatalf("conciliação alterou venda, situação, estoque ou financeiro: antes=%s; depois=%s", antes, depois)
			}
			if len(contasDaOrigem(t, d.c, "receber", "nota", d.id)) != 0 {
				t.Fatal("nota de venda gerou financeiro duplicado")
			}
		})
	}
}

func TestFiscalRevisaoX09cConciliarRespeitaEmissaoEConsultaConcorrentes(t *testing.T) {
	d := novoDivergente(t, "Revisao Sol concorrencia emitir consultar", 100)
	d.emitirDivergente(t)
	entrou, liberar := make(chan struct{}), make(chan struct{})
	innerAutorizar := d.f.autorizarFn
	d.f.autorizarFn = func(n fiscal.Nota) (fiscal.Retorno, error) {
		close(entrou)
		<-liberar
		return innerAutorizar(n)
	}
	resultado := make(chan resp, 1)
	go func() { resultado <- d.c.do("POST", "/v1/fiscal/nfe/"+d.id+"/emitir", nil) }()
	select {
	case <-entrou:
	case <-time.After(20 * time.Second):
		close(liberar)
		t.Fatal("emissão não chegou ao autorizador")
	}
	desistir := d.conciliar("desistir")
	consultar := d.c.do("POST", "/v1/fiscal/nfe/"+d.id+"/consultar", nil)
	close(liberar)
	expect(t, desistir, 409)
	expect(t, consultar, 200)
	expect(t, <-resultado, 409)
	if n := lerNotaJSON(t, d.c, d.id); n["emissao_incerta"] != true || n["divergencia"] == nil {
		t.Fatalf("conciliação/consulta interferiu no envio: %v", n)
	}
}
