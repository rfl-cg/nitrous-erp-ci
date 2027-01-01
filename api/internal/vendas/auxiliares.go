package vendas

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/sqlforma"
	"nitrous/api/internal/platform/texto"
)

// ---------- Situações (de orçamento e de venda) ----------

type SituacaoPedido struct {
	ID               uuid.UUID   `json:"id"`
	Etapa            string      `json:"etapa" enum:"orcamento,venda"`
	Nome             string      `json:"nome"`
	Cor              string      `json:"cor" enum:"cinza,azul,verde,amarelo,laranja,vermelho,roxo"`
	Padrao           bool        `json:"padrao" doc:"Sugerida em todo documento novo"`
	PermiteEdicao    bool        `json:"permite_edicao" doc:"Se falso, o documento fica bloqueado nesta situação"`
	ExibirListagem   bool        `json:"exibir_listagem"`
	ExibirLink       bool        `json:"exibir_link" doc:"Mostra a situação na página do cliente"`
	LancaEstoque     bool        `json:"lanca_estoque" doc:"Apenas vendas: baixa o estoque ao receber esta situação"`
	LancaFinanceiro  bool        `json:"lanca_financeiro" doc:"Apenas vendas: as parcelas geram contas a receber (etapa 4)"`
	NotaProduto      string      `json:"nota_produto" enum:"nao,gerar,emitir" doc:"Apenas vendas (Fiscal, etapa 5)"`
	NotaServico      string      `json:"nota_servico" enum:"nao,gerar,emitir" doc:"Apenas vendas (Fiscal, etapa 5)"`
	EnviarMensagem   bool        `json:"enviar_mensagem" doc:"Envia a mensagem por e-mail ao cliente quando o documento entra nesta situação"`
	MensagemID       *uuid.UUID  `json:"mensagem_id" doc:"Vazio: mensagem padrão"`
	Assinatura       bool        `json:"assinatura" doc:"Oferece aceite eletrônico no link do cliente"`
	ReservaEstoque   bool        `json:"reserva_estoque" doc:"OE-32: o documento nesta situação reserva o estoque (orçamento aprovado; venda ainda sem baixa), nas lojas que ligaram a reserva"`
	SugereVendaID    *uuid.UUID  `json:"sugere_venda_id" doc:"Apenas orçamentos: ao entrar aqui, sugere gerar a venda nesta situação de venda"`
	GruposBloqueados []uuid.UUID `json:"grupos_bloqueados"`
	Cancela          bool        `json:"cancela" doc:"Entrar nesta situação cancela a venda (devolve estoque, cupom e reserva); no orçamento, o documento não pode mais ser assinado"`
	Ordem            int         `json:"ordem"`
	EmUso            int         `json:"em_uso" readOnly:"true"`
	AtualizadoEm     time.Time   `json:"atualizado_em" readOnly:"true"`
}

type SituacaoPedidoInput struct {
	edicao.Precondicao
	Nome             string      `json:"nome" minLength:"1" maxLength:"40"`
	Cor              string      `json:"cor" enum:"cinza,azul,verde,amarelo,laranja,vermelho,roxo"`
	Padrao           bool        `json:"padrao,omitempty" required:"false"`
	PermiteEdicao    *bool       `json:"permite_edicao,omitempty" required:"false"`
	ExibirListagem   *bool       `json:"exibir_listagem,omitempty" required:"false"`
	ExibirLink       *bool       `json:"exibir_link,omitempty" required:"false"`
	LancaEstoque     bool        `json:"lanca_estoque,omitempty" required:"false"`
	LancaFinanceiro  bool        `json:"lanca_financeiro,omitempty" required:"false"`
	NotaProduto      string      `json:"nota_produto,omitempty" required:"false" enum:"nao,gerar,emitir,"`
	NotaServico      string      `json:"nota_servico,omitempty" required:"false" enum:"nao,gerar,emitir,"`
	EnviarMensagem   bool        `json:"enviar_mensagem,omitempty" required:"false"`
	MensagemID       *uuid.UUID  `json:"mensagem_id,omitempty" required:"false"`
	Assinatura       bool        `json:"assinatura,omitempty" required:"false"`
	ReservaEstoque   bool        `json:"reserva_estoque,omitempty" required:"false"`
	SugereVendaID    *uuid.UUID  `json:"sugere_venda_id,omitempty" required:"false"`
	GruposBloqueados []uuid.UUID `json:"grupos_bloqueados,omitempty" maxItems:"500" required:"false"`
	Cancela          bool        `json:"cancela,omitempty" required:"false" doc:"Marca a situação como de cancelamento (venda e orçamento)"`
	// SoSeNaoEmUso: só o MCP liga (fora do schema HTTP). Recusa mudar as automações (estoque, reserva, financeiro, nota, edição) de uma
	// situação que já tem pedidos, porque esses flags valem na hora para os pedidos existentes (próxima gravação e relatórios).
	SoSeNaoEmUso bool `json:"-"`
}

