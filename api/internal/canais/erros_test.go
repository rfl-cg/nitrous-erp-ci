package canais

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/apperr"
)

// TEST-103: a frase que a pessoa lê quando a publicação, a pergunta ou a etiqueta falha. O corpo que o canal devolve nunca pode chegar
// à tela: só as mensagens que o próprio pacote conector escreve (ErrRegra, ErrIndisponivel) passam.

const corpoDoCanal = "CORPO-SECRETO-DO-CANAL token=abc123"

// erroDeTela confere o tipo do erro de domínio e devolve a mensagem que a pessoa lê.
func erroDeTela(t *testing.T, err error, kind apperr.Kind) *apperr.Error {
	t.Helper()
	e, ok := apperr.As(err)
	if !ok || e.Kind != kind {
		t.Fatalf("erro = %#v, quero apperr do tipo %v", err, kind)
	}
	return e
}

func TestErroDoCanal(t *testing.T) {
	casos := []struct {
		nome string
		err  error
		kind apperr.Kind
		msg  string
	}{
		{"regra do canal vira 422 com o motivo", &conector.ErrRegra{Codigo: "preco_minimo", Msg: "Preço abaixo do mínimo do canal."}, apperr.KindInvalid, "Preço abaixo do mínimo do canal."},
		{"regra embrulhada com %w", fmt.Errorf("publicar item 7: %w", &conector.ErrRegra{Codigo: "x", Msg: "Anúncio fechado."}), apperr.KindInvalid, "Anúncio fechado."},
		{"autenticação pede reconexão", &conector.ErrAutenticacao{Codigo: "invalid_grant", Msg: corpoDoCanal}, apperr.KindConflict, "A conta precisa ser reconectada no canal."},
		{"autenticação embrulhada", fmt.Errorf("renovar: %w", &conector.ErrAutenticacao{Msg: corpoDoCanal}), apperr.KindConflict, "A conta precisa ser reconectada no canal."},
		{"limite pede espera", &conector.ErrLimite{Espera: 90 * time.Second}, apperr.KindConflict, "O canal está sobrecarregado no momento. Tente novamente em instantes."},
		{"indisponível mostra a mensagem do conector", &conector.ErrIndisponivel{Msg: "O canal está fora do ar."}, apperr.KindConflict, "O canal está fora do ar."},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			e := erroDeTela(t, erroDoCanal(c.err), c.kind)
			if e.Msg != c.msg {
				t.Fatalf("mensagem = %q, quero %q", e.Msg, c.msg)
			}
			if strings.Contains(e.Error(), "SECRETO") || strings.Contains(e.Error(), "abc123") {
				t.Fatalf("a mensagem vazou o corpo do canal: %q", e.Error())
			}
		})
	}
	if erroDoCanal(nil) != nil {
		t.Fatal("sem erro, sem erro")
	}
}

// Erro de rede ou desconhecido passa como veio: quem chama (HTTP e MCP) é que decide não mostrá-lo. O teste fixa o que há hoje.
func TestErroDoCanalDesconhecidoPassaComoVeio(t *testing.T) {
	for _, orig := range []error{errors.New(corpoDoCanal), fmt.Errorf("dial tcp: %w", errors.New("connection refused"))} {
		got := erroDoCanal(orig)
		if got != orig {
			t.Fatalf("erroDoCanal(%v) trocou o erro: %v", orig, got)
		}
		if _, ok := apperr.As(got); ok {
			t.Fatalf("erro desconhecido virou erro de domínio: %v", got)
		}
	}
}

