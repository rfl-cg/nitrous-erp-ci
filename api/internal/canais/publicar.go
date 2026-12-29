package canais

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
)

// CV-08: publicar um produto do Nitrous como anúncio novo no canal. O service não conhece nenhum canal: usa conector.Publicador.
//
// Fluxo: a pessoa escolhe a categoria (sugerida pelo canal), preenche os atributos que a categoria exige, confere a prévia e publica.
// Publicar NÃO fala com o canal na hora: grava a publicação como «pendente» (com a chave de idempotência) e enfileira um job. O job
// envia as fotos, cria o anúncio e liga o anúncio ao produto. Se a resposta do canal se perder, a nova tentativa procura o anúncio
// no canal pelo SKU antes de criar outro (nada de anúncio duplicado). Estoque e preço sempre saem das mesmas regras da CV-04
// (quantidadeParaCanal e calcularPreco); depois de publicado, o anúncio é um anúncio comum, sincronizado como os outros.

const (
	PermAnunciosPublicar = "canais.anuncios.publicar"
	// permConsultaPub vale para quem só consulta (sugestão de categoria, opções, prévia, andamento): ver os anúncios ou publicar.
	permConsultaPub = PermAnunciosVer + "|" + PermAnunciosPublicar
	JobPublicar     = "publicar"

	PubPendente  = "pendente"
	PubEnviando  = "enviando"
	PubPublicada = "publicada"
	PubFalhou    = "falhou"

	maxFotosAnuncio = 12
)

// ComArquivos liga o armazenamento de onde saem as fotos do produto (sem ele, publicar não consegue enviar fotos).
func (s *Service) ComArquivos(st storage.Storage) { s.arquivos = st }

// ---------- tipos da API ----------

type CategoriaSugeridaCanal struct {
	ID      string   `json:"id"`
	Nome    string   `json:"nome"`
	Caminho []string `json:"caminho" doc:"Da categoria raiz até a categoria"`
}

type OpcaoPublicacao struct {
	ID   string `json:"id"`
	Nome string `json:"nome"`
}

type AtributoPublicacao struct {
	ID          string            `json:"id"`
	Nome        string            `json:"nome"`
	Tipo        string            `json:"tipo" enum:"texto,numero,numero_unidade,lista,booleano"`
	Obrigatorio bool              `json:"obrigatorio"`
	Opcoes      []OpcaoPublicacao `json:"opcoes,omitempty"`
	Unidades    []string          `json:"unidades,omitempty"`
	TamanhoMax  int               `json:"tamanho_max,omitempty"`
	Dica        string            `json:"dica,omitempty"`
	Sugestao    string            `json:"sugestao,omitempty" doc:"Valor que o produto do Nitrous já tem (ex.: código de barras no GTIN)"`
}

type TipoAnuncioPublicacao struct {
	ID     string `json:"id"`
	Nome   string `json:"nome"`
	Tarifa string `json:"tarifa" doc:"Tarifa de venda estimada pelo canal para o preço"`
}

type FotoPublicacao struct {
	ID    uuid.UUID `json:"id"`
	Nome  string    `json:"nome"`
	Ordem int       `json:"ordem"`
}

type CategoriaPublicacao struct {
	ID      string   `json:"id"`
	Nome    string   `json:"nome"`
	Caminho []string `json:"caminho"`
	Folha   bool     `json:"folha" doc:"Só se publica em categoria final (sem subcategorias)"`
}

// OpcoesPublicacao é tudo o que a tela precisa para montar o formulário de um produto numa conta (e numa categoria, se houver).
type OpcoesPublicacao struct {
	ContaID         uuid.UUID               `json:"conta_id"`
	Canal           string                  `json:"canal"`
	ItemID          uuid.UUID               `json:"item_id"`
	ProdutoNome     string                  `json:"produto_nome"`
	ProdutoCodigo   string                  `json:"produto_codigo"`
	TituloSugerido  string                  `json:"titulo_sugerido"`
	TituloMax       int                     `json:"titulo_max,omitempty"`
	Descricao       string                  `json:"descricao"`
	Fotos           []FotoPublicacao        `json:"fotos"`
	PrecoSugerido   string                  `json:"preco_sugerido" doc:"Preço pela regra de preço da conta"`
	PrecoStatus     string                  `json:"preco_status" doc:"ok, sem_preco ou abaixo_margem"`
	PrecoMotivo     string                  `json:"preco_motivo,omitempty"`
	Custo           string                  `json:"custo" sensivel:"custo"`
	ControlaEstoque bool                    `json:"controla_estoque"`
	Quantidade      int                     `json:"quantidade" doc:"Quantidade que seria enviada agora, pela regra de estoque da conta"`
	Categoria       *CategoriaPublicacao    `json:"categoria,omitempty"`
	Atributos       []AtributoPublicacao    `json:"atributos"`
	Tipos           []TipoAnuncioPublicacao `json:"tipos_anuncio"`
	Condicoes       []OpcaoPublicacao       `json:"condicoes"`
	Envios          []OpcaoPublicacao       `json:"envios"`
}

type OpcoesPublicacaoIn struct {
	ContaID     uuid.UUID `json:"conta_id"`
	ItemID      uuid.UUID `json:"item_id"`
	CategoriaID string    `json:"categoria_id,omitempty"`
	Preco       string    `json:"preco,omitempty" doc:"Preço para consultar a tarifa; vazio usa o preço da regra da conta"`
}

type AtributoValorIn struct {
	ID      string `json:"id" doc:"Código do atributo na categoria"`
	ValorID string `json:"valor_id,omitempty" doc:"Opção escolhida (atributos de lista)"`
	Valor   string `json:"valor,omitempty" doc:"Texto ou número digitado"`
	Unidade string `json:"unidade,omitempty" doc:"Unidade (atributos número com unidade)"`
}

type FreteAnuncioIn struct {
	Modo          string `json:"modo,omitempty" doc:"Modo de envio (um dos envios de «opcoes»)"`
	RetiradaLocal bool   `json:"retirada_local,omitempty"`
	FreteGratis   bool   `json:"frete_gratis,omitempty"`
}

// PublicarAnuncioIn é o pedido de publicação (e da prévia, que valida sem enviar).
type PublicarAnuncioIn struct {
	ContaID     uuid.UUID         `json:"conta_id"`
	ItemID      uuid.UUID         `json:"item_id"`
	Chave       string            `json:"chave,omitempty" maxLength:"80" doc:"Chave de idempotência: repetir o pedido com a mesma chave devolve a mesma publicação, sem criar anúncio novo. Vazia, o sistema usa conta, produto, título e categoria."`
	CategoriaID string            `json:"categoria_id,omitempty" doc:"Categoria final do canal (de «categorias»)"`
	Titulo      string            `json:"titulo,omitempty" maxLength:"200"`
	Descricao   string            `json:"descricao,omitempty" maxLength:"50000"`
	Condicao    string            `json:"condicao,omitempty" doc:"novo (padrão), usado… conforme as condições da categoria (ids do canal, ex.: new, used)"`
	TipoAnuncio string            `json:"tipo_anuncio,omitempty" doc:"Tipo de anúncio do canal (ex.: gold_special)"`
	Preco       string            `json:"preco,omitempty" doc:"Preço fixo deste anúncio; vazio usa a regra de preço da conta"`
	Quantidade  *int              `json:"quantidade,omitempty" minimum:"1" doc:"Só para produto que não controla estoque; nos demais prevalece o saldo"`
	FotoIDs     []uuid.UUID       `json:"foto_ids,omitempty" maxItems:"200" doc:"Fotos do produto, na ordem; vazio usa todas"`
	Atributos   []AtributoValorIn `json:"atributos,omitempty" maxItems:"200"`
	Frete       FreteAnuncioIn    `json:"frete,omitempty"`
}

