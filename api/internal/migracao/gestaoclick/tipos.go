package gestaoclick

import (
	"bytes"
	"encoding/json"
	"sort"
	"strings"

	"nitrous/api/internal/platform/num"
)

// Os formatos seguem a documentação oficial (OpenAPI de https://api.gestaoclick.com/docs, novembro de 2026). A API manda
// quase tudo como texto ("1", "80.0000"), às vezes número, às vezes null; listas às vezes chegam como objeto. Os tipos Txt,
// Num e Lista aceitam todas essas formas, e campo que não vier fica vazio: ajustar um formato é mudar só este arquivo.

// Txt aceita texto, número, booleano ou null.
type Txt string

func (t *Txt) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	switch {
	case len(b) == 0 || string(b) == "null":
		*t = ""
	case b[0] == '"':
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*t = Txt(strings.TrimSpace(s))
	case b[0] == '{' || b[0] == '[':
		*t = ""
	default:
		*t = Txt(string(b))
	}
	return nil
}

func (t Txt) S() string { return string(t) }

// Bool lê "1", "true", "sim" como verdadeiro.
func (t Txt) Bool() bool {
	switch strings.ToLower(string(t)) {
	case "1", "true", "sim", "s", "ativo":
		return true
	}
	return false
}

// Num aceita número ou texto com número (ponto decimal); o resto vira zero. Só guarda contadores e códigos
// (páginas, totais, code): a leitura passa por decimal (nunca float64) e fica com a parte inteira.
type Num int64

func (n *Num) UnmarshalJSON(b []byte) error {
	var t Txt
	if err := t.UnmarshalJSON(b); err != nil {
		return err
	}
	s := strings.TrimSpace(string(t))
	if strings.Contains(s, ",") { // formato BR não é aceito aqui: vira zero, como antes
		s = ""
	}
	d, _ := num.Texto(s)
	*n = Num(d.IntPart())
	return nil
}

// Lista aceita lista, objeto (os valores, na ordem das chaves) ou null.
type Lista[T any] []T

func (l *Lista[T]) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		*l = nil
		return nil
	}
	switch b[0] {
	case '[':
		var raw []json.RawMessage
		if err := json.Unmarshal(b, &raw); err != nil {
			return err
		}
		out := make([]T, 0, len(raw))
		for _, r := range raw {
			var v T
			if json.Unmarshal(r, &v) == nil {
				out = append(out, v)
			}
		}
		*l = out
	case '{':
		var m map[string]json.RawMessage
		if err := json.Unmarshal(b, &m); err != nil {
			return err
		}
		chaves := make([]string, 0, len(m))
		for k := range m {
			chaves = append(chaves, k)
		}
		sort.Strings(chaves)
		out := make([]T, 0, len(m))
		for _, k := range chaves {
			var v T
			if json.Unmarshal(m[k], &v) == nil {
				out = append(out, v)
			}
		}
		*l = out
	default:
		*l = nil
	}
	return nil
}

// Decodificar lê um registro cru no tipo do recurso.
func Decodificar(raw json.RawMessage, v any) error { return json.Unmarshal(raw, v) }

// ---------- Cadastros ----------

type Loja struct {
	ID   Txt `json:"id"`
	Nome Txt `json:"nome"`
}

type Contato struct {
	Contato struct {
		Nome       Txt `json:"nome"`
		Contato    Txt `json:"contato"`
		Cargo      Txt `json:"cargo"`
		Observacao Txt `json:"observacao"`
	} `json:"contato"`
}

type Endereco struct {
	Endereco struct {
		CEP         Txt `json:"cep"`
		Logradouro  Txt `json:"logradouro"`
		Numero      Txt `json:"numero"`
		Complemento Txt `json:"complemento"`
		Bairro      Txt `json:"bairro"`
		NomeCidade  Txt `json:"nome_cidade"`
		Estado      Txt `json:"estado"`
	} `json:"endereco"`
}

// Pessoa serve a clientes, fornecedores e transportadoras (o mesmo formato).
type Pessoa struct {
	ID                 Txt             `json:"id"`
	TipoPessoa         Txt             `json:"tipo_pessoa"`
	Nome               Txt             `json:"nome"`
	RazaoSocial        Txt             `json:"razao_social"`
	CNPJ               Txt             `json:"cnpj"`
	CPF                Txt             `json:"cpf"`
	RG                 Txt             `json:"rg"`
	InscricaoEstadual  Txt             `json:"inscricao_estadual"`
	InscricaoMunicipal Txt             `json:"inscricao_municipal"`
	DataNascimento     Txt             `json:"data_nascimento"`
	Telefone           Txt             `json:"telefone"`
	Celular            Txt             `json:"celular"`
	Email              Txt             `json:"email"`
	Ativo              Txt             `json:"ativo"`
	Observacoes        Txt             `json:"observacoes"`
	Contatos           Lista[Contato]  `json:"contatos"`
	Enderecos          Lista[Endereco] `json:"enderecos"`
	// só clientes
	LimiteCredito    Txt `json:"limite_credito"`
	PermiteExceder   Txt `json:"permitir_ultrapassar_limite_credito"`
	TipoContribuinte Txt `json:"tipo_contribuinte"`
	VendedorID       Txt `json:"vendedor_id"`
}

