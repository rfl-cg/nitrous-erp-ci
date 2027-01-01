package estoque

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
)

// ---------- Previsão de entrega e compras atrasadas (COM-04) ----------
// A compra de produtos ganha uma «previsão de entrega» (tabela compra_acompanhamento, uma linha por compra) e a marca «confirmado
// pelo fornecedor» (data e quem registrou). A compra está atrasada quando a previsão já passou e ainda falta chegar mercadoria: a
// regra de «falta chegar» é a mesma da lista a chegar (função app_compra_com_saldo, migration 1260). Nada é enviado ao fornecedor:
// a confirmação é só o registro de quem falou com ele. O sino, a Agenda e a lista usam esta mesma conta.

// compraAtrasadaSQL é a condição de «atrasada» sobre a linha de compras (alias c): previsão vencida e ainda com saldo a chegar.
// Usada pela lista (filtro «Atrasadas») e pela contagem.
const compraAtrasadaSQL = `EXISTS (SELECT 1 FROM compra_acompanhamento a WHERE a.compra_id = c.id AND a.prevista_em < (now() AT TIME ZONE 'America/Sao_Paulo')::date)
	AND app_compra_com_saldo(c.id)`

// PrevisaoCompraInput é o corpo de PUT /compras-produtos/{id}/previsao: o que vem substitui o que estava.
type PrevisaoCompraInput struct {
	PrevistaEm string `json:"prevista_em" doc:"Data prevista de entrega (AAAA-MM-DD). Vazio remove a previsão (e a confirmação)"`
	Confirmado bool   `json:"confirmado" doc:"O fornecedor confirmou a data. Fica registrado quando e por quem; alterar a data exige nova confirmação"`
	Observacao string `json:"observacao" maxLength:"500" doc:"Anotação interna (ex.: quem do fornecedor confirmou)"`
}

// PrevisaoCompra é a previsão da compra, mais a sugestão de data quando ainda não há uma.
type PrevisaoCompra struct {
	CompraID       uuid.UUID `json:"compra_id"`
	PrevistaEm     string    `json:"prevista_em" doc:"Vazio: sem previsão"`
	ConfirmadoEm   string    `json:"confirmado_em" doc:"Dia em que o fornecedor confirmou; vazio: não confirmou"`
	ConfirmadoPor  string    `json:"confirmado_por" doc:"Quem registrou a confirmação"`
	Observacao     string    `json:"observacao"`
	SugeridaEm     string    `json:"sugerida_em" doc:"Data sugerida quando não há previsão: o prazo da cotação ou o prazo do fornecedor no produto"`
	SugeridaOrigem string    `json:"sugerida_origem" enum:"cotacao,fornecedor," doc:"De onde veio a sugestão"`
	ComSaldo       bool      `json:"com_saldo" doc:"Há mercadoria pendente de recebimento"`
	Atrasada       bool      `json:"atrasada" doc:"Previsão vencida e ainda com saldo a receber"`
	DiasAtraso     int       `json:"dias_atraso"`
}

// ContagemAtrasadas é o número de compras atrasadas da loja.
type ContagemAtrasadas struct {
	Total int `json:"total"`
}

func diasAtraso(prevista string, hoje string) int {
	p, ok1 := br.DataISO(prevista)
	h, ok2 := br.DataISO(hoje)
	if !ok1 || !ok2 || !h.After(p) {
		return 0
	}
	return int(h.Sub(p).Hours() / 24)
}

// PrevisaoDaCompra devolve a previsão da compra (e a sugestão, quando não há).
func (s *Service) PrevisaoDaCompra(ctx context.Context, compraID uuid.UUID) (PrevisaoCompra, error) {
	if err := perms.Require(ctx, "estoque.compras.ver"); err != nil {
		return PrevisaoCompra{}, err
	}
	var out PrevisaoCompra
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		out, err = lerPrevisao(ctx, tx, compraID)
		return err
	})
	return out, err
}

