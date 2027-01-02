// Package catalogo é o catálogo e a lista de preços que o vendedor manda ao cliente (CAT-01): a partir de Produtos, gera um PDF e
// um link público (com QR) filtrado por tabela de preço, grupo e «só com saldo». O cliente nunca vê custo nem o saldo exato (só
// «disponível»). O link guarda apenas o hash do token, expira e pode ser revogado. O preço vem do resolvedor de regras de
// preço (itens.ResolverPrecoTx), a lista de produtos da mesma consulta da tela de Produtos (itens.ListaSQL) e a miniatura da foto do
// mesmo cache do catálogo de campo (vendas.ServirMiniatura). HTTP e MCP chamam este mesmo service.
package catalogo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/qr"
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/platform/token"
	"nitrous/api/internal/vendas"
)

// Permissão: a mesma de ver produtos (a tela de Produtos é o ponto de partida do catálogo).
const permVer = "itens.produtos.ver"

// Gerar e revogar link público expõe preços para fora da empresa: exige quem edita produtos (o PDF logado e a lista só pedem ver).
const permEditar = "itens.produtos.editar"

const (
	maxItens    = 1000 // itens do catálogo no link
	maxItensPDF = 400  // com foto, o PDF fica pesado: o resto vale só no link
	validadeMax = 90   // dias
	validadePad = 7
	nomeMax     = 80
)

// Service é o catálogo público. arquivos lê as fotos e a logomarca; appURL monta o endereço do link.
type Service struct {
	db       *db.DB
	arquivos storage.Storage
	appURL   string

	pdfSem limite.Semaforo // PDFs sendo gerados ao mesmo tempo (foto + PDF pesam)
	mu     sync.Mutex
	cache  map[string]saidaCache
}

const (
	pdfSimultaneos = 3
	cacheTTL       = 60 * time.Second
	cacheMax       = 64
	fotosPDFPrazo  = 8 * time.Second // depois disso o PDF sai sem as fotos que faltam
)

type saidaCache struct {
	ate time.Time
	v   any
}

func NewService(d *db.DB, st storage.Storage, appURL string) *Service {
	return &Service{db: d, arquivos: st, appURL: strings.TrimRight(appURL, "/"), pdfSem: limite.NovoSemaforo(pdfSimultaneos), cache: map[string]saidaCache{}}
}

// cacheGet/cachePut guardam o catálogo montado e o PDF de um link por 60 s (a revogação e a validade são conferidas antes, no banco,
// a cada requisição; revogar também limpa o cache do link).
func (s *Service) cacheGet(chave string) (any, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.cache[chave]
	if !ok || time.Now().After(e.ate) {
		delete(s.cache, chave)
		return nil, false
	}
	return e.v, true
}

func (s *Service) cachePut(chave string, v any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.cache) >= cacheMax {
		agora := time.Now()
		for k, e := range s.cache {
			if agora.After(e.ate) {
				delete(s.cache, k)
			}
		}
		if len(s.cache) >= cacheMax {
			clear(s.cache)
		}
	}
	s.cache[chave] = saidaCache{time.Now().Add(cacheTTL), v}
}

func (s *Service) cacheLimpar(id uuid.UUID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.cache {
		if strings.HasPrefix(k, id.String()+":") {
			delete(s.cache, k)
		}
	}
}

// vagaPDF reserva uma das vagas de geração de PDF; cheio por mais de 3 s = 429.
func (s *Service) vagaPDF(ctx context.Context) (func(), error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	livre, err := s.pdfSem.Adquirir(ctx)
	if err != nil {
		return nil, apperr.TooManyRequests("Muitos catálogos em PDF sendo gerados agora. Tente novamente em instantes.", 5*time.Second)
	}
	return livre, nil
}

// CatalogoFiltros é o que o vendedor escolhe. É o JSON guardado no link (validado ao ler e ao gravar).
type CatalogoFiltros struct {
	TabelaID   *uuid.UUID `json:"tabela_id,omitempty" required:"false" doc:"Tabela de preço; vazio: a tabela padrão e as regras de uso «por regras»"`
	GrupoID    *uuid.UUID `json:"grupo_id,omitempty" required:"false" doc:"Só este grupo de produtos (com os subgrupos)"`
	LojaID     *uuid.UUID `json:"loja_id,omitempty" required:"false" doc:"Loja do saldo; vazio: todas as lojas"`
	SoComSaldo bool       `json:"so_com_saldo" required:"false" doc:"Só produtos com saldo em estoque"`
	// Loja do contato (preenchida pelo service ao gerar o link com contato; não é entrada do vendedor).
	ContatoLojaID *uuid.UUID `json:"contato_loja_id,omitempty" required:"false" readOnly:"true"`
}

