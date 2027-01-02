package migracao

import (
	"strings"
)

// Tipo é o que a planilha traz. A ordem da migração: pessoas → itens → saldos → contas.
type Tipo string

const (
	Pessoas Tipo = "pessoas"
	Itens   Tipo = "itens"
	Saldos  Tipo = "saldos"
	Contas  Tipo = "contas"
)

var Tipos = []Tipo{Pessoas, Itens, Saldos, Contas}

func (t Tipo) valido() bool {
	for _, x := range Tipos {
		if x == t {
			return true
		}
	}
	return false
}

// CampoMigracao é um campo do Nitrous que uma coluna da planilha pode preencher.
type CampoMigracao struct {
	Chave       string `json:"chave"`
	Nome        string `json:"nome"`
	Obrigatorio bool   `json:"obrigatorio" doc:"Sem este campo vinculado a uma coluna, a importação não é executada"`
}

type campoDef struct {
	CampoMigracao
	sinonimos []string // nomes de coluna reconhecidos, já na forma de chaveColuna
}

func c(chave, nome string, obrigatorio bool, sinonimos ...string) campoDef {
	return campoDef{CampoMigracao{chave, nome, obrigatorio}, sinonimos}
}

// Os nomes de coluna reconhecidos vêm do layout comum das exportações do GestãoClick e das planilhas de cadastro; o Rafael
// precisa conferir com um arquivo real (PENDENCIAS.md). Toda coluna pode ser ligada à mão na tela de mapeamento.
var catalogo = map[Tipo][]campoDef{
	Pessoas: {
		c("tipo_pessoa", "Tipo de pessoa (PF/PJ/EX)", false, "tipo", "tipo pessoa", "tipo de pessoa", "pessoa", "tipo de cadastro", "natureza"),
		c("nome", "Nome / nome fantasia", false, "nome", "nome fantasia", "fantasia", "nome cliente", "nome do cliente", "nome fornecedor", "nome do fornecedor", "nome transportadora", "nome da transportadora", "cliente", "fornecedor", "transportadora", "apelido"),
		c("razao_social", "Razão social", false, "razao social", "razao", "nome razao social", "nome razao", "nome empresarial"),
		c("documento", "CPF/CNPJ", false, "cpf", "cnpj", "cpf cnpj", "cnpj cpf", "documento", "doc", "cpf ou cnpj", "cnpj ou cpf", "cpf cnpj cliente", "cpf cnpj fornecedor"),
		c("rg", "RG", false, "rg", "identidade"),
		c("data_nascimento", "Data de nascimento", false, "nascimento", "data de nascimento", "data nascimento", "aniversario", "data de aniversario"),
		c("ie", "Inscrição estadual", false, "ie", "inscricao estadual", "insc estadual", "i e"),
		c("im", "Inscrição municipal", false, "im", "inscricao municipal", "insc municipal"),
		c("email", "E-mail", false, "email", "e mail", "correio eletronico", "email principal"),
		c("telefone", "Telefone", false, "telefone", "fone", "tel", "telefone comercial", "telefone fixo", "telefone 1"),
		c("celular", "Celular", false, "celular", "cel", "whatsapp", "telefone celular", "movel", "celular 1", "telefone 2"),
		c("site", "Site", false, "site", "website", "url", "pagina na internet"),
		c("responsavel", "Responsável", false, "responsavel", "pessoa de contato"),
		c("cep", "CEP", false, "cep", "codigo postal"),
		c("logradouro", "Logradouro", false, "logradouro", "endereco", "rua", "endereco logradouro"),
		c("numero", "Número", false, "numero", "n", "num", "numero endereco", "numero do endereco"),
		c("complemento", "Complemento", false, "complemento", "compl"),
		c("bairro", "Bairro", false, "bairro"),
		c("cidade", "Cidade", false, "cidade", "municipio", "nome da cidade"),
		c("uf", "UF", false, "uf", "estado", "sigla do estado"),
		c("limite_credito", "Limite de crédito", false, "limite", "limite de credito", "limite credito", "credito", "limite de compra"),
		c("observacoes", "Observações", false, "observacoes", "observacao", "obs", "anotacoes"),
		c("ativo", "Ativo (Sim/Não)", false, "ativo", "situacao", "status", "inativo"),
		c("contato_nome", "Nome do contato", false, "contato", "nome do contato", "nome contato", "contato nome"),
		c("contato_valor", "Telefone ou e-mail do contato", false, "telefone do contato", "contato telefone", "email do contato", "contato email", "fone do contato"),
	},
	Itens: {
		c("codigo", "Código interno", false, "codigo", "codigo interno", "cod", "referencia", "ref", "sku", "codigo do produto", "codigo do servico"),
		c("codigo_barras", "Código de barras (EAN)", false, "codigo de barras", "cod barras", "codigo barras", "ean", "gtin", "ean gtin", "gtin ean", "barras"),
		c("nome", "Nome", true, "nome", "produto", "servico", "nome do produto", "nome do servico", "descricao do produto", "descricao do servico", "titulo"),
		c("grupo", "Grupo", false, "grupo", "grupo de produtos", "categoria", "familia", "grupo do produto"),
		c("unidade", "Unidade (sigla)", false, "unidade", "un", "und", "unid", "unidade de medida", "unidade de venda"),
		c("custo", "Valor de custo", false, "custo", "valor de custo", "preco de custo", "valor custo", "custo unitario", "vr custo"),
		c("valor_venda", "Valor de venda", false, "valor de venda", "preco de venda", "preco", "venda", "valor venda", "valor", "vr venda", "preco venda"),
		c("ncm", "NCM", false, "ncm", "codigo ncm", "ncm sh"),
		c("cest", "CEST", false, "cest", "codigo cest"),
		c("origem", "Origem da mercadoria (0 a 8)", false, "origem", "origem da mercadoria", "origem mercadoria"),
		c("peso_bruto", "Peso bruto (kg)", false, "peso bruto", "peso", "peso kg"),
		c("peso_liquido", "Peso líquido (kg)", false, "peso liquido"),
		c("comissao", "Comissão (%)", false, "comissao", "comissao percentual", "comissao do vendedor"),
		c("descricao", "Descrição", false, "descricao", "observacoes", "observacao", "obs", "descricao detalhada", "descricao completa"),
		c("ativo", "Ativo (Sim/Não)", false, "ativo", "situacao", "status"),
	},
	Saldos: {
		c("codigo", "Código interno do produto", false, "codigo", "codigo interno", "cod", "referencia", "ref", "sku", "codigo do produto"),
		c("codigo_barras", "Código de barras (EAN)", false, "codigo de barras", "cod barras", "codigo barras", "ean", "gtin", "ean gtin", "barras"),
		c("nome", "Nome do produto (só conferência)", false, "nome", "produto", "nome do produto", "descricao", "descricao do produto"),
		c("quantidade", "Quantidade em estoque", true, "quantidade", "qtd", "qtde", "qde", "estoque", "estoque atual", "saldo", "saldo atual", "quantidade em estoque", "qtd em estoque", "quantidade atual"),
		c("custo", "Custo unitário", false, "custo", "custo unitario", "preco de custo", "valor de custo", "custo medio", "valor unitario"),
	},
	Contas: {
		c("numero_documento", "Número do documento", false, "numero documento", "documento", "n documento", "no documento", "numero", "n doc", "nr documento", "codigo"),
		c("descricao", "Descrição", false, "descricao", "historico", "referente a", "descricao do lancamento", "observacao do lancamento"),
		c("pessoa_documento", "CPF/CNPJ do cliente ou fornecedor", false, "cpf cnpj", "cnpj cpf", "cpf", "cnpj", "cpf cnpj cliente", "cpf cnpj fornecedor", "documento do cliente", "documento do fornecedor", "cpf ou cnpj"),
		c("pessoa_nome", "Nome do cliente ou fornecedor", false, "cliente", "fornecedor", "nome do cliente", "nome do fornecedor", "nome", "pessoa", "favorecido", "cliente fornecedor", "razao social", "nome cliente", "nome fornecedor"),
		c("vencimento", "Vencimento", true, "vencimento", "data vencimento", "data de vencimento", "venc", "dt vencimento", "data do vencimento"),
		c("competencia", "Emissão / competência", false, "emissao", "data emissao", "data de emissao", "competencia", "data", "data de competencia", "data competencia", "dt emissao"),
		c("valor", "Valor em aberto", true, "valor", "valor total", "valor da parcela", "valor original", "saldo", "valor em aberto", "saldo em aberto", "valor a pagar", "valor a receber", "total"),
		c("observacao", "Observação", false, "observacao", "observacoes", "obs"),
	},
}

