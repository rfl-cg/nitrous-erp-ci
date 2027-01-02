package liberacao

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/reqid"
)

func TestTabelaDePermissoesExisteNoCatalogo(t *testing.T) {
	var chaves []string
	for _, m := range perms.Catalogo {
		for _, p := range m.Itens {
			chaves = append(chaves, p.Chave)
		}
	}
	for chave := range PermissoesDaTabela() {
		existe := slices.Contains(chaves, chave)
		if strings.HasSuffix(chave, ".") {
			existe = slices.ContainsFunc(chaves, func(c string) bool { return strings.HasPrefix(c, chave) })
		}
		if !existe {
			t.Errorf("a tabela da liberação cita %q, que não está no catálogo de permissões", chave)
		}
	}
}

func TestServicoDaPermissao(t *testing.T) {
	for perm, quer := range map[string]string{
		// SAAS-03: só criar, editar, emitir, agir e usar contam e bloqueiam; ver, exportar, cancelar e o resto nunca
		"fiscal.notas.emitir":                          Fiscal,
		"fiscal.auxiliares.editar":                     Fiscal,
		"fiscal.notas.ver":                             "",
		"fiscal.notas.cancelar":                        "",
		"fiscal.nfse.exportar":                         "",
		"fiscal.pacote_contador":                       "",
		"fiscal.compras.importar":                      "",
		"vendas.vendas.criar":                          "",
		"canais.pedidos.faturar":                       "",
		"canais.anuncios.editar":                       VendasOnline,
		"rotas.ver":                                    "",
		"rotas.editar":                                 CRMRotas,
		"cadastros.carteira.editar":                    "", // carteira é da base
		"cadastros.clientes.ver":                       "",
		"marketing.promocoes.editar":                   Marketing,
		"marketing.promocoes.enviar":                   "",
		"marketing.bloqueios.editar":                   "",
		"config.canais.editar":                         "",
		"config.contabilidade":                         "",
		"ia.usar":                                      AssistenteIA,
		"ia.agir":                                      AssistenteIA,
		"ia.ver":                                       "",
		"agenda.editar":                                AgendaEquipe,
		"agenda.ver":                                   "",
		"fiscal.notas.criar|fiscal.nfse.criar":         Fiscal,
		"fiscal.notas.criar|vendas.vendas.ver":         "",
		"vendas.vendas.ver|fiscal.notas.criar":         "",
		"fiscal.notas.criar|rotas.editar":              "", // dois serviços diferentes
		"fiscal.notas.criar|fiscal.notas.ver":          "",
		"fiscal.notas.criar|fiscal.nfse.criar|x.criar": "",
		"": "",
	} {
		if got := ServicoDaPermissao(perm); got != quer {
			t.Errorf("%q = %q, esperava %q", perm, got, quer)
		}
	}
}

func TestDecidir(t *testing.T) {
	agora := time.Date(2030, 3, 10, 12, 0, 0, 0, time.UTC)
	passado, futuro := agora.Add(-time.Hour), agora.Add(time.Hour)
	s := &Service{Agora: func() time.Time { return agora }}
	lib := func(servico, origem string, ate *time.Time) []liberada { return []liberada{{servico, origem, ate}} }
	for nome, c := range map[string]struct {
		e      estado
		ok     bool
		motivo string
	}{
		"teste usa tudo":               {estado{situacao: "teste"}, true, MotivoTeste},
		"no plano":                     {estado{situacao: "ativa", modulos: []string{Fiscal}}, true, MotivoPlano},
		"todos os serviços":            {estado{situacao: "ativa", todos: true}, true, MotivoPlano},
		"fora do plano":                {estado{situacao: "ativa", modulos: []string{Marketing}}, false, MotivoForaDoPlano},
		"manual para tudo":             {estado{situacao: "ativa", liberacoes: lib(Todos, "manual", nil)}, true, MotivoLiberacao},
		"adicional do serviço":         {estado{situacao: "ativa", liberacoes: lib(Fiscal, "adicional", &futuro)}, true, MotivoLiberacao},
		"adicional de outro serviço":   {estado{situacao: "ativa", liberacoes: lib(Marketing, "adicional", nil)}, false, MotivoForaDoPlano},
		"liberação vencida":            {estado{situacao: "ativa", liberacoes: lib(Fiscal, "manual", &passado)}, false, MotivoForaDoPlano},
		"cupom registrado":             {estado{situacao: "ativa", liberacoes: lib(Fiscal, "cupom", nil)}, true, MotivoCupom},
		"atraso suspende o plano":      {estado{situacao: "ativa", cobranca: "atrasada", todos: true}, false, MotivoAtraso},
		"atraso suspende o adicional":  {estado{situacao: "ativa", cobranca: "atrasada", liberacoes: lib(Fiscal, "adicional", nil)}, false, MotivoAtraso},
		"atraso não suspende a manual": {estado{situacao: "ativa", cobranca: "atrasada", liberacoes: lib(Todos, "manual", nil)}, true, MotivoLiberacao},
		"atraso fora do plano":         {estado{situacao: "ativa", cobranca: "atrasada"}, false, MotivoForaDoPlano},
	} {
		if ok, motivo := s.decidir(context.Background(), c.e, Fiscal); ok != c.ok || motivo != c.motivo {
			t.Errorf("%s: %v %s, esperava %v %s", nome, ok, motivo, c.ok, c.motivo)
		}
	}
	fora := estado{situacao: "ativa"}
	s.Cupom = func(context.Context, string) (bool, error) { return true, nil }
	if ok, m := s.decidir(context.Background(), fora, Fiscal); !ok || m != MotivoCupom {
		t.Errorf("gancho do cupom: %v %s", ok, m)
	}
	s.Cupom = func(context.Context, string) (bool, error) { return false, errors.New("fora do ar") }
	if ok, m := s.decidir(context.Background(), fora, Fiscal); !ok || m != MotivoIndisponivel {
		t.Errorf("falha do cupom libera: %v %s", ok, m)
	}
}

