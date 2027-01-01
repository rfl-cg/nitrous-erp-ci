package estoque

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"nitrous/api/internal/platform/linkpublico"
	"nitrous/api/internal/platform/ordem"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/sqlcotacao"
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/platform/texto"
)

// ---------- Cotações ----------

type CotacaoFornecedorInput struct {
	FornecedorID uuid.UUID `json:"fornecedor_id" jsonschema:"id (uuid) do fornecedor que recebe a cotação"`
	Email        string    `json:"email" maxLength:"254" sensivel:"contato" doc:"Recebe o link para responder"`
	Celular      string    `json:"celular,omitempty" required:"false" maxLength:"30" sensivel:"contato" jsonschema:"celular do fornecedor com DDD (opcional)"`
}

type CotacaoItemInput struct {
	ItemID     uuid.UUID `json:"item_id" jsonschema:"id (uuid) do produto cotado"`
	Detalhes   string    `json:"detalhes,omitempty" required:"false" maxLength:"500" doc:"Detalhe ou variação"`
	Quantidade string    `json:"quantidade" jsonschema:"quantidade a cotar, texto decimal (vírgula também é aceita; até 4 casas)"`
	Unidade    string    `json:"unidade,omitempty" required:"false" doc:"Vazio: unidade do cadastro"`
}

type CotacaoInput struct {
	edicao.Precondicao
	Data          string                   `json:"data" doc:"AAAA-MM-DD"`
	Prazo         string                   `json:"prazo,omitempty" required:"false" doc:"Prazo de recebimento (o fornecedor vê)"`
	Fornecedores  []CotacaoFornecedorInput `json:"fornecedores" minItems:"1" maxItems:"30" jsonschema:"fornecedores que recebem a cotação (de 1 a 30)"`
	Itens         []CotacaoItemInput       `json:"itens" minItems:"1" maxItems:"500" jsonschema:"produtos cotados (de 1 a 500)"`
	ObsFornecedor string                   `json:"obs_fornecedor,omitempty" required:"false" maxLength:"4000" jsonschema:"observações para o fornecedor (até 4000 caracteres)"`
	ObsInternas   string                   `json:"obs_internas,omitempty" required:"false" maxLength:"4000" jsonschema:"observações internas, não vão ao fornecedor (até 4000 caracteres)"`
	CamposExtras  map[string]any           `json:"campos_extras,omitempty" required:"false" jsonschema:"campos extras da cotação (chave e valor)" doc:"Campos extras (id do campo → valor). Em campo numérico, número JSON vale o que é; texto é lido em pt-BR: «1.000» é mil e «1,5» um e meio"`
}

type CotacaoItem struct {
	ID                 uuid.UUID  `json:"id"`
	ItemID             uuid.UUID  `json:"item_id"`
	Tipo               string     `json:"tipo"`
	Nome               string     `json:"nome"`
	Detalhes           string     `json:"detalhes"`
	Quantidade         string     `json:"quantidade"`
	Unidade            string     `json:"unidade"`
	MelhorFornecedorID *uuid.UUID `json:"melhor_fornecedor_id" doc:"Quem respondeu o menor preço"`
	FotoID             *uuid.UUID `json:"foto_id,omitempty" doc:"Foto principal do produto"`
}

type CotacaoFornecedor struct {
	ID             uuid.UUID                    `json:"id"`
	FornecedorID   uuid.UUID                    `json:"fornecedor_id"`
	FornecedorNome string                       `json:"fornecedor_nome"`
	Email          string                       `json:"email" sensivel:"contato"`
	Celular        string                       `json:"celular" sensivel:"contato"`
	Link           string                       `json:"link" doc:"Página em que o fornecedor responde" sensivel:"custo"`
	EnviadoEm      *time.Time                   `json:"enviado_em"`
	RespondidoEm   *time.Time                   `json:"respondido_em"`
	Valores        map[string]string            `json:"valores" doc:"cotacao_item_id → valor unitário" sensivel:"custo"`
	Frete          string                       `json:"frete" sensivel:"custo"`
	PrazoEntrega   string                       `json:"prazo_entrega"`
	Observacoes    string                       `json:"observacoes"`
	Total          string                       `json:"total" doc:"Itens respondidos + frete" sensivel:"custo"`
	CompraID       *uuid.UUID                   `json:"compra_id"`
	CompraNumero   *int64                       `json:"compra_numero"`
	CompraSituacao cadastros.CompraDoFornecedor `json:"compra_situacao" doc:"COM-02: situação do fornecedor para compras (em espera avisa, bloqueado recusa gerar compra)"`
}

type Cotacao struct {
	AtualizadoEm  time.Time           `json:"atualizado_em"`
	ID            uuid.UUID           `json:"id"`
	Numero        int64               `json:"numero"`
	LojaID        uuid.UUID           `json:"loja_id"`
	LojaNome      string              `json:"loja_nome"`
	Data          string              `json:"data"`
	Prazo         string              `json:"prazo"`
	Situacao      string              `json:"situacao" enum:"rascunho,aguardando,respondida,compra_gerada"`
	Respostas     int                 `json:"respostas"`
	ObsFornecedor string              `json:"obs_fornecedor"`
	ObsInternas   string              `json:"obs_internas"`
	CamposExtras  map[string]any      `json:"campos_extras"`
	Fornecedores  []CotacaoFornecedor `json:"fornecedores"`
	Itens         []CotacaoItem       `json:"itens"`
	EnviadaEm     *time.Time          `json:"enviada_em"`
	CriadoEm      time.Time           `json:"criado_em"`
}

type CotacaoResumo struct {
	ID           uuid.UUID `json:"id"`
	Numero       int64     `json:"numero"`
	Data         string    `json:"data"`
	Prazo        string    `json:"prazo"`
	Fornecedores string    `json:"fornecedores"`
	Total        int       `json:"total_fornecedores"`
	Respostas    int       `json:"respostas"`
	Situacao     string    `json:"situacao" enum:"rascunho,aguardando,respondida,compra_gerada"`
	LojaNome     string    `json:"loja_nome"`
}