type CatalogoCriarIn struct {
	Nome         string          `json:"nome,omitempty" required:"false" maxLength:"80" doc:"Rótulo para identificar o link na lista"`
	Filtros      CatalogoFiltros `json:"filtros" required:"false" doc:"Vazio: todos os produtos ativos, na tabela padrão"`
	ValidadeDias int             `json:"validade_dias,omitempty" required:"false" minimum:"1" maximum:"90" doc:"Dias até o link expirar (padrão 7)"`
	ComContato   bool            `json:"com_contato" required:"false" doc:"Mostra o nome da loja e o WhatsApp para o cliente chamar"`
}

type CatalogoLink struct {
	ID         uuid.UUID       `json:"id"`
	Nome       string          `json:"nome"`
	Filtros    CatalogoFiltros `json:"filtros"`
	ComContato bool            `json:"com_contato"`
	ValidoAte  time.Time       `json:"valido_ate"`
	RevogadoEm *time.Time      `json:"revogado_em,omitempty"`
	Status     string          `json:"status" enum:"ativo,expirado,revogado"`
	CriadoPor  string          `json:"criado_por"`
	CriadoEm   time.Time       `json:"criado_em"`
}

// CatalogoCriado é a resposta de criar o link: o token só aparece aqui (depois só o hash fica guardado).
type CatalogoCriado struct {
	CatalogoLink
	Token string `json:"token"`
	URL   string `json:"url" doc:"Endereço público para enviar ao cliente"`
	QRSVG string `json:"qr_svg" doc:"QR Code do endereço (SVG)"`
}

// CatalogoContato é o «meu contato» do vendedor.
type CatalogoContato struct {
	Nome        string `json:"nome"`
	WhatsApp    string `json:"whatsapp,omitempty" doc:"Número com DDD, só dígitos" sensivel:"contato"`
	WhatsAppURL string `json:"whatsapp_url,omitempty"`
}

// CatalogoItem é uma linha para o cliente: nunca tem custo nem saldo, só «disponível».
type CatalogoItem struct {
	Codigo     string     `json:"codigo"`
	Nome       string     `json:"nome"`
	Unidade    string     `json:"unidade"`
	Grupo      string     `json:"grupo"`
	Preco      string     `json:"preco" doc:"Preço unitário na tabela escolhida, já com as regras; vazio: consulte"`
	Disponivel bool       `json:"disponivel"`
	FotoID     *uuid.UUID `json:"foto_id,omitempty" doc:"Foto: GET /publico/catalogo/{token}/foto/{foto_id}"`

	fotoKey string
}

// CatalogoPublico é o que o cliente enxerga.
type CatalogoPublico struct {
	Nome       string           `json:"nome"`
	Empresa    string           `json:"empresa"`
	Tabela     string           `json:"tabela" doc:"Nome da tabela de preço; vazio quando valem as regras de várias tabelas"`
	GeradoEm   time.Time        `json:"gerado_em"`
	ValidoAte  *time.Time       `json:"valido_ate,omitempty"`
	Contato    *CatalogoContato `json:"contato,omitempty"`
	Itens      []CatalogoItem   `json:"itens"`
	Truncado   bool             `json:"truncado" doc:"Há mais produtos que o limite do catálogo"`
	TotalItens int              `json:"total_itens"`

	logo string
	loja uuid.UUID
}

// ---------- filtros e token ----------

// lista é o filtro da consulta de Produtos (itens.ListaSQL) que o catálogo usa: a mesma para montar e para conferir a foto pública.
func (f CatalogoFiltros) lista() itens.Filtro {
	fi := itens.Filtro{Ativo: "true"}
	if f.GrupoID != nil {
		fi.GrupoID = f.GrupoID.String()
	}
	if f.LojaID != nil {
		fi.LojaID = f.LojaID.String()
	}
	if f.SoComSaldo {
		fi.SituacaoEstoque = "com_estoque"
	}
	return fi
}

