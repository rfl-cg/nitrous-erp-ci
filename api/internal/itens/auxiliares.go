package itens

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// Opções auxiliares do módulo Itens. Ver exige itens.auxiliares.ver OU ver produtos/serviços
// (o formulário de produto precisa listar unidades, grupos e tabelas).
func podeVerAux(ctx context.Context) error {
	if perms.Has(ctx, "itens.auxiliares.ver") || perms.Has(ctx, "itens.produtos.ver") || perms.Has(ctx, "itens.servicos.ver") {
		return nil
	}
	return perms.Require(ctx, "itens.auxiliares.ver")
}

type LojaItem struct {
	ID   uuid.UUID `json:"id"`
	Nome string    `json:"nome"`
}

// ListarLojas devolve as lojas ativas (para o formulário de itens e o MCP).
func (s *Service) ListarLojas(ctx context.Context) ([]LojaItem, error) {
	if err := podeVerAux(ctx); err != nil {
		return nil, err
	}
	var out []LojaItem
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, nome FROM lojas WHERE ativo ORDER BY nome`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[LojaItem])
		return err
	})
	return nonNil(out), err
}

// ---------- Unidades ----------

type Unidade struct {
	ID           uuid.UUID `json:"id"`
	Nome         string    `json:"nome"`
	Sigla        string    `json:"sigla"`
	Padrao       bool      `json:"padrao"`
	AtualizadoEm time.Time `json:"atualizado_em"`
}

type UnidadeInput struct {
	edicao.Precondicao
	Nome   string `json:"nome" minLength:"1" maxLength:"60"`
	Sigla  string `json:"sigla" minLength:"1" maxLength:"6"`
	Padrao bool   `json:"padrao,omitempty" required:"false"`
}

func (s *Service) ListarUnidades(ctx context.Context) ([]Unidade, error) {
	if err := podeVerAux(ctx); err != nil {
		return nil, err
	}
	var out []Unidade
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, nome, sigla, padrao, updated_at FROM unidades ORDER BY nome`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Unidade])
		return err
	})
	return nonNil(out), err
}

func (s *Service) SalvarUnidade(ctx context.Context, id uuid.UUID, in UnidadeInput) (Unidade, error) {
	if err := perms.Require(ctx, perms.CriarOuEditar("itens.auxiliares", id)); err != nil {
		return Unidade{}, err
	}
	u := Unidade{ID: id, Nome: strings.TrimSpace(in.Nome), Sigla: strings.ToUpper(strings.TrimSpace(in.Sigla)), Padrao: in.Padrao}
	if u.Nome == "" || u.Sigla == "" {
		return u, apperr.Invalid(map[string]string{"nome": "Informe nome e sigla."})
	}
	acaoSalvar := "atualizada"
	if id == uuid.Nil {
		acaoSalvar = "criada"
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		var retrato *audit.Estado
		if id != uuid.Nil {
			if retrato, err = audit.Retratar(ctx, tx, `SELECT * FROM unidades WHERE id = $1`, id); err != nil {
				return err
			}
		}
		defer func() {
			if err == nil && retrato.Mudou(ctx, &err) {
				err = audit.Log(ctx, tx, "unidade", u.ID, acaoSalvar, map[string]any{"sigla": u.Sigla})
			}
		}()
		if err := edicao.TravarColecao(ctx, tx, "unidades"); err != nil {
			return err
		}
		if id != uuid.Nil {
			if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Unidade", `SELECT updated_at FROM unidades WHERE id = $1 FOR NO KEY UPDATE`, id); err != nil {
				return err
			}
		}
		if u.Padrao {
			if _, err := tx.Exec(ctx, `UPDATE unidades SET padrao = false WHERE padrao AND id <> $1`, id); err != nil {
				return err
			}
		}
		if id == uuid.Nil {
			u.ID = uuid.Must(uuid.NewV7())
			return tx.QueryRow(ctx, `INSERT INTO unidades (id, tenant_id, nome, sigla, padrao) VALUES ($1, app_tenant(), $2, $3, $4) RETURNING updated_at`, u.ID, u.Nome, u.Sigla, u.Padrao).Scan(&u.AtualizadoEm)
		}
		err = tx.QueryRow(ctx, `UPDATE unidades SET nome = $2, sigla = $3, padrao = $4 WHERE id = $1 RETURNING updated_at`, id, u.Nome, u.Sigla, u.Padrao).Scan(&u.AtualizadoEm)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Unidade")
		}
		return err
	})
	return u, db.ConflitoEmCampo(err, "sigla", "Já existe uma unidade com esta sigla.", edicao.CodigoVersaoDesatualizada)
}