const situacaoCols = `s.id, s.etapa, s.nome, s.cor, s.padrao, s.permite_edicao, s.exibir_listagem, s.exibir_link, s.lanca_estoque, s.lanca_financeiro,
	s.nota_produto, s.nota_servico, s.enviar_mensagem, s.mensagem_id, s.assinatura, s.reserva_estoque, s.sugere_venda_id, s.grupos_bloqueados, s.cancela, s.ordem,
	(SELECT count(*) FROM pedidos p WHERE (p.situacao_orcamento_id = s.id OR p.situacao_venda_id = s.id) AND p.deleted_at IS NULL)::int, s.updated_at`

func etapaValida(e string) error {
	if e != Orcamento && e != Venda {
		return apperr.Invalid(map[string]string{"etapa": "Use orcamento ou venda."})
	}
	return nil
}

func (s *Service) ListarSituacoes(ctx context.Context, etapa string) ([]SituacaoPedido, error) {
	if err := podeVerAux(ctx); err != nil {
		return nil, err
	}
	var out []SituacaoPedido
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+situacaoCols+` FROM situacoes_pedido s WHERE ($1 = '' OR s.etapa = $1) ORDER BY s.etapa, s.ordem, s.nome`, etapa)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[SituacaoPedido])
		return err
	})
	if out == nil {
		out = []SituacaoPedido{}
	}
	return out, err
}

func obterSituacao(ctx context.Context, tx pgx.Tx, id uuid.UUID) (SituacaoPedido, error) {
	rows, err := tx.Query(ctx, `SELECT `+situacaoCols+` FROM situacoes_pedido s WHERE s.id = $1`, id)
	if err != nil {
		return SituacaoPedido{}, err
	}
	sc, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[SituacaoPedido])
	if err == pgx.ErrNoRows {
		return sc, apperr.NotFound("Situação")
	}
	return sc, err
}