// PreviaPublicacao é o que sairia no anúncio, com o que impede a publicação.
type PreviaPublicacao struct {
	Valido      bool              `json:"valido"`
	Campos      map[string]string `json:"campos,omitempty" doc:"Campo do formulário -> o que corrigir (atributos.<ID> para atributos)"`
	Avisos      []string          `json:"avisos,omitempty"`
	Titulo      string            `json:"titulo"`
	Categoria   string            `json:"categoria" doc:"Caminho da categoria"`
	Preco       string            `json:"preco"`
	Quantidade  int               `json:"quantidade"`
	TipoAnuncio string            `json:"tipo_anuncio_nome"`
	Tarifa      string            `json:"tarifa,omitempty"`
	Sobra       string            `json:"sobra,omitempty" doc:"Preço menos tarifa e custo do produto, por unidade"`
	Fotos       int               `json:"fotos"`
	Frete       string            `json:"frete"`
	Condicao    string            `json:"condicao"`
}

type Publicacao struct {
	ID         uuid.UUID         `json:"id"`
	ContaID    uuid.UUID         `json:"conta_id"`
	Canal      string            `json:"canal"`
	ItemID     uuid.UUID         `json:"item_id"`
	Estado     string            `json:"estado" enum:"pendente,enviando,publicada,falhou"`
	Titulo     string            `json:"titulo"`
	Categoria  string            `json:"categoria_id"`
	ExtID      string            `json:"ext_id,omitempty"`
	Permalink  string            `json:"permalink,omitempty"`
	AnuncioID  *uuid.UUID        `json:"anuncio_id,omitempty"`
	Erro       string            `json:"erro,omitempty"`
	Campos     map[string]string `json:"campos,omitempty" doc:"Erros por campo devolvidos pelo canal"`
	CriadaEm   time.Time         `json:"criada_em"`
	Atualizada time.Time         `json:"atualizada_em"`
}

type FiltroPublicacoes struct {
	ContaID uuid.UUID
	ItemID  uuid.UUID
	Estado  string
}

// ---------- pedido normalizado (guardado na publicação) ----------

type pedidoPub struct {
	Descricao   string            `json:"descricao"`
	Condicao    string            `json:"condicao"`
	TipoAnuncio string            `json:"tipo_anuncio"`
	PrecoManual string            `json:"preco_manual,omitempty"`
	Quantidade  *int              `json:"quantidade,omitempty"`
	FotoIDs     []uuid.UUID       `json:"foto_ids"`
	Atributos   []AtributoValorIn `json:"atributos"`
	Frete       FreteAnuncioIn    `json:"frete"`
	SKU         string            `json:"sku"`
}

// ---------- erros do canal para quem chama ----------

// erroDoCanal converte o erro do conector num erro de domínio que a API e o MCP sabem mostrar.
func erroDoCanal(err error) error {
	regra, ehRegra := conector.Regra(err)
	var aut *conector.ErrAutenticacao
	var lim *conector.ErrLimite
	var ind *conector.ErrIndisponivel
	switch {
	case err == nil:
		return nil
	case ehRegra:
		return apperr.InvalidMsg(regra.Msg)
	case errors.As(err, &aut):
		return apperr.Conflict("A conta precisa ser reconectada no canal.")
	case errors.As(err, &lim):
		return apperr.Conflict("O canal está sobrecarregado no momento. Tente novamente em instantes.")
	case errors.As(err, &ind):
		return apperr.Conflict(ind.Msg)
	}
	return err
}

func (s *Service) publicador(canal string) (conector.Publicador, conector.Recursos, error) {
	cn, ok := s.reg.Obter(canal)
	if !ok {
		return nil, conector.Recursos{}, apperr.Conflict("O canal não está disponível no Nitrous.")
	}
	p, ok := cn.(conector.Publicador)
	if !ok || !cn.Recursos().Publicar {
		return nil, conector.Recursos{}, apperr.Conflict("Este canal ainda não permite publicar anúncios pelo Nitrous.")
	}
	return p, cn.Recursos(), nil
}

// ---------- dados do produto e valores ----------

type produtoPub struct {
	ID                              uuid.UUID
	Nome, Codigo, Barras, Descricao string
	Fotos                           []fotoArquivo
}

type fotoArquivo struct {
	ID    uuid.UUID
	Nome  string
	Mime  string
	Chave string
	Ordem int
}

// lerProdutoPub confere o produto (só produto ativo, sem grade) e lê o que a publicação usa.
func lerProdutoPub(ctx context.Context, tx pgx.Tx, id uuid.UUID) (produtoPub, error) {
	var p produtoPub
	var tipo string
	var ativo, grade bool
	var barras, desc *string
	err := tx.QueryRow(ctx, `SELECT id, tipo, ativo, possui_variacoes, nome, codigo, codigo_barras, descricao FROM itens WHERE id = $1 AND deleted_at IS NULL`, id).
		Scan(&p.ID, &tipo, &ativo, &grade, &p.Nome, &p.Codigo, &barras, &desc)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, apperr.Invalid(map[string]string{"item_id": "Produto não encontrado."})
	}
	if err != nil {
		return p, err
	}
	switch {
	case tipo != "produto":
		return p, apperr.Invalid(map[string]string{"item_id": "Só produtos podem ser publicados; serviço não."})
	case !ativo:
		return p, apperr.Invalid(map[string]string{"item_id": "O produto está inativo."})
	case grade:
		return p, apperr.Invalid(map[string]string{"item_id": "Este produto tem variações (grade). A publicação de anúncio com variações ainda não está disponível."})
	}
	if barras != nil {
		p.Barras = *barras
	}
	if desc != nil {
		p.Descricao = strings.TrimSpace(*desc)
	}
	rows, err := tx.Query(ctx, `SELECT id, nome, mime, storage_key, ordem FROM anexos WHERE entidade = 'produto:foto' AND entidade_id = $1 ORDER BY ordem, created_at`, id)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	for rows.Next() {
		var f fotoArquivo
		if err := rows.Scan(&f.ID, &f.Nome, &f.Mime, &f.Chave, &f.Ordem); err != nil {
			return p, err
		}
		p.Fotos = append(p.Fotos, f)
	}
	return p, rows.Err()
}

// valoresPublicacao são o preço e a quantidade que sairiam AGORA, pelas mesmas regras da sincronização (CV-04). Devolve os erros
// por campo quando não dá para publicar.
type valoresPub struct {
	Preco       decimal.Decimal
	PrecoStatus string
	PrecoMotivo string
	Custo       decimal.Decimal
	Qtd         int
	Controla    bool
	Campos      map[string]string
}

