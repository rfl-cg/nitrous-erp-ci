package canais

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

const (
	PermAnunciosVer    = "canais.anuncios.ver"
	PermAnunciosEditar = "canais.anuncios.editar"
)

// VariacaoAnuncioCanal é uma variação do anúncio e o produto (variação do produto, no cadastro) a que está ligada.
type VariacaoAnuncioCanal struct {
	ID            uuid.UUID  `json:"id"`
	ExtVariacaoID string     `json:"ext_variacao_id"`
	SKU           string     `json:"sku"`
	Vinculo       string     `json:"vinculo" enum:"ok,sem,divergente"`
	VinculoOrigem string     `json:"vinculo_origem" enum:",sku,ean,manual"`
	VinculoMotivo string     `json:"vinculo_motivo,omitempty"`
	ItemID        *uuid.UUID `json:"item_id,omitempty"`
	ItemCodigo    string     `json:"item_codigo,omitempty"`
	ItemNome      string     `json:"item_nome,omitempty"`
	FotoID        *uuid.UUID `json:"foto_id,omitempty" doc:"Foto principal do produto vinculado (GET /campo/foto/{id})"`
	Enviar        bool       `json:"enviar" doc:"false: «não enviar» (esta variação não é sincronizada)"`
	QtdCanal      *int       `json:"qtd_canal,omitempty"`
	QtdEnviada    *int       `json:"qtd_enviada,omitempty"`
	SaldoNitrous  *string    `json:"saldo_nitrous,omitempty" doc:"Saldo do produto na loja da conta"`
}

// AnuncioCanal é o anúncio do canal como a API o mostra: o espelho, o vínculo, as regras e o estado do preço.
type AnuncioCanal struct {
	ID               uuid.UUID              `json:"id"`
	ContaID          uuid.UUID              `json:"conta_id"`
	Canal            string                 `json:"canal"`
	ContaApelido     string                 `json:"conta_apelido"`
	ExtID            string                 `json:"ext_id"`
	Titulo           string                 `json:"titulo"`
	Permalink        string                 `json:"permalink,omitempty"`
	SKU              string                 `json:"sku"`
	EstadoCanal      string                 `json:"estado_canal"`
	PrecoCanal       *string                `json:"preco_canal,omitempty"`
	QtdCanal         *int                   `json:"qtd_canal,omitempty"`
	QtdEnviada       *int                   `json:"qtd_enviada,omitempty"`
	Vinculo          string                 `json:"vinculo" enum:"ok,sem,divergente" doc:"ok: vinculado; sem: requer vínculo; divergente: conflito (SKU em mais de um produto) ou variações parcialmente vinculadas"`
	VinculoOrigem    string                 `json:"vinculo_origem" enum:",sku,ean,manual"`
	VinculoMotivo    string                 `json:"vinculo_motivo,omitempty"`
	ItemID           *uuid.UUID             `json:"item_id,omitempty"`
	ItemCodigo       string                 `json:"item_codigo,omitempty"`
	ItemNome         string                 `json:"item_nome,omitempty"`
	FotoID           *uuid.UUID             `json:"foto_id,omitempty" doc:"Foto principal do produto vinculado (GET /campo/foto/{id})"`
	SaldoNitrous     *string                `json:"saldo_nitrous,omitempty" doc:"Saldo do produto na loja da conta"`
	EnviaEstoque     bool                   `json:"envia_estoque"`
	EnviaPreco       bool                   `json:"envia_preco"`
	SyncPausada      bool                   `json:"sync_pausada" doc:"Pausa o envio de estoque e de preço deste anúncio"`
	PrecoFixo        *string                `json:"preco_fixo,omitempty" doc:"Preço fixo do anúncio no canal (vale no lugar do cálculo)"`
	QtdFixa          *int                   `json:"qtd_fixa,omitempty" doc:"Quantidade fixa (regra de estoque reservado)"`
	PrecoEsperado    *string                `json:"preco_esperado,omitempty" doc:"Preço que a regra do canal calcula"`
	PrecoStatus      string                 `json:"preco_status" enum:",ok,divergente,abaixo_margem,sem_preco"`
	PrecoMotivo      string                 `json:"preco_motivo,omitempty"`
	Situacao         string                 `json:"situacao" enum:"ok,sync_pausada,conflito,precisa_vinculo,abaixo_margem,preco_divergente" doc:"Principal pendência do anúncio"`
	VariacoesTotal   int                    `json:"variacoes_total"`
	VariacoesLigadas int                    `json:"variacoes_ligadas"`
	Variacoes        []VariacaoAnuncioCanal `json:"variacoes,omitempty" doc:"Só na consulta de um anúncio"`
	VistoEm          time.Time              `json:"visto_em"`
}