const primeiraFoto = `SELECT a.id FROM anexos a WHERE a.entidade = 'produto:foto' AND a.entidade_id = i.id ORDER BY a.ordem, a.created_at LIMIT 1`

// exigirLoja (L5): quem só enxerga algumas lojas precisa escolher a loja do catálogo; sem isso o saldo «disponível» somaria lojas dele e de outros.
func exigirLoja(ctx context.Context, tx pgx.Tx, f CatalogoFiltros) error {
	if f.LojaID != nil {
		return nil
	}
	if _, restrito, err := perms.Restrito(ctx, tx); err != nil {
		return err
	} else if restrito {
		return apperr.Invalid(map[string]string{"filtros.loja_id": "Seu acesso é limitado a algumas lojas: escolha a loja do catálogo."})
	}
	return nil
}

func lerFiltros(raw []byte) (CatalogoFiltros, error) {
	var f CatalogoFiltros
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return f, fmt.Errorf("filtros do catálogo inválidos: %w", err)
	}
	return f, nil
}

func novoToken() (tok, hash string, err error) {
	tok = token.URL(32)
	return tok, hashToken(tok), nil
}

func hashToken(tok string) string { return token.HashHex(strings.TrimSpace(tok)) }

func (s *Service) link(token string) string { return s.appURL + "/catalogo/" + token }

// conferir diz se tabela, grupo e loja são da empresa (o RLS esconde os de fora) e se a loja é acessível ao usuário.
func conferir(ctx context.Context, tx pgx.Tx, f CatalogoFiltros) error {
	campos := apperr.Fields{}
	existe := func(campo, sql string, id *uuid.UUID, msg string) error {
		if id == nil {
			return nil
		}
		var n int
		if err := tx.QueryRow(ctx, sql, *id).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			campos.Add(campo, msg)
		}
		return nil
	}
	if err := existe("filtros.tabela_id", `SELECT count(*) FROM tabelas_preco WHERE id = $1 AND ativo`, f.TabelaID, "Tabela de preço não encontrada."); err != nil {
		return err
	}
	if err := existe("filtros.grupo_id", `SELECT count(*) FROM grupos_produtos WHERE id = $1`, f.GrupoID, "Grupo de produtos não encontrado."); err != nil {
		return err
	}
	if err := existe("filtros.loja_id", `SELECT count(*) FROM lojas WHERE id = $1`, f.LojaID, "Loja não encontrada."); err != nil {
		return err
	}
	if err := campos.Err(); err != nil {
		return err
	}
	if f.LojaID != nil {
		return perms.RequireLoja(ctx, tx, *f.LojaID)
	}
	return nil
}

// ---------- links (com login) ----------

