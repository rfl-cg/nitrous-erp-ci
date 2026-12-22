package relatorios

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/platform/acessolog"
)

// protegerSaida passa a tabela pelo guarda único de exportação (aprovacao.ProtegerSaida): motivo, aprovação presa ao conteúdo e marca.
// Vale para a tela, a exportação, o PDF e o relatório agendado (que roda com as regras de quem agendou).
func (s *Service) protegerSaida(ctx context.Context, p Pedido, t Tabela) (Tabela, error) {
	origem, err := aprovacao.NewService(s.db).ProtegerSaida(ctx, aprovacao.Saida{Modulo: "relatorios", Titulo: t.Titulo, Cabecalho: t.Cabecalho,
		Linhas: t.Linhas, Total: p.totalRelatorio, Motivo: p.MotivoExportacao, Pedir: p.pedirAprovacao, Agendada: agendada(ctx), Impressao: p.impressao})
	if err != nil {
		return Tabela{}, err
	}
	t.origem = origem
	return t, nil
}

// ImpressaoAutorizada é a resposta da autorização de impressão: o texto que a tela desenha no rodapé e na diagonal de cada folha.
type ImpressaoAutorizada struct {
	Origem string `json:"origem" doc:"Pessoa, empresa, data e identificação, como no PDF; vazio quando a empresa não pede identificação"`
}

// AutorizarImpressao (PRINT-02) passa a impressão pelo navegador pelo mesmo guarda da exportação (motivo, aprovação presa ao mesmo
// conteúdo, identificação) e registra o ato na trilha de acesso como impressão.
func (s *Service) AutorizarImpressao(ctx context.Context, id string, p Pedido) (ImpressaoAutorizada, error) {
	p.impressao = true
	t, err := s.Tabela(ctx, id, p)
	if errors.Is(err, errGrandeParaImprimir) && p.PerPage > 0 { // PRINT-03: a tela disse qual é a página dela
		t, err = s.paginaParaImprimir(ctx, id, p, err)
	}
	if err != nil {
		return ImpressaoAutorizada{}, err
	}
	return s.registrarImpressao(ctx, t)
}

// paginaParaImprimir autoriza só a página que está na tela, de um relatório grande demais para sair inteiro. Os limites de motivo e de
// aprovação seguem contando o relatório inteiro; acima do limite de aprovação não há pedido que cubra o que não se exporta, e a
// recusa é a mesma do relatório grande.
func (s *Service) paginaParaImprimir(ctx context.Context, id string, p Pedido, grande error) (Tabela, error) {
	r, err := s.consultar(ctx, id, p, false)
	if err != nil {
		return Tabela{}, err
	}
	var cfg aprovacao.ConfigSaida
	if err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) { cfg, e = aprovacao.PoliticaDaTela(ctx, tx, "relatorios"); return }); err != nil {
		return Tabela{}, err
	}
	if cfg.AprovarAcima != nil && r.saida.Total > *cfg.AprovarAcima {
		return Tabela{}, grande
	}
	p.totalRelatorio = r.saida.Total
	return s.protegerSaida(ctx, p, tabelaDoResultado(r))
}

// AutorizarImpressaoDef é a mesma autorização para o relatório personalizado que está na tela (salvo ou não).
func (s *Service) AutorizarImpressaoDef(ctx context.Context, e PersonalizadoEntrada, p Pedido) (ImpressaoAutorizada, error) {
	p.impressao = true
	def, err := s.validarEntrada(ctx, e.Definicao)
	if err != nil {
		return ImpressaoAutorizada{}, err
	}
	t, err := s.tabelaDef(ctx, def, e.Nome, p)
	if err != nil {
		return ImpressaoAutorizada{}, err
	}
	return s.registrarImpressao(ctx, t)
}

func (s *Service) registrarImpressao(ctx context.Context, t Tabela) (ImpressaoAutorizada, error) {
	if err := acessolog.Arquivo(ctx, s.db, "relatorios", "relatorios", "pdf", len(t.Linhas)); err != nil {
		return ImpressaoAutorizada{}, err
	}
	return ImpressaoAutorizada{Origem: t.origem}, nil
}

type chaveAgendada struct{}

// ComAgendada marca o contexto da rodada de um relatório agendado: sem pessoa na tela, uma exportação que exige aprovação falha em vez de pedir.
func ComAgendada(ctx context.Context) context.Context {
	return context.WithValue(ctx, chaveAgendada{}, true)
}

func agendada(ctx context.Context) bool { b, _ := ctx.Value(chaveAgendada{}).(bool); return b }
