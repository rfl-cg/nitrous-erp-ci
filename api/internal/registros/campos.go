package registros

import (
	"bytes"
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
)

// CampoDoRegistro é um campo alterado, já no texto da tela. Antes ou depois ausente: não informado.
type CampoDoRegistro struct {
	Campo  string  `json:"campo" doc:"Nome do campo em português"`
	Antes  *string `json:"antes"`
	Depois *string `json:"depois"`
}

// nomesCampo são os nomes dos campos que o histórico dos módulos cita. Chave sem nome aqui nunca vai para a resposta.
var nomesCampo = map[string]string{
	// rastreados (os mesmos nomes do histórico das fichas, ui/Mudancas.tsx)
	"valor_venda": "Preço de venda", "custo": "Custo", "despesas_acessorias": "Despesas acessórias", "outras_despesas": "Outras despesas",
	"comissao_pct": "Comissão (%)", "comissao_liberacao": "Liberação da comissão", "desconto_max_pct": "Desconto máximo (%)",
	"ativo": "Ativo", "total": "Total", "valor": "Valor", "desconto": "Desconto", "juros": "Juros", "vencimento": "Vencimento", "situacao": "Situação",
	"pedido_minimo": "Pedido mínimo", "preco_travado": "Preço travado", "preco_na_loja": "Preço na loja", "preco_loja_nome": "Loja com preço próprio", "max_parcelas": "Máximo de parcelas",
	"regra_formas": "Formas de pagamento permitidas", "regra_tabelas": "Tabelas de preço permitidas",
	// produto e serviço
	"nome": "Nome", "codigo": "Código", "codigo_barras": "Código de barras", "tipo": "Tipo", "grupo_id": "Grupo", "grupo_nome": "Nome do grupo",
	"unidade_id": "Unidade", "unidade_sigla": "Sigla da unidade", "unidade_compra_id": "Unidade de compra", "unidade_compra_sigla": "Sigla da unidade de compra",
	"fator_compra": "Fator de compra", "movimenta_estoque": "Movimenta estoque", "emite_nota": "Emite nota fiscal", "vendido_separado": "Vendido separadamente",
	"possui_variacoes": "Possui variações", "estoque_proprio_kit": "Estoque próprio do kit", "possui_composicao": "Possui composição",
	"custo_final": "Custo final", "custo_medio": "Custo médio", "peso_bruto": "Peso bruto", "peso_liquido": "Peso líquido", "largura": "Largura",
	"altura": "Altura", "comprimento": "Comprimento", "descricao": "Descrição", "ncm": "NCM", "cest": "CEST", "origem": "Origem da mercadoria",
	"cod_beneficio": "Código de benefício fiscal", "fci": "FCI", "produto_especifico": "Produto específico", "regras_fiscais": "Regras fiscais",
	"fiscal_servico": "Dados fiscais do serviço", "campos_extras": "Campos personalizados", "precos": "Preços", "lojas": "Estoque por loja",
	"estoque_total": "Estoque total", "fornecedores": "Fornecedores", "componentes": "Composição", "variacoes": "Variações",
	"aviso_venda": "Aviso na venda", "garantia_meses": "Garantia ao cliente (meses)", "garantia_fornecedor_meses": "Garantia do fornecedor (meses)",
	"controle_lote": "Controle de lote e validade", "localizacao": "Localização no estoque", "criado_por": "Cadastrado por", "criado_em": "Data do cadastro",
	// cliente, fornecedor e transportadora
	"tipo_pessoa": "Tipo de pessoa", "razao_social": "Razão social", "documento": "CPF ou CNPJ", "rg": "RG", "data_nascimento": "Data de nascimento",
	"ie": "Inscrição estadual", "ie_isento": "Isento de inscrição estadual", "orgao_publico": "Órgão público", "tipo_contribuinte": "Tipo de contribuinte",
	"im": "Inscrição municipal", "suframa": "Inscrição SUFRAMA", "responsavel": "Responsável", "email": "E-mail", "telefone": "Telefone",
	"celular": "Celular", "fax": "Fax", "site": "Site", "pais": "País", "vendedor_id": "Vendedor", "limite_credito": "Limite de crédito",
	"permite_exceder_limite": "Permite exceder o limite", "observacoes": "Observações", "venda_situacao": "Situação para venda",
	"venda_motivo": "Motivo da situação para venda", "venda_codigo_gerente": "Código do gerente", "venda_libera_em": "Liberação da venda em",
	"condicao_pagamento_id": "Condição de pagamento", "compra_situacao": "Situação para compra", "compra_motivo": "Motivo da situação para compra",
	"compra_libera_em": "Liberação da compra em", "matriz_id": "Matriz", "enderecos": "Endereços", "contatos": "Contatos",
}