// lerPrevisao confere a compra (existe na empresa, é de produto e de uma loja a que a pessoa tem acesso) e monta a previsão.
func lerPrevisao(ctx context.Context, tx pgx.Tx, compraID uuid.UUID) (PrevisaoCompra, error) {
	out := PrevisaoCompra{CompraID: compraID}
	var loja, fornecedor uuid.UUID
	var tipo string
	var emissao time.Time
	var cotacao *uuid.UUID
	err := tx.QueryRow(ctx, `SELECT loja_id, fornecedor_id, tipo, data_emissao, cotacao_id FROM compras WHERE id = $1 AND deleted_at IS NULL`, compraID).
		Scan(&loja, &fornecedor, &tipo, &emissao, &cotacao)
	if err == pgx.ErrNoRows || (err == nil && tipo != "produto") {
		return out, apperr.NotFound("Compra")
	}
	if err != nil {
		return out, err
	}
	if err := perms.RequireLoja(ctx, tx, loja); err != nil {
		return out, err
	}
	var prevista, confirmado *time.Time
	if err := tx.QueryRow(ctx, `SELECT prevista_em, confirmado_em, confirmado_por, observacao FROM compra_acompanhamento WHERE compra_id = $1`, compraID).
		Scan(&prevista, &confirmado, &out.ConfirmadoPor, &out.Observacao); err != nil && err != pgx.ErrNoRows {
		return out, err
	}
	out.PrevistaEm, out.ConfirmadoEm = dstr(prevista), dstr(confirmado)
	if err := tx.QueryRow(ctx, `SELECT app_compra_com_saldo($1)`, compraID).Scan(&out.ComSaldo); err != nil {
		return out, err
	}
	if out.PrevistaEm != "" {
		out.DiasAtraso = diasAtraso(out.PrevistaEm, br.Hoje())
		out.Atrasada = out.ComSaldo && out.DiasAtraso > 0
		return out, nil
	}
	out.SugeridaEm, out.SugeridaOrigem, err = sugerirPrevisao(ctx, tx, compraID, fornecedor, cotacao, emissao)
	return out, err
}

// sugerirPrevisao: o prazo que o fornecedor prometeu na cotação de que a compra nasceu; sem ele, o maior prazo (em dias) cadastrado
// para o fornecedor nos produtos da compra, contado da emissão (a mesma fonte da sugestão de compra, OE-12).
func sugerirPrevisao(ctx context.Context, tx pgx.Tx, compraID, fornecedor uuid.UUID, cotacao *uuid.UUID, emissao time.Time) (string, string, error) {
	var prazo *time.Time
	if err := tx.QueryRow(ctx, `SELECT max(cf.prazo_entrega) FROM cotacao_fornecedores cf
		WHERE cf.prazo_entrega IS NOT NULL AND (cf.compra_id = $1 OR (cf.cotacao_id = $2 AND cf.fornecedor_id = $3))`, compraID, cotacao, fornecedor).Scan(&prazo); err != nil {
		return "", "", err
	}
	if prazo != nil {
		return dstr(prazo), "cotacao", nil
	}
	var dias *int
	if err := tx.QueryRow(ctx, `SELECT max(f.prazo_dias) FROM item_fornecedores f JOIN compra_itens x ON x.item_id = f.item_id
		WHERE x.compra_id = $1 AND f.fornecedor_id = $2 AND f.prazo_dias IS NOT NULL`, compraID, fornecedor).Scan(&dias); err != nil {
		return "", "", err
	}
	if dias != nil {
		return emissao.AddDate(0, 0, *dias).Format(time.DateOnly), "fornecedor", nil
	}
	return "", "", nil
}

// maxObservacaoPrevisao é o teto, em caracteres, da observação da previsão de entrega (a tag `maxLength:"500"`).
const maxObservacaoPrevisao = 500

// observacaoPrevisaoCabe registra em f o erro da observação quando passa de maxObservacaoPrevisao caracteres (runas, não bytes:
// ROB-118) e diz se coube.
func observacaoPrevisaoCabe(f apperr.Fields, obs string) bool {
	if utf8.RuneCountInString(obs) <= maxObservacaoPrevisao {
		return true
	}
	f["observacao"] = "Use até 500 caracteres."
	return false
}

