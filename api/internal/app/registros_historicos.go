package app

import (
	"context"

	"github.com/google/uuid"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/estoque"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/notasservico"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/registros"
	"nitrous/api/internal/vendas"
)

// historicosDosRegistros liga a central de registros ao histórico de cada módulo, por tipo de objeto do audit_log (REG-05): o antes
// e depois sai sempre da função do módulo, com a permissão, a loja e os campos restritos dela.
func historicosDosRegistros(it *itens.Service, cad *cadastros.Service, ven *vendas.Service, est *estoque.Service, fin *financeiro.Service, nf *notas.Service, nfse *notasservico.Service) map[string]registros.Historico {
	item := func(tipo itens.Tipo) registros.Historico {
		return func(ctx context.Context, _ string, id uuid.UUID) ([]audit.Evento, error) {
			return it.Eventos(ctx, tipo, id)
		}
	}
	pessoa := func(papel cadastros.Papel) registros.Historico {
		return func(ctx context.Context, _ string, id uuid.UUID) ([]audit.Evento, error) {
			return cad.Eventos(ctx, papel, id)
		}
	}
	so := func(f func(context.Context, uuid.UUID) ([]audit.Evento, error)) registros.Historico {
		return func(ctx context.Context, _ string, id uuid.UUID) ([]audit.Evento, error) { return f(ctx, id) }
	}
	return map[string]registros.Historico{
		"produto":        item("produto"),
		"servico":        item("servico"),
		"cliente":        pessoa("cliente"),
		"fornecedor":     pessoa("fornecedor"),
		"transportadora": pessoa("transportadora"),
		"funcionario":    so(cad.EventosFuncionario),
		"pedido": func(ctx context.Context, etapa string, id uuid.UUID) ([]audit.Evento, error) {
			return ven.Eventos(ctx, etapa, id)
		},
		"compra": so(est.EventosCompra),
		"lancamento": func(ctx context.Context, tipo string, id uuid.UUID) ([]audit.Evento, error) {
			return fin.Eventos(ctx, tipo, id)
		},
		"boleto": so(fin.EventosBoleto),
		"nota_fiscal": func(ctx context.Context, _ string, id uuid.UUID) ([]audit.Evento, error) {
			return nf.Eventos(ctx, 0, id)
		},
		"nota_servico": so(nfse.Eventos),
	}
}
