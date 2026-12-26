// Package notasservico é o service das notas de serviço (NFS-e) pelo padrão nacional: configuração da loja, atividades de
// serviço, notas (rascunho, cálculo, emissão, consulta e cancelamento) e o DANFSe local. HTTP e MCP usam este service.
// A transmissão passa pelo fiscal.EmissorNFSe (internal/fiscal/nfse); o certificado A1 é o do Fiscal (fiscal_certificados).
package notasservico

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/nfse"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/linkpublico"
	"nitrous/api/internal/platform/storage"
)

// Service guarda o emissor: nacional (Sefin, com o A1 da loja) ou simulado (sem rede e sem validade fiscal).
type Service struct {
	arquivos     storage.Storage
	db           *db.DB
	fiscal       *notas.Service
	simulado     bool
	sim          fiscal.EmissorNFSe // o simulado, ou o que ComEmissor puser no lugar
	recebimentos OrigemRecebimentos // contas a receber (FIN-05)
	links        *linkpublico.Motor // link público do DANFSe (LINK-01)
	urlAPI       string             // endereço público da API, onde o link abre
}

// ComLinks liga o motor dos links públicos e diz o endereço público da API.
func (s *Service) ComLinks(m *linkpublico.Motor, urlAPI string) {
	s.links, s.urlAPI = m, strings.TrimRight(urlAPI, "/")
}

// NewService cria o service. simulado=true troca a Sefin por nfse.Simulado: testes, E2E e desenvolvimento.
func NewService(d *db.DB, f *notas.Service, simulado bool) *Service {
	s := &Service{db: d, fiscal: f, simulado: simulado}
	if simulado {
		s.sim = &nfse.Simulado{}
	}
	return s
}

// ComEmissor troca o emissor por outro (respostas de erro, consulta que falha, DPS duplicada…): só para testes. O emissor dado
// passa a valer como o simulado, inclusive a recusa de ambiente de produção.
func (s *Service) ComEmissor(e fiscal.EmissorNFSe) {
	s.simulado, s.sim = true, e
}

// Modo diz qual emissor está ligado: "nacional" ou "simulado".
func (s *Service) Modo() string {
	if s.simulado {
		return "simulado"
	}
	return "nacional"
}

// emissor devolve o emissor da loja no ambiente e no leiaute da nota e a função que o fecha.
func (s *Service) emissor(ctx context.Context, loja uuid.UUID, amb fiscal.Ambiente, leiaute string) (fiscal.EmissorNFSe, func(), error) {
	if s.simulado {
		if amb == fiscal.Producao {
			// Uma nota simulada em ambiente de produção pareceria uma NFS-e de verdade.
			return nil, nil, apperr.InvalidMsg("O emissor simulado não emite em produção: troque a loja para homologação nas Configurações da NFS-e.")
		}
		return nfse.NoLeiaute(s.sim, leiaute), func() {}, nil
	}
	var c *sefaz.Certificado
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		c, err = s.fiscal.CertificadoDaLoja(ctx, tx, loja)
		return err
	}); err != nil {
		return nil, nil, err
	}
	cli, err := nfse.Novo(nfse.Config{Ambiente: amb, Certificado: c, Leiaute: leiaute})
	if err != nil {
		return nil, nil, apperr.InvalidMsg("Não foi possível preparar a conexão com a Sefin Nacional. Confira o certificado A1 da loja.")
	}
	return cli, cli.Close, nil
}

var brt = br.Local()

// atividadesNFSe só a NFS-e confere (DUP-67: as consultas moram no catálogo de platform/db).
var atividadesNFSe = db.RegistrarEntidade("notasservico.atividades", "nfse_atividades", "")

// entidades traduz o tipo que os chamadores passam para o catálogo de db.ConferirIds.
var entidades = db.Tipos{"lojas": db.Lojas, "atividades": atividadesNFSe, "pessoas": db.Pessoas, "pedidos": db.Pedidos}

// confere verifica (com RLS ativo) se os ids existem na empresa atual.
func confere(ctx context.Context, tx pgx.Tx, f apperr.Fields, campo, tipo string, ids ...uuid.UUID) error {
	return entidades.Conferir(ctx, tx, f, campo, tipo, db.MsgRegistroInexistente, ids...)
}

func (s *Service) ComArquivos(st storage.Storage) { s.arquivos = st }
