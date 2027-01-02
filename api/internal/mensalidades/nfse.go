package mensalidades

// Nota fiscal da mensalidade (CD-33, pacote 72D): este arquivo e os nfse*.go são do 72D. A NFS-e é emitida pelo próprio ERP, na empresa
// emissora do dono, com principal de sistema dela (db.Tx), nunca por SysTx. A rotina do motor chama Rodada.

import (
	"context"

	"github.com/google/uuid"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/fiscal/notasservico"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
)

// errPendente marca o que o contrato A0 ainda não implementa.
var errPendente = apperr.IndisponivelPrevisto("A cobrança ainda não está disponível.", 0)

// Modos de NITROUS_COBRANCA_NFSE (vazio = só mostra «Nota fiscal pendente»).
const (
	NotaRascunho = "rascunho"
	NotaEmitir   = "emitir"
)

// ConfigNotas vem de NITROUS_COBRANCA_NFSE e NITROUS_COBRANCA_EMISSORA (empresa e loja).
type ConfigNotas struct {
	Modo     string
	Emissora string
}

type Notas struct {
	db         *db.DB
	cfg        ConfigNotas
	cadastros  *cadastros.Service
	financeiro *financeiro.Service
	nfse       *notasservico.Service
}

func NovoNotas(d *db.DB, cfg ConfigNotas, c *cadastros.Service, f *financeiro.Service, n *notasservico.Service) *Notas {
	return &Notas{db: d, cfg: cfg, cadastros: c, financeiro: f, nfse: n}
}

// Rodada cuida das faturas pagas sem nota.
func (n *Notas) Rodada(context.Context) error { return nil }

// Emitir é o botão «Nota fiscal» do console para uma fatura paga.
func (n *Notas) Emitir(context.Context, uuid.UUID, Ato) (FaturaMensalidade, error) {
	return FaturaMensalidade{}, errPendente
}
