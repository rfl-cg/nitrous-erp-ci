package notasservico

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// fiscalServicoItem é o que o cadastro do serviço (itens.fiscal_servico) guarda para a nota.
type fiscalServicoItem struct {
	Atividade          string `json:"atividade"`
	CodigoTributacao   string `json:"codigo_tributacao"`
	NBS                string `json:"nbs"`
	CNAE               string `json:"cnae"`
	DescricaoAtividade string `json:"descricao_atividade"`
	ISS                string `json:"iss"`
	COFINS             string `json:"cofins"`
	PIS                string `json:"pis"`
	CSLL               string `json:"csll"`
	IR                 string `json:"ir"`
	INSS               string `json:"inss"`
	DescontarImpostos  bool   `json:"descontar_impostos"`
}

// pct aceita "5", "5,00" ou "5.00"; o que não for percentual vira vazio (a nota abre com o aviso certo em vez de falhar).
func pct(s string) string {
	d, ok := num.Texto(strings.TrimSuffix(strings.TrimSpace(s), "%"))
	if !ok || d.IsNegative() || d.GreaterThan(decimal.NewFromInt(99)) || !d.Equal(d.Round(2)) {
		return ""
	}
	return d.String()
}

// entradaDeVenda monta a entrada da nota a partir dos serviços da venda: um documento por venda, com todos os serviços.
// Os dados fiscais (atividade, código, alíquotas) são os do primeiro serviço que os tem.
func (s *Service) entradaDeVenda(ctx context.Context, tx pgx.Tx, pedidoID uuid.UUID) (NotaServicoInput, uuid.UUID, error) {
	var loja uuid.UUID
	var cliente *uuid.UUID
	var importado bool
	err := tx.QueryRow(ctx, `SELECT loja_id, cliente_id, importado FROM pedidos WHERE id = $1 AND deleted_at IS NULL AND etapa = 'venda'`, pedidoID).Scan(&loja, &cliente, &importado)
	if err == pgx.ErrNoRows {
		return NotaServicoInput{}, uuid.Nil, apperr.NotFound("Venda")
	}
	if err != nil {
		return NotaServicoInput{}, uuid.Nil, err
	}
	if importado {
		return NotaServicoInput{}, uuid.Nil, apperr.InvalidMsg("Esta venda foi importada de planilha: é só histórico e não gera nota fiscal.")
	}
	rows, err := tx.Query(ctx, `SELECT i.nome, coalesce(pi.detalhes,''), pi.subtotal, i.fiscal_servico
		FROM pedido_itens pi JOIN itens i ON i.id = pi.item_id WHERE pi.pedido_id = $1 AND pi.tipo = 'servico' ORDER BY pi.ordem`, pedidoID)
	if err != nil {
		return NotaServicoInput{}, uuid.Nil, err
	}
	defer rows.Close()
	in := NotaServicoInput{LojaID: &loja, ISSRetido: false}
	var descricoes []string
	total := decimal.Zero
	var fs fiscalServicoItem
	achou := false
	for rows.Next() {
		var nome, det string
		var sub decimal.Decimal
		var raw []byte
		if err := rows.Scan(&nome, &det, &sub, &raw); err != nil {
			return in, loja, err
		}
		d := nome
		if det = strings.TrimSpace(det); det != "" {
			d += " (" + det + ")"
		}
		descricoes = append(descricoes, d)
		total = total.Add(sub)
		var item fiscalServicoItem
		if err := db.DecodificarJSON(raw, &item, "itens.fiscal_servico"); err != nil {
			return in, loja, err
		}
		if !achou && (item.CodigoTributacao != "" || item.Atividade != "" || item.ISS != "") {
			fs, achou = item, true
		}
	}
	if err := rows.Err(); err != nil {
		return in, loja, err
	}
	if len(descricoes) == 0 {
		return in, loja, apperr.InvalidMsg("Esta venda não tem serviços para a nota de serviço.")
	}
	in.Descricao = strings.Join(descricoes, "; ")
	in.ValorServicos = total.StringFixed(2)
	in.CodigoTributacao, in.NBS, in.CNAE, in.AtividadeDescricao = fs.CodigoTributacao, fs.NBS, fs.CNAE, fs.DescricaoAtividade
	if strings.TrimSpace(fs.Atividade) != "" {
		var id uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM nfse_atividades WHERE lower(nome) = lower($1) AND ativa`, strings.TrimSpace(fs.Atividade)).Scan(&id); err == nil {
			in.AtividadeID = &id
		} else if err != pgx.ErrNoRows {
			return in, loja, err
		}
	}
	in.AliquotaISS = pct(fs.ISS)
	in.Impostos = &ImpostosServico{IR: ImpostoServico{Aliquota: pct(fs.IR)}, CSLL: ImpostoServico{Aliquota: pct(fs.CSLL)}, COFINS: ImpostoServico{Aliquota: pct(fs.COFINS)},
		PIS: ImpostoServico{Aliquota: pct(fs.PIS)}, INSS: ImpostoServico{Aliquota: pct(fs.INSS)}}
	desc := fs.DescontarImpostos
	in.DescontarImpostos = &desc
	if cliente != nil {
		in.Tomador = &TomadorServico{PessoaID: cliente}
	}
	return in, loja, nil
}

// gerarDeVenda cria a nota da venda sem checar permissão. O código de tributação do serviço pode não ter 6 números: a nota abre mesmo assim, com o aviso.
// Chamadas em paralelo para a mesma venda devolvem a mesma nota: a venda é travada antes de procurar a nota ativa e, se mesmo assim
// outra transação criar a nota no meio (índice notas_servico_pedido_ativa_uq), a segunda tentativa a encontra e a devolve.
func (s *Service) gerarDeVenda(ctx context.Context, pedidoID uuid.UUID) (NotaServico, bool, error) {
	out, criada, err := s.gerarDeVendaTx(ctx, pedidoID)
	if db.ViolouUnica(err, "notas_servico_pedido_ativa_uq") {
		return s.gerarDeVendaTx(ctx, pedidoID)
	}
	return out, criada, err
}

func (s *Service) gerarDeVendaTx(ctx context.Context, pedidoID uuid.UUID) (NotaServico, bool, error) {
	var out NotaServico
	var criada bool
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, criada, err = s.gerarDeVendaEmTx(ctx, tx, pedidoID)
		return err
	})
	return out, criada, err
}

// gerarDeVendaEmTx é o corpo de gerarDeVendaTx na transação de quem chama (a nota do recebimento de venda usa a mesma).
func (s *Service) gerarDeVendaEmTx(ctx context.Context, tx pgx.Tx, pedidoID uuid.UUID) (NotaServico, bool, error) {
	var um int
	if err := tx.QueryRow(ctx, `SELECT 1 FROM pedidos WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, pedidoID).Scan(&um); err == pgx.ErrNoRows {
		return NotaServico{}, false, apperr.NotFound("Venda")
	} else if err != nil {
		return NotaServico{}, false, err
	}
	// Uma venda, uma NFS-e ativa: se já existe, devolve a mesma.
	var existente uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM notas_servico WHERE pedido_id = $1 AND `+ativa("")+` ORDER BY created_at DESC LIMIT 1 FOR UPDATE`, pedidoID).Scan(&existente)
	if err == nil {
		out, err := s.lerNota(ctx, tx, existente, false)
		return out, false, err
	}
	if err != pgx.ErrNoRows {
		return NotaServico{}, false, err
	}
	in, _, err := s.entradaDeVenda(ctx, tx, pedidoID)
	if err != nil {
		return NotaServico{}, false, err
	}
	out, err := s.criarTx(ctx, tx, in, "venda", &pedidoID, nil)
	return out, err == nil, err
}

// GerarDeVenda cria o rascunho da NFS-e com os serviços da venda (ou devolve a que já existe).
func (s *Service) GerarDeVenda(ctx context.Context, pedidoID uuid.UUID) (NotaServico, error) {
	if err := perms.Require(ctx, "fiscal.nfse.criar"); err != nil {
		return NotaServico{}, err
	}
	n, _, err := s.gerarDeVenda(ctx, pedidoID)
	return n, err
}

// AutomacaoVenda é a automação "Nota de serviço" da situação de venda (gerar ou gerar e emitir). Roda depois da troca de
// situação, com o usuário que a fez, sem exigir a permissão fiscal dele: quem configurou a situação decidiu isso, e para
// configurar "gerar e emitir" é preciso ter fiscal.nfse.emitir (vendas.SalvarSituacao).
func (s *Service) AutomacaoVenda(ctx context.Context, pedidoID uuid.UUID, emitir bool) error {
	n, _, err := s.gerarDeVenda(ctx, pedidoID)
	if err != nil {
		return err
	}
	if !emitir || n.Status != Aberta {
		return nil
	}
	_, err = s.emitir(ctx, n.ID)
	return err
}
