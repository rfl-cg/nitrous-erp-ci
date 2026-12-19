package jadlog

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/frete"
	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/integracoes/contrato"
)

func credValida() integracoes.Credenciais {
	return integracoes.Credenciais{"token": "e2e-jadlog-token", "cnpj": "11.222.333/0001-81", "conta": "123456", "contrato": "123"}
}

func montar(t *testing.T) (*Falso, *Conector) {
	t.Helper()
	f := NovoFalso()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, Novo(Config{APIURL: srv.URL})
}

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func pedido(destino string, vols ...frete.Volume) frete.Pedido {
	return frete.Pedido{CEPOrigem: "01310100", CEPDestino: destino, Volumes: vols}
}

func caixa(kg string, q int) frete.Volume {
	return frete.Volume{PesoKg: d(kg), LarguraCm: d("20"), AlturaCm: d("10"), ComprimentoCm: d("30"), Quantidade: q} // cubado 1 kg
}

func TestContratoDoConector(t *testing.T) {
	f, c := montar(t)
	contrato.Verificar(t, contrato.Caso{
		Conector: c, Valida: credValida(), Ruim: integracoes.Credenciais{"token": "token-errado-123", "cnpj": "11222333000181"},
		Segredos: []string{"e2e-jadlog-token", "token-errado-123"},
	})
	if f.Contagem() < 1 {
		t.Fatal("o falso deveria ter sido consultado")
	}
}

func TestTestarDevolveOCNPJComoConta(t *testing.T) {
	_, c := montar(t)
	r, err := c.Testar(context.Background(), credValida(), "producao")
	if err != nil || r.ExtContaID != "11222333000181" || r.Apelido != "Jadlog CNPJ …0181 contrato 123" {
		t.Fatalf("testar: %+v %v", r, err)
	}
	if _, err := c.Testar(context.Background(), integracoes.Credenciais{"token": "x"}, "producao"); err == nil {
		t.Fatal("sem CNPJ deveria recusar")
	}
	ruim := credValida()
	ruim["contrato"] = "999"
	if _, err := c.Testar(context.Background(), ruim, "producao"); err == nil || !strings.Contains(err.Error(), "contrato") {
		t.Fatalf("contrato inválido deveria aparecer: %v", err)
	}
}

func TestCotarPrecoEPrazoPorModalidade(t *testing.T) {
	f, c := montar(t)
	ops, err := c.Cotar(context.Background(), credValida(), ModalidadesPadrao, pedido("20040020", caixa("1.2", 1)))
	if err != nil || len(ops) != 2 {
		t.Fatalf("cotar: %v %+v", err, ops)
	}
	// 1,2 kg real (cubado 1,0): .Package 12,00 + 3,00 = 15,00 em 5 dias; Expresso 25,00 + 6,00 = 31,00 em 2 dias
	if ops[0].Servico != ".Package" || !ops[0].Preco.Equal(d("15.00")) || ops[0].PrazoMax != 5 || ops[0].Transportadora != "Jadlog" || ops[0].Erro != "" {
		t.Fatalf(".Package: %+v", ops[0])
	}
	if ops[1].Servico != "Expresso" || !ops[1].Preco.Equal(d("31.00")) || ops[1].PrazoMax != 2 {
		t.Fatalf("Expresso: %+v", ops[1])
	}
	// o token vai puro no cabeçalho; o CNPJ vai só com números; conta, contrato e entrega a domicílio seguem no item
	if f.UltimaAuth != "e2e-jadlog-token" {
		t.Fatalf("Authorization: %q", f.UltimaAuth)
	}
	it := f.Ultimo["frete"].([]any)[0].(map[string]any)
	if it["cnpj"] != "11222333000181" || it["conta"] != "123456" || it["contrato"] != "123" || it["tpentrega"] != "D" || it["modalidade"].(float64) != 3 || it["peso"].(float64) != 1.2 {
		t.Fatalf("item enviado: %v", it)
	}
}

func TestPesoCubadoEOMaiorEUnidadesSomam(t *testing.T) {
	f, c := montar(t)
	grande := frete.Volume{PesoKg: d("1"), LarguraCm: d("30"), AlturaCm: d("30"), ComprimentoCm: d("40"), Quantidade: 2, Seguro: d("50")} // cubado 6 kg
	if _, err := c.Cotar(context.Background(), credValida(), ModalidadesPadrao[:1], pedido("20040020", grande)); err != nil {
		t.Fatal(err)
	}
	it := f.Ultimo["frete"].([]any)[0].(map[string]any)
	if it["peso"].(float64) != 12 || it["vldeclarado"].(float64) != 100 {
		t.Fatalf("remessa: %v", it)
	}
}