func (s *Service) ExcluirUnidade(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "itens.auxiliares.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		defer func() {
			if err == nil {
				err = audit.Log(ctx, tx, "unidade", id, "excluida", nil)
			}
		}()
		var usada bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM itens WHERE (unidade_id = $1 OR unidade_compra_id = $1) AND deleted_at IS NULL)`, id).Scan(&usada); err != nil {
			return err
		}
		if usada {
			return apperr.Conflict("Esta unidade está em uso por algum item.")
		}
		tag, err := tx.Exec(ctx, `DELETE FROM unidades WHERE id = $1`, id)
		if err == nil && tag.RowsAffected() == 0 {
			return apperr.NotFound("Unidade")
		}
		return err
	})
}

// ---------- Grupos de produtos ----------

type GrupoProduto struct {
	ID            uuid.UUID     `json:"id"`
	Nome          string        `json:"nome"`
	PaiID         *uuid.UUID    `json:"pai_id"`
	PaiNome       string        `json:"pai_nome"`
	Slug          string        `json:"slug" doc:"URL na loja virtual"`
	RegrasFiscais []RegraFiscal `json:"regras_fiscais"`
	Itens         int           `json:"itens"`
	FotoID        *uuid.UUID    `json:"foto_id,omitempty" required:"false" doc:"Foto do primeiro produto do grupo que tiver foto"`
	CriadoPor     string        `json:"criado_por"`
	CriadoEm      time.Time     `json:"criado_em"`
	AtualizadoEm  time.Time     `json:"atualizado_em"`
	Avisos        []string      `json:"avisos,omitempty" required:"false" doc:"Avisos do salvamento que não o impedem (ex.: regra fiscal nova com grupo de tributação não cadastrado)"`
}

type GrupoProdutoInput struct {
	edicao.Precondicao
	Nome          string        `json:"nome" minLength:"1" maxLength:"80"`
	PaiID         *uuid.UUID    `json:"pai_id,omitempty" required:"false"`
	Slug          string        `json:"slug,omitempty" required:"false"`
	RegrasFiscais []RegraFiscal `json:"regras_fiscais,omitempty" maxItems:"200" required:"false"`
}

func (s *Service) ListarGrupos(ctx context.Context, q string) ([]GrupoProduto, error) {
	if err := podeVerAux(ctx); err != nil {
		return nil, err
	}
	var out []GrupoProduto
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = listarGruposProdutos(ctx, tx, q, nil)
		return err
	})
	return nonNil(out), err
}

func listarGruposProdutos(ctx context.Context, tx pgx.Tx, q string, id *uuid.UUID) ([]GrupoProduto, error) {
	termos := busca.Termos(q)
	fuzzy, err := busca.Sonda(ctx, tx, "grupos_produtos", busca.SemAcento("nome"), termos)
	if err != nil {
		return nil, err
	}
	cond, args := busca.Todas(busca.SemAcento("g.nome"), termos, fuzzy, false, []any{id})
	if cond == "" {
		cond = "true"
	}
	rows, err := tx.Query(ctx, `SELECT g.id, g.nome, g.pai_id, coalesce(p.nome,''), g.slug, g.regras_fiscais,
			(SELECT count(*) FROM itens i WHERE i.grupo_id = g.id AND i.deleted_at IS NULL AND i.pai_id IS NULL),
			(SELECT a.id FROM itens i JOIN anexos a ON a.entidade = 'produto:foto' AND a.entidade_id = i.id WHERE i.grupo_id = g.id AND i.tipo = 'produto' AND i.deleted_at IS NULL AND i.pai_id IS NULL ORDER BY i.nome, a.ordem, a.created_at LIMIT 1),
			coalesce(u.nome,''), g.created_at, g.updated_at
		FROM grupos_produtos g LEFT JOIN grupos_produtos p ON p.id = g.pai_id LEFT JOIN users u ON u.id = g.created_by
		WHERE `+cond+` AND ($1::uuid IS NULL OR g.id = $1) ORDER BY coalesce(p.nome, g.nome), g.pai_id NULLS FIRST, g.nome`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (GrupoProduto, error) {
		var g GrupoProduto
		var regras []byte
		err := r.Scan(&g.ID, &g.Nome, &g.PaiID, &g.PaiNome, &g.Slug, &regras, &g.Itens, &g.FotoID, &g.CriadoPor, &g.CriadoEm, &g.AtualizadoEm)
		if err == nil {
			err = db.DecodificarJSON(regras, &g.RegrasFiscais, "grupos_produtos.regras_fiscais")
		}
		g.RegrasFiscais = nonNil(g.RegrasFiscais)
		return g, err
	})
}

func (s *Service) SalvarGrupo(ctx context.Context, id uuid.UUID, in GrupoProdutoInput) (GrupoProduto, error) {
	if err := perms.Require(ctx, perms.CriarOuEditar("itens.auxiliares", id)); err != nil {
		return GrupoProduto{}, err
	}
	f := apperr.Fields{}
	if !texto.CabeLista(f, "regras_fiscais", len(in.RegrasFiscais), texto.MaxLinhasFilho, "A lista de regras fiscais") {
		return GrupoProduto{}, f.Err()
	}
	in.Nome = strings.TrimSpace(in.Nome)
	if in.Nome == "" {
		f.Add("nome", "Informe o nome.")
	}
	if in.PaiID != nil && *in.PaiID == id {
		f.Add("pai_id", "O grupo não pode ser pai dele mesmo.")
	}
	ConferirRegras(f, "regras_fiscais", in.RegrasFiscais)
	if err := f.Err(); err != nil {
		return GrupoProduto{}, err
	}
	slug := br.Slug(in.Slug)
	if slug == "" {
		slug = br.Slug(in.Nome)
	}
	regras, _ := json.Marshal(nonNil(in.RegrasFiscais))
	pr := authctx.Atual(ctx)
	var out GrupoProduto
	erroVisibilidade := podeVerAux(ctx)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if in.PaiID != nil {
			var paiDoPai *uuid.UUID
			if err := tx.QueryRow(ctx, `SELECT pai_id FROM grupos_produtos WHERE id = $1`, *in.PaiID).Scan(&paiDoPai); err != nil {
				return apperr.Invalid(map[string]string{"pai_id": "Grupo pai não encontrado."})
			}
			if paiDoPai != nil && *paiDoPai == id {
				return apperr.Invalid(map[string]string{"pai_id": "Isso criaria um ciclo entre os grupos."})
			}
		}
		var regrasAntes []RegraFiscal
		if id != uuid.Nil {
			var raw []byte
			if err := tx.QueryRow(ctx, `SELECT regras_fiscais FROM grupos_produtos WHERE id = $1`, id).Scan(&raw); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			db.DecodificarJSONOuVazio(ctx, raw, &regrasAntes, "grupos_produtos.regras_fiscais")
		}
		avisos, err := AvisosDeGrupoDesconhecido(ctx, tx, in.RegrasFiscais, regrasAntes)
		if err != nil {
			return err
		}
		if id == uuid.Nil {
			id = uuid.Must(uuid.NewV7())
			if _, err := tx.Exec(ctx, `INSERT INTO grupos_produtos (id, tenant_id, nome, pai_id, slug, regras_fiscais, created_by) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6)`,
				id, in.Nome, in.PaiID, slug, regras, pr.AtorID()); err != nil {
				return err
			}
		} else {
			if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Grupo", `SELECT updated_at FROM grupos_produtos WHERE id = $1 FOR NO KEY UPDATE`, id); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `UPDATE grupos_produtos SET nome = $2, pai_id = $3, slug = $4, regras_fiscais = $5 WHERE id = $1`, id, in.Nome, in.PaiID, slug, regras)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return apperr.NotFound("Grupo")
			}
		}
		if err := audit.Log(ctx, tx, "grupo_produto", id, "salvo", map[string]any{"nome": in.Nome}); err != nil {
			return err
		}
		if erroVisibilidade != nil {
			return nil
		}
		grupos, err := listarGruposProdutos(ctx, tx, "", &id)
		if err != nil {
			return err
		}
		if len(grupos) == 0 {
			return apperr.NotFound("Grupo")
		}
		out = grupos[0]
		out.Avisos = avisos
		return nil
	})
	if err != nil {
		return out, db.ConflitoEmCampo(err, "nome", "Já existe um grupo com este nome.", edicao.CodigoVersaoDesatualizada)
	}
	return out, erroVisibilidade
}

func (s *Service) ExcluirGrupo(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "itens.auxiliares.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		defer func() {
			if err == nil {
				err = audit.Log(ctx, tx, "grupo_produto", id, "excluido", nil)
			}
		}()
		if err := edicao.TravarColecao(ctx, tx, "campo_config"); err != nil {
			return err
		}
		// Solta os itens antes de excluir, produto antes das variações (PaisPrimeiro): o ON DELETE SET NULL da chave faria isso
		// num UPDATE só, que o Postgres recusa (27000) quando há variações.
		if err := travarItens(ctx, tx, "grupo_id = ANY($1)", []uuid.UUID{id}); err != nil {
			return err
		}
		for _, passo := range PaisPrimeiro("") {
			// x:ok sql: passo é uma condição fixa de PaisPrimeiro; o grupo vai em $1
			if _, err := tx.Exec(ctx, `UPDATE itens SET grupo_id = NULL WHERE grupo_id = $1 AND `+passo, id); err != nil {
				return err
			}
		}
		var liberado bool
		err = tx.QueryRow(ctx, `DELETE FROM grupos_produtos WHERE id = $1 RETURNING campo_sem_estoque`, id).Scan(&liberado)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Grupo")
		}
		if err != nil || !liberado {
			return err
		}
		// A lista de grupos liberados pode mudar sem passar pelo formulário do Campo.
		_, err = tx.Exec(ctx, `INSERT INTO campo_config (tenant_id, edicao_atualizado_em) VALUES (app_tenant(), clock_timestamp())
			ON CONFLICT (tenant_id) DO UPDATE SET edicao_atualizado_em = greatest(clock_timestamp(), campo_config.edicao_atualizado_em + interval '1 microsecond')`)
		return err
	})
}

// ---------- Tabelas de preço (valores de venda) ----------

type TabelaPreco struct {
	AtualizadoEm    time.Time   `json:"atualizado_em"`
	ID              uuid.UUID   `json:"id"`
	Nome            string      `json:"nome"`
	LucroPct        string      `json:"lucro_pct,omitempty" doc:"Margem sugerida (%)"`
	MediaLucro      string      `json:"media_lucro,omitempty" doc:"Média da margem praticada nos produtos (%)"`
	FormaUtilizacao string      `json:"forma_utilizacao" enum:"ilimitada,regras"`
	Padrao          bool        `json:"padrao"`
	PrecoDaLoja     bool        `json:"preco_da_loja" doc:"Preço próprio de uma loja: produto sem preço nela segue a tabela padrão"`
	Ativo           bool        `json:"ativo"`
	Lojas           []uuid.UUID `json:"lojas"`
	PodeAlterar     bool        `json:"pode_alterar" doc:"O usuário tem acesso a todas as lojas da tabela (sem isso, salvar, excluir e alterar preços ou regras retornam 403)"`
}

type TabelaPrecoInput struct {
	edicao.Precondicao
	Base            string      `json:"base,omitempty" required:"false" enum:"custo,valor_atual,fixo" doc:"Base para inicializar preços: custo com margem (padrão na criação), preço de venda atual ou valor fixo"`
	ValorFixo       string      `json:"valor_fixo,omitempty" required:"false" doc:"Preço inicial quando base=fixo"`
	Nome            string      `json:"nome" minLength:"1" maxLength:"60"`
	LucroPct        string      `json:"lucro_pct,omitempty" required:"false"`
	FormaUtilizacao string      `json:"forma_utilizacao,omitempty" required:"false" enum:"ilimitada,regras,"`
	Padrao          bool        `json:"padrao,omitempty" required:"false"`
	Ativo           *bool       `json:"ativo,omitempty" required:"false"`
	Lojas           []uuid.UUID `json:"lojas" maxItems:"200" minItems:"1"`
}

func (s *Service) ListarTabelas(ctx context.Context) ([]TabelaPreco, error) {
	if err := podeVerAux(ctx); err != nil {
		return nil, err
	}
	verCustos := perms.PodeVerCustos(ctx)
	var out []TabelaPreco
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT t.id, t.nome, t.lucro_pct, coalesce((SELECT avg(p.lucro_pct) FROM item_precos p JOIN itens i ON i.id = p.item_id WHERE p.tabela_id = t.id AND i.deleted_at IS NULL), t.lucro_pct),
				t.forma_utilizacao, t.padrao, `+TabelaPropriaSQL("t")+`, t.ativo, t.updated_at, coalesce(array_agg(tl.loja_id) FILTER (WHERE tl.loja_id IS NOT NULL), '{}')
			FROM tabelas_preco t LEFT JOIN tabela_preco_lojas tl ON tl.tabela_id = t.id GROUP BY t.id ORDER BY t.padrao DESC, t.nome`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (TabelaPreco, error) {
			var t TabelaPreco
			var lucro, media decimal.Decimal
			err := r.Scan(&t.ID, &t.Nome, &lucro, &media, &t.FormaUtilizacao, &t.Padrao, &t.PrecoDaLoja, &t.Ativo, &t.AtualizadoEm, &t.Lojas)
			if verCustos {
				t.LucroPct = num.S2(lucro)
				t.MediaLucro = num.S2(media)
			}
			return t, err
		})
		if err != nil {
			return err
		}
		permitidas, todas, err := perms.Lojas(ctx, tx)
		for i := range out {
			out[i].PodeAlterar = perms.TodasNaLista(permitidas, todas, lojasQueRestringem(out[i].Padrao, out[i].Lojas))
		}
		return err
	})
	return nonNil(out), err
}

