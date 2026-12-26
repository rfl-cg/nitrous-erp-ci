package correios

import (
	"context"
	"encoding/json"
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
	return integracoes.Credenciais{"usuario": "e2e-correios", "codigo_acesso": "e2e-codigo-acesso", "cartao_postagem": "0067599079", "contrato": "9912345678", "dr": "10"}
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
	return frete.Volume{PesoKg: d(kg), LarguraCm: d("20"), AlturaCm: d("10"), ComprimentoCm: d("30"), Quantidade: q}
}

func TestContratoDoConector(t *testing.T) {
	f, c := montar(t)
	contrato.Verificar(t, contrato.Caso{
		Conector: c, Valida: credValida(), Ruim: integracoes.Credenciais{"usuario": "e2e-correios", "codigo_acesso": "errado-123", "cartao_postagem": "0067599079"},
		Segredos: []string{"e2e-codigo-acesso", "errado-123"},
	})
	if f.Contagem("token") < 1 {
		t.Fatal("o falso deveria ter emitido token")
	}
}

func TestTestarDevolveOCartaoComoConta(t *testing.T) {
	_, c := montar(t)
	r, err := c.Testar(context.Background(), credValida(), "producao")
	if err != nil || r.ExtContaID != "0067599079" || !strings.Contains(r.Apelido, "contrato …5678") || strings.Contains(r.Apelido, "9912345678") {
		t.Fatalf("testar: %+v %v", r, err)
	}
	if _, err := c.Testar(context.Background(), integracoes.Credenciais{"usuario": "x"}, "producao"); err == nil {
		t.Fatal("sem código nem cartão deveria recusar")
	}
}

func TestCotarPrecoEPrazoPorServico(t *testing.T) {
	f, c := montar(t)
	ops, err := c.Cotar(context.Background(), credValida(), "producao", ServicosPadrao, pedido("20040020", caixa("1.2", 1)))
	if err != nil || len(ops) != 2 {
		t.Fatalf("cotar: %v %+v", err, ops)
	}
	// 1,2 kg: PAC 16,40 + 3,84 = 20,24 em 5 dias; SEDEX 29,80 + 7,32 = 37,12 em 2 dias
	if ops[0].Servico != "PAC" || !ops[0].Preco.Equal(d("20.24")) || ops[0].PrazoMax != 5 || ops[0].Transportadora != "Correios" || ops[0].Erro != "" {
		t.Fatalf("PAC: %+v", ops[0])
	}
	if ops[1].Servico != "SEDEX" || !ops[1].Preco.Equal(d("37.12")) || ops[1].PrazoMax != 2 {
		t.Fatalf("SEDEX: %+v", ops[1])
	}
	// o contrato e o DR vão em cada item; a caixa vai como pacote (tpObjeto 2) com peso em gramas
	itens := f.UltimoPreco["parametrosProduto"].([]any)
	it := itens[0].(map[string]any)
	if it["nuContrato"] != "9912345678" || it["nuDR"] != "10" || it["tpObjeto"] != "2" || it["psObjeto"] != "1200" {
		t.Fatalf("item enviado: %v", it)
	}
}

func TestCotarSomaUmObjetoPorUnidade(t *testing.T) {
	_, c := montar(t)
	ops, err := c.Cotar(context.Background(), credValida(), "producao", ServicosPadrao[:1], pedido("20040020", caixa("0.5", 3)))
	if err != nil || len(ops) != 1 {
		t.Fatal(err, ops)
	}
	// 3 objetos de 0,5 kg: 3 × (16,40 + 1,60) = 54,00
	if !ops[0].Preco.Equal(d("54.00")) {
		t.Fatalf("soma: %s", ops[0].Preco)
	}
}

func TestServicoQueNaoAtendeVoltaComErro(t *testing.T) {
	_, c := montar(t)
	servicos := []Servico{{"03298", "PAC"}, {"03220", "SEDEX"}, {"09999", "Fora do contrato"}}
	ops, err := c.Cotar(context.Background(), credValida(), "producao", servicos, pedido("20040020", caixa("1", 1)))
	if err != nil || len(ops) != 3 {
		t.Fatal(err, ops)
	}
	if ops[0].Erro != "" || ops[2].Erro != "Serviço não contratado." {
		t.Fatalf("erros: %+v", ops)
	}
	ops, _ = c.Cotar(context.Background(), credValida(), "producao", ServicosPadrao, pedido("99010010", caixa("1", 1)))
	for _, o := range ops {
		if o.Erro == "" || strings.Contains(o.Erro, "ERP-") {
			t.Fatalf("o trecho sem atendimento deveria vir com a mensagem limpa: %+v", o)
		}
	}
}

