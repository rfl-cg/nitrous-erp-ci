// Package itens implementa o módulo Itens: produtos e serviços, preços por tabela, estoque por loja,
// variações (grade), composição, fornecedores, dados fiscais, fotos e opções auxiliares.
// As regras ficam aqui e são usadas pela API HTTP e pelo MCP.
package itens

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/estoque/reserva"
	"nitrous/api/internal/fechamento"
	"nitrous/api/internal/platform/acesso"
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
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/platform/texto"
)

type Service struct {
	db *db.DB
	st storage.Storage
}

func NewService(d *db.DB, st storage.Storage) *Service { return &Service{db: d, st: st} }

type Tipo string

const (
	Produto Tipo = "produto"
	Servico Tipo = "servico"
)

func (t Tipo) perm(acao string) string {
	if t == Servico {
		return "itens.servicos." + acao
	}
	return "itens.produtos." + acao
}

// PermGerarCodigo é a permissão alternativa («a|b|c|d») de gerar um código de item: quem cria ou edita produto ou serviço.
// Fica num lugar só: o service confere e a ferramenta MCP usa a mesma para recusar o pedido de aprovação de quem não pode.
func PermGerarCodigo() string {
	return strings.Join([]string{Produto.perm("criar"), Produto.perm("editar"), Servico.perm("criar"), Servico.perm("editar")}, "|")
}

func (t Tipo) nome() string {
	if t == Servico {
		return "Serviço"
	}
	return "Produto"
}

// ---------- Tipos ----------

type RegraFiscal struct {
	GrupoTributacao   string `json:"grupo_tributacao" jsonschema:"grupo de tributação aplicado ao produto"`
	CFOPInterno       string `json:"cfop_interno,omitempty" required:"false" jsonschema:"CFOP para operações dentro do estado, ex.: 5102"`
	CFOPInterestadual string `json:"cfop_interestadual,omitempty" required:"false" jsonschema:"CFOP para operações entre estados, ex.: 6102"`
	Natureza          string `json:"natureza,omitempty" required:"false" doc:"Natureza de operação (quando segmentado)"`
}

// ConferirRegras exige o grupo de tributação em cada regra; é a mesma conferência do produto, do grupo de produtos e da regra por
// NCM. `campo` é o nome da lista na resposta de erro.
func ConferirRegras(f apperr.Fields, campo string, regras []RegraFiscal) {
	for i, r := range regras {
		if strings.TrimSpace(r.GrupoTributacao) == "" {
			f.Add(fmt.Sprintf("%s[%d].grupo_tributacao", campo, i), "Informe o grupo de tributação.")
		}
	}
}

type FiscalServico struct {
	Atividade          string `json:"atividade,omitempty" required:"false" jsonschema:"atividade do serviço"`
	CodigoServico      string `json:"codigo_servico,omitempty" required:"false" doc:"Item da lista LC 116"`
	CodigoTributacao   string `json:"codigo_tributacao,omitempty" required:"false" jsonschema:"código de tributação municipal do serviço"`
	NBS                string `json:"nbs,omitempty" required:"false" jsonschema:"código NBS do serviço"`
	CNAE               string `json:"cnae,omitempty" required:"false" jsonschema:"código CNAE da atividade"`
	DescricaoAtividade string `json:"descricao_atividade,omitempty" required:"false" jsonschema:"descrição da atividade"`
	ISS                string `json:"iss,omitempty" required:"false" jsonschema:"alíquota do ISS em %, texto decimal (vírgula também é aceita)"`
	COFINS             string `json:"cofins,omitempty" required:"false" jsonschema:"alíquota do COFINS em %, texto decimal (vírgula também é aceita)"`
	PIS                string `json:"pis,omitempty" required:"false" jsonschema:"alíquota do PIS em %, texto decimal (vírgula também é aceita)"`
	CSLL               string `json:"csll,omitempty" required:"false" jsonschema:"alíquota da CSLL em %, texto decimal (vírgula também é aceita)"`
	IR                 string `json:"ir,omitempty" required:"false" jsonschema:"alíquota do IR em %, texto decimal (vírgula também é aceita)"`
	INSS               string `json:"inss,omitempty" required:"false" jsonschema:"alíquota do INSS em %, texto decimal (vírgula também é aceita)"`
	DescontarImpostos  bool   `json:"descontar_impostos,omitempty" required:"false" jsonschema:"true desconta os impostos retidos do valor a receber"`
	DescontarDeducoes  bool   `json:"descontar_deducoes,omitempty" required:"false" jsonschema:"true desconta as deduções do valor a receber"`
}

type PrecoInput struct {
	TabelaID uuid.UUID `json:"tabela_id" jsonschema:"id (uuid) da tabela de preços"`
	LucroPct *string   `json:"lucro_pct,omitempty" required:"false" doc:"Margem em % sobre o custo final"`
	Valor    *string   `json:"valor,omitempty" required:"false" doc:"Preço de venda (tem prioridade sobre a margem)"`
}

type Preco struct {
	TabelaID      uuid.UUID `json:"tabela_id"`
	TabelaNome    string    `json:"tabela_nome"`
	LucroSugerido string    `json:"lucro_sugerido,omitempty"`
	ValorSugerido string    `json:"valor_sugerido,omitempty"`
	LucroPct      string    `json:"lucro_pct,omitempty"`
	Valor         string    `json:"valor"`
	Padrao        bool      `json:"padrao"`
}

type EstoqueLoja struct {
	LojaID   uuid.UUID `json:"loja_id" jsonschema:"id (uuid) da loja"`
	LojaNome string    `json:"loja_nome,omitempty" required:"false" readOnly:"true" jsonschema:"nome da loja (somente leitura; ignorado ao salvar)"`
	Minimo   string    `json:"minimo,omitempty" required:"false" jsonschema:"estoque mínimo da loja, texto decimal (vírgula também é aceita; até 4 casas)"`
	Maximo   string    `json:"maximo,omitempty" required:"false" jsonschema:"estoque máximo da loja, texto decimal (vírgula também é aceita; até 4 casas)"`
	Atual    string    `json:"atual,omitempty" required:"false" jsonschema:"saldo atual da loja (somente leitura; altere-o pelo ajuste de estoque)"`
	// OE-32: só leitura; vem na ficha (saldo − reservas da loja)
	Disponivel string `json:"disponivel,omitempty" required:"false" readOnly:"true" doc:"Saldo − reservas (OE-32)" jsonschema:"saldo menos as reservas da loja (somente leitura; OE-32)"`
}

type FornecedorItem struct {
	FornecedorID       uuid.UUID `json:"fornecedor_id" jsonschema:"id (uuid) do fornecedor"`
	Nome               string    `json:"nome,omitempty" required:"false" readOnly:"true" jsonschema:"nome do fornecedor (somente leitura; ignorado ao salvar)"`
	Telefone           string    `json:"telefone,omitempty" required:"false" readOnly:"true" jsonschema:"telefone do fornecedor (somente leitura; ignorado ao salvar)" sensivel:"contato"`
	CodigoNoFornecedor string    `json:"codigo_no_fornecedor,omitempty" required:"false" jsonschema:"código do produto no cadastro do fornecedor"`
	PrazoDias          *int      `json:"prazo_dias,omitempty" required:"false" nullable:"true" minimum:"0" maximum:"365" doc:"Prazo de entrega deste fornecedor, em dias. Ausente = mantém o cadastrado; null = remove"`
	QtdMinima          *string   `json:"qtd_minima,omitempty" required:"false" nullable:"true" doc:"Quantidade mínima de pedido ao fornecedor, em unidades de estoque. Ausente ou vazio: não altera; null = limpa"`
	Preco              *string   `json:"preco,omitempty" required:"false" nullable:"true" doc:"Preço por unidade de estoque neste fornecedor. Ausente ou vazio: não altera; null = limpa"`

	limpar map[string]bool `db:"-"` // campos que vieram null no JSON: limpam o valor cadastrado (ausente mantém)
}

// UnmarshalJSON guarda quais dos campos opcionais vieram null: ausente mantém o cadastrado, null limpa.
func (f *FornecedorItem) UnmarshalJSON(b []byte) error {
	type simples FornecedorItem
	var s simples
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	var bruto map[string]json.RawMessage
	if err := json.Unmarshal(b, &bruto); err != nil {
		return err
	}
	*f = FornecedorItem(s)
	f.limpar = nil
	for _, campo := range []string{"prazo_dias", "qtd_minima", "preco"} {
		if v, ok := bruto[campo]; ok && strings.TrimSpace(string(v)) == "null" {
			if f.limpar == nil {
				f.limpar = map[string]bool{}
			}
			f.limpar[campo] = true
		}
	}
	return nil
}

type Componente struct {
	ItemID     uuid.UUID `json:"item_id" jsonschema:"id (uuid) do produto que entra como componente"`
	Nome       string    `json:"nome,omitempty" required:"false" readOnly:"true" jsonschema:"nome do componente (somente leitura; ignorado ao salvar)"`
	Quantidade string    `json:"quantidade" jsonschema:"quantidade do componente em cada unidade, texto decimal (vírgula também é aceita; até 4 casas)"`
	// fora do SELECT posicional: preenchida depois, numa consulta só
	FotoID *uuid.UUID `json:"foto_id,omitempty" db:"-" required:"false" readOnly:"true" jsonschema:"foto principal do componente (só leitura; ignorada ao gravar)"`
}

type Variacao struct {
	ID           uuid.UUID     `json:"id,omitempty" required:"false" jsonschema:"id (uuid) da variação já cadastrada (omita para criar uma nova)"`
	Variacao     string        `json:"variacao" maxLength:"60" doc:"Ex.: Coco · 500 ml"`
	Codigo       string        `json:"codigo,omitempty" required:"false" jsonschema:"código interno da variação"`
	CodigoBarras string        `json:"codigo_barras,omitempty" required:"false" maxLength:"60" jsonschema:"código de barras (EAN) da variação"`
	Valor        *string       `json:"valor,omitempty" required:"false" doc:"Preço na tabela padrão (vazio: igual ao produto)"`
	Estoque      []EstoqueLoja `json:"estoque,omitempty" maxItems:"200" required:"false" jsonschema:"estoque mínimo e máximo da variação, por loja"`
	FotoID       *uuid.UUID    `json:"foto_id,omitempty" db:"-" required:"false" readOnly:"true" jsonschema:"foto principal da variação (só leitura; ignorada ao gravar)"`
	// sem foto própria, `foto_id` traz a do produto: só esta lista diz o que é da variação (e o que dá para excluir nela)
	FotosProprias []Foto `json:"fotos_proprias,omitempty" maxItems:"200" db:"-" required:"false" readOnly:"true" jsonschema:"fotos da própria variação, a primeira é a principal (só leitura; ignoradas ao gravar)"`
	PrecoNaLoja   string `json:"preco_na_loja,omitempty" db:"-" required:"false" readOnly:"true" jsonschema:"preço na loja atual, quando ela tem tabela própria com preço para a variação (só leitura; ignorado ao gravar)"`
}

// ControleLoteProduto é como o produto trata lote e validade (OE-26). Opcional por produto: sem controle, o produto é como sempre foi.
type ControleLoteProduto struct {
	Ativo               bool   `json:"ativo" doc:"Cada entrada passa a exigir lote e validade; a saída seleciona o lote"`
	AlertaDias          int    `json:"alerta_dias" minimum:"0" maximum:"3650" doc:"Avisar quantos dias antes de vencer (aparece em Estoque › Lotes)"`
	Saida               string `json:"saida" enum:"fefo,fifo" doc:"fefo: vence primeiro, sai primeiro; fifo: o primeiro recebido é o primeiro a sair"`
	Vencido             string `json:"vencido" enum:"bloquear,avisar" doc:"Ação ao vender lote vencido: bloquear a venda ou apenas avisar"`
	ValidadeObrigatoria bool   `json:"validade_obrigatoria" doc:"Sem validade, a entrada não é salva"`
}

type ItemEdicao struct {
	ItemInput
	edicao.Precondicao
}

