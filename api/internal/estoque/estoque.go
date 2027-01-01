// Package estoque implementa o módulo Estoque: movimentações, ajustes, transferências entre lojas,
// compras (produtos e serviços) com situações, cotações respondidas pelo fornecedor por link,
// centros de custo, modelos de e-mail e configurações. HTTP e MCP usam este mesmo service.
package estoque

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/numeracao"
	"nitrous/api/internal/platform/acesso/consumo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/linkpublico"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/platform/texto"
)

type Service struct {
	db     *db.DB
	st     storage.Storage
	mail   mail.Sender
	appURL string
	cofre  *segredo.Cofre
	links  *linkpublico.Motor // LINK-01: link da cotação do fornecedor
	// ClasseABC é a Curva ABC de produtos do Relatórios (a contagem cíclica, EST-01, usa a mesma classificação); o app.go a liga.
	ClasseABC  ClassificadorABC
	classesABC sync.Map // loja (uuid) -> classesEm: a Curva ABC pesa, então a contagem cíclica a guarda por alguns minutos
	// OE-32: refaz as reservas dos documentos da loja quando a opção liga ou desliga
	reavaliarReservas func(ctx context.Context, tx pgx.Tx, loja uuid.UUID) error
	// COM-01: nil = o envio do pedido de compra por WhatsApp está desligado (padrão); ver ComMensageria
	mensagens *mensageria.Service
	// COM-01: envios do pedido por usuário (evita disparar e-mail em massa pelo pedido de compra)
	limiteEnvio *limite.Limitador
	// Gerente confere o código que libera o excesso do teto mensal de compras (PERM-12); nil = sem liberação presencial.
	Gerente consumo.Gerente
}

// ComLinks liga o motor dos links públicos (LINK-01).
func (s *Service) ComLinks(m *linkpublico.Motor) { s.links = m }

func NewService(d *db.DB, st storage.Storage, m mail.Sender, appURL string, cofre *segredo.Cofre) *Service {
	return &Service{db: d, st: st, mail: m, cofre: cofre, appURL: strings.TrimRight(appURL, "/"), limiteEnvio: limite.NovoLimitador(30, time.Hour)}
}

// ---------- Números ----------

// Leitura de números e datas: o mesmo código de Vendas (pacote num).
func dec(f apperr.Fields, campo, s string) decimal.Decimal { return num.Dec(f, campo, s) }
func s2(d decimal.Decimal) string                          { return num.S2(d) }
func data(f apperr.Fields, campo, s string, obrigatoria bool) *time.Time {
	return num.Data(f, campo, s, obrigatoria)
}
func dstr(t *time.Time) string { return num.DStr(t) }

// lojaDe devolve a loja informada (se existir na empresa) ou a loja atual do usuário.
func lojaDe(ctx context.Context, tx pgx.Tx, s string) (uuid.UUID, error) {
	f := apperr.Fields{}
	id, ok := db.IDFiltro(f, "loja_id", s, db.TodasAsLojas) // id ilegível não vira «a loja atual»
	if err := f.Err(); err != nil {
		return uuid.Nil, err
	}
	if ok {
		if err := perms.RequireLoja(ctx, tx, id); err != nil {
			return uuid.Nil, err
		}
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM lojas WHERE id = $1)`, id).Scan(&ok); err != nil {
			return uuid.Nil, err
		}
		if !ok {
			return uuid.Nil, apperr.Invalid(map[string]string{"loja_id": "Loja não encontrada."})
		}
		return id, nil
	}
	return authctx.Atual(ctx).LojaID, nil
}

// Entidades que só o estoque confere (DUP-67: as consultas moram no catálogo de platform/db).
var (
	situacoesCompra = db.RegistrarEntidade("estoque.situacoes_compra", "situacoes_compra", "")
)

// entidades traduz o tipo que os chamadores passam para o catálogo de db.ConferirIds.
var entidades = db.Tipos{
	"lojas": db.Lojas, "fornecedores": db.Fornecedores, "transportadoras": db.Transportadoras, "centros_custo": db.CentrosCusto,
	"situacoes": situacoesCompra, "produtos": db.ItensProduto, "itens": db.Itens, "clientes": db.Clientes, "usuarios": db.Usuarios,
	"pedidos": db.Pedidos, "motivos_perda_estoque": db.MotivosPerdaEstoque,
}

// confere verifica (com RLS ativo) se todos os ids existem na empresa atual.
func confere(ctx context.Context, tx pgx.Tx, f apperr.Fields, campo, tipo string, ids ...uuid.UUID) error {
	return entidades.Conferir(ctx, tx, f, campo, tipo, db.MsgRegistroInexistente, ids...)
}

// infoItem traz o que as telas de estoque precisam de cada item.
type infoItem struct {
	nome, unidade, tipo string
	codigo              string
	custo               decimal.Decimal
	fator, peso         decimal.Decimal // fator da embalagem de compra e peso (líquido, ou bruto na falta dele); peso zero = sem peso
}

func carregarItens(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]infoItem, error) {
	rows, err := tx.Query(ctx, `SELECT i.id, i.nome, coalesce(u.sigla,''), i.tipo, i.custo + i.despesas_acessorias + i.outras_despesas, i.fator_compra, coalesce(i.peso_liquido, i.peso_bruto, 0), coalesce(i.codigo, '')
		FROM itens i LEFT JOIN unidades u ON u.id = i.unidade_id WHERE i.id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]infoItem{}
	for rows.Next() {
		var id uuid.UUID
		var it infoItem
		if err := rows.Scan(&id, &it.nome, &it.unidade, &it.tipo, &it.custo, &it.fator, &it.peso, &it.codigo); err != nil {
			return nil, err
		}
		out[id] = it
	}
	return out, rows.Err()
}

