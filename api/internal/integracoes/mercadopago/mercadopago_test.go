package mercadopago

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/integracoes/contrato"
)

func TestAssinaturaDoAviso(t *testing.T) {
	agora := time.Now()
	ok := Assinar("segredo", "req-1", "ABC123", agora)
	if err := VerificarAssinatura("segredo", ok, "req-1", "abc123", agora, 5*time.Minute); err != nil {
		t.Fatalf("assinatura válida (data.id em maiúsculas ou minúsculas): %v", err)
	}
	casos := map[string]struct{ segredo, assin, req, id string }{
		"segredo errado": {"outro", ok, "req-1", "abc123"},
		"request-id":     {"segredo", ok, "req-2", "abc123"},
		"data.id":        {"segredo", ok, "req-1", "zzz"},
		"sem v1":         {"segredo", "ts=1", "req-1", "abc123"},
		"lixo":           {"segredo", "isto não é assinatura", "req-1", "abc123"},
		"segredo vazio":  {"", ok, "req-1", "abc123"},
		"v1 trocado":     {"segredo", strings.Replace(ok, "v1=", "v1=00", 1), "req-1", "abc123"},
	}
	for nome, c := range casos {
		if err := VerificarAssinatura(c.segredo, c.assin, c.req, c.id, agora, 5*time.Minute); err == nil {
			t.Errorf("%s: deveria recusar", nome)
		}
	}
	// repetição de um aviso antigo
	if err := VerificarAssinatura("segredo", Assinar("segredo", "r", "1", agora.Add(-time.Hour)), "r", "1", agora, 5*time.Minute); err == nil {
		t.Error("aviso de uma hora atrás deveria ser recusado (repetição)")
	}
}

func TestRelatorioDeLiberacoes(t *testing.T) {
	csv := "\xef\xbb\xbfDATE;SOURCE_ID;EXTERNAL_REFERENCE;RECORD_TYPE;DESCRIPTION;NET_CREDIT_AMOUNT;NET_DEBIT_AMOUNT;GROSS_AMOUNT;MP_FEE_AMOUNT;PAYMENT_METHOD\n" +
		"2026-11-01T00:00:00Z;;;initial_available_balance;;1000.00;0.00;;;\n" +
		"2026-11-02T10:00:00Z;111;ref-1;release;payment;95.05;0.00;100.00;4.95;pix\n" +
		"2026-11-02T11:00:00Z;111;ref-1;release;payment;95.05;0.00;100.00;4.95;pix\n" +
		"2026-11-03T09:00:00Z;222;;payout;payout;0.00;1.234,56;;;\n" +
		"2026-11-03T09:00:00Z;333;;release;zero;0.00;0.00;;;\n"
	ls, err := LerRelatorio([]byte(csv))
	if err != nil {
		t.Fatal(err)
	}
	if len(ls) != 3 {
		t.Fatalf("o saldo inicial e a linha zerada ficam de fora: %d linhas", len(ls))
	}
	if !ls[0].Liquido.Equal(decimal.RequireFromString("95.05")) || ls[0].Referencia != "ref-1" || ls[0].OrigemID != "111" {
		t.Fatalf("liberação: %+v", ls[0])
	}
	if ls[0].Chave == ls[1].Chave {
		t.Fatal("duas linhas iguais do mesmo dia precisam de chaves diferentes (a conciliação deduplica pela chave)")
	}
	if !ls[2].Liquido.Equal(decimal.RequireFromString("-1234.56")) {
		t.Fatalf("saque (decimal brasileiro): %s", ls[2].Liquido)
	}
	// o mesmo arquivo lido de novo dá as mesmas chaves (idempotência na reimportação)
	l2, _ := LerRelatorio([]byte(csv))
	for i := range ls {
		if ls[i].Chave != l2[i].Chave {
			t.Fatal("as chaves precisam ser estáveis")
		}
	}
	if _, err := LerRelatorio([]byte("A;B\n1;2\n")); err == nil {
		t.Fatal("sem as colunas DATE e SOURCE_ID o relatório não serve")
	}
	// separador vírgula
	ls, err = LerRelatorio([]byte("DATE,SOURCE_ID,RECORD_TYPE,NET_CREDIT_AMOUNT,NET_DEBIT_AMOUNT\n2026-11-02,9,release,10.50,0\n"))
	if err != nil || len(ls) != 1 || !ls[0].Liquido.Equal(decimal.RequireFromString("10.5")) {
		t.Fatalf("csv com vírgula: %v %+v", err, ls)
	}
}