type ItemInput struct {
	Nome               string               `json:"nome" maxLength:"150" jsonschema:"nome do produto ou serviço"`
	ControleLote       *ControleLoteProduto `json:"controle_lote,omitzero" required:"false" doc:"OE-26: lote e validade do produto. Omitido mantém o atual; apenas produto sem variações" jsonschema:"lote e validade do produto. Omitido mantém o atual; apenas produto sem variações"`
	AvisoVenda         *string              `json:"aviso_venda,omitzero" required:"false" maxLength:"300" doc:"OE-05: aviso exibido ao adicionar este item a um orçamento ou venda (apenas informa, não bloqueia). Omitido mantém o atual; vazio remove" jsonschema:"aviso exibido ao adicionar este item a um orçamento ou venda (apenas informa, não bloqueia). Omitido mantém o atual; vazio remove"`
	GarantiaMeses      *int                 `json:"garantia_meses,omitzero" required:"false" minimum:"0" maximum:"120" doc:"GAR-01: garantia dada ao cliente, em meses. Omitido mantém o atual; 0 remove (sem garantia)"`
	GarantiaFornecedor *int                 `json:"garantia_fornecedor_meses,omitzero" required:"false" minimum:"0" maximum:"120" doc:"GAR-01: garantia do fornecedor, em meses (apenas informativa). Omitido mantém o atual; 0 remove"`
	Localizacao        *string              `json:"localizacao,omitzero" required:"false" maxLength:"60" doc:"Localização no estoque (prateleira, corredor). Exibido apenas com a chave «Localização de estoque» ativada. Omitido mantém o atual; vazio remove" jsonschema:"localização do produto no estoque (prateleira, corredor). Omitido mantém o atual; vazio remove"`
	Codigo             string               `json:"codigo,omitempty" required:"false" doc:"Código interno (vazio: gerado)"`
	CodigoBarras       string               `json:"codigo_barras,omitempty" required:"false" maxLength:"60" jsonschema:"código de barras (EAN/GTIN); vazio: SEM GTIN"`
	GrupoID            *uuid.UUID           `json:"grupo_id,omitempty" required:"false" jsonschema:"grupo de produtos (categoria) do item"`
	UnidadeID          *uuid.UUID           `json:"unidade_id,omitempty" required:"false" jsonschema:"id (uuid) da unidade de venda"`
	UnidadeCompraID    *uuid.UUID           `json:"unidade_compra_id,omitempty" required:"false" jsonschema:"id (uuid) da unidade de compra"`
	FatorCompra        string               `json:"fator_compra,omitempty" required:"false" doc:"Quantas unidades de venda tem 1 unidade de compra"`
	Ativo              *bool                `json:"ativo,omitempty" required:"false" jsonschema:"true: cadastro ativo; false: inativo"`
	MovimentaEstoque   *bool                `json:"movimenta_estoque,omitempty" required:"false" jsonschema:"true: o item movimenta o estoque"`
	EmiteNota          *bool                `json:"emite_nota,omitempty" required:"false" jsonschema:"true: o item é incluído na nota fiscal"`
	VendidoSeparado    *bool                `json:"vendido_separado,omitempty" required:"false" jsonschema:"true: pode ser vendido separado, fora do kit"`
	PossuiVariacoes    bool                 `json:"possui_variacoes,omitempty" required:"false" jsonschema:"true: o produto tem variações (grade)"`
	EstoqueProprioKit  bool                 `json:"estoque_proprio_kit,omitempty" required:"false" jsonschema:"true: o kit tem estoque próprio, além dos componentes"`
	PossuiComposicao   bool                 `json:"possui_composicao,omitempty" required:"false" jsonschema:"true: o item é composto de outros (kit)"`
	ComissaoPct        string               `json:"comissao_pct,omitempty" required:"false" jsonschema:"comissão em percentual, texto decimal, ex.: 5.00" sensivel:"comissao"`
	Custo              string               `json:"custo,omitempty" required:"false" jsonschema:"custo unitário em reais, texto decimal, ex.: 12.50 (vírgula também é aceita; até 4 casas)" sensivel:"custo"`
	DespesasAcessorias string               `json:"despesas_acessorias,omitempty" required:"false" jsonschema:"despesas acessórias em reais, texto decimal, ex.: 0.00 (vírgula também é aceita; no máximo 2 casas)"`
	OutrasDespesas     string               `json:"outras_despesas,omitempty" required:"false" jsonschema:"outras despesas em reais, texto decimal, ex.: 0.00 (vírgula também é aceita; no máximo 2 casas)"`
	ValorVenda         string               `json:"valor_venda,omitempty" required:"false" doc:"Só serviços" jsonschema:"Apenas serviços. Valor de venda em reais, texto decimal (vírgula também é aceita; no máximo 2 casas)"`
	PesoBruto          string               `json:"peso_bruto,omitempty" required:"false" jsonschema:"peso bruto em kg, texto decimal com até 3 casas, ex.: 1.250"`
	PesoLiquido        string               `json:"peso_liquido,omitempty" required:"false" jsonschema:"peso líquido em kg, texto decimal com até 3 casas, ex.: 1.250"`
	Largura            string               `json:"largura,omitempty" required:"false" jsonschema:"largura em cm, texto decimal com até 3 casas, ex.: 10.000"`
	Altura             string               `json:"altura,omitempty" required:"false" jsonschema:"altura em cm, texto decimal com até 3 casas, ex.: 10.000"`
	Comprimento        string               `json:"comprimento,omitempty" required:"false" jsonschema:"comprimento em cm, texto decimal com até 3 casas, ex.: 10.000"`
	Descricao          string               `json:"descricao,omitempty" required:"false" maxLength:"2000" jsonschema:"descrição do produto ou serviço"`
	NCM                string               `json:"ncm,omitempty" required:"false" jsonschema:"NCM de 8 dígitos"`
	CEST               string               `json:"cest,omitempty" required:"false" jsonschema:"CEST de 7 dígitos, quando houver"`
	Origem             *int                 `json:"origem,omitempty" required:"false" minimum:"0" maximum:"8" jsonschema:"origem da mercadoria, código de 0 a 8 (como na NF-e)"`
	CodBeneficio       string               `json:"cod_beneficio,omitempty" required:"false" jsonschema:"código de benefício fiscal, quando houver"`
	FCI                string               `json:"fci,omitempty" required:"false" jsonschema:"número da FCI (Ficha de Conteúdo de Importação), quando houver"`
	ProdutoEspecifico  string               `json:"produto_especifico,omitempty" required:"false" enum:"nao,medicamento,veiculo,arma,combustivel," jsonschema:"Produto com regra fiscal específica. Valores: nao, medicamento, veiculo, arma, combustivel"`
	RegrasFiscais      []RegraFiscal        `json:"regras_fiscais,omitempty" maxItems:"200" required:"false" jsonschema:"regras fiscais por UF, como no cadastro"`
	FiscalServico      *FiscalServico       `json:"fiscal_servico,omitempty" required:"false" jsonschema:"dados fiscais do serviço (para serviço)"`
	CamposExtras       map[string]any       `json:"campos_extras,omitempty" required:"false" jsonschema:"campos extras do item (chave e valor)" doc:"Campos extras (id do campo → valor). Em campo numérico, número JSON vale o que é; texto é lido em pt-BR: «1.000» é mil e «1,5» um e meio"`
	Precos             []PrecoInput         `json:"precos,omitempty" maxItems:"200" required:"false" jsonschema:"preço em cada tabela da loja, por id da tabela"`
	Lojas              []EstoqueLoja        `json:"lojas,omitempty" maxItems:"200" required:"false" doc:"Lojas em que o item está disponível (e estoque de cada uma)"`
	Fornecedores       []FornecedorItem     `json:"fornecedores,omitempty" maxItems:"200" required:"false" jsonschema:"fornecedores do item, com o código de cada um"`
	Componentes        []Componente         `json:"componentes,omitempty" maxItems:"200" required:"false" jsonschema:"componentes do kit, com a quantidade de cada um"`
	Variacoes          []Variacao           `json:"variacoes,omitempty" maxItems:"1000" required:"false" jsonschema:"variações (grade) do produto"`
	versao             *time.Time
}

type Item struct {
	AvisoVenda         string              `json:"aviso_venda" doc:"OE-05: aviso exibido ao adicionar o item a um orçamento ou venda"`
	GarantiaMeses      *int                `json:"garantia_meses" doc:"GAR-01: garantia dada ao cliente, em meses (vazio: sem garantia)"`
	GarantiaFornecedor *int                `json:"garantia_fornecedor_meses" doc:"GAR-01: garantia do fornecedor, em meses (apenas informativa)"`
	ControleLote       ControleLoteProduto `json:"controle_lote" doc:"OE-26: lote e validade do produto"`
	Localizacao        string              `json:"localizacao" doc:"Localização no estoque (prateleira, corredor) gravada no cadastro"`
	ID                 uuid.UUID           `json:"id"`
	Tipo               Tipo                `json:"tipo"`
	Nome               string              `json:"nome"`
	Codigo             string              `json:"codigo"`
	CodigoBarras       string              `json:"codigo_barras"`
	GrupoID            *uuid.UUID          `json:"grupo_id"`
	GrupoNome          string              `json:"grupo_nome"`
	UnidadeID          *uuid.UUID          `json:"unidade_id"`
	UnidadeSigla       string              `json:"unidade_sigla"`
	UnidadeCompraID    *uuid.UUID          `json:"unidade_compra_id"`
	UnidadeCompraSigla string              `json:"unidade_compra_sigla"`
	FatorCompra        string              `json:"fator_compra"`
	Ativo              bool                `json:"ativo"`
	MovimentaEstoque   bool                `json:"movimenta_estoque"`
	EmiteNota          bool                `json:"emite_nota"`
	VendidoSeparado    bool                `json:"vendido_separado"`
	PossuiVariacoes    bool                `json:"possui_variacoes"`
	EstoqueProprioKit  bool                `json:"estoque_proprio_kit" `
	PossuiComposicao   bool                `json:"possui_composicao"`
	ComissaoPct        string              `json:"comissao_pct" sensivel:"comissao"`
	Custo              string              `json:"custo,omitempty" sensivel:"custo"`
	DespesasAcessorias string              `json:"despesas_acessorias,omitempty"`
	OutrasDespesas     string              `json:"outras_despesas,omitempty"`
	CustoFinal         string              `json:"custo_final,omitempty" sensivel:"custo"`
	CustoMedio         *string             `json:"custo_medio,omitempty" sensivel:"custo"`
	ValorVenda         string              `json:"valor_venda"`
	PesoBruto          string              `json:"peso_bruto"`
	PesoLiquido        string              `json:"peso_liquido"`
	Largura            string              `json:"largura"`
	Altura             string              `json:"altura"`
	Comprimento        string              `json:"comprimento"`
	Descricao          string              `json:"descricao"`
	NCM                string              `json:"ncm"`
	CEST               string              `json:"cest"`
	Origem             *int                `json:"origem"`
	CodBeneficio       string              `json:"cod_beneficio"`
	FCI                string              `json:"fci"`
	ProdutoEspecifico  string              `json:"produto_especifico"`
	RegrasFiscais      []RegraFiscal       `json:"regras_fiscais"`
	FiscalServico      FiscalServico       `json:"fiscal_servico"`
	CamposExtras       map[string]any      `json:"campos_extras"`
	Precos             []Preco             `json:"precos"`
	PrecoNaLoja        string              `json:"preco_na_loja,omitempty" required:"false" doc:"Preço do item na loja atual, quando ela tem tabela própria com preço para ele; «precos» continua sendo o das tabelas"`
	PrecoLojaNome      string              `json:"preco_loja_nome,omitempty" required:"false" doc:"Nome da loja atual, quando ela tem tabela de preço própria"`
	Lojas              []EstoqueLoja       `json:"lojas"`
	EstoqueTotal       string              `json:"estoque_total"`
	Fornecedores       []FornecedorItem    `json:"fornecedores"`
	Componentes        []Componente        `json:"componentes"`
	Variacoes          []Variacao          `json:"variacoes"`
	Fotos              []Foto              `json:"fotos"`
	CriadoPor          string              `json:"criado_por"`
	CriadoEm           time.Time           `json:"criado_em"`
	AtualizadoEm       time.Time           `json:"atualizado_em"`
	CamposOcultos      []string            `json:"campos_ocultos,omitempty" required:"false" doc:"PERM-17: classes de campo que não vieram para você"`
	CamposRevelaveis   []string            `json:"campos_revelaveis,omitempty" required:"false" doc:"PERM-17: classes que vieram mascaradas e podem ser mostradas em POST /acesso/revelar"`
	Avisos             []string            `json:"avisos,omitempty" required:"false" doc:"Avisos do salvamento que não o impedem (ex.: regra fiscal nova com grupo de tributação não cadastrado)"`
}

type Foto struct {
	ID    uuid.UUID `json:"id" jsonschema:"id (uuid) da foto"`
	Nome  string    `json:"nome" readOnly:"true" jsonschema:"nome do arquivo da foto (só leitura)"`
	Ordem int       `json:"ordem" jsonschema:"posição da foto; a menor é a principal"`
}