// inserirTabelaTx é o único ponto que cria uma linha de tabela de preço (a tela e a migração).
func inserirTabelaTx(ctx context.Context, tx pgx.Tx, nome string, lucro decimal.Decimal, forma string, padrao, ativo bool) (uuid.UUID, error) {
	id := uuid.Must(uuid.NewV7())
	_, err := tx.Exec(ctx, `INSERT INTO tabelas_preco (id, tenant_id, nome, lucro_pct, forma_utilizacao, padrao, ativo) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6)`,
		id, nome, lucro, forma, padrao, ativo)
	return id, err
}

func (s *Service) SalvarTabela(ctx context.Context, id uuid.UUID, in TabelaPrecoInput) (TabelaPreco, error) {
	if err := perms.Require(ctx, perms.CriarOuEditar("itens.auxiliares", id)); err != nil {
		return TabelaPreco{}, err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "lojas", len(in.Lojas), texto.MaxLojas, "A lista de lojas") {
		return TabelaPreco{}, f.Err()
	}
	podeVerCusto := perms.PodeVerCustos(ctx)
	if in.Base == "" && (id == uuid.Nil || (podeVerCusto && in.LucroPct != "")) {
		in.Base = "custo"
	}
	if id != uuid.Nil && !podeVerCusto && strings.TrimSpace(in.LucroPct) != "" {
		return TabelaPreco{}, apperr.Forbidden("Você precisa de permissão para ver o custo dos itens para alterar o lucro da tabela de preço.")
	}
	if in.Base == "custo" && !podeVerCusto {
		return TabelaPreco{}, apperr.Forbidden("Você precisa de permissão para ver o custo dos itens para usá-lo como base da tabela de preço.")
	}
	f := apperr.Fields{}
	in.Nome = strings.TrimSpace(in.Nome)
	lucro := num.Dec(f, "lucro_pct", in.LucroPct)
	var lucroEdicao *decimal.Decimal
	if in.LucroPct != "" || in.Base == "custo" {
		lucroEdicao = &lucro
	}

	if len(in.Lojas) == 0 {
		f.Add("lojas", "Selecione pelo menos uma loja.")
	}
	if err := f.Err(); err != nil {
		return TabelaPreco{}, err
	}
	if in.FormaUtilizacao == "" {
		in.FormaUtilizacao = "ilimitada"
	}
	acaoSalvar := "atualizada"
	if id == uuid.Nil {
		acaoSalvar = "criada"
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		var retrato *audit.Estado
		if id != uuid.Nil {
			if retrato, err = audit.Retratar(ctx, tx, `SELECT t.*, (SELECT array_agg(loja_id ORDER BY loja_id) FROM tabela_preco_lojas WHERE tabela_id = t.id) AS lojas,
			(SELECT count(*) FROM item_precos WHERE tabela_id = t.id) AS precos FROM tabelas_preco t WHERE id = $1`, id); err != nil {
				return err
			}
		}
		defer func() {
			if err == nil && retrato.Mudou(ctx, &err) {
				err = audit.Log(ctx, tx, "tabela_preco", id, acaoSalvar, map[string]any{"nome": in.Nome, "lojas": len(in.Lojas), "base": in.Base})
			}
		}()
		fl := apperr.Fields{}
		precisao, err := num.LerPrecisao(ctx, tx)
		if err != nil {
			return err
		}
		var fixo decimal.Decimal
		if in.Base == "fixo" {
			fixo = precisao.Unitario(fl, "valor_fixo", in.ValorFixo)
			if strings.TrimSpace(in.ValorFixo) == "" || fixo.IsNegative() {
				fl.Add("valor_fixo", "Informe um valor fixo igual ou maior que zero.")
			}
		}
		if err := confere(ctx, tx, fl, "lojas", "lojas", in.Lojas...); err != nil {
			return err
		}
		if err := fl.Err(); err != nil {
			return err
		}
		if err := exigirLojasDe(ctx, tx, lojasDaTabelaPreco, id, in.Lojas); err != nil {
			return err
		}
		if id != uuid.Nil {
			if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Tabela de preço", `SELECT updated_at FROM tabelas_preco WHERE id = $1 FOR UPDATE`, id); err != nil {
				return err
			}
		}
		// Copia o preço da tabela padrão anterior mesmo quando a nova tabela vira padrão.
		var tabelaAtual *uuid.UUID
		if in.Base == "valor_atual" {
			if err := tx.QueryRow(ctx, `SELECT (SELECT id FROM tabelas_preco WHERE padrao LIMIT 1)`).Scan(&tabelaAtual); err != nil {
				return err
			}
		}
		if in.Padrao {
			if _, err := tx.Exec(ctx, `UPDATE tabelas_preco SET padrao = false WHERE padrao AND id <> $1`, id); err != nil {
				return err
			}
		}
		if id == uuid.Nil {
			if id, err = inserirTabelaTx(ctx, tx, in.Nome, lucro, in.FormaUtilizacao, in.Padrao, boolOr(in.Ativo, true)); err != nil {
				return err
			}
		} else {
			var eraPadrao bool
			if err := tx.QueryRow(ctx, `SELECT padrao FROM tabelas_preco WHERE id = $1`, id).Scan(&eraPadrao); err != nil {
				return apperr.NotFound("Tabela de preço")
			}
			if eraPadrao && !in.Padrao {
				return apperr.Invalid(map[string]string{"padrao": "Marque outra tabela como padrão antes de desmarcar esta."})
			}
			if _, err := tx.Exec(ctx, `UPDATE tabelas_preco SET nome = $2, lucro_pct = coalesce($3, lucro_pct), forma_utilizacao = $4, padrao = $5, ativo = $6 WHERE id = $1`,
				id, in.Nome, lucroEdicao, in.FormaUtilizacao, in.Padrao, boolOr(in.Ativo, true)); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM tabela_preco_lojas WHERE tabela_id = $1`, id); err != nil {
			return err
		}
		for _, l := range in.Lojas {
			if _, err := tx.Exec(ctx, `INSERT INTO tabela_preco_lojas (tenant_id, tabela_id, loja_id) VALUES (app_tenant(), $1, $2)`, id, l); err != nil {
				return err
			}
		}
		if in.Base == "" {
			return nil // Edição dos dados da tabela sem inicializar preços.
		}
		// Limita a margem derivada à precisão de item_precos, para que
		// um preço independente do custo nunca falhe por causa do custo.
		_, err = tx.Exec(ctx, `WITH precos AS (
			SELECT i.id, i.custo + i.despesas_acessorias + i.outras_despesas AS custo,
				coalesce(p.valor, 0) AS valor_atual
			FROM itens i LEFT JOIN item_precos p ON p.item_id = i.id AND p.tabela_id = $6
			WHERE i.tipo = 'produto' AND i.deleted_at IS NULL AND EXISTS (SELECT 1 FROM item_lojas il WHERE il.item_id = i.id AND il.loja_id = ANY($3))
		), calculados AS (
			SELECT id, custo, round(CASE $4::text
				WHEN 'custo' THEN custo * (1 + $2::numeric/100)
				WHEN 'valor_atual' THEN valor_atual
				WHEN 'fixo' THEN $5::numeric
			END, $7::integer) AS valor
			FROM precos
		)
		INSERT INTO item_precos (tenant_id, item_id, tabela_id, lucro_pct, valor)
			SELECT app_tenant(), id, $1, CASE
				WHEN $4 = 'custo' THEN $2::numeric
				WHEN custo > 0 THEN greatest(-99999.9999, least(99999.9999, round((valor / custo - 1) * 100, 4)))
				ELSE 0
			END, valor FROM calculados
			ON CONFLICT DO NOTHING`, id, lucro, in.Lojas, in.Base, fixo, tabelaAtual, num.Casas(precisao.Valores, 2))
		return err
	})
	if err != nil {
		return TabelaPreco{}, db.ConflitoEmCampo(err, "nome", "Já existe uma tabela com este nome.", edicao.CodigoVersaoDesatualizada)
	}
	l, err := s.ListarTabelas(ctx)
	for _, t := range l {
		if t.ID == id {
			return t, nil
		}
	}
	return TabelaPreco{}, err
}

func (s *Service) ExcluirTabela(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "itens.auxiliares.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		defer func() {
			if err == nil {
				err = audit.Log(ctx, tx, "tabela_preco", id, "excluida", nil)
			}
		}()
		if err := exigirLojasDe(ctx, tx, lojasDaTabelaPreco, id, nil); err != nil {
			return err
		}
		var padrao bool
		if err := tx.QueryRow(ctx, `SELECT padrao FROM tabelas_preco WHERE id = $1`, id).Scan(&padrao); err != nil {
			return apperr.NotFound("Tabela de preço")
		}
		if padrao {
			return apperr.Conflict("A tabela padrão não pode ser excluída. Marque outra como padrão antes.")
		}
		_, err = tx.Exec(ctx, `DELETE FROM tabelas_preco WHERE id = $1`, id)
		if db.Violou(err, db.PGChaveEstrangeira) {
			return apperr.Conflict("Esta tabela de preço está em uso por pedidos e não pode ser excluída. Desative-a em vez de excluí-la.")
		}
		return err
	})
}

// ---------- Grades ----------

type Grade struct {
	ID           uuid.UUID `json:"id"`
	Nome         string    `json:"nome"`
	Valores      []string  `json:"valores"`
	AtualizadoEm time.Time `json:"atualizado_em"`
}

type GradeInput struct {
	edicao.Precondicao
	Nome    string   `json:"nome" minLength:"1" maxLength:"60"`
	Valores []string `json:"valores" maxItems:"500" minItems:"1"`
}

func (s *Service) ListarGrades(ctx context.Context) ([]Grade, error) {
	if err := podeVerAux(ctx); err != nil {
		return nil, err
	}
	var out []Grade
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, nome, valores, updated_at FROM grades ORDER BY nome`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Grade])
		return err
	})
	return nonNil(out), err
}