type PaginaAnuncioCanal struct {
	Items   []AnuncioCanal `json:"items"`
	Total   int            `json:"total"`
	Page    int            `json:"page"`
	PerPage int            `json:"per_page"`
}

// FiltroAnuncios: filtro = vinculados | sem_vinculo | conflitos | preco_divergente | pausados.
type FiltroAnuncios struct {
	ContaID uuid.UUID
	Filtro  string
	Estado  string
	Busca   string
	Ordem   string
	Page    int
	PerPage int
}

func situacaoDe(a AnuncioCanal) string {
	switch {
	case a.SyncPausada:
		return "sync_pausada"
	case a.Vinculo == VinculoDivergente:
		return "conflito"
	case a.Vinculo == VinculoSem:
		return "precisa_vinculo"
	case a.PrecoStatus == PrecoAbaixoMargem:
		return "abaixo_margem"
	case a.PrecoStatus == PrecoDivergente:
		return "preco_divergente"
	}
	return "ok"
}

var selectAnuncio = `SELECT a.id, a.conta_id, c.canal, c.apelido, a.ext_id, a.titulo, a.permalink, a.sku, a.estado_canal, a.preco_canal::text, a.qtd_canal, a.qtd_enviada,
	a.vinculo, a.vinculo_origem, a.vinculo_motivo, a.item_id, coalesce(i.codigo, ''), coalesce(i.nome, ''), app_casas(il.atual, 3)::text,
	a.envia_estoque, a.envia_preco, a.sync_pausada, a.preco_fixo::text, a.qtd_fixa, a.preco_esperado::text, a.preco_status, a.preco_motivo,
	(SELECT count(*) FROM mkt_variacoes v WHERE v.anuncio_id = a.id), (SELECT count(*) FROM mkt_variacoes v WHERE v.anuncio_id = a.id AND v.vinculo = 'ok'), a.visto_em, ` + anexo.FotoItem("i.id", "i.pai_id") + `
	FROM mkt_anuncios a JOIN mkt_contas c ON c.id = a.conta_id LEFT JOIN itens i ON i.id = a.item_id LEFT JOIN item_lojas il ON il.item_id = a.item_id AND il.loja_id = c.loja_id`

func lerAnuncio(r pgx.Row) (AnuncioCanal, error) {
	var a AnuncioCanal
	err := r.Scan(&a.ID, &a.ContaID, &a.Canal, &a.ContaApelido, &a.ExtID, &a.Titulo, &a.Permalink, &a.SKU, &a.EstadoCanal, &a.PrecoCanal, &a.QtdCanal, &a.QtdEnviada,
		&a.Vinculo, &a.VinculoOrigem, &a.VinculoMotivo, &a.ItemID, &a.ItemCodigo, &a.ItemNome, &a.SaldoNitrous,
		&a.EnviaEstoque, &a.EnviaPreco, &a.SyncPausada, &a.PrecoFixo, &a.QtdFixa, &a.PrecoEsperado, &a.PrecoStatus, &a.PrecoMotivo, &a.VariacoesTotal, &a.VariacoesLigadas, &a.VistoEm, &a.FotoID)
	a.Situacao = situacaoDe(a)
	return a, err
}

var ordensAnuncio = map[string]string{
	"titulo": "a.titulo, a.id", "-titulo": "a.titulo DESC, a.id", "preco": "a.preco_canal NULLS LAST, a.id", "-preco": "a.preco_canal DESC NULLS LAST, a.id",
	"visto": "a.visto_em, a.id", "-visto": "a.visto_em DESC, a.id", "": "a.titulo, a.id",
}