type ItemVariacaoResumo struct {
	ID           uuid.UUID  `json:"id"`
	Variacao     string     `json:"variacao"`
	Codigo       string     `json:"codigo"`
	CodigoBarras string     `json:"codigo_barras"`
	ValorVenda   string     `json:"valor_venda"`
	Estoque      string     `json:"estoque"`
	Minimo       string     `json:"minimo"`
	FotoID       *uuid.UUID `json:"foto_id,omitempty" required:"false"`
}

type ItemResumo struct {
	ID              uuid.UUID            `json:"id"`
	Tipo            Tipo                 `json:"tipo"`
	Codigo          string               `json:"codigo"`
	CodigoBarras    string               `json:"codigo_barras"`
	Nome            string               `json:"nome"`
	GrupoID         *uuid.UUID           `json:"grupo_id,omitempty" required:"false"`
	GrupoNome       string               `json:"grupo_nome"`
	UnidadeSigla    string               `json:"unidade_sigla"`
	Ativo           bool                 `json:"ativo"`
	PossuiVariacoes bool                 `json:"possui_variacoes"`
	CustoFinal      string               `json:"custo_final,omitempty" sensivel:"custo"`
	ValorVenda      string               `json:"valor_venda"`
	Precos          map[string]string    `json:"precos" doc:"tabela_id → preço"`
	Estoque         string               `json:"estoque" doc:"Saldo na loja filtrada"`
	Reservado       string               `json:"reservado,omitempty" required:"false" doc:"OE-32: reservado por orçamento aprovado e venda sem baixa. Exibido apenas quando alguma loja da empresa reserva estoque"`
	Disponivel      string               `json:"disponivel,omitempty" required:"false" doc:"OE-32: Disponível = saldo − reservado. Exibido apenas quando alguma loja da empresa reserva estoque"`
	Minimo          string               `json:"minimo"`
	Maximo          string               `json:"maximo"`
	FotoID          *uuid.UUID           `json:"foto_id"`
	Variacoes       []ItemVariacaoResumo `json:"variacoes,omitempty" required:"false" doc:"CEL-09A: variações do produto (preenchido quando com_variacoes=true)"`
	CriadoEm        time.Time            `json:"criado_em"`
	Localizacao     string               `json:"localizacao,omitempty" required:"false" doc:"Localização no estoque. Retornado apenas com a chave «Localização de estoque» ativada"`
}

// ---------- Números ----------

// decPtr lê um número opcional por num.Dec: vazio vira nil (coluna NULL).
func decPtr(f apperr.Fields, campo, s string) *decimal.Decimal {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	d := num.Dec(f, campo, s)
	return &d
}

// EAN13 calcula o dígito verificador de um código de 12 dígitos.
func EAN13(base12 string) string {
	sum := 0
	for i, r := range base12 {
		n := int(r - '0')
		if i%2 == 1 {
			n *= 3
		}
		sum += n
	}
	return base12 + fmt.Sprint((10-sum%10)%10)
}

func ValidEAN13(c string) bool {
	return br.DigitosExatos(c, 13) && EAN13(c[:12]) == c
}

// GerarCodigo devolve um código sequencial no formato EAN-13 de uso interno (prefixo 2).
// tipo "interno" usa o prefixo 20 e "barras" usa 21.
// Consome um número da sequência da empresa, então exige criar ou editar produto ou serviço (SEG-47); o código serve aos dois tipos.
func (s *Service) GerarCodigo(ctx context.Context, tipo string) (string, error) {
	if err := perms.Require(ctx, PermGerarCodigo()); err != nil {
		return "", err
	}
	var out string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = gerar(ctx, tx, tipo)
		return err
	})
	return out, err
}