func TestLimitesDosCorreiosNaoChamamARede(t *testing.T) {
	f, c := montar(t)
	ops, err := c.Cotar(context.Background(), credValida(), "producao", ServicosPadrao, pedido("20040020", caixa("31", 1)))
	if err != nil || len(ops) != 2 || ops[0].Erro == "" || !strings.Contains(ops[0].Erro, "30 kg") {
		t.Fatalf("peso: %v %+v", err, ops)
	}
	grande := frete.Volume{PesoKg: d("5"), LarguraCm: d("90"), AlturaCm: d("90"), ComprimentoCm: d("90"), Quantidade: 1}
	ops, _ = c.Cotar(context.Background(), credValida(), "producao", ServicosPadrao, pedido("20040020", grande))
	if !strings.Contains(ops[0].Erro, "200 cm") {
		t.Fatalf("soma das medidas: %+v", ops)
	}
	if f.Contagem("preco") != 0 {
		t.Fatal("fora do limite não deveria consultar o preço")
	}
	if _, err := c.Cotar(context.Background(), credValida(), "producao", ServicosPadrao, pedido("20040020", caixa("0.1", 60))); !errors.Is(err, frete.ErrDados) {
		t.Fatalf("volumes demais deveria ser ErrDados: %v", err)
	}
}

func TestMedidasMinimasDosCorreios(t *testing.T) {
	f, c := montar(t)
	pequeno := frete.Volume{PesoKg: d("0.1"), LarguraCm: d("3"), AlturaCm: d("1"), ComprimentoCm: d("5"), Quantidade: 1}
	if _, err := c.Cotar(context.Background(), credValida(), "producao", ServicosPadrao[:1], pedido("20040020", pequeno)); err != nil {
		t.Fatal(err)
	}
	it := f.UltimoPreco["parametrosProduto"].([]any)[0].(map[string]any)
	if it["comprimento"] != "16" || it["largura"] != "11" || it["altura"] != "2" {
		t.Fatalf("medidas mínimas: %v", it)
	}
}

func TestTokenEReaproveitadoERenovadoQuandoRevogado(t *testing.T) {
	f, c := montar(t)
	for i := 0; i < 3; i++ {
		if _, err := c.Cotar(context.Background(), credValida(), "producao", ServicosPadrao, pedido("20040020", caixa("1", 1))); err != nil {
			t.Fatal(err)
		}
	}
	if f.Contagem("token") != 1 {
		t.Fatalf("o token deveria ser reaproveitado: %d pedidos", f.Contagem("token"))
	}
	f.RevogarTokens()
	if _, err := c.Cotar(context.Background(), credValida(), "producao", ServicosPadrao, pedido("20040020", caixa("1", 1))); err != nil {
		t.Fatalf("com o token revogado deveria pedir outro e seguir: %v", err)
	}
	if f.Contagem("token") != 2 {
		t.Fatalf("deveria ter pedido outro token: %d", f.Contagem("token"))
	}
}

func TestErrosViramErrosNeutrosSemVazarSegredo(t *testing.T) {
	f, c := montar(t)
	a := Cotador{C: c}
	ruim := credValida()
	ruim["codigo_acesso"] = "senha-secreta-errada"
	_, err := a.Cotar(context.Background(), frete.Conta{Credenciais: ruim, Ambiente: "producao"}, pedido("20040020", caixa("1", 1)))
	if !errors.Is(err, frete.ErrCredencial) {
		t.Fatalf("credencial errada: %v", err)
	}
	for _, s := range []string{"senha-secreta-errada", "e2e-codigo-acesso", "COR-TOK", "Basic "} {
		if strings.Contains(err.Error(), s) {
			t.Fatalf("a mensagem vazou %q: %v", s, err)
		}
	}
	f.Falha = 503
	_, err = a.Cotar(context.Background(), frete.Conta{Credenciais: credValida(), Ambiente: "producao"}, pedido("20040020", caixa("1", 1)))
	if err == nil || errors.Is(err, frete.ErrCredencial) || strings.Contains(err.Error(), "e2e-codigo-acesso") {
		t.Fatalf("indisponível: %v", err)
	}
}

func TestPrazoForaDoArNaoImpedeOPreco(t *testing.T) {
	// o falso responde 99… sem prazo para o trecho, mas o preço de 98… passa: o serviço sai com preço e sem prazo quando só o prazo falha
	_, c := montar(t)
	ops, err := c.Cotar(context.Background(), credValida(), "producao", ServicosPadrao, pedido("98000000", caixa("1", 1)))
	if err != nil || ops[0].Erro != "" || ops[0].PrazoMax != 5 {
		t.Fatalf("%v %+v", err, ops)
	}
}