// ListarAnuncios devolve os anúncios das contas das lojas a que a pessoa tem acesso.
func (s *Service) ListarAnuncios(ctx context.Context, f FiltroAnuncios) (PaginaAnuncioCanal, error) {
	if err := perms.Require(ctx, PermAnunciosVer); err != nil {
		return PaginaAnuncioCanal{}, err
	}
	jan := db.NovaJanela(f.Page, f.PerPage, 25, 200)
	f.Page, f.PerPage = jan.Page, jan.Per
	ordem, ok := ordensAnuncio[f.Ordem]
	if !ok {
		return PaginaAnuncioCanal{}, apperr.Invalid(map[string]string{"ordem": "Ordem inválida (titulo, preco, visto; com «-» na frente para decrescente)."})
	}
	out := PaginaAnuncioCanal{Items: []AnuncioCanal{}, Page: f.Page, PerPage: f.PerPage}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		c := db.NovasCondicoes("c.situacao <> 'desconectada'")
		if f.ContaID != uuid.Nil {
			c.Add("a.conta_id = ?", f.ContaID)
		}
		if f.Estado != "" {
			c.Add("a.estado_canal = ?", f.Estado)
		}
		if err := c.Buscar(ctx, tx, "mkt_anuncios a", busca.Colunas{Texto: []string{"a.titulo"}, Codigo: []string{"a.sku", "a.ext_id"}}, f.Busca); err != nil {
			return err
		}
		switch f.Filtro {
		case "":
		case "vinculados":
			c.Raw("a.vinculo = 'ok'")
		case "sem_vinculo":
			c.Raw("a.vinculo = 'sem'")
		case "conflitos":
			c.Raw("a.vinculo = 'divergente'")
		case "preco_divergente":
			c.Raw("a.preco_status IN ('divergente', 'abaixo_margem')")
		case "pausados":
			c.Raw("(a.sync_pausada OR a.estado_canal = 'pausado')")
		default:
			return apperr.Invalid(map[string]string{"filtro": "Filtro inválido."})
		}
		if restrito {
			c.Add("c.loja_id = ANY(?)", lojas)
		}
		w := " WHERE " + strings.Join(c.Onde, " AND ")
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM mkt_anuncios a JOIN mkt_contas c ON c.id = a.conta_id`+w, c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(c.Proximo())
		c.Args = append(c.Args, argsJ...)
		// x:ok sql: ordem vem de ordensAnuncio (mapa fechado, chave inválida é recusada antes); w de fragmentos com $n
		rows, err := tx.Query(ctx, selectAnuncio+w+fmt.Sprintf(` ORDER BY %s`, ordem)+limite, c.Args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			a, err := lerAnuncio(rows)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, a)
		}
		return rows.Err()
	})
	return out, err
}

// ObterAnuncio devolve um anúncio com as variações (404 para o de outra empresa ou de loja sem acesso).
func (s *Service) ObterAnuncio(ctx context.Context, id uuid.UUID) (AnuncioCanal, error) {
	if err := perms.Require(ctx, PermAnunciosVer); err != nil {
		return AnuncioCanal{}, err
	}
	var a AnuncioCanal
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		a, err = s.lerAnuncioCompleto(ctx, tx, id)
		return err
	})
	return a, err
}

func (s *Service) lerAnuncioCompleto(ctx context.Context, tx pgx.Tx, id uuid.UUID) (AnuncioCanal, error) {
	a, err := lerAnuncio(tx.QueryRow(ctx, selectAnuncio+` WHERE a.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return a, apperr.NotFound("Anúncio")
	}
	if err != nil {
		return a, err
	}
	var loja uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT loja_id FROM mkt_contas WHERE id = $1`, a.ContaID).Scan(&loja); err != nil {
		return a, err
	}
	if err := perms.RequireLoja(ctx, tx, loja); err != nil {
		return a, err
	}
	rows, err := tx.Query(ctx, `SELECT v.id, v.ext_variacao_id, v.sku, v.vinculo, v.vinculo_origem, v.vinculo_motivo, v.item_id, coalesce(i.codigo, ''), coalesce(i.nome, ''), v.envia,
		v.qtd_canal, v.qtd_enviada, app_casas(il.atual, 3)::text, `+anexo.FotoItem("i.id", "i.pai_id")+` FROM mkt_variacoes v LEFT JOIN itens i ON i.id = v.item_id LEFT JOIN item_lojas il ON il.item_id = v.item_id AND il.loja_id = $2
		WHERE v.anuncio_id = $1 ORDER BY v.ext_variacao_id`, id, loja)
	if err != nil {
		return a, err
	}
	defer rows.Close()
	for rows.Next() {
		var v VariacaoAnuncioCanal
		if err := rows.Scan(&v.ID, &v.ExtVariacaoID, &v.SKU, &v.Vinculo, &v.VinculoOrigem, &v.VinculoMotivo, &v.ItemID, &v.ItemCodigo, &v.ItemNome, &v.Enviar, &v.QtdCanal, &v.QtdEnviada, &v.SaldoNitrous, &v.FotoID); err != nil {
			return a, err
		}
		a.Variacoes = append(a.Variacoes, v)
	}
	return a, rows.Err()
}

// confereAnuncio trava o anúncio e exige a conta dele numa loja a que a pessoa tem acesso.
func (s *Service) confereAnuncio(ctx context.Context, tx pgx.Tx, id uuid.UUID) (ContaRef, uuid.UUID, error) {
	var conta uuid.UUID
	err := tx.QueryRow(ctx, `SELECT conta_id FROM mkt_anuncios WHERE id = $1 FOR UPDATE`, id).Scan(&conta)
	if errors.Is(err, pgx.ErrNoRows) {
		return ContaRef{}, uuid.Nil, apperr.NotFound("Anúncio")
	}
	if err != nil {
		return ContaRef{}, uuid.Nil, err
	}
	ref, situacao, err := s.confereConta(ctx, tx, conta)
	if err != nil {
		return ref, conta, err
	}
	if err := erroDaConta(situacao, ""); err != nil {
		return ref, conta, err
	}
	return ref, conta, nil
}

// ---------- vincular ----------

// VincularVariacaoIn liga uma variação do anúncio a uma variação do produto (item filho) ou a um produto sem grade.
type VincularVariacaoIn struct {
	VariacaoID uuid.UUID  `json:"variacao_id" doc:"Variação do anúncio (id de mkt_variacoes, como a consulta do anúncio devolve)"`
	ItemID     *uuid.UUID `json:"item_id,omitempty" required:"false" doc:"Produto (ou variação do produto) a vincular; vazio remove o vínculo"`
	Enviar     *bool      `json:"enviar,omitempty" required:"false" doc:"false: «não enviar» (a variação não é sincronizada). Padrão: enviar"`
}

type VincularAnuncioIn struct {
	ItemID     *uuid.UUID           `json:"item_id,omitempty" required:"false" doc:"Produto a vincular (anúncio sem variações). Vazio e sem variações desvincula o anúncio"`
	Variacoes  []VincularVariacaoIn `json:"variacoes,omitempty" maxItems:"1000" required:"false" doc:"Anúncio com variações: uma entrada por variação a vincular ou desvincular"`
	Automatico bool                 `json:"automatico,omitempty" required:"false" doc:"Volta ao vínculo automático pelo SKU (descarta o manual)"`
}

// confereProduto exige um produto ativo da empresa que possa receber vínculo (sem grade: a grade liga pelas variações).
func confereProduto(ctx context.Context, tx pgx.Tx, campo string, id uuid.UUID) error {
	var tipo string
	var ativo, grade bool
	err := tx.QueryRow(ctx, `SELECT tipo, ativo, possui_variacoes FROM itens WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&tipo, &ativo, &grade)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.Invalid(map[string]string{campo: "Produto não encontrado."})
	}
	if err != nil {
		return err
	}
	switch {
	case tipo != "produto":
		return apperr.Invalid(map[string]string{campo: "Só produtos recebem estoque do canal; serviço não."})
	case !ativo:
		return apperr.Invalid(map[string]string{campo: "O produto está inativo."})
	case grade:
		return apperr.Invalid(map[string]string{campo: "Este produto tem variações: vincule cada variação do anúncio a uma variação do produto."})
	}
	return nil
}