func situacaoPadrao(ctx context.Context, tx pgx.Tx, etapa string) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM situacoes_pedido WHERE etapa = $1 ORDER BY padrao DESC, ordem LIMIT 1`, etapa).Scan(&id)
	if err == pgx.ErrNoRows {
		return id, apperr.InvalidMsg("Cadastre uma situação de " + nomeEtapa(etapa) + " antes.")
	}
	return id, err
}

func (s *Service) SalvarSituacao(ctx context.Context, etapa string, id uuid.UUID, in SituacaoPedidoInput) (SituacaoPedido, error) {
	if err := perms.Require(ctx, perms.CriarOuEditar("vendas.auxiliares", id)); err != nil {
		return SituacaoPedido{}, err
	}
	if err := etapaValida(etapa); err != nil {
		return SituacaoPedido{}, err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "grupos_bloqueados", len(in.GruposBloqueados), texto.MaxOpcoes, "A lista de grupos") {
		return SituacaoPedido{}, f.Err()
	}
	in.Nome = strings.TrimSpace(in.Nome)
	if in.Nome == "" {
		return SituacaoPedido{}, apperr.Invalid(map[string]string{"nome": "Informe o nome."})
	}
	b := func(p *bool) bool { return p == nil || *p }
	edita, exibe, link := b(in.PermiteEdicao), b(in.ExibirListagem), b(in.ExibirLink)
	if in.NotaProduto == "" {
		in.NotaProduto = "nao"
	}
	if in.NotaServico == "" {
		in.NotaServico = "nao"
	}
	if in.GruposBloqueados == nil {
		in.GruposBloqueados = []uuid.UUID{}
	}
	if etapa == Orcamento { // orçamento não movimenta nada
		in.LancaEstoque, in.LancaFinanceiro, in.NotaProduto, in.NotaServico = false, false, "nao", "nao"
	} else {
		in.SugereVendaID = nil
	}
	// "Gerar e emitir" transmite uma nota fiscal sem que quem troca a situação precise de permissão fiscal: só quem pode emitir configura isso.
	if etapa == Venda && in.NotaServico == "emitir" {
		if err := perms.Require(ctx, "fiscal.nfse.emitir"); err != nil {
			return SituacaoPedido{}, err
		}
	}
	var out SituacaoPedido
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		mudouReserva := false
		if err := edicao.TravarColecao(ctx, tx, "situacoes_pedido"); err != nil {
			return err
		}
		f := apperr.Fields{}
		if len(in.GruposBloqueados) > 0 {
			// id repetido também reprova (compara com a lista inteira, como antes do DUP-67)
			n, err := db.ContarIds(ctx, tx, db.GruposAcesso, in.GruposBloqueados)
			if err != nil {
				return err
			}
			if n != len(in.GruposBloqueados) {
				f.Add("grupos_bloqueados", "Algum grupo não existe.")
			}
		}
		if in.SugereVendaID != nil {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM situacoes_pedido WHERE id = $1 AND etapa = 'venda')`, *in.SugereVendaID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				f.Add("sugere_venda_id", "Escolha uma situação de venda.")
			}
		}
		if in.MensagemID != nil {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM modelos_mensagem WHERE id = $1 AND modelo = $2)`, *in.MensagemID, etapa).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				f.Add("mensagem_id", "Mensagem não encontrada.")
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		if id != uuid.Nil {
			if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Situação", `SELECT updated_at FROM situacoes_pedido WHERE id = $1 AND etapa = $2 FOR UPDATE`, id, etapa); err != nil {
				return err
			}
			antes, err := obterSituacao(ctx, tx, id)
			if err != nil || antes.Etapa != etapa {
				return apperr.NotFound("Situação")
			}
			if in.SoSeNaoEmUso && antes.EmUso > 0 && (antes.LancaEstoque != in.LancaEstoque || antes.LancaFinanceiro != in.LancaFinanceiro ||
				antes.ReservaEstoque != in.ReservaEstoque || antes.Cancela != in.Cancela || antes.NotaProduto != in.NotaProduto || antes.NotaServico != in.NotaServico || antes.PermiteEdicao != edita) {
				return apperr.Conflict("Esta situação tem pedidos; altere as automações pela tela ou crie uma situação nova.")
			}
			mudouReserva = antes.ReservaEstoque != in.ReservaEstoque
			if antes.Padrao && !in.Padrao {
				return apperr.Invalid(map[string]string{"padrao": "Escolha outra situação como padrão antes de desmarcar esta."})
			}
		}
		if in.Padrao {
			if _, err := tx.Exec(ctx, `UPDATE situacoes_pedido SET padrao = false WHERE padrao AND etapa = $2 AND id <> $1`, id, etapa); err != nil {
				return err
			}
		}
		acao := "atualizado"
		if id == uuid.Nil {
			id, acao = uuid.Must(uuid.NewV7()), "criado"
			if _, err := tx.Exec(ctx, `INSERT INTO situacoes_pedido (id, tenant_id, etapa, nome, ordem, created_by)
				VALUES ($1, app_tenant(), $2, $3, (SELECT coalesce(max(ordem),0)+1 FROM situacoes_pedido WHERE etapa = $2), $4)`,
				id, etapa, in.Nome, authctx.Atual(ctx).AtorID()); err != nil {
				return db.ConflitoEmCampo(err, "nome", "Já existe uma situação com este nome.")
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE situacoes_pedido SET nome=$2, cor=$3, padrao=$4, permite_edicao=$5, exibir_listagem=$6, exibir_link=$7,
				lanca_estoque=$8, lanca_financeiro=$9, nota_produto=$10, nota_servico=$11, enviar_mensagem=$12, mensagem_id=$13, assinatura=$14,
				sugere_venda_id=$15, grupos_bloqueados=$16, cancela=$17, reserva_estoque=$18 WHERE id=$1`,
			id, in.Nome, in.Cor, in.Padrao, edita, exibe, link, in.LancaEstoque, in.LancaFinanceiro, in.NotaProduto, in.NotaServico,
			in.EnviarMensagem, in.MensagemID, in.Assinatura, in.SugereVendaID, in.GruposBloqueados, in.Cancela, in.ReservaEstoque); err != nil {
			return db.ConflitoEmCampo(err, "nome", "Já existe uma situação com este nome.")
		}
		var err error
		// OE-32: mudou se a situação reserva: os documentos que estão nela passam a reservar (ou soltam)
		var docs []uuid.UUID
		if mudouReserva {
			rows, err := tx.Query(ctx, `SELECT id FROM pedidos WHERE deleted_at IS NULL AND (situacao_orcamento_id = $1 OR situacao_venda_id = $1)`, id)
			if err != nil {
				return err
			}
			if docs, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID]); err != nil {
				return err
			}
		}
		for _, d := range docs {
			if _, err := reservarPorID(ctx, tx, d, "situacao_alterada"); err != nil {
				return err
			}
		}
		if out, err = obterSituacao(ctx, tx, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "situacao_pedido", id, acao, map[string]any{"nome": in.Nome, "etapa": etapa})
	})
	return out, err
}