func TestErroDoCanalPergunta(t *testing.T) {
	casos := []struct {
		nome  string
		err   error
		kind  apperr.Kind
		msg   string
		retry time.Duration
	}{
		{"regra do canal", &conector.ErrRegra{Msg: "A pergunta já foi respondida."}, apperr.KindInvalid, "A pergunta já foi respondida.", 0},
		{"limite devolve 429 com a espera do canal", &conector.ErrLimite{Espera: 45 * time.Second}, apperr.KindTooManyRequests, "O canal limitou o número de chamadas. Tente novamente em instantes.", 45 * time.Second},
		{"limite embrulhado", fmt.Errorf("responder: %w", &conector.ErrLimite{Espera: 3 * time.Second}), apperr.KindTooManyRequests, "O canal limitou o número de chamadas. Tente novamente em instantes.", 3 * time.Second},
		{"autenticação", &conector.ErrAutenticacao{Msg: corpoDoCanal}, apperr.KindConflict, "A conta do canal precisa ser reconectada. Vá em Vendas online › Canais conectados e reconecte.", 0},
		{"conta sem conexão", errContaIndisponivel, apperr.KindConflict, "A conta do canal precisa ser reconectada. Vá em Vendas online › Canais conectados e reconecte.", 0},
		{"conta sem conexão embrulhada", fmt.Errorf("conta 3: %w", errContaIndisponivel), apperr.KindConflict, "A conta do canal precisa ser reconectada. Vá em Vendas online › Canais conectados e reconecte.", 0},
		{"indisponível acrescenta a espera", &conector.ErrIndisponivel{Msg: "O canal está fora do ar."}, apperr.KindConflict, "O canal está fora do ar. Tente novamente em instantes.", 0},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			e := erroDeTela(t, erroDoCanalPergunta(c.err), c.kind)
			if e.Msg != c.msg || e.Retry != c.retry {
				t.Fatalf("msg=%q retry=%v, quero msg=%q retry=%v", e.Msg, e.Retry, c.msg, c.retry)
			}
			if strings.Contains(e.Error(), "SECRETO") {
				t.Fatalf("a mensagem vazou o corpo do canal: %q", e.Error())
			}
		})
	}
	if erroDoCanalPergunta(nil) != nil {
		t.Fatal("sem erro, sem erro")
	}
	orig := errors.New(corpoDoCanal)
	if got := erroDoCanalPergunta(orig); got != orig {
		t.Fatalf("erro desconhecido deve passar como veio, veio %v", got)
	}
}

func TestErroEtiqueta(t *testing.T) {
	ped := pedidoEtq{ext: "EXT-9"}
	semSuporte := "Este canal não oferece etiquetas pelo Nitrous."
	casos := []struct {
		nome    string
		err     error
		codigo  string
		motivo  string
		repetir bool
		fatal   bool
	}{
		{"regra do canal não se repete", &conector.ErrRegra{Msg: "Envio já despachado."}, "canal", "Envio já despachado.", false, false},
		{"autenticação é fatal para a conta", &conector.ErrAutenticacao{Msg: corpoDoCanal}, "reconectar", "A conta perdeu o acesso ao canal. Reconecte a conta.", false, true},
		{"limite se repete", &conector.ErrLimite{Espera: time.Minute}, "canal", "O canal limitou o número de chamadas. Tente novamente em instantes.", true, false},
		{"canal sem etiqueta", conector.ErrNaoSuportado, "sem_suporte", semSuporte, false, false},
		{"canal sem etiqueta embrulhado", fmt.Errorf("gerar: %w", conector.ErrNaoSuportado), "sem_suporte", semSuporte, false, false},
		{"indisponível mostra a mensagem do conector", &conector.ErrIndisponivel{Msg: "O canal está fora do ar."}, "canal", "O canal está fora do ar.", true, false},
		{"erro de rede vira frase fixa", errors.New("dial tcp 10.0.0.1:443: " + corpoDoCanal), "canal", "Não foi possível comunicar com o canal agora. Tente novamente.", true, false},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			f, fatal := erroEtiqueta(ped, c.err)
			if f.Codigo != c.codigo || f.Motivo != c.motivo || f.Repetir != c.repetir || fatal != c.fatal {
				t.Fatalf("codigo=%q motivo=%q repetir=%v fatal=%v, quero %q %q %v %v", f.Codigo, f.Motivo, f.Repetir, fatal, c.codigo, c.motivo, c.repetir, c.fatal)
			}
			if f.ExtPedidoID != "EXT-9" || f.PedidoID != ped.id {
				t.Fatalf("a falha perdeu o pedido: %+v", f)
			}
			if strings.Contains(f.Motivo, "SECRETO") || strings.Contains(f.Motivo, "10.0.0.1") {
				t.Fatalf("o motivo vazou o corpo ou o endereço do canal: %q", f.Motivo)
			}
		})
	}
}