func TestModalidadesEmGruposDeTres(t *testing.T) {
	f, c := montar(t)
	mods := []Modalidade{{"3", ".Package"}, {"0", "Expresso"}, {"4", "Rodoviário"}, {"5", "Econômico"}, {"9", ".Com"}}
	ops, err := c.Cotar(context.Background(), credValida(), mods, pedido("20040020", caixa("1", 1)))
	if err != nil || len(ops) != 5 {
		t.Fatal(err, ops)
	}
	if len(f.ItensPorCall) != 2 || f.ItensPorCall[0] != 3 || f.ItensPorCall[1] != 2 {
		t.Fatalf("o grupo aceita até 3 itens: %v", f.ItensPorCall)
	}
	for _, o := range ops {
		if o.Erro != "" || !o.Preco.IsPositive() {
			t.Fatalf("modalidade sem preço: %+v", o)
		}
	}
}

func TestModalidadeQueNaoAtendeVoltaComErro(t *testing.T) {
	_, c := montar(t)
	mods := []Modalidade{{"3", ".Package"}, {"77", "Fora do contrato"}}
	ops, err := c.Cotar(context.Background(), credValida(), mods, pedido("20040020", caixa("1", 1)))
	if err != nil || len(ops) != 2 || ops[0].Erro != "" || ops[1].Erro != "Modalidade não contratada." {
		t.Fatalf("%v %+v", err, ops)
	}
	ops, _ = c.Cotar(context.Background(), credValida(), ModalidadesPadrao, pedido("99010010", caixa("1", 1)))
	for _, o := range ops {
		if o.Erro == "" {
			t.Fatalf("o trecho sem atendimento deveria vir marcado: %+v", o)
		}
	}
}

func TestGrupoRecusadoNaoDescartaOsJaCotados(t *testing.T) {
	_, c := montar(t)
	// 4 modalidades = 2 grupos (3 + 1): o segundo (modalidade 13) é recusado, o primeiro fica
	mods := []Modalidade{{"3", ".Package"}, {"0", "Expresso"}, {"4", "Rodoviário"}, {"13", "Treze"}}
	ops, err := c.Cotar(context.Background(), credValida(), mods, pedido("20040020", caixa("1", 1)))
	if err != nil || len(ops) != 4 {
		t.Fatalf("parcial: %v %+v", err, ops)
	}
	for _, o := range ops[:3] {
		if o.Erro != "" || !o.Preco.IsPositive() {
			t.Fatalf("o grupo bom deveria ficar: %+v", o)
		}
	}
	if !strings.Contains(ops[3].Erro, "modalidade 13") || ops[3].Preco.IsPositive() {
		t.Fatalf("a modalidade do grupo recusado vem marcada: %+v", ops[3])
	}
	// todos os grupos recusados: erro da cotação
	if _, err := c.Cotar(context.Background(), credValida(), mods[3:], pedido("20040020", caixa("1", 1))); err == nil {
		t.Fatal("sem nenhum grupo cotado deveria dar erro")
	}
}

func TestErrosViramErrosNeutrosSemVazarSegredo(t *testing.T) {
	f, c := montar(t)
	a := Cotador{C: c}
	ruim := credValida()
	ruim["token"] = "token-secreto-errado"
	_, err := a.Cotar(context.Background(), frete.Conta{Credenciais: ruim, Ambiente: "producao"}, pedido("20040020", caixa("1", 1)))
	if !errors.Is(err, frete.ErrCredencial) || strings.Contains(err.Error(), "token-secreto-errado") || strings.Contains(err.Error(), "e2e-jadlog-token") {
		t.Fatalf("token errado: %v", err)
	}
	f.DefinirFalha(503)
	_, err = a.Cotar(context.Background(), frete.Conta{Credenciais: credValida(), Ambiente: "producao"}, pedido("20040020", caixa("1", 1)))
	if err == nil || errors.Is(err, frete.ErrCredencial) || strings.Contains(err.Error(), "e2e-jadlog-token") {
		t.Fatalf("indisponível: %v", err)
	}
	f.DefinirFalha(0)
	// erro da chamada (contrato inválido) volta como erro com a mensagem da Jadlog, sem ser tratado como token vencido
	ruim = credValida()
	ruim["contrato"] = "999"
	_, err = a.Cotar(context.Background(), frete.Conta{Credenciais: ruim, Ambiente: "producao"}, pedido("20040020", caixa("1", 1)))
	if err == nil || errors.Is(err, frete.ErrCredencial) || !strings.Contains(err.Error(), "contrato") {
		t.Fatalf("contrato inválido: %v", err)
	}
	if _, err := a.Cotar(context.Background(), frete.Conta{Credenciais: integracoes.Credenciais{"token": "x"}}, pedido("20040020", caixa("1", 1))); !errors.Is(err, frete.ErrCredencial) {
		t.Fatalf("sem CNPJ: %v", err)
	}
}