// VincularAnuncio liga ou desliga o anúncio (ou as variações dele) à mão. O vínculo manual vale mais que o automático e não é
// refeito pela sincronização. Ligar enfileira o envio do estoque; com «enviar preço» ligado, também o do preço.
func (s *Service) VincularAnuncio(ctx context.Context, id uuid.UUID, in VincularAnuncioIn) (AnuncioCanal, error) {
	if err := perms.Require(ctx, PermAnunciosEditar); err != nil {
		return AnuncioCanal{}, err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "variacoes", len(in.Variacoes), texto.MaxVariacoes, "A lista de variações") {
		return AnuncioCanal{}, f.Err()
	}
	var out AnuncioCanal
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		ref, conta, err := s.confereAnuncio(ctx, tx, id)
		if err != nil {
			return err
		}
		var temVariacoes int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM mkt_variacoes WHERE anuncio_id = $1`, id).Scan(&temVariacoes); err != nil {
			return err
		}
		novo := false
		switch {
		case in.Automatico:
			if _, err := tx.Exec(ctx, `UPDATE mkt_anuncios SET vinculo_origem = '', item_id = NULL WHERE id = $1`, id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE mkt_variacoes SET vinculo_origem = '', item_id = NULL, vinculo = 'sem' WHERE anuncio_id = $1`, id); err != nil {
				return err
			}
			if novo, err = s.vincularAuto(ctx, tx, id); err != nil {
				return err
			}
		case temVariacoes > 0:
			if in.ItemID != nil {
				return apperr.Invalid(map[string]string{"item_id": "O anúncio tem variações: vincule cada variação em «variacoes»."})
			}
			if len(in.Variacoes) == 0 {
				return apperr.InvalidMsg("Informe as variações a vincular ou desvincular.")
			}
			for i, v := range in.Variacoes {
				campo := fmt.Sprintf("variacoes[%d]", i)
				var existe bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM mkt_variacoes WHERE id = $1 AND anuncio_id = $2)`, v.VariacaoID, id).Scan(&existe); err != nil {
					return err
				}
				if !existe {
					return apperr.Invalid(map[string]string{campo + ".variacao_id": "Variação não pertence a este anúncio."})
				}
				enviar := v.Enviar == nil || *v.Enviar
				if v.ItemID != nil {
					if err := confereProduto(ctx, tx, campo+".item_id", *v.ItemID); err != nil {
						return err
					}
					if _, err := tx.Exec(ctx, `UPDATE mkt_variacoes SET item_id = $2, vinculo = 'ok', vinculo_origem = 'manual', vinculo_motivo = '', envia = $3 WHERE id = $1`, v.VariacaoID, *v.ItemID, enviar); err != nil {
						return err
					}
					novo = true
					continue
				}
				motivo := "Desvinculada manualmente."
				if !enviar {
					motivo = "Marcada para não enviar."
				}
				if _, err := tx.Exec(ctx, `UPDATE mkt_variacoes SET item_id = NULL, vinculo = 'sem', vinculo_origem = 'manual', vinculo_motivo = $2, envia = $3 WHERE id = $1`, v.VariacaoID, motivo, enviar); err != nil {
					return err
				}
			}
			if err := s.resumirVinculo(ctx, tx, id); err != nil {
				return err
			}
		default:
			if len(in.Variacoes) > 0 {
				return apperr.Invalid(map[string]string{"variacoes": "O anúncio não tem variações."})
			}
			if in.ItemID == nil {
				if _, err := tx.Exec(ctx, `UPDATE mkt_anuncios SET item_id = NULL, vinculo = 'sem', vinculo_origem = 'manual', vinculo_motivo = 'Desvinculado manualmente.' WHERE id = $1`, id); err != nil {
					return err
				}
				break
			}
			if err := confereProduto(ctx, tx, "item_id", *in.ItemID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE mkt_anuncios SET item_id = $2, vinculo = 'ok', vinculo_origem = 'manual', vinculo_motivo = '' WHERE id = $1`, id, *in.ItemID); err != nil {
				return err
			}
			novo = true
		}
		cfg, _, err := lerConfig(ctx, tx, conta)
		if err != nil {
			return err
		}
		if _, err := s.avaliarPreco(ctx, tx, id, cfg); err != nil {
			return err
		}
		if novo {
			if err := s.enfileirarEstoqueAnuncio(ctx, tx, conta, id, false); err != nil {
				return err
			}
			if err := s.enfileirarPrecoAnuncio(ctx, tx, conta, id, false, true); err != nil {
				return err
			}
			if err := s.pedidosPendentesDoVinculo(ctx, tx, conta); err != nil {
				return err
			}
		}
		if err := audit.Log(ctx, tx, "canal_anuncio", id, "vinculo", map[string]any{"conta": ref.ID, "item_id": in.ItemID, "variacoes": len(in.Variacoes), "automatico": in.Automatico}); err != nil {
			return err
		}
		out, err = s.lerAnuncioCompleto(ctx, tx, id)
		return err
	})
	return out, err
}

