package acesso

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// confirmadorFalso é o iam.Service dos testes de unidade: devolve a configuração pronta e conta as chamadas.
type confirmadorFalso struct {
	cfg        map[string]ConfigConfirmacao
	lidas      atomic.Int64
	conferidas atomic.Int64
	err        error
}

func (c *confirmadorFalso) ConfigConfirmacao(context.Context) (map[string]ConfigConfirmacao, error) {
	c.lidas.Add(1)
	return c.cfg, c.err
}

func (c *confirmadorFalso) ConferirConfirmacao(_ context.Context, e Exigencia) error {
	c.conferidas.Add(1)
	if e.Prova == "ok" {
		return nil
	}
	return &ErroConfirmacao{Desafio: uuid.New(), Acao: e.Acao, Metodos: []string{e.Config.Metodo}, ValidadeS: 300, Msg: "falta a prova"}
}

func registrarFalso(t *testing.T, cfg map[string]ConfigConfirmacao) *confirmadorFalso {
	t.Helper()
	f := &confirmadorFalso{cfg: cfg}
	RegistrarConfirmador(f)
	LimparCacheConfirmacao()
	t.Cleanup(func() {
		RegistrarConfirmador(nil)
		ForcarCompat(false)
		LimparCacheConfirmacao()
	})
	return f
}

func usuario(modos map[string]string, perms ...string) authctx.Principal {
	return authctx.Principal{TenantID: uuid.New(), UserID: uuid.New(), Tipo: "usuario", Perms: perms, PoliticaVersao: 7, AcessoModos: modos}
}