func (s *Service) ExcluirSituacao(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "vendas.auxiliares.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := edicao.TravarColecao(ctx, tx, "situacoes_pedido"); err != nil {
			return err
		}
		sc, err := obterSituacao(ctx, tx, id)
		if err != nil {
			return err
		}
		if sc.Padrao {
			return apperr.Conflict("A situação padrão não pode ser excluída. Escolha outra como padrão antes.")
		}
		if sc.EmUso > 0 {
			return apperr.Conflict("Há documentos nesta situação. Altere a situação deles antes de excluir.")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM situacoes_pedido WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "situacao_pedido", id, "excluido", map[string]any{"nome": sc.Nome})
	})
}

func (s *Service) OrdenarSituacoes(ctx context.Context, etapa string, ids []uuid.UUID, pre edicao.PrecondicaoColecao) ([]SituacaoPedido, error) {
	if err := perms.Require(ctx, "vendas.auxiliares.editar"); err != nil {
		return nil, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		retrato, err := audit.Retratar(ctx, tx, `SELECT id, row_number() OVER (ORDER BY ordem, id) AS posicao FROM situacoes_pedido WHERE etapa = $1`, etapa)
		if err != nil {
			return err
		}
		if err := edicao.Reordenar(ctx, tx, edicao.Ordenacao{Tabela: "situacoes_pedido", Filtro: "etapa = $1", Args: []any{etapa}, Passo: 1}, ids, pre); err != nil {
			return err
		}
		if retrato.Mudou(ctx, &err) {
			return audit.Log(ctx, tx, "situacao_pedido", authctx.Atual(ctx).TenantID, "reordenadas", map[string]any{"quantidade": len(ids)})
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.ListarSituacoes(ctx, etapa)
}

// ---------- Canais de venda ----------

type CanalVenda struct {
	ID           uuid.UUID `json:"id"`
	Nome         string    `json:"nome"`
	Padrao       bool      `json:"padrao"`
	AtualizadoEm time.Time `json:"atualizado_em"`
}

type CanalVendaInput struct {
	edicao.Precondicao
	Nome   string `json:"nome" minLength:"1" maxLength:"60"`
	Padrao bool   `json:"padrao,omitempty" required:"false"`
}

func (s *Service) ListarCanais(ctx context.Context) ([]CanalVenda, error) {
	if err := podeVerAux(ctx); err != nil {
		return nil, err
	}
	var out []CanalVenda
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, nome, padrao, updated_at FROM canais_venda ORDER BY padrao DESC, nome`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[CanalVenda])
		return err
	})
	if out == nil {
		out = []CanalVenda{}
	}
	return out, err
}

func (s *Service) SalvarCanal(ctx context.Context, id uuid.UUID, in CanalVendaInput) (CanalVenda, error) {
	if err := perms.Require(ctx, perms.CriarOuEditar("vendas.auxiliares", id)); err != nil {
		return CanalVenda{}, err
	}
	out := CanalVenda{Nome: strings.TrimSpace(in.Nome), Padrao: in.Padrao}
	if out.Nome == "" {
		return out, apperr.Invalid(map[string]string{"nome": "Informe o nome."})
	}
	acaoSalvar := "atualizado"
	if id == uuid.Nil {
		acaoSalvar = "criado"
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		var retrato *audit.Estado
		if id != uuid.Nil {
			if retrato, err = audit.Retratar(ctx, tx, `SELECT * FROM canais_venda WHERE id = $1`, id); err != nil {
				return err
			}
		}
		defer func() {
			if err == nil && retrato.Mudou(ctx, &err) {
				err = audit.Log(ctx, tx, "canal_venda", id, acaoSalvar, map[string]any{"nome": out.Nome})
			}
		}()
		if err := edicao.TravarColecao(ctx, tx, "canais_venda"); err != nil {
			return err
		}
		if id != uuid.Nil {
			if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Canal", `SELECT updated_at FROM canais_venda WHERE id = $1 FOR NO KEY UPDATE`, id); err != nil {
				return err
			}
		}
		if in.Padrao {
			if _, err := tx.Exec(ctx, `UPDATE canais_venda SET padrao = false WHERE id <> $1 AND padrao`, id); err != nil {
				return err
			}
		}
		if id == uuid.Nil {
			id = uuid.Must(uuid.NewV7())
			err := tx.QueryRow(ctx, `INSERT INTO canais_venda (id, tenant_id, nome, padrao) VALUES ($1, app_tenant(), $2, $3) RETURNING updated_at`, id, out.Nome, in.Padrao).Scan(&out.AtualizadoEm)
			out.ID = id
			return db.ConflitoEmCampo(err, "nome", "Já existe um canal com este nome.")
		}
		err = tx.QueryRow(ctx, `UPDATE canais_venda SET nome = $2, padrao = $3 WHERE id = $1 RETURNING updated_at`, id, out.Nome, in.Padrao).Scan(&out.AtualizadoEm)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Canal")
		}
		if err != nil {
			return db.ConflitoEmCampo(err, "nome", "Já existe um canal com este nome.")
		}
		out.ID = id
		return nil
	})
	return out, err
}

func (s *Service) ExcluirCanal(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "vendas.auxiliares.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		defer func() {
			if err == nil {
				err = audit.Log(ctx, tx, "canal_venda", id, "excluido", nil)
			}
		}()
		var usado bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pedidos WHERE canal_id = $1)`, id).Scan(&usado); err != nil {
			return err
		}
		if usado {
			return apperr.Conflict("Há orçamentos ou vendas neste canal; ele não pode ser excluído.")
		}
		tag, err := tx.Exec(ctx, `DELETE FROM canais_venda WHERE id = $1`, id)
		if err == nil && tag.RowsAffected() == 0 {
			return apperr.NotFound("Canal")
		}
		return err
	})
}