func TestPodeServicoDesconhecido(t *testing.T) {
	s := &Service{Agora: time.Now} // sem banco: não pode ser consultado
	for _, servico := range []string{"", "base", "inventado", Todos} {
		if ok, m := s.Pode(context.Background(), servico); !ok || m != MotivoBase {
			t.Errorf("%q: %v %s", servico, ok, m)
		}
	}
}

func TestObservarContaSemBancoELimitaAFila(t *testing.T) {
	agora := time.Date(2031, 1, 1, 2, 30, 0, 0, time.UTC)   // ainda 31/12 em Brasília
	s := &Service{Agora: func() time.Time { return agora }} // sem banco: Observar não o consulta
	empresa := uuid.New()
	ctxDe := func(p authctx.Principal) context.Context { return authctx.With(context.Background(), p) }
	s.Observar(context.Background(), "fiscal.notas.emitir")                                                           // sem sessão
	s.Observar(ctxDe(authctx.Principal{Tipo: "usuario"}), "fiscal.notas.emitir")                                      // sem empresa
	s.Observar(ctxDe(authctx.Principal{TenantID: empresa}), "vendas.vendas.criar")                                    // base
	s.Observar(ctxDe(authctx.Principal{TenantID: empresa, Suporte: &authctx.SessaoSuporte{}}), "fiscal.notas.emitir") // suporte
	if len(s.fila.itens) != 0 {
		t.Fatalf("não deveria contar: %v", s.fila.itens)
	}
	for _, p := range []authctx.Principal{
		{TenantID: empresa, Tipo: "usuario", Canal: "api"}, {TenantID: empresa, Tipo: "usuario", Canal: "api"},
		{TenantID: empresa, Tipo: "chave_api", Canal: "mcp"}, {TenantID: empresa, Tipo: "sistema", Canal: "agendador"},
	} {
		s.Observar(ctxDe(p), "fiscal.notas.emitir")
	}
	for canal, n := range map[string]int64{canalHTTP: 2, canalMCP: 1, canalRotina: 1} {
		if c := s.fila.itens[chave{empresa, Fiscal, canal, "2030-12-31"}]; c.n != n {
			t.Errorf("%s: %d, esperava %d (%v)", canal, c.n, n, s.fila.itens)
		}
	}
	for i := range TetoFila + 10 {
		s.fila.somar(chave{empresa, Fiscal, canalHTTP, strconv.Itoa(i)}, contagem{n: 1, primeiro: agora, ultimo: agora})
	}
	if len(s.fila.itens) != TetoFila || s.fila.descartadas != 13 {
		t.Fatalf("fila %d, descartadas %d", len(s.fila.itens), s.fila.descartadas)
	}
}