func TestContextoCancelado(t *testing.T) {
	f, c := montar(t)
	f.Atraso = 2 * time.Second
	ctx, cancela := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancela()
	start := time.Now()
	if _, err := c.Cotar(ctx, credValida(), "producao", ServicosPadrao, pedido("20040020", caixa("1", 1))); err == nil {
		t.Fatal("deveria falhar pelo prazo")
	}
	if time.Since(start) > time.Second {
		t.Fatal("deveria parar no prazo")
	}
}

func TestValidarConfigDosServicos(t *testing.T) {
	_, c := montar(t)
	ok, err := c.ValidarConfig(map[string]any{"servicos": []any{map[string]any{"codigo": "03298"}, map[string]any{"codigo": " 03220 ", "nome": "Sedex"}, map[string]any{"codigo": "03298", "nome": "repetido"}, map[string]any{"codigo": "03050", "nome": "Contrato X"}}})
	if err != nil {
		t.Fatal(err)
	}
	ss := ServicosDe(ok)
	if len(ss) != 3 || ss[0].Nome != "PAC" || ss[1].Nome != "Sedex" || ss[2].Codigo != "03050" {
		t.Fatalf("servicos: %+v", ss)
	}
	for nome, in := range map[string]map[string]any{
		"vazio":       {"servicos": []any{}},
		"sem lista":   {},
		"código ruim": {"servicos": []any{map[string]any{"codigo": "abc"}}},
		"nome longo":  {"servicos": []any{map[string]any{"codigo": "03298", "nome": strings.Repeat("x", 41)}}},
	} {
		if _, err := c.ValidarConfig(in); err == nil {
			t.Errorf("%s deveria ser recusado", nome)
		}
	}
	if got := ServicosDe(nil); len(got) != 2 || got[0].Codigo != "03298" || got[1].Codigo != "03220" {
		t.Fatalf("padrão: %+v", got)
	}
}

func TestMoedaAceitaVirgulaENumero(t *testing.T) {
	var r respPreco
	for in, want := range map[string]string{`{"pcFinal":"28,50"}`: "28.5", `{"pcFinal":"1.234,56"}`: "1234.56", `{"pcFinal":12.3}`: "12.3", `{"pcFinal":null}`: "0"} {
		r = respPreco{}
		if err := jsonUnmarshal(in, &r); err != nil || !r.PcFinal.Equal(d(want)) {
			t.Errorf("%s -> %s %v", in, r.PcFinal, err)
		}
	}
}

func jsonUnmarshal(s string, v any) error { return json.Unmarshal([]byte(s), v) }

func TestCacheCurtoPorCEPEPeso(t *testing.T) {
	f, c := montar(t)
	a := Cotador{C: c, Cache: frete.NovoCache(time.Minute, 10)}
	conta := frete.Conta{Credenciais: credValida(), Ambiente: "producao"}
	for i := 0; i < 3; i++ {
		if _, err := a.Cotar(context.Background(), conta, pedido("20040020", caixa("1", 1))); err != nil {
			t.Fatal(err)
		}
	}
	if f.Contagem("preco") != 1 || f.Contagem("prazo") != 1 {
		t.Fatalf("a mesma cotação deveria ir aos Correios uma vez: preço %d, prazo %d", f.Contagem("preco"), f.Contagem("prazo"))
	}
	// outro peso, outro CEP e outra lista de serviços não aproveitam o cache
	_, _ = a.Cotar(context.Background(), conta, pedido("20040020", caixa("2", 1)))
	_, _ = a.Cotar(context.Background(), conta, pedido("20040021", caixa("1", 1)))
	conta.Config = map[string]any{"servicos": []any{map[string]any{"codigo": "03220"}}}
	_, _ = a.Cotar(context.Background(), conta, pedido("20040020", caixa("1", 1)))
	if f.Contagem("preco") != 4 {
		t.Fatalf("peso, CEP e serviços diferentes deveriam consultar: %d", f.Contagem("preco"))
	}
	// erro não entra no cache
	f.Falha = 503
	_, err := a.Cotar(context.Background(), conta, pedido("20040077", caixa("1", 1)))
	f.Falha = 0
	if err == nil {
		t.Fatal("deveria falhar")
	}
	if _, err := a.Cotar(context.Background(), conta, pedido("20040077", caixa("1", 1))); err != nil {
		t.Fatalf("depois do erro a consulta volta a valer: %v", err)
	}
}
