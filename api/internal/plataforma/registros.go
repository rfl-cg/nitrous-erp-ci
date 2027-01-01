package plataforma

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/registros"
)

// A central de registros do dono: conferir quem é e registrar a leitura ficam aqui; a consulta é a de internal/registros (a
// mesma que responde à empresa).

// Registros é a lista entre empresas.
func (s *Service) Registros(ctx context.Context, f registros.FiltroRegistros) (registros.PaginaRegistros, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return registros.PaginaRegistros{}, err
	}
	s.auditarRegistros(ctx, d, f.Empresa, "")
	return s.registros.ConsoleListar(ctx, f)
}

// RegistrosResumo são os números do período.
func (s *Service) RegistrosResumo(ctx context.Context, f registros.FiltroRegistros) (registros.ResumoRegistros, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return registros.ResumoRegistros{}, err
	}
	s.auditarRegistros(ctx, d, f.Empresa, "")
	return s.registros.ConsoleResumo(ctx, f)
}

// RegistrosOperacao é o caminho de uma operação.
func (s *Service) RegistrosOperacao(ctx context.Context, operacao, empresa string) (registros.CaminhoOperacao, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return registros.CaminhoOperacao{}, err
	}
	s.auditarRegistros(ctx, d, empresa, operacao)
	return s.registros.ConsoleOperacao(ctx, operacao, empresa)
}

// auditarRegistros registra a leitura com a empresa filtrada e a operação aberta (uma vez por combinação a cada intervalo).
func (s *Service) auditarRegistros(ctx context.Context, d Dono, empresa, operacao string) {
	id, _ := uuid.Parse(empresa)
	var dados map[string]any
	if operacao != "" {
		dados = map[string]any{"operacao": operacao}
	}
	s.auditarLeituraDe(ctx, d, "registros", id, dados)
}

// ExportarRegistros gera o CSV e registra a exportação no registro do console.
func (s *Service) ExportarRegistros(ctx context.Context, f registros.FiltroRegistros) (registros.Exportacao, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return registros.Exportacao{}, err
	}
	out, err := s.registros.ConsoleExportar(ctx, f)
	if err != nil {
		return registros.Exportacao{}, err
	}
	// o texto da busca não vai para o registro: o dono pode ter digitado qualquer coisa
	empresa, _ := uuid.Parse(f.Empresa)
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return s.auditarTx(ctx, tx, d, Acao{Nome: "registros.exportar", AlvoTipo: "registros", EmpresaID: empresa,
			Dados: map[string]any{"de": f.De, "ate": f.Ate, "tipo": f.Tipo, "area": f.Area, "gravidade": f.Gravidade, "linhas": out.Linhas, "cortado": out.Cortado}})
	})
	return out, err
}