// SAAS-03: cada permissão do catálogo sob um prefixo mapeado, com a resposta escrita. Permissão nova num desses prefixos reprova aqui
// até alguém decidir se ela bloqueia.
func TestBloqueioPorPermissaoDoCatalogo(t *testing.T) {
	const bloqueia, nunca = true, false
	esperado := map[string]bool{
		"agenda.atribuir": nunca, "agenda.editar": bloqueia, "agenda.equipe.ver": nunca, "agenda.ver": nunca,
		"canais.anuncios.editar": bloqueia, "canais.anuncios.publicar": nunca, "canais.anuncios.ver": nunca, "canais.configurar": nunca,
		"canais.pedidos.etiquetar": nunca, "canais.pedidos.faturar": nunca, "canais.pedidos.ver": nunca, "canais.perguntas.responder": nunca,
		"canais.perguntas.ver": nunca, "canais.repasses.conciliar": nunca, "canais.repasses.ver": nunca, "canais.sincronizar": nunca,
		"canais.ver": nunca, "conversas.responder": nunca, "conversas.ver": nunca,
		"fiscal.auxiliares.criar": bloqueia, "fiscal.auxiliares.editar": bloqueia, "fiscal.auxiliares.excluir": nunca, "fiscal.notas.editar": bloqueia,
		"fiscal.notas.excluir": nunca, "fiscal.nfse.excluir": nunca, "fiscal.certificado.editar": bloqueia,
		"fiscal.mdfe.emitir": bloqueia, "fiscal.nfse.criar": bloqueia,
		"fiscal.nfse.editar": bloqueia, "fiscal.nfse.emitir": bloqueia,
		"fiscal.notas.criar": bloqueia, "fiscal.notas.emitir": bloqueia,
		"ia.agir": bloqueia, "ia.usar": bloqueia,
		"marketing.campanhas.editar": bloqueia, "marketing.campanhas.ver": nunca, "marketing.fidelidade.editar": bloqueia,
		"marketing.fidelidade.resgatar": nunca, "marketing.fidelidade.ver": nunca, "marketing.promocoes.editar": bloqueia,
		"marketing.promocoes.enviar": nunca, "marketing.promocoes.ver": nunca,
		"prospeccao.editar": bloqueia, "prospeccao.ver": nunca, "rotas.editar": bloqueia, "rotas.ver": nunca, "rotas.visitar": nunca,
	}
	vistas := map[string]bool{}
	for _, m := range perms.Catalogo {
		for _, p := range m.Itens {
			if servicoDe(p.Chave) == "" {
				continue
			}
			vistas[p.Chave] = true
			quer, ok := esperado[p.Chave]
			if !ok {
				t.Errorf("%q está sob um prefixo mapeado e não tem resposta na tabela", p.Chave)
				continue
			}
			if got := ServicoDaPermissao(p.Chave) != ""; got != quer {
				t.Errorf("%q: bloqueia = %v, esperava %v", p.Chave, got, quer)
			}
		}
	}
	for chave := range esperado {
		if !vistas[chave] {
			t.Errorf("a tabela cita %q, que não é permissão de serviço no catálogo", chave)
		}
	}
}

// CON-69A: a contagem é de usos. As várias conferências de uma operação somam um, por serviço.
func TestObservarContaUmUsoPorOperacao(t *testing.T) {
	agora := time.Date(2031, 1, 1, 12, 0, 0, 0, time.UTC)
	relogio := agora
	s := &Service{Agora: func() time.Time { return relogio }}
	empresa := uuid.New()
	ctx := authctx.With(context.Background(), authctx.Principal{TenantID: empresa, Tipo: "usuario", Canal: "api"})
	primeira, segunda := reqid.Com(ctx, "operacao-1"), reqid.Com(ctx, "operacao-2")
	s.Observar(primeira, "fiscal.notas.criar")
	s.Observar(primeira, "fiscal.notas.emitir")
	s.Observar(primeira, "rotas.editar")
	s.Observar(segunda, "fiscal.notas.emitir")
	for servico, n := range map[string]int64{Fiscal: 2, CRMRotas: 1} {
		if c := s.fila.itens[chave{empresa, servico, canalHTTP, "2031-01-01"}]; c.n != n {
			t.Errorf("%s: %d, esperava %d (%v)", servico, c.n, n, s.fila.itens)
		}
	}
	// o código repetido por quem chama volta a contar no minuto seguinte
	relogio = agora.Add(time.Minute)
	s.Observar(primeira, "fiscal.notas.emitir")
	if c := s.fila.itens[chave{empresa, Fiscal, canalHTTP, "2031-01-01"}]; c.n != 3 {
		t.Errorf("mesmo código um minuto depois: %d, esperava 3", c.n)
	}
}