func (s *Service) SalvarGrade(ctx context.Context, id uuid.UUID, in GradeInput) (Grade, error) {
	if err := perms.Require(ctx, perms.CriarOuEditar("itens.auxiliares", id)); err != nil {
		return Grade{}, err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "valores", len(in.Valores), texto.MaxOpcoes, "A lista de valores") {
		return Grade{}, f.Err()
	}
	g := Grade{ID: id, Nome: strings.TrimSpace(in.Nome)}
	vistos := map[string]bool{}
	for _, v := range in.Valores {
		v = strings.TrimSpace(v)
		if v != "" && !vistos[strings.ToLower(v)] {
			g.Valores = append(g.Valores, v)
			vistos[strings.ToLower(v)] = true
		}
	}
	if len(g.Valores) == 0 {
		return g, apperr.Invalid(map[string]string{"valores": "Adicione pelo menos uma variação."})
	}
	acaoSalvar := "atualizada"
	if id == uuid.Nil {
		acaoSalvar = "criada"
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		var retrato *audit.Estado
		if id != uuid.Nil {
			if retrato, err = audit.Retratar(ctx, tx, `SELECT * FROM grades WHERE id = $1`, id); err != nil {
				return err
			}
		}
		defer func() {
			if err == nil && retrato.Mudou(ctx, &err) {
				err = audit.Log(ctx, tx, "grade", g.ID, acaoSalvar, map[string]any{"nome": g.Nome})
			}
		}()
		if id != uuid.Nil {
			if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Grade", `SELECT updated_at FROM grades WHERE id = $1 FOR UPDATE`, id); err != nil {
				return err
			}
		}
		if id == uuid.Nil {
			g.ID = uuid.Must(uuid.NewV7())
			return tx.QueryRow(ctx, `INSERT INTO grades (id, tenant_id, nome, valores) VALUES ($1, app_tenant(), $2, $3) RETURNING updated_at`, g.ID, g.Nome, g.Valores).Scan(&g.AtualizadoEm)
		}
		err = tx.QueryRow(ctx, `UPDATE grades SET nome = $2, valores = $3 WHERE id = $1 RETURNING updated_at`, id, g.Nome, g.Valores).Scan(&g.AtualizadoEm)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Grade")
		}
		return err
	})
	return g, db.ConflitoEmCampo(err, "nome", "Já existe uma grade com este nome.", edicao.CodigoVersaoDesatualizada)
}

