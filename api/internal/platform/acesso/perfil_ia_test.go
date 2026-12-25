package acesso

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

func TestAcessoPERM36(t *testing.T) {
	for _, nega := range []bool{true, false} {
		r := RegraIA{Tipo: "grupo", Modulos: []string{"vendas"}, Dias: 60}
		if nega {
			r.Negados = []string{"vendas"}
		}
		f := compilarIA([]RegraIA{r, {Tipo: "empresa", Modulos: []string{"vendas"}, Dias: 30}, {Tipo: "usuario", Modulos: []string{"financeiro"}}})
		if f.permite("vendas", false) == nega || f.permite("financeiro", false) || f.Dias != 30 {
			t.Fatal(f)
		}
	}
}
func TestIAPerfilCompat(t *testing.T) {
	ctx := context.Background()
	if PerfilIADe(ctx) != nil || MoldarParaIA(ctx) != ctx || ExigirFerramentaIA(ctx, IATipoFerramenta, "desconhecida") != nil {
		t.Fatal("compat alterado")
	}
	ctx = authctx.With(ctx, authctx.Principal{AcessoModos: map[string]string{"ia": "ativo"}, PerfilIA: compilarIA(nil)})
	if ExigirFerramentaIA(ctx, IATipoFerramenta, "desconhecida") == nil {
		t.Fatal("permitiu ferramenta desconhecida")
	}
}

func TestAcessoPERM40(t *testing.T) {
	for _, dias := range []int{1, 45, 365} {
		f := compilarIA([]RegraIA{{Tipo: "empresa", Dias: 365}, {Tipo: "usuario", Dias: dias}})
		if f.Dias != dias {
			t.Fatal(f.Dias)
		}
	}
	if compilarIA(nil).Dias != 90 {
		t.Fatal("retenção padrão")
	}
}

func TestAcessoPERM37Canais(t *testing.T) {
	restaurar(t)
	for _, c := range []string{CanalIAApp, CanalIAVoz, CanalIAWhatsApp, CanalIAMCP} {
		if !slices.Contains(CanaisIA, c) {
			t.Fatalf("canal %s ausente em CanaisIA", c)
		}
	}
	// herança padrão libera todos os canais
	padrao := compilarIA(nil)
	for _, c := range CanaisIA {
		if !padrao.PermiteCanal(c) {
			t.Fatalf("padrão negou %s", c)
		}
	}
	// teto da empresa e grupo de restrição vencem o ajuste individual; grupo papel aceita ajuste «liga»
	tetoEmpresa := compilarIA([]RegraIA{
		{Tipo: "empresa", SemCanais: []string{CanalIAWhatsApp}},
		{Tipo: "usuario", Canais: []string{CanalIAWhatsApp}},
	})
	if tetoEmpresa.PermiteCanal(CanalIAWhatsApp) {
		t.Fatal("ajuste individual passou por cima da empresa")
	}
	restricao := compilarIA([]RegraIA{
		{Tipo: "grupo", Restricao: true, SemCanais: []string{CanalIAMCP}},
		{Tipo: "usuario", Canais: []string{CanalIAMCP}},
	})
	if restricao.PermiteCanal(CanalIAMCP) {
		t.Fatal("ajuste individual passou por cima de grupo de restrição")
	}
	papelComLiga := compilarIA([]RegraIA{
		{Tipo: "grupo", SemCanais: []string{CanalIAWhatsApp}},
		{Tipo: "usuario", Canais: []string{CanalIAWhatsApp}},
	})
	if !papelComLiga.PermiteCanal(CanalIAWhatsApp) || !papelComLiga.PermiteCanal(CanalIAApp) {
		t.Fatal("ajuste individual não desfez negação de grupo papel ou cortou outro canal")
	}

	// canal no contexto
	if CanalIADe(context.Background()) != CanalIAApp {
		t.Fatal("canal padrão deveria ser app")
	}
	if CanalIADe(ComCanalIA(context.Background(), CanalIAWhatsApp)) != CanalIAWhatsApp {
		t.Fatal("ComCanalIA não preservou whatsapp")
	}

	// modos compat, sombra e ativo para ExigirCanalIA e ConferirCanalMCP
	negado := compilarIA([]RegraIA{{Tipo: "grupo", SemCanais: []string{CanalIAVoz, CanalIAMCP}}})
	uid := uuid.New()
	tid := uuid.New()
	loja := uuid.New()

	ctxCompat := authctx.With(context.Background(), authctx.Principal{TenantID: tid, UserID: uid, LojaID: loja, Tipo: "usuario", PerfilIA: negado})
	if err := ExigirCanalIA(ctxCompat, CanalIAVoz); err != nil {
		t.Fatalf("compat bloqueou voz: %v", err)
	}
	if err := ExigirCanalMCP(ctxCompat); err != nil {
		t.Fatalf("compat bloqueou mcp: %v", err)
	}

	antes := DivergenciasSombraTotal()[[2]string{"ia", MotivoSombraMaisRestrita}]
	ctxSombra := authctx.With(context.Background(), authctx.Principal{TenantID: tid, UserID: uid, LojaID: loja, Tipo: "usuario", AcessoModos: map[string]string{"ia": "sombra"}, PerfilIA: negado})
	if err := ExigirCanalIA(ctxSombra, CanalIAVoz); err != nil {
		t.Fatalf("sombra bloqueou voz: %v", err)
	}
	if err := ExigirCanalMCP(ctxSombra); err != nil {
		t.Fatalf("sombra bloqueou mcp: %v", err)
	}
	if depois := DivergenciasSombraTotal()[[2]string{"ia", MotivoSombraMaisRestrita}]; depois < antes+2 {
		t.Fatalf("sombra não contou divergências de canal: antes=%d depois=%d", antes, depois)
	}

	ctxAtivo := authctx.With(context.Background(), authctx.Principal{TenantID: tid, UserID: uid, LojaID: loja, Tipo: "usuario", AcessoModos: map[string]string{"ia": "ativo"}, PerfilIA: negado})
	if err := ExigirCanalIA(ctxAtivo, CanalIAApp); err != nil {
		t.Fatalf("ativo bloqueou app liberado: %v", err)
	}
	if err := ExigirCanalIA(ctxAtivo, CanalIAVoz); err == nil {
		t.Fatal("ativo liberou voz negada")
	} else if e, ok := apperr.As(err); !ok || e.Code != "canal_ia_fora_do_perfil" {
		t.Fatalf("código inesperado para voz: %v", err)
	}
	d, err := ConferirCanalMCP(authctx.Atual(ctxAtivo), negado, loja)
	if err == nil || !d.Negado || d.Codigo != ContextoCanal {
		t.Fatalf("ConferirCanalMCP ativo: d=%+v err=%v", d, err)
	}
	if e, ok := apperr.As(err); !ok || e.Code != "contexto_negado" {
		t.Fatalf("ConferirCanalMCP deveria devolver contexto_negado: %v", err)
	}
	if err := ExigirCanalMCP(ctxAtivo); err == nil {
		t.Fatal("ExigirCanalMCP ativo liberou mcp negado")
	}

	// ForcarCompat anula o bloqueio ativo
	ForcarCompat(true)
	t.Cleanup(func() { ForcarCompat(false) })
	if err := ExigirCanalIA(ctxAtivo, CanalIAVoz); err != nil {
		t.Fatalf("ForcarCompat não liberou voz: %v", err)
	}
	if err := ExigirCanalMCP(ctxAtivo); err != nil {
		t.Fatalf("ForcarCompat não liberou mcp: %v", err)
	}
}