type FiltroCotacoes struct {
	Periodo
	LojaID       string `query:"loja_id"`
	FornecedorID string `query:"fornecedor_id"`
	Respondido   string `query:"respondido" enum:"sim,nao," doc:"sim = todos responderam; nao = falta resposta"`
	Numero       string `query:"numero"`
	Prazo        string `query:"prazo" doc:"Previsão de recebimento (AAAA-MM-DD)"`
	ItemID       string `query:"item_id" doc:"Produto ou serviço cotado"`
	SemCompra    bool   `query:"sem_compra" doc:"Somente as ainda não convertidas em compra (o que a Agenda conta no prazo)"`
	Page         int    `query:"page" default:"1" minimum:"1"`
	PerPage      int    `query:"per_page" minimum:"1" maximum:"500"`
}

func (s *Service) link(tok string) string { return s.appURL + "/cotacao/" + tok }

const situacaoCotacao = `CASE WHEN ` + sqlcotacao.CompraGerada + ` THEN 'compra_gerada'
	WHEN c.enviada_em IS NULL AND NOT EXISTS (SELECT 1 FROM cotacao_fornecedores f WHERE f.cotacao_id = c.id AND f.respondido_em IS NOT NULL) THEN 'rascunho'
	WHEN NOT EXISTS (SELECT 1 FROM cotacao_fornecedores f WHERE f.cotacao_id = c.id AND f.respondido_em IS NULL) THEN 'respondida'
	ELSE 'aguardando' END`

// SituacaoCotacaoSQL é a situação da cotação (rascunho, aguardando, respondida, compra_gerada) para a consulta de alias c;
// o relatório de Cotações usa a mesma conta da lista.
const SituacaoCotacaoSQL = situacaoCotacao

// preservarContatoCotacao mantém o e-mail e o celular que a pessoa não vê (PERM-17): os já gravados na cotação ou, para quem entra agora,
// os do cadastro do fornecedor. Onde não há valor gravado, fica o que foi digitado.
func preservarContatoCotacao(ctx context.Context, tx pgx.Tx, cotacao uuid.UUID, fo CotacaoFornecedorInput) (CotacaoFornecedorInput, error) {
	if len(authctx.Atual(ctx).Campos) == 0 {
		return fo, nil
	}
	var atual struct {
		Email   string `json:"email" sensivel:"contato"`
		Celular string `json:"celular" sensivel:"contato"`
	}
	err := tx.QueryRow(ctx, `SELECT coalesce(f.email, p.email, ''), coalesce(f.celular, p.celular, '') FROM pessoas p
		LEFT JOIN cotacao_fornecedores f ON f.cotacao_id = $1 AND f.fornecedor_id = p.id WHERE p.id = $2`, cotacao, fo.FornecedorID).Scan(&atual.Email, &atual.Celular)
	if err != nil && err != pgx.ErrNoRows { // fornecedor inexistente: o confere logo abaixo recusa
		return fo, err
	}
	out := fo
	if err := acesso.Preservar(ctx, &out, &atual); err != nil {
		return fo, err
	}
	if atual.Email == "" && !acesso.Mascarado(fo.Email) {
		out.Email = fo.Email
	}
	if atual.Celular == "" && !acesso.Mascarado(fo.Celular) {
		out.Celular = fo.Celular
	}
	return out, nil
}