func valoresPublicacao(ctx context.Context, tx pgx.Tx, conta ContaRef, item uuid.UUID, ped pedidoPub) (valoresPub, error) {
	v := valoresPub{Campos: map[string]string{}}
	cfg, _, err := lerConfig(ctx, tx, conta.ID)
	if err != nil {
		return v, err
	}
	var fixo *decimal.Decimal
	if strings.TrimSpace(ped.PrecoManual) != "" {
		d, ok := num.Texto(ped.PrecoManual)
		if !ok || !d.IsPositive() {
			v.Campos["preco"] = num.MsgPrecoPositivo
		} else {
			fixo = &d
		}
	}
	r, err := calcularPreco(ctx, tx, item, conta.LojaID, cfg, fixo)
	if err != nil {
		return v, err
	}
	v.Preco, v.PrecoStatus, v.PrecoMotivo = r.Esperado, r.Status, r.Motivo
	_, v.Custo, err = precoDoItem(ctx, tx, item, conta.LojaID, cfg.TabelaID)
	if err != nil {
		return v, err
	}
	if _, ruim := v.Campos["preco"]; !ruim && r.Status != PrecoOK {
		if r.Status == PrecoSemPreco {
			v.Campos["preco"] = "O produto não tem preço de venda. Informe o preço do anúncio ou cadastre o preço do produto."
		} else {
			v.Campos["preco"] = r.Motivo
		}
	}
	saldo, controla, err := saldoDisponivel(ctx, tx, item, conta.LojaID)
	if err != nil {
		return v, err
	}
	v.Controla = controla
	if controla {
		v.Qtd = quantidadeParaCanal(saldo, cfg, nil)
		if ped.Quantidade != nil && *ped.Quantidade > 0 {
			v.Qtd = min(v.Qtd, *ped.Quantidade)
		}
		if v.Qtd < 1 {
			v.Campos["quantidade"] = "O produto não tem saldo disponível na loja da conta (descontada a reserva de segurança). O canal exige pelo menos 1 unidade."
		}
	} else {
		if ped.Quantidade == nil || *ped.Quantidade < 1 {
			v.Campos["quantidade"] = "O produto não controla estoque: informe a quantidade a anunciar."
		} else {
			v.Qtd = *ped.Quantidade
		}
	}
	return v, nil
}

// ---------- consultas ao canal (sem gravar nada) ----------

// contaPublicavel confere a conta (loja acessível, conectada) e devolve a referência.
func (s *Service) contaPublicavel(ctx context.Context, tx pgx.Tx, conta uuid.UUID) (ContaRef, error) {
	ref, situacao, err := s.confereConta(ctx, tx, conta)
	if err != nil {
		return ref, err
	}
	if err := erroDaConta(situacao, "publicar"); err != nil {
		return ref, err
	}
	return ref, nil
}

func tenantDe(ctx context.Context) (uuid.UUID, error) {
	p, ok := authctx.From(ctx)
	if !ok {
		return uuid.Nil, apperr.Unauthorized("Entre para continuar.")
	}
	return p.TenantID, nil
}

// SugerirCategorias pede ao canal as categorias mais prováveis para o título.
func (s *Service) SugerirCategorias(ctx context.Context, conta uuid.UUID, titulo string) ([]CategoriaSugeridaCanal, error) {
	if err := perms.Require(ctx, permConsultaPub); err != nil {
		return nil, err
	}
	titulo = strings.TrimSpace(titulo)
	if utf8.RuneCountInString(titulo) < 3 {
		return nil, apperr.Invalid(map[string]string{"titulo": "Digite pelo menos 3 letras do título para o canal sugerir a categoria."})
	}
	tenant, err := tenantDe(ctx)
	if err != nil {
		return nil, err
	}
	var ref ContaRef
	if err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) { ref, e = s.contaPublicavel(ctx, tx, conta); return }); err != nil {
		return nil, err
	}
	pub, _, err := s.publicador(ref.Canal)
	if err != nil {
		return nil, err
	}
	var sug []conector.CategoriaSugerida
	err = s.chamarCanal(ctx, tenant, ref, func(c context.Context, _ conector.Conector, cr conector.Credencial) (e error) {
		sug, e = pub.PreverCategorias(c, cr, titulo)
		return
	})
	if err != nil {
		return nil, erroDoCanal(err)
	}
	out := []CategoriaSugeridaCanal{}
	for _, c := range sug {
		out = append(out, CategoriaSugeridaCanal{ID: c.ID, Nome: c.Nome, Caminho: c.Caminho})
	}
	return out, nil
}

func tituloSugerido(nome string, max int) string {
	nome = texto.Espacos(nome)
	if max > 0 && utf8.RuneCountInString(nome) > max {
		nome = strings.TrimSpace(string([]rune(nome)[:max]))
	}
	return nome
}

// OpcoesPublicacao reúne o que o formulário precisa: dados do produto, valores pelas regras da conta e, com a categoria
// escolhida, os atributos, os tipos de anúncio com tarifa, as condições e os envios que o canal aceita.
func (s *Service) OpcoesPublicacao(ctx context.Context, in OpcoesPublicacaoIn) (OpcoesPublicacao, error) {
	if err := perms.Require(ctx, permConsultaPub); err != nil {
		return OpcoesPublicacao{}, err
	}
	tenant, err := tenantDe(ctx)
	if err != nil {
		return OpcoesPublicacao{}, err
	}
	out := OpcoesPublicacao{ContaID: in.ContaID, ItemID: in.ItemID, Fotos: []FotoPublicacao{}, Atributos: []AtributoPublicacao{}, Tipos: []TipoAnuncioPublicacao{}, Condicoes: []OpcaoPublicacao{}, Envios: []OpcaoPublicacao{}}
	var ref ContaRef
	var prod produtoPub
	var val valoresPub
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if ref, err = s.contaPublicavel(ctx, tx, in.ContaID); err != nil {
			return err
		}
		if prod, err = lerProdutoPub(ctx, tx, in.ItemID); err != nil {
			return err
		}
		val, err = valoresPublicacao(ctx, tx, ref, in.ItemID, pedidoPub{})
		return err
	})
	if err != nil {
		return out, err
	}
	pub, rec, err := s.publicador(ref.Canal)
	if err != nil {
		return out, err
	}
	out.Canal, out.ProdutoNome, out.ProdutoCodigo, out.Descricao, out.TituloMax = ref.Canal, prod.Nome, prod.Codigo, prod.Descricao, rec.TituloMax
	out.TituloSugerido = tituloSugerido(prod.Nome, rec.TituloMax)
	for _, f := range prod.Fotos {
		out.Fotos = append(out.Fotos, FotoPublicacao{ID: f.ID, Nome: f.Nome, Ordem: f.Ordem})
	}
	out.PrecoSugerido, out.PrecoStatus, out.PrecoMotivo, out.Custo = val.Preco.StringFixed(2), val.PrecoStatus, val.PrecoMotivo, val.Custo.StringFixed(2)
	out.ControlaEstoque, out.Quantidade = val.Controla, val.Qtd
	if in.CategoriaID == "" {
		return out, nil
	}
	preco := val.Preco
	if d, ok := num.Texto(in.Preco); ok && d.IsPositive() {
		preco = d
	}
	var cat conector.CategoriaCanal
	var atrs []conector.AtributoCanal
	var op conector.OpcoesVenda
	err = s.chamarCanal(ctx, tenant, ref, func(c context.Context, _ conector.Conector, cr conector.Credencial) error {
		var e error
		if cat, e = pub.Categoria(c, cr, in.CategoriaID); e != nil {
			return e
		}
		if !cat.Folha {
			return nil
		}
		if atrs, e = pub.AtributosCategoria(c, cr, in.CategoriaID); e != nil {
			return e
		}
		op, e = pub.OpcoesVenda(c, cr, in.CategoriaID, preco)
		return e
	})
	if err != nil {
		return out, erroDoCanal(err)
	}
	out.Categoria = &CategoriaPublicacao{ID: cat.ID, Nome: cat.Nome, Caminho: cat.Caminho, Folha: cat.Folha}
	for _, a := range atrs {
		x := AtributoPublicacao{ID: a.ID, Nome: a.Nome, Tipo: a.Tipo, Obrigatorio: a.Obrigatorio, Unidades: a.Unidades, TamanhoMax: a.TamanhoMax, Dica: a.Dica}
		for _, o := range a.Opcoes {
			x.Opcoes = append(x.Opcoes, OpcaoPublicacao{ID: o.ID, Nome: o.Nome})
		}
		if a.ID == "GTIN" && prod.Barras != "" {
			x.Sugestao = prod.Barras
		}
		out.Atributos = append(out.Atributos, x)
	}
	for _, t := range op.Tipos {
		out.Tipos = append(out.Tipos, TipoAnuncioPublicacao{ID: t.ID, Nome: t.Nome, Tarifa: t.Tarifa.StringFixed(2)})
	}
	for _, c := range op.Condicoes {
		out.Condicoes = append(out.Condicoes, OpcaoPublicacao{ID: c.ID, Nome: c.Nome})
	}
	for _, e := range op.Envios {
		out.Envios = append(out.Envios, OpcaoPublicacao{ID: e.ID, Nome: e.Nome})
	}
	return out, nil
}