func TestValidarTexto(t *testing.T) {
	casos := []struct {
		nome        string
		texto       string
		max         int
		semContatos bool
		quer        string // texto devolvido
		erro        string // vazio = sem erro
	}{
		{"tira espaços das pontas", "  Olá, tudo bem?  \n", 100, true, "Olá, tudo bem?", ""},
		{"normaliza CRLF", "linha 1\r\nlinha 2", 100, false, "linha 1\nlinha 2", ""},
		{"vazio", "", 100, false, "", "Informe o texto."},
		{"só espaços e quebras", " \r\n\t ", 100, false, "", "Informe o texto."},
		{"no limite exato", "abcde", 5, false, "abcde", ""},
		{"um acima do limite", "abcdef", 5, false, "", "O canal aceita até 5 caracteres; o texto tem 6."},
		{"conta caracteres, não bytes", "ççççç", 5, false, "ççççç", ""},
		{"acima do limite com acento", "çççççç", 5, false, "", "O canal aceita até 5 caracteres; o texto tem 6."},
		{"CRLF conta como um caractere", "a\r\nb", 3, false, "a\nb", ""},
		{"max zero não limita", strings.Repeat("a", 5000), 0, false, strings.Repeat("a", 5000), ""},
		{"e-mail bloqueado", "escreva para joao@nitrous.test", 100, true, "", "O canal não permite e-mail no texto. Remova-o e envie novamente."},
		{"site bloqueado", "veja https://exemplo.test/loja", 100, true, "", "O canal não permite endereço de site no texto. Remova-o e envie novamente."},
		{"e-mail liberado quando o canal permite", "joao@nitrous.test", 100, false, "joao@nitrous.test", ""},
		{"o limite vale antes do contato", "joao@nitrous.test", 5, true, "", "O canal aceita até 5 caracteres; o texto tem 17."},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			got, err := validarTexto("texto", c.texto, c.max, c.semContatos)
			if c.erro == "" {
				if err != nil || got != c.quer {
					t.Fatalf("got=%q err=%v, quero %q", got, err, c.quer)
				}
				return
			}
			e := erroDeTela(t, err, apperr.KindInvalid)
			if got != "" || e.Fields["texto"] != c.erro {
				t.Fatalf("got=%q fields=%v, quero erro %q", got, e.Fields, c.erro)
			}
		})
	}
}

func TestSituacaoDeAnuncio(t *testing.T) {
	casos := []struct {
		nome string
		a    AnuncioCanal
		quer string
	}{
		{"em ordem", AnuncioCanal{Vinculo: VinculoOK}, "ok"},
		{"pausado vale sobre tudo", AnuncioCanal{SyncPausada: true, Vinculo: VinculoDivergente, PrecoStatus: PrecoAbaixoMargem}, "sync_pausada"},
		{"conflito vale sobre sem vínculo e preço", AnuncioCanal{Vinculo: VinculoDivergente, PrecoStatus: PrecoDivergente}, "conflito"},
		{"sem vínculo vale sobre o preço", AnuncioCanal{Vinculo: VinculoSem, PrecoStatus: PrecoAbaixoMargem}, "precisa_vinculo"},
		{"abaixo da margem vale sobre divergente", AnuncioCanal{Vinculo: VinculoOK, PrecoStatus: PrecoAbaixoMargem}, "abaixo_margem"},
		{"preço divergente", AnuncioCanal{Vinculo: VinculoOK, PrecoStatus: PrecoDivergente}, "preco_divergente"},
		{"status de preço desconhecido não alerta", AnuncioCanal{Vinculo: VinculoOK, PrecoStatus: "novo"}, "ok"},
		{"vazio é ok", AnuncioCanal{}, "ok"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := situacaoDe(c.a); got != c.quer {
				t.Fatalf("situacaoDe = %q, quero %q", got, c.quer)
			}
		})
	}
}