func (s *Service) Criar(ctx context.Context, in CatalogoCriarIn) (CatalogoCriado, error) {
	if err := perms.Require(ctx, permEditar); err != nil {
		return CatalogoCriado{}, err
	}
	in.Nome = strings.TrimSpace(in.Nome)
	if len([]rune(in.Nome)) > nomeMax {
		return CatalogoCriado{}, apperr.Invalid(map[string]string{"nome": "Use até 80 caracteres."})
	}
	if in.ValidadeDias == 0 {
		in.ValidadeDias = validadePad
	}
	if in.ValidadeDias < 1 || in.ValidadeDias > validadeMax {
		return CatalogoCriado{}, apperr.Invalid(map[string]string{"validade_dias": "Informe de 1 a 90 dias."})
	}
	in.Filtros.ContatoLojaID = nil
	token, hash, err := novoToken()
	if err != nil {
		return CatalogoCriado{}, err
	}
	p := authctx.Atual(ctx)
	var out CatalogoCriado
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := conferir(ctx, tx, in.Filtros); err != nil {
			return err
		}
		if err := exigirLoja(ctx, tx, in.Filtros); err != nil {
			return err
		}
		if in.ComContato {
			loja := p.LojaID
			if in.Filtros.LojaID != nil {
				loja = *in.Filtros.LojaID
			}
			if loja != uuid.Nil {
				in.Filtros.ContatoLojaID = &loja
			}
		}
		raw, err := json.Marshal(in.Filtros)
		if err != nil {
			return err
		}
		var criadoPor any
		if p.UserID != uuid.Nil {
			criadoPor = p.UserID
		}
		id := uuid.New()
		validoAte := time.Now().Add(time.Duration(in.ValidadeDias) * 24 * time.Hour)
		if _, err := tx.Exec(ctx, `INSERT INTO catalogos_publicos (id, nome, token_hash, filtros, com_contato, valido_ate, criado_por) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			id, in.Nome, hash, raw, in.ComContato, validoAte, criadoPor); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "catalogo", id, "criado", map[string]any{"nome": in.Nome, "validade_dias": in.ValidadeDias, "com_contato": in.ComContato}); err != nil {
			return err
		}
		l, err := lerLink(ctx, tx, id)
		out.CatalogoLink = l
		return err
	})
	if err != nil {
		return CatalogoCriado{}, err
	}
	out.Token, out.URL = token, s.link(token)
	if m, err := qr.Gerar(out.URL); err == nil {
		out.QRSVG = m.SVG(256, "QR Code do catálogo")
	}
	return out, nil
}

const linkSelect = `SELECT c.id, c.nome, c.filtros, c.com_contato, c.valido_ate, c.revogado_em, coalesce(u.nome,''), c.created_at,
	CASE WHEN c.revogado_em IS NOT NULL THEN 'revogado' WHEN c.valido_ate <= now() THEN 'expirado' ELSE 'ativo' END
	FROM catalogos_publicos c LEFT JOIN users u ON u.id = c.criado_por`

func lerLink(ctx context.Context, tx pgx.Tx, id uuid.UUID) (CatalogoLink, error) {
	rows, err := tx.Query(ctx, linkSelect+` WHERE c.id = $1`, id)
	if err != nil {
		return CatalogoLink{}, err
	}
	l, err := pgx.CollectRows(rows, escanearLink)
	if err != nil {
		return CatalogoLink{}, err
	}
	if len(l) == 0 {
		return CatalogoLink{}, apperr.NotFound("Catálogo")
	}
	return l[0], nil
}

func escanearLink(r pgx.CollectableRow) (CatalogoLink, error) {
	var l CatalogoLink
	var raw []byte
	if err := r.Scan(&l.ID, &l.Nome, &raw, &l.ComContato, &l.ValidoAte, &l.RevogadoEm, &l.CriadoPor, &l.CriadoEm, &l.Status); err != nil {
		return l, err
	}
	f, err := lerFiltros(raw)
	l.Filtros = f
	l.Filtros.ContatoLojaID = nil
	return l, err
}

// Listar devolve os links da empresa, os mais novos primeiro.
func (s *Service) Listar(ctx context.Context) ([]CatalogoLink, error) {
	if err := perms.Require(ctx, permVer); err != nil {
		return nil, err
	}
	out := []CatalogoLink{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, linkSelect+` ORDER BY c.created_at DESC LIMIT 200`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, escanearLink)
		return err
	})
	if out == nil {
		out = []CatalogoLink{}
	}
	return out, err
}

// Revogar derruba o link na hora (quem já o tem passa a receber «não encontrado»). Revogar de novo não muda nada.
func (s *Service) Revogar(ctx context.Context, id uuid.UUID) (CatalogoLink, error) {
	if err := perms.Require(ctx, permEditar); err != nil {
		return CatalogoLink{}, err
	}
	var out CatalogoLink
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE catalogos_publicos SET revogado_em = now() WHERE id = $1 AND revogado_em IS NULL`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() > 0 {
			if err := audit.Log(ctx, tx, "catalogo", id, "revogado", nil); err != nil {
				return err
			}
		}
		out, err = lerLink(ctx, tx, id)
		return err
	})
	if err == nil {
		s.cacheLimpar(id)
	}
	return out, err
}

// ---------- montagem ----------