// carregarItensLoja é o carregarItens com o custo vigente na loja (OE-21: o da própria loja ou, sem ele, o do cadastro).
func carregarItensLoja(ctx context.Context, tx pgx.Tx, loja uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]infoItem, error) {
	out, err := carregarItens(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	custos, err := movimento.CustosLoja(ctx, tx, loja, ids)
	if err != nil {
		return nil, err
	}
	for id, c := range custos {
		if it, ok := out[id]; ok {
			it.custo = c
			out[id] = it
		}
	}
	return out, nil
}

// Período padrão das listas: mês atual. "de"/"ate" vazios com todo=true = sem limite.
type Periodo struct {
	De  string `query:"de" doc:"Data inicial (AAAA-MM-DD)"`
	Ate string `query:"ate" doc:"Data final (AAAA-MM-DD)"`
}

// limites devolve o primeiro dia e o dia seguinte ao último como datas civis (meia-noite UTC, como as colunas date). Contra
// coluna timestamptz compare com «$n::date»: o banco começa o dia no horário de Brasília (fuso da sessão, platform/db). Passar
// o time.Time como timestamptz cortaria o dia às 21h. Data ilegível é 422: antes era descartada e a lista vinha sem o período.
func (p Periodo) limites() (*time.Time, *time.Time, error) {
	f := apperr.Fields{}
	de, ate := data(f, "de", p.De, false), data(f, "ate", p.Ate, false)
	if ate != nil {
		t := ate.AddDate(0, 0, 1)
		ate = &t
	}
	return de, ate, f.Err()
}

// Pagina com período: além dos itens, diz quando foi o último registro (para "Ver outubro de 2026").
type Pagina[T any] struct {
	Items    []T        `json:"items"`
	Total    int        `json:"total"`
	Page     int        `json:"page"`
	PerPage  int        `json:"per_page"`
	UltimoEm *time.Time `json:"ultimo_em" doc:"Data do registro mais recente da loja, com os mesmos filtros e sem o período"`
}

// origemVisivel é o documento que o movimento mostra: sem permissão de ver custos, o da venda não vai na resposta.
func origemVisivel(origem string, id *uuid.UUID, podeVerCustos bool) **uuid.UUID {
	if !podeVerCustos && id != nil {
		switch origem {
		case "venda", "estorno_venda", "devolucao":
			return nil
		}
	}
	return &id
}

func (s *Service) paginar(ctx context.Context, page, per int) (int, int) {
	j := s.db.Janela(ctx, page, per, 500)
	return j.Page, j.Per
}

// ---------- Configurações ----------

// ConfigEstoqueBase reúne os campos comuns à resposta (Config) e ao corpo do PUT (ConfigEstoqueEntrada).
type ConfigEstoqueBase struct {
	AtualizadoEm             *time.Time `json:"atualizado_em,omitempty" readOnly:"true" jsonschema:"data da última alteração (só leitura; ignorada ao gravar)"`
	CustoCompra              string     `json:"custo_compra" enum:"nao_atualizar,ultimo,medio" doc:"Como a compra atualiza o custo do produto. Valores: nao_atualizar, ultimo (custo da última compra), medio (custo médio)"`
	EstoqueNegativo          bool       `json:"estoque_negativo" doc:"Permite saídas que deixam o saldo negativo"`
	ControleLote             bool       `json:"controle_lote" jsonschema:"true ativa o controle de lote e validade no estoque"`
	SelecaoLoteVendas        string     `json:"selecao_lote_vendas" enum:"primeiro_vencer,manual" jsonschema:"Como a venda escolhe o lote. Valores: primeiro_vencer, manual"`
	Localizacao              bool       `json:"localizacao" jsonschema:"true ativa a localização (prateleira) dos produtos"`
	AvisoCotacao             string     `json:"aviso_cotacao" enum:"sistema_email,sistema,nao" jsonschema:"Como avisar o fornecedor da cotação. Valores: sistema_email, sistema, nao"`
	TextoCompras             string     `json:"texto_compras" jsonschema:"texto padrão impresso nas compras"`
	TextoCotacoes            string     `json:"texto_cotacoes" jsonschema:"texto padrão enviado nas cotações"`
	DocColunas               []string   `json:"doc_colunas" maxItems:"100" doc:"numero_item, codigo, unidade, imagem, descricao, ncm, valor_unitario, subtotal"`
	XMLFrete                 bool       `json:"xml_frete" jsonschema:"true leva o frete do XML da NF-e para a compra"`
	XMLDesconto              bool       `json:"xml_desconto" jsonschema:"true leva o desconto do XML da NF-e para a compra"`
	XMLImpostos              bool       `json:"xml_impostos" jsonschema:"true leva os impostos do XML da NF-e para a compra"`
	XMLOutras                bool       `json:"xml_outras" jsonschema:"true leva as outras despesas do XML da NF-e para a compra"`
	XMLVincular              string     `json:"xml_vincular" enum:"nome,ean,codigo_fornecedor" jsonschema:"Como vincular o produto do XML ao cadastro. Valores: nome, ean, codigo_fornecedor. Para vincular pelo código do produto, veja xml_vincular_codigo"`
	ConferenciaCegaLojas     []string   `json:"conferencia_cega_lojas,omitempty" maxItems:"200" required:"false" doc:"YT-10: lojas que conferem o recebimento da compra às cegas (o usuário informa o que contou, sem ver o pedido). Vazio: nenhuma"`
	ToleranciaRecebimentoPct string     `json:"tolerancia_recebimento_pct,omitempty" required:"false" doc:"REC-02: quanto a mais do pedido a loja aceita receber, em % da quantidade da linha (0 a 100). Vazio ou 0: não excede o pedido, como sempre" jsonschema:"REC-02: quanto a mais do pedido a loja aceita receber, em % da quantidade da linha (0 a 100). Vazio ou 0: não excede o pedido, como sempre"`
	ConferenciaNotaPor       string     `json:"conferencia_nota_por,omitempty" required:"false" enum:"pedida,recebida," doc:"COM-03: a nota importada por XML é conferida pela quantidade pedida (padrão) ou pela já recebida" jsonschema:"COM-03: a nota importada por XML é conferida pela quantidade pedida (padrão) ou pela já recebida"`
	ReservaLojas             []string   `json:"reserva_lojas,omitempty" maxItems:"200" required:"false" doc:"OE-32: lojas que reservam estoque (orçamento aprovado e venda sem baixa reservam o saldo; Disponível = saldo − reservas). Vazio: nenhuma, nada muda"`
	CompraRatear             string     `json:"compra_ratear,omitempty" required:"false" enum:"nao,valor,peso," doc:"OE-02: rateia o frete e os impostos somados ao total da compra entre os produtos (por valor ou por peso) e usa o resultado como custo de entrada no estoque. Valores: nao (padrão), valor, peso"`
	// Campo à parte de propósito: numa volta de versão, a imagem anterior lê xml_vincular = codigo_fornecedor e ignora este, em vez
	// de tratar um valor desconhecido de xml_vincular como «por nome».
	XMLVincularCodigo string `json:"xml_vincular_codigo,omitempty" required:"false" enum:"codigo,codigo_nome," jsonschema:"Só vale com xml_vincular = codigo_fornecedor (com outro valor é excluído): depois do código registrado para o fornecedor, procura pelo código do produto (codigo) ou por código e nome, os dois iguais (codigo_nome). Na dúvida o item fica sem vínculo. Vazio: só o código registrado para o fornecedor"`
}

// Config é a resposta: transferencia_transito sempre vem preenchido.
type Config struct {
	ConfigEstoqueBase
	TransferenciaTransito bool `json:"transferencia_transito" doc:"EST-02: a transferência entre lojas passa a ter dois passos (saída imediata, «em trânsito»; entrada no recebimento da loja de destino). Padrão: desativado, a transferência é instantânea" jsonschema:"EST-02: a transferência entre lojas passa a ter dois passos (saída imediata, «em trânsito»; entrada no recebimento da loja de destino). Padrão: desativado, a transferência é instantânea"`
}

// ConfigEstoqueEntrada é o corpo do PUT (API-02): transferencia_transito é opcional; ausente, mantém o valor gravado.
// Um cliente com o corpo anterior ao EST-02 (API, MCP, aba antiga) continua gravando sem receber 422.
type ConfigEstoqueEntrada struct {
	ConfigEstoqueBase
	TransferenciaTransito *bool `json:"transferencia_transito,omitempty" required:"false" doc:"EST-02: a transferência entre lojas passa a ter dois passos. Ausente: mantém o valor atual"`
}

// cegaNaLoja diz se a loja confere o recebimento às cegas (YT-10).
func (c Config) cegaNaLoja(loja uuid.UUID) bool {
	for _, l := range c.ConferenciaCegaLojas {
		if l == loja.String() {
			return true
		}
	}
	return false
}

// toleranciaPct é a tolerância de recebimento (REC-02) em %; valor ilegível conta como zero (nunca afrouxa por engano).
func (c Config) toleranciaPct() decimal.Decimal {
	d, err := decimal.NewFromString(strings.TrimSpace(c.ToleranciaRecebimentoPct))
	if err != nil || !d.IsPositive() {
		return decimal.Zero
	}
	return d
}

// conferenciaNota é a política da conferência em três vias (COM-03); qualquer outro valor conta como «pedida».
func (c Config) conferenciaNota() string {
	if c.ConferenciaNotaPor == PoliticaNotaRecebida {
		return PoliticaNotaRecebida
	}
	return PoliticaNotaPedida
}

func configPadrao() Config {
	return Config{ConfigEstoqueBase: ConfigEstoqueBase{CustoCompra: "nao_atualizar", EstoqueNegativo: true, SelecaoLoteVendas: "primeiro_vencer",
		CompraRatear: "nao", AvisoCotacao: "sistema_email", DocColunas: []string{"numero_item", "unidade", "valor_unitario", "subtotal"}, XMLVincular: "nome"}}
}

// LerConfig é a lerConfig para quem, fora do pacote, decide um fluxo de estoque dentro de uma transação.
func LerConfig(ctx context.Context, tx pgx.Tx) (Config, error) { return lerConfig(ctx, tx) }

// lerConfig é a leitura dos fluxos de dinheiro (compra, recebimento, transferência…): config ilegível no banco falha a operação.
func lerConfig(ctx context.Context, tx pgx.Tx) (Config, error) { return lerConfigCom(ctx, tx, true) }

// lerConfigCom: com estrita falsa (a tela de configuração), config ilegível vai para o log e a tela abre com o padrão, para a
// pessoa poder salvar de novo.
func lerConfigCom(ctx context.Context, tx pgx.Tx, estrita bool) (Config, error) {
	c := configPadrao()
	var raw []byte
	var atual time.Time
	err := tx.QueryRow(ctx, `SELECT coalesce((SELECT config FROM estoque_config), '{}'::jsonb),
		coalesce((SELECT updated_at FROM estoque_config), 'epoch')`).Scan(&raw, &atual)
	if err != nil {
		return c, err
	}
	if err := db.LerConfigJSON(ctx, raw, &c, configPadrao, "estoque_config.config", estrita); err != nil {
		return c, err
	}
	c.AtualizadoEm = &atual
	if c.DocColunas == nil {
		c.DocColunas = []string{}
	}
	return c, nil
}

func (s *Service) ObterConfig(ctx context.Context) (Config, error) {
	if err := perms.Require(ctx, "estoque.auxiliares.ver"); err != nil {
		return Config{}, err
	}
	var c Config
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) { c, err = lerConfigCom(ctx, tx, false); return })
	return c, err
}