func gerar(ctx context.Context, tx pgx.Tx, tipo string) (string, error) {
	prefixo, contador := "20", "item_codigo"
	if tipo == "barras" {
		prefixo, contador = "21", "item_barras"
	}
	for i := 0; i < 20; i++ {
		n, err := db.NextCodigo(ctx, tx, contador)
		if err != nil {
			return "", err
		}
		c := EAN13(prefixo + fmt.Sprintf("%010d", n))
		var existe bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM itens WHERE (codigo = $1 OR codigo_barras = $1) AND deleted_at IS NULL) OR EXISTS(SELECT 1 FROM item_embalagens WHERE codigo_barras = $1)`, c).Scan(&existe); err != nil {
			return "", err
		}
		if !existe {
			return c, nil
		}
	}
	return "", apperr.Conflict("Não foi possível gerar um código livre.")
}

// ---------- Validação e gravação ----------

type normalizado struct {
	in                              ItemInput
	custo, desp, outras, custoFinal decimal.Decimal
	fator                           decimal.Decimal
	comissao, valorVenda            *decimal.Decimal
	pesoB, pesoL, larg, alt, comp   *decimal.Decimal
	soInformado                     bool // alteração por quem não vê o custo: não se calcula preço sobre ele
}

func (s *Service) validar(ctx context.Context, tx pgx.Tx, tipo Tipo, in *ItemInput, id uuid.UUID) (normalizado, error) {
	f := apperr.Fields{}
	n := normalizado{}
	// SEG-37: cada lista passa do teto antes de qualquer laço, consulta ou conta sobre ela
	ok := texto.CabeLista(f, "variacoes", len(in.Variacoes), texto.MaxVariacoes, "A lista de variações")
	ok = texto.CabeLista(f, "precos", len(in.Precos), texto.MaxLinhasFilho, "A lista de preços") && ok
	ok = texto.CabeLista(f, "componentes", len(in.Componentes), texto.MaxLinhasFilho, "A lista de componentes") && ok
	ok = texto.CabeLista(f, "fornecedores", len(in.Fornecedores), texto.MaxLinhasFilho, "A lista de fornecedores") && ok
	ok = texto.CabeLista(f, "regras_fiscais", len(in.RegrasFiscais), texto.MaxLinhasFilho, "A lista de regras fiscais") && ok
	ok = texto.CabeLista(f, "lojas", len(in.Lojas), texto.MaxLojas, "A lista de lojas") && ok
	for i, v := range in.Variacoes {
		ok = texto.CabeLista(f, fmt.Sprintf("variacoes[%d].estoque", i), len(v.Estoque), texto.MaxLojas, "A lista de lojas da variação") && ok
	}
	if !ok {
		return n, f.Err()
	}
	precisao, err := num.LerPrecisao(ctx, tx)
	if err != nil {
		return n, err
	}
	in.Nome = strings.TrimSpace(in.Nome)
	if in.Nome == "" {
		f.Add("nome", "Informe o nome.")
	}
	texto.Cabe(f, "nome", in.Nome, texto.MaxNome, "O nome")
	texto.Cabe(f, "descricao", in.Descricao, texto.MaxDescricaoItem, "A descrição")
	if in.Localizacao != nil {
		texto.Cabe(f, "localizacao", strings.TrimSpace(*in.Localizacao), 60, "A localização")
	}
	in.Codigo = strings.TrimSpace(in.Codigo)
	in.CodigoBarras = strings.TrimSpace(in.CodigoBarras)
	texto.Cabe(f, "codigo_barras", in.CodigoBarras, texto.MaxCodigoBarras, "O código de barras")
	if in.CodigoBarras != "" && strings.EqualFold(in.CodigoBarras, "SEM GTIN") {
		in.CodigoBarras = ""
	}
	if br.DigitosExatos(in.CodigoBarras, 13) && !ValidEAN13(in.CodigoBarras) {
		f.Add("codigo_barras", "Código de barras EAN-13 inválido (dígito verificador não confere).")
	}
	n.custo = precisao.Unitario(f, "custo", in.Custo)
	n.desp = num.Dec(f, "despesas_acessorias", in.DespesasAcessorias)
	n.outras = num.Dec(f, "outras_despesas", in.OutrasDespesas)
	if n.custo.IsNegative() {
		f.Add("custo", "O custo não pode ser negativo.")
	}
	n.custoFinal = n.custo.Add(n.desp).Add(n.outras)
	n.fator = decimal.NewFromInt(1)
	if strings.TrimSpace(in.FatorCompra) != "" {
		n.fator = num.Dec(f, "fator_compra", in.FatorCompra)
		if !n.fator.IsPositive() {
			f.Add("fator_compra", "Use um número maior que zero.")
		}
	}
	n.comissao = decPtr(f, "comissao_pct", in.ComissaoPct)
	if n.comissao != nil && (n.comissao.IsNegative() || n.comissao.GreaterThan(decimal.NewFromInt(100))) {
		f.Add("comissao_pct", "Use um percentual entre 0 e 100.")
	}
	if strings.TrimSpace(in.ValorVenda) != "" {
		valor := precisao.Unitario(f, "valor_venda", in.ValorVenda)
		n.valorVenda = &valor
	}
	n.pesoB, n.pesoL = decPtr(f, "peso_bruto", in.PesoBruto), decPtr(f, "peso_liquido", in.PesoLiquido)
	n.larg, n.alt, n.comp = decPtr(f, "largura", in.Largura), decPtr(f, "altura", in.Altura), decPtr(f, "comprimento", in.Comprimento)
	in.NCM, in.CEST = validarNCMCEST(f, in.NCM, in.CEST)
	if in.ProdutoEspecifico == "" {
		in.ProdutoEspecifico = "nao"
	}
	ConferirRegras(f, "regras_fiscais", in.RegrasFiscais)
	if tipo == Servico {
		in.PossuiVariacoes, in.PossuiComposicao, in.Componentes, in.Variacoes = false, false, nil, nil
		v := false
		in.MovimentaEstoque = &v
	}
	if !in.PossuiComposicao {
		in.Componentes = nil
	}
	for i, c := range in.Componentes {
		q := num.Dec(f, fmt.Sprintf("componentes[%d].quantidade", i), c.Quantidade)
		if !q.IsPositive() {
			f.Add(fmt.Sprintf("componentes[%d].quantidade", i), "Use uma quantidade maior que zero.")
		}
		if c.ItemID == id && id != uuid.Nil {
			f.Add(fmt.Sprintf("componentes[%d].item_id", i), "O produto não pode compor a si mesmo.")
		}
	}
	for i, fo := range in.Fornecedores { // OE-12: preço e quantidade mínima do fornecedor, quando informados
		for campo, v := range map[string]*string{"qtd_minima": fo.QtdMinima, "preco": fo.Preco} {
			if d := decPtr(f, fmt.Sprintf("fornecedores[%d].%s", i, campo), num.Str(v)); d != nil && d.IsNegative() {
				f.Add(fmt.Sprintf("fornecedores[%d].%s", i, campo), "Não pode ser negativo.")
			}
		}
	}
	if in.PossuiComposicao && len(in.Componentes) == 0 {
		f.Add("componentes", "Adicione pelo menos um item na composição.")
	}
	if in.PossuiVariacoes && len(in.Variacoes) == 0 {
		f.Add("variacoes", "Gere pelo menos uma variação.")
	}
	vistos := map[string]bool{}
	for i, v := range in.Variacoes {
		if strings.TrimSpace(v.Variacao) == "" {
			f.Add(fmt.Sprintf("variacoes[%d].variacao", i), "Informe a variação.")
		}
		texto.Cabe(f, fmt.Sprintf("variacoes[%d].variacao", i), v.Variacao, texto.MaxRotulo, "A variação")
		texto.Cabe(f, fmt.Sprintf("variacoes[%d].codigo_barras", i), strings.TrimSpace(v.CodigoBarras), texto.MaxCodigoBarras, "O código de barras")
		if vistos[strings.ToLower(v.Variacao)] {
			f.Add(fmt.Sprintf("variacoes[%d].variacao", i), "Variação repetida.")
		}
		vistos[strings.ToLower(v.Variacao)] = true
		if v.Valor != nil {
			campo := fmt.Sprintf("variacoes[%d].valor", i)
			if precisao.Unitario(f, campo, *v.Valor).IsNegative() {
				f.Add(campo, "O preço não pode ser negativo.")
			}
		}
		for j, l := range v.Estoque {
			campo := fmt.Sprintf("variacoes[%d].estoque[%d].", i, j)
			precisao.Quantidade(f, campo+"minimo", l.Minimo)
			precisao.Quantidade(f, campo+"maximo", l.Maximo)
			precisao.Quantidade(f, campo+"atual", l.Atual)
		}
	}
	if len(in.Lojas) == 0 {
		f.Add("lojas", "Selecione pelo menos uma loja.")
	}
	if in.PossuiVariacoes { // com grade, o saldo fica em cada variação
		for i := range in.Lojas {
			in.Lojas[i].Atual = ""
		}
	}
	for i, l := range in.Lojas {
		precisao.Quantidade(f, fmt.Sprintf("lojas[%d].minimo", i), l.Minimo)
		precisao.Quantidade(f, fmt.Sprintf("lojas[%d].maximo", i), l.Maximo)
		precisao.Quantidade(f, fmt.Sprintf("lojas[%d].atual", i), l.Atual)
	}
	for i, p := range in.Precos {
		if p.Valor != nil {
			if v := precisao.Unitario(f, fmt.Sprintf("precos[%d].valor", i), *p.Valor); v.IsNegative() {
				f.Add(fmt.Sprintf("precos[%d].valor", i), "O preço não pode ser negativo.")
			}
		}
		if p.LucroPct != nil {
			num.Dec(f, fmt.Sprintf("precos[%d].lucro_pct", i), *p.LucroPct)
		}
	}
	gravados, err := cadastros.ExtrasGravados(ctx, tx, `SELECT campos_extras FROM itens WHERE id = $1`, id)
	if err != nil {
		return n, err
	}
	if err := cadastros.ValidarExtras(ctx, tx, string(tipo), in.CamposExtras, gravados, f); err != nil {
		return n, err
	}
	// Chaves estrangeiras não passam pelo RLS: todo id referenciado precisa ser conferido dentro da empresa.
	opt := func(id *uuid.UUID) []uuid.UUID {
		if id == nil {
			return nil
		}
		return []uuid.UUID{*id}
	}
	lojas := make([]uuid.UUID, len(in.Lojas))
	for i, l := range in.Lojas {
		lojas[i] = l.LojaID
	}
	fornecedores := make([]uuid.UUID, len(in.Fornecedores))
	for i, fo := range in.Fornecedores {
		fornecedores[i] = fo.FornecedorID
	}
	componentes := make([]uuid.UUID, len(in.Componentes))
	for i, c := range in.Componentes {
		componentes[i] = c.ItemID
	}
	tabelas := make([]uuid.UUID, len(in.Precos))
	for i, p := range in.Precos {
		tabelas[i] = p.TabelaID
	}
	for _, c := range []struct {
		campo, tabela string
		ids           []uuid.UUID
	}{
		{"grupo_id", "grupos_produtos", opt(in.GrupoID)}, {"unidade_id", "unidades", opt(in.UnidadeID)}, {"unidade_compra_id", "unidades", opt(in.UnidadeCompraID)},
		{"lojas", "lojas", lojas}, {"fornecedores", "fornecedores", fornecedores}, {"componentes", "itens", componentes}, {"precos", "tabelas_preco", tabelas},
	} {
		if err := confere(ctx, tx, f, c.campo, c.tabela, c.ids...); err != nil {
			return n, err
		}
	}
	// códigos únicos
	for _, cod := range []struct{ campo, v string }{{"codigo", in.Codigo}, {"codigo_barras", in.CodigoBarras}} { // «codigo» antes de «codigo_barras»: o erro do banco é sempre o do primeiro que falhar (ROB-78)
		campo, v := cod.campo, cod.v
		if v == "" {
			continue
		}
		var nome string
		err := tx.QueryRow(ctx, `SELECT nome FROM itens WHERE (codigo = $1 OR codigo_barras = $1) AND id <> $2 AND (pai_id IS NULL OR pai_id <> $2) AND deleted_at IS NULL LIMIT 1`, v, id).Scan(&nome)
		if err == nil {
			f.Add(campo, "Já usado no item "+nome+".")
		} else if err != pgx.ErrNoRows {
			return n, err
		}
		// OE-10: o código também não pode ser o de uma embalagem de outro produto
		var emb string
		err = tx.QueryRow(ctx, `SELECT i.nome FROM item_embalagens e JOIN itens i ON i.id = e.item_id WHERE e.codigo_barras = $1 AND e.item_id <> $2 LIMIT 1`, v, id).Scan(&emb)
		if err == nil {
			f.Add(campo, "Já usado numa embalagem do item "+emb+".")
		} else if err != pgx.ErrNoRows {
			return n, err
		}
	}
	n.in = *in
	return n, f.Err()
}

// itensComPai são os itens não excluídos, com o pai de variações (alvo de promoção pode ser o pai); só este pacote confere.
var itensComPai = db.RegistrarEntidade("itens.itens_com_pai", "itens", "deleted_at IS NULL")

// produtosRaiz são os produtos não excluídos e sem pai: o produto simples e o pai de variações, nunca uma variação. DUP-67b.
// Valem para as tags (a variação herda as do produto) e para o ajuste em massa (MCP-30b: leva as variações pelo pai).
var produtosRaiz = db.RegistrarEntidade("itens.produtos_raiz", "itens", "tipo='produto' AND pai_id IS NULL AND deleted_at IS NULL")

// entidades traduz a tabela que os chamadores passam para o catálogo de db.ConferirIds (DUP-67).
var entidades = db.Tipos{
	"lojas": db.Lojas, "unidades": db.Unidades, "grupos_produtos": db.GruposProdutos, "tabelas_preco": db.TabelasPreco,
	"fornecedores": db.Fornecedores, "itens": db.Itens,
}

// msgItemInexistente é a mensagem do módulo de itens quando algum id não é da empresa.
const msgItemInexistente = "Algum item selecionado não existe ou foi excluído."

// confere verifica (com RLS ativo) se todos os ids existem na empresa atual.
func confere(ctx context.Context, tx pgx.Tx, f apperr.Fields, campo, tabela string, ids ...uuid.UUID) error {
	return entidades.Conferir(ctx, tx, f, campo, tabela, msgItemInexistente, ids...)
}

func boolOr(b *bool, def bool) bool {
	if b == nil {
		return def
	}
	return *b
}

func buscaTexto(in ItemInput, codigo string, variacoes []Variacao) string {
	parts := []string{in.Nome, codigo, in.CodigoBarras, in.NCM}
	for _, v := range variacoes {
		parts = append(parts, v.Variacao, v.Codigo, v.CodigoBarras)
	}
	if m, ok := in.CamposExtras["marca"]; ok {
		parts = append(parts, fmt.Sprint(m))
	}
	return br.Normalize(strings.Join(parts, " "))
}

// gravarItem grava os dados principais de um item (pai ou variação).
func gravarItem(ctx context.Context, tx pgx.Tx, id uuid.UUID, tipo Tipo, n normalizado, codigo, barras, nome string, paiID *uuid.UUID, variacao string, busca string) error {
	in := n.in
	regras, _ := json.Marshal(nonNil(in.RegrasFiscais))
	fs := FiscalServico{}
	if in.FiscalServico != nil {
		fs = *in.FiscalServico
	}
	fiscalServ, _ := json.Marshal(fs)
	extras, _ := json.Marshal(num.MapaOuVazio(in.CamposExtras))
	toNum := func(d *decimal.Decimal) *string {
		if d == nil {
			return nil
		}
		v := d.String()
		return &v
	}
	// OE-21: custo final de antes, para levar a mudança de custo do cadastro às lojas que já têm custo próprio
	var custoAntes decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT custo + despesas_acessorias + outras_despesas FROM itens WHERE id = $1`, id).Scan(&custoAntes); err != nil && err != pgx.ErrNoRows {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE itens SET nome=$2, codigo=$3, codigo_barras=$4, grupo_id=$5, unidade_id=$6, unidade_compra_id=$7, fator_compra=$8::numeric,
		ativo=$9, movimenta_estoque=$10, emite_nota=$11, vendido_separado=$12, possui_variacoes=$13, possui_composicao=$14, pai_id=$15, variacao=$16,
		comissao_pct=$17::numeric, custo=$18::numeric, despesas_acessorias=$19::numeric, outras_despesas=$20::numeric, valor_venda=$21::numeric,
		peso_bruto=$22::numeric, peso_liquido=$23::numeric, largura=$24::numeric, altura=$25::numeric, comprimento=$26::numeric, descricao=$27,
		ncm=$28, cest=$29, origem=$30, cod_beneficio=$31, fci=$32, produto_especifico=$33, regras_fiscais=$34, fiscal_servico=$35, campos_extras=$36,
		estoque_proprio_kit=$38, busca=$37, updated_at=now() WHERE id=$1`,
		id, nome, codigo, num.Nz(barras), in.GrupoID, in.UnidadeID, in.UnidadeCompraID, n.fator.String(),
		boolOr(in.Ativo, true), boolOr(in.MovimentaEstoque, tipo == Produto), boolOr(in.EmiteNota, true), boolOr(in.VendidoSeparado, true),
		in.PossuiVariacoes && paiID == nil, in.PossuiComposicao && paiID == nil, paiID, num.Nz(variacao),
		toNum(n.comissao), n.custo.String(), n.desp.String(), n.outras.String(), toNum(n.valorVenda),
		toNum(n.pesoB), toNum(n.pesoL), toNum(n.larg), toNum(n.alt), toNum(n.comp), num.Nz(in.Descricao),
		num.Nz(in.NCM), num.Nz(in.CEST), in.Origem, num.Nz(in.CodBeneficio), num.Nz(in.FCI), in.ProdutoEspecifico, regras, fiscalServ, extras, busca, in.EstoqueProprioKit)
	// (a tela mostra o custo em centavos: reenviar o mesmo valor arredondado não é uma mudança)
	if err == nil && tipo == Produto && !n.custoFinal.Equal(custoAntes) {
		err = movimento.AlinharLojasAoCadastro(ctx, tx, id, n.custoFinal)
	}
	if err == nil && in.Localizacao != nil { // as variações levam a do produto
		_, err = tx.Exec(ctx, `UPDATE itens SET localizacao = $2 WHERE id = $1`, id, strings.TrimSpace(*in.Localizacao))
	}
	if err == nil && in.AvisoVenda != nil && paiID == nil {
		_, err = tx.Exec(ctx, `UPDATE itens SET aviso_venda = $2 WHERE id = $1`, id, num.Nz(*in.AvisoVenda))
	}
	if err == nil && paiID == nil && (in.GarantiaMeses != nil || in.GarantiaFornecedor != nil) {
		err = gravarGarantia(ctx, tx, id, in)
	}
	if err == nil && in.ControleLote != nil && paiID == nil && tipo == Produto {
		err = gravarControleLote(ctx, tx, id, in.PossuiVariacoes, *in.ControleLote)
	}
	return err
}

// gravarControleLote grava o controle de lote e, ao ligá-lo, põe o saldo de hoje no lote INICIAL (sem validade): o estoque
// total do produto não muda, o lote só o detalha. Produto com variações ainda não controla lote.
func gravarControleLote(ctx context.Context, tx pgx.Tx, id uuid.UUID, variacoes bool, c ControleLoteProduto) error {
	if c.Saida == "" {
		c.Saida = "fefo"
	}
	if c.Vencido == "" {
		c.Vencido = "bloquear"
	}
	f := apperr.Fields{}
	if c.Saida != "fefo" && c.Saida != "fifo" {
		f.Add("controle_lote.saida", "Escolha FEFO ou FIFO.")
	}
	if c.Vencido != "bloquear" && c.Vencido != "avisar" {
		f.Add("controle_lote.vencido", "Escolha bloquear ou avisar.")
	}
	if c.AlertaDias < 0 || c.AlertaDias > 3650 {
		f.Add("controle_lote.alerta_dias", "Informe de 0 a 3650 dias.")
	}
	if c.Ativo && variacoes {
		f.Add("controle_lote.ativo", "Produto com variações ainda não controla lote.")
	}
	if err := f.Err(); err != nil {
		return err
	}
	var antes bool
	if err := tx.QueryRow(ctx, `SELECT controla_lote FROM itens WHERE id = $1`, id).Scan(&antes); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE itens SET controla_lote = $2, lote_alerta_dias = $3, lote_saida = $4, lote_vencido = $5, lote_validade_obrigatoria = $6 WHERE id = $1`,
		id, c.Ativo, c.AlertaDias, c.Saida, c.Vencido, c.ValidadeObrigatoria); err != nil {
		return err
	}
	if c.Ativo && !antes {
		return movimento.ReconciliarLotes(ctx, tx, id)
	}
	return nil
}

func nonNil[T any](xs []T) []T {
	if xs == nil {
		return []T{}
	}
	return xs
}

type tabela struct {
	id     uuid.UUID
	nome   string
	lucro  decimal.Decimal
	padrao bool
	daLoja bool // preço próprio de uma loja (TabelaPropriaSQL): sem preço informado, o item segue a padrão
	lojas  map[uuid.UUID]bool
}

