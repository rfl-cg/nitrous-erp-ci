// Package notas é o service do módulo Fiscal: cadastros fiscais (dados da loja, certificado A1, naturezas de operação,
// grupos de tributação) e notas fiscais (NF-e e NFC-e em rascunho, notas de compras). HTTP e MCP usam este service.
// Emissão e eventos usam o motor internal/fiscal/sefaz, com o A1 da loja.
package notas

import (
	"context"
	"nitrous/api/internal/platform/linkpublico"
	"nitrous/api/internal/platform/storage"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/fiscal/ibscbs"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/segredo"
)

type Service struct {
	links                  *linkpublico.Motor // LINK-01: link direto do DANFE
	arquivos               storage.Storage
	certificadoLimite      *limite.Limitador
	consultaCadastroLimite *limite.Limitador
	ciencias               *cienciasSimuladas // estado do emissor simulado (ver distribuicao_simulado.go)
	db                     *db.DB
	cofre                  *segredo.Cofre // nil: o envio de certificado e CSC fica indisponível
	cad                    *cadastros.Service
	itens                  *itens.Service
	rtc                    ibscbs.Cache                  // tabelas rtc_* (IBS/CBS) carregadas sob demanda; ver rtc.go
	emi                    atomic.Pointer[ConfigEmissao] // ver ConfigurarEmissao
	intervaloDFe           atomic.Int64                  // minutos entre as rodadas da consulta agendada (0: desligada); ver IniciarConsultaAgendada
	avisoDFe               sync.Map                      // "loja:tipo" -> dia (BRT) do último aviso ao Sentry: uma vez por dia por loja
	lotes                  filaLote                      // fila das emissões em lote (ver lote_vendas.go)
}

func NewService(d *db.DB, cofre *segredo.Cofre, cad *cadastros.Service, it *itens.Service) *Service {
	svc := &Service{certificadoLimite: limite.NovoLimitador(5, time.Minute), consultaCadastroLimite: limite.NovoLimitador(10, time.Minute), ciencias: novasCiencias(), db: d, cofre: cofre, cad: cad, itens: it}
	svc.lotes.pausa.Store(int64(time.Second))
	return svc
}

// Entidades que só as notas fiscais conferem (DUP-67: as consultas moram no catálogo de platform/db).
var (
	gruposFiscais    = db.RegistrarEntidade("notas.grupos", "fiscal_grupos", "")
	notasFiscais     = db.RegistrarEntidade("notas.notas_fiscais", "notas_fiscais", "deleted_at IS NULL")
	naturezasFiscais = db.RegistrarEntidade("notas.naturezas", "fiscal_naturezas", "")
)

// entidades traduz o tipo que os chamadores passam para o catálogo de db.ConferirIds.
var entidades = db.Tipos{
	"lojas": db.Lojas, "grupos": gruposFiscais, "notas_fiscais": notasFiscais, "naturezas": naturezasFiscais,
	"pessoas": db.Pessoas, "transportadoras": db.Transportadoras, "itens": db.Itens, "formas": db.FormasPagamento,
}

// confere verifica (com RLS ativo) se os ids existem na empresa atual.
func confere(ctx context.Context, tx pgx.Tx, f apperr.Fields, campo, tipo string, ids ...uuid.UUID) error {
	return entidades.Conferir(ctx, tx, f, campo, tipo, db.MsgRegistroInexistente, ids...)
}

// ComLinks liga o motor dos links públicos do DANFE (LINK-01).
func (s *Service) ComLinks(m *linkpublico.Motor) { s.links = m }

func (s *Service) ComArquivos(st storage.Storage) { s.arquivos = st }