// opcoesCampo traduz os valores guardados em código.
var opcoesCampo = map[string]map[string]string{
	"tipo_pessoa":        {"PF": "Pessoa física", "PJ": "Pessoa jurídica", "EX": "Estrangeiro"},
	"tipo_contribuinte":  {"1": "Contribuinte do ICMS", "2": "Contribuinte isento", "9": "Não contribuinte"},
	"venda_situacao":     {"liberado": "Liberado", "em_espera": "Em espera", "bloqueado": "Bloqueado"},
	"compra_situacao":    {"liberado": "Liberado", "em_espera": "Em espera", "bloqueado": "Bloqueado"},
	"comissao_liberacao": {"parcial": "Parcial", "integral": "Integral"},
	"tipo":               {"produto": "Produto", "servico": "Serviço"},
}

var (
	camposDinheiro = map[string]bool{"valor_venda": true, "custo": true, "custo_final": true, "custo_medio": true, "despesas_acessorias": true,
		"outras_despesas": true, "limite_credito": true, "total": true, "valor": true, "desconto": true, "juros": true, "pedido_minimo": true}
	camposData = map[string]bool{"vencimento": true, "data_nascimento": true, "venda_libera_em": true, "compra_libera_em": true}
	reDecimal  = regexp.MustCompile(`^-?\d+(\.\d+)?$`)
	reUUID     = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

type deParaGuardado struct {
	De     any
	Para   any
	Rotulo string
}

// lerDePara exige os dois lados: o filtro de campos restritos pode retirar um deles (a chave «para» é dado de contato), e o lado que
// falta não é «não informado».
func lerDePara(bruto []byte) (deParaGuardado, bool) {
	var m map[string]any
	dec := json.NewDecoder(bytes.NewReader(bruto))
	dec.UseNumber() // o número sai como foi gravado
	if dec.Decode(&m) != nil {
		return deParaGuardado{}, false
	}
	de, temDe := m["de"]
	para, temPara := m["para"]
	rotulo, _ := m["rotulo"].(string)
	return deParaGuardado{De: de, Para: para, Rotulo: rotulo}, temDe && temPara
}

// camposComNome são os campos guardados em identificador cujo nome a central mostra: os mesmos que a ficha do cadastro mostra.
var camposComNome = map[string]bool{"vendedor_id": true, "condicao_pagamento_id": true}

// camposDoEvento lê o que o módulo entregou (já filtrado): os de/para e os nomes dos campos alterados. Os formatos são os do
// histórico de produtos («mudancas» e «campos» em lista), funcionários e lançamentos («mudancas»), cadastros («campos» por nome),
// vendas e compras («total» e «situacao», ou «de»/«para» na mudança de situação) e do vencimento mudado pela fatura do cartão.
// Outro formato não é interpretado. `nomes` traduz os identificadores de camposComNome.
func camposDoEvento(objeto, acao string, dados []byte, nomes map[string]string) (campos []CampoDoRegistro, semValor []string, outros int) {
	campos, semValor = []CampoDoRegistro{}, []string{}
	var d struct {
		Mudancas map[string]json.RawMessage `json:"mudancas"`
		Campos   json.RawMessage            `json:"campos"`
		// venda, compra e fatura gravam o de/para na raiz
		Total      json.RawMessage `json:"total"`
		Situacao   json.RawMessage `json:"situacao"`
		Vencimento json.RawMessage `json:"vencimento"`
	}
	if json.Unmarshal(dados, &d) != nil {
		return
	}
	vistos := map[string]bool{}
	sem := func(chave string) {
		if nome := nomesCampo[chave]; nome != "" {
			semValor = append(semValor, nome)
		} else {
			outros++
		}
	}
	par := func(chave string, bruto []byte) {
		vistos[chave] = true
		m, completo := lerDePara(bruto)
		if !completo {
			sem(chave)
			return
		}
		nome, regra := nomesCampo[chave], chave
		if strings.HasPrefix(chave, "preco:") {
			nome, regra = "Preço", "valor_venda"
			if m.Rotulo != "" {
				nome += " (" + m.Rotulo + ")"
			}
		}
		antes, ok1 := textoDoValor(regra, m.De, nomes)
		depois, ok2 := textoDoValor(regra, m.Para, nomes)
		if nome == "" || !ok1 || !ok2 {
			sem(chave)
			return
		}
		campos = append(campos, CampoDoRegistro{Campo: nome, Antes: antes, Depois: depois})
	}
	for _, k := range slices.Sorted(maps.Keys(d.Mudancas)) {
		par(k, d.Mudancas[k])
	}
	switch objeto {
	case "produto", "servico":
		var nomes []string
		if json.Unmarshal(d.Campos, &nomes) == nil {
			slices.Sort(nomes)
			for _, k := range nomes {
				// o preço de cada tabela já está nos de/para
				if !vistos[k] && !(k == "precos" && temPreco(d.Mudancas)) {
					sem(k)
				}
			}
		}
	case "cliente", "fornecedor", "transportadora":
		var m map[string]json.RawMessage
		if json.Unmarshal(d.Campos, &m) == nil {
			for _, k := range slices.Sorted(maps.Keys(m)) {
				if bytes.HasPrefix(bytes.TrimSpace(m[k]), []byte("{")) {
					par(k, m[k])
				} else {
					sem(k)
				}
			}
		}
	}
	// o total da venda é gravado mesmo sem mudar: só entra o que difere
	solto := func(chave string, bruto []byte) {
		m, completo := lerDePara(bruto)
		if !completo {
			return
		}
		antes, ok1 := textoDoValor(chave, m.De, nomes)
		depois, ok2 := textoDoValor(chave, m.Para, nomes)
		if !ok1 || !ok2 || (antes == nil && depois == nil) || (antes != nil && depois != nil && *antes == *depois) {
			return
		}
		campos = append(campos, CampoDoRegistro{Campo: nomesCampo[chave], Antes: antes, Depois: depois})
	}
	switch {
	case (objeto == "pedido" || objeto == "compra") && acao == "situacao_alterada":
		solto("situacao", dados)
	case (objeto == "pedido" || objeto == "compra") && acao == "atualizado":
		solto("total", d.Total)
		solto("situacao", d.Situacao)
	case objeto == "lancamento" && acao == "atualizado":
		solto("vencimento", d.Vencimento)
	}
	slices.SortStableFunc(campos, func(a, b CampoDoRegistro) int { return strings.Compare(a.Campo, b.Campo) })
	slices.Sort(semValor)
	return
}

func temPreco(m map[string]json.RawMessage) bool {
	for k := range m {
		if strings.HasPrefix(k, "preco:") {
			return true
		}
	}
	return false
}

// textoDoValor é o valor como a tela mostra; ok=false quando ele não pode ser exibido (lista, objeto ou identificador interno sem nome).
func textoDoValor(chave string, v any, nomes map[string]string) (*string, bool) {
	var t string
	switch x := v.(type) {
	case nil:
		return nil, true
	case bool:
		t = "Não"
		if x {
			t = "Sim"
		}
	case json.Number:
		t = x.String()
	case string:
		t = x
	default:
		return nil, false
	}
	if strings.TrimSpace(t) == "" {
		return nil, true
	}
	if reUUID.MatchString(t) {
		if n := nomes[t]; n != "" && camposComNome[chave] {
			return &n, true
		}
		return nil, false
	}
	if o := opcoesCampo[chave]; o != nil {
		n, ok := o[t]
		if !ok {
			return nil, false
		}
		return &n, true
	}
	switch {
	case camposData[chave]:
		t = br.DataBR(t)
	case reDecimal.MatchString(t) && camposDinheiro[chave]:
		t = br.ReaisUnitario(decimal.RequireFromString(t), 8) // preço unitário não perde casas
	case reDecimal.MatchString(t) && (strings.HasSuffix(chave, "_pct") || strings.HasPrefix(chave, "peso_")):
		t = br.Virgula(t)
	}
	return &t, true
}