func (s *Service) SalvarCotacao(ctx context.Context, id uuid.UUID, in CotacaoInput) (Cotacao, error) {
	acao := "estoque.cotacoes.criar"
	if id != uuid.Nil {
		acao = "estoque.cotacoes.editar"
	}
	if err := perms.Require(ctx, acao); err != nil {
		return Cotacao{}, err
	}
	var out Cotacao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if id != uuid.Nil {
			// Confere a loja da cotação existente antes de validar o corpo (S-04).
			var loja uuid.UUID
			var atual time.Time
			if err := tx.QueryRow(ctx, `SELECT loja_id, updated_at FROM cotacoes WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&loja, &atual); err == nil {
				if err := perms.RequireLoja(ctx, tx, loja); err != nil {
					return err
				}
				if err := acesso.ExigirRegistro(ctx, tx, acesso.DomCotacoes, acesso.OpEditar, id, ""); err != nil {
					return err
				}
				if err := edicao.Conferir(in.Versao, atual); err != nil {
					return err
				}
			} else if err == pgx.ErrNoRows {
				return apperr.NotFound("Cotação")
			} else {
				return err
			}
		}
		f := apperr.Fields{}
		dt := data(f, "data", in.Data, true)
		prazo := data(f, "prazo", in.Prazo, false)
		fids, ids := []uuid.UUID{}, []uuid.UUID{}
		vistos := map[uuid.UUID]bool{}
		for i, fo := range in.Fornecedores {
			if vistos[fo.FornecedorID] {
				f.Add(fmt.Sprintf("fornecedores.%d.fornecedor_id", i), "Fornecedor repetido.")
			}
			vistos[fo.FornecedorID] = true
			fids = append(fids, fo.FornecedorID)
			fo, err := preservarContatoCotacao(ctx, tx, id, fo)
			if err != nil {
				return err
			}
			in.Fornecedores[i] = fo
			email, ok := texto.EnderecoEmail(fo.Email)
			if !ok {
				f.Add(fmt.Sprintf("fornecedores.%d.email", i), "Informe o e-mail do fornecedor.")
			}
			in.Fornecedores[i].Email = email
			texto.Cabe(f, fmt.Sprintf("fornecedores.%d.email", i), email, texto.MaxEmail, "O e-mail")
			texto.Cabe(f, fmt.Sprintf("fornecedores.%d.celular", i), fo.Celular, texto.MaxTelefone, "O celular")
		}
		qtds := make([]decimal.Decimal, len(in.Itens))
		for i, it := range in.Itens {
			ids = append(ids, it.ItemID)
			qtds[i], _ = num.DecQuantidadePositiva(f, fmt.Sprintf("itens.%d.quantidade", i), it.Quantidade)
		}
		if err := confere(ctx, tx, f, "fornecedores", "fornecedores", fids...); err != nil {
			return err
		}
		if err := confere(ctx, tx, f, "itens", "itens", ids...); err != nil {
			return err
		}
		extras := in.CamposExtras
		if extras == nil {
			extras = map[string]any{}
		}
		gravados, err := cadastros.ExtrasGravados(ctx, tx, `SELECT campos_extras FROM cotacoes WHERE id = $1`, id)
		if err != nil {
			return err
		}
		if err := cadastros.ValidarExtras(ctx, tx, "cotacao", extras, gravados, f); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		info, err := carregarItens(ctx, tx, ids)
		if err != nil {
			return err
		}
		raw, _ := json.Marshal(extras)
		p := authctx.Atual(ctx)
		acaoAudit := "atualizado"
		if id == uuid.Nil {
			num, err := proximoNumero(ctx, tx, "cotacao", p.LojaID)
			if err != nil {
				return err
			}
			id, acaoAudit = uuid.Must(uuid.NewV7()), "criado"
			if _, err := tx.Exec(ctx, `INSERT INTO cotacoes (id, tenant_id, loja_id, numero, data, created_by) VALUES ($1, app_tenant(), $2, $3, $4, $5)`, id, p.LojaID, num, *dt, p.AtorID()); err != nil {
				return err
			}
		} else {
			var gerada bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM cotacao_fornecedores WHERE cotacao_id = $1 AND compra_id IS NOT NULL)`, id).Scan(&gerada); err != nil {
				return err
			}
			if gerada {
				return apperr.Conflict("Esta cotação já gerou compra e não pode mais ser alterada.")
			}
		}
		tag, err := tx.Exec(ctx, `UPDATE cotacoes SET data=$2, prazo=$3, obs_fornecedor=$4, obs_internas=$5, campos_extras=$6, updated_at=now(),
			publico_atualizado_em = greatest(clock_timestamp(), publico_atualizado_em + interval '1 microsecond',
				(SELECT max(respondido_em) + interval '1 microsecond' FROM cotacao_fornecedores WHERE cotacao_id = $1))
			WHERE id=$1 AND deleted_at IS NULL`,
			id, *dt, prazo, num.Nz(in.ObsFornecedor), num.Nz(in.ObsInternas), raw)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound("Cotação")
		}
		// fornecedores: mantém token e respostas de quem continua
		if _, err := tx.Exec(ctx, `DELETE FROM cotacao_fornecedores WHERE cotacao_id = $1 AND NOT (fornecedor_id = ANY($2))`, id, fids); err != nil {
			return err
		}
		for _, fo := range in.Fornecedores {
			var linha uuid.UUID
			var novo bool
			if err := tx.QueryRow(ctx, `INSERT INTO cotacao_fornecedores (id, tenant_id, cotacao_id, fornecedor_id, email, celular) VALUES ($1, app_tenant(), $2, $3, $4, $5)
				ON CONFLICT (cotacao_id, fornecedor_id) DO UPDATE SET email = EXCLUDED.email, celular = EXCLUDED.celular
				RETURNING id, xmax = 0`,
				uuid.Must(uuid.NewV7()), id, fo.FornecedorID, strings.TrimSpace(fo.Email), num.Nz(fo.Celular)).Scan(&linha, &novo); err != nil {
				return err
			}
			if novo { // quem continua mantém o link (cancelado continua cancelado)
				if _, err := s.links.Gerar(ctx, tx, linkpublico.Cotacao, linha); err != nil {
					return err
				}
			}
		}
		// itens: mantém o id (e as respostas) quando o mesmo produto continua
		rows, err := tx.Query(ctx, `SELECT id, item_id FROM cotacao_itens WHERE cotacao_id = $1`, id)
		if err != nil {
			return err
		}
		existentes := map[uuid.UUID]uuid.UUID{}
		for rows.Next() {
			var cid, iid uuid.UUID
			if err := rows.Scan(&cid, &iid); err != nil {
				rows.Close()
				return err
			}
			existentes[iid] = cid
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		manter := []uuid.UUID{}
		for i, it := range in.Itens {
			un := strings.TrimSpace(it.Unidade)
			if un == "" {
				un = info[it.ItemID].unidade
			}
			if cid, ok := existentes[it.ItemID]; ok {
				delete(existentes, it.ItemID)
				manter = append(manter, cid)
				if _, err := tx.Exec(ctx, `UPDATE cotacao_itens SET ordem=$2, detalhes=$3, quantidade=$4::numeric, unidade=$5 WHERE id=$1`, cid, i+1, num.Nz(it.Detalhes), qtds[i].String(), un); err != nil {
					return err
				}
				continue
			}
			cid := uuid.Must(uuid.NewV7())
			manter = append(manter, cid)
			if _, err := tx.Exec(ctx, `INSERT INTO cotacao_itens (id, tenant_id, cotacao_id, ordem, item_id, detalhes, quantidade, unidade) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6::numeric, $7)`,
				cid, id, i+1, it.ItemID, num.Nz(it.Detalhes), qtds[i].String(), un); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM cotacao_itens WHERE cotacao_id = $1 AND NOT (id = ANY($2))`, id, manter); err != nil {
			return err
		}
		if out, err = s.obterCotacao(ctx, tx, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "cotacao", id, acaoAudit, map[string]any{"numero": out.Numero, "fornecedores": len(fids), "itens": len(ids)})
	})
	return out, err
}

// Todas as alterações que passam pela ficha travam a cotação antes de acessar as linhas filhas.
func travarCotacao(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	consulta := `SELECT id FROM cotacoes WHERE id = $1 AND deleted_at IS NULL FOR NO KEY UPDATE`
	err := tx.QueryRow(ctx, consulta, id).Scan(&id)
	if err == pgx.ErrNoRows {
		return apperr.NotFound("Cotação")
	}
	return err
}

func (s *Service) obterCotacao(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Cotacao, error) {
	var c Cotacao
	var dt time.Time
	var prazo *time.Time
	var obsF, obsI *string
	var extras []byte
	err := tx.QueryRow(ctx, `SELECT c.id, c.numero, c.loja_id, l.nome, c.data, c.prazo, `+situacaoCotacao+`, c.obs_fornecedor, c.obs_internas, c.campos_extras, c.enviada_em, c.created_at, c.updated_at
		FROM cotacoes c JOIN lojas l ON l.id = c.loja_id WHERE c.id = $1 AND c.deleted_at IS NULL`, id).
		Scan(&c.ID, &c.Numero, &c.LojaID, &c.LojaNome, &dt, &prazo, &c.Situacao, &obsF, &obsI, &extras, &c.EnviadaEm, &c.CriadoEm, &c.AtualizadoEm)
	if err == pgx.ErrNoRows {
		return c, apperr.NotFound("Cotação")
	}
	if err != nil {
		return c, err
	}
	if err := perms.RequireLoja(ctx, tx, c.LojaID); err != nil {
		return c, err
	}
	if err := acesso.ExigirRegistro(ctx, tx, acesso.DomCotacoes, acesso.OpVer, c.ID, ""); err != nil {
		return c, err
	}
	c.Data, c.Prazo = dt.Format("2006-01-02"), dstr(prazo)
	if obsF != nil {
		c.ObsFornecedor = *obsF
	}
	if obsI != nil {
		c.ObsInternas = *obsI
	}
	c.CamposExtras = map[string]any{}
	db.DecodificarJSONOuVazio(ctx, extras, &c.CamposExtras, "cotacoes.campos_extras")
	if c.CamposExtras == nil {
		c.CamposExtras = map[string]any{}
	}
	rows, err := tx.Query(ctx, `SELECT x.id, x.item_id, i.tipo, i.nome, coalesce(x.detalhes,''), x.quantidade, x.unidade, `+anexo.FotoItem("i.id", "i.pai_id")+`
		FROM cotacao_itens x JOIN itens i ON i.id = x.item_id WHERE x.cotacao_id = $1 ORDER BY x.ordem`, id)
	if err != nil {
		return c, err
	}
	qtdPorItem := map[uuid.UUID]decimal.Decimal{}
	c.Itens, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (CotacaoItem, error) {
		var it CotacaoItem
		var q decimal.Decimal
		err := r.Scan(&it.ID, &it.ItemID, &it.Tipo, &it.Nome, &it.Detalhes, &q, &it.Unidade, &it.FotoID)
		it.Quantidade = q.String()
		qtdPorItem[it.ID] = q
		return it, err
	})
	if err != nil {
		return c, err
	}
	rows, err = tx.Query(ctx, `SELECT f.id, f.fornecedor_id, p.nome, f.email, coalesce(f.celular,''), f.enviado_em, f.respondido_em,
			f.frete, f.prazo_entrega, coalesce(f.observacoes,''), f.compra_id, (SELECT numero FROM compras WHERE id = f.compra_id AND deleted_at IS NULL),
			`+cadastros.CompraSituacaoSQL+`, coalesce(p.compra_motivo,''), p.compra_libera_em
		FROM cotacao_fornecedores f JOIN pessoas p ON p.id = f.fornecedor_id WHERE f.cotacao_id = $1 ORDER BY p.nome`, id)
	if err != nil {
		return c, err
	}
	c.Fornecedores, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (CotacaoFornecedor, error) {
		var f CotacaoFornecedor
		var frete *decimal.Decimal
		var prazo, libera *time.Time
		err := r.Scan(&f.ID, &f.FornecedorID, &f.FornecedorNome, &f.Email, &f.Celular, &f.EnviadoEm, &f.RespondidoEm, &frete, &prazo, &f.Observacoes, &f.CompraID, &f.CompraNumero, &f.CompraSituacao.Situacao, &f.CompraSituacao.Motivo, &libera)
		if f.CompraSituacao.Situacao == cadastros.CompraLiberado {
			f.CompraSituacao.Motivo = ""
		} else if libera != nil {
			f.CompraSituacao.LiberaEm = libera.Format("2006-01-02")
		}
		f.PrazoEntrega, f.Valores = dstr(prazo), map[string]string{}
		if frete != nil {
			f.Frete = s2(*frete)
		}
		return f, err
	})
	if err != nil {
		return c, err
	}
	linhas := make([]uuid.UUID, len(c.Fornecedores))
	for i, f := range c.Fornecedores {
		linhas[i] = f.ID
	}
	tokens, err := s.links.Tokens(ctx, tx, linkpublico.Cotacao, linhas)
	if err != nil {
		return c, err
	}
	for i, id := range linhas { // vazio: link cancelado ou vencido
		if tok := tokens[id]; tok != "" {
			c.Fornecedores[i].Link = s.link(tok)
		}
	}
	rows, err = tx.Query(ctx, `SELECT r.cotacao_fornecedor_id, r.cotacao_item_id, r.valor_unit FROM cotacao_respostas r
		JOIN cotacao_fornecedores f ON f.id = r.cotacao_fornecedor_id WHERE f.cotacao_id = $1`, id)
	if err != nil {
		return c, err
	}
	defer rows.Close()
	idx := map[uuid.UUID]int{}
	for i, f := range c.Fornecedores {
		idx[f.ID] = i
	}
	type melhor struct {
		forn  uuid.UUID
		valor decimal.Decimal
	}
	melhores := map[uuid.UUID]melhor{}
	totais := make([]decimal.Decimal, len(c.Fornecedores))
	for rows.Next() {
		var fid, iid uuid.UUID
		var v decimal.Decimal
		if err := rows.Scan(&fid, &iid, &v); err != nil {
			return c, err
		}
		i := idx[fid]
		c.Fornecedores[i].Valores[iid.String()] = v.StringFixed(2)
		totais[i] = totais[i].Add(v.Mul(qtdPorItem[iid]))
		if m, ok := melhores[iid]; !ok || v.LessThan(m.valor) {
			melhores[iid] = melhor{c.Fornecedores[i].FornecedorID, v}
		}
	}
	if err := rows.Err(); err != nil {
		return c, err
	}
	for i := range c.Fornecedores {
		if c.Fornecedores[i].RespondidoEm != nil {
			fr, _ := decimal.NewFromString(c.Fornecedores[i].Frete)
			c.Fornecedores[i].Total = s2(totais[i].Add(fr))
		}
		if c.Fornecedores[i].RespondidoEm != nil {
			c.Respostas++
		}
	}
	for i := range c.Itens {
		if m, ok := melhores[c.Itens[i].ID]; ok {
			id := m.forn
			c.Itens[i].MelhorFornecedorID = &id
		}
	}
	return c, nil
}

func (s *Service) ObterCotacao(ctx context.Context, id uuid.UUID) (Cotacao, error) {
	if err := perms.Require(ctx, "estoque.cotacoes.ver"); err != nil {
		return Cotacao{}, err
	}
	var c Cotacao
	err := s.db.LeituraConsistente(ctx, func(tx pgx.Tx) (err error) { c, err = s.obterCotacao(ctx, tx, id); return })
	return c, err
}

func (s *Service) ListarCotacoes(ctx context.Context, fl FiltroCotacoes) (Pagina[CotacaoResumo], error) {
	if err := perms.Require(ctx, "estoque.cotacoes.ver"); err != nil {
		return Pagina[CotacaoResumo]{}, err
	}
	page, perPage := s.paginar(ctx, fl.Page, fl.PerPage)
	out := Pagina[CotacaoResumo]{Items: []CotacaoResumo{}, Page: page, PerPage: perPage}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := lojaDe(ctx, tx, fl.LojaID)
		if err != nil {
			return err
		}
		cs := db.NovasCondicoes("c.deleted_at IS NULL", "c.loja_id = $1").ComArgs(loja)
		f := apperr.Fields{} // filtro ilegível é 422: nunca descartado (a lista voltaria inteira)
		if id, ok := db.IDFiltro(f, "fornecedor_id", fl.FornecedorID); ok {
			cs.Add("EXISTS (SELECT 1 FROM cotacao_fornecedores f WHERE f.cotacao_id = c.id AND f.fornecedor_id = ?)", id)
		}
		if id, ok := db.IDFiltro(f, "item_id", fl.ItemID); ok {
			cs.Add("EXISTS (SELECT 1 FROM cotacao_itens x WHERE x.cotacao_id = c.id AND x.item_id = ?)", id)
		}
		if n, ok := db.NumeroFiltro(f, "numero", fl.Numero); ok {
			cs.Add("c.numero = ?", n)
		}
		if t := data(f, "prazo", fl.Prazo, false); t != nil {
			cs.Add("c.prazo = ?", *t)
		}
		db.OpcaoFiltro(f, "respondido", fl.Respondido, "sim", "nao")
		if err := f.Err(); err != nil {
			return err
		}
		if fl.SemCompra {
			cs.Raw("NOT " + sqlcotacao.CompraGerada)
		}
		switch fl.Respondido {
		case "sim":
			cs.Raw("NOT EXISTS (SELECT 1 FROM cotacao_fornecedores f WHERE f.cotacao_id = c.id AND f.respondido_em IS NULL)")
		case "nao":
			cs.Raw("EXISTS (SELECT 1 FROM cotacao_fornecedores f WHERE f.cotacao_id = c.id AND f.respondido_em IS NULL)")
		}
		pred, err := acesso.Escopo(ctx, tx, acesso.DomCotacoes, acesso.OpVer)
		if err != nil {
			return err
		}
		pred.Aplicar(cs, "c")
		semPeriodo := " WHERE " + strings.Join(cs.Onde, " AND ")
		nSem := len(cs.Args)
		de, ate, err := fl.limites()
		if err != nil {
			return err
		}
		if de != nil {
			cs.Add("c.data >= ?", *de)
		}
		if ate != nil {
			cs.Add("c.data < ?", *ate)
		}
		w := " WHERE " + strings.Join(cs.Onde, " AND ")
		from := ` FROM cotacoes c JOIN lojas l ON l.id = c.loja_id`
		if err := tx.QueryRow(ctx, `SELECT count(*)`+from+w, cs.Args...).Scan(&out.Total); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT max(c.data)::timestamptz`+from+semPeriodo, cs.Args[:nSem]...).Scan(&out.UltimoEm); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT c.id, c.numero, c.data, c.prazo,
				coalesce((SELECT string_agg(p.nome, ', ' ORDER BY p.nome) FROM cotacao_fornecedores f JOIN pessoas p ON p.id = f.fornecedor_id WHERE f.cotacao_id = c.id), ''),
				(SELECT count(*) FROM cotacao_fornecedores f WHERE f.cotacao_id = c.id),
				(SELECT count(*) FROM cotacao_fornecedores f WHERE f.cotacao_id = c.id AND f.respondido_em IS NOT NULL),
				`+situacaoCotacao+`, l.nome`+from+w+` ORDER BY c.data DESC, c.numero DESC`+db.Janela{Page: page, Per: perPage}.SQL(), cs.Args...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (CotacaoResumo, error) {
			var c CotacaoResumo
			var d time.Time
			var prazo *time.Time
			err := r.Scan(&c.ID, &c.Numero, &d, &prazo, &c.Fornecedores, &c.Total, &c.Respostas, &c.Situacao, &c.LojaNome)
			c.Data, c.Prazo = d.Format("2006-01-02"), dstr(prazo)
			return c, err
		})
		return err
	})
	return out, err
}

func (s *Service) ExcluirCotacoes(ctx context.Context, ids []uuid.UUID, conferir ...edicao.Conferencia) (int, error) {
	if err := perms.Require(ctx, "estoque.cotacoes.excluir"); err != nil {
		return 0, err
	}
	n := 0
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		defer func() {
			if err == nil && n > 0 {
				err = audit.Log(ctx, tx, "cotacao", authctx.Atual(ctx).TenantID, "excluidas_em_massa", map[string]any{"quantidade": n})
			}
		}()
		// só as cotações que a pessoa alcançaria uma a uma (escopo «proprio» ou «equipe» ligado pela empresa)
		ids, err := acesso.FiltrarRegistros(ctx, tx, acesso.DomCotacoes, acesso.OpExcluir, ids)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT DISTINCT loja_id FROM cotacoes WHERE id = ANY($1) AND deleted_at IS NULL`, ids)
		if err != nil {
			return err
		}
		lojas, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		for _, l := range lojas {
			if err := perms.RequireLoja(ctx, tx, l); err != nil {
				return err
			}
		}
		if err := edicao.ConferirTudo(ctx, tx, conferir); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE cotacoes SET deleted_at = now() WHERE id = ANY($1) AND deleted_at IS NULL`, ids)
		n = int(tag.RowsAffected())
		return err
	})
	return n, err
}

type EnvioCotacao struct {
	Enviados int      `json:"enviados"`
	SemEmail bool     `json:"sem_email" doc:"Envio de e-mail desativado: copie os links"`
	Links    []string `json:"links" sensivel:"custo"`
	Falhas   []string `json:"falhas"`
}

// EnviarCotacao manda o e-mail (modelo "cotacao") com o link de resposta para cada fornecedor
// (ou só para os informados).
func (s *Service) EnviarCotacao(ctx context.Context, id uuid.UUID, fornecedores []uuid.UUID) (EnvioCotacao, error) {
	if err := perms.Require(ctx, "estoque.cotacoes.editar"); err != nil {
		return EnvioCotacao{}, err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "fornecedores", len(fornecedores), texto.MaxIDsLote, "A lista de fornecedores") {
		return EnvioCotacao{}, f.Err()
	}
	// a configuração de e-mail da empresa é resolvida antes da transação (resolver abre outra) e o envio sai dela:
	// um SMTP lento não segura conexão do banco
	envio, err := mail.Preparar(ctx, s.mail)
	if err != nil {
		return EnvioCotacao{}, err
	}
	out := EnvioCotacao{Links: []string{}, Falhas: []string{}, SemEmail: envio == nil || !envio.Ativo()}
	type pendente struct {
		id   uuid.UUID
		nome string
		msg  mail.Msg
	}
	var fila []pendente
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := s.obterCotacao(ctx, tx, id)
		if err != nil {
			return err
		}
		if c.Situacao == "compra_gerada" {
			return apperr.Conflict("Esta cotação já gerou compra.")
		}
		m, err := modeloEmail(ctx, tx, "cotacao")
		if err != nil {
			return err
		}
		var empresa string
		if err := tx.QueryRow(ctx, `SELECT nome FROM tenants`).Scan(&empresa); err != nil {
			return err
		}
		var logo string
		if !out.SemEmail {
			logo, _ = cadastros.LogoNaTransacao(ctx, tx, s.st, c.LojaID)
		}
		so := map[uuid.UUID]bool{}
		for _, f := range fornecedores {
			so[f] = true
		}
		for _, f := range c.Fornecedores {
			if len(so) > 0 && !so[f.FornecedorID] {
				continue
			}
			// enviar de novo renova a validade; o link cancelado ganha um novo
			tok, err := s.links.Renovar(ctx, tx, linkpublico.Cotacao, f.ID, true)
			if err != nil {
				return err
			}
			f.Link = s.link(tok)
			out.Links = append(out.Links, f.Link)
			if out.SemEmail {
				continue
			}
			prazo := "a combinar"
			if c.Prazo != "" {
				t, _ := br.DataISO(c.Prazo)
				prazo = br.DataBRDe(t)
			}
			vars := map[string]string{"codigo": fmt.Sprint(c.Numero), "fornecedor": f.FornecedorNome, "empresa": empresa, "link": f.Link, "prazo": prazo,
				"data": br.DataBREm(time.Now()), "valor_total": ""}
			fila = append(fila, pendente{f.ID, f.FornecedorNome, mail.ComLogomarca(mail.Msg{LojaID: c.LojaID, Para: f.Email, Assunto: preencher(m.Assunto, vars), Corpo: preencher(m.Corpo, vars)}, logo)})
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	var enviados []uuid.UUID
	for _, e := range fila {
		if err := envio.Enviar(ctx, e.msg); err != nil {
			out.Falhas = append(out.Falhas, e.nome+": "+err.Error())
			continue
		}
		out.Enviados++
		enviados = append(enviados, e.id)
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		for _, fid := range enviados {
			if _, err := tx.Exec(ctx, `UPDATE cotacao_fornecedores SET enviado_em = now() WHERE id = $1`, fid); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE cotacoes SET enviada_em = coalesce(enviada_em, now()) WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "cotacao", id, "enviada", map[string]any{"enviados": out.Enviados})
	})
	return out, err
}

// ---------- Gerar compra a partir da cotação ----------

type GerarCompraInput struct {
	CodigoGerente     string     `json:"codigo_gerente,omitempty" required:"false" writeOnly:"true" doc:"Libera o que excede o seu teto mensal de compras ou do teto de pagamentos do dia (módulo de permissões ativo)"`
	Modo              string     `json:"modo" enum:"fornecedor,melhor_preco" doc:"fornecedor = tudo com a resposta de um fornecedor; melhor_preco = cada item com o menor preço (uma compra por fornecedor)"`
	FornecedorID      *uuid.UUID `json:"fornecedor_id,omitempty" required:"false"`
	ConfirmarEmEspera bool       `json:"confirmar_fornecedor_em_espera,omitempty" required:"false" doc:"COM-02: confirma gerar compra de fornecedor em espera. Fornecedor bloqueado é sempre recusado"`
}

type ComprasGeradas struct {
	Compras []CompraResumo `json:"compras"`
	Avisos  []string       `json:"avisos,omitempty" required:"false" doc:"Anexos da cotação que não puderam ser copiados (o arquivo não está mais no armazenamento)"`
}

// GerarCompras cria as compras numa situação que não lança estoque (a primeira da ordem), para revisar e confirmar.
func (s *Service) GerarCompras(ctx context.Context, id uuid.UUID, in GerarCompraInput) (_ ComprasGeradas, falha error) {
	defer func() { falha = acesso.SemQuantias(ctx, falha) }()
	if err := perms.Require(ctx, "estoque.compras.criar"); err != nil {
		return ComprasGeradas{}, err
	}
	out := ComprasGeradas{Compras: []CompraResumo{}}
	var copiados, faltaram []string // arquivos dos anexos copiados e nomes dos que sumiram
	ctx, err := s.comGerente(ctx, in.CodigoGerente)
	if err != nil {
		return ComprasGeradas{}, err
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := travarCotacao(ctx, tx, id); err != nil {
			return err
		}
		c, err := s.obterCotacao(ctx, tx, id)
		if err != nil {
			return err
		}
		por := map[uuid.UUID][]CotacaoItem{} // fornecedor → itens
		forn := map[uuid.UUID]CotacaoFornecedor{}
		for _, f := range c.Fornecedores {
			forn[f.FornecedorID] = f
		}
		switch in.Modo {
		case "fornecedor":
			if in.FornecedorID == nil {
				return apperr.Invalid(map[string]string{"fornecedor_id": "Escolha o fornecedor."})
			}
			f, ok := forn[*in.FornecedorID]
			if !ok || f.RespondidoEm == nil {
				return apperr.Invalid(map[string]string{"fornecedor_id": "Este fornecedor ainda não respondeu."})
			}
			for _, it := range c.Itens {
				if _, ok := f.Valores[it.ID.String()]; ok {
					por[f.FornecedorID] = append(por[f.FornecedorID], it)
				}
			}
		default:
			for _, it := range c.Itens {
				if it.MelhorFornecedorID != nil {
					por[*it.MelhorFornecedorID] = append(por[*it.MelhorFornecedorID], it)
				}
			}
		}
		if len(por) == 0 {
			return apperr.Conflict("Nenhum item respondido para gerar compra.")
		}
		var situacao uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM situacoes_compra ORDER BY (lancamento = 'nao') DESC, ordem LIMIT 1`).Scan(&situacao); err != nil {
			return err
		}
		for _, fid := range ordem.UUIDs(por) { // ordem fixa: as compras saem (e numeram) sempre na mesma ordem (ROB-79)
			itens := por[fid]
			f := forn[fid]
			if f.CompraID != nil && f.CompraNumero != nil {
				return apperr.Conflict(fmt.Sprintf("A resposta de %s já foi convertida na compra nº %d.", f.FornecedorNome, *f.CompraNumero))
			}
			tipo := "produto"
			ci := CompraInput{FornecedorID: fid, DataEmissao: br.Hoje(), SituacaoID: &situacao, CotacaoID: &c.ID,
				Frete: f.Frete, ObservacoesInternas: c.ObsInternas, ConfirmarEmEspera: in.ConfirmarEmEspera}
			soServicos := true
			for _, it := range itens {
				ci.Itens = append(ci.Itens, CompraItemInput{ItemID: it.ItemID, Detalhes: it.Detalhes, Quantidade: it.Quantidade, CustoUnit: f.Valores[it.ID.String()]})
				soServicos = soServicos && it.Tipo == "servico"
			}
			if soServicos {
				tipo = "servico"
			}
			if in.Modo != "fornecedor" && len(por) > 1 {
				ci.Frete = "" // frete de quem cotou tudo não vale para parte dos itens
			}
			nova, err := s.gravarCompra(ctx, tx, tipo, uuid.Nil, ci)
			if err != nil {
				return err
			}
			// os anexos internos da cotação acompanham cada compra gerada
			gravadas, sumidos, err := cadastros.CopiarAnexos(ctx, tx, s.st, "cotacao", id, "compra", nova.ID)
			copiados = append(copiados, gravadas...)
			if err != nil {
				return err
			}
			faltaram = append(faltaram, sumidos...)
			if _, err := tx.Exec(ctx, `UPDATE cotacao_fornecedores SET compra_id = $2 WHERE cotacao_id = $1 AND fornecedor_id = $3`, id, nova.ID, fid); err != nil {
				return err
			}
			out.Compras = append(out.Compras, CompraResumo{ID: nova.ID, Tipo: nova.Tipo, Numero: nova.Numero, FornecedorID: fid, FornecedorNome: nova.FornecedorNome,
				FornecedorFantasia: nova.FornecedorFantasia, DataEmissao: nova.DataEmissao, Situacao: nova.Situacao, Total: nova.Total, LojaNome: nova.LojaNome, CriadoEm: nova.CriadoEm})
		}
		if _, err := tx.Exec(ctx, `UPDATE cotacoes SET updated_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "cotacao", id, "compra_gerada", map[string]any{"compras": len(out.Compras), "modo": in.Modo})
	})
	if err != nil {
		for _, chave := range copiados { // a transação desfez: as cópias ficariam órfãs no armazenamento
			storage.Remover(context.WithoutCancel(ctx), s.st, chave, "desfazer a cópia de anexos da cotação")
		}
		return out, err
	}
	slices.Sort(faltaram)
	for _, nome := range slices.Compact(faltaram) {
		out.Avisos = append(out.Avisos, fmt.Sprintf("O anexo «%s» não foi encontrado no armazenamento e não foi copiado. Envie o arquivo novamente na compra.", nome))
	}
	return out, nil
}

// ---------- Página pública do fornecedor ----------

type CotacaoPublica struct {
	AtualizadoEm  time.Time            `json:"atualizado_em"`
	Empresa       string               `json:"empresa"`
	Numero        int64                `json:"numero"`
	Data          string               `json:"data"`
	Prazo         string               `json:"prazo"`
	Fornecedor    string               `json:"fornecedor"`
	Observacoes   string               `json:"observacoes" doc:"Observações para o fornecedor"`
	Itens         []CotacaoItemPublico `json:"itens"`
	Frete         string               `json:"frete"`
	PrazoEntrega  string               `json:"prazo_entrega"`
	SuaObservacao string               `json:"sua_observacao"`
	RespondidoEm  *time.Time           `json:"respondido_em"`
	Fechada       bool                 `json:"fechada" doc:"Já convertida em compra: não aceita mais resposta"`
}

type CotacaoItemPublico struct {
	ID         uuid.UUID `json:"id"`
	Nome       string    `json:"nome"`
	Detalhes   string    `json:"detalhes"`
	Quantidade string    `json:"quantidade"`
	Unidade    string    `json:"unidade"`
	ValorUnit  string    `json:"valor_unit"`
}

type RespostaInput struct {
	edicao.Precondicao
	Itens []struct {
		ID        uuid.UUID `json:"id" doc:"id do item da cotação"`
		ValorUnit string    `json:"valor_unit" doc:"Vazio: não tem o item"`
	} `json:"itens" maxItems:"500"`
	Frete        string `json:"frete,omitempty" required:"false"`
	PrazoEntrega string `json:"prazo_entrega,omitempty" required:"false"`
	Observacoes  string `json:"observacoes,omitempty" required:"false" maxLength:"2000"`
}

// comToken encontra a empresa dona do link e devolve um contexto com ela (o fornecedor não tem login).
func (s *Service) comToken(ctx context.Context, tok string) (context.Context, uuid.UUID, error) {
	// Rejeita token vazio, grande demais, com NUL ou UTF-8 inválido antes do banco (evita 500 22021 no Postgres)
	// e responde o mesmo 404 do token inexistente (sem enumeração).
	if tok == "" || len(tok) > 128 || strings.ContainsRune(tok, 0) || !utf8.ValidString(tok) {
		return ctx, uuid.Nil, linkpublico.Indisponivel()
	}
	var tenant, fid uuid.UUID
	var nome string
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT tenant_id, id, nome FROM app_link_cotacao($1)`, tok).Scan(&tenant, &fid, &nome)
	})
	if e, ok := apperr.As(err); errors.Is(err, pgx.ErrNoRows) || (ok && e.Kind == apperr.KindNotFound) {
		return ctx, uuid.Nil, linkpublico.Indisponivel()
	}
	if err != nil {
		// banco fora não é «link inexistente» (ROB-04)
		return ctx, uuid.Nil, httpapi.IndisponivelSeInfra(ctx, "estoque.cotacao_por_link", err, httpapi.RetryIndisponivel)
	}
	ctx = authctx.With(ctx, authctx.Principal{TenantID: tenant, Nome: nome, Tipo: "fornecedor", Canal: "link"})
	// LINK-01: o token antigo, ainda em texto, é cifrado no primeiro uso (melhor esforço: a página abre mesmo que a gravação falhe)
	_ = s.db.TxRegistrando(ctx, "estoque.cotacao_selar_link", func(tx pgx.Tx) error {
		_, err := s.links.Estado(ctx, tx, linkpublico.Cotacao, fid)
		return err
	})
	return ctx, fid, nil
}