// ---------- regras do anúncio ----------

// RegrasAnuncioIn são as regras de um anúncio (todas de uma vez: é o que a gaveta «Vincular» e o menu do anúncio gravam).
type RegrasAnuncioIn struct {
	EnviaEstoque bool    `json:"envia_estoque" doc:"Envia o saldo do produto ao canal"`
	EnviaPreco   bool    `json:"envia_preco" required:"false" doc:"Envia o preço pela regra do canal"`
	PrecoFixo    *string `json:"preco_fixo,omitempty" required:"false" pattern:"^\\d{1,10}(\\.\\d{1,2})?$" doc:"Preço fixo do anúncio no canal; vazio usa a regra do canal"`
	QtdFixa      *int    `json:"qtd_fixa,omitempty" required:"false" minimum:"0" maximum:"1000000" doc:"Quantidade fixa (vale na regra de estoque «reservado»); vazio segue o saldo"`
}

// SalvarRegrasAnuncio grava as regras do anúncio e refaz o estado do preço. Não envia nada: use reenviar estoque ou preço.
func (s *Service) SalvarRegrasAnuncio(ctx context.Context, id uuid.UUID, in RegrasAnuncioIn) (AnuncioCanal, error) {
	if err := perms.Require(ctx, PermAnunciosEditar); err != nil {
		return AnuncioCanal{}, err
	}
	var fixo *decimal.Decimal
	if in.PrecoFixo != nil && strings.TrimSpace(*in.PrecoFixo) != "" {
		d, err := decimal.NewFromString(strings.TrimSpace(*in.PrecoFixo))
		if err != nil || !d.IsPositive() {
			return AnuncioCanal{}, apperr.Invalid(map[string]string{"preco_fixo": "Preço fixo inválido."})
		}
		fixo = &d
	}
	var out AnuncioCanal
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, conta, err := s.confereAnuncio(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE mkt_anuncios SET envia_estoque = $2, envia_preco = $3, preco_fixo = $4, qtd_fixa = $5 WHERE id = $1`, id, in.EnviaEstoque, in.EnviaPreco, fixo, in.QtdFixa); err != nil {
			return err
		}
		cfg, _, err := lerConfig(ctx, tx, conta)
		if err != nil {
			return err
		}
		if _, err := s.avaliarPreco(ctx, tx, id, cfg); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "canal_anuncio", id, "regras", in); err != nil {
			return err
		}
		out, err = s.lerAnuncioCompleto(ctx, tx, id)
		return err
	})
	return out, err
}

// PausarSincronizacao liga ou desliga a pausa do envio de estoque e de preço do anúncio. Ao retomar, o estoque é reenviado.
func (s *Service) PausarSincronizacao(ctx context.Context, id uuid.UUID, pausada bool) (AnuncioCanal, error) {
	if err := perms.Require(perms.SemPlanoSe(ctx, pausada), PermAnunciosEditar); err != nil {
		return AnuncioCanal{}, err
	}
	var out AnuncioCanal
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, conta, err := s.confereAnuncio(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := s.pausarTx(ctx, tx, conta, id, pausada); err != nil {
			return err
		}
		out, err = s.lerAnuncioCompleto(ctx, tx, id)
		return err
	})
	return out, err
}

func (s *Service) pausarTx(ctx context.Context, tx pgx.Tx, conta, id uuid.UUID, pausada bool) error {
	var era bool
	if err := tx.QueryRow(ctx, `UPDATE mkt_anuncios a SET sync_pausada = $2 FROM (SELECT sync_pausada FROM mkt_anuncios WHERE id = $1) o WHERE a.id = $1 RETURNING o.sync_pausada`, id, pausada).Scan(&era); err != nil {
		return err
	}
	if era == pausada {
		return nil
	}
	acao := "sync_pausada"
	if !pausada {
		acao = "sync_retomada"
		if err := s.enfileirarEstoqueAnuncio(ctx, tx, conta, id, false); err != nil {
			return err
		}
	}
	return audit.Log(ctx, tx, "canal_anuncio", id, acao, nil)
}

// ---------- enviar estoque e preço ----------

// enfileirarEstoqueAnuncio enfileira o envio do saldo do anúncio (uma tarefa por variação, se houver). Sem produto ligado, nada.
// forcar: pedido explícito (envia mesmo que o canal já tenha o número e mesmo com «enviar estoque» desligado).
func (s *Service) enfileirarEstoqueAnuncio(ctx context.Context, tx pgx.Tx, conta, anuncio uuid.UUID, forcar bool) error {
	alvos, err := alvosDoAnuncio(ctx, tx, anuncio)
	if err != nil {
		return err
	}
	for _, v := range alvos {
		chave := "estoque:" + anuncio.String()
		if v != nil {
			chave += ":" + v.String()
		}
		if forcar {
			chave += ":f"
		}
		if err := s.enfileirar(ctx, tx, conta, JobEstoque, anuncio.String(), chave, alvoPayload{AnuncioID: anuncio, VariacaoID: v, Forcar: forcar}, s.agora().Add(s.cfg.JanelaEstoque)); err != nil {
			return err
		}
	}
	return nil
}

// enfileirarPrecoAnuncio enfileira o envio do preço pela regra. Só se o anúncio manda preço (ou num pedido explícito).
func (s *Service) enfileirarPrecoAnuncio(ctx context.Context, tx pgx.Tx, conta, anuncio uuid.UUID, forcar, soSeEnvia bool) error {
	var envia bool
	if err := tx.QueryRow(ctx, `SELECT envia_preco FROM mkt_anuncios WHERE id = $1`, anuncio).Scan(&envia); err != nil {
		return err
	}
	if soSeEnvia && !envia {
		return nil
	}
	alvos, err := alvosDoAnuncio(ctx, tx, anuncio)
	if err != nil {
		return err
	}
	for _, v := range alvos {
		chave := "preco:" + anuncio.String()
		if v != nil {
			chave += ":" + v.String()
		}
		if forcar {
			chave += ":f"
		}
		if err := s.enfileirar(ctx, tx, conta, JobPreco, anuncio.String(), chave, alvoPayload{AnuncioID: anuncio, VariacaoID: v, Forcar: forcar}, s.agora()); err != nil {
			return err
		}
	}
	return nil
}

// alvosDoAnuncio: o próprio anúncio (nil) quando ligado a um produto, ou cada variação ligada e marcada para enviar.
func alvosDoAnuncio(ctx context.Context, tx pgx.Tx, anuncio uuid.UUID) ([]*uuid.UUID, error) {
	var out []*uuid.UUID
	var item *uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT item_id FROM mkt_anuncios WHERE id = $1`, anuncio).Scan(&item); err != nil {
		return nil, err
	}
	if item != nil {
		return []*uuid.UUID{nil}, nil
	}
	rows, err := tx.Query(ctx, `SELECT id FROM mkt_variacoes WHERE anuncio_id = $1 AND item_id IS NOT NULL AND envia ORDER BY ext_variacao_id`, anuncio)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, &id)
	}
	return out, rows.Err()
}