// montar lê os produtos do filtro, resolve o preço de cada um e devolve o catálogo sem nada que o cliente não deva ver.
func (s *Service) montar(ctx context.Context, tx pgx.Tx, f CatalogoFiltros, comContato bool, limite int) (CatalogoPublico, error) {
	out := CatalogoPublico{Itens: []CatalogoItem{}, GeradoEm: time.Now()}
	var lojaDoc *uuid.UUID
	if f.ContatoLojaID != nil && comContato {
		lojaDoc = f.ContatoLojaID
	}
	from, args := itens.ListaSQL(itens.Produto, f.lista())
	if err := tx.QueryRow(ctx, "SELECT count(*)"+from, args...).Scan(&out.TotalItens); err != nil {
		return out, err
	}
	cond := db.NovasCondicoes().ComArgs(args...)
	rows, err := tx.Query(ctx, `SELECT i.id, i.codigo, i.nome, coalesce(u.sigla,''), coalesce(g.nome,''), i.valor_venda, i.movimenta_estoque, e.atual,
			(SELECT a.id FROM anexos a WHERE a.entidade = 'produto:foto' AND a.entidade_id = i.id ORDER BY a.ordem, a.created_at LIMIT 1),
			(SELECT a.storage_key FROM anexos a WHERE a.entidade = 'produto:foto' AND a.entidade_id = i.id ORDER BY a.ordem, a.created_at LIMIT 1)`+
		from+" ORDER BY g.nome NULLS LAST, i.nome, i.codigo LIMIT "+cond.Param(limite), cond.Args...)
	if err != nil {
		return out, err
	}
	type linha struct {
		id         uuid.UUID
		it         CatalogoItem
		valorVenda *decimal.Decimal
	}
	linhas, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (linha, error) {
		var l linha
		var movimenta bool
		var atual decimal.Decimal
		var key *string
		err := r.Scan(&l.id, &l.it.Codigo, &l.it.Nome, &l.it.Unidade, &l.it.Grupo, &l.valorVenda, &movimenta, &atual, &l.it.FotoID, &key)
		l.it.Disponivel = !movimenta || atual.IsPositive()
		if key != nil {
			l.it.fotoKey = *key
		}
		return l, err
	})
	if err != nil {
		return out, err
	}
	out.Truncado = out.TotalItens > len(linhas)
	base := make([]itemPreco, len(linhas))
	for i, l := range linhas {
		base[i] = itemPreco{l.id, l.valorVenda}
	}
	precos, err := precosEmLote(ctx, tx, f, base)
	if err != nil {
		return out, err
	}
	for _, l := range linhas {
		l.it.Preco = precos[l.id]
		out.Itens = append(out.Itens, l.it)
	}
	if f.TabelaID != nil {
		if err := tx.QueryRow(ctx, `SELECT nome FROM tabelas_preco WHERE id = $1`, *f.TabelaID).Scan(&out.Tabela); err != nil {
			return out, err
		}
	}
	if err := tx.QueryRow(ctx, `SELECT nome FROM tenants`).Scan(&out.Empresa); err != nil {
		return out, err
	}
	loja := uuid.Nil
	if lojaDoc != nil {
		loja = *lojaDoc
	} else if f.LojaID != nil {
		loja = *f.LojaID
	}
	if loja == uuid.Nil {
		if _, err := db.Opcional(tx.QueryRow(ctx, `SELECT id FROM lojas WHERE ativo ORDER BY created_at, id LIMIT 1`), &loja); err != nil {
			return out, err
		}
	}
	out.loja = loja
	if loja != uuid.Nil {
		if out.logo, err = cadastros.LogoNaTransacao(ctx, tx, s.arquivos, loja); err != nil {
			return out, err
		}
	}
	if lojaDoc != nil {
		var nome, tel, cel string
		err := tx.QueryRow(ctx, `SELECT l.nome, coalesce(fl.celular,''), coalesce(fl.telefone,'') FROM lojas l LEFT JOIN fiscal_lojas fl ON fl.loja_id = l.id WHERE l.id = $1`, *lojaDoc).Scan(&nome, &cel, &tel)
		if err != nil && err != pgx.ErrNoRows {
			return out, err
		}
		out.Contato = &CatalogoContato{Nome: nome}
		if zap := digitosWhatsApp(cel, tel); zap != "" {
			out.Contato.WhatsApp, out.Contato.WhatsAppURL = zap, "https://wa.me/"+zap
		}
	}
	return out, nil
}

type itemPreco struct {
	id         uuid.UUID
	valorVenda *decimal.Decimal
}