func (s *Service) CotacaoPorToken(ctx context.Context, tok string) (CotacaoPublica, error) {
	ctx, fid, err := s.comToken(ctx, tok)
	if err != nil {
		return CotacaoPublica{}, err
	}
	var out CotacaoPublica
	err = s.db.LeituraConsistente(ctx, func(tx pgx.Tx) error {
		out, err = publica(ctx, tx, fid)
		return err
	})
	return out, err
}

func travarCotacaoPublica(ctx context.Context, tx pgx.Tx, fid uuid.UUID) (uuid.UUID, error) {
	var cid uuid.UUID
	err := tx.QueryRow(ctx, `SELECT cotacao_id FROM cotacao_fornecedores WHERE id = $1`, fid).Scan(&cid)
	if err == pgx.ErrNoRows {
		return cid, apperr.NotFound("Cotação")
	}
	if err != nil {
		return cid, err
	}
	return cid, travarCotacao(ctx, tx, cid)
}

func publica(ctx context.Context, tx pgx.Tx, fid uuid.UUID) (CotacaoPublica, error) {
	var out CotacaoPublica
	var cid uuid.UUID
	var dt time.Time
	var prazo, prazoEnt *time.Time
	var obs, sua *string
	var frete *decimal.Decimal
	err := tx.QueryRow(ctx, `SELECT t.nome, c.id, c.numero, c.data, c.prazo, c.obs_fornecedor, p.nome, f.frete, f.prazo_entrega, f.observacoes, f.respondido_em, f.compra_id IS NOT NULL, greatest(c.publico_atualizado_em, f.respondido_em)
		FROM cotacao_fornecedores f JOIN cotacoes c ON c.id = f.cotacao_id JOIN pessoas p ON p.id = f.fornecedor_id JOIN tenants t ON t.id = f.tenant_id WHERE f.id = $1 AND c.deleted_at IS NULL`, fid).
		Scan(&out.Empresa, &cid, &out.Numero, &dt, &prazo, &obs, &out.Fornecedor, &frete, &prazoEnt, &sua, &out.RespondidoEm, &out.Fechada, &out.AtualizadoEm)
	if err != nil {
		if err == pgx.ErrNoRows {
			return out, apperr.NotFound("Cotação")
		}
		return out, err
	}
	out.Data, out.Prazo, out.PrazoEntrega = dt.Format("2006-01-02"), dstr(prazo), dstr(prazoEnt)
	if obs != nil {
		out.Observacoes = *obs
	}
	if sua != nil {
		out.SuaObservacao = *sua
	}
	if frete != nil {
		out.Frete = s2(*frete)
	}
	rows, err := tx.Query(ctx, `SELECT x.id, i.nome, coalesce(x.detalhes,''), x.quantidade, x.unidade, r.valor_unit
		FROM cotacao_itens x JOIN itens i ON i.id = x.item_id
		LEFT JOIN cotacao_respostas r ON r.cotacao_item_id = x.id AND r.cotacao_fornecedor_id = $2
		WHERE x.cotacao_id = $1 ORDER BY x.ordem`, cid, fid)
	if err != nil {
		return out, err
	}
	out.Itens, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (CotacaoItemPublico, error) {
		var it CotacaoItemPublico
		var q decimal.Decimal
		var v *decimal.Decimal
		err := r.Scan(&it.ID, &it.Nome, &it.Detalhes, &q, &it.Unidade, &v)
		it.Quantidade = q.String()
		if v != nil {
			it.ValorUnit = v.StringFixed(2)
		}
		return it, err
	})
	return out, err
}

