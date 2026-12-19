package conector

import (
	"context"
	"strings"

	"github.com/shopspring/decimal"
)

// Publicar anúncios (CV-08). É uma capacidade OPCIONAL: o canal que a oferece implementa Publicador e declara
// Recursos.Publicar. O service só chama o que o canal declara (como nos outros recursos), e a Shopee entra depois implementando
// esta mesma interface, sem mudar o service nem a tela.

// CategoriaSugerida é uma categoria que o canal prevê para o título.
type CategoriaSugerida struct {
	ID      string
	Nome    string
	Caminho []string // da raiz até a categoria
	Dominio string
}

// CategoriaCanal é uma categoria completa. Só se publica em categoria folha.
type CategoriaCanal struct {
	ID      string
	Nome    string
	Caminho []string
	Folha   bool
}

// OpcaoAtributo é um valor possível de um atributo de lista.
type OpcaoAtributo struct{ ID, Nome string }

// Tipos de valor de um atributo (neutros; o conector traduz os do canal).
const (
	AtribTexto         = "texto"
	AtribNumero        = "numero"
	AtribNumeroUnidade = "numero_unidade"
	AtribLista         = "lista"
	AtribBooleano      = "booleano"
)

// AtributoCanal é um atributo que a categoria aceita ou exige.
type AtributoCanal struct {
	ID          string
	Nome        string
	Tipo        string
	Obrigatorio bool
	Opcoes      []OpcaoAtributo
	Unidades    []string
	TamanhoMax  int
	Dica        string
}

// TipoAnuncio é um tipo de anúncio (clássico, premium…) com a tarifa estimada para o preço consultado.
type TipoAnuncio struct {
	ID     string
	Nome   string
	Tarifa decimal.Decimal // valor estimado da tarifa de venda para o preço consultado
}

// OpcaoEnvio é um modo de envio que a categoria aceita.
type OpcaoEnvio struct{ ID, Nome string }

// OpcoesVenda é o que o vendedor escolhe ao publicar naquela categoria e preço.
type OpcoesVenda struct {
	Tipos     []TipoAnuncio
	Condicoes []OpcaoAtributo
	Envios    []OpcaoEnvio
}

// FotoEnvio é uma foto a enviar ao canal.
type FotoEnvio struct {
	Nome  string
	Tipo  string // tipo MIME
	Bytes []byte
}

// FotoCanal é a foto já hospedada no canal.
type FotoCanal struct{ ID, URL string }

// ValorAtributo é o valor escolhido para um atributo: o id da opção (lista) ou o texto digitado.
type ValorAtributo struct {
	ID      string
	ValorID string
	Valor   string
	Unidade string
}

// Frete é a escolha de envio do anúncio.
type Frete struct {
	Modo          string // id de OpcaoEnvio
	RetiradaLocal bool
	FreteGratis   bool
}

// NovoAnuncio é o pedido de criação, já validado pelo service e com as fotos já enviadas ao canal.
type NovoAnuncio struct {
	Titulo      string
	Descricao   string
	CategoriaID string
	Condicao    string // novo, usado, recondicionado
	TipoAnuncio string
	Preco       decimal.Decimal
	Qtd         int
	SKU         string
	Marcador    string   // marca única desta publicação (reconciliação depois de resposta perdida); vai num campo que o canal devolve e deixa buscar
	Fotos       []string // ids das fotos no canal, a primeira é a principal
	Atributos   []ValorAtributo
	Frete       Frete
}

// ErroCampo é um erro de validação do canal ligado ao campo do formulário do Nitrous («titulo», «categoria», «preco»,
// «quantidade», «fotos», «tipo_anuncio», «condicao», «frete», «descricao» ou «atributos.<ID>»). Campo vazio é um erro geral.
type ErroCampo struct{ Campo, Codigo, Msg string }

// ErrValidacao: o canal recusou o anúncio e disse o que está errado. Repetir sem corrigir não resolve; os campos voltam ao vendedor.
type ErrValidacao struct {
	Msg    string
	Campos []ErroCampo
}

func (e *ErrValidacao) Error() string {
	if e.Msg != "" {
		return e.Msg
	}
	var m []string
	for _, c := range e.Campos {
		m = append(m, c.Msg)
	}
	return strings.Join(m, "; ")
}

// Publicador é a capacidade de publicar anúncios.
type Publicador interface {
	// PreverCategorias sugere categorias para o título (a mais provável primeiro).
	PreverCategorias(ctx context.Context, c Credencial, titulo string) ([]CategoriaSugerida, error)
	Categoria(ctx context.Context, c Credencial, id string) (CategoriaCanal, error)
	AtributosCategoria(ctx context.Context, c Credencial, categoriaID string) ([]AtributoCanal, error)
	OpcoesVenda(ctx context.Context, c Credencial, categoriaID string, preco decimal.Decimal) (OpcoesVenda, error)
	EnviarFoto(ctx context.Context, c Credencial, f FotoEnvio) (FotoCanal, error)
	// Publicar cria o anúncio. Erro de regra do canal volta como *ErrValidacao.
	Publicar(ctx context.Context, c Credencial, n NovoAnuncio) (Anuncio, error)
	// BuscarPorSKU lista os anúncios do vendedor com este SKU (reconciliação depois de uma resposta perdida).
	BuscarPorSKU(ctx context.Context, c Credencial, sku string) ([]Anuncio, error)
}

// PrefixoMarcador começa o marcador único que o Nitrous grava em cada anúncio que publica («NTX-<id da publicação>»).
const PrefixoMarcador = "NTX-"