// ---------- Formas de pagamento ----------

type FormaPagamento struct {
	ID           uuid.UUID `json:"id"`
	Nome         string    `json:"nome"`
	Tipo         string    `json:"tipo" enum:"dinheiro,pix,cartao_credito,cartao_debito,boleto,transferencia,cheque,vale,outro"`
	Ativo        bool      `json:"ativo"`
	AtualizadoEm time.Time `json:"atualizado_em"`
}

type FormaPagamentoInput struct {
	edicao.Precondicao
	Nome  string `json:"nome" minLength:"1" maxLength:"60"`
	Tipo  string `json:"tipo" enum:"dinheiro,pix,cartao_credito,cartao_debito,boleto,transferencia,cheque,vale,outro"`
	Ativo *bool  `json:"ativo,omitempty" required:"false"`
}

func (s *Service) ListarFormas(ctx context.Context) ([]FormaPagamento, error) {
	if err := podeVerAux(ctx); err != nil {
		return nil, err
	}
	var out []FormaPagamento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, nome, tipo, ativo, updated_at FROM formas_pagamento ORDER BY ordem, nome`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[FormaPagamento])
		return err
	})
	if out == nil {
		out = []FormaPagamento{}
	}
	return out, err
}

func (s *Service) SalvarForma(ctx context.Context, id uuid.UUID, in FormaPagamentoInput) (FormaPagamento, error) {
	if err := perms.Require(ctx, perms.CriarOuEditar("vendas.auxiliares", id)); err != nil {
		return FormaPagamento{}, err
	}
	out := FormaPagamento{Nome: strings.TrimSpace(in.Nome), Tipo: in.Tipo, Ativo: in.Ativo == nil || *in.Ativo}
	acaoSalvar := "atualizada"
	if id == uuid.Nil {
		acaoSalvar = "criada"
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		var retrato *audit.Estado
		if id != uuid.Nil {
			if retrato, err = audit.Retratar(ctx, tx, `SELECT * FROM formas_pagamento WHERE id = $1`, id); err != nil {
				return err
			}
		}
		defer func() {
			if err == nil && retrato.Mudou(ctx, &err) {
				err = audit.Log(ctx, tx, "forma_pagamento", id, acaoSalvar, map[string]any{"nome": out.Nome, "tipo": out.Tipo})
			}
		}()
		if id != uuid.Nil {
			if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Forma de pagamento", `SELECT updated_at FROM formas_pagamento WHERE id = $1 FOR NO KEY UPDATE`, id); err != nil {
				return err
			}
		}
		if id == uuid.Nil {
			id = uuid.Must(uuid.NewV7())
			out.ID = id
			err := tx.QueryRow(ctx, `INSERT INTO formas_pagamento (id, tenant_id, nome, tipo, ativo, ordem) VALUES ($1, app_tenant(), $2, $3, $4, (SELECT coalesce(max(ordem),0)+1 FROM formas_pagamento)) RETURNING updated_at`,
				id, out.Nome, out.Tipo, out.Ativo).Scan(&out.AtualizadoEm)
			return db.ConflitoEmCampo(err, "nome", "Já existe uma forma com este nome.")
		}
		out.ID = id
		err = tx.QueryRow(ctx, `UPDATE formas_pagamento SET nome = $2, tipo = $3, ativo = $4 WHERE id = $1 RETURNING updated_at`, id, out.Nome, out.Tipo, out.Ativo).Scan(&out.AtualizadoEm)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Forma de pagamento")
		}
		if err != nil {
			return db.ConflitoEmCampo(err, "nome", "Já existe uma forma com este nome.")
		}
		return nil
	})
	return out, err
}

func (s *Service) ExcluirForma(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "vendas.auxiliares.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		defer func() {
			if err == nil {
				err = audit.Log(ctx, tx, "forma_pagamento", id, "excluida", nil)
			}
		}()
		var usado bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pedido_parcelas WHERE forma_id = $1)`, id).Scan(&usado); err != nil {
			return err
		}
		if usado {
			return apperr.Conflict("Esta forma está em parcelas de orçamentos ou vendas. Desative em vez de excluir.")
		}
		// Lançamentos, baixas, contas fixas, boletos (inclusive a configuração, que apagaria junto) e regras de conciliação também guardam a forma.
		if err := tx.QueryRow(ctx, `SELECT `+sqlforma.Guardada("$1"), id).Scan(&usado); err != nil {
			return err
		}
		if usado {
			return apperr.Conflict("Esta forma de pagamento está em uso; desative em vez de excluir.")
		}
		if err := sqlforma.RecusaUnicaPermitida(ctx, tx, id); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM formas_pagamento WHERE id = $1`, id)
		if err == nil && tag.RowsAffected() == 0 {
			return apperr.NotFound("Forma de pagamento")
		}
		return err
	})
}

// ---------- Mensagens (e-mail e SMS) ----------

type MensagemVenda struct {
	ID           uuid.UUID `json:"id"`
	Modelo       string    `json:"modelo" enum:"orcamento,venda"`
	Assunto      string    `json:"assunto"`
	CorpoEmail   string    `json:"corpo_email"`
	CorpoSMS     string    `json:"corpo_sms"`
	Padrao       bool      `json:"padrao"`
	AtualizadoEm time.Time `json:"atualizado_em"`
}

type MensagemVendaInput struct {
	edicao.Precondicao
	Modelo     string `json:"modelo" enum:"orcamento,venda"`
	Assunto    string `json:"assunto" minLength:"1" maxLength:"80"`
	CorpoEmail string `json:"corpo_email" minLength:"1" maxLength:"10000" doc:"Tags: [nome_cliente], [data], [valor_total], [codigo], [nome_empresa], [situacao], [link], [vendedor]"`
	CorpoSMS   string `json:"corpo_sms,omitempty" required:"false" maxLength:"120"`
	Padrao     bool   `json:"padrao,omitempty" required:"false"`
}

// TextoWhatsApp é o texto fixo do WhatsApp (rota /mensagens-venda/whatsapp e ferramenta texto_whatsapp_venda).
func TextoWhatsApp() string { return textoWhatsApp }

// Texto fixo do WhatsApp (como na referência: não é editável).
const textoWhatsApp = "Olá, [nome_cliente].\n\nSeu pedido na [nome_empresa] foi atualizado em [data].\n\nSituação atual: [situacao].\n\n[link]"

func (s *Service) ListarMensagens(ctx context.Context, modelo string) ([]MensagemVenda, error) {
	if err := podeVerAux(ctx); err != nil {
		return nil, err
	}
	var out []MensagemVenda
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, modelo, assunto, corpo_email, corpo_sms, padrao, updated_at FROM modelos_mensagem WHERE ($1 = '' OR modelo = $1) ORDER BY modelo, padrao DESC, assunto`, modelo)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[MensagemVenda])
		return err
	})
	if out == nil {
		out = []MensagemVenda{}
	}
	return out, err
}