// ---------- validação ----------

type pubPronta struct {
	Ref     ContaRef
	Produto produtoPub
	Pedido  pedidoPub
	Titulo  string
	Categ   conector.CategoriaCanal
	Valores valoresPub
	Previa  PreviaPublicacao
	Chave   string
	Campos  map[string]string
	rec     conector.Recursos
}

// chaveDerivada é a chave de idempotência quando quem chama não manda uma: o mesmo produto, título, categoria, tipo de anúncio e
// preço manual são o mesmo pedido; mudar qualquer um deles é outra publicação.
func chaveDerivada(conta, item uuid.UUID, titulo, categoria, tipo, preco string) string {
	return "auto-" + token.HashHex(conta.String() + "|" + item.String() + "|" + strings.ToLower(strings.TrimSpace(titulo)) + "|" + categoria + "|" + tipo + "|" + strings.TrimSpace(preco))[:24]
}

// validarPublicacao confere o pedido contra o produto, as regras da conta e o que o canal exige da categoria. Erros de campo
// ficam em Campos (a prévia os mostra; publicar os devolve como 422); o error é só para falha de infraestrutura e permissão.
func (s *Service) validarPublicacao(ctx context.Context, in PublicarAnuncioIn, perm string) (*pubPronta, error) {
	if err := perms.Require(ctx, perm); err != nil {
		return nil, err
	}
	tenant, err := tenantDe(ctx)
	if err != nil {
		return nil, err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "foto_ids", len(in.FotoIDs), texto.MaxLinhasFilho, "A lista de fotos") ||
		!texto.CabeLista(f, "atributos", len(in.Atributos), texto.MaxLinhasFilho, "A lista de atributos") {
		return nil, f.Err()
	}
	p := &pubPronta{Campos: map[string]string{}}
	p.Titulo = texto.Espacos(in.Titulo)
	p.Pedido = pedidoPub{Descricao: strings.TrimSpace(in.Descricao), Condicao: strings.TrimSpace(in.Condicao), TipoAnuncio: strings.TrimSpace(in.TipoAnuncio),
		PrecoManual: strings.TrimSpace(in.Preco), Quantidade: in.Quantidade, FotoIDs: in.FotoIDs, Atributos: in.Atributos, Frete: in.Frete}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if p.Ref, err = s.contaPublicavel(ctx, tx, in.ContaID); err != nil {
			return err
		}
		if p.Produto, err = lerProdutoPub(ctx, tx, in.ItemID); err != nil {
			return err
		}
		p.Pedido.SKU = p.Produto.Codigo
		if p.Valores, err = valoresPublicacao(ctx, tx, p.Ref, in.ItemID, p.Pedido); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	pub, rec, err := s.publicador(p.Ref.Canal)
	if err != nil {
		return nil, err
	}
	p.rec = rec
	for k, v := range p.Valores.Campos {
		p.Campos[k] = v
	}
	// título
	n := utf8.RuneCountInString(p.Titulo)
	switch {
	case n == 0:
		p.Campos["titulo"] = "Informe o título do anúncio."
	case rec.TituloMax > 0 && n > rec.TituloMax:
		p.Campos["titulo"] = fmt.Sprintf("O canal aceita até %d caracteres no título (são %d).", rec.TituloMax, n)
	default:
		texto.Cabe(apperr.Fields(p.Campos), "titulo", p.Titulo, texto.MaxTituloAnuncio, "O título") // canal sem limite conhecido (TituloMax 0)
	}
	// fotos: as do produto, na ordem pedida (ou todas)
	delas := map[uuid.UUID]bool{}
	for _, f := range p.Produto.Fotos {
		delas[f.ID] = true
	}
	if len(p.Pedido.FotoIDs) == 0 {
		for _, f := range p.Produto.Fotos {
			p.Pedido.FotoIDs = append(p.Pedido.FotoIDs, f.ID)
		}
	}
	vistas := map[uuid.UUID]bool{}
	for _, id := range p.Pedido.FotoIDs {
		if !delas[id] {
			p.Campos["fotos"] = "Uma das fotos escolhidas não é deste produto."
		}
		if vistas[id] {
			p.Campos["fotos"] = "A mesma foto foi escolhida duas vezes."
		}
		vistas[id] = true
	}
	switch {
	case len(p.Pedido.FotoIDs) == 0 && p.Campos["fotos"] == "":
		p.Campos["fotos"] = "Adicione pelo menos uma foto ao produto: o canal não aceita anúncio sem foto."
	case len(p.Pedido.FotoIDs) > maxFotosAnuncio:
		p.Campos["fotos"] = fmt.Sprintf("Escolha no máximo %d fotos.", maxFotosAnuncio)
	}
	if strings.TrimSpace(in.CategoriaID) == "" {
		p.Campos["categoria"] = "Escolha a categoria do anúncio."
		return p, nil
	}
	// o que o canal exige da categoria
	var atrs []conector.AtributoCanal
	var op conector.OpcoesVenda
	err = s.chamarCanal(ctx, tenant, p.Ref, func(c context.Context, _ conector.Conector, cr conector.Credencial) error {
		var e error
		if p.Categ, e = pub.Categoria(c, cr, in.CategoriaID); e != nil {
			return e
		}
		if !p.Categ.Folha {
			return nil
		}
		if atrs, e = pub.AtributosCategoria(c, cr, in.CategoriaID); e != nil {
			return e
		}
		preco := p.Valores.Preco
		if !preco.IsPositive() {
			return nil
		}
		op, e = pub.OpcoesVenda(c, cr, in.CategoriaID, preco)
		return e
	})
	if regra, ok := conector.Regra(err); ok && p.Categ.ID == "" {
		p.Campos["categoria"] = regra.Msg
		return p, nil
	}
	if err != nil {
		return nil, erroDoCanal(err)
	}
	if !p.Categ.Folha {
		p.Campos["categoria"] = "Escolha uma categoria final: «" + strings.Join(p.Categ.Caminho, " › ") + "» ainda tem subcategorias."
		return p, nil
	}
	s.validarAtributos(p, atrs)
	// condição, tipo de anúncio e envio
	if p.Pedido.Condicao == "" {
		p.Pedido.Condicao = "new"
		if len(op.Condicoes) > 0 {
			p.Pedido.Condicao = op.Condicoes[0].ID
		}
	}
	condNome := p.Pedido.Condicao
	achou := false
	for _, c := range op.Condicoes {
		if c.ID == p.Pedido.Condicao {
			achou, condNome = true, c.Nome
		}
	}
	if !achou {
		p.Campos["condicao"] = "A categoria não aceita esta condição do produto."
	}
	var tipoNome, tarifa string
	achou = false
	for _, t := range op.Tipos {
		if t.ID == p.Pedido.TipoAnuncio {
			achou, tipoNome, tarifa = true, t.Nome, t.Tarifa.StringFixed(2)
		}
	}
	if p.Pedido.TipoAnuncio == "" {
		p.Campos["tipo_anuncio"] = "Escolha o tipo de anúncio."
	} else if !achou && len(op.Tipos) > 0 {
		p.Campos["tipo_anuncio"] = "O canal não oferece este tipo de anúncio para esta categoria e preço."
	}
	envioNome := "A combinar"
	if len(op.Envios) > 0 {
		if p.Pedido.Frete.Modo == "" {
			p.Pedido.Frete.Modo = op.Envios[0].ID
		}
		achou = false
		for _, e := range op.Envios {
			if e.ID == p.Pedido.Frete.Modo {
				achou, envioNome = true, e.Nome
			}
		}
		if !achou {
			p.Campos["frete"] = "A categoria não aceita este modo de envio."
		}
	}
	// prévia
	pv := PreviaPublicacao{Titulo: p.Titulo, Categoria: strings.Join(p.Categ.Caminho, " › "), Preco: p.Valores.Preco.StringFixed(2), Quantidade: p.Valores.Qtd,
		TipoAnuncio: tipoNome, Fotos: len(p.Pedido.FotoIDs), Frete: envioNome, Condicao: condNome, Tarifa: tarifa}
	if p.Pedido.Frete.FreteGratis {
		pv.Frete += " · frete grátis"
	}
	if tarifa != "" && p.Valores.Preco.IsPositive() {
		t := num.DecOuZero(tarifa)
		pv.Sobra = p.Valores.Preco.Sub(t).Sub(p.Valores.Custo).StringFixed(2)
	}
	var existentes int
	// erro de banco volta em vez de «nenhum anúncio ativo» (o aviso de repetido sumiria sem ninguém ver; ROB-51)
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := db.Opcional(tx.QueryRow(ctx, `SELECT count(*) FROM mkt_anuncios WHERE conta_id = $1 AND item_id = $2 AND estado_canal NOT IN ('encerrado')`, in.ContaID, in.ItemID), &existentes)
		return err
	}); err != nil {
		return nil, err
	}
	if existentes > 0 {
		pv.Avisos = append(pv.Avisos, fmt.Sprintf("Este produto já tem %s nesta conta. O canal pode recusar anúncio repetido.", texto.Plural(existentes, "anúncio ativo", "anúncios ativos")))
	}
	if strings.TrimSpace(p.Pedido.Descricao) == "" {
		pv.Avisos = append(pv.Avisos, "O anúncio vai sem descrição.")
	}
	p.Previa = pv
	p.Chave = strings.TrimSpace(in.Chave)
	if p.Chave == "" {
		p.Chave = chaveDerivada(in.ContaID, in.ItemID, p.Titulo, in.CategoriaID, p.Pedido.TipoAnuncio, p.Pedido.PrecoManual)
	}
	return p, nil
}

