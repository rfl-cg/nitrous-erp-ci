package telegram

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/conversa"
	"nitrous/api/internal/platform/mensageria"
)

const tokenTeste = "123456:ABCdefGhIJKlmnoPQRstuVWXyz0123456789"

func novoFalsoTeste(t *testing.T) (*ServidorFalso, *Cliente) {
	t.Helper()
	f := NovoFalso(map[string]Usuario{tokenTeste: {ID: 123456, Username: "nitrous_teste_bot"}})
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c := NovoCliente(srv.URL)
	c.SemEspera()
	return f, c
}

// Suíte de contrato: o cliente fala com a Bot API do jeito que ela define (métodos, erros, 429, arquivos).
func TestContratoBotAPI(t *testing.T) {
	f, c := novoFalsoTeste(t)
	ctx := context.Background()

	u, err := c.GetMe(ctx, tokenTeste)
	if err != nil || u.Username != "nitrous_teste_bot" || !u.IsBot {
		t.Fatalf("getMe: %+v %v", u, err)
	}
	// token inválido: 401 definitivo, e o erro nunca carrega o token
	_, err = c.GetMe(ctx, "999:token-que-nao-existe-xxxxxxxxxxxxxxx")
	var e *Erro
	if !errors.As(err, &e) || e.HTTP != 401 || !e.Definitivo() || strings.Contains(err.Error(), "token-que-nao") {
		t.Fatalf("token inválido: %v", err)
	}
	// enviar com botões
	id, err := c.Enviar(ctx, tokenTeste, "42", "Olá", [][]BotaoInline{{{Text: "Sim", CallbackData: "x"}}})
	if err != nil || id == 0 {
		t.Fatal(err)
	}
	env := f.Enviadas("42")
	if len(env) != 1 || env[0].Texto != "Olá" || env[0].Botoes[0][0].CallbackData != "x" {
		t.Fatalf("enviadas: %+v", env)
	}
	// texto grande é cortado em 4096
	long := strings.Repeat("a", 5000)
	if _, err := c.Enviar(ctx, tokenTeste, "42", long, nil); err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(f.Enviadas("42")[1].Texto)); n != 4096 {
		t.Fatalf("corte: %d", n)
	}
	// 403: bot bloqueado = definitivo
	f.Falhar("77", 403, 403, "Forbidden: bot was blocked by the user", 0, 0)
	_, err = c.Enviar(ctx, tokenTeste, "77", "x", nil)
	if !errors.As(err, &e) || !e.Definitivo() {
		t.Fatalf("403: %v", err)
	}
	// 429 com retry_after: espera e tenta de novo uma vez
	f.Falhar("88", 429, 429, "Too Many Requests: retry after 1", 1, 1)
	t0 := time.Now()
	if _, err := c.Enviar(ctx, tokenTeste, "88", "depois do 429", nil); err != nil {
		t.Fatalf("429: %v", err)
	}
	if time.Since(t0) < time.Second {
		t.Fatal("deveria ter esperado o retry_after")
	}
	// webhook com segredo
	if err := c.SetWebhook(ctx, tokenTeste, "https://exemplo.test/v1/publico/telegram/plataforma", "segredo-1"); err != nil {
		t.Fatal(err)
	}
	if url, sec, ok := f.Webhook(tokenTeste); !ok || sec != "segredo-1" || !strings.HasSuffix(url, "/plataforma") {
		t.Fatal("webhook não registrado")
	}
	// arquivo de voz
	f.Arquivo("voz1", []byte("OggS....SIMULADO:duas caixas"))
	b, err := c.Baixar(ctx, tokenTeste, "voz1")
	if err != nil || !strings.HasPrefix(string(b), "OggS") {
		t.Fatalf("baixar: %v", err)
	}
	if _, err := c.Baixar(ctx, tokenTeste, "inexistente"); err == nil {
		t.Fatal("arquivo inexistente deveria falhar")
	}
}

// Limites do Telegram: 1 mensagem por segundo no mesmo chat e 30 por segundo no total.
func TestLimitadorRegrasDoTelegram(t *testing.T) {
	l := novoLimitador()
	if d := l.reservar("bot", "chatA"); d > 5*time.Millisecond {
		t.Fatalf("a primeira não espera: %v", d)
	}
	if d := l.reservar("bot", "chatA"); d < 900*time.Millisecond || d > 1100*time.Millisecond {
		t.Fatalf("a segunda do mesmo chat espera ~1 s: %v", d)
	}
	l3 := novoLimitador()
	l3.reservar("bot", "chatA")
	if d := l3.reservar("bot", "chatB"); d > 100*time.Millisecond {
		t.Fatalf("outro chat espera só o intervalo global (~33 ms): %v", d)
	}
	// 31 mensagens a chats diferentes levam mais de 1 s no total
	l2 := novoLimitador()
	var ultimo time.Duration
	for i := 0; i < 31; i++ {
		ultimo = l2.reservar("bot", "c"+string(rune('a'+i)))
	}
	if ultimo < 900*time.Millisecond {
		t.Fatalf("o 31º tem de esperar ~1 s: %v", ultimo)
	}
}