// precosEmLote devolve o preço (texto) de cada item; vazio = «consulte». Sem nenhuma regra de preço ativa na empresa, uma consulta só
// lê a tabela escolhida (ou a padrão) de todos os itens e cai no valor de venda do cadastro, o mesmo critério do resolvedor. Com
// regras, o lote passa pelo resolvedor do OE-24 (itens.ResolverPrecosTx).
func precosEmLote(ctx context.Context, tx pgx.Tx, f CatalogoFiltros, its []itemPreco) (map[uuid.UUID]string, error) {
	out := make(map[uuid.UUID]string, len(its))
	if len(its) == 0 {
		return out, nil
	}
	positivo := func(texto string) string {
		if v, err := decimal.NewFromString(texto); err == nil && v.IsPositive() {
			return texto
		}
		return ""
	}
	tem, err := itens.TemRegrasPreco(ctx, tx)
	if err != nil {
		return nil, err
	}
	if tem {
		qs := make([]itens.ConsultaPreco, len(its))
		for i, it := range its {
			qs[i] = itens.ConsultaPreco{ItemID: it.id, TabelaID: f.TabelaID, Quantidade: decimal.NewFromInt(1)}
		}
		ps, err := itens.ResolverPrecosTx(ctx, tx, itens.ContextoPreco{LojaID: f.LojaID}, qs)
		if err != nil {
			return nil, err
		}
		for _, p := range ps {
			out[p.ItemID] = positivo(p.Valor)
		}
		return out, nil
	}
	precisao, err := num.LerPrecisao(ctx, tx)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(its))
	for i, it := range its {
		ids[i] = it.id
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON (p.item_id) p.item_id, p.valor FROM item_precos p JOIN tabelas_preco t ON t.id = p.tabela_id
		WHERE p.item_id = ANY($1) AND ($2::uuid IS NULL AND t.ativo OR p.tabela_id = $2) ORDER BY p.item_id, t.padrao DESC`, ids, f.TabelaID)
	if err != nil {
		return nil, err
	}
	tabela := map[uuid.UUID]decimal.Decimal{}
	for rows.Next() {
		var id uuid.UUID
		var v decimal.Decimal
		if err := rows.Scan(&id, &v); err != nil {
			return nil, err
		}
		tabela[id] = v
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, it := range its {
		v, ok := tabela[it.id]
		if !ok && it.valorVenda != nil {
			v = *it.valorVenda
		}
		out[it.id] = positivo(precisao.UnitarioTexto(v))
	}
	return out, nil
}

// digitosWhatsApp devolve o primeiro número com 10 a 11 dígitos (DDD + número) ou 12 a 13 (com o 55), sempre com o 55 na frente.
func digitosWhatsApp(candidatos ...string) string {
	for _, c := range candidatos {
		d := br.Digits(c)
		switch {
		case len(d) == 10 || len(d) == 11:
			return "55" + d
		case (len(d) == 12 || len(d) == 13) && strings.HasPrefix(d, "55"):
			return d
		}
	}
	return ""
}

// ---------- leitura com login (PDF sem link) ----------

// Previa monta o catálogo com os filtros dados, sem gravar nada (para o PDF direto da tela de Produtos).
func (s *Service) Previa(ctx context.Context, f CatalogoFiltros, comContato bool, limite int) (CatalogoPublico, error) {
	if err := perms.Require(ctx, permVer); err != nil {
		return CatalogoPublico{}, err
	}
	f.ContatoLojaID = nil
	var out CatalogoPublico
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := conferir(ctx, tx, f); err != nil {
			return err
		}
		if err := exigirLoja(ctx, tx, f); err != nil {
			return err
		}
		if comContato {
			p := authctx.Atual(ctx)
			loja := p.LojaID
			if f.LojaID != nil {
				loja = *f.LojaID
			}
			if loja != uuid.Nil {
				f.ContatoLojaID = &loja
			}
		}
		var err error
		out, err = s.montar(ctx, tx, f, comContato, limite)
		return err
	})
	return out, err
}

// ---------- leitura pública (sem login) ----------

type linkAberto struct {
	tenant, id uuid.UUID
}

// abrir resolve o token (sem empresa) para a empresa e o link. Revogado, expirado ou desconhecido: 404, sem distinguir; falha do banco
// não vira 404 (volta como erro, para o cliente tentar de novo).
func (s *Service) abrir(ctx context.Context, token string) (linkAberto, error) {
	token = strings.TrimSpace(token)
	var a linkAberto
	if token == "" {
		return a, apperr.NotFound("Catálogo")
	}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT tenant_id, id FROM app_catalogo_publico($1)`, hashToken(token)).Scan(&a.tenant, &a.id)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return a, apperr.NotFound("Catálogo")
	}
	return a, err
}