func tabelasDisponiveis(ctx context.Context, tx pgx.Tx) ([]tabela, error) {
	rows, err := tx.Query(ctx, `SELECT t.id, t.nome, t.lucro_pct, t.padrao, `+TabelaPropriaSQL("t")+`, coalesce(array_agg(tl.loja_id) FILTER (WHERE tl.loja_id IS NOT NULL), '{}')
		FROM tabelas_preco t LEFT JOIN tabela_preco_lojas tl ON tl.tabela_id = t.id WHERE t.ativo GROUP BY t.id ORDER BY t.padrao DESC, t.nome`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (tabela, error) {
		var t tabela
		var lojas []uuid.UUID
		err := r.Scan(&t.id, &t.nome, &t.lucro, &t.padrao, &t.daLoja, &lojas)
		t.lojas = map[uuid.UUID]bool{}
		for _, l := range lojas {
			t.lojas[l] = true
		}
		return t, err
	})
}

// limiteMargem é o maior lucro_pct que item_precos guarda (numeric(9,4)).
var limiteMargem = decimal.RequireFromString("99999.9999")

// margemDe é a margem do preço sobre o custo, presa no limite da coluna: o preço não pode falhar por causa do custo, e o erro ainda o
// entregaria a quem não o vê.
func margemDe(valor, custo decimal.Decimal) decimal.Decimal {
	if !custo.IsPositive() {
		return decimal.Zero
	}
	m := valor.Div(custo).Sub(decimal.NewFromInt(1)).Mul(decimal.NewFromInt(100)).Round(4)
	return decimal.Max(limiteMargem.Neg(), decimal.Min(limiteMargem, m))
}

// precoDe aplica a regra: preço informado tem prioridade; senão margem informada; senão margem sugerida da tabela.
func precoDe(custoFinal decimal.Decimal, t tabela, in *PrecoInput, precisao num.Precisao) (lucro, valor decimal.Decimal) {
	cem := decimal.NewFromInt(100)
	if in != nil && in.Valor != nil && strings.TrimSpace(*in.Valor) != "" {
		valor = precisao.Unitario(apperr.Fields{}, "", *in.Valor).Round(num.Casas(precisao.Valores, 2))
		lucro = margemDe(valor, custoFinal)
		return
	}
	lucro = t.lucro
	if in != nil && in.LucroPct != nil && strings.TrimSpace(*in.LucroPct) != "" {
		lucro = num.Dec(apperr.Fields{}, "", *in.LucroPct)
	}
	valor = custoFinal.Mul(decimal.NewFromInt(1).Add(lucro.Div(cem))).Round(num.Casas(precisao.Valores, 2))
	return
}

