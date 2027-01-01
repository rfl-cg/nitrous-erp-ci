package estoque

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/fechamento"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// ---------- Transferências entre lojas ----------

type TransferenciaInput struct {
	LojaOrigemID  uuid.UUID      `json:"loja_origem_id" doc:"Usuário que registra a saída do estoque"`
	LojaDestinoID uuid.UUID      `json:"loja_destino_id" doc:"Quem recebe a mercadoria"`
	Observacoes   string         `json:"observacoes,omitempty" required:"false" maxLength:"2000" doc:"Exibido na impressão A4"`
	Itens         []ItemQtdInput `json:"itens" minItems:"1" maxItems:"500" jsonschema:"produtos e quantidades a transferir (de 1 a 500)"`
}

type Transferencia struct {
	ID              uuid.UUID    `json:"id"`
	Numero          int64        `json:"numero"`
	LojaOrigemID    uuid.UUID    `json:"loja_origem_id"`
	LojaOrigemNome  string       `json:"loja_origem_nome"`
	LojaDestinoID   uuid.UUID    `json:"loja_destino_id"`
	LojaDestinoNome string       `json:"loja_destino_nome"`
	Total           string       `json:"total" doc:"Soma a custo do catálogo. Vazio sem relatorios.custos.ver (S-08)"`
	Observacoes     string       `json:"observacoes"`
	NFe             string       `json:"nfe"`
	FeitoPor        string       `json:"feito_por"`
	QtdItens        int          `json:"qtd_itens"`
	Itens           []ItemMovido `json:"itens,omitempty" required:"false"`
	CriadoEm        time.Time    `json:"criado_em"`
	// EST-02: «concluida» (instantânea, como sempre foi), «em_transito», «recebida», «recebida_com_divergencia» ou «cancelada»
	Situacao       string     `json:"situacao" enum:"concluida,em_transito,recebida,recebida_com_divergencia,cancelada"`
	RecebidaEm     *time.Time `json:"recebida_em,omitempty" required:"false"`
	RecebidaPor    string     `json:"recebida_por,omitempty" required:"false"`
	ResolucaoFalta string     `json:"resolucao_falta,omitempty" required:"false" doc:"Destino da quantidade em falta: perda ou devolver_origem"`
}

type FiltroTransferencias struct {
	Periodo
	Codigo        string `query:"codigo"`
	LojaOrigemID  string `query:"loja_origem_id"`
	LojaDestinoID string `query:"loja_destino_id"`
	Situacao      string `query:"situacao" enum:"concluida,em_transito,recebida,recebida_com_divergencia,cancelada," doc:"EST-02: filtra pela situação"`
	Page          int    `query:"page" default:"1" minimum:"1"`
	PerPage       int    `query:"per_page" minimum:"1" maximum:"500"`
}