func TestAssinaturaDosBotoes(t *testing.T) {
	a := NovoAssinador("segredo-de-teste")
	id := uuid.New()
	d := a.Dados(BotaoAlcada, OpAprovar, id, 555)
	if len(d) > 64 {
		t.Fatalf("callback_data passa de 64 bytes: %d", len(d))
	}
	tp, op, got, ok := a.Conferir(d, 555)
	if !ok || tp != BotaoAlcada || op != OpAprovar || got != id {
		t.Fatal("deveria conferir")
	}
	if _, _, _, ok := a.Conferir(d, 556); ok {
		t.Fatal("botão repassado a outro chat não vale")
	}
	// trocar a operação (aprovar → rejeitar), o tipo ou o id invalida
	adulterado := d[:4] + string(OpRejeitar) + d[5:]
	if _, _, _, ok := a.Conferir(adulterado, 555); ok {
		t.Fatal("operação adulterada")
	}
	if _, _, _, ok := a.Conferir(d[:5]+a.Dados(BotaoAlcada, OpAprovar, uuid.New(), 555)[5:27]+d[27:], 555); ok {
		t.Fatal("id adulterado")
	}
	if _, _, _, ok := NovoAssinador("outro").Conferir(d, 555); ok {
		t.Fatal("outra chave")
	}
	for _, lixo := range []string{"", "t1.", "xyz", d + "x", d[:len(d)-2]} {
		if _, _, _, ok := a.Conferir(lixo, 555); ok {
			t.Fatalf("lixo aceito: %q", lixo)
		}
	}
}

// O adaptador da fila: dedupe pela chave, erro definitivo vira Permanente e sem token a mensagem morre.
func TestAdaptadorDaFila(t *testing.T) {
	f, c := novoFalsoTeste(t)
	ad := &Adaptador{C: c}
	ctx := context.Background()
	conta := mensageria.Conta{Tipo: "telegram", Credenciais: map[string]string{"token": tokenTeste}}
	m := mensageria.Mensagem{Tipo: mensageria.TipoTexto, Destino: "42", Texto: "aviso", Chave: "k1"}
	r1, err := ad.Enviar(ctx, conta, m)
	if err != nil {
		t.Fatal(err)
	}
	r2, err := ad.Enviar(ctx, conta, m)
	if err != nil || r2.IDExterno != r1.IDExterno || len(f.Enviadas("42")) != 1 {
		t.Fatalf("a mesma chave não pode enviar de novo: %v %d", err, len(f.Enviadas("42")))
	}
	f.Falhar("9", 403, 403, "Forbidden: bot was blocked by the user", 0, 0)
	_, err = ad.Enviar(ctx, conta, mensageria.Mensagem{Tipo: mensageria.TipoTexto, Destino: "9", Texto: "x", Chave: "k2"})
	var perm mensageria.ErroPermanente
	if !errors.As(err, &perm) || !strings.Contains(mensageria.ErroSeguro(err), "chat_bloqueado") {
		t.Fatalf("bloqueado deveria ser permanente: %v", err)
	}
	_, err = (&Adaptador{C: c}).Enviar(ctx, mensageria.Conta{}, mensageria.Mensagem{Tipo: mensageria.TipoTexto, Destino: "1", Texto: "x"})
	if !errors.As(err, &perm) {
		t.Fatal("sem token é definitivo")
	}
	_, err = ad.Enviar(ctx, conta, mensageria.Mensagem{Tipo: mensageria.TipoDocumento, Destino: "1", Texto: "x"})
	if !errors.As(err, &perm) {
		t.Fatal("documento ainda não é suportado")
	}
}

// O botão «Gerar orçamento» é amarrado ao rascunho visto: mudou item, cliente, condição, desconto ou total, o id muda.
func TestImpressaoDoPedido(t *testing.T) {
	ped, cli, item := uuid.New(), uuid.New(), uuid.New()
	base := conversa.PedidoVivo{PedidoID: &ped, ClienteID: &cli, Condicao: "à vista", Total: "R$ 10,00", Itens: []conversa.CartaoLinha{{ItemID: item, Quantidade: "2", ValorUnit: "5"}}}
	a := impressaoDoPedido(base)
	if a != impressaoDoPedido(base) {
		t.Fatal("a impressão tem de ser estável")
	}
	mut := []func(p *conversa.PedidoVivo){
		func(p *conversa.PedidoVivo) { p.Total = "R$ 12,00" },
		func(p *conversa.PedidoVivo) { p.Condicao = "30 dias" },
		func(p *conversa.PedidoVivo) { p.Desconto = "10%" },
		func(p *conversa.PedidoVivo) { n := uuid.New(); p.ClienteID = &n },
		func(p *conversa.PedidoVivo) {
			p.Itens = append(append([]conversa.CartaoLinha{}, p.Itens...), conversa.CartaoLinha{ItemID: uuid.New(), Quantidade: "1"})
		},
		func(p *conversa.PedidoVivo) {
			p.Itens = []conversa.CartaoLinha{{ItemID: item, Quantidade: "3", ValorUnit: "5"}}
		},
	}
	for i, m := range mut {
		p := base
		m(&p)
		if impressaoDoPedido(p) == a {
			t.Fatalf("mutação %d não mudou a impressão", i)
		}
	}
}