func (a linkAberto) contexto(ctx context.Context) context.Context {
	return authctx.With(ctx, authctx.Principal{TenantID: a.tenant, Nome: "Cliente (link do catálogo)", Tipo: "cliente", Canal: "link"})
}

// PublicoPorToken abre o catálogo pelo link (sem login).
func (s *Service) PublicoPorToken(ctx context.Context, token string) (CatalogoPublico, error) {
	a, err := s.abrir(ctx, token)
	if err != nil {
		return CatalogoPublico{}, err
	}
	return s.publicoAberto(ctx, a, maxItens)
}

// publicoAberto monta (ou lê do cache de 60 s) o catálogo de um link já conferido.
func (s *Service) publicoAberto(ctx context.Context, a linkAberto, limite int) (CatalogoPublico, error) {
	chave := fmt.Sprintf("%s:%d", a.id, limite)
	if v, ok := s.cacheGet(chave); ok {
		return v.(CatalogoPublico), nil
	}
	ctx = a.contexto(ctx)
	var out CatalogoPublico
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var nome string
		var raw []byte
		var com bool
		var ate time.Time
		if err := tx.QueryRow(ctx, `SELECT nome, filtros, com_contato, valido_ate FROM catalogos_publicos WHERE id = $1`, a.id).Scan(&nome, &raw, &com, &ate); err != nil {
			return apperr.NotFound("Catálogo")
		}
		f, err := lerFiltros(raw)
		if err != nil {
			return err
		}
		out, err = s.montar(ctx, tx, f, com, limite)
		out.Nome, out.ValidoAte = nome, &ate
		return err
	})
	if err == nil {
		s.cachePut(chave, out)
	}
	return out, err
}

// FotoPublica serve a miniatura da PRIMEIRA foto de um produto que entra neste catálogo (os mesmos filtros de montar). Foto de outro
// produto, foto que não é a primeira e produto fora dos filtros: 404.
func (s *Service) FotoPublica(ctx context.Context, token string, foto uuid.UUID, w int, ifNoneMatch string) ([]byte, string, error) {
	a, err := s.abrir(ctx, token)
	if err != nil {
		return nil, "", err
	}
	ctx = a.contexto(ctx)
	var key string
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var raw []byte
		if err := tx.QueryRow(ctx, `SELECT filtros FROM catalogos_publicos WHERE id = $1`, a.id).Scan(&raw); err != nil {
			return apperr.NotFound("Foto")
		}
		f, err := lerFiltros(raw)
		if err != nil {
			return err
		}
		from, args := itens.ListaSQL(itens.Produto, f.lista())
		cond := db.NovasCondicoes().ComArgs(args...)
		pFoto := cond.Param(foto)
		var primeira *uuid.UUID
		var chave *string
		// x:ok sql: primeiraFoto é constante do arquivo e pFoto é o $n do próprio Param; nada do usuário entra no texto
		err = tx.QueryRow(ctx, fmt.Sprintf(`SELECT (%s), (SELECT a.storage_key FROM anexos a WHERE a.id = (%[1]s))`, primeiraFoto)+from+
			fmt.Sprintf(` AND i.id = (SELECT x.entidade_id FROM anexos x WHERE x.id = %s AND x.entidade = 'produto:foto')`, pFoto), cond.Args...).Scan(&primeira, &chave)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (primeira == nil || *primeira != foto || chave == nil)) {
			return apperr.NotFound("Foto")
		}
		if err == nil {
			key = *chave
		}
		return err
	})
	if err != nil {
		return nil, "", err
	}
	return vendas.ServirMiniatura(ctx, s.arquivos, foto, key, w, ifNoneMatch)
}