type Funcionario struct {
	ID       Txt `json:"id"`
	Nome     Txt `json:"nome"`
	CPF      Txt `json:"cpf"`
	Email    Txt `json:"email"`
	Telefone Txt `json:"telefone"`
	Celular  Txt `json:"celular"`
	Celular1 Txt `json:"celular1"`
	Ativo    Txt `json:"ativo"`
}

type Grupo struct {
	ID   Txt `json:"id"`
	Nome Txt `json:"nome"`
}

type ValorProduto struct {
	TipoID     Txt `json:"tipo_id"`
	NomeTipo   Txt `json:"nome_tipo"`
	ValorCusto Txt `json:"valor_custo"`
	ValorVenda Txt `json:"valor_venda"`
}

type Variacao struct {
	Variacao struct {
		ID          Txt                 `json:"id"`
		Nome        Txt                 `json:"nome"`
		Codigo      Txt                 `json:"codigo"`
		CodigoBarra Txt                 `json:"codigo_barra"`
		Estoque     Txt                 `json:"estoque"`
		Valores     Lista[ValorProduto] `json:"valores"`
	} `json:"variacao"`
}

type Produto struct {
	ID               Txt                 `json:"id"`
	Nome             Txt                 `json:"nome"`
	CodigoInterno    Txt                 `json:"codigo_interno"`
	CodigoBarra      Txt                 `json:"codigo_barra"`
	PossuiVariacao   Txt                 `json:"possui_variacao"`
	PossuiComposicao Txt                 `json:"possui_composicao"`
	MovimentaEstoque Txt                 `json:"movimenta_estoque"`
	Peso             Txt                 `json:"peso"`
	Largura          Txt                 `json:"largura"`
	Altura           Txt                 `json:"altura"`
	Comprimento      Txt                 `json:"comprimento"`
	Ativo            Txt                 `json:"ativo"`
	GrupoID          Txt                 `json:"grupo_id"`
	NomeGrupo        Txt                 `json:"nome_grupo"`
	Descricao        Txt                 `json:"descricao"`
	SiglaUnidade     Txt                 `json:"sigla_unidade"`
	Unidade          Txt                 `json:"unidade"`
	Estoque          Txt                 `json:"estoque"`
	ValorCusto       Txt                 `json:"valor_custo"`
	ValorVenda       Txt                 `json:"valor_venda"`
	Valores          Lista[ValorProduto] `json:"valores"`
	Variacoes        Lista[Variacao]     `json:"variacoes"`
	Fotos            Lista[Txt]          `json:"fotos"` // endereços (URL) das fotos
	Fiscal           struct {
		NCM         Txt `json:"ncm"`
		CEST        Txt `json:"cest"`
		Origem      Txt `json:"origem"`
		PesoLiquido Txt `json:"peso_liquido"`
		PesoBruto   Txt `json:"peso_bruto"`
	} `json:"fiscal"`
}

type Servico struct {
	ID          Txt `json:"id"`
	Codigo      Txt `json:"codigo"`
	Nome        Txt `json:"nome"`
	ValorVenda  Txt `json:"valor_venda"`
	Observacoes Txt `json:"observacoes"`
}

// EstoqueItem é uma linha de GET /relatorios/estoque?loja_id= (posição de hoje por produto e variação).
type EstoqueItem struct {
	ProdutoID   Txt `json:"produto_id"`
	Codigo      Txt `json:"codigo"`
	CodigoBarra Txt `json:"codigo_barra"`
	Nome        Txt `json:"nome"`
	Variacao    Txt `json:"variacao"`
	Estoque     Txt `json:"estoque"`
	ValorCusto  Txt `json:"valor_custo"`
	// só a posição de estoque traz a unidade e os limites (GET /produtos não tem unidade)
	Unidade       Txt `json:"unidade"`
	EstoqueMinimo Txt `json:"estoque_minimo"`
	EstoqueMaximo Txt `json:"estoque_maximo"`
}

// ---------- Movimento (histórico e contas) ----------

// Pedido serve a vendas e orçamentos (o mesmo formato).
type Pedido struct {
	ID           Txt `json:"id"`
	Codigo       Txt `json:"codigo"`
	ClienteID    Txt `json:"cliente_id"`
	NomeCliente  Txt `json:"nome_cliente"`
	NomeVendedor Txt `json:"nome_vendedor"`
	Data         Txt `json:"data"`
	NomeSituacao Txt `json:"nome_situacao"`
	ValorTotal   Txt `json:"valor_total"`
	NomeLoja     Txt `json:"nome_loja"`
}