func (s *Service) ExcluirGrades(ctx context.Context, ids []uuid.UUID) (int, error) {
	if err := perms.Require(ctx, "itens.auxiliares.excluir"); err != nil {
		return 0, err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "ids", len(ids), texto.MaxIDsLote, "A lista de grades") {
		return 0, f.Err()
	}
	n := 0
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		defer func() {
			if err == nil && n > 0 {
				err = audit.Log(ctx, tx, "grade", authctx.Atual(ctx).TenantID, "excluidas_em_massa", map[string]any{"quantidade": n})
			}
		}()
		tag, err := tx.Exec(ctx, `DELETE FROM grades WHERE id = ANY($1)`, ids)
		n = int(tag.RowsAffected())
		return err
	})
	return n, err
}

// ---------- Modelos de etiqueta ----------

type CampoEtiqueta struct {
	Campo       string  `json:"campo" enum:"nome,codigo,codigo_barras,valor,descricao,texto,lote,validade,preco_promocional,preco_de,localizacao" jsonschema:"O que imprimir. Valores: nome, codigo, codigo_barras, valor, descricao, texto, lote, validade, preco_promocional, preco_de, localizacao" doc:"localizacao é impressa apenas com a chave «Localização de estoque» ativada; lote e validade só são impressos quando a etiqueta é gerada em Estoque › Lotes; preco_promocional é o valor da tabela escolhida quando é menor que o da padrão; preco_de é o valor da padrão (riscado) nesse mesmo caso"`
	Texto       string  `json:"texto,omitempty" required:"false" maxLength:"500" doc:"Para campo=texto"`
	X           float64 `json:"x" doc:"Posição horizontal do campo, em mm, a partir da borda esquerda da etiqueta"`
	Y           float64 `json:"y" doc:"Posição vertical do campo, em mm, a partir do topo da etiqueta"`
	Largura     float64 `json:"largura" doc:"Largura do campo, em mm"`
	Altura      float64 `json:"altura" doc:"Altura do campo, em mm"`
	FontePt     float64 `json:"fonte_pt,omitempty" required:"false" jsonschema:"tamanho da fonte em pontos (omitido = o da etiqueta)"`
	Negrito     bool    `json:"negrito,omitempty" required:"false" jsonschema:"true imprime em negrito"`
	Italico     bool    `json:"italico,omitempty" required:"false" jsonschema:"true imprime em itálico"`
	Sublinhado  bool    `json:"sublinhado,omitempty" required:"false" jsonschema:"true imprime sublinhado"`
	Alinhamento string  `json:"alinhamento,omitempty" required:"false" enum:"esquerda,centro,direita," jsonschema:"Valores: esquerda, centro, direita; vazio: esquerda"`
}