func TestClienteContraOFalso(t *testing.T) {
	f := NovoFalso("cid", "csec", "wh")
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := Novo(Config{ClientID: "cid", ClientSecret: "csec", WebhookSecret: "wh", APIURL: srv.URL, AuthURL: srv.URL})
	ctx := context.Background()

	if !c.OAuthDisponivel() || !strings.HasPrefix(c.URLAutorizacao("st", "https://x/retorno", "producao"), srv.URL+"/authorization?") {
		t.Fatal("URL de autorização")
	}
	if _, _, err := c.TrocarCodigo(ctx, "codigo-inventado", "https://x", "producao"); err == nil || strings.Contains(err.Error(), "csec") {
		t.Fatalf("código inventado deveria ser recusado, sem segredo na mensagem: %v", err)
	}
	semSegredo := Novo(Config{ClientID: "cid", ClientSecret: "errado", APIURL: srv.URL})
	if _, _, err := semSegredo.TrocarCodigo(ctx, "x", "https://x", "producao"); err == nil {
		t.Fatal("secret errado")
	}
	if _, err := c.Testar(ctx, integracoes.Credenciais{"access_token": "ruim"}, "producao"); err == nil {
		t.Fatal("token ruim")
	}
	if _, err := c.Testar(ctx, integracoes.Credenciais{}, "producao"); err == nil {
		t.Fatal("sem token")
	}
	t1, err := c.Testar(ctx, integracoes.Credenciais{"access_token": "TEST-1234-abcd"}, "sandbox")
	if err != nil || t1.ExtContaID == "" || !strings.HasPrefix(t1.Apelido, "Mercado Pago") {
		t.Fatalf("token colado: %v %+v", err, t1)
	}

	pref, err := c.CriarPreferencia(ctx, "TEST-1234-abcd", PreferenciaPedido{Titulo: "Conta 1", Valor: decimal.RequireFromString("12.34"), Referencia: "ref-9", NotificationURL: "", Expira: time.Now().Add(time.Hour), Chave: "k"})
	if err != nil || pref.ID == "" || pref.InitPoint == "" {
		t.Fatalf("preferência: %v %+v", err, pref)
	}
	if again, _ := c.CriarPreferencia(ctx, "TEST-1234-abcd", PreferenciaPedido{Titulo: "Conta 1", Valor: decimal.RequireFromString("12.34"), Referencia: "ref-9", Expira: time.Now().Add(time.Hour), Chave: "k"}); again.ID != pref.ID {
		t.Fatal("a mesma chave de idempotência deveria devolver a mesma preferência")
	}
	if _, err := c.CriarPreferencia(ctx, "TEST-1234-abcd", PreferenciaPedido{Titulo: "x", Valor: decimal.Zero, Referencia: "r", Chave: "z"}); err == nil {
		t.Fatal("valor zero")
	}
	id, err := f.PagarPreferencia(pref.ID, decimal.Zero, false)
	if err != nil {
		t.Fatal(err)
	}
	pg, err := c.ObterPagamento(ctx, "TEST-1234-abcd", id)
	if err != nil || pg.Status != "approved" || !pg.Valor.Equal(decimal.RequireFromString("12.34")) || pg.Referencia != "ref-9" || pg.AprovadoEm.IsZero() {
		t.Fatalf("pagamento: %v %+v", err, pg)
	}
	if _, err := c.ObterPagamento(ctx, "TEST-1234-abcd", "../etc"); err == nil {
		t.Fatal("id com barra")
	}
	if _, err := c.ObterPagamento(ctx, "TEST-1234-abcd", "999"); err == nil {
		t.Fatal("pagamento inexistente")
	} else if e, ok := err.(*ErroAPI); !ok || !e.NaoEncontrado() {
		t.Fatalf("404 deveria ser NaoEncontrado: %v", err)
	}
	if ps, err := c.BuscarPagamentos(ctx, "TEST-1234-abcd", "ref-9"); err != nil || len(ps) != 1 {
		t.Fatalf("busca por referência: %v %v", err, ps)
	}

	// relatório
	if err := c.GerarRelatorio(ctx, "TEST-1234-abcd", time.Now().AddDate(0, 0, -30), time.Now()); err != nil {
		t.Fatal(err)
	}
	ar, err := c.ListarRelatorios(ctx, "TEST-1234-abcd")
	if err != nil || len(ar) != 1 {
		t.Fatalf("lista: %v %v", err, ar)
	}
	b, err := c.BaixarRelatorio(ctx, "TEST-1234-abcd", ar[0].Nome)
	if err != nil {
		t.Fatal(err)
	}
	ls, err := LerRelatorio(b)
	if err != nil || len(ls) != 1 || !ls[0].Liquido.Equal(decimal.RequireFromString("12.22")) { // 12,34 - taxa de 0,99% arredondada
		t.Fatalf("relatório do falso: %v %+v", err, ls)
	}
	if _, err := c.BaixarRelatorio(ctx, "TEST-1234-abcd", "../x"); err == nil {
		t.Fatal("nome de arquivo com caminho")
	}

	// indisponibilidade e credencial recusada viram erros em português, sem segredo
	f.Falha = 503
	if _, err := c.ObterPagamento(ctx, "TEST-1234-abcd", id); err == nil || !strings.Contains(err.Error(), "indisponível") {
		t.Fatalf("503: %v", err)
	}
	f.Falha = 0
	if _, err := c.ObterPagamento(ctx, "ruim", id); err == nil {
		t.Fatal("credencial recusada")
	} else if e, ok := err.(*ErroAPI); !ok || !e.Credencial() {
		t.Fatalf("401 deveria ser Credencial: %v", err)
	}
}