func (s *Service) CriarTransferencia(ctx context.Context, in TransferenciaInput, conferir ...edicao.Conferencia) (Transferencia, error) {
	if err := perms.Require(ctx, "estoque.transferencias.criar"); err != nil {
		return Transferencia{}, err
	}
	var out Transferencia
	err := idempotencia.Tx(ctx, s.db, &out, func(tx pgx.Tx) error {
		if err := fechamento.ConferirDia(ctx, tx, fechamento.Estoque, br.Hoje()); err != nil {
			return err
		}
		if err := edicao.ConferirTudo(ctx, tx, conferir); err != nil {
			return err
		}
		f := apperr.Fields{}
		if in.LojaOrigemID == in.LojaDestinoID {
			f.Add("loja_destino_id", "A loja de destino precisa ser diferente da origem.")
		}
		if err := confere(ctx, tx, f, "loja_origem_id", "lojas", in.LojaOrigemID, in.LojaDestinoID); err != nil {
			return err
		}
		for _, l := range []uuid.UUID{in.LojaOrigemID, in.LojaDestinoID} {
			if err := perms.RequireLoja(ctx, tx, l); err != nil {
				return err
			}
		}
		precisao, err := num.LerPrecisao(ctx, tx)
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, 0, len(in.Itens))
		qtds := make([]decimal.Decimal, len(in.Itens))
		for i, it := range in.Itens {
			ids = append(ids, it.ItemID)
			qtds[i] = precisao.QuantidadePositiva(f, fmt.Sprintf("itens.%d.quantidade", i), it.Quantidade)
		}
		if err := confere(ctx, tx, f, "itens", "produtos", ids...); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		info, err := carregarItensLoja(ctx, tx, in.LojaOrigemID, ids) // OE-21: a transferência leva o custo da loja de origem
		if err != nil {
			return err
		}
		lotes, err := lotesDosItens(ctx, tx, f, movimento.Saida, in.Itens, qtds, ids)
		if err != nil {
			return err
		}
		negativo, err := movimento.PermiteNegativo(ctx, tx)
		if err != nil {
			return err
		}
		origemNome, achouOrigem, err := db.NomeDe(ctx, tx, "lojas", in.LojaOrigemID)
		if err != nil {
			return err
		}
		destinoNome, achouDestino, err := db.NomeDe(ctx, tx, "lojas", in.LojaDestinoID)
		if err != nil {
			return err
		}
		if !achouOrigem || !achouDestino { // antes: a subconsulta sem linha dava NULL e o Scan falhava
			return pgx.ErrNoRows
		}
		cfg, err := lerConfig(ctx, tx)
		if err != nil {
			return err
		}
		transito := cfg.TransferenciaTransito // EST-02: dois passos; desligado, tudo segue como sempre
		numero, err := proximoNumero(ctx, tx, "transferencia", in.LojaOrigemID)
		if err != nil {
			return err
		}
		id := uuid.Must(uuid.NewV7())
		p := authctx.Atual(ctx)
		situacao := "concluida"
		if transito {
			situacao = "em_transito"
		}
		if _, err := tx.Exec(ctx, `INSERT INTO transferencias (id, tenant_id, numero, loja_origem_id, loja_destino_id, observacoes, created_by, ator_nome, situacao)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8)`, id, numero, in.LojaOrigemID, in.LojaDestinoID, num.Nz(in.Observacoes), p.AtorID(), p.Nome, situacao); err != nil {
			return err
		}
		total := decimal.Zero
		for i, it := range in.Itens {
			custo := info[it.ItemID].custo
			total = total.Add(qtds[i].Mul(custo))
			if _, err := tx.Exec(ctx, `INSERT INTO transferencia_itens (tenant_id, transferencia_id, ordem, item_id, quantidade, custo_unit) VALUES (app_tenant(), $1, $2, $3, $4::numeric, $5::numeric)`,
				id, i+1, it.ItemID, qtds[i].String(), custo.String()); err != nil {
				return err
			}
			base := movimento.Mov{ItemID: it.ItemID, Qtd: qtds[i], Custo: custo, Origem: "transferencia", OrigemID: &id, Numero: numero, PermiteNegativo: negativo}
			saida := base
			saida.LojaID, saida.Tipo, saida.Entidade, saida.Desc = in.LojaOrigemID, movimento.Saida, destinoNome, fmt.Sprintf("Transferência nº %d para %s", numero, destinoNome)
			// OE-26: a mercadoria chega ao destino nos mesmos lotes (e validades) de que saiu
			var aloc []movimento.LoteQtd
			saida.Lotes, saida.Alocados = lotes[i].lotes, &aloc
			if _, err := movimento.Aplicar(ctx, tx, saida); err != nil {
				return err
			}
			if transito {
				// a entrada só vem no recebimento; os lotes da saída ficam guardados para ele
				if err := guardarLotesSaida(ctx, tx, id, i+1, aloc); err != nil {
					return err
				}
				continue
			}
			entrada := base
			entrada.Lotes = aloc
			entrada.LojaID, entrada.Tipo, entrada.Entidade, entrada.Desc = in.LojaDestinoID, movimento.Entrada, origemNome, fmt.Sprintf("Transferência nº %d de %s", numero, origemNome)
			if _, err := movimento.Aplicar(ctx, tx, entrada); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE transferencias SET total = $2 WHERE id = $1`, id, total.Round(2)); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "transferencia", id, "criado", map[string]any{"numero": numero, "origem": origemNome, "destino": destinoNome, "itens": len(in.Itens)}); err != nil {
			return err
		}
		if transito {
			if err := avisarTransferenciaChegando(ctx, tx, id, numero, origemNome, destinoNome, in.LojaDestinoID); err != nil {
				return err
			}
		}
		out, err = obterTransferencia(ctx, tx, id)
		return err
	})
	return out, err
}

const transfCols = `t.id, t.numero, t.loja_origem_id, lo.nome, t.loja_destino_id, ld.nome, t.total, coalesce(t.observacoes,''), coalesce(t.nfe_numero,''),
	coalesce(t.ator_nome,''), (SELECT count(*) FROM transferencia_itens x WHERE x.transferencia_id = t.id), t.created_at,
	t.situacao, t.recebida_em, coalesce(t.recebida_por_nome,''), coalesce(t.resolucao_falta,'')`
const transfFrom = ` FROM transferencias t JOIN lojas lo ON lo.id = t.loja_origem_id JOIN lojas ld ON ld.id = t.loja_destino_id`

func scanTransf(r pgx.Row) (Transferencia, error) {
	var t Transferencia
	var total decimal.Decimal
	err := r.Scan(&t.ID, &t.Numero, &t.LojaOrigemID, &t.LojaOrigemNome, &t.LojaDestinoID, &t.LojaDestinoNome, &total, &t.Observacoes, &t.NFe, &t.FeitoPor, &t.QtdItens, &t.CriadoEm, &t.Situacao, &t.RecebidaEm, &t.RecebidaPor, &t.ResolucaoFalta)
	t.Total = s2(total)
	return t, err
}

// ocultarCustosTransf tira o valor da transferência (custo do catálogo × quantidade) de quem não tem relatorios.custos.ver
// (S-08). Compras, ajustes e importação de XML seguem mostrando o valor digitado ou negociado, que não vem do catálogo.
func ocultarCustosTransf(ctx context.Context, t *Transferencia) {
	if perms.PodeVerCustos(ctx) {
		return
	}
	t.Total = ""
	for i := range t.Itens {
		t.Itens[i].CustoUnit, t.Itens[i].Subtotal = "", ""
	}
}

func obterTransferencia(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Transferencia, error) {
	t, err := scanTransf(tx.QueryRow(ctx, `SELECT `+transfCols+transfFrom+` WHERE t.id = $1`, id))
	if err == pgx.ErrNoRows {
		return t, apperr.NotFound("Transferência")
	}
	if err != nil {
		return t, err
	}
	// vale para quem tem acesso a uma das pontas
	if errO := perms.RequireLoja(ctx, tx, t.LojaOrigemID); errO != nil {
		if err := perms.RequireLoja(ctx, tx, t.LojaDestinoID); err != nil {
			return t, err
		}
	}
	precisao, err := num.LerPrecisao(ctx, tx)
	if err != nil {
		return t, err
	}
	rows, err := tx.Query(ctx, `SELECT x.item_id, i.nome, coalesce(u.sigla,''), x.quantidade, x.custo_unit, x.ordem, x.qtd_recebida, coalesce(x.divergencia_motivo,''), `+anexo.FotoItem("i.id", "i.pai_id")+`
		FROM transferencia_itens x JOIN itens i ON i.id = x.item_id LEFT JOIN unidades u ON u.id = i.unidade_id WHERE x.transferencia_id = $1 ORDER BY x.ordem`, id)
	if err != nil {
		return t, err
	}
	t.Itens, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ItemMovido, error) {
		var it ItemMovido
		var q, c decimal.Decimal
		var rec *decimal.Decimal
		err := r.Scan(&it.ItemID, &it.Nome, &it.Unidade, &q, &c, &it.Ordem, &rec, &it.Motivo, &it.FotoID)
		it.Quantidade, it.CustoUnit, it.Subtotal = q.String(), precisao.UnitarioTexto(c), s2(q.Mul(c))
		if rec != nil {
			it.QtdRecebida = rec.String()
		}
		return it, err
	})
	ocultarCustosTransf(ctx, &t)
	return t, err
}

func (s *Service) ObterTransferencia(ctx context.Context, id uuid.UUID) (Transferencia, error) {
	if err := perms.Require(ctx, "estoque.transferencias.ver"); err != nil {
		return Transferencia{}, err
	}
	var t Transferencia
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) { t, err = obterTransferencia(ctx, tx, id); return })
	return t, err
}

func (s *Service) ListarTransferencias(ctx context.Context, fl FiltroTransferencias) (Pagina[Transferencia], error) {
	if err := perms.Require(ctx, "estoque.transferencias.ver"); err != nil {
		return Pagina[Transferencia]{}, err
	}
	page, perPage := s.paginar(ctx, fl.Page, fl.PerPage)
	out := Pagina[Transferencia]{Items: []Transferencia{}, Page: page, PerPage: perPage}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		f := apperr.Fields{} // filtro ilegível é 422: nunca descartado (a lista voltaria inteira)
		var origem, destino *uuid.UUID
		if id, ok := db.IDFiltro(f, "loja_origem_id", fl.LojaOrigemID); ok {
			origem = &id
		}
		if id, ok := db.IDFiltro(f, "loja_destino_id", fl.LojaDestinoID); ok {
			destino = &id
		}
		var numero *int64
		if n, ok := db.NumeroFiltro(f, "codigo", fl.Codigo); ok {
			numero = &n
		}
		if err := f.Err(); err != nil {
			return err
		}
		de, ate, err := fl.limites()
		if err != nil {
			return err
		}
		// quem tem acesso a só algumas lojas vê as transferências em que uma das pontas é dele
		restrito, _, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		sit := fl.Situacao
		where := ` WHERE ($1::uuid IS NULL OR t.loja_origem_id = $1) AND ($2::uuid IS NULL OR t.loja_destino_id = $2) AND ($3::bigint IS NULL OR t.numero = $3)
			AND ($4::uuid[] IS NULL OR t.loja_origem_id = ANY($4) OR t.loja_destino_id = ANY($4))`
		per := ` AND ($5::date IS NULL OR t.created_at >= $5::date) AND ($6::date IS NULL OR t.created_at < $6::date) AND ($7::text = '' OR t.situacao = $7)`
		if err := tx.QueryRow(ctx, `SELECT count(*)`+transfFrom+where+per, origem, destino, numero, restrito, de, ate, sit).Scan(&out.Total); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT max(t.created_at)`+transfFrom+where, origem, destino, numero, restrito).Scan(&out.UltimoEm); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+transfCols+transfFrom+where+per+` ORDER BY t.created_at DESC`+db.Janela{Page: page, Per: perPage}.SQL(),
			origem, destino, numero, restrito, de, ate, sit)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Transferencia, error) {
			t, err := scanTransf(r)
			ocultarCustosTransf(ctx, &t)
			return t, err
		})
		return err
	})
	return out, err
}