func TestContextoCancelado(t *testing.T) {
	f, c := montar(t)
	f.DefinirAtraso(2 * time.Second)
	ctx, cancela := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancela()
	ini := time.Now()
	if _, err := c.Cotar(ctx, credValida(), ModalidadesPadrao, pedido("20040020", caixa("1", 1))); err == nil || time.Since(ini) > time.Second {
		t.Fatalf("deveria parar no prazo: %v", err)
	}
}

func TestValidarConfigDasModalidades(t *testing.T) {
	_, c := montar(t)
	ok, err := c.ValidarConfig(map[string]any{"modalidades": []any{map[string]any{"codigo": "3"}, map[string]any{"codigo": " 4 ", "nome": "Rodo"}, map[string]any{"codigo": "3", "nome": "repetida"}, map[string]any{"codigo": "12"}}})
	if err != nil {
		t.Fatal(err)
	}
	ms := ModalidadesDe(ok)
	if len(ms) != 3 || ms[0].Nome != ".Package" || ms[1].Nome != "Rodo" || ms[2].Nome != "Modalidade 12" {
		t.Fatalf("modalidades: %+v", ms)
	}
	for nome, in := range map[string]map[string]any{
		"vazio":        {"modalidades": []any{}},
		"sem lista":    {},
		"código ruim":  {"modalidades": []any{map[string]any{"codigo": "abc"}}},
		"três dígitos": {"modalidades": []any{map[string]any{"codigo": "123"}}},
		"nome longo":   {"modalidades": []any{map[string]any{"codigo": "3", "nome": strings.Repeat("x", 41)}}},
	} {
		if _, err := c.ValidarConfig(in); err == nil {
			t.Errorf("%s deveria ser recusado", nome)
		}
	}
	if got := ModalidadesDe(nil); len(got) != 2 || got[0].Codigo != "3" || got[1].Codigo != "0" {
		t.Fatalf("padrão: %+v", got)
	}
}

func TestCacheCurtoPorCEPEPeso(t *testing.T) {
	f, c := montar(t)
	a := Cotador{C: c, Cache: frete.NovoCache(time.Minute, 10)}
	conta := frete.Conta{Credenciais: credValida(), Ambiente: "producao"}
	for i := 0; i < 3; i++ {
		if _, err := a.Cotar(context.Background(), conta, pedido("20040020", caixa("1", 1))); err != nil {
			t.Fatal(err)
		}
	}
	if f.Contagem() != 1 {
		t.Fatalf("a mesma cotação deveria ir à Jadlog uma vez: %d", f.Contagem())
	}
	_, _ = a.Cotar(context.Background(), conta, pedido("20040020", caixa("2", 1)))
	_, _ = a.Cotar(context.Background(), conta, pedido("20040021", caixa("1", 1)))
	conta.Config = map[string]any{"modalidades": []any{map[string]any{"codigo": "9"}}}
	_, _ = a.Cotar(context.Background(), conta, pedido("20040020", caixa("1", 1)))
	if f.Contagem() != 4 {
		t.Fatalf("peso, CEP e modalidades diferentes deveriam consultar: %d", f.Contagem())
	}
	f.DefinirFalha(503)
	_, err := a.Cotar(context.Background(), conta, pedido("20040077", caixa("1", 1)))
	f.DefinirFalha(0)
	if err == nil {
		t.Fatal("deveria falhar")
	}
	if _, err := a.Cotar(context.Background(), conta, pedido("20040077", caixa("1", 1))); err != nil {
		t.Fatalf("erro não entra no cache: %v", err)
	}
}