// validarAtributos confere cada atributo contra o que a categoria declara e limpa os valores vazios.
func (s *Service) validarAtributos(p *pubPronta, atrs []conector.AtributoCanal) {
	defs := map[string]conector.AtributoCanal{}
	for _, a := range atrs {
		defs[a.ID] = a
	}
	recebidos := map[string]AtributoValorIn{}
	var limpos []AtributoValorIn
	for _, a := range p.Pedido.Atributos {
		a.ID, a.Valor, a.ValorID = strings.TrimSpace(a.ID), strings.TrimSpace(a.Valor), strings.TrimSpace(a.ValorID)
		if a.ValorID == "" && a.Valor == "" {
			continue
		}
		d, ok := defs[a.ID]
		campo := "atributos." + a.ID
		if !ok {
			p.Campos[campo] = "Este atributo não existe na categoria escolhida."
			continue
		}
		if _, dup := recebidos[a.ID]; dup {
			p.Campos[campo] = "Atributo repetido."
			continue
		}
		recebidos[a.ID] = a
		switch d.Tipo {
		case conector.AtribLista, conector.AtribBooleano:
			bom := false
			for _, o := range d.Opcoes {
				bom = bom || o.ID == a.ValorID
			}
			if !bom {
				p.Campos[campo] = "Escolha uma das opções."
			}
			a.Valor, a.Unidade = "", ""
		case conector.AtribNumero, conector.AtribNumeroUnidade:
			var ok bool
			if a.Valor, ok = numeroAtributo(a.Valor); !ok {
				p.Campos[campo] = "Informe um número."
			}
			if d.Tipo == conector.AtribNumeroUnidade {
				ok := false
				for _, u := range d.Unidades {
					ok = ok || u == a.Unidade
				}
				if !ok {
					p.Campos[campo] = "Escolha a unidade."
				}
			} else {
				a.Unidade = ""
			}
			a.ValorID = ""
		default:
			a.ValorID, a.Unidade = "", ""
			if d.TamanhoMax > 0 && utf8.RuneCountInString(a.Valor) > d.TamanhoMax {
				p.Campos[campo] = fmt.Sprintf("Use até %d caracteres.", d.TamanhoMax)
			}
		}
		limpos = append(limpos, a)
	}
	for _, d := range atrs {
		if _, ok := recebidos[d.ID]; d.Obrigatorio && !ok {
			p.Campos["atributos."+d.ID] = "Obrigatório nesta categoria."
		}
	}
	p.Pedido.Atributos = limpos
}

// PrevisaoPublicacao valida o pedido e mostra o que sairia no anúncio, sem enviar nada nem gravar.
func (s *Service) PrevisaoPublicacao(ctx context.Context, in PublicarAnuncioIn) (PreviaPublicacao, error) {
	p, err := s.validarPublicacao(ctx, in, permConsultaPub)
	if err != nil {
		return PreviaPublicacao{}, err
	}
	p.Previa.Campos, p.Previa.Valido = p.Campos, len(p.Campos) == 0
	if len(p.Campos) == 0 {
		p.Previa.Campos = nil
	}
	return p.Previa, nil
}

// ---------- publicar ----------

func lerPublicacao(r pgx.Row) (Publicacao, error) {
	var p Publicacao
	var erros []byte
	err := r.Scan(&p.ID, &p.ContaID, &p.Canal, &p.ItemID, &p.Estado, &p.Titulo, &p.Categoria, &p.ExtID, &p.Permalink, &p.AnuncioID, &p.Erro, &erros, &p.CriadaEm, &p.Atualizada)
	if err != nil {
		return p, err
	}
	if len(erros) > 0 {
		var m map[string]string
		if json.Unmarshal(erros, &m) == nil && len(m) > 0 {
			p.Campos = m
		}
	}
	return p, nil
}

const colunasPub = `p.id, p.conta_id, c.canal, p.item_id, p.estado, p.titulo, p.categoria_id, p.ext_id, p.permalink, p.anuncio_id, p.erro, p.erros, p.created_at, p.updated_at`