// RegistrarPrevisaoCompra grava a previsão de entrega (e a confirmação do fornecedor) da compra. A compra pode estar em qualquer
// situação: é só acompanhamento, não mexe em estoque nem no financeiro.
func (s *Service) RegistrarPrevisaoCompra(ctx context.Context, compraID uuid.UUID, in PrevisaoCompraInput) (PrevisaoCompra, error) {
	if err := perms.Require(ctx, "estoque.compras.editar"); err != nil {
		return PrevisaoCompra{}, err
	}
	f := apperr.Fields{}
	prevista := data(f, "prevista_em", in.PrevistaEm, false)
	obs := strings.TrimSpace(in.Observacao)
	if prevista == nil && (in.Confirmado || obs != "") {
		f["prevista_em"] = "Informe a data prevista para confirmar ou anotar."
	}
	observacaoPrevisaoCabe(f, obs)
	if len(f) > 0 {
		return PrevisaoCompra{}, apperr.Invalid(f)
	}
	var out PrevisaoCompra
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := lerPrevisao(ctx, tx, compraID); err != nil { // existe, é de produto e a loja é acessível
			return err
		}
		if prevista == nil {
			if _, err := tx.Exec(ctx, `DELETE FROM compra_acompanhamento WHERE compra_id = $1`, compraID); err != nil {
				return err
			}
			if err := audit.Log(ctx, tx, "compra", compraID, "previsao_removida", map[string]any{}); err != nil {
				return err
			}
			var err error
			out, err = lerPrevisao(ctx, tx, compraID)
			return err
		}
		var antes *time.Time
		var confAntes *time.Time
		var porAntes string
		err := tx.QueryRow(ctx, `SELECT prevista_em, confirmado_em, confirmado_por FROM compra_acompanhamento WHERE compra_id = $1 FOR UPDATE`, compraID).Scan(&antes, &confAntes, &porAntes)
		if err != nil && err != pgx.ErrNoRows {
			return err
		}
		// A confirmação vale para a data confirmada: mantém quem e quando se a data não mudou; muda a data, quem confirma é quem grava.
		var confEm *time.Time
		var confPor string
		if in.Confirmado {
			if confAntes != nil && antes != nil && antes.Equal(*prevista) {
				confEm, confPor = confAntes, porAntes
			} else {
				hoje := data(apperr.Fields{}, "", br.Hoje(), false)
				confEm, confPor = hoje, nomeAtor(ctx)
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO compra_acompanhamento (compra_id, tenant_id, prevista_em, confirmado_em, confirmado_por, observacao)
			VALUES ($1, app_tenant(), $2, $3, $4, $5)
			ON CONFLICT (compra_id) DO UPDATE SET prevista_em = EXCLUDED.prevista_em, confirmado_em = EXCLUDED.confirmado_em,
				confirmado_por = EXCLUDED.confirmado_por, observacao = EXCLUDED.observacao, updated_at = now()`,
			compraID, prevista, confEm, confPor, obs); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "compra", compraID, "previsao_registrada", map[string]any{"prevista_em": dstr(prevista), "confirmado": in.Confirmado}); err != nil {
			return err
		}
		var err2 error
		out, err2 = lerPrevisao(ctx, tx, compraID)
		return err2
	})
	return out, err
}

func nomeAtor(ctx context.Context) string {
	if p := authctx.Atual(ctx); p.Nome != "" {
		return p.Nome
	}
	return "Sistema"
}

// ContarComprasAtrasadas conta as compras atrasadas da loja (o número do filtro «Atrasadas» no topo da lista).
func (s *Service) ContarComprasAtrasadas(ctx context.Context, lojaID string) (ContagemAtrasadas, error) {
	if err := perms.Require(ctx, "estoque.compras.ver"); err != nil {
		return ContagemAtrasadas{}, err
	}
	var out ContagemAtrasadas
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := lojaDe(ctx, tx, lojaID)
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT count(*) FROM compras c WHERE c.deleted_at IS NULL AND c.tipo = 'produto' AND c.loja_id = $1 AND `+compraAtrasadaSQL, loja).Scan(&out.Total)
	})
	return out, err
}