// soInformado (alteração por quem não vê o custo): tabela sem preço informado fica como está, sem calcular um sobre o custo.
// A tabela com o preço próprio de uma loja também fica: calculado, o custo viraria o preço de venda daquela loja.
func gravarPrecos(ctx context.Context, tx pgx.Tx, id uuid.UUID, custoFinal decimal.Decimal, tabelas []tabela, lojas []EstoqueLoja, precos []PrecoInput, override *string, variacao, soInformado bool) error {
	precisao, err := num.LerPrecisao(ctx, tx)
	if err != nil {
		return err
	}
	// tabela de loja sem acesso: o preço gravado fica como está; informar outro é 403
	permitidas, todas, err := perms.Lojas(ctx, tx)
	if err != nil {
		return err
	}
	alheios, err := precosDeOutrasLojas(ctx, tx, id, permitidas, todas)
	if err != nil {
		return err
	}
	porTabela := map[uuid.UUID]*PrecoInput{}
	for i := range precos {
		porTabela[precos[i].TabelaID] = &precos[i]
	}
	informado := func(t tabela) (in *PrecoInput, proprio bool) {
		if proprio = override != nil && t.padrao && strings.TrimSpace(*override) != ""; proprio {
			return &PrecoInput{TabelaID: t.id, Valor: override}, true
		}
		return porTabela[t.id], false
	}
	fica := func(t tabela) bool {
		in, _ := informado(t)
		semValor := in == nil || strings.TrimSpace(num.Str(in.Valor)) == ""
		return semValor && (soInformado || t.daLoja && (in == nil || strings.TrimSpace(num.Str(in.LucroPct)) == ""))
	}
	// Só as ativas são regravadas: o preço de tabela inativa fica guardado e volta com ela.
	apagar := make([]uuid.UUID, 0, len(tabelas))
	for _, t := range tabelas {
		if _, alheio := alheios[t.id]; !alheio && !fica(t) {
			apagar = append(apagar, t.id)
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM item_precos WHERE item_id = $1 AND tabela_id = ANY($2)`, id, apagar); err != nil {
		return err
	}
	for _, t := range tabelas {
		in, proprio := informado(t)
		if gravado, alheio := alheios[t.id]; alheio {
			// na variação, o preço repetido do produto não é pedido de mudança: vale só o preço próprio dela
			if (!variacao || proprio) && mudaPreco(in, gravado, precisao) {
				return apperr.SemAcessoLoja()
			}
			continue
		}
		if fica(t) {
			continue
		}
		usa := false
		daTabela := make([]uuid.UUID, 0, len(t.lojas))
		for l := range t.lojas {
			daTabela = append(daTabela, l)
		}
		alteravel := perms.TodasNaLista(permitidas, todas, lojasQueRestringem(t.padrao, daTabela))
		for _, l := range lojas {
			// preço novo em tabela compartilhada: só por uma loja de quem salva
			usa = usa || (t.lojas[l.LojaID] && (alteravel || slices.Contains(permitidas, l.LojaID)))
		}
		if !usa {
			continue
		}
		lucro, valor := precoDe(custoFinal, t, in, precisao)
		if _, err := tx.Exec(ctx, `INSERT INTO item_precos (tenant_id, item_id, tabela_id, lucro_pct, valor) VALUES (app_tenant(), $1, $2, $3, $4)`, id, t.id, lucro, valor); err != nil {
			return err
		}
	}
	return nil
}

// gravarLojas define em quais lojas o item fica disponível e os limites de estoque.
// O saldo nunca é gravado direto: a diferença para o saldo atual vira um movimento
// ("Saldo inicial" no cadastro novo, "Ajuste pelo cadastro" na edição). Atual vazio = manter.
func gravarLojas(ctx context.Context, tx pgx.Tx, id uuid.UUID, lojas []EstoqueLoja, custo decimal.Decimal, novo bool) error {
	manter := make([]uuid.UUID, 0, len(lojas))
	permitidas, restrito, err := perms.Restrito(ctx, tx)
	if err != nil {
		return err
	}
	if restrito {
		// quem tem acesso a só algumas lojas não mexe nas outras: elas ficam como estão (disponibilidade, limites e saldo)
		rows, err := tx.Query(ctx, `SELECT loja_id FROM item_lojas WHERE item_id = $1`, id)
		if err != nil {
			return err
		}
		atuais, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		for _, l := range atuais {
			if !slices.Contains(permitidas, l) {
				manter = append(manter, l)
			}
		}
	}
	for _, l := range lojas {
		manter = append(manter, l.LojaID)
	}
	// OE-26: a loja que ainda guarda saldo de algum lote não sai da lista do produto
	var comLote string
	err = tx.QueryRow(ctx, `SELECT lo.nome FROM item_lote_lojas ll JOIN item_lotes l ON l.id = ll.lote_id JOIN lojas lo ON lo.id = ll.loja_id
		WHERE l.item_id = $1 AND ll.atual > 0 AND NOT (ll.loja_id = ANY($2)) ORDER BY lo.nome LIMIT 1`, id, manter).Scan(&comLote)
	if err == nil {
		return apperr.InvalidMsg(fmt.Sprintf("Não é possível remover o produto da loja %s: ainda há saldo em lotes nela. Transfira ou dê baixa antes.", comLote))
	}
	if err != pgx.ErrNoRows {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM item_lojas WHERE item_id = $1 AND NOT (loja_id = ANY($2))`, id, manter); err != nil {
		return err
	}
	var tipo string
	var variacoes bool
	if err := tx.QueryRow(ctx, `SELECT tipo, possui_variacoes FROM itens WHERE id = $1`, id).Scan(&tipo, &variacoes); err != nil {
		return err
	}
	for _, l := range lojas {
		if restrito && !slices.Contains(permitidas, l.LojaID) {
			if strings.TrimSpace(l.Atual) != "" {
				return apperr.SemAcessoLoja()
			}
			continue // limites e disponibilidade de loja sem acesso não mudam
		}
		f := apperr.Fields{}
		if _, err := tx.Exec(ctx, `INSERT INTO item_lojas (tenant_id, item_id, loja_id, minimo, maximo) VALUES (app_tenant(), $1, $2, $3, $4)
			ON CONFLICT (item_id, loja_id) DO UPDATE SET minimo = EXCLUDED.minimo, maximo = EXCLUDED.maximo`,
			id, l.LojaID, num.DecimalOperacional(f, "", l.Minimo), num.DecimalOperacional(f, "", l.Maximo)); err != nil {
			return err
		}
		if strings.TrimSpace(l.Atual) == "" || tipo != string(Produto) || variacoes {
			continue
		}
		origem, desc := "cadastro", "Ajuste pelo cadastro do produto"
		if novo {
			origem, desc = "saldo_inicial", "Saldo inicial"
		}
		novoSaldo := num.DecimalOperacional(f, "", l.Atual)
		var atual decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT atual FROM item_lojas WHERE item_id = $1 AND loja_id = $2`, id, l.LojaID).Scan(&atual); err != nil && err != pgx.ErrNoRows {
			return err
		}
		if !novoSaldo.Equal(atual) { // só mudar o saldo mexe no estoque de hoje; salvar sem mudar o saldo passa
			if err := fechamento.ConferirDia(ctx, tx, fechamento.Estoque, br.Hoje()); err != nil {
				return err
			}
		}
		if err := movimento.Definir(ctx, tx, l.LojaID, id, novoSaldo, custo, origem, desc); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) salvar(ctx context.Context, tipo Tipo, id uuid.UUID, in ItemInput) (Item, error) {
	acao := "criar"
	if id != uuid.Nil {
		acao = "editar"
	}
	if err := perms.Require(ctx, tipo.perm(acao)); err != nil {
		return Item{}, err
	}
	if id != uuid.Nil {
		if err := RecusarCustoItem(ctx, in); err != nil {
			return Item{}, err
		}
	}
	var out Item
	// só o cadastro novo recebe Idempotency-Key (rota de criação); sem chave, é a transação de sempre
	err := idempotencia.Tx(ctx, s.db, &out, func(tx pgx.Tx) (err error) {
		out, err = s.salvarTx(ctx, tx, tipo, id, in)
		return err
	})
	if !perms.PodeVerCustoItem(ctx) {
		out.ocultarCustos()
	}
	return out, err
}

// RecusarCustoItem barra, na alteração de um item que já existe, o custo, as despesas, a margem e o preço de fornecedor preenchidos por
// quem não vê o custo. No cadastro novo o custo é o que a própria pessoa digitou e não passa por aqui.
func RecusarCustoItem(ctx context.Context, in ItemInput) error {
	preenchidos := []string{in.Custo, in.DespesasAcessorias, in.OutrasDespesas}
	for _, p := range in.Precos {
		preenchidos = append(preenchidos, num.Str(p.LucroPct))
	}
	for _, f := range in.Fornecedores {
		preenchidos = append(preenchidos, num.Str(f.Preco))
	}
	return acesso.RecusarCusto(!perms.PodeVerCustoItem(ctx), preenchidos...)
}

// manterGravado é o salvar de quem não vê o custo: o que não veio fica como está. O preço de venda ausente não é recalculado sobre o
// custo, e o null que a tela manda no preço de fornecedor (o campo dela chega vazio) não apaga o gravado.
func manterGravado(in *ItemInput, a Item) {
	for _, c := range []struct {
		novo    *string
		gravado string
	}{{&in.Custo, a.Custo}, {&in.DespesasAcessorias, a.DespesasAcessorias}, {&in.OutrasDespesas, a.OutrasDespesas}} {
		if *c.novo == "" {
			*c.novo = c.gravado
		}
	}
	informado := map[uuid.UUID]int{}
	for i, p := range in.Precos {
		informado[p.TabelaID] = i
	}
	for _, p := range a.Precos {
		v := p.Valor
		if i, ok := informado[p.TabelaID]; !ok {
			in.Precos = append(in.Precos, PrecoInput{TabelaID: p.TabelaID, Valor: &v})
		} else if strings.TrimSpace(num.Str(in.Precos[i].Valor)) == "" {
			in.Precos[i].Valor = &v
		}
	}
	for _, f := range in.Fornecedores {
		delete(f.limpar, "preco")
	}
}

// salvarTx grava o item numa transação já aberta, sem checar permissão (quem chama confere).
func (s *Service) salvarTx(ctx context.Context, tx pgx.Tx, tipo Tipo, id uuid.UUID, in ItemInput) (Item, error) {
	pr := authctx.Atual(ctx)
	var out Item
	var avisos []string
	err := func() error {
		var antes *Item
		if id != uuid.Nil {
			a, err := obter(ctx, tx, tipo, id, in.versao != nil)
			if err != nil {
				return err
			}
			if err := edicao.Conferir(in.versao, a.AtualizadoEm); err != nil {
				return err
			}
			antes = &a
			if err := acesso.Preservar(ctx, &in, a); err != nil { // PERM-17: comissão oculta não é apagada ao salvar
				return err
			}
			if !perms.PodeVerCustoItem(ctx) {
				manterGravado(&in, a)
			}
		}
		n, err := s.validar(ctx, tx, tipo, &in, id)
		if err != nil {
			return err
		}
		in = n.in
		n.soInformado = antes != nil && !perms.PodeVerCustoItem(ctx)
		var regrasAntes []RegraFiscal
		if antes != nil {
			regrasAntes = antes.RegrasFiscais
		}
		if avisos, err = AvisosDeGrupoDesconhecido(ctx, tx, in.RegrasFiscais, regrasAntes); err != nil {
			return err
		}
		codigo := in.Codigo
		if codigo == "" {
			if antes != nil {
				codigo = antes.Codigo
			} else if codigo, err = gerar(ctx, tx, "interno"); err != nil {
				return err
			}
		}
		if id == uuid.Nil {
			id = uuid.Must(uuid.NewV7())
			if _, err := tx.Exec(ctx, `INSERT INTO itens (id, tenant_id, tipo, codigo, nome, created_by) VALUES ($1, app_tenant(), $2, $3, $4, $5)`, id, string(tipo), codigo, in.Nome, pr.AtorID()); err != nil {
				return err
			}
		}
		if err := gravarItem(ctx, tx, id, tipo, n, codigo, in.CodigoBarras, in.Nome, nil, "", buscaTexto(in, codigo, in.Variacoes)); err != nil {
			return err
		}
		if tipo == Produto && !in.PossuiVariacoes {
			// OE-10: a unidade de compra e o fator do cadastro são a embalagem de compra
			if err := sincronizarCompraLegada(ctx, tx, id, in.UnidadeCompraID, n.fator); err != nil {
				return err
			}
		}
		tabelas, err := tabelasDisponiveis(ctx, tx)
		if err != nil {
			return err
		}
		if tipo == Produto {
			if err := gravarPrecos(ctx, tx, id, n.custoFinal, tabelas, in.Lojas, in.Precos, nil, false, n.soInformado); err != nil {
				return err
			}
		}
		if err := gravarLojas(ctx, tx, id, in.Lojas, n.custoFinal, antes == nil); err != nil {
			return err
		}
		// OE-12: preço, prazo e quantidade mínima do fornecedor sobrevivem ao salvar o produto (quem não os informa não os apaga)
		mantidos := make([]uuid.UUID, len(in.Fornecedores))
		for i, fo := range in.Fornecedores {
			mantidos[i] = fo.FornecedorID
		}
		precosAntes, err := precosDoItem(ctx, tx, id) // FOR-01: histórico de preço
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM item_fornecedores WHERE item_id = $1 AND NOT (fornecedor_id = ANY($2))`, id, mantidos); err != nil {
			return err
		}
		for _, fo := range in.Fornecedores {
			var qmin, preco *string
			if d := decPtr(apperr.Fields{}, "", num.Str(fo.QtdMinima)); d != nil {
				v := d.String()
				qmin = &v
			}
			if d := decPtr(apperr.Fields{}, "", num.Str(fo.Preco)); d != nil {
				v := d.String()
				preco = &v
			}
			// ausente (ou vazio) mantém o cadastrado; null no JSON limpa
			if _, err := tx.Exec(ctx, `INSERT INTO item_fornecedores (tenant_id, item_id, fornecedor_id, codigo_no_fornecedor, prazo_dias, qtd_minima, preco)
				VALUES (app_tenant(), $1, $2, $3, $4, $5::numeric, $6::numeric)
				ON CONFLICT (item_id, fornecedor_id) DO UPDATE SET codigo_no_fornecedor = EXCLUDED.codigo_no_fornecedor,
					prazo_dias = CASE WHEN $7 THEN NULL ELSE coalesce(EXCLUDED.prazo_dias, item_fornecedores.prazo_dias) END,
					qtd_minima = CASE WHEN $8 THEN NULL ELSE coalesce(EXCLUDED.qtd_minima, item_fornecedores.qtd_minima) END,
					preco = CASE WHEN $9 THEN NULL ELSE coalesce(EXCLUDED.preco, item_fornecedores.preco) END`,
				id, fo.FornecedorID, num.Nz(fo.CodigoNoFornecedor), fo.PrazoDias, qmin, preco,
				fo.limpar["prazo_dias"], fo.limpar["qtd_minima"], fo.limpar["preco"]); err != nil {
				return err
			}
		}
		if err := registrarMudancasPreco(ctx, tx, id, precosAntes, OrigemPrecoManual); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM item_componentes WHERE item_id = $1`, id); err != nil {
			return err
		}
		// ITM-24: trava os componentes (FOR SHARE, em ordem de id) logo antes de gravar a composição. A exclusão do componente
		// (ou da variação, ou a edição que a tira) trava as mesmas linhas FOR UPDATE antes do kitVivo: se ela veio antes e
		// confirmou, o componente some daqui e dá o mesmo 422 de componentes; se veio depois, espera e o kitVivo dela vê este kit.
		if err := conferirComponentesTravando(ctx, tx, in.Componentes); err != nil {
			return err
		}
		for _, c := range in.Componentes {
			if _, err := tx.Exec(ctx, `INSERT INTO item_componentes (tenant_id, item_id, componente_id, quantidade) VALUES (app_tenant(), $1, $2, $3::numeric)`,
				id, c.ItemID, num.Dec(apperr.Fields{}, "", c.Quantidade).String()); err != nil {
				return err
			}
		}
		if err := s.gravarVariacoes(ctx, tx, id, codigo, n, tabelas); err != nil {
			return err
		}
		out, err = obter(ctx, tx, tipo, id, false)
		if err != nil {
			return err
		}
		if antes == nil {
			// IT-01: o valor inicial (preço de cada tabela e custo) e de onde veio o cadastro alimentam o histórico de valores
			dados := map[string]any{"nome": out.Nome, "codigo": out.Codigo}
			if m, ok := diffItem(Item{}, out)["mudancas"]; ok {
				dados["mudancas"] = m
			}
			if o := origemDe(ctx); o != "" {
				dados["origem"] = o
			}
			return audit.Log(ctx, tx, string(tipo), id, "criado", dados)
		}
		return audit.Log(ctx, tx, string(tipo), id, "atualizado", diffItem(*antes, out))
	}()
	out.Avisos = avisos
	return out, err
}

// gravarVariacoes cria/atualiza os itens-filho da grade e remove os que saíram.
func (s *Service) gravarVariacoes(ctx context.Context, tx pgx.Tx, paiID uuid.UUID, codigoPai string, n normalizado, tabelas []tabela) error {
	in := n.in
	// ITM-24: trava todas as variações vivas do pai (FOR UPDATE, em ordem de id) antes de atualizar as que ficam; travar só as
	// que saem, depois de gravar as que ficam na ordem do pedido, dava 40P01 contra o kit que segura uma e espera a outra.
	// Resta o caso desprezível da exclusão em massa de {kit K, produto P} contra a edição de K: o Postgres desfaz uma das duas.
	if err := travarItens(ctx, tx, "pai_id = ANY($1)", []uuid.UUID{paiID}); err != nil {
		return err
	}
	if err := removeVariacoesQueSaem(ctx, tx, paiID, in); err != nil {
		return err
	}
	if in.PossuiVariacoes {
		for i, v := range in.Variacoes {
			vid := v.ID
			if vid != uuid.Nil {
				var ok bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM itens WHERE id = $1 AND pai_id = $2 AND deleted_at IS NULL)`, vid, paiID).Scan(&ok); err != nil {
					return err
				}
				if !ok {
					vid = uuid.Nil
				}
			}
			codigo := strings.TrimSpace(v.Codigo)
			if codigo == "" {
				codigo = fmt.Sprintf("%s-%02d", codigoPai, i+1)
			}
			nova := vid == uuid.Nil
			if nova {
				vid = uuid.Must(uuid.NewV7())
				if _, err := tx.Exec(ctx, `INSERT INTO itens (id, tenant_id, tipo, codigo, nome, pai_id, localizacao) VALUES ($1, app_tenant(), 'produto', $2, $3, $4, (SELECT localizacao FROM itens WHERE id = $4))`, vid, codigo, in.Nome, paiID); err != nil {
					return err
				}
			}
			nome := in.Nome + " - " + strings.TrimSpace(v.Variacao)
			filho := n
			filho.in.PossuiVariacoes, filho.in.PossuiComposicao = false, false
			if err := gravarItem(ctx, tx, vid, Produto, filho, codigo, strings.TrimSpace(v.CodigoBarras), nome, &paiID, v.Variacao, br.Normalize(nome+" "+codigo+" "+v.CodigoBarras)); err != nil {
				return err
			}
			estq := in.Lojas
			if len(v.Estoque) > 0 {
				porLoja := map[uuid.UUID]EstoqueLoja{}
				for _, e := range v.Estoque {
					porLoja[e.LojaID] = e
				}
				estq = make([]EstoqueLoja, 0, len(in.Lojas))
				for _, l := range in.Lojas {
					e, ok := porLoja[l.LojaID]
					if !ok {
						e = EstoqueLoja{LojaID: l.LojaID, Minimo: l.Minimo, Maximo: l.Maximo}
					}
					estq = append(estq, e)
				}
			} else {
				zerado := make([]EstoqueLoja, len(estq))
				for j, l := range estq {
					zerado[j] = EstoqueLoja{LojaID: l.LojaID, Minimo: l.Minimo, Maximo: l.Maximo}
				}
				estq = zerado
			}
			if err := gravarLojas(ctx, tx, vid, estq, n.custoFinal, nova); err != nil {
				return err
			}
			if err := gravarPrecos(ctx, tx, vid, n.custoFinal, tabelas, in.Lojas, in.Precos, v.Valor, true, n.soInformado); err != nil {
				return err
			}
		}
	}
	return nil
}

// removeVariacoesQueSaem recusa (ITM-23) a variação que sai (ou todas, ao desligar a grade) quando é componente de um kit ativo
// e apaga as demais. As que saem são as vivas do pai fora das ids pedidas; já estão travadas (travarItens). Roda antes de gravar
// as que ficam: depois, o código padrão «pai-NN» de uma variação reordenada esbarrava no da que vai sair e dava o 409 genérico
// de duplicado.
func removeVariacoesQueSaem(ctx context.Context, tx pgx.Tx, paiID uuid.UUID, in ItemInput) error {
	pedidas := []uuid.UUID{}
	if in.PossuiVariacoes {
		for _, v := range in.Variacoes {
			pedidas = append(pedidas, v.ID)
		}
	}
	rows, err := tx.Query(ctx, `SELECT id FROM itens WHERE pai_id = $1 AND deleted_at IS NULL AND NOT (id = ANY($2)) ORDER BY id`, paiID, pedidas)
	if err != nil {
		return err
	}
	saem, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil || len(saem) == 0 {
		return err
	}
	variacao, kit, err := kitVivo(ctx, tx, saem)
	if err != nil {
		return err
	}
	if kit != "" {
		return apperr.Conflict(fmt.Sprintf("A variação %s é componente do kit %s. Remova-a do kit antes.", variacao, kit))
	}
	_, err = tx.Exec(ctx, `UPDATE itens SET deleted_at = now() WHERE id = ANY($1)`, saem)
	return err
}

func diffItem(a, b Item) map[string]any {
	ma, mb := audit.ParaMapa(a), audit.ParaMapa(b)
	campos := []string{}
	for k, v := range mb {
		if k == "atualizado_em" || k == "fotos" {
			continue
		}
		if fmt.Sprint(ma[k]) != fmt.Sprint(v) {
			campos = append(campos, k)
		}
	}
	out := map[string]any{"campos": campos}
	// OE-07: de/para dos campos sensíveis (lista declarada em audit.rastreados), com o preço de cada tabela
	// A chave é o id da tabela (renomear a tabela não separa o histórico); o nome vai em Rotulo, para exibir.
	nomes := map[string]string{}
	preco := func(m map[string]any, it Item) map[string]any {
		for _, p := range it.Precos {
			k := "preco:" + p.TabelaID.String()
			m[k] = p.Valor
			nomes[k] = p.TabelaNome
		}
		return m
	}
	entidade := string(b.Tipo) // na criação o «antes» é Item{} e não tem tipo: sem ele nenhum campo seria rastreado
	if entidade == "" {
		entidade = string(a.Tipo)
	}
	if m := audit.Mudancas(entidade, preco(ma, a), preco(mb, b)); len(m) > 0 {
		for k, v := range m {
			if n, ok := nomes[k]; ok {
				v.Rotulo = n
				m[k] = v
			}
		}
		out["mudancas"] = m
	}
	return out
}