func TestAcessoPERM19Unidade(t *testing.T) {
	cfg := map[string]ConfigConfirmacao{"fiscal.notas.cancelar": {Metodo: MetodoSenha}, "config.grupos": {Metodo: MetodoApp}}
	ctx := context.Background()

	t.Run("compat não lê configuração nem pede nada", func(t *testing.T) {
		f := registrarFalso(t, cfg)
		for _, modos := range []map[string]string{nil, {}} {
			p := usuario(modos, "*")
			if err := ConfirmarRota(ctx, p, "fiscal.notas.cancelar", PedidoRota{}); err != nil {
				t.Fatalf("compat: %v", err)
			}
			if a, ok, err := ConfirmacaoDoAgente(authctx.With(ctx, p), "fiscal.notas.cancelar"); a != "" || ok || err != nil {
				t.Fatalf("compat MCP: %q %v %v", a, ok, err)
			}
		}
		if f.lidas.Load() != 0 || f.conferidas.Load() != 0 {
			t.Fatalf("compat não toca o confirmador: lidas=%d conferidas=%d", f.lidas.Load(), f.conferidas.Load())
		}
	})

	t.Run("módulo em compat explícito vence o coringa ativo", func(t *testing.T) {
		f := registrarFalso(t, cfg)
		p := usuario(map[string]string{"*": "ativo", "fiscal": "compat"}, "*")
		if err := ConfirmarRota(ctx, p, "fiscal.notas.cancelar", PedidoRota{}); err != nil {
			t.Fatalf("fiscal em compat: %v", err)
		}
		if f.conferidas.Load() != 0 {
			t.Fatal("fiscal em compat não confere nada")
		}
		if err := ConfirmarRota(ctx, p, "config.grupos", PedidoRota{}); err == nil {
			t.Fatal("config herda o coringa ativo e deveria pedir")
		}
	})

	t.Run("ativo sem prova pede, com prova passa", func(t *testing.T) {
		registrarFalso(t, cfg)
		p := usuario(map[string]string{"fiscal": "ativo"}, "*")
		var pedir *ErroConfirmacao
		if err := ConfirmarRota(ctx, p, "fiscal.notas.cancelar", PedidoRota{}); !errors.As(err, &pedir) || pedir.Acao != "fiscal.notas.cancelar" {
			t.Fatalf("esperava o desafio: %v", err)
		}
		if err := ConfirmarRota(ctx, p, "fiscal.notas.cancelar", PedidoRota{Prova: "ok"}); err != nil {
			t.Fatalf("com prova: %v", err)
		}
		if err := ConfirmarRota(ctx, p, "fiscal.notas.emitir", PedidoRota{}); err != nil {
			t.Fatalf("ação que a empresa não protege: %v", err)
		}
	})

	t.Run("consulta (GET) não pede; só a exportação pede na leitura", func(t *testing.T) {
		registrarFalso(t, map[string]ConfigConfirmacao{"fiscal.notas.cancelar": {Metodo: MetodoSenha}, "cadastros.clientes.exportar": {Metodo: MetodoCodigo}})
		p := usuario(map[string]string{"fiscal": "ativo", "clientes": "ativo"}, "*")
		if err := ConfirmarRota(ctx, p, "fiscal.notas.cancelar", PedidoRota{Leitura: true}); err != nil {
			t.Fatalf("GET de uma ação de mudança não pede nada: %v", err)
		}
		var pedir *ErroConfirmacao
		if err := ConfirmarRota(ctx, p, "cadastros.clientes.exportar", PedidoRota{Leitura: true}); !errors.As(err, &pedir) {
			t.Fatalf("a exportação por GET pede a confirmação: %v", err)
		}
	})

	t.Run("quem não tem a permissão não recebe pedido de código", func(t *testing.T) {
		f := registrarFalso(t, cfg)
		p := usuario(map[string]string{"fiscal": "ativo"}, "vendas.*")
		if err := ConfirmarRota(ctx, p, "fiscal.notas.cancelar", PedidoRota{}); err != nil {
			t.Fatalf("sem permissão segue para a recusa de sempre: %v", err)
		}
		if f.conferidas.Load() != 0 {
			t.Fatal("não deveria abrir desafio")
		}
	})

	t.Run("alternativas: vale a que a pessoa tem e a empresa protege", func(t *testing.T) {
		registrarFalso(t, cfg)
		p := usuario(map[string]string{"fiscal": "ativo"}, "fiscal.notas.cancelar")
		var pedir *ErroConfirmacao
		if err := ConfirmarRota(ctx, p, "fiscal.notas.emitir|fiscal.notas.cancelar", PedidoRota{}); !errors.As(err, &pedir) {
			t.Fatalf("a|b: %v", err)
		}
		if a, ok, _ := ConfirmacaoDoAgente(authctx.With(ctx, p), "fiscal.notas.ver&fiscal.notas.cancelar"); !ok || a != "fiscal.notas.cancelar" {
			t.Fatalf("a&b no MCP: %q %v", a, ok)
		}
	})

	t.Run("chave de API e OAuth não confirmam", func(t *testing.T) {
		registrarFalso(t, cfg)
		for _, tipo := range []string{"chave_api", "oauth", "contador"} {
			p := usuario(map[string]string{"fiscal": "ativo"}, "*")
			p.Tipo = tipo
			err := ConfirmarRota(ctx, p, "fiscal.notas.cancelar", PedidoRota{Prova: "ok"})
			if e, ok := apperr.As(err); !ok || e.Kind != apperr.KindForbidden || e.Code != CodigoConfirmacaoHumana {
				t.Fatalf("%s: %v", tipo, err)
			}
		}
	})

	t.Run("sombra só registra a divergência e aplica a compat", func(t *testing.T) {
		restaurar(t)
		registrarFalso(t, cfg)
		antes := DivergenciasSombraTotal()[[2]string{"fiscal", MotivoSombraConfirmacao}]
		p := usuario(map[string]string{"fiscal": "sombra"}, "*")
		if err := ConfirmarRota(ctx, p, "fiscal.notas.cancelar", PedidoRota{}); err != nil {
			t.Fatalf("sombra não exige: %v", err)
		}
		if a, ok, _ := ConfirmacaoDoAgente(authctx.With(ctx, p), "fiscal.notas.cancelar"); ok || a != "" {
			t.Fatal("sombra não converte o agente em aprovação")
		}
		if depois := DivergenciasSombraTotal()[[2]string{"fiscal", MotivoSombraConfirmacao}]; depois != antes+2 {
			t.Fatalf("divergências: %d → %d (esperava +2)", antes, depois)
		}
	})

	t.Run("forçar compat ignora a configuração", func(t *testing.T) {
		f := registrarFalso(t, cfg)
		ForcarCompat(true)
		p := usuario(map[string]string{"fiscal": "ativo"}, "*")
		if err := ConfirmarRota(ctx, p, "fiscal.notas.cancelar", PedidoRota{}); err != nil || f.lidas.Load() != 0 {
			t.Fatalf("NITROUS_ACESSO_FORCAR_COMPAT: %v lidas=%d", err, f.lidas.Load())
		}
	})

	t.Run("a configuração vale pela versão da política", func(t *testing.T) {
		f := registrarFalso(t, cfg)
		p := usuario(map[string]string{"fiscal": "ativo"}, "*")
		for range 3 {
			_ = ConfirmarRota(ctx, p, "fiscal.notas.cancelar", PedidoRota{})
		}
		if f.lidas.Load() != 1 {
			t.Fatalf("mesma versão lê uma vez: %d", f.lidas.Load())
		}
		p.PoliticaVersao++
		_ = ConfirmarRota(ctx, p, "fiscal.notas.cancelar", PedidoRota{})
		if f.lidas.Load() != 2 {
			t.Fatalf("versão nova relê: %d", f.lidas.Load())
		}
		p.PoliticaVersao = 0 // principal montado à mão não usa o cache
		_ = ConfirmarRota(ctx, p, "fiscal.notas.cancelar", PedidoRota{})
		_ = ConfirmarRota(ctx, p, "fiscal.notas.cancelar", PedidoRota{})
		if f.lidas.Load() != 4 {
			t.Fatalf("sem versão não há cache: %d", f.lidas.Load())
		}
	})

	t.Run("erro ao ler a configuração recusa (nunca libera por falha)", func(t *testing.T) {
		f := registrarFalso(t, cfg)
		f.err = errors.New("banco fora")
		p := usuario(map[string]string{"fiscal": "ativo"}, "*")
		if err := ConfirmarRota(ctx, p, "fiscal.notas.cancelar", PedidoRota{}); err == nil {
			t.Fatal("falha de leitura não pode liberar a ação")
		}
		if _, _, err := ConfirmacaoDoAgente(authctx.With(ctx, p), "fiscal.notas.cancelar"); err == nil {
			t.Fatal("falha de leitura não pode liberar o agente")
		}
	})
}