// PublicarAnuncio valida, grava a publicação como «pendente» e enfileira o envio. Repetir o pedido com a mesma chave devolve a
// mesma publicação (nunca cria um segundo anúncio); se a anterior falhou, a repetição a refaz com o pedido novo.
func (s *Service) PublicarAnuncio(ctx context.Context, in PublicarAnuncioIn) (Publicacao, error) {
	p, err := s.validarPublicacao(ctx, in, PermAnunciosPublicar)
	if err != nil {
		return Publicacao{}, err
	}
	if len(p.Campos) > 0 {
		return Publicacao{}, apperr.Invalid(p.Campos)
	}
	pr := authctx.Atual(ctx)
	raw, _ := json.Marshal(p.Pedido)
	var out Publicacao
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		ref, err := s.contaPublicavel(ctx, tx, in.ContaID)
		if err != nil {
			return err
		}
		// INSERT ... ON CONFLICT: dois envios iguais ao mesmo tempo não dão erro, o segundo encontra a publicação do primeiro
		id := uuid.Must(uuid.NewV7())
		criada, err := tx.Exec(ctx, `INSERT INTO mkt_publicacoes (id, tenant_id, conta_id, item_id, chave, titulo, categoria_id, pedido, criado_por) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT (conta_id, chave) DO NOTHING`, id, ref.ID, in.ItemID, p.Chave, p.Titulo, in.CategoriaID, raw, pr.AtorID())
		if err != nil {
			return err
		}
		var estado, titulo, categoria string
		var pedidoGravado []byte
		var itemGravado uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT id, estado, titulo, categoria_id, pedido, item_id FROM mkt_publicacoes WHERE conta_id = $1 AND chave = $2 FOR UPDATE`, ref.ID, p.Chave).
			Scan(&id, &estado, &titulo, &categoria, &pedidoGravado, &itemGravado); err != nil {
			return err
		}
		if criada.RowsAffected() == 1 {
			if err := audit.Log(ctx, tx, "canal_publicacao", id, "criada", map[string]any{"conta": ref.ID, "item_id": in.ItemID}); err != nil {
				return err
			}
		} else if estado != PubFalhou {
			// a chave já existe: só vale se for o mesmo pedido (a chave que o chamador escolheu não pode esconder um anúncio diferente)
			var antes pedidoPub
			// ROB-72: pedido gravado ilegível não pode virar «sem tipo e sem preço» na conferência da chave: propaga o erro.
			if err := db.DecodificarJSON(pedidoGravado, &antes, "mkt_publicacoes.pedido"); err != nil {
				return err
			}
			if itemGravado != in.ItemID || !strings.EqualFold(strings.TrimSpace(titulo), strings.TrimSpace(p.Titulo)) || categoria != in.CategoriaID ||
				antes.TipoAnuncio != p.Pedido.TipoAnuncio || antes.PrecoManual != p.Pedido.PrecoManual {
				return apperr.Conflict("Já existe uma publicação com esta chave e outro título, categoria, tipo de anúncio ou preço. Use outra chave ou espere a publicação anterior terminar.")
			}
		}
		if estado == PubFalhou && criada.RowsAffected() == 0 {
			if _, err := tx.Exec(ctx, `UPDATE mkt_publicacoes SET estado = 'pendente', item_id = $6, titulo = $2, categoria_id = $3, pedido = $4, erro = '', erros = '{}', updated_at = now() WHERE id = $1 AND conta_id = $5`,
				id, p.Titulo, in.CategoriaID, raw, ref.ID, in.ItemID); err != nil {
				return err
			}
		}
		if estado != PubPublicada {
			if err := s.enfileirar(ctx, tx, ref.ID, JobPublicar, id.String(), "publicar:"+id.String(), map[string]any{"publicacao_id": id}, s.agora()); err != nil {
				return err
			}
		}
		out, err = lerPublicacao(tx.QueryRow(ctx, `SELECT `+colunasPub+` FROM mkt_publicacoes p JOIN mkt_contas c ON c.id = p.conta_id WHERE p.id = $1`, id))
		return err
	})
	return out, err
}

// ObterPublicacao devolve a situação de uma publicação.
func (s *Service) ObterPublicacao(ctx context.Context, id uuid.UUID) (Publicacao, error) {
	if err := perms.Require(ctx, permConsultaPub); err != nil {
		return Publicacao{}, err
	}
	var out Publicacao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = lerPublicacao(tx.QueryRow(ctx, `SELECT `+colunasPub+` FROM mkt_publicacoes p JOIN mkt_contas c ON c.id = p.conta_id WHERE p.id = $1`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Publicação")
		}
		if err != nil {
			return err
		}
		_, _, err = s.confereConta(ctx, tx, out.ContaID) // acesso à loja da conta
		return err
	})
	return out, err
}

// ListarPublicacoes devolve as publicações mais novas (até 50), por conta, produto ou estado.
func (s *Service) ListarPublicacoes(ctx context.Context, f FiltroPublicacoes) ([]Publicacao, error) {
	if err := perms.Require(ctx, permConsultaPub); err != nil {
		return nil, err
	}
	out := []Publicacao{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+colunasPub+` FROM mkt_publicacoes p JOIN mkt_contas c ON c.id = p.conta_id
			WHERE ($1::uuid = '00000000-0000-0000-0000-000000000000' OR p.conta_id = $1) AND ($2::uuid = '00000000-0000-0000-0000-000000000000' OR p.item_id = $2) AND ($3 = '' OR p.estado = $3)
			AND (NOT $4 OR c.loja_id = ANY($5)) ORDER BY p.created_at DESC LIMIT 50`, f.ContaID, f.ItemID, f.Estado, restrito, lojas)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			p, err := lerPublicacao(rows)
			if err != nil {
				return err
			}
			out = append(out, p)
		}
		return rows.Err()
	})
	return out, err
}

// ---------- o job ----------

type payloadPublicar struct {
	PublicacaoID uuid.UUID `json:"publicacao_id"`
}

type linhaPub struct {
	ID       uuid.UUID
	ItemID   uuid.UUID
	Estado   string
	Titulo   string
	Categ    string
	Pedido   pedidoPub
	Fotos    map[string]string
	Postado  *time.Time
	ExtID    string
	AnuncioN *uuid.UUID
}

func (s *Service) lerLinhaPub(ctx context.Context, tx pgx.Tx, id uuid.UUID, conta uuid.UUID) (linhaPub, error) {
	var l linhaPub
	var ped, fotos []byte
	err := tx.QueryRow(ctx, `SELECT id, item_id, estado, titulo, categoria_id, pedido, fotos_canal, postado_em, ext_id, anuncio_id FROM mkt_publicacoes WHERE id = $1 AND conta_id = $2 FOR UPDATE`, id, conta).
		Scan(&l.ID, &l.ItemID, &l.Estado, &l.Titulo, &l.Categ, &ped, &fotos, &l.Postado, &l.ExtID, &l.AnuncioN)
	if err != nil {
		return l, err
	}
	// ROB-72: pedido ou fotos ilegíveis propagam o erro (o anúncio não pode ir ao canal sem tipo, preço ou fotos).
	if err := db.DecodificarJSON(ped, &l.Pedido, "mkt_publicacoes.pedido"); err != nil {
		return l, err
	}
	l.Fotos = map[string]string{}
	if err := db.DecodificarJSON(fotos, &l.Fotos, "mkt_publicacoes.fotos_canal"); err != nil {
		return l, err
	}
	return l, nil
}

func (s *Service) jobPublicar(ctx context.Context, tenant uuid.UUID, j job) error {
	var pl payloadPublicar
	if err := json.Unmarshal(j.Payload, &pl); err != nil || pl.PublicacaoID == uuid.Nil {
		return &conector.ErrRegra{Codigo: "payload", Msg: "Tarefa de publicação inválida."}
	}
	var l linhaPub
	var emAndamento bool
	err := s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		var err error
		if l, err = s.lerLinhaPub(ctx, tx, pl.PublicacaoID, j.Conta.ID); err != nil {
			return err
		}
		if l.Estado == PubEnviando {
			// outra execução está falando com o canal agora (a publicação só fica «enviando» durante a chamada): espera a vez
			if err = tx.QueryRow(ctx, `SELECT updated_at > now() - $2 * interval '1 millisecond' FROM mkt_publicacoes WHERE id = $1`, l.ID, s.cfg.LimiteChamada.Milliseconds()).Scan(&emAndamento); err != nil {
				return err
			}
			if emAndamento {
				return nil
			}
		}
		if l.Estado == PubPendente || l.Estado == PubEnviando {
			_, err = tx.Exec(ctx, `UPDATE mkt_publicacoes SET estado = 'enviando', tentativas = tentativas + 1, updated_at = now() WHERE id = $1`, l.ID)
		}
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if emAndamento {
		return &conector.ErrLimite{Espera: s.cfg.LimiteChamada} // volta à fila sem gastar tentativa; a outra execução decide
	}
	if l.Estado == PubPublicada || l.Estado == PubFalhou {
		return nil // já resolvida (a repetição de uma falha cria outro job)
	}
	err = s.executarPublicacao(ctx, tenant, j, l)
	if err == nil {
		return nil
	}
	var val *conector.ErrValidacao
	regra, ehRegra := conector.Regra(err)
	var lim *conector.ErrLimite
	var aut *conector.ErrAutenticacao
	switch {
	case errors.As(err, &val):
		campos := map[string]string{}
		geral := ""
		for _, c := range val.Campos {
			if c.Campo == "" {
				geral = strings.TrimSpace(geral + " " + c.Msg)
				continue
			}
			if _, ok := campos[c.Campo]; !ok {
				campos[c.Campo] = c.Msg
			}
		}
		if geral == "" {
			geral = "O canal recusou o anúncio. Corrija os campos indicados e publique novamente."
		}
		return s.falharPublicacao(ctx, tenant, j, l.ID, geral, campos, nil, true)
	case ehRegra:
		return s.falharPublicacao(ctx, tenant, j, l.ID, regra.Msg, nil, err, true)
	case errors.As(err, &lim), errors.As(err, &aut), errors.Is(err, errContaIndisponivel), errors.Is(err, context.Canceled):
		s.voltarPendente(ctx, tenant, l.ID)
		return err
	}
	if j.Tentativas >= s.cfg.MaxTentativas {
		return s.falharPublicacao(ctx, tenant, j, l.ID, "O canal não respondeu depois de várias tentativas. Publique novamente mais tarde: o Nitrous confere no canal antes de criar outro anúncio.", nil, err, false)
	}
	s.voltarPendente(ctx, tenant, l.ID)
	return err
}

func (s *Service) voltarPendente(ctx context.Context, tenant, id uuid.UUID) {
	gravar, cancel := context.WithTimeout(context.WithoutCancel(sistema(ctx, tenant)), 15*time.Second)
	defer cancel()
	_ = s.db.Tx(gravar, func(tx pgx.Tx) error {
		_, err := tx.Exec(gravar, `UPDATE mkt_publicacoes SET estado = 'pendente', updated_at = now() WHERE id = $1 AND estado = 'enviando'`, id)
		return err
	})
}

// falharPublicacao grava o fim ruim da publicação. «recusada» é o canal ter dito não (nada foi criado): o marco de envio é zerado, para a
// próxima tentativa não procurar no canal um anúncio que não existe. Falha sem resposta mantém o marco: o anúncio pode existir.
// Erro de campo devolve nil ao job (a falha já está na publicação, que a tela
// mostra); erro de regra devolve o erro, para o job falhar e a atividade da conta registrar.
func (s *Service) falharPublicacao(ctx context.Context, tenant uuid.UUID, j job, id uuid.UUID, msg string, campos map[string]string, devolver error, recusada bool) error {
	gravar, cancel := context.WithTimeout(context.WithoutCancel(sistema(ctx, tenant)), 15*time.Second)
	defer cancel()
	raw, _ := json.Marshal(campos)
	if campos == nil {
		raw = []byte("{}")
	}
	err := s.db.Tx(gravar, func(tx pgx.Tx) error {
		if _, err := tx.Exec(gravar, `UPDATE mkt_publicacoes SET estado = 'falhou', erro = $2, erros = $3, postado_em = CASE WHEN $4 THEN NULL ELSE postado_em END, updated_at = now() WHERE id = $1`, id, texto.Limitar(msg, 500), raw, recusada); err != nil {
			return err
		}
		if devolver != nil {
			return nil // o job falha e registra na atividade
		}
		return s.registrar(gravar, tx, j.Conta.ID, "publicar_falhou", "erro", "Publicação recusada pelo canal: "+texto.Limitar(msg, 300), map[string]any{"publicacao": id})
	})
	if err != nil {
		return err
	}
	return devolver
}

// executarPublicacao faz o trabalho do job: fotos, reconciliação, criação e espelho do anúncio.
func (s *Service) executarPublicacao(ctx context.Context, tenant uuid.UUID, j job, l linhaPub) error {
	pub, _, err := s.publicador(j.Conta.Canal)
	if err != nil {
		return &conector.ErrRegra{Codigo: "canal", Msg: "Este canal não permite publicar anúncios."}
	}
	if l.ExtID != "" { // o anúncio já foi criado: só falta ligar ao produto
		return s.espelharPublicado(ctx, tenant, j, l, conector.Anuncio{ExtID: l.ExtID}, true)
	}
	// valores de agora, pelas mesmas regras da sincronização
	var val valoresPub
	var prod produtoPub
	err = s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		var err error
		if prod, err = lerProdutoPub(ctx, tx, l.ItemID); err != nil {
			return err
		}
		val, err = valoresPublicacao(ctx, tx, j.Conta, l.ItemID, l.Pedido)
		return err
	})
	if err != nil {
		if ae, ok := apperr.As(err); ok {
			return &conector.ErrValidacao{Msg: ae.Msg, Campos: []conector.ErroCampo{{Campo: "", Msg: ae.Msg}}}
		}
		return err
	}
	if len(val.Campos) > 0 {
		v := &conector.ErrValidacao{}
		for k, m := range val.Campos {
			v.Campos = append(v.Campos, conector.ErroCampo{Campo: k, Msg: m})
		}
		return v
	}
	// fotos (só as que ainda não subiram)
	ids := []string{}
	porID := map[uuid.UUID]fotoArquivo{}
	for _, f := range prod.Fotos {
		porID[f.ID] = f
	}
	for _, fid := range l.Pedido.FotoIDs {
		f, ok := porID[fid]
		if !ok {
			return &conector.ErrValidacao{Campos: []conector.ErroCampo{{Campo: "fotos", Msg: "Uma das fotos escolhidas foi excluída do produto. Escolha as fotos novamente."}}}
		}
		if id, ok := l.Fotos[fid.String()]; ok {
			ids = append(ids, id)
			continue
		}
		if s.arquivos == nil {
			return &conector.ErrRegra{Codigo: "arquivos", Msg: "O armazenamento de fotos não está disponível."}
		}
		bytes, err := s.arquivos.Get(ctx, f.Chave)
		if err != nil {
			return &conector.ErrValidacao{Campos: []conector.ErroCampo{{Campo: "fotos", Msg: "Não foi possível ler a foto " + f.Nome + " do produto."}}}
		}
		var up conector.FotoCanal
		err = s.chamarCanal(ctx, tenant, j.Conta, func(c context.Context, _ conector.Conector, cr conector.Credencial) (e error) {
			up, e = pub.EnviarFoto(c, cr, conector.FotoEnvio{Nome: f.Nome, Tipo: f.Mime, Bytes: bytes})
			return
		})
		if err != nil {
			return err
		}
		l.Fotos[fid.String()] = up.ID
		ids = append(ids, up.ID)
		fj, _ := json.Marshal(l.Fotos)
		if err := s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE mkt_publicacoes SET fotos_canal = $2, updated_at = now() WHERE id = $1`, l.ID, fj)
			return err
		}); err != nil {
			return err
		}
	}
	// reconciliação: se uma tentativa anterior chegou a pedir a criação, o anúncio pode já existir no canal
	if l.Postado != nil {
		var achados []conector.Anuncio
		err = s.chamarCanal(ctx, tenant, j.Conta, func(c context.Context, _ conector.Conector, cr conector.Credencial) (e error) {
			achados, e = pub.BuscarPorSKU(c, cr, marcadorDe(l.ID))
			return
		})
		if err != nil {
			return err
		}
		if a, ok := s.anuncioNaoEspelhado(ctx, tenant, j.Conta.ID, l, achados); ok {
			return s.espelharPublicado(ctx, tenant, j, l, a, false)
		}
	}
	atrs := make([]conector.ValorAtributo, 0, len(l.Pedido.Atributos))
	for _, a := range l.Pedido.Atributos {
		atrs = append(atrs, conector.ValorAtributo{ID: a.ID, ValorID: a.ValorID, Valor: a.Valor, Unidade: a.Unidade})
	}
	novo := conector.NovoAnuncio{Marcador: marcadorDe(l.ID), Titulo: l.Titulo, Descricao: l.Pedido.Descricao, CategoriaID: l.Categ, Condicao: l.Pedido.Condicao, TipoAnuncio: l.Pedido.TipoAnuncio,
		Preco: val.Preco, Qtd: val.Qtd, SKU: l.Pedido.SKU, Fotos: ids, Atributos: atrs,
		Frete: conector.Frete{Modo: l.Pedido.Frete.Modo, RetiradaLocal: l.Pedido.Frete.RetiradaLocal, FreteGratis: l.Pedido.Frete.FreteGratis}}
	// o marco da tentativa vai ao banco ANTES da chamada: se a resposta se perder, a próxima rodada procura o anúncio
	if err := s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE mkt_publicacoes SET postado_em = now(), updated_at = now() WHERE id = $1`, l.ID)
		return err
	}); err != nil {
		return err
	}
	var criado conector.Anuncio
	err = s.chamarCanal(ctx, tenant, j.Conta, func(c context.Context, _ conector.Conector, cr conector.Credencial) (e error) {
		criado, e = pub.Publicar(c, cr, novo)
		return
	})
	if err != nil {
		return err
	}
	return s.espelharPublicado(ctx, tenant, j, l, criado, false)
}

// marcadorDe é a marca única da publicação, gravada no anúncio ao criá-lo.
func marcadorDe(id uuid.UUID) string { return conector.PrefixoMarcador + id.String() }

// anuncioNaoEspelhado escolhe, entre os anúncios que o canal devolveu para a marca desta publicação, o que carrega exatamente essa
// marca e ainda não é de outra publicação (uma sincronização pode já tê-lo importado: a marca prova que é nosso): é o anúncio criado por uma tentativa cuja resposta se
// perdeu. Anúncio feito à mão, mesmo com o mesmo SKU e título, não tem a marca e nunca é adotado.
func (s *Service) anuncioNaoEspelhado(ctx context.Context, tenant, conta uuid.UUID, l linhaPub, achados []conector.Anuncio) (conector.Anuncio, bool) {
	marca := marcadorDe(l.ID)
	for _, a := range achados {
		if a.Marcador != marca || a.Estado == "encerrado" {
			continue
		}
		var usado bool
		err := s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM mkt_publicacoes WHERE conta_id = $1 AND ext_id = $2 AND id <> $3)`,
				conta, a.ExtID, l.ID).Scan(&usado)
		})
		if err == nil && !usado {
			return a, true
		}
	}
	return conector.Anuncio{}, false
}