// ReenviarAnuncio enfileira o reenvio do estoque e/ou do preço de um anúncio, sem esperar mudança. Anúncio sem vínculo ou com a
// sincronização pausada não reenvia (409).
func (s *Service) ReenviarAnuncio(ctx context.Context, id uuid.UUID, estoque, preco bool) error {
	if err := perms.Require(ctx, PermAnunciosEditar); err != nil {
		return err
	}
	if !estoque && !preco {
		return apperr.InvalidMsg("Escolha o que reenviar: estoque, preço ou os dois.")
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, conta, err := s.confereAnuncio(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := s.reenviarTx(ctx, tx, conta, id, estoque, preco); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "canal_anuncio", id, "reenvio_pedido", map[string]any{"estoque": estoque, "preco": preco})
	})
}

func (s *Service) reenviarTx(ctx context.Context, tx pgx.Tx, conta, id uuid.UUID, estoque, preco bool) error {
	var pausada bool
	var vinculo string
	if err := tx.QueryRow(ctx, `SELECT sync_pausada, vinculo FROM mkt_anuncios WHERE id = $1`, id).Scan(&pausada, &vinculo); err != nil {
		return err
	}
	if pausada {
		return apperr.Conflict("A sincronização deste anúncio está pausada. Retome antes de reenviar.")
	}
	alvos, err := alvosDoAnuncio(ctx, tx, id)
	if err != nil {
		return err
	}
	if len(alvos) == 0 {
		return apperr.Conflict("O anúncio não está vinculado a um produto: vincule antes de enviar.")
	}
	if estoque {
		if err := s.enfileirarEstoqueAnuncio(ctx, tx, conta, id, true); err != nil {
			return err
		}
	}
	if preco {
		if err := s.enfileirarPrecoAnuncio(ctx, tx, conta, id, true, false); err != nil {
			return err
		}
	}
	return nil
}