func TestAcessoPERM19Metodos(t *testing.T) {
	if !(Forca(MetodoSenha) < Forca(MetodoCodigo) && Forca(MetodoCodigo) < Forca(MetodoApp) && Forca(MetodoSegundaPessoa) == 0) {
		t.Fatal("a ordem de força é senha < código < aplicativo, e segunda pessoa não entra")
	}
	for _, m := range []string{"senha", "codigo", "app", "segunda_pessoa"} {
		if !MetodoValido(m) {
			t.Errorf("%s deveria ser válido", m)
		}
	}
	if MetodoValido("") || MetodoValido("sms") {
		t.Fatal("método desconhecido")
	}
	if got := permsDaExpressao("a|b&c"); len(got) != 3 || got[0] != "a" || got[2] != "c" {
		t.Fatalf("permsDaExpressao: %v", got)
	}
	vistos := map[Acao]bool{}
	for _, a := range AcoesPerigosas() {
		if vistos[a.Acao] || !AcaoPerigosaValida(string(a.Acao)) || !MetodoValido(a.MetodoSugerido) {
			t.Errorf("catálogo inválido: %+v", a)
		}
		vistos[a.Acao] = true
	}
	if AcaoPerigosaValida("vendas.vendas.ver") {
		t.Fatal("só as ações do catálogo valem")
	}
}
