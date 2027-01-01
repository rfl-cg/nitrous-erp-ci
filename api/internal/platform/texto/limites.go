package texto

import (
	"fmt"
	"unicode/utf8"

	"nitrous/api/internal/platform/apperr"
)

// Tetos dos campos de texto livre dos cadastros (SEG-33). Cada número mora só aqui: as tags `maxLength` dos tipos de entrada
// repetem o valor (o schema OpenAPI precisa de literal) e TestLimitesDasTagsIguaisAsConstantes reprova se divergirem. Contam
// caracteres (runas), não bytes. Só sobem: o que cabe hoje continua cabendo. Não há CHECK no banco: dado antigo maior que o teto
// continua legível, e a edição só pede para encurtar o campo que passou.
const (
	MaxNome          = 150  // nome de pessoa, funcionário, produto e fantasia (a NF-e corta o xNome em 60 no emissor)
	MaxRazaoSocial   = 150  // razão social
	MaxEmail         = 254  // RFC 5321, o mesmo teto de EmailValido
	MaxTelefone      = 30   // telefone e celular, com DDD, máscara e ramal
	MaxSite          = 200  // endereço do site
	MaxObservacoes   = 2000 // observações internas do cadastro
	MaxDescricaoItem = 2000 // descrição do produto ou serviço e do item da nota
	// observação do recebimento de compra: no celular leva também as avarias dos itens não recebidos
	MaxObservacaoRecebimento = 4000
)

// Campos aninhados dos cadastros e de apoio (SEG-35). Os valores vieram do maior que cabe hoje no E2E, nos testes e nas colunas
// (o maior logradouro de teste tem 25 caracteres, o maior código de barras 44): só passam do que alguém digita de verdade.
const (
	MaxEndereco       = 120 // logradouro, bairro e cidade (o schema da NF-e tem 60 em xLgr, xBairro e xMun: o emissor corta na nota)
	MaxComplemento    = 60  // complemento do endereço (xCpl da NF-e tem até 60)
	MaxNumeroEndereco = 20  // número do endereço («S/N», «1234-B», «km 12»; a NF-e aceita até 60)
	MaxContatoNome    = MaxNome
	MaxContatoValor   = MaxEmail // o contato é telefone, celular ou e-mail: cabe o maior dos três
	MaxCodigoBarras   = 60       // EAN/GTIN tem até 14 dígitos; sobra para código interno e linha digitável curta
	MaxRotulo         = 60       // rótulo curto: variação do produto («Coco · 500 ml»)
	MaxTextoCurto     = 500      // observação de contato e texto livre da etiqueta
	MaxTituloAnuncio  = 200      // título do anúncio no canal; o limite de cada canal (ML: 60) é conferido à parte, pelo conector
	MaxCodigoCupom    = 30       // o mesmo do cadastro do cupom (itens.reCodigoCupom)
	MaxCodigoVale     = 30       // código do vale-compra (o gerado é «VC-» e 8 caracteres)
	MaxJustificativa  = 255      // cancelamento e inutilização de nota (15 a 255 na SEFAZ)
	MaxCorrecao       = 1000     // texto da carta de correção (15 a 1000 na SEFAZ)

	MaxJustificativaContingencia = 256 // entrada em contingência (xJust, 15 a 256 no leiaute da NF-e)
)