// AcaoLoteAnuncios: estoque, preco, pausar, retomar.
type AcaoLoteAnuncios struct {
	IDs  []uuid.UUID
	Acao string
}

// ResultadoLoteAnuncios diz o que o lote fez e o que deixou de fazer (e por quê).
type ResultadoLoteAnuncios struct {
	Feitos  int                 `json:"feitos"`
	Recusas []RecusaLoteAnuncio `json:"recusas,omitempty"`
}

type RecusaLoteAnuncio struct {
	AnuncioID uuid.UUID `json:"anuncio_id"`
	Motivo    string    `json:"motivo"`
}

// LoteAnuncios aplica a mesma ação a vários anúncios. Cada anúncio é independente: o que não der (sem vínculo, pausado, sem
// acesso à loja) volta em «recusas» e o resto segue.
func (s *Service) LoteAnuncios(ctx context.Context, in AcaoLoteAnuncios) (ResultadoLoteAnuncios, error) {
	if err := perms.Require(perms.SemPlanoSe(ctx, in.Acao == "pausar"), PermAnunciosEditar); err != nil {
		return ResultadoLoteAnuncios{}, err
	}
	if len(in.IDs) == 0 || len(in.IDs) > 200 {
		return ResultadoLoteAnuncios{}, apperr.Invalid(map[string]string{"anuncio_ids": "Escolha de 1 a 200 anúncios."})
	}
	switch in.Acao {
	case "estoque", "preco", "pausar", "retomar":
	default:
		return ResultadoLoteAnuncios{}, apperr.Invalid(map[string]string{"acao": "Ação inválida (estoque, preco, pausar, retomar)."})
	}
	var out ResultadoLoteAnuncios
	for _, id := range in.IDs {
		err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			_, conta, err := s.confereAnuncio(ctx, tx, id)
			if err != nil {
				return err
			}
			switch in.Acao {
			case "estoque":
				return s.reenviarTx(ctx, tx, conta, id, true, false)
			case "preco":
				return s.reenviarTx(ctx, tx, conta, id, false, true)
			default:
				return s.pausarTx(ctx, tx, conta, id, in.Acao == "pausar")
			}
		})
		if err != nil {
			ae, ok := apperr.As(err)
			if !ok {
				return out, err
			}
			out.Recusas = append(out.Recusas, RecusaLoteAnuncio{AnuncioID: id, Motivo: ae.Msg})
			continue
		}
		out.Feitos++
	}
	return out, nil
}