// camposDe devolve os campos do tipo, na ordem do catálogo.
func camposDe(t Tipo) []CampoMigracao {
	out := make([]CampoMigracao, 0, len(catalogo[t]))
	for _, d := range catalogo[t] {
		out = append(out, d.CampoMigracao)
	}
	return out
}

// sugerir liga cada coluna ao campo de nome igual (sem acento, caixa nem pontuação) e, depois, ao campo cujo nome está
// contido nas palavras da coluna ("Valor de venda (R$)" → valor de venda). Cada campo recebe no máximo uma coluna.
func sugerir(t Tipo, colunas []string) map[string]string {
	m := map[string]string{}
	usados := map[string]bool{}
	chaves := make([]string, len(colunas))
	for i, col := range colunas {
		chaves[i] = chaveColuna(col)
	}
	for i, col := range colunas {
		if _, ja := m[col]; ja || chaves[i] == "" {
			continue
		}
		for _, d := range catalogo[t] {
			if usados[d.Chave] {
				continue
			}
			for _, s := range d.sinonimos {
				if chaves[i] == s {
					m[col], usados[d.Chave] = d.Chave, true
					break
				}
			}
			if _, ok := m[col]; ok {
				break
			}
		}
	}
	// segunda passada: colunas ainda sem campo, pelo sinônimo mais longo contido nas palavras da coluna
	for i, col := range colunas {
		if _, ja := m[col]; ja || chaves[i] == "" {
			continue
		}
		melhor, tam := "", 0
		palavras := " " + chaves[i] + " "
		for _, d := range catalogo[t] {
			if usados[d.Chave] {
				continue
			}
			for _, s := range d.sinonimos {
				if len(s) > tam && strings.Contains(palavras, " "+s+" ") {
					melhor, tam = d.Chave, len(s)
				}
			}
		}
		if melhor != "" {
			m[col], usados[melhor] = melhor, true
		}
	}
	return m
}