type ConfigEtiqueta struct {
	Padrao            string          `json:"padrao" doc:"personalizado ou um padrão de fábrica (ex.: pimaco-6180)"`
	AlturaMM          float64         `json:"altura_mm" minimum:"5" jsonschema:"altura da etiqueta em mm (mínimo 5)"`
	LarguraMM         float64         `json:"largura_mm" minimum:"5" jsonschema:"largura da etiqueta em mm (mínimo 5)"`
	Pagina            string          `json:"pagina" enum:"a4,carta,bobina" jsonschema:"Tipo de folha. Valores: a4, carta, bobina"`
	Colunas           int             `json:"colunas" minimum:"1" maximum:"20" jsonschema:"etiquetas por linha na folha (de 1 a 20)"`
	Linhas            int             `json:"linhas" minimum:"1" maximum:"40" jsonschema:"linhas de etiquetas por folha (de 1 a 40)"`
	MargemSuperiorMM  float64         `json:"margem_superior_mm" minimum:"0" jsonschema:"margem superior da folha em mm"`
	MargemLateralMM   float64         `json:"margem_lateral_mm" minimum:"0" jsonschema:"margem lateral da folha em mm"`
	PassoVerticalMM   float64         `json:"passo_vertical_mm" minimum:"0" doc:"Densidade vertical: distância entre o topo de uma linha e o da próxima"`
	PassoHorizontalMM float64         `json:"passo_horizontal_mm" minimum:"0" doc:"Densidade horizontal: distância entre o início de uma coluna e o da próxima"`
	DescricaoTopo     string          `json:"descricao_topo,omitempty" required:"false" jsonschema:"texto fixo impresso no topo de cada etiqueta"`
	LimiteCaracteres  int             `json:"limite_caracteres,omitempty" required:"false" jsonschema:"máximo de caracteres do nome impresso (vazio ou 0 = sem limite)"`
	Fonte             string          `json:"fonte" enum:"helvetica,courier,times" jsonschema:"Valores: helvetica, courier, times"`
	FontePt           float64         `json:"fonte_pt" minimum:"4" maximum:"40" jsonschema:"tamanho padrão da fonte em pontos (de 4 a 40)"`
	TabelaID          *uuid.UUID      `json:"tabela_id,omitempty" required:"false" doc:"Tabela de preço do valor impresso (vazio: padrão)"`
	Campos            []CampoEtiqueta `json:"campos" maxItems:"100" jsonschema:"campos impressos na etiqueta, com posição e estilo"`
}