// Tetos das listas de entrada (SEG-37), o irmão dos tetos de texto: sem eles o corpo de 1 MB carrega 200 mil ids, 100 mil
// parcelas ou 50 mil contatos, que viram um `IN (…)` gigante, um laço de gravações ou uma ficha que não abre. As tags `maxItems`
// dos tipos de entrada repetem o número (o schema OpenAPI precisa de literal) e TestLimitesDasTagsIguaisAsConstantes reprova se
// divergirem; o service confere com CabeLista, para valer também no MCP (que não lê a tag) e na importação. Só sobem, e cada um
// fica bem acima do maior uso real (E2E, testes, telas, importadores, o XML da NF-e): o que cabe hoje continua cabendo. As listas de
// linhas do documento (itens, ids de ação em massa) têm teto próprio, de 200 a 1000, nas tags dos próprios tipos.
const (
	MaxIDsLote           = 1000 // ids que o usuário escolhe numa lista (o mesmo da ação em massa de produtos e cadastros; a página tem até 500)
	MaxLojas             = 200  // lojas (filiais) de uma empresa, em qualquer lista de lojas
	MaxLinhasFilho       = 200  // linhas filhas de uma ficha: contatos, endereços, preços, componentes, fornecedores, regras fiscais, rateios
	MaxParcelas          = 120  // parcelas de um documento (o mesmo do parcelamento do Financeiro e do bloco cobr da NF-e)
	MaxColunas           = 100  // colunas, campos e agrupamentos de um relatório, de um layout ou de uma etiqueta
	MaxOpcoes            = 500  // opções de um conjunto pequeno e conhecido: opções de lista, valores de grade, UFs, dias, tipos, grupos
	MaxDestinatarios     = 200  // usuários da empresa escolhidos para receber um aviso ou ser mencionados
	MaxPermissoes        = 1000 // permissões de um grupo (o catálogo tem ~250; sobra para o crescimento)
	MaxGruposSimulacao   = 50   // grupos de uma pessoa na simulação de acesso, via HTTP ou MCP
	MaxGruposPolitica    = 200  // grupos selecionados na exportação ou enviados na importação
	MaxEscopos           = 50   // escopos de uma chave de API ou de um convite do contador
	MaxVariacoes         = 1000 // variações de um produto ou de um anúncio (grade de cor × tamanho)
	MaxPagamentosNota    = 100  // detPag da NF-e (1 a 100)
	MaxNFeReferenciadas  = 500  // NFref da NF-e (até 500)
	MaxItensCotacao      = 500  // linhas de uma cotação (o mesmo teto de CotacaoInput.itens)
	MaxParadasRota       = 100  // clientes de uma rota de visita (o mesmo de RotaVisitaInput.paradas)
	MaxVariaveisModelo   = 20   // variáveis {{n}} de um modelo do WhatsApp oficial no envio de pedido e boleto
	MaxContasDesmarcadas = 5000 // contas em aberto que a pessoa marca como já pagas na revisão da migração
)

// CabeLista registra em f o erro do campo quando a lista tem mais de max itens e diz se coube. rotulo leva o artigo («A lista de
// contatos») e a mensagem fica «A lista de contatos passa de 200 itens.». É o Cabe das listas: vale para quem grava pela API, pelo
// MCP e pela importação, que não passam pela tag `maxItems`. n é o len da lista.
func CabeLista(f apperr.Fields, campo string, n, max int, rotulo string) bool {
	if n <= max {
		return true
	}
	f.Add(campo, fmt.Sprintf("%s excede %d itens.", rotulo, max))
	return false
}

// Cabe registra em f o erro do campo quando valor passa de max caracteres (runas) e diz se coube. rotulo leva o artigo, no
// padrão das mensagens do produto: Cabe(f, "nome", v, MaxNome, "O nome") → «O nome passa de 150 caracteres.». Vale para quem
// grava pela API, pelo MCP e pela importação (o erro vira o da linha, sem cortar o texto em silêncio).
func Cabe(f apperr.Fields, campo, valor string, max int, rotulo string) bool {
	if utf8.RuneCountInString(valor) <= max {
		return true
	}
	f.Add(campo, fmt.Sprintf("%s excede %d caracteres.", rotulo, max))
	return false
}

// CabeEndereco confere os cinco textos de um endereço (logradouro, número, complemento, bairro e cidade) nos tetos do cadastro
// (MaxEndereco, MaxNumeroEndereco e MaxComplemento) e diz se todos couberam. pre abre o nome de cada campo («enderecos[0].»,
// «destinatario.», «tomador.»; vazio = o nome puro). Um só lugar para o cadastro, as notas, o pedido e o funcionário: cada um
// tem o mesmo endereço e o mesmo teto (SEG-36). O CEP e a UF têm formato próprio e ficam com quem chama.
func CabeEndereco(f apperr.Fields, pre, logradouro, numero, complemento, bairro, cidade string) bool {
	ok := Cabe(f, pre+"logradouro", logradouro, MaxEndereco, "O logradouro")
	ok = Cabe(f, pre+"numero", numero, MaxNumeroEndereco, "O número") && ok
	ok = Cabe(f, pre+"complemento", complemento, MaxComplemento, "O complemento") && ok
	ok = Cabe(f, pre+"bairro", bairro, MaxEndereco, "O bairro") && ok
	return Cabe(f, pre+"cidade", cidade, MaxEndereco, "A cidade") && ok
}