// ImportarAnuncios enfileira a importação dos anúncios da conta (e dos pedidos recentes): o trabalhador lista os anúncios no
// canal, atualiza o espelho e liga cada um ao produto pelo SKU.
func (s *Service) ImportarAnuncios(ctx context.Context, conta uuid.UUID) error {
	if err := perms.Require(ctx, PermAnunciosEditar); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, situacao, err := s.confereConta(ctx, tx, conta)
		if err != nil {
			return err
		}
		if err := erroDaConta(situacao, "importar"); err != nil {
			return err
		}
		if err := s.enfileirar(ctx, tx, conta, JobSync, "", "sync", map[string]any{"anuncios": true}, s.agora()); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "canal_conta", conta, "importacao_anuncios_pedida", nil)
	})
}

// ResincronizarConta é a ressincronização completa: refaz a lista de anúncios no canal e reenvia estoque e preço de todos os
// anúncios ligados e não pausados. Devolve quantos anúncios entraram na fila.
func (s *Service) ResincronizarConta(ctx context.Context, conta uuid.UUID) (int, error) {
	if err := perms.Require(ctx, PermAnunciosEditar); err != nil {
		return 0, err
	}
	n := 0
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		ref, situacao, err := s.confereConta(ctx, tx, conta)
		if err != nil {
			return err
		}
		if err := erroDaConta(situacao, "ressincronizar"); err != nil {
			return err
		}
		if err := s.enfileirar(ctx, tx, conta, JobSync, "", "sync", map[string]any{"anuncios": true}, s.agora()); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, envia_preco FROM mkt_anuncios WHERE conta_id = $1 AND NOT sync_pausada AND vinculo <> 'sem' ORDER BY id`, conta)
		if err != nil {
			return err
		}
		type alvo struct {
			id    uuid.UUID
			preco bool
		}
		var alvos []alvo
		for rows.Next() {
			var a alvo
			if err := rows.Scan(&a.id, &a.preco); err != nil {
				rows.Close()
				return err
			}
			alvos = append(alvos, a)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, a := range alvos {
			if err := s.enfileirarEstoqueAnuncio(ctx, tx, conta, a.id, true); err != nil {
				return err
			}
			if a.preco {
				if err := s.enfileirarPrecoAnuncio(ctx, tx, conta, a.id, true, false); err != nil {
					return err
				}
			}
			n++
		}
		if err := audit.Log(ctx, tx, "canal_conta", ref.ID, "ressincronizada", map[string]any{"anuncios": n}); err != nil {
			return err
		}
		return s.registrar(ctx, tx, ref.ID, "ressincronizar", "info", textoRessincronizacao(n), map[string]any{"anuncios": n})
	})
	return n, err
}

// textoRessincronizacao: «Ressincronização pedida: 1 anúncio na fila de estoque e preço.», «… 3 anúncios …».
func textoRessincronizacao(anuncios int) string {
	return "Ressincronização pedida: " + texto.Plural(anuncios, "anúncio", "anúncios") + " na fila de estoque e preço."
}