func (s *Service) Criar(ctx context.Context, tipo Tipo, in ItemInput) (Item, error) {
	return s.salvar(ctx, tipo, uuid.Nil, in)
}

func (s *Service) Atualizar(ctx context.Context, tipo Tipo, id uuid.UUID, campos ItemEdicao) (Item, error) {
	in := campos.ItemInput
	in.versao = campos.Versao
	return s.salvar(ctx, tipo, id, in)
}

func (s *Service) Obter(ctx context.Context, tipo Tipo, id uuid.UUID) (Item, error) {
	if err := perms.Require(ctx, tipo.perm("ver")); err != nil {
		return Item{}, err
	}
	var out Item
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if out, err = obter(ctx, tx, tipo, id, false); err != nil {
			return err
		}
		return precosNaLoja(ctx, tx, &out)
	})
	if !perms.PodeVerCustoItem(ctx) {
		out.ocultarCustos()
	}
	return out, err
}

// precosNaLoja acrescenta o preço do item e das variações na loja atual, quando ela tem tabela própria. Vai em campos à parte:
// «precos» e o «valor» das variações continuam os das tabelas, que a edição lê e grava.
func precosNaLoja(ctx context.Context, tx pgx.Tx, it *Item) error {
	loja := authctx.Atual(ctx).LojaID
	propria, err := TabelaPropriaTx(ctx, tx, loja)
	if err != nil || propria == nil {
		return err
	}
	if err := tx.QueryRow(ctx, `SELECT nome FROM lojas WHERE id = $1`, loja).Scan(&it.PrecoLojaNome); err != nil {
		return err
	}
	ids := []uuid.UUID{it.ID}
	for _, v := range it.Variacoes {
		ids = append(ids, v.ID)
	}
	precisao, err := num.LerPrecisao(ctx, tx)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT item_id, valor FROM item_precos WHERE tabela_id = $1 AND item_id = ANY($2)`, *propria, ids)
	if err != nil {
		return err
	}
	precos := map[uuid.UUID]string{}
	var id uuid.UUID
	var valor decimal.Decimal
	if _, err := pgx.ForEachRow(rows, []any{&id, &valor}, func() error {
		precos[id] = precisao.UnitarioTexto(valor)
		return nil
	}); err != nil {
		return err
	}
	it.PrecoNaLoja = precos[it.ID]
	for i := range it.Variacoes {
		it.Variacoes[i].PrecoNaLoja = precos[it.Variacoes[i].ID]
	}
	return nil
}

func (it *Item) ocultarCustos() {
	it.Custo, it.CustoFinal, it.DespesasAcessorias, it.OutrasDespesas = "", "", "", ""
	it.CustoMedio = nil
	for i := range it.Fornecedores { // o preço combinado com o fornecedor (OE-12) é custo de compra
		it.Fornecedores[i].Preco = nil
	}
	for i := range it.Precos {
		it.Precos[i].LucroPct = ""
		it.Precos[i].LucroSugerido = ""
		it.Precos[i].ValorSugerido = ""
	}
}

func obter(ctx context.Context, tx pgx.Tx, tipo Tipo, id uuid.UUID, bloquear bool) (Item, error) {
	return obterItem(ctx, tx, tipo, id, bloquear, false)
}

// obterItem é o obter que, com comVariacao, também abre a variação pelo id dela. Só a escolha de linha de estoque usa
// (ObterParaOperacao): edição, reajuste e migração tratam a variação sempre pelo produto pai.
func obterItem(ctx context.Context, tx pgx.Tx, tipo Tipo, id uuid.UUID, bloquear, comVariacao bool) (Item, error) {
	var it Item
	precisao, err := num.LerPrecisao(ctx, tx)
	if err != nil {
		return it, err
	}
	var regras, fiscalServ, extras []byte
	var fator, comissao, custo, desp, outras, cmedio, vv, pb, pl, lg, al, cp *decimal.Decimal
	q := `SELECT i.id, i.tipo, i.nome, i.codigo, coalesce(i.codigo_barras,''), i.grupo_id, coalesce(g.nome,''), i.unidade_id, coalesce(u.sigla,''),
			i.unidade_compra_id, coalesce(uc.sigla,''), i.fator_compra, i.ativo, i.movimenta_estoque, i.emite_nota, i.vendido_separado,
			i.possui_variacoes, i.possui_composicao, i.estoque_proprio_kit, i.comissao_pct, i.custo, i.despesas_acessorias, i.outras_despesas, i.custo_medio, i.valor_venda,
			i.peso_bruto, i.peso_liquido, i.largura, i.altura, i.comprimento, coalesce(i.descricao,''), coalesce(i.ncm,''), coalesce(i.cest,''), i.origem,
			coalesce(i.cod_beneficio,''), coalesce(i.fci,''), i.produto_especifico, i.regras_fiscais, i.fiscal_servico, i.campos_extras,
			coalesce(us.nome,''), i.created_at, i.updated_at
		FROM itens i LEFT JOIN grupos_produtos g ON g.id = i.grupo_id LEFT JOIN unidades u ON u.id = i.unidade_id LEFT JOIN unidades uc ON uc.id = i.unidade_compra_id
		LEFT JOIN users us ON us.id = i.created_by
		WHERE i.id = $1 AND i.tipo = $2 AND i.deleted_at IS NULL`
	if !comVariacao {
		q += ` AND i.pai_id IS NULL`
	}
	if bloquear {
		q += ` FOR UPDATE OF i`
	}
	err = tx.QueryRow(ctx, q, id, string(tipo)).Scan(
		&it.ID, &it.Tipo, &it.Nome, &it.Codigo, &it.CodigoBarras, &it.GrupoID, &it.GrupoNome, &it.UnidadeID, &it.UnidadeSigla,
		&it.UnidadeCompraID, &it.UnidadeCompraSigla, &fator, &it.Ativo, &it.MovimentaEstoque, &it.EmiteNota, &it.VendidoSeparado,
		&it.PossuiVariacoes, &it.PossuiComposicao, &it.EstoqueProprioKit, &comissao, &custo, &desp, &outras, &cmedio, &vv, &pb, &pl, &lg, &al, &cp,
		&it.Descricao, &it.NCM, &it.CEST, &it.Origem, &it.CodBeneficio, &it.FCI, &it.ProdutoEspecifico, &regras, &fiscalServ, &extras,
		&it.CriadoPor, &it.CriadoEm, &it.AtualizadoEm)
	if err == pgx.ErrNoRows {
		return it, apperr.NotFound(tipo.nome())
	}
	if err != nil {
		return it, err
	}
	str := func(d *decimal.Decimal, casas int32) string {
		if d == nil {
			return ""
		}
		return d.StringFixed(casas)
	}
	it.FatorCompra, it.ComissaoPct = str(fator, 4), str(comissao, 2)
	it.Custo, it.DespesasAcessorias, it.OutrasDespesas = precisao.UnitarioTexto(*custo), str(desp, 2), str(outras, 2)
	it.CustoFinal = precisao.UnitarioTexto(custo.Add(*desp).Add(*outras))
	custoMedio := str(cmedio, 2)
	if err := tx.QueryRow(ctx, `SELECT coalesce(aviso_venda, ''), localizacao FROM itens WHERE id = $1`, id).Scan(&it.AvisoVenda, &it.Localizacao); err != nil {
		return it, err
	}
	if err := tx.QueryRow(ctx, `SELECT garantia_meses, garantia_fornecedor_meses FROM itens WHERE id = $1`, id).Scan(&it.GarantiaMeses, &it.GarantiaFornecedor); err != nil {
		return it, err
	}
	if err := tx.QueryRow(ctx, `SELECT controla_lote, lote_alerta_dias, lote_saida, lote_vencido, lote_validade_obrigatoria FROM itens WHERE id = $1`, id).
		Scan(&it.ControleLote.Ativo, &it.ControleLote.AlertaDias, &it.ControleLote.Saida, &it.ControleLote.Vencido, &it.ControleLote.ValidadeObrigatoria); err != nil {
		return it, err
	}
	it.CustoMedio = &custoMedio
	if vv != nil {
		it.ValorVenda = precisao.UnitarioTexto(*vv)
	}
	it.PesoBruto, it.PesoLiquido, it.Largura, it.Altura, it.Comprimento = str(pb, 3), str(pl, 3), str(lg, 3), str(al, 3), str(cp, 3)
	it.FatorCompra = num.SemZeros(it.FatorCompra)
	db.DecodificarJSONOuVazio(ctx, regras, &it.RegrasFiscais, "itens.regras_fiscais")
	db.DecodificarJSONOuVazio(ctx, fiscalServ, &it.FiscalServico, "itens.fiscal_servico")
	db.DecodificarJSONOuVazio(ctx, extras, &it.CamposExtras, "itens.campos_extras")
	it.RegrasFiscais = nonNil(it.RegrasFiscais)
	if it.CamposExtras == nil {
		it.CamposExtras = map[string]any{}
	}
	custoFinal := custo.Add(*desp).Add(*outras)

	rows, err := tx.Query(ctx, `SELECT t.id, t.nome, t.lucro_pct, t.padrao, p.lucro_pct, p.valor FROM item_precos p JOIN tabelas_preco t ON t.id = p.tabela_id
		WHERE p.item_id = $1 AND t.ativo ORDER BY t.padrao DESC, t.nome`, id)
	if err != nil {
		return it, err
	}
	it.Precos, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Preco, error) {
		var p Preco
		var sug, lucro, valor decimal.Decimal
		err := r.Scan(&p.TabelaID, &p.TabelaNome, &sug, &p.Padrao, &lucro, &valor)
		p.LucroSugerido, p.LucroPct, p.Valor = num.S2(sug), num.S2(lucro), precisao.UnitarioTexto(valor)
		p.ValorSugerido = num.S2(custoFinal.Mul(decimal.NewFromInt(1).Add(sug.Div(decimal.NewFromInt(100)))))
		return p, err
	})
	if err != nil {
		return it, err
	}
	it.Lojas, err = estoqueDe(ctx, tx, id)
	if err != nil {
		return it, err
	}
	total := decimal.Zero
	for _, l := range it.Lojas {
		d := num.DecOuZero(l.Atual)
		total = total.Add(d)
	}
	rows, err = tx.Query(ctx, `SELECT f.fornecedor_id, p.nome, coalesce(p.telefone, p.celular, ''), coalesce(f.codigo_no_fornecedor,''),
			f.prazo_dias, f.qtd_minima::text, f.preco::text
		FROM item_fornecedores f JOIN pessoas p ON p.id = f.fornecedor_id WHERE f.item_id = $1 ORDER BY p.nome`, id)
	if err != nil {
		return it, err
	}
	it.Fornecedores, err = pgx.CollectRows(rows, pgx.RowToStructByPos[FornecedorItem])
	if err != nil {
		return it, err
	}
	rows, err = tx.Query(ctx, `SELECT c.componente_id, i.nome, app_casas(c.quantidade,3)::text FROM item_componentes c JOIN itens i ON i.id = c.componente_id WHERE c.item_id = $1 ORDER BY i.nome`, id)
	if err != nil {
		return it, err
	}
	it.Componentes, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Componente])
	if err != nil {
		return it, err
	}
	if err := anexo.PreencherFotos(ctx, tx, it.Componentes, func(c *Componente) (uuid.UUID, **uuid.UUID) { return c.ItemID, &c.FotoID }); err != nil {
		return it, err
	}
	rows, err = tx.Query(ctx, `SELECT v.id, coalesce(v.variacao,''), v.codigo, coalesce(v.codigo_barras,''),
			(SELECT app_casas(p.valor,2)::text FROM item_precos p JOIN tabelas_preco t ON t.id = p.tabela_id WHERE p.item_id = v.id AND t.ativo ORDER BY t.padrao DESC LIMIT 1)
		FROM itens v WHERE v.pai_id = $1 AND v.deleted_at IS NULL ORDER BY v.codigo`, id)
	if err != nil {
		return it, err
	}
	it.Variacoes, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Variacao, error) {
		var v Variacao
		err := r.Scan(&v.ID, &v.Variacao, &v.Codigo, &v.CodigoBarras, &v.Valor)
		return v, err
	})
	if err != nil {
		return it, err
	}
	if err := anexo.PreencherFotos(ctx, tx, it.Variacoes, func(v *Variacao) (uuid.UUID, **uuid.UUID) { return v.ID, &v.FotoID }); err != nil {
		return it, err
	}
	if err := preencherFotosProprias(ctx, tx, it.Variacoes); err != nil {
		return it, err
	}
	for i := range it.Variacoes {
		if it.Variacoes[i].Estoque, err = estoqueDe(ctx, tx, it.Variacoes[i].ID); err != nil {
			return it, err
		}
		for _, l := range it.Variacoes[i].Estoque {
			d := num.DecOuZero(l.Atual)
			total = total.Add(d)
		}
	}
	it.EstoqueTotal = num.TextoComCasas(total, 3)
	rows, err = tx.Query(ctx, `SELECT id, nome, ordem FROM anexos WHERE entidade = $1 AND entidade_id = $2 ORDER BY ordem, created_at`, string(tipo)+":foto", id)
	if err != nil {
		return it, err
	}
	it.Fotos, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Foto])
	return it, err
}

func estoqueDe(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]EstoqueLoja, error) {
	rows, err := tx.Query(ctx, `SELECT il.loja_id, l.nome, app_casas(il.minimo,3)::text, app_casas(il.maximo,3)::text, app_casas(il.atual,3)::text, app_casas(il.atual - `+reserva.SQLReservado("il.item_id", "il.loja_id")+`,3)::text FROM item_lojas il JOIN lojas l ON l.id = il.loja_id WHERE il.item_id = $1 ORDER BY l.nome`, id)
	if err != nil {
		return nil, err
	}
	lojas, err := pgx.CollectRows(rows, pgx.RowToStructByPos[EstoqueLoja])
	if err != nil {
		return nil, err
	}
	// OE-32: o disponível só aparece quando alguma loja da empresa reserva estoque
	if comReserva, err := reserva.EmpresaReserva(ctx, tx); err != nil {
		return nil, err
	} else if !comReserva {
		for i := range lojas {
			lojas[i].Disponivel = ""
		}
	}
	// o saldo das lojas sem acesso não aparece (vazio = "manter", então salvar o cadastro de volta não mexe nele)
	permitidas, restrito, err := perms.Restrito(ctx, tx)
	if err != nil || !restrito {
		return lojas, err
	}
	for i := range lojas {
		if !slices.Contains(permitidas, lojas[i].LojaID) {
			lojas[i].Atual, lojas[i].Disponivel = "", ""
		}
	}
	return lojas, nil
}

func (s *Service) Excluir(ctx context.Context, tipo Tipo, id uuid.UUID) error {
	if err := perms.Require(ctx, tipo.perm("excluir")); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := travarItens(ctx, tx, "(id = ANY($1) OR pai_id = ANY($1))", []uuid.UUID{id}); err != nil {
			return err
		}
		usado, err := emKitVivo(ctx, tx, []uuid.UUID{id})
		if err != nil {
			return err
		}
		if usado {
			return apperr.Conflict("Este item faz parte de um kit. Remova-o da composição antes de excluir.")
		}
		var apagados int64
		for _, passo := range PaisPrimeiro("") {
			tag, err := tx.Exec(ctx, `UPDATE itens SET deleted_at = now(), ativo = false WHERE (id = $1 OR pai_id = $1) AND `+passo+` AND tipo = $2 AND deleted_at IS NULL`, id, string(tipo))
			if err != nil {
				return err
			}
			apagados += tag.RowsAffected()
		}
		if apagados == 0 {
			return apperr.NotFound(tipo.nome())
		}
		// OE-10: as embalagens saem junto (o código delas fica livre para outro produto; as linhas antigas guardam a sigla e o fator)
		if _, err := tx.Exec(ctx, `DELETE FROM item_embalagens WHERE item_id = $1 OR item_id IN (SELECT id FROM itens WHERE pai_id = $1)`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, string(tipo), id, "excluido", nil)
	})
}

// travarItens trava (FOR UPDATE) os itens vivos que casam com onde (condição sobre os ids em $1), sempre em ordem de id para
// duas transações não travarem em ordem trocada. ITM-24: as exclusões chamam antes do kitVivo, com as linhas que vão apagar
// (a edição do produto, com todas as variações vivas, antes de gravar as que ficam);
// um kit que está sendo salvo com um destes itens (FOR SHARE em conferirComponentesTravando) faz a exclusão esperar, e o
// kitVivo, já depois da trava, enxerga o kit confirmado.
func travarItens(ctx context.Context, tx pgx.Tx, onde string, ids []uuid.UUID) error {
	// x:ok sql: onde é literal dos chamadores (Excluir, ExcluirGrupo, gravarVariacoes) ou loteEmMassa; os ids vão em $1
	_, err := tx.Exec(ctx, `SELECT 1 FROM itens WHERE `+onde+` AND deleted_at IS NULL ORDER BY id FOR UPDATE`, ids)
	return err
}

// conferirComponentesTravando confere de novo os componentes do kit, agora com FOR SHARE (ITM-24), com o mesmo 422 de confere.
func conferirComponentesTravando(ctx context.Context, tx pgx.Tx, componentes []Componente) error {
	ids := make([]uuid.UUID, len(componentes))
	for i, c := range componentes {
		ids[i] = c.ItemID
	}
	f := apperr.Fields{}
	if err := entidades.ConferirTravando(ctx, tx, f, "componentes", "itens", msgItemInexistente, db.TravaCompartilhada, ids...); err != nil {
		return err
	}
	return f.Err()
}

// emKitVivo diz se algum dos itens pedidos, ou uma variação viva deles (a exclusão do pai leva as variações junto),
// é componente de um kit ativo que não está sendo excluído no mesmo pedido. ITM-22: usado pela exclusão unitária e em massa.
func emKitVivo(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (bool, error) {
	_, kit, err := kitVivo(ctx, tx, ids)
	return kit != "", err
}

// kitVivo é o emKitVivo com os nomes: devolve o primeiro componente (a variação, se for uma) e o kit que o usa; kit vazio = nenhum.
// ITM-23: usado também ao tirar variações na edição do produto.
func kitVivo(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (componente, kit string, err error) {
	err = tx.QueryRow(ctx, `SELECT coalesce(nullif(p.variacao, ''), p.nome), k.nome FROM item_componentes c JOIN itens k ON k.id = c.item_id JOIN itens p ON p.id = c.componente_id
		WHERE (p.id = ANY($1) OR (p.pai_id = ANY($1) AND p.deleted_at IS NULL)) AND k.deleted_at IS NULL AND NOT (k.id = ANY($1))
		ORDER BY k.nome, p.nome LIMIT 1`, ids).Scan(&componente, &kit)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", nil
	}
	return componente, kit, err
}

func (s *Service) Eventos(ctx context.Context, tipo Tipo, id uuid.UUID) ([]audit.Evento, error) {
	if err := perms.Require(ctx, tipo.perm("ver")); err != nil {
		return nil, err
	}
	var out []audit.Evento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := db.ExigirExiste(ctx, tx, "itens", id, tipo.nome()); err != nil {
			return err
		}
		var err error
		out, err = audit.List(ctx, tx, string(tipo), id)
		return err
	})
	if out == nil {
		out = []audit.Evento{}
	}
	if err == nil && !perms.PodeVerCustos(ctx) {
		out = semCustoNoHistorico(out)
	}
	return audit.SemCampos(out, acesso.NomesProtegidos[ItemInput](ctx)), err // PERM-17
}

// camposDeCustoNoHistorico são os nomes (chaves do JSON do Item) do custo e do que o compõe: quem não tem relatorios.custos.ver
// não vê o de/para (mudancas) nem o nome deles na lista «campos» do evento. Fonte única: o teste confere contra Item.ocultarCustos.
// «precos» fica de fora: muda também com o preço de venda.
var camposDeCustoNoHistorico = []string{"custo", "custo_final", "custo_medio", "despesas_acessorias", "outras_despesas"}

// semCustoNoHistorico tira o de/para e o nome dos campos de custo do histórico de quem não tem relatorios.custos.ver (política do S-08):
// o preço de venda continua; o custo e as despesas que o compõem não. Evento «atualizado» que só mexeu em custo some da lista.
func semCustoNoHistorico(evs []audit.Evento) []audit.Evento {
	out := make([]audit.Evento, 0, len(evs))
	for _, e := range evs {
		if e, some := semCustoNoEvento(e); !some {
			out = append(out, e)
		}
	}
	return out
}

// semCustoNoEvento filtra um evento; some=true quando ele só tinha mudança de custo (nada visível para quem não vê custo).
func semCustoNoEvento(e audit.Evento) (ev audit.Evento, some bool) {
	if len(e.Dados) == 0 {
		return e, false
	}
	var d map[string]json.RawMessage
	if json.Unmarshal(e.Dados, &d) != nil {
		return e, false
	}
	mexeu := false
	var m map[string]json.RawMessage
	if raw, ok := d["mudancas"]; ok && json.Unmarshal(raw, &m) == nil {
		for _, k := range camposDeCustoNoHistorico {
			if _, ok := m[k]; ok {
				delete(m, k)
				mexeu = true
			}
		}
		if len(m) == 0 {
			delete(d, "mudancas")
		} else {
			d["mudancas"], _ = json.Marshal(m)
		}
	}
	var campos []string
	if raw, ok := d["campos"]; ok && json.Unmarshal(raw, &campos) == nil {
		visiveis := make([]string, 0, len(campos))
		for _, c := range campos {
			if !slices.Contains(camposDeCustoNoHistorico, c) {
				visiveis = append(visiveis, c)
			}
		}
		if len(visiveis) != len(campos) {
			mexeu = true
			d["campos"], _ = json.Marshal(visiveis)
			if len(visiveis) == 0 && len(m) == 0 && e.Acao == "atualizado" {
				return e, true
			}
		}
	}
	if !mexeu {
		return e, false
	}
	e.Dados, _ = json.Marshal(d)
	return e, false
}

// gravarGarantia (GAR-01): atualiza só os prazos informados; 0 remove (volta a nulo = sem garantia).
func gravarGarantia(ctx context.Context, tx pgx.Tx, id uuid.UUID, in ItemInput) error {
	meses := func(p *int) any {
		if p == nil || *p == 0 {
			return nil
		}
		return *p
	}
	if in.GarantiaMeses != nil {
		if _, err := tx.Exec(ctx, `UPDATE itens SET garantia_meses = $2 WHERE id = $1`, id, meses(in.GarantiaMeses)); err != nil {
			return err
		}
	}
	if in.GarantiaFornecedor != nil {
		if _, err := tx.Exec(ctx, `UPDATE itens SET garantia_fornecedor_meses = $2 WHERE id = $1`, id, meses(in.GarantiaFornecedor)); err != nil {
			return err
		}
	}
	return nil
}

// validarNCMCEST normaliza (só dígitos) e valida NCM (8) e CEST (7); vazio vale. Usado pelo cadastro e pelo ajuste em massa.
func validarNCMCEST(f apperr.Fields, ncm, cest string) (string, string) {
	ncm = br.Digits(ncm)
	if ncm != "" && len(ncm) != 8 {
		f.Add("ncm", "O NCM tem 8 números.")
	}
	cest = br.Digits(cest)
	if cest != "" && len(cest) != 7 {
		f.Add("cest", "O CEST tem 7 números.")
	}
	return ncm, cest
}

// preencherFotosProprias põe em cada variação as fotos enviadas para ela (sem a do produto), numa consulta só.
func preencherFotosProprias(ctx context.Context, tx pgx.Tx, variacoes []Variacao) error {
	if len(variacoes) == 0 {
		return nil
	}
	posicao := make(map[uuid.UUID]int, len(variacoes))
	ids := make([]uuid.UUID, len(variacoes))
	for i, v := range variacoes {
		ids[i], posicao[v.ID] = v.ID, i
	}
	rows, err := tx.Query(ctx, `SELECT entidade_id, id, nome, ordem FROM anexos WHERE entidade = 'produto:foto' AND entidade_id = ANY($1) ORDER BY ordem, created_at`, ids)
	if err != nil {
		return err
	}
	var dono uuid.UUID
	var f Foto
	_, err = pgx.ForEachRow(rows, []any{&dono, &f.ID, &f.Nome, &f.Ordem}, func() error {
		v := &variacoes[posicao[dono]]
		v.FotosProprias = append(v.FotosProprias, f)
		return nil
	})
	return err
}
