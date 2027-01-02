package notasservico

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
)

// OrigemRecebimentos é o que o financeiro entrega: de onde vem a conta a receber (venda ou avulsa) e os dados dela.
// Quem cria o rascunho é este pacote; o financeiro só informa (*financeiro.Service cumpre).
type OrigemRecebimentos interface {
	OrigemNFSeTx(ctx context.Context, tx pgx.Tx, id uuid.UUID) (financeiro.OrigemNFSe, error)
}

// ComRecebimentos liga o financeiro a «Emitir nota de serviço» das contas a receber.
func (s *Service) ComRecebimentos(o OrigemRecebimentos) { s.recebimentos = o }

// NotaDoRecebimento é a nota de serviço de uma conta a receber: a que já existe ou o rascunho que acabou de ser criado.
type NotaDoRecebimento struct {
	LancamentoID uuid.UUID  `json:"lancamento_id"`
	Origem       string     `json:"origem" enum:"venda,avulso" doc:"venda: a nota é a da venda de onde vem o recebimento; avulso: é aberta com os dados do recebimento"`
	NotaID       *uuid.UUID `json:"nota_id" doc:"Vazio: ainda não há nota"`
	Status       string     `json:"status" doc:"Situação da nota (aberta = rascunho); vazio se não há nota"`
	Criada       bool       `json:"criada" doc:"true só na chamada que criou o rascunho"`
}

func (s *Service) origemRecebimento(ctx context.Context, tx pgx.Tx, id uuid.UUID) (financeiro.OrigemNFSe, error) {
	if s.recebimentos == nil {
		return financeiro.OrigemNFSe{}, apperr.InvalidMsg("A nota de serviço a partir do recebimento não está disponível.")
	}
	return s.recebimentos.OrigemNFSeTx(ctx, tx, id)
}

// ativa("n.") dá o filtro de nota ativa (a regra do índice notas_servico_pedido_ativa_uq) para a tabela com esse prefixo.
func ativa(p string) string {
	return p + `deleted_at IS NULL AND ` + p + `status NOT IN ('cancelada','reprovada','denegada')`
}

// notaDoRecebimento procura a nota ativa do recebimento: a da venda de onde ele vem ou a criada a partir dele (coluna lancamento_id).
func notaDoRecebimento(ctx context.Context, tx pgx.Tx, o financeiro.OrigemNFSe) (*uuid.UUID, string, error) {
	var id uuid.UUID
	var st string
	var err error
	if o.PedidoID != nil {
		err = tx.QueryRow(ctx, `SELECT id, status FROM notas_servico WHERE pedido_id = $1 AND `+ativa("")+` ORDER BY created_at DESC LIMIT 1`, *o.PedidoID).Scan(&id, &st)
	} else {
		err = tx.QueryRow(ctx, `SELECT id, status FROM notas_servico WHERE lancamento_id = $1 AND `+ativa("")+` ORDER BY created_at DESC LIMIT 1`, o.LancamentoID).Scan(&id, &st)
	}
	if err == pgx.ErrNoRows {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	return &id, st, nil
}

func origemNome(o financeiro.OrigemNFSe) string {
	if o.PedidoID != nil {
		return "venda"
	}
	return "avulso"
}

// NotaDoRecebimento diz se a conta a receber já tem nota de serviço e de onde ela viria (para o menu «Emitir» ou «Ver nota»).
func (s *Service) NotaDoRecebimento(ctx context.Context, lancamentoID uuid.UUID) (NotaDoRecebimento, error) {
	if err := perms.Require(ctx, "fiscal.nfse.ver"); err != nil {
		return NotaDoRecebimento{}, err
	}
	var out NotaDoRecebimento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		o, err := s.origemRecebimento(ctx, tx, lancamentoID)
		if err != nil {
			return err
		}
		id, st, err := notaDoRecebimento(ctx, tx, o)
		out = NotaDoRecebimento{LancamentoID: o.LancamentoID, Origem: origemNome(o), NotaID: id, Status: st}
		return err
	})
	return out, err
}

// EmitirDeRecebimento cria o rascunho da NFS-e de uma conta a receber (ou devolve o que já existe). Exige as permissões do
// Fiscal (criar e emitir NFS-e) e do Financeiro (ver contas a receber). Recebimento de venda usa o mesmo caminho da venda
// (gerarDeVendaEmTx); recebimento avulso abre o rascunho com o cliente, o valor, a descrição e a competência dele, e o serviço
// é escolhido na tela da nota. O fechamento do período não bloqueia. O envio à Sefin continua pelo fluxo da nota (emitir).
// Tudo numa transação só: a conta é travada, lida de novo e o rascunho criado nela. Chamadas em paralelo acabam na mesma nota;
// se mesmo assim um índice de nota ativa reclamar (23505), a segunda tentativa a encontra.
func (s *Service) EmitirDeRecebimento(ctx context.Context, lancamentoID uuid.UUID) (NotaDoRecebimento, error) {
	for _, p := range []string{"fiscal.nfse.emitir", "fiscal.nfse.criar"} {
		if err := perms.Require(ctx, p); err != nil {
			return NotaDoRecebimento{}, err
		}
	}
	out, err := s.emitirDeRecebimentoTx(ctx, lancamentoID)
	if db.ViolouUnica(err, "notas_servico_lancamento_ativa_uq", "notas_servico_pedido_ativa_uq") {
		return s.emitirDeRecebimentoTx(ctx, lancamentoID)
	}
	return out, err
}

func (s *Service) emitirDeRecebimentoTx(ctx context.Context, lancamentoID uuid.UUID) (NotaDoRecebimento, error) {
	var out NotaDoRecebimento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// Trava a conta antes de ler a origem: uma chamada espera a outra e a segunda acha o rascunho da primeira.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('nfse-receber:' || $1::text, 0))`, lancamentoID); err != nil {
			return err
		}
		o, err := s.origemRecebimento(ctx, tx, lancamentoID)
		if err != nil {
			return err
		}
		out = NotaDoRecebimento{LancamentoID: o.LancamentoID, Origem: origemNome(o)}
		if o.PedidoID != nil {
			n, criada, err := s.gerarDeVendaEmTx(ctx, tx, *o.PedidoID)
			out.NotaID, out.Status, out.Criada = &n.ID, string(n.Status), criada
			return err
		}
		if id, st, err := notaDoRecebimento(ctx, tx, o); err != nil || id != nil {
			out.NotaID, out.Status = id, st
			return err
		}
		in := NotaServicoInput{LojaID: &o.LojaID, Descricao: o.Descricao, ValorServicos: o.Valor, Competencia: o.Competencia}
		if o.TomadorID != nil {
			in.Tomador = &TomadorServico{PessoaID: o.TomadorID}
		}
		n, err := s.criarTx(ctx, tx, in, "manual", nil, &o.LancamentoID)
		if err != nil {
			return err
		}
		out.NotaID, out.Status, out.Criada = &n.ID, string(n.Status), true
		// Só histórico: o vínculo é a coluna lancamento_id.
		return audit.Log(ctx, tx, "lancamento", o.LancamentoID, "nfse_rascunho", map[string]any{"nota_id": n.ID, "numero": n.Numero})
	})
	if err != nil {
		return NotaDoRecebimento{}, err
	}
	return out, nil
}