type Compra struct {
	ID             Txt `json:"id"`
	Codigo         Txt `json:"codigo"`
	FornecedorID   Txt `json:"fornecedor_id"`
	NomeFornecedor Txt `json:"nome_fornecedor"`
	DataEmissao    Txt `json:"data_emissao"`
	NomeSituacao   Txt `json:"nome_situacao"`
	NumeroNFE      Txt `json:"numero_nfe"`
	ValorTotal     Txt `json:"valor_total"`
}

// Lancamento serve a recebimentos e pagamentos (o mesmo formato).
type Lancamento struct {
	ID                 Txt `json:"id"`
	Codigo             Txt `json:"codigo"`
	Descricao          Txt `json:"descricao"`
	Valor              Txt `json:"valor"`
	ValorTotal         Txt `json:"valor_total"`
	Entidade           Txt `json:"entidade"`
	ClienteID          Txt `json:"cliente_id"`
	NomeCliente        Txt `json:"nome_cliente"`
	FornecedorID       Txt `json:"fornecedor_id"`
	NomeFornecedor     Txt `json:"nome_fornecedor"`
	TransportadoraID   Txt `json:"transportadora_id"`
	NomeTransportadora Txt `json:"nome_transportadora"`
	FuncionarioID      Txt `json:"funcionario_id"`
	NomeFuncionario    Txt `json:"nome_funcionario"`
	Liquidado          Txt `json:"liquidado"`
	DataVencimento     Txt `json:"data_vencimento"`
	DataLiquidacao     Txt `json:"data_liquidacao"`
	DataCompetencia    Txt `json:"data_competencia"`
	NomePlanoConta     Txt `json:"nome_plano_conta"`
	NomeFormaPagamento Txt `json:"nome_forma_pagamento"`
	LojaID             Txt `json:"loja_id"`
}

// NotaFiscal serve a NF-e (notas_fiscais_produtos) e NFC-e (notas_fiscais_consumidores).
type NotaFiscal struct {
	ID               Txt `json:"id"`
	LojaID           Txt `json:"loja_id"`
	PedidoID         Txt `json:"pedido_id"`
	CompraID         Txt `json:"compra_id"`
	Chave            Txt `json:"chave"`
	Modelo           Txt `json:"modelo"`
	Serie            Txt `json:"serie"`
	NumeroNF         Txt `json:"numero_nf"`
	DataEmissao      Txt `json:"data_emissao"`
	TipoNF           Txt `json:"tipo_nf"`
	NaturezaOperacao Txt `json:"natureza_operacao"`
	DestinatarioID   Txt `json:"destinatario_id"`
	DestinatarioNome Txt `json:"destinatario_nome"`
	DestinatarioCNPJ Txt `json:"destinatario_cnpj"`
	DestinatarioCPF  Txt `json:"destinatario_cpf"`
	ValorTotalNF     Txt `json:"valor_total_nf"`
	SituacaoNF       Txt `json:"situacao_nf"`
}

type NotaServico struct {
	ID                      Txt `json:"id"`
	LojaID                  Txt `json:"loja_id"`
	PedidoID                Txt `json:"pedido_id"`
	Codigo                  Txt `json:"codigo"`
	RPS                     Txt `json:"rps"`
	Numero                  Txt `json:"numero"`
	CodigoVerificacao       Txt `json:"codigo_verificacao"`
	DataEmissao             Txt `json:"data_emissao"`
	DestinatarioIDCliente   Txt `json:"destinatario_id_cliente"`
	DestinatarioNomeCliente Txt `json:"destinatario_nome_cliente"`
	ValorTotal              Txt `json:"valor_total"`
	Situacao                Txt `json:"situacao"`
}

// NotaEntrada é uma nota recebida (GET /notas_fiscais_compras): NF-e da SEFAZ ou XML importado. A API não entrega o XML.
type NotaEntrada struct {
	ID            Txt `json:"id"`
	LojaID        Txt `json:"loja_id"`
	Tipo          Txt `json:"tipo"`
	Chave         Txt `json:"chave"`
	NumeroNFSe    Txt `json:"numero_nfse"`
	DataEmissao   Txt `json:"data_emissao"`
	Fornecedor    Txt `json:"fornecedor"`
	ValorTotal    Txt `json:"valor_total"`
	NomeSituacao  Txt `json:"nome_situacao"`
	SituacaoXML   Txt `json:"situacao_xml"`
	XMLDisponivel Txt `json:"xml_disponivel"`
	CompraID      Txt `json:"compra_id"`
}
