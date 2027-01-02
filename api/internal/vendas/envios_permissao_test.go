package vendas

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// SEG-45: enviar orçamento ou venda ao cliente exige editar a etapa; só «ver» não basta. O Service vem sem banco: a conferência de
// permissão tem de vir antes de qualquer consulta (se vier depois, quem passa da checagem cai no s.db nulo, e o teste trata isso como «passou»).
func TestEnviarPedidoExigeEditar(t *testing.T) {
	casos := []struct {
		nome   string
		etapa  string
		perms  []string
		barrou bool
	}{
		{"só vê orçamentos", Orcamento, []string{"vendas.orcamentos.ver"}, true},
		{"só vê vendas", Venda, []string{"vendas.vendas.ver"}, true},
		{"vê e cria orçamentos", Orcamento, []string{"vendas.orcamentos.ver", "vendas.orcamentos.criar"}, true},
		{"edita vendas, envia orçamento", Orcamento, []string{"vendas.orcamentos.ver", "vendas.vendas.editar"}, true},
		{"edita orçamentos, envia venda", Venda, []string{"vendas.vendas.ver", "vendas.orcamentos.editar"}, true},
		{"sem nenhuma", Venda, nil, true},
		{"edita orçamentos", Orcamento, []string{"vendas.orcamentos.ver", "vendas.orcamentos.editar"}, false},
		{"edita vendas", Venda, []string{"vendas.vendas.ver", "vendas.vendas.editar"}, false},
	}
	for _, c := range casos {
		for _, canal := range []string{"email", "whatsapp"} {
			t.Run(c.nome+"/"+canal, func(t *testing.T) {
				ctx := authctx.With(context.Background(), authctx.Principal{Perms: c.perms})
				var s Service
				passou, err := enviarSemBanco(ctx, &s, c.etapa, canal)
				e, ok := apperr.As(err)
				proibido := ok && e.Kind == apperr.KindForbidden
				if c.barrou && !proibido {
					t.Fatalf("esperava 403 (proibido), veio %v", err)
				}
				if !c.barrou && (proibido || !passou) {
					t.Fatalf("a permissão devia bastar e seguir para o banco; erro: %v, passou: %v", err, passou)
				}
			})
		}
	}
}

// enviarSemBanco chama Enviar num Service sem banco: passar da checagem de permissão derruba no s.db nulo (passou = true).
func enviarSemBanco(ctx context.Context, s *Service, etapa, canal string) (passou bool, err error) {
	defer func() {
		if recover() != nil {
			passou = true
		}
	}()
	_, err = s.Enviar(ctx, etapa, []uuid.UUID{uuid.New()}, EnviarInput{CanalVenda: canal})
	return false, err
}