// espelharPublicado grava o anúncio criado no canal: guarda o id na publicação, espelha o anúncio, liga ao produto (vínculo
// manual) e deixa o estoque e o preço como o canal já está. Daí em diante é um anúncio comum, sincronizado como os outros.
func (s *Service) espelharPublicado(ctx context.Context, tenant uuid.UUID, j job, l linhaPub, a conector.Anuncio, jaCriado bool) error {
	if jaCriado || a.Titulo == "" { // completa pelo canal (ex.: nova rodada depois de gravar só o id)
		var lidos []conector.Anuncio
		err := s.chamarCanal(ctx, tenant, j.Conta, func(c context.Context, cn conector.Conector, cr conector.Credencial) (e error) {
			lidos, e = cn.ObterAnuncios(c, cr, []string{a.ExtID})
			return
		})
		if err != nil {
			return err
		}
		if len(lidos) == 0 {
			return &conector.ErrRegra{Codigo: "anuncio", Msg: "O anúncio criado não foi encontrado no canal."}
		}
		a = lidos[0]
	}
	return s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE mkt_publicacoes SET ext_id = $2, permalink = $3, updated_at = now() WHERE id = $1`, l.ID, a.ExtID, permalinkSeguro(a.Permalink)); err != nil {
			return err
		}
		if err := s.gravarAnuncio(ctx, tx, j.Conta.ID, a); err != nil {
			return err
		}
		var anuncio uuid.UUID
		if err := tx.QueryRow(ctx, `UPDATE mkt_anuncios SET item_id = $3, vinculo = 'ok', vinculo_origem = 'manual', vinculo_motivo = '', qtd_enviada = $4
			WHERE conta_id = $1 AND ext_id = $2 RETURNING id`, j.Conta.ID, a.ExtID, l.ItemID, a.Qtd).Scan(&anuncio); err != nil {
			return err
		}
		cfg, _, err := lerConfig(ctx, tx, j.Conta.ID)
		if err != nil {
			return err
		}
		if _, err := s.avaliarPreco(ctx, tx, anuncio, cfg); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE mkt_publicacoes SET estado = 'publicada', anuncio_id = $2, erro = '', erros = '{}', updated_at = now() WHERE id = $1`, l.ID, anuncio); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "canal_publicacao", l.ID, "publicada", map[string]any{"ext_id": a.ExtID, "item_id": l.ItemID}); err != nil {
			return err
		}
		return s.registrar(ctx, tx, j.Conta.ID, "publicar", "info", "Anúncio "+a.ExtID+" publicado no canal.", map[string]any{"publicacao": l.ID, "anuncio": a.ExtID})
	})
}

// numeroAtributo lê o número digitado de um atributo do canal por num.Texto («1.234,56» ou «12.5»; DUP-121) e o devolve com
// ponto decimal e as casas digitadas («10,50» → «10.50»), como o canal espera. Fora do formato, ok=false e o texto só troca a
// vírgula por ponto (o campo já volta com erro).
func numeroAtributo(v string) (string, bool) {
	d, ok := num.Texto(v)
	if !ok {
		return strings.ReplaceAll(v, ",", "."), false
	}
	return d.StringFixed(-min(d.Exponent(), 0)), true
}