func (s *Service) ResponderCotacao(ctx context.Context, tok string, in RespostaInput) (CotacaoPublica, error) {
	ctx, fid, err := s.comToken(ctx, tok)
	if err != nil {
		return CotacaoPublica{}, err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "itens", len(in.Itens), texto.MaxItensCotacao, "A lista de itens") {
		return CotacaoPublica{}, f.Err()
	}
	var out CotacaoPublica
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		cid, err := travarCotacaoPublica(ctx, tx, fid)
		if err != nil {
			return err
		}
		atual, err := publica(ctx, tx, fid)
		if err != nil {
			return err
		}
		if err := edicao.Conferir(in.Versao, atual.AtualizadoEm); err != nil {
			return err
		}
		if atual.Fechada {
			return apperr.Conflict("Esta cotação já foi encerrada pelo comprador.")
		}
		validos := map[uuid.UUID]bool{}
		for _, it := range atual.Itens {
			validos[it.ID] = true
		}
		f := apperr.Fields{}
		frete := dec(f, "frete", in.Frete)
		prazo := data(f, "prazo_entrega", in.PrazoEntrega, false)
		if _, err := tx.Exec(ctx, `DELETE FROM cotacao_respostas WHERE cotacao_fornecedor_id = $1`, fid); err != nil {
			return err
		}
		n := 0
		for i, it := range in.Itens {
			if strings.TrimSpace(it.ValorUnit) == "" || !validos[it.ID] {
				continue
			}
			v := dec(f, fmt.Sprintf("itens.%d.valor_unit", i), it.ValorUnit)
			if v.IsNegative() {
				f.Add(fmt.Sprintf("itens.%d.valor_unit", i), "Valor inválido.")
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO cotacao_respostas (tenant_id, cotacao_fornecedor_id, cotacao_item_id, valor_unit) VALUES (app_tenant(), $1, $2, $3::numeric)`,
				fid, it.ID, v.String()); err != nil {
				return err
			}
			n++
		}
		if n == 0 {
			f.Add("itens", "Informe o preço de pelo menos um item.")
		}
		if err := f.Err(); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE cotacao_fornecedores SET frete = $2, prazo_entrega = $3, observacoes = $4, respondido_em = greatest(clock_timestamp(), $5::timestamptz + interval '1 microsecond') WHERE id = $1`,
			fid, frete, prazo, num.Nz(in.Observacoes), atual.AtualizadoEm); err != nil {
			return err
		}
		// A ficha do comprador exibe as respostas. A versão pública continua restrita a este fornecedor.
		if _, err := tx.Exec(ctx, `UPDATE cotacoes SET updated_at = clock_timestamp() WHERE id = $1`, cid); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "cotacao", cid, "respondida", map[string]any{"fornecedor": atual.Fornecedor, "itens": n}); err != nil {
			return err
		}
		out, err = publica(ctx, tx, fid)
		return err
	})
	return out, err
}