type ModeloEtiqueta struct {
	ID           uuid.UUID      `json:"id"`
	Nome         string         `json:"nome"`
	Config       ConfigEtiqueta `json:"config"`
	AtualizadoEm time.Time      `json:"atualizado_em"`
}

type ModeloEtiquetaInput struct {
	edicao.Precondicao
	Nome   string         `json:"nome" minLength:"1" maxLength:"60"`
	Config ConfigEtiqueta `json:"config"`
}

func (s *Service) ListarModelos(ctx context.Context) ([]ModeloEtiqueta, error) {
	if err := podeVerAux(ctx); err != nil {
		return nil, err
	}
	var out []ModeloEtiqueta
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, nome, config, updated_at FROM modelos_etiqueta ORDER BY nome`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ModeloEtiqueta, error) {
			var m ModeloEtiqueta
			var cfg []byte
			err := r.Scan(&m.ID, &m.Nome, &cfg, &m.AtualizadoEm)
			if err == nil {
				err = db.DecodificarJSON(cfg, &m.Config, "modelos_etiqueta.config")
			}
			m.Config.Campos = nonNil(m.Config.Campos)
			return m, err
		})
		return err
	})
	return nonNil(out), err
}

func (s *Service) SalvarModelo(ctx context.Context, id uuid.UUID, in ModeloEtiquetaInput) (ModeloEtiqueta, error) {
	if err := perms.Require(ctx, perms.CriarOuEditar("itens.auxiliares", id)); err != nil {
		return ModeloEtiqueta{}, err
	}
	c := in.Config
	f := apperr.Fields{}
	if !texto.CabeLista(f, "config.campos", len(c.Campos), texto.MaxColunas, "A lista de campos") {
		return ModeloEtiqueta{}, f.Err()
	}
	if c.Pagina != "bobina" {
		larguraPag, alturaPag := 210.0, 297.0
		if c.Pagina == "carta" {
			larguraPag, alturaPag = 215.9, 279.4
		}
		passoH, passoV := c.PassoHorizontalMM, c.PassoVerticalMM
		if passoH < c.LarguraMM {
			passoH = c.LarguraMM
		}
		if passoV < c.AlturaMM {
			passoV = c.AlturaMM
		}
		if c.MargemLateralMM+passoH*float64(c.Colunas-1)+c.LarguraMM > larguraPag+0.5 {
			f.Add("config.colunas", "As colunas não cabem na largura da página.")
		}
		if c.MargemSuperiorMM+passoV*float64(c.Linhas-1)+c.AlturaMM > alturaPag+0.5 {
			f.Add("config.linhas", "As linhas não cabem na altura da página.")
		}
	}
	for i, k := range c.Campos {
		if k.X < 0 || k.Y < 0 || k.X+k.Largura > c.LarguraMM+0.5 || k.Y+k.Altura > c.AlturaMM+0.5 {
			f.Add("config.campos["+strconv.Itoa(i)+"]", "O campo excede a borda da etiqueta.")
		}
		texto.Cabe(f, "config.campos["+strconv.Itoa(i)+"].texto", k.Texto, texto.MaxTextoCurto, "O texto do campo")
	}
	if err := f.Err(); err != nil {
		return ModeloEtiqueta{}, err
	}
	c.Campos = nonNil(c.Campos)
	cfg, _ := json.Marshal(c)
	m := ModeloEtiqueta{ID: id, Nome: strings.TrimSpace(in.Nome), Config: c}
	acaoSalvar := "atualizado"
	if id == uuid.Nil {
		acaoSalvar = "criado"
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		var retrato *audit.Estado
		if id != uuid.Nil {
			if retrato, err = audit.Retratar(ctx, tx, `SELECT * FROM modelos_etiqueta WHERE id = $1`, id); err != nil {
				return err
			}
		}
		defer func() {
			if err == nil && retrato.Mudou(ctx, &err) {
				err = audit.Log(ctx, tx, "modelo_etiqueta", m.ID, acaoSalvar, map[string]any{"nome": m.Nome})
			}
		}()
		if id != uuid.Nil {
			if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Modelo de etiqueta", `SELECT updated_at FROM modelos_etiqueta WHERE id = $1 FOR UPDATE`, id); err != nil {
				return err
			}
		}
		if id == uuid.Nil {
			m.ID = uuid.Must(uuid.NewV7())
			return tx.QueryRow(ctx, `INSERT INTO modelos_etiqueta (id, tenant_id, nome, config) VALUES ($1, app_tenant(), $2, $3) RETURNING updated_at`, m.ID, m.Nome, cfg).Scan(&m.AtualizadoEm)
		}
		err = tx.QueryRow(ctx, `UPDATE modelos_etiqueta SET nome = $2, config = $3 WHERE id = $1 RETURNING updated_at`, id, m.Nome, cfg).Scan(&m.AtualizadoEm)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Modelo de etiqueta")
		}
		return err
	})
	return m, db.ConflitoEmCampo(err, "nome", "Já existe um modelo com este nome.", edicao.CodigoVersaoDesatualizada)
}

func (s *Service) ExcluirModelo(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "itens.auxiliares.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		defer func() {
			if err == nil {
				err = audit.Log(ctx, tx, "modelo_etiqueta", id, "excluido", nil)
			}
		}()
		tag, err := tx.Exec(ctx, `DELETE FROM modelos_etiqueta WHERE id = $1`, id)
		if err == nil && tag.RowsAffected() == 0 {
			return apperr.NotFound("Modelo de etiqueta")
		}
		return err
	})
}

// EtiquetaItem é uma linha para impressão (produtos com variação saem como "Nome - Variação").
type EtiquetaItem struct {
	ID           uuid.UUID `json:"id"`
	Codigo       string    `json:"codigo"`
	CodigoBarras string    `json:"codigo_barras" doc:"vazio: SEM GTIN"`
	Nome         string    `json:"nome"`
	Valor        string    `json:"valor"`
	ValorPadrao  string    `json:"valor_padrao" doc:"Valor na tabela padrão; com a tabela escolhida menor que ele, o valor da etiqueta é promocional (campos preco_promocional e preco_de)"`
	Estoque      string    `json:"estoque"`
	CriadoEm     time.Time `json:"criado_em"`
	// OE-10: as embalagens com código de barras próprio; a etiqueta pode sair com o da caixa em vez do da unidade
	Embalagens  []EtiquetaEmbalagem `json:"embalagens"`
	Localizacao string              `json:"localizacao,omitempty" required:"false" doc:"Localização no estoque (apenas com a chave ativada)"`
	FotoID      *uuid.UUID          `json:"foto_id,omitempty" required:"false" doc:"Foto principal do produto"`
}

// EtiquetaEmbalagem é uma embalagem com código de barras que a etiqueta pode imprimir no lugar do código da unidade.
type EtiquetaEmbalagem struct {
	ID           uuid.UUID `json:"id"`
	Nome         string    `json:"nome"`
	Sigla        string    `json:"sigla"`
	Fator        string    `json:"fator"`
	CodigoBarras string    `json:"codigo_barras"`
	Valor        string    `json:"valor" doc:"Preço da embalagem: o próprio, ou o da unidade × fator"`
}

// ItensParaEtiqueta lista produtos (expandindo variações) para a tela Gerar etiquetas.
// «tabela» é o id da tabela de preço (vazio = a padrão). Ilegível é recusado: se virasse a padrão, a etiqueta sairia com outro preço.
func (s *Service) ItensParaEtiqueta(ctx context.Context, f Filtro, tabela string) ([]EtiquetaItem, int, error) {
	if err := perms.Require(ctx, "itens.produtos.ver"); err != nil {
		return nil, 0, err
	}
	campos := apperr.Fields{}
	tabelaID := db.IDPtrFiltro(campos, "tabela_id", tabela)
	if err := campos.Err(); err != nil {
		return nil, 0, err
	}
	jan := s.db.Janela(ctx, f.Page, f.PerPage, 500)
	f.Page, f.PerPage = jan.Page, jan.Per
	if err := s.restringir(ctx, Produto, &f); err != nil {
		return nil, 0, err
	}
	from, args := s.montar(Produto, f, true)
	ca := db.NovasCondicoes().ComArgs(args...)
	tab := ca.Param(tabelaID)
	args = ca.Args
	var out []EtiquetaItem
	total := 0
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		base := `WITH pais AS (SELECT i.id` + from + `)
			SELECT x.id, x.codigo, coalesce(x.codigo_barras,''), x.nome, app_localizacao_estoque(x.id),
				app_casas(coalesce((SELECT p.valor FROM item_precos p JOIN tabelas_preco t ON t.id = p.tabela_id WHERE p.item_id = x.id AND t.id = coalesce(` + tab + `::uuid,
					(SELECT o.id FROM tabelas_preco o JOIN tabela_preco_lojas ol ON ol.tabela_id = o.id AND ol.loja_id = $2::uuid
						WHERE ` + TabelaPropriaSQL("o") + ` AND EXISTS (SELECT 1 FROM item_precos op WHERE op.item_id = x.id AND op.tabela_id = o.id) ORDER BY o.created_at, o.id LIMIT 1),
					(SELECT d.id FROM tabelas_preco d WHERE d.padrao AND d.ativo))), ` + PrecoPadraoDaPropriaSQL("x.id", tab+"::uuid") + `, 0),2)::text,
				app_casas(coalesce((SELECT p.valor FROM item_precos p JOIN tabelas_preco t ON t.id = p.tabela_id WHERE p.item_id = x.id AND t.padrao AND t.ativo LIMIT 1), 0),2)::text,
				app_casas(coalesce((SELECT sum(atual) FROM item_lojas WHERE item_id = x.id AND ($2::uuid IS NULL OR loja_id = $2::uuid) AND ($3::uuid[] IS NULL OR loja_id = ANY($3))), 0),3)::text, x.created_at, ` + anexo.FotoItem("x.id", "x.pai_id") + `
			FROM itens x JOIN pais ON (x.id = pais.id AND NOT x.possui_variacoes) OR x.pai_id = pais.id
			WHERE x.deleted_at IS NULL`
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM (`+base+`) c`, args...).Scan(&total); err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(ca.Proximo())
		rows, err := tx.Query(ctx, base+` ORDER BY x.nome`+limite, append(args, argsJ...)...)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (EtiquetaItem, error) {
			var it EtiquetaItem
			err := r.Scan(&it.ID, &it.Codigo, &it.CodigoBarras, &it.Nome, &it.Localizacao, &it.Valor, &it.ValorPadrao, &it.Estoque, &it.CriadoEm, &it.FotoID)
			it.Embalagens = []EtiquetaEmbalagem{}
			return it, err
		})
		if err != nil || len(out) == 0 {
			return err
		}
		ids := make([]uuid.UUID, len(out))
		pos := map[uuid.UUID]int{}
		for i, it := range out {
			ids[i], pos[it.ID] = it.ID, i
		}
		er, err := tx.Query(ctx, `SELECT item_id, id, nome, sigla, fator::text, codigo_barras, coalesce(preco_venda::text, '') FROM item_embalagens
			WHERE item_id = ANY($1) AND codigo_barras IS NOT NULL ORDER BY fator, nome`, ids)
		if err != nil {
			return err
		}
		defer er.Close()
		for er.Next() {
			var item uuid.UUID
			var e EtiquetaEmbalagem
			if err := er.Scan(&item, &e.ID, &e.Nome, &e.Sigla, &e.Fator, &e.CodigoBarras, &e.Valor); err != nil {
				return err
			}
			e.Fator = num.SemZeros(e.Fator)
			it := &out[pos[item]]
			if e.Valor == "" { // o preço da unidade × fator, com a mesma tabela da etiqueta
				if v, err := decimal.NewFromString(it.Valor); err == nil {
					if fa, err := decimal.NewFromString(e.Fator); err == nil {
						e.Valor = v.Mul(fa).Round(2).String()
					}
				}
			}
			it.Embalagens = append(it.Embalagens, e)
		}
		return er.Err()
	})
	return nonNil(out), total, err
}