func (s *Service) SalvarConfig(ctx context.Context, in ConfigEstoqueEntrada, versao *time.Time) (Config, error) {
	if err := perms.Require(ctx, "estoque.auxiliares.editar"); err != nil {
		return Config{}, err
	}
	f := apperr.Fields{}
	ok := texto.CabeLista(f, "doc_colunas", len(in.DocColunas), texto.MaxColunas, "A lista de colunas")
	ok = texto.CabeLista(f, "conferencia_cega_lojas", len(in.ConferenciaCegaLojas), texto.MaxLojas, "A lista de lojas da conferência") && ok
	if ok = texto.CabeLista(f, "reserva_lojas", len(in.ReservaLojas), texto.MaxLojas, "A lista de lojas da reserva") && ok; !ok {
		return Config{}, f.Err()
	}
	c := Config{ConfigEstoqueBase: in.ConfigEstoqueBase}
	validas := map[string]bool{"numero_item": true, "codigo": true, "unidade": true, "imagem": true, "descricao": true, "ncm": true, "valor_unitario": true, "subtotal": true}
	cols := []string{}
	for _, x := range c.DocColunas {
		if validas[x] {
			cols = append(cols, x)
		}
	}
	c.DocColunas = cols
	if c.CompraRatear == "" {
		c.CompraRatear = "nao"
	}
	if c.XMLVincular != "codigo_fornecedor" {
		c.XMLVincularCodigo = ""
	}
	// REC-02: a tolerância é um percentual de 0 a 100 (acima disso o teto de segurança do banco, o dobro do pedido, recusaria)
	campos := apperr.Fields{}
	tol := num.Dec(campos, "tolerancia_recebimento_pct", c.ToleranciaRecebimentoPct)
	if len(campos) == 0 && (tol.IsNegative() || tol.GreaterThan(decimal.NewFromInt(100))) {
		campos.Add("tolerancia_recebimento_pct", "Informe um percentual de 0 a 100.")
	}
	if err := campos.Err(); err != nil {
		return Config{}, err
	}
	if c.ConferenciaNotaPor != PoliticaNotaRecebida {
		c.ConferenciaNotaPor = ""
	}
	c.ToleranciaRecebimentoPct = ""
	if tol.IsPositive() {
		c.ToleranciaRecebimentoPct = tol.String()
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		retrato, err := audit.Retratar(ctx, tx, `SELECT config FROM estoque_config`)
		if err != nil {
			return err
		}
		defer func() {
			if err == nil && retrato.Mudou(ctx, &err) {
				err = audit.Log(ctx, tx, "estoque_config", authctx.Atual(ctx).TenantID, "alterada", nil)
			}
		}()
		// YT-10 e OE-32: listas de lojas só com lojas da empresa (a RLS esconde as de fora), sem repetir
		if c.ConferenciaCegaLojas, err = lojasDaEmpresa(ctx, tx, "conferencia_cega_lojas", c.ConferenciaCegaLojas); err != nil {
			return err
		}
		if c.ReservaLojas, err = lojasDaEmpresa(ctx, tx, "reserva_lojas", c.ReservaLojas); err != nil {
			return err
		}
		if err := edicao.TravarColecao(ctx, tx, "estoque_config"); err != nil {
			return err
		}
		if err := edicao.ConferirLinha(ctx, tx, versao, "Configuração", `SELECT coalesce((SELECT updated_at FROM estoque_config), 'epoch')`); err != nil {
			return err
		}
		antes, err := lerConfig(ctx, tx)
		if err != nil {
			return err
		}
		// API-02: transferencia_transito ausente no corpo mantém o valor gravado (desligado, se nunca gravado)
		if in.TransferenciaTransito != nil {
			c.TransferenciaTransito = *in.TransferenciaTransito
		} else {
			c.TransferenciaTransito = antes.TransferenciaTransito
		}
		c.AtualizadoEm = nil
		raw, _ := json.Marshal(c)
		if err := tx.QueryRow(ctx, `INSERT INTO estoque_config (tenant_id, config, updated_at) VALUES (app_tenant(), $1, clock_timestamp())
			ON CONFLICT (tenant_id) DO UPDATE SET config = EXCLUDED.config,
			updated_at = greatest(clock_timestamp(), estoque_config.updated_at + interval '1 microsecond')
			RETURNING updated_at`, raw).Scan(&c.AtualizadoEm); err != nil {
			return err
		}
		// OE-32: loja que liga ou desliga a reserva tem os documentos reavaliados na mesma transação
		if s.reavaliarReservas != nil {
			for _, l := range diferenca(antes.ReservaLojas, c.ReservaLojas) {
				id, _ := uuid.Parse(l)
				if err := s.reavaliarReservas(ctx, tx, id); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return c, err
}

// lojasDaEmpresa confere uma lista de lojas: só as da empresa, sem repetir.
func lojasDaEmpresa(ctx context.Context, tx pgx.Tx, campo string, ls []string) ([]string, error) {
	lojas, ids, vistas := []string{}, []uuid.UUID{}, map[string]bool{}
	for _, l := range ls {
		id, err := uuid.Parse(l)
		if err != nil {
			return nil, apperr.Invalid(map[string]string{campo: "Loja inválida."})
		}
		if !vistas[id.String()] {
			vistas[id.String()] = true
			lojas = append(lojas, id.String())
			ids = append(ids, id)
		}
	}
	// DUP-67b: antes comparava id::text com o texto canônico de uuid.Parse; comparar o uuid é o mesmo (e usa o índice)
	todas, err := db.ExistemTodos(ctx, tx, db.Lojas, ids)
	if err != nil {
		return nil, err
	}
	if !todas {
		return nil, apperr.Invalid(map[string]string{campo: "Escolha só lojas da empresa."})
	}
	return lojas, nil
}

// diferenca devolve as lojas que estão só em uma das duas listas (ligou ou desligou).
func diferenca(a, b []string) []string {
	out := []string{}
	for _, x := range a {
		if !slices.Contains(b, x) {
			out = append(out, x)
		}
	}
	for _, x := range b {
		if !slices.Contains(a, x) {
			out = append(out, x)
		}
	}
	return out
}

// ComReservas liga a reavaliação das reservas (OE-32): quem conhece os documentos (Vendas) é passado de fora, sem o Estoque importar Vendas.
func (s *Service) ComReservas(f func(ctx context.Context, tx pgx.Tx, loja uuid.UUID) error) *Service {
	s.reavaliarReservas = f
	return s
}

// ---------- Numeração por loja ----------

type Numeracao struct {
	edicao.Precondicao
	AtualizadoEm   time.Time `json:"atualizado_em,omitempty" required:"false" readOnly:"true"`
	Cotacoes       int64     `json:"cotacoes" minimum:"0"`
	Compras        int64     `json:"compras" minimum:"0"`
	Ajustes        int64     `json:"ajustes" minimum:"0"`
	Transferencias int64     `json:"transferencias" minimum:"0"`
}

func proximoNumero(ctx context.Context, tx pgx.Tx, entidade string, loja uuid.UUID) (int64, error) {
	return numeracao.Proximo(ctx, tx, numeracao.Tipo(entidade), loja)
}

var tiposNumeracao = []numeracao.Tipo{numeracao.Cotacao, numeracao.Compra, numeracao.Ajuste, numeracao.Transferencia}

func (s *Service) ObterNumeracao(ctx context.Context) (Numeracao, error) {
	if err := perms.Require(ctx, "estoque.auxiliares.ver"); err != nil {
		return Numeracao{}, err
	}
	loja := authctx.Atual(ctx).LojaID
	var n Numeracao
	err := s.db.LeituraConsistente(ctx, func(tx pgx.Tx) error {
		if err := numeracao.VersaoEdicao(ctx, tx, loja, tiposNumeracao, &n.AtualizadoEm); err != nil {
			return err
		}
		for ent, dst := range map[string]*int64{"cotacao": &n.Cotacoes, "compra": &n.Compras, "ajuste": &n.Ajustes, "transferencia": &n.Transferencias} {
			v, err := numeracao.Ultimo(ctx, tx, numeracao.Tipo(ent), loja)
			if err != nil {
				return err
			}
			*dst = v
		}
		return nil
	})
	return n, err
}

func (s *Service) SalvarNumeracao(ctx context.Context, n Numeracao) (Numeracao, error) {
	if err := perms.Require(ctx, "estoque.auxiliares.editar"); err != nil {
		return Numeracao{}, err
	}
	loja := authctx.Atual(ctx).LojaID
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := numeracao.ConferirEdicao(ctx, tx, loja, tiposNumeracao, nil, n.Versao, &n.AtualizadoEm); err != nil {
			return err
		}
		n.Versao = nil
		f := apperr.Fields{}
		for _, t := range numeracao.Ordenados([]numeracao.Tipo{numeracao.Cotacao, numeracao.Compra, numeracao.Ajuste, numeracao.Transferencia}) { // mesma ordem da tela de numerações (evita impasse)
			ent := string(t)
			v := map[string]int64{"cotacao": n.Cotacoes, "compra": n.Compras, "ajuste": n.Ajustes, "transferencia": n.Transferencias}[ent]
			msg, err := numeracao.Definir(ctx, tx, numeracao.Tipo(ent), loja, v)
			if err != nil {
				return err
			}
			if msg != "" {
				f.Add(map[string]string{"cotacao": "cotacoes", "compra": "compras", "ajuste": "ajustes", "transferencia": "transferencias"}[ent], msg)
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		return numeracao.VersaoEdicao(ctx, tx, loja, tiposNumeracao, &n.AtualizadoEm)
	})
	return n, err
}

// ---------- Movimentações de um produto ----------

type Movimento struct {
	ID         uuid.UUID   `json:"id"`
	LojaID     uuid.UUID   `json:"loja_id"`
	ItemID     uuid.UUID   `json:"item_id"`
	ItemNome   string      `json:"item_nome"`
	Tipo       string      `json:"tipo" enum:"entrada,saida"`
	Quantidade string      `json:"quantidade"`
	SaldoApos  string      `json:"saldo_apos"`
	CustoUnit  string      `json:"custo_unit,omitempty" doc:"Só com relatorios.custos.ver" sensivel:"custo"`
	CustoTotal string      `json:"custo_total,omitempty" doc:"Só com relatorios.custos.ver" sensivel:"custo"`
	Origem     string      `json:"origem"`
	OrigemID   **uuid.UUID `json:"origem_id,omitempty" nullable:"true" format:"uuid" doc:"Para venda, estorno de venda e devolução, só com relatorios.custos.ver"`
	OrigemNum  *int64      `json:"origem_numero"`
	Entidade   string      `json:"entidade" doc:"Quem fez ou a contraparte"`
	Descricao  string      `json:"descricao"`
	CriadoEm   time.Time   `json:"criado_em"`
}

type MovimentosLoja struct {
	LojaID   uuid.UUID   `json:"loja_id"`
	LojaNome string      `json:"loja_nome"`
	Saldo    string      `json:"saldo"`
	Itens    []Movimento `json:"itens"`
}

type Totais struct {
	Quantidade string `json:"quantidade"`
	Valor      string `json:"valor,omitempty" doc:"Só com relatorios.custos.ver"`
}

type Movimentacoes struct {
	ItemID   uuid.UUID        `json:"item_id"`
	ItemNome string           `json:"item_nome"`
	Lojas    []MovimentosLoja `json:"lojas"`
	Entradas Totais           `json:"entradas"`
	Saidas   Totais           `json:"saidas"`
}

// MovimentacoesItem lista as entradas e saídas do produto (e das variações dele) no período, por loja.
func (s *Service) MovimentacoesItem(ctx context.Context, itemID uuid.UUID, lojaID string, p Periodo) (Movimentacoes, error) {
	if err := perms.Require(ctx, "estoque.movimentacoes.ver"); err != nil {
		return Movimentacoes{}, err
	}
	podeVerCustos := perms.PodeVerCustos(ctx)
	de, ate, err := p.limites()
	if err != nil {
		return Movimentacoes{}, err
	}
	f := apperr.Fields{}
	lojaPedida, temLoja := db.IDFiltro(f, "loja_id", lojaID, db.TodasAsLojas)
	if err := f.Err(); err != nil {
		return Movimentacoes{}, err
	}
	out := Movimentacoes{ItemID: itemID, Lojas: []MovimentosLoja{}}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var loja *uuid.UUID
		if temLoja {
			if err := perms.RequireLoja(ctx, tx, lojaPedida); err != nil {
				return err
			}
			loja = &lojaPedida
		}
		nome, achou, err := db.NomeDe(ctx, tx, "itens", itemID)
		if err != nil {
			return err
		}
		if !achou {
			return apperr.NotFound("Produto")
		}
		out.ItemNome = nome
		restrito, _, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT m.id, m.loja_id, m.item_id, i.nome, m.tipo, m.quantidade, m.saldo_apos, m.custo_unit, m.origem, m.origem_id, m.origem_numero,
				coalesce(m.entidade, m.ator_nome, ''), coalesce(m.descricao,''), m.created_at, l.nome
			FROM estoque_movimentos m JOIN itens i ON i.id = m.item_id JOIN lojas l ON l.id = m.loja_id
			WHERE (m.item_id = $1 OR i.pai_id = $1) AND ($2::uuid IS NULL OR m.loja_id = $2) AND ($5::uuid[] IS NULL OR m.loja_id = ANY($5))
			  AND ($3::date IS NULL OR m.created_at >= $3::date) AND ($4::date IS NULL OR m.created_at < $4::date)
			ORDER BY l.nome, m.created_at, m.id`, itemID, loja, de, ate, restrito)
		if err != nil {
			return err
		}
		defer rows.Close()
		ent, entV, sai, saiV := decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero
		idx := map[uuid.UUID]int{}
		for rows.Next() {
			var m Movimento
			var q, saldo, custo decimal.Decimal
			var lojaNome string
			var origemID *uuid.UUID
			if err := rows.Scan(&m.ID, &m.LojaID, &m.ItemID, &m.ItemNome, &m.Tipo, &q, &saldo, &custo, &m.Origem, &origemID, &m.OrigemNum, &m.Entidade, &m.Descricao, &m.CriadoEm, &lojaNome); err != nil {
				return err
			}
			// Ponteiro externo nil omite o campo; o interno nil serializa a origem ausente como null.
			m.OrigemID = origemVisivel(m.Origem, origemID, podeVerCustos)
			m.Quantidade, m.SaldoApos = q.String(), saldo.String()
			var valor decimal.Decimal
			if podeVerCustos {
				valor = q.Mul(custo)
				m.CustoUnit, m.CustoTotal = s2(custo), s2(valor)
			}
			if m.Tipo == "entrada" {
				ent, entV = ent.Add(q), entV.Add(valor)
			} else {
				sai, saiV = sai.Add(q), saiV.Add(valor)
			}
			i, ok := idx[m.LojaID]
			if !ok {
				i = len(out.Lojas)
				idx[m.LojaID] = i
				out.Lojas = append(out.Lojas, MovimentosLoja{LojaID: m.LojaID, LojaNome: lojaNome, Itens: []Movimento{}})
			}
			out.Lojas[i].Itens = append(out.Lojas[i].Itens, m)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for i := range out.Lojas {
			var saldo decimal.Decimal
			if err := tx.QueryRow(ctx, `SELECT coalesce(sum(il.atual),0) FROM item_lojas il JOIN itens x ON x.id = il.item_id
				WHERE (x.id = $1 OR x.pai_id = $1) AND il.loja_id = $2`, itemID, out.Lojas[i].LojaID).Scan(&saldo); err != nil {
				return err
			}
			out.Lojas[i].Saldo = saldo.String()
		}
		out.Entradas.Quantidade, out.Saidas.Quantidade = ent.String(), sai.String()
		if podeVerCustos {
			out.Entradas.Valor, out.Saidas.Valor = s2(entV), s2(saiV)
		}
		return nil
	})
	return out, err
}