func (s *Service) SalvarMensagem(ctx context.Context, id uuid.UUID, in MensagemVendaInput) (MensagemVenda, error) {
	if err := perms.Require(ctx, perms.CriarOuEditar("vendas.auxiliares", id)); err != nil {
		return MensagemVenda{}, err
	}
	out := MensagemVenda{Modelo: in.Modelo, Assunto: strings.TrimSpace(in.Assunto), CorpoEmail: in.CorpoEmail, CorpoSMS: in.CorpoSMS, Padrao: in.Padrao}
	acaoSalvar := "atualizado"
	if id == uuid.Nil {
		acaoSalvar = "criado"
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		var retrato *audit.Estado
		if id != uuid.Nil {
			if retrato, err = audit.Retratar(ctx, tx, `SELECT * FROM modelos_mensagem WHERE id = $1`, id); err != nil {
				return err
			}
		}
		defer func() {
			if err == nil && retrato.Mudou(ctx, &err) {
				err = audit.Log(ctx, tx, "modelo_mensagem", id, acaoSalvar, map[string]any{"modelo": out.Modelo})
			}
		}()
		if err := edicao.TravarColecao(ctx, tx, "modelos_mensagem"); err != nil {
			return err
		}
		if id != uuid.Nil {
			if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Mensagem", `SELECT updated_at FROM modelos_mensagem WHERE id = $1 FOR UPDATE`, id); err != nil {
				return err
			}
		}
		var nPadrao int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM modelos_mensagem WHERE modelo = $1 AND padrao AND id <> $2`, in.Modelo, id).Scan(&nPadrao); err != nil {
			return err
		}
		if nPadrao == 0 {
			out.Padrao = true // sempre há uma padrão por modelo
		}
		if out.Padrao {
			if _, err := tx.Exec(ctx, `UPDATE modelos_mensagem SET padrao = false WHERE modelo = $1 AND id <> $2 AND padrao`, in.Modelo, id); err != nil {
				return err
			}
		}
		if id == uuid.Nil {
			id = uuid.Must(uuid.NewV7())
			err := tx.QueryRow(ctx, `INSERT INTO modelos_mensagem (id, tenant_id, modelo, assunto, corpo_email, corpo_sms, padrao) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6) RETURNING updated_at`,
				id, out.Modelo, out.Assunto, out.CorpoEmail, out.CorpoSMS, out.Padrao).Scan(&out.AtualizadoEm)
			out.ID = id
			return err
		}
		out.ID = id
		err = tx.QueryRow(ctx, `UPDATE modelos_mensagem SET modelo=$2, assunto=$3, corpo_email=$4, corpo_sms=$5, padrao=$6, updated_at=now() WHERE id=$1 RETURNING updated_at`,
			id, out.Modelo, out.Assunto, out.CorpoEmail, out.CorpoSMS, out.Padrao).Scan(&out.AtualizadoEm)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Mensagem")
		}
		return err
	})
	return out, err
}

func (s *Service) ExcluirMensagem(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "vendas.auxiliares.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		defer func() {
			if err == nil {
				err = audit.Log(ctx, tx, "modelo_mensagem", id, "excluido", nil)
			}
		}()
		var padrao bool
		if err := tx.QueryRow(ctx, `SELECT padrao FROM modelos_mensagem WHERE id = $1`, id).Scan(&padrao); err != nil {
			return apperr.NotFound("Mensagem")
		}
		if padrao {
			return apperr.Conflict("A mensagem padrão não pode ser excluída. Marque outra como padrão antes.")
		}
		_, err = tx.Exec(ctx, `DELETE FROM modelos_mensagem WHERE id = $1`, id)
		return err
	})
}

func mensagemPara(ctx context.Context, tx pgx.Tx, modelo string, id *uuid.UUID) (MensagemVenda, error) {
	var m MensagemVenda
	err := tx.QueryRow(ctx, `SELECT id, modelo, assunto, corpo_email, corpo_sms, padrao FROM modelos_mensagem
		WHERE modelo = $1 AND ($2::uuid IS NULL OR id = $2) ORDER BY (id = $2) DESC NULLS LAST, padrao DESC LIMIT 1`, modelo, id).
		Scan(&m.ID, &m.Modelo, &m.Assunto, &m.CorpoEmail, &m.CorpoSMS, &m.Padrao)
	if err == pgx.ErrNoRows {
		return m, apperr.InvalidMsg("Cadastre uma mensagem de " + nomeEtapa(modelo) + " em Vendas › Configurações de vendas.")
	}
	return m, err
}

// mapaComSituacao acrescenta a tag «[Situação]» (com acento) à mesma variável «situacao».
func mapaComSituacao(vars map[string]string) map[string]string {
	m := make(map[string]string, len(vars)+1)
	for k, v := range vars {
		m[k] = v
	}
	m["Situação"] = vars["situacao"]
	return m
}

func preencher(t string, vars map[string]string) string {
	return texto.PreencherTags(t, mapaComSituacao(vars))
}