// A suíte de contrato dos conectores genéricos (a mesma do Melhor Envio) também vale para o Mercado Pago.
func TestContratoDoConector(t *testing.T) {
	f := NovoFalso("cid", "csec", "wh")
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := Novo(Config{ClientID: "cid", ClientSecret: "csec", WebhookSecret: "wh", APIURL: srv.URL, AuthURL: srv.URL})
	contrato.Verificar(t, contrato.Caso{Conector: c, Valida: integracoes.Credenciais{"access_token": "TEST-1234-abcd"}, Ruim: integracoes.Credenciais{"access_token": "ruim"}, Segredos: []string{"csec"}})
}

// DUP-18: LerRelatorio passou a usar o leitor comum (planilha.LerCSV). Cada entrada tem o resultado que o leitor antigo dava
// (data|origem|valor líquido|chave), ou o erro, com a mesma mensagem.
func TestLerRelatorioResultadoIdenticoAoLeitorAntigo(t *testing.T) {
	proj := func(ls []LinhaRelatorio) []string {
		var o []string
		for _, l := range ls {
			o = append(o, l.Data.Format("2006-01-02")+"|"+l.OrigemID+"|"+l.Liquido.String()+"|"+l.Chave)
		}
		return o
	}
	cab := "DATE;SOURCE_ID;RECORD_TYPE;NET_CREDIT_AMOUNT;NET_DEBIT_AMOUNT"
	for _, c := range []struct {
		nome, csv string
		quero     []string
		erro      string
	}{
		{"ponto e vírgula com BOM", "\xef\xbb\xbf" + cab + "\n2026-11-02T10:00:00Z;7;release;10,50;0\n", []string{"2026-11-02|7|10.5|mp:7:release:20261102:10.50"}, ""},
		{"vírgula", "DATE,SOURCE_ID,RECORD_TYPE,NET_CREDIT_AMOUNT,NET_DEBIT_AMOUNT\n2026-11-02,9,release,10.50,0\n", []string{"2026-11-02|9|10.5|mp:9:release:20261102:10.50"}, ""},
		{"saldo e valor zerado ficam de fora, saque tem sinal", cab + "\n2026-11-01;;initial_available_balance;1000;0\n2026-11-03;2;payout;0;1.234,56\n2026-11-03;3;release;0;0\n", []string{"2026-11-03|2|-1234.56|mp:2:payout:20261103:-1234.56"}, ""},
		{"campo entre aspas com separador e CRLF", cab + "\r\n2026-11-04;\"4;x\";release;5;0\r\n", []string{"2026-11-04|4;x|5|mp:4;x:release:20261104:5.00"}, ""},
		{"vazio", "", nil, ""},
		{"sem a coluna obrigatória", "A;B\n1;2\n", nil, "o relatório do Mercado Pago não tem a coluna DATE"},
	} {
		t.Run(c.nome, func(t *testing.T) {
			ls, err := LerRelatorio([]byte(c.csv))
			if c.erro != "" {
				if err == nil || err.Error() != c.erro {
					t.Fatalf("erro = %v; quero %q", err, c.erro)
				}
				return
			}
			if got := proj(ls); err != nil || strings.Join(got, "\n") != strings.Join(c.quero, "\n") {
				t.Fatalf("got %q (%v); quero %q", got, err, c.quero)
			}
		})
	}
}
