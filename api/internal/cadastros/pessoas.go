// Package cadastros implementa o módulo Cadastros: clientes, fornecedores, transportadoras,
// funcionários e opções auxiliares. As regras ficam aqui e são usadas pela API HTTP e pelo MCP.
package cadastros

import (
	"context"
	"encoding/json"
	"fmt"
	"nitrous/api/internal/platform/acessolog"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/condicoes"
	"nitrous/api/internal/iam"
	"nitrous/api/internal/numeracao"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/endereco"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/tags"
	"nitrous/api/internal/platform/texto"
)

type Service struct {
	db *db.DB
	// revelacoes: PERM-17, teto de «Mostrar» por pessoa (cada um fica no histórico; em série seria uma exportação)
	revelacoes *limite.Limitador
	// Convites cria o link de convite por e-mail (iam.Service). Sem ele, "convidar" é recusado.
	Convites    Convidador
	Confirmacao *iam.Service
	// Gerente confere o código de gerente (vendas.Service). Tirar um cliente da espera ou do bloqueio (CAD-04) o exige.
	Gerente ConferidorGerente
	// Marketing revoga a promoção e bloqueia o e-mail do titular (marketing.Service); CAD-02. Sem ele, só as mensagens são revogadas.
	Marketing MarketingTitular
	// GestaoDeAnexo: quem gere os anexos de uma entidade que não é cadastro (hoje o comunicado, LX-12), registrado por quem a conhece. Evita
	// que cadastros importe o pacote da entidade (notificacoes → cadastros → comunicados → notificacoes seria um ciclo).
	GestaoDeAnexo map[string]func(ctx context.Context, tx pgx.Tx, id uuid.UUID) (bool, error)
	// AoAnexar: o módulo dono da entidade é avisado depois que um anexo entrou (a pendência do contador toca o sino e manda e-mail).
	AoAnexar map[string]func(ctx context.Context, id uuid.UUID, a Anexo)
}

// ConferidorGerente confere o código de gerente e devolve o nome do gerente.
type ConferidorGerente interface {
	ConferirCodigoGerente(ctx context.Context, codigo string) (string, error)
}

// MarketingTitular é o que a privacidade (CAD-02) pede ao serviço de marketing, que já guarda o consentimento e a lista de bloqueio.
type MarketingTitular interface {
	BloquearTitular(ctx context.Context, tx pgx.Tx, id uuid.UUID, detalhe string) error
}

// Convidador é o que o cadastro de funcionário precisa do iam para convidar por e-mail: o link nasce na transação do
// cadastro e o e-mail sai (a função devolvida) só depois do commit.
type Convidador interface {
	PrepararConvite(ctx context.Context, tx pgx.Tx, userID uuid.UUID, nome, email string) (func(), error)
	PrepararConviteWhatsApp(ctx context.Context, tx pgx.Tx, userID uuid.UUID, nome, email, numero string) (func() error, error)
}

func NewService(d *db.DB) *Service {
	return &Service{db: d, revelacoes: limite.NovoLimitador(RevelacoesPorMinuto, time.Minute)}
}

// Papel de uma pessoa. Cada papel tem sua lista e suas permissões.
type Papel string

const (
	Cliente        Papel = "cliente"
	Fornecedor     Papel = "fornecedor"
	Transportadora Papel = "transportadora"
)

var Papeis = []Papel{Cliente, Fornecedor, Transportadora}

func (p Papel) Plural() string {
	return string(p) + map[Papel]string{Cliente: "s", Fornecedor: "es", Transportadora: "s"}[p]
}
func (p Papel) Nome() string {
	return map[Papel]string{Cliente: "Cliente", Fornecedor: "Fornecedor", Transportadora: "Transportadora"}[p]
}
func (p Papel) perm(acao string) string { return "cadastros." + p.Plural() + "." + acao }

// ---------- Tipos ----------

type Endereco struct {
	ID             uuid.UUID  `json:"id,omitempty" required:"false" jsonschema:"id (uuid) do endereço já cadastrado (omita para criar um novo)"`
	TipoEnderecoID *uuid.UUID `json:"tipo_endereco_id,omitempty" required:"false" jsonschema:"id (uuid) do tipo de endereço (cadastro de tipos de endereço; vazio: sem tipo)"`
	TipoNome       string     `json:"tipo_nome,omitempty" required:"false" readOnly:"true" jsonschema:"nome do tipo de endereço (só leitura; ignorado ao gravar)"`
	Principal      bool       `json:"principal,omitempty" required:"false" jsonschema:"true marca este como o endereço principal da pessoa"`
	CEP            string     `json:"cep,omitempty" required:"false" jsonschema:"CEP, só números ou com hífen" sensivel:"contato"`
	Logradouro     string     `json:"logradouro,omitempty" required:"false" maxLength:"120" jsonschema:"rua, avenida ou similar" sensivel:"contato"`
	Numero         string     `json:"numero,omitempty" required:"false" maxLength:"20" jsonschema:"número do endereço" sensivel:"contato"`
	Complemento    string     `json:"complemento,omitempty" required:"false" maxLength:"60" jsonschema:"complemento (sala, bloco, apto)" sensivel:"contato"`
	Bairro         string     `json:"bairro,omitempty" required:"false" maxLength:"120" jsonschema:"bairro"`
	Cidade         string     `json:"cidade,omitempty" required:"false" maxLength:"120" jsonschema:"nome da cidade"`
	UF             string     `json:"uf,omitempty" required:"false" jsonschema:"sigla do estado (2 letras), ex.: SP"`
	CodigoIBGE     string     `json:"codigo_ibge,omitempty" required:"false" doc:"Código IBGE do município (7 dígitos). Vazio: o servidor preenche pela cidade e UF quando o nome casa com um único município; cidade editada manualmente descarta o código antigo."`
}

type Contato struct {
	ID            uuid.UUID  `json:"id,omitempty" required:"false" jsonschema:"id (uuid) do contato já cadastrado (omita para criar um novo)"`
	TipoContatoID *uuid.UUID `json:"tipo_contato_id,omitempty" required:"false" jsonschema:"id (uuid) do tipo de contato (cadastro de tipos de contato; vazio: sem tipo)"`
	TipoNome      string     `json:"tipo_nome,omitempty" required:"false" readOnly:"true" jsonschema:"nome do tipo de contato (só leitura; ignorado ao gravar)"`
	Nome          string     `json:"nome,omitempty" required:"false" maxLength:"150" jsonschema:"nome da pessoa de contato"`
	Valor         string     `json:"valor" maxLength:"254" jsonschema:"o contato em si: telefone, celular, e-mail etc." sensivel:"contato"`
	Observacao    string     `json:"observacao,omitempty" required:"false" maxLength:"500" jsonschema:"observação livre sobre este contato"`
}

type PessoaEdicao struct {
	PessoaInput
	edicao.Precondicao
}

type PessoaInput struct {
	TipoPessoa           string         `json:"tipo_pessoa" enum:"PF,PJ,EX" doc:"PF pessoa física, PJ pessoa jurídica, EX estrangeiro"`
	Ativo                *bool          `json:"ativo,omitempty" required:"false" jsonschema:"true: cadastro ativo; false: inativo"`
	Nome                 string         `json:"nome" maxLength:"150" doc:"Nome (PF/EX) ou nome fantasia (PJ)"`
	RazaoSocial          string         `json:"razao_social,omitempty" required:"false" maxLength:"150" jsonschema:"razão social (PJ), como consta no CNPJ"`
	Documento            string         `json:"documento,omitempty" required:"false" doc:"CPF, CNPJ ou documento estrangeiro" sensivel:"pessoal"`
	RG                   string         `json:"rg,omitempty" required:"false" jsonschema:"RG (PF)" sensivel:"pessoal"`
	DataNascimento       string         `json:"data_nascimento,omitempty" required:"false" doc:"AAAA-MM-DD" sensivel:"pessoal"`
	IE                   string         `json:"ie,omitempty" required:"false" jsonschema:"Inscrição estadual (só números) ou ISENTO"`
	IEIsento             bool           `json:"ie_isento,omitempty" required:"false" jsonschema:"true: isento de inscrição estadual"`
	OrgaoPublico         *bool          `json:"orgao_publico,omitempty" required:"false" doc:"Entidade da administração pública"`
	TipoContribuinte     *int           `json:"tipo_contribuinte,omitempty" required:"false" enum:"1,2,9" doc:"1 contribuinte ICMS, 2 contribuinte isento, 9 não contribuinte"`
	IM                   string         `json:"im,omitempty" required:"false" jsonschema:"inscrição municipal (PJ)"`
	Suframa              string         `json:"suframa,omitempty" required:"false" jsonschema:"número da Suframa, quando houver"`
	Responsavel          string         `json:"responsavel,omitempty" required:"false" maxLength:"150" jsonschema:"nome do responsável pelo cadastro"`
	Email                string         `json:"email,omitempty" required:"false" maxLength:"254" jsonschema:"e-mail de contato" sensivel:"contato"`
	Telefone             string         `json:"telefone,omitempty" required:"false" maxLength:"30" jsonschema:"telefone fixo, com DDD" sensivel:"contato"`
	Celular              string         `json:"celular,omitempty" required:"false" maxLength:"30" jsonschema:"celular, com DDD" sensivel:"contato"`
	Fax                  string         `json:"fax,omitempty" required:"false" maxLength:"30" jsonschema:"fax, com DDD" sensivel:"contato"`
	Site                 string         `json:"site,omitempty" required:"false" maxLength:"200" jsonschema:"endereço do site, opcional"`
	Pais                 string         `json:"pais,omitempty" required:"false" jsonschema:"país do endereço (estrangeiro: EX)"`
	VendedorID           *uuid.UUID     `json:"vendedor_id,omitempty" required:"false" jsonschema:"Funcionário. Vazio: sem vendedor"`
	LimiteCredito        *string        `json:"limite_credito,omitempty" required:"false" doc:"Valor em reais, ex.: 1500.00. Vazio: sem limite" jsonschema:"Valor em reais, ex.: 1500.00 (vírgula também é aceita; no máximo 2 casas). Vazio: sem limite" sensivel:"credito"`
	PermiteExcederLimite bool           `json:"permite_exceder_limite,omitempty" required:"false" jsonschema:"true: permite vender acima do limite de crédito"`
	Observacoes          string         `json:"observacoes,omitempty" required:"false" maxLength:"2000" jsonschema:"observações internas do cadastro"`
	AvisoVenda           *string        `json:"aviso_venda,omitzero" required:"false" maxLength:"300" doc:"OE-05: aviso mostrado ao escolher este cliente num orçamento ou venda (só informa, não bloqueia). Omitido mantém o atual; vazio remove" jsonschema:"aviso mostrado ao escolher este cliente num orçamento ou venda (só informa, não bloqueia). Omitido mantém o atual; vazio remove"`
	VendaSituacao        *string        `json:"venda_situacao,omitzero" required:"false" enum:"liberado,em_espera,bloqueado" doc:"CAD-04, só clientes: liberado, em espera (avisa na venda) ou bloqueado (impede gerar venda; o orçamento continua permitido). Valores: liberado, em_espera, bloqueado. Omitido mantém o atual. Passada a data de liberação, volta a liberado automaticamente" jsonschema:"CAD-04, só clientes: liberado, em espera (avisa na venda) ou bloqueado (impede gerar venda; o orçamento continua permitido). Valores: liberado, em_espera, bloqueado. Omitido mantém o atual. Passada a data de liberação, volta a liberado automaticamente"`
	VendaMotivo          *string        `json:"venda_motivo,omitzero" required:"false" maxLength:"300" doc:"CAD-04: motivo da espera ou do bloqueio (obrigatório quando não é liberado)" jsonschema:"CAD-04: motivo da espera ou do bloqueio (obrigatório quando não é liberado)"`
	VendaCodigoGerente   string         `json:"venda_codigo_gerente,omitempty" required:"false" writeOnly:"true" doc:"CAD-04: código de gerente, obrigatório para remover o cliente da espera ou do bloqueio (voltar a liberado)" jsonschema:"CAD-04: código de gerente, obrigatório para remover o cliente da espera ou do bloqueio (voltar a liberado)"`
	VendaLiberaEm        *string        `json:"venda_libera_em,omitzero" required:"false" doc:"CAD-04: AAAA-MM-DD, depois de hoje; nessa data o cliente volta a liberado (vazio: sem data)" jsonschema:"CAD-04: AAAA-MM-DD, depois de hoje; nessa data o cliente volta a liberado (vazio: sem data)"`
	CondicaoPagamentoID  *string        `json:"condicao_pagamento_id,omitzero" required:"false" doc:"OE-11: condição de pagamento padrão (do cliente nas vendas, do fornecedor nas compras); preenche o documento novo. Omitido mantém a atual; vazio remove. Transportadora não tem" jsonschema:"condição de pagamento padrão (do cliente nas vendas, do fornecedor nas compras); preenche o documento novo. Omitido mantém a atual; vazio remove. Transportadora não tem"`
	CompraSituacao       *string        `json:"compra_situacao,omitzero" required:"false" enum:"liberado,em_espera,bloqueado" doc:"COM-02: só fornecedor. em_espera avisa na compra e na cotação (salvo após confirmação); bloqueado recusa compra. Omitido mantém o atual. Valores: liberado, em_espera, bloqueado." jsonschema:"COM-02: só fornecedor. em_espera avisa na compra e na cotação (salvo após confirmação); bloqueado recusa compra. Omitido mantém o atual. Valores: liberado, em_espera, bloqueado."`
	CompraMotivo         *string        `json:"compra_motivo,omitzero" required:"false" maxLength:"300" doc:"COM-02: por que o fornecedor está em espera ou bloqueado (obrigatório nesses casos)" jsonschema:"COM-02: por que o fornecedor está em espera ou bloqueado (obrigatório nesses casos)"`
	CompraLiberaEm       *string        `json:"compra_libera_em,omitzero" required:"false" doc:"COM-02: AAAA-MM-DD; na data informada, o fornecedor volta a liberado automaticamente" jsonschema:"COM-02: AAAA-MM-DD; na data informada, o fornecedor volta a liberado automaticamente"`
	MatrizID             *string        `json:"matriz_id,omitzero" required:"false" jsonschema:"id do cliente matriz da rede (limite de crédito compartilhado); vazio remove; omitido mantém" doc:"CRED-02: só cliente. Id do cliente matriz da rede; a filial divide o limite de crédito com a matriz (o limite, o que a rede deve e as vendas aprovadas são somados). A matriz não pode ter matriz. Omitido mantém a atual; vazio remove"`
	CamposExtras         map[string]any `json:"campos_extras,omitempty" required:"false" jsonschema:"campos extras do cadastro (chave e valor)" doc:"Campos extras (id do campo → valor). Em campo numérico, número JSON vale o que é; texto é lido em pt-BR: «1.000» é mil e «1,5» um e meio"`
	Enderecos            []Endereco     `json:"enderecos,omitempty" maxItems:"200" required:"false" jsonschema:"endereços do cadastro (lista)"`
	Contatos             []Contato      `json:"contatos,omitempty" maxItems:"200" required:"false" jsonschema:"contatos do cadastro (lista)"`
}

type Pessoa struct {
	PessoaInput
	ID                     uuid.UUID          `json:"id"`
	Codigo                 int64              `json:"codigo"`
	Papel                  Papel              `json:"papel"`
	DocumentoFormatado     string             `json:"documento_formatado" sensivel:"pessoal"`
	Situacao               string             `json:"situacao" enum:"novo,em_dia,a_vencer,atrasado" doc:"Situação financeira (só clientes), calculada pelas contas a receber" sensivel:"credito"`
	LimiteEmUso            string             `json:"limite_em_uso" doc:"Só clientes: soma do que o cliente ainda deve nas contas a receber (em aberto, com o saldo das baixas parciais)" sensivel:"credito"`
	EmAberto               string             `json:"em_aberto" doc:"Só clientes: saldo das contas a receber em aberto, das lojas que a pessoa atende (limite_em_uso de cliente com limite soma todas)" sensivel:"credito"`
	Rede                   *RedeClienteResumo `json:"rede,omitzero" doc:"CRED-02: só cliente que faz parte de uma rede (matriz e filiais): o limite compartilhado e o que a rede já usou"`
	LimiteComprometido     string             `json:"limite_comprometido" doc:"Só clientes: total das vendas aprovadas que ainda não lançaram financeiro (considerado no limite de crédito)" sensivel:"credito"`
	Comprado12Meses        string             `json:"comprado_12_meses" doc:"Só clientes: total das vendas dos últimos 12 meses que movimentam estoque ou financeiro"`
	LimiteZeroVale         bool               `json:"limite_zero_vale,omitempty" doc:"Só clientes: o limite cadastrado é zero e a política de venda ativa de quem consulta o aplica; sem ela, zero é «sem limite»" sensivel:"credito"`
	VendedorNome           string             `json:"vendedor_nome,omitempty"`
	FotoID                 string             `json:"foto_id,omitempty"`
	CriadoPor              string             `json:"criado_por,omitempty"`
	CriadoEm               time.Time          `json:"criado_em"`
	AtualizadoEm           time.Time          `json:"atualizado_em"`
	AnonimizacaoCompletaEm *string            `json:"anonimizacao_completa_em,omitempty" required:"false" doc:"CAD-02: anonimização parcial (nota fiscal ainda na guarda de 5 anos); dia a partir do qual é possível anonimizar definitivamente"`
	AnonimizadoEm          *time.Time         `json:"anonimizado_em,omitempty" required:"false" doc:"CAD-02: preenchido quando o cadastro foi anonimizado a pedido do titular (LGPD); nome e contatos são substituídos por marcadores"`
	MescladoEm             *MescladoEm        `json:"mesclado_em,omitempty" required:"false" doc:"CAD-01: preenchido quando este cadastro foi absorvido por outro (mesclagem). Ele fica inativo e a ficha mostra «mesclado em …»"`
	CamposOcultos          []string           `json:"campos_ocultos,omitempty" required:"false" doc:"PERM-17: classes de campo que não vieram para você"`
	CamposRevelaveis       []string           `json:"campos_revelaveis,omitempty" required:"false" doc:"PERM-17: classes que vieram mascaradas e podem ser mostradas em POST /acesso/revelar"`
}

type PessoaResumo struct {
	ID                 uuid.UUID      `json:"id"`
	Codigo             int64          `json:"codigo"`
	TipoPessoa         string         `json:"tipo_pessoa"`
	Ativo              bool           `json:"ativo"`
	Nome               string         `json:"nome"`
	RazaoSocial        string         `json:"razao_social"`
	Documento          string         `json:"documento" sensivel:"pessoal"`
	DocumentoFormatado string         `json:"documento_formatado" sensivel:"pessoal"`
	Situacao           string         `json:"situacao" sensivel:"credito"`
	Telefone           string         `json:"telefone" sensivel:"contato"`
	Celular            string         `json:"celular" sensivel:"contato"`
	Email              string         `json:"email" sensivel:"contato"`
	Cidade             string         `json:"cidade"`
	UF                 string         `json:"uf"`
	VendedorID         *uuid.UUID     `json:"vendedor_id"`
	VendedorNome       string         `json:"vendedor_nome"`
	CompraSituacao     string         `json:"compra_situacao" enum:"liberado,em_espera,bloqueado" doc:"COM-02: só fornecedor; os outros papéis vêm liberado"`
	CriadoEm           time.Time      `json:"criado_em"`
	CamposExtras       map[string]any `json:"campos_extras" doc:"Valores dos campos extras (id do campo → valor), para as colunas da lista"`
	UltimaCompra       string         `json:"ultima_compra,omitempty" required:"false" doc:"Só com compras=true, em clientes: data (AAAA-MM-DD) da última venda, nas lojas que a pessoa alcança; exige vendas.vendas.ver"`
	Vencido            string         `json:"vencido,omitempty" required:"false" doc:"Só com compras=true, em clientes: saldo vencido e em aberto, em reais (vazio quando não há)" sensivel:"credito"`
}

// VendedorSem, no filtro `vendedor_id`, lista só os cadastros sem vendedor (a fila «sem vendedor» da carteira).
const VendedorSem = "sem"

type Filtro struct {
	Q          string
	Page       int
	PerPage    int
	Sort       string
	Order      string
	TipoPessoa string
	Ativo      string
	VendedorID string
	EtiquetaID string
	Cidade     string
	UF         string
	Bairro     string
	GrupoID    string // só na lista de funcionários
	Email      string
	Telefone   string
	Codigo     int64
	Situacao   string
	// VendaSituacao (CAD-04): liberado, em_espera ou bloqueado, já com a volta pela data de liberação.
	VendaSituacao string
	Campos        []string // campos extras filtráveis, «id:valor»
	IDs           []uuid.UUID
	IDsTexto      string // os mesmos ids como chegam na consulta HTTP, separados por vírgula; o que não é id é recusado
	// SemAnonimizados (busca geral e escolhidos recentemente) deixa de fora os cadastros anonimizados a pedido do titular (LGPD).
	SemAnonimizados bool
	// Compras acrescenta a última compra e o saldo vencido de cada cliente (lista do celular).
	Compras bool
	// SemCompraDias lista só os clientes que já compraram e não compram há N dias; exige vendas.vendas.ver.
	SemCompraDias int
}

type Resumo struct {
	Total    int `json:"total"`
	Novo     int `json:"novo"`
	EmDia    int `json:"em_dia"`
	AVencer  int `json:"a_vencer"`
	Atrasado int `json:"atrasado"`
}

// ---------- Validação ----------

var reUF = regexp.MustCompile(`^[A-Z]{2}$`)
var reValor = regexp.MustCompile(`^\d{1,12}(\.\d{1,2})?$`)

// limiteCredito lê o limite de crédito digitado («1.500,00», «1500.00»): vazio vira nil e o texto válido volta com ponto decimal.
func limiteCredito(f apperr.Fields, v *string) *string {
	if v == nil {
		return nil
	}
	s := num.Normalizar(*v)
	switch {
	case s == "":
		return nil
	case !reValor.MatchString(s):
		f.Add("limite_credito", "Valor inválido. Ex.: 1500.00")
		return v
	}
	return &s
}

// limparControles troca os caracteres de controle do nome por espaço: as importações (planilha, migração) limpam em vez de recusar a linha.
func limparControles(in *PessoaInput) {
	in.Nome, in.RazaoSocial = apperr.LimpaControle(in.Nome), apperr.LimpaControle(in.RazaoSocial)
}

// documentoDoCadastro é o CPF/CNPJ como o cadastro o grava e como a conferência de repetido o procura: o de PJ mantém as letras do
// CNPJ alfanumérico (IN RFB 2.229/2024; só com os números não achava o cadastro e, com 3 letras, formava o CPF de outra pessoa), o de
// PF fica só com os números (o que o campo de CPF mostra) e o de estrangeiro só perde os espaços das pontas.
func documentoDoCadastro(tipoPessoa, documento string) string {
	switch tipoPessoa {
	case "PF":
		return br.Digits(documento)
	case "EX":
		return strings.TrimSpace(documento)
	}
	return br.DocCNPJ(documento)
}

func (s *Service) validar(ctx context.Context, tx pgx.Tx, papel Papel, in *PessoaInput, extrasGravados map[string]any) error {
	f := apperr.Fields{}
	// SEG-37: as listas passam do teto antes de qualquer laço sobre elas (a tag maxItems vale na API; aqui vale no MCP e na importação)
	if ok := texto.CabeLista(f, "enderecos", len(in.Enderecos), texto.MaxLinhasFilho, "A lista de endereços"); !texto.CabeLista(f, "contatos", len(in.Contatos), texto.MaxLinhasFilho, "A lista de contatos") || !ok {
		return f.Err()
	}
	in.Nome = strings.TrimSpace(in.Nome)
	in.RazaoSocial = strings.TrimSpace(in.RazaoSocial)
	f.SemControle("nome", in.Nome, "razao_social", in.RazaoSocial)
	in.Email = texto.NormalizarEmail(in.Email)
	if in.Pais == "" {
		in.Pais = "Brasil"
	}
	switch in.TipoPessoa {
	case "PJ":
		if in.Nome == "" {
			f.Add("nome", "Informe o nome fantasia.")
		}
		in.Documento = documentoDoCadastro(in.TipoPessoa, in.Documento)
		if in.Documento != "" && !br.ValidCNPJ(in.Documento) {
			f.Add("documento", "CNPJ inválido. Confira os números.")
		}
		if in.IEIsento {
			in.IE = ""
		}
	case "PF":
		if in.Nome == "" {
			f.Add("nome", "Informe o nome.")
		}
		if br.CPFComLetra(in.Documento) { // antes de ficar só com os números (ROB-138)
			f.Add("documento", "O CPF deve conter apenas números.")
		} else if in.Documento = documentoDoCadastro(in.TipoPessoa, in.Documento); in.Documento != "" && !br.ValidCPF(in.Documento) {
			f.Add("documento", "CPF inválido. Confira os números.")
		}
		in.IE, in.IEIsento, in.IM, in.Suframa, in.RazaoSocial = "", false, "", "", ""
	case "EX":
		if in.Nome == "" {
			f.Add("nome", "Informe o nome.")
		}
		in.Documento = documentoDoCadastro(in.TipoPessoa, in.Documento)
	default:
		f.Add("tipo_pessoa", "Escolha pessoa física, jurídica ou estrangeiro.")
	}
	if in.DataNascimento != "" {
		br.ParseDataMsg(f, "data_nascimento", in.DataNascimento, br.MsgDataFormato)
	}
	if in.Email != "" && !texto.EmailValido(in.Email) {
		f.Add("email", "E-mail inválido.")
	}
	texto.Cabe(f, "nome", in.Nome, texto.MaxNome, "O nome")
	texto.Cabe(f, "razao_social", in.RazaoSocial, texto.MaxRazaoSocial, "A razão social")
	texto.Cabe(f, "responsavel", in.Responsavel, texto.MaxNome, "O responsável")
	texto.Cabe(f, "fax", in.Fax, texto.MaxTelefone, "O fax")
	texto.Cabe(f, "email", in.Email, texto.MaxEmail, "O e-mail")
	texto.Cabe(f, "telefone", in.Telefone, texto.MaxTelefone, "O telefone")
	texto.Cabe(f, "celular", in.Celular, texto.MaxTelefone, "O celular")
	texto.Cabe(f, "site", in.Site, texto.MaxSite, "O site")
	texto.Cabe(f, "observacoes", in.Observacoes, texto.MaxObservacoes, "As observações")
	if papel != Cliente {
		in.LimiteCredito, in.PermiteExcederLimite = nil, false
	}
	if papel != Cliente {
		in.VendaSituacao, in.VendaMotivo, in.VendaLiberaEm = nil, nil, nil
	} else if r, ok := ValidarRestricao(f, "venda_", in.VendaSituacao, in.VendaMotivo, in.VendaLiberaEm); ok {
		in.VendaSituacao, in.VendaMotivo, in.VendaLiberaEm = &r.Situacao, &r.Motivo, &r.LiberaEm
	}
	if papel == Transportadora {
		in.VendedorID = nil
		in.CondicaoPagamentoID = nil
	}
	validarCompraSituacao(papel, in, f)
	if in.CondicaoPagamentoID != nil {
		v := strings.TrimSpace(*in.CondicaoPagamentoID)
		in.CondicaoPagamentoID = &v
		if v != "" {
			id, err := uuid.Parse(v)
			if err != nil {
				f.Add("condicao_pagamento_id", "Condição de pagamento inválida.")
			} else if err := condicoes.ExisteQualquer(ctx, tx, f, "condicao_pagamento_id", id); err != nil {
				return err
			}
		}
	}
	in.LimiteCredito = limiteCredito(f, in.LimiteCredito)
	principais := 0
	for i := range in.Enderecos {
		e := &in.Enderecos[i]
		e.UF = strings.ToUpper(strings.TrimSpace(e.UF))
		e.CEP = br.Digits(e.CEP)
		if e.CEP != "" && len(e.CEP) != 8 {
			f.Add(fmt.Sprintf("enderecos[%d].cep", i), "CEP deve ter 8 números.")
		}
		if e.UF != "" && !reUF.MatchString(e.UF) {
			f.Add(fmt.Sprintf("enderecos[%d].uf", i), "UF inválida.")
		}
		pre := fmt.Sprintf("enderecos[%d].", i)
		texto.CabeEndereco(f, pre, e.Logradouro, e.Numero, e.Complemento, e.Bairro, e.Cidade)
		resolverMunicipio(f, fmt.Sprintf("enderecos[%d]", i), &e.Cidade, &e.UF, &e.CodigoIBGE)
		if e.Principal {
			principais++
		}
	}
	if len(in.Enderecos) > 0 && principais == 0 {
		in.Enderecos[0].Principal = true
	}
	if principais > 1 {
		f.Add("enderecos", "Marque só um endereço como principal.")
	}
	for i, c := range in.Contatos {
		if strings.TrimSpace(c.Valor) == "" {
			f.Add(fmt.Sprintf("contatos[%d].valor", i), "Informe o contato.")
		}
		pre := fmt.Sprintf("contatos[%d].", i)
		texto.Cabe(f, pre+"nome", c.Nome, texto.MaxContatoNome, "O nome do contato")
		texto.Cabe(f, pre+"valor", c.Valor, texto.MaxContatoValor, "O contato")
		texto.Cabe(f, pre+"observacao", c.Observacao, texto.MaxTextoCurto, "A observação do contato")
	}
	if err := validarExtras(ctx, tx, string(papel), in.CamposExtras, extrasGravados, f); err != nil {
		return err
	}
	return f.Err()
}

func buscaTexto(in PessoaInput, codigo int64) string {
	return br.Normalize(strings.Join([]string{in.Nome, in.RazaoSocial, in.Documento, br.FormatDoc(in.Documento), in.Email, br.Digits(in.Telefone), br.Digits(in.Celular), fmt.Sprint(codigo)}, " "))
}

// ---------- Leitura ----------

// recebiveisSQL: as contas a receber (não apagadas nem canceladas) do cliente da linha p.
const recebiveisSQL = recebiveisDe + `l.pessoa_id = p.id` + recebiveisFiltro

// recebiveisDe e recebiveisFiltro montam as contas a receber vivas; CRED-02 troca só a condição de quem deve (a rede inteira).
const recebiveisDe = `FROM lancamentos l JOIN situacoes_financeiro sf ON sf.id = l.situacao_id
	WHERE `
const recebiveisFiltro = ` AND l.tipo = 'receber' AND l.deleted_at IS NULL AND l.cancelado_em IS NULL`

// situacaoSQL: situação financeira do cliente (alias p), vinda das contas a receber: atrasado (alguma em aberto já venceu),
// a vencer (só em aberto no prazo), em dia (tem histórico e nada em aberto) ou novo (nunca teve conta a receber).
const situacaoSQL = `(CASE WHEN p.papel <> 'cliente' THEN 'novo'
	WHEN EXISTS (SELECT 1 ` + recebiveisSQL + ` AND NOT sf.quitado AND l.vencimento < (now() AT TIME ZONE 'America/Sao_Paulo')::date) THEN 'atrasado'
	WHEN EXISTS (SELECT 1 ` + recebiveisSQL + ` AND NOT sf.quitado) THEN 'a_vencer'
	WHEN EXISTS (SELECT 1 ` + recebiveisSQL + `) THEN 'em_dia'
	ELSE 'novo' END)`

// SituacaoFinanceiraSQL expõe situacaoSQL (alias p da tabela pessoas) aos relatórios, para filtrar e mostrar a mesma situação da lista.
const SituacaoFinanceiraSQL = situacaoSQL

// SituacaoFinanceiraComLojasSQL usa a mesma regra do cadastro, restringindo todos
// os recebíveis às lojas autorizadas. filtro deve ser SQL interno parametrizado.
func SituacaoFinanceiraComLojasSQL(filtro string) string {
	return strings.ReplaceAll(situacaoSQL, recebiveisSQL, recebiveisSQL+" AND ("+filtro+")")
}

// situacaoRestrita devolve a situação financeira vista só pelas lojas do usuário; p é o `$n` do parâmetro uuid[] das lojas, que vem de
// db.Condicoes.Param (quem tem acesso a todas usa situacaoSQL, sem filtro).
func situacaoRestrita(p string) string {
	return SituacaoFinanceiraComLojasSQL("l.loja_id = ANY(" + p + ")")
}

// Credito é o uso do limite de crédito do cliente: "em uso" é a soma do que ele ainda deve nas contas a receber.
type Credito struct {
	LimiteCadastrado *decimal.Decimal // preserva zero explícito para a política ativa
	Limite           *decimal.Decimal // nil = sem limite (vazio ou zero)
	EmUso            decimal.Decimal
	Comprometido     decimal.Decimal // OE-06: vendas aprovadas (situação que baixa estoque mas ainda não lança financeiro)
	PermiteExceder   bool
	// CRED-02: cliente de uma rede (matriz e filiais). O "em uso" e o "comprometido" são os da rede inteira; o teto é o limite da
	// matriz (filial com limite próprio não tem sublimite; matriz sem limite deixa valer o da filial). Dívida de cadastro apagado continua contando. Rede == nil: cliente avulso, tudo como antes.
	Rede *RedeCredito
}

// RedeCredito descreve a rede de clientes de quem teve o crédito calculado.
type RedeCredito struct {
	MatrizID     uuid.UUID
	MatrizNome   string
	Empresas     int  // matriz + filiais
	LimiteDaRede bool // o limite aplicado é o da matriz (filial de uma matriz que tem limite)
}

// CreditoDoCliente calcula o uso do limite; ignorarOrigem tira do "em uso" os lançamentos de um documento (a venda que está sendo conferida).
func CreditoDoCliente(ctx context.Context, tx pgx.Tx, clienteID uuid.UUID, ignorarOrigem *uuid.UUID) (Credito, error) {
	return creditoDoCliente(ctx, tx, clienteID, ignorarOrigem, nil)
}

// CreditoDoClienteVisto é o crédito como a pessoa o vê, para mostrar: recebe a resposta de perms.Restrito. Sem restrição, a empresa toda
// (a lista de lojas vem vazia e não filtra); restrita, só as contas das lojas dela (nenhuma loja: nada). Não serve para conferir o limite.
func CreditoDoClienteVisto(ctx context.Context, tx pgx.Tx, clienteID uuid.UUID, ignorarOrigem *uuid.UUID, lojas []uuid.UUID, restrito bool) (Credito, error) {
	if !restrito {
		return CreditoDoCliente(ctx, tx, clienteID, ignorarOrigem)
	}
	if lojas == nil {
		lojas = []uuid.UUID{}
	}
	return creditoDoCliente(ctx, tx, clienteID, ignorarOrigem, lojas)
}

// CreditoDoLimiteVisto é o crédito que a pessoa vê, em duas partes (REGRAS-78). `limite` é o que ocupa o limite: a empresa toda,
// também para quem atende só algumas lojas, porque só o valor aparece, sem título nem loja. `visto` é o das lojas dela, para o
// saldo em aberto e os títulos. Sem limite (em branco, ou zero que a política não aplica) não há disponível a calcular: `limite`
// segue por loja. Quem ficou sem loja não vê valor nenhum.
func CreditoDoLimiteVisto(ctx context.Context, tx pgx.Tx, clienteID uuid.UUID, ignorarOrigem *uuid.UUID, lojas []uuid.UUID, restrito bool) (limite, visto Credito, err error) {
	visto, err = CreditoDoClienteVisto(ctx, tx, clienteID, ignorarOrigem, lojas, restrito)
	if err != nil || !restrito || len(lojas) == 0 {
		return visto, visto, err
	}
	if visto.Limite == nil {
		zero, err := LimiteZeroVale(ctx, tx, visto)
		if err != nil || !zero {
			return visto, visto, err
		}
	}
	limite, err = CreditoDoCliente(ctx, tx, clienteID, ignorarOrigem)
	return limite, visto, err
}

// ExigirVerCredito recusa quem não pode ver o crédito do cliente (PERM-17): vale para tudo o que é só crédito (relatório de
// crédito, extrato do cliente e extrato de adiantamentos).
func ExigirVerCredito(ctx context.Context) error {
	if acesso.Restrito(ctx, acesso.ClasseCredito) {
		return apperr.Forbidden("O seu acesso não permite consultar dados de crédito.")
	}
	return nil
}

// O "comprometido" soma só a parte a prazo das parcelas das vendas aprovadas: a mesma regra do "aberto" da venda
// (financeiro.quitaNoAto), então vale e forma que confirma sozinha no vencimento (dinheiro/Pix no balcão) não ocupam o limite.
// creditoDoCliente: lojas != nil limita o "em uso" às contas dessas lojas; para mostrar a uma pessoa, use CreditoDoClienteVisto.
// A conferência de limite na venda usa sempre o total da empresa.
func creditoDoCliente(ctx context.Context, tx pgx.Tx, clienteID uuid.UUID, ignorarOrigem *uuid.UUID, lojas []uuid.UUID) (Credito, error) {
	m, err := creditosDeClientes(ctx, tx, []uuid.UUID{clienteID}, ignorarOrigem, lojas)
	if err != nil {
		return Credito{}, err
	}
	c, ok := m[clienteID]
	if !ok {
		return c, apperr.NotFound("Cliente")
	}
	return c, nil
}

// documentoDaBusca é o que o desempate da lista compara com o fim do CPF/CNPJ: os números digitados e, quando o texto é um
// pedaço de documento com letras (CNPJ alfanumérico), o pedaço com as letras. O nome em volta do número sai antes («Maria 1234»
// não é pedaço com letras). Havendo letras, os números soltos só valem para documento sem letras, para não empatar com outro de
// mesmos números (ROB-137).
func documentoDaBusca(q string) (numeros, comLetras string) {
	if p := br.PedacoDeDoc(br.SemTextoNasPontas(q)); p != "" && !br.SoDigitos(p) {
		comLetras = p
	}
	return br.Digits(q), comLetras
}

// consultaLista são as condições da lista de cadastros, já com permissão, escopo, lojas e filtros: a lista e o índice por letra usam a mesma.
type consultaLista struct {
	c        *db.Condicoes
	situacao string
	colBusca string
	termos   []string
	// paramLojas é o `$n` das lojas da pessoa; vazio para quem vê todas.
	paramLojas string
	// corteVendas (pedidos pd) e corteContas (lançamentos l): lojas e escopo de registro da pessoa, para a última compra e o vencido.
	corteVendas, corteContas string
	semDoc                   bool
}

// origem é o FROM da lista com o WHERE já montado.
func (q consultaLista) origem(onde []string) string {
	return ` FROM pessoas p
		` + endereco.Lateral("e", "p.id", endereco.Cidade, endereco.UF, endereco.Bairro) + `
		LEFT JOIN funcionarios v ON v.id = p.vendedor_id
		WHERE ` + strings.Join(onde, " AND ")
}

func (s *Service) prepararLista(ctx context.Context, papel Papel, f Filtro) (consultaLista, error) {
	if err := perms.Require(ctx, papel.perm("ver")); err != nil {
		return consultaLista{}, err
	}
	c := db.NovasCondicoes("p.papel = $1", "p.deleted_at IS NULL").ComArgs(string(papel))
	// Quem não vê todas as lojas enxerga a situação financeira só pelas contas das suas lojas.
	var lojas []uuid.UUID
	var restrito bool
	var docExtras []byte
	pred := acesso.Neutro(acesso.DomClientes)
	if err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		if lojas, restrito, err = perms.Restrito(ctx, tx); err != nil {
			return err
		}
		if papel == Cliente { // PERM-05: só a carteira da pessoa (ou da equipe), se a empresa ligou o escopo
			if pred, err = acesso.Escopo(ctx, tx, acesso.DomClientes, acesso.OpVer); err != nil {
				return err
			}
		}
		docExtras, err = FiltroExtras(ctx, tx, string(papel), f.Campos)
		return err
	}); err != nil {
		return consultaLista{}, err
	}
	pred.Aplicar(c, "p")
	situacao, paramLojas := situacaoSQL, ""
	if restrito {
		// mantém o parâmetro tipado também no count, quando nenhum filtro o usa
		pl := c.Param(lojas)
		c.Raw(pl + "::uuid[] IS NOT NULL")
		situacao, paramLojas = situacaoRestrita(pl), pl
	}
	// PERM-17: não se procura pelo que a pessoa não vê (achar um CPF por pedaços dele o revelaria)
	semDoc, semContato := acesso.Restrito(ctx, acesso.ClassePessoal), acesso.Restrito(ctx, acesso.ClasseContato)
	if semContato && (f.Email != "" || br.Digits(f.Telefone) != "") {
		return consultaLista{}, apperr.Invalid(map[string]string{"telefone": "O seu acesso não mostra o contato: procure pelo nome ou pelo código."})
	}
	if f.Situacao != "" && acesso.Restrito(ctx, acesso.ClasseCredito) {
		return consultaLista{}, apperr.Invalid(map[string]string{"situacao": "O seu acesso não mostra a situação financeira."})
	}
	if f.Sort == "documento" && semDoc {
		return consultaLista{}, apperr.Invalid(map[string]string{"sort": "O seu acesso não mostra o documento: ordene por outra coluna."})
	}
	colBusca := "p.busca"
	if semDoc || semContato || authctx.Atual(ctx).Suporte != nil { // CD-17: o suporte só busca por nome e código
		colBusca = busca.SemAcento("(" + busca.NomeNoSuporte(ctx, "p.nome") + " || ' ' || coalesce(" + busca.NomeNoSuporte(ctx, "p.razao_social") + ", '') || ' ' || p.codigo::text)")
	}
	termos := busca.Termos(f.Q) // a busca por texto entra em montar(), que também sabe tolerar erro de digitação (BUSCA-01)
	if f.SemAnonimizados {
		c.Raw("p.anonimizado_em IS NULL")
	}
	if f.TipoPessoa != "" {
		c.Add("p.tipo_pessoa = ?", f.TipoPessoa)
	}
	if f.Ativo == "true" || f.Ativo == "false" {
		c.Add("p.ativo = ?", f.Ativo == "true")
	}
	campos := apperr.Fields{} // filtro ilegível é 422: nunca descartado (a lista voltaria inteira)
	db.OpcaoFiltro(campos, "ativo", f.Ativo, "true", "false")
	if f.IDsTexto != "" {
		f.IDs = db.IDsFiltro(campos, "ids", f.IDsTexto)
	}
	if f.VendedorID == VendedorSem { // CRM-G02: a fila «sem vendedor»
		c.Raw("p.vendedor_id IS NULL")
	} else if id, ok := db.IDFiltro(campos, "vendedor_id", f.VendedorID); ok {
		c.Add("p.vendedor_id = ?", id)
	}
	if papel == Cliente {
		if etiqueta, ok := db.IDFiltro(campos, "etiqueta_id", f.EtiquetaID); ok {
			c.Add(tags.Cliente.Existe("p.id", "?::uuid"), etiqueta)
		}
	}
	if err := campos.Err(); err != nil {
		return consultaLista{}, err
	}
	if f.Cidade != "" {
		c.Add(busca.SemAcento("e.cidade")+" LIKE ?", busca.EscaparLike(busca.Norm(f.Cidade))+"%") // sem acento nem caixa
	}
	if f.UF != "" {
		c.Add("e.uf = ?", strings.ToUpper(f.UF))
	}
	if f.Bairro != "" {
		c.Add(busca.SemAcento("e.bairro")+" LIKE ?", busca.Contem(busca.Norm(f.Bairro)))
	}
	if f.Email != "" {
		c.Add("p.email ILIKE ?", busca.Contem(f.Email))
	}
	if d := br.Digits(f.Telefone); c.Digitado(f.Telefone, d) {
		c.Add(`(regexp_replace(coalesce(p.telefone,''),'\D','','g') LIKE ? OR regexp_replace(coalesce(p.celular,''),'\D','','g') LIKE ?)`, busca.Contem(d))
	}
	if f.Codigo > 0 {
		c.Add("p.codigo = ?", f.Codigo)
	}
	if f.Situacao != "" {
		c.Add(situacao+" = ?", f.Situacao)
	}
	if papel == Cliente && f.VendaSituacao != "" {
		c.AddArgs(RestricaoSQL("p", "venda", "?1")+" = ?2", br.Hoje(), f.VendaSituacao)
	}
	if docExtras != nil {
		c.Add("p.campos_extras @> ?::jsonb", string(docExtras))
	}
	if len(f.IDs) > 0 {
		c.Add("p.id = ANY(?)", f.IDs)
	}
	q := consultaLista{c: c, situacao: situacao, colBusca: colBusca, termos: termos, paramLojas: paramLojas, semDoc: semDoc}
	if papel == Cliente && (f.Compras || f.SemCompraDias > 0) {
		var err error
		if q.corteVendas, q.corteContas, err = s.cortesDasCompras(ctx, c, paramLojas); err != nil {
			return consultaLista{}, err
		}
	}
	if papel == Cliente && f.SemCompraDias > 0 {
		if err := perms.Require(ctx, "vendas.vendas.ver"); err != nil {
			return consultaLista{}, err
		}
		compras := "SELECT 1 FROM pedidos pd WHERE pd.cliente_id = p.id AND pd.etapa = 'venda' AND pd.deleted_at IS NULL" + q.corteVendas
		c.Raw("EXISTS (" + compras + ")")
		c.AddArgs("NOT EXISTS ("+compras+" AND pd.data_venda > ?1::date - ?2::int)", br.Hoje(), f.SemCompraDias)
	}
	return q, nil
}

func (s *Service) Listar(ctx context.Context, papel Papel, f Filtro) ([]PessoaResumo, int, error) {
	q, err := s.prepararLista(ctx, papel, f)
	if err != nil {
		return nil, 0, err
	}
	c, situacao, colBusca, termos, semDoc := q.c, q.situacao, q.colBusca, q.termos, q.semDoc
	order := map[string]string{"nome": "p.nome", "codigo": "p.codigo", "documento": "p.documento", "criado_em": "p.created_at", "cidade": "e.cidade"}[f.Sort]
	porRelevancia := order == "" && len(termos) > 0 && f.Sort != OrdemAgenda // sem ordenação pedida e com texto: o mais parecido primeiro
	if order == "" {
		order = "p.nome"
	}
	dir := db.DirecaoDe(f.Order)
	jan := s.db.Janela(ctx, f.Page, f.PerPage, 0)
	f.Page, f.PerPage = jan.Page, jan.Per
	var som busca.Outra // motor-63: a forma falada do nome, guardada (pessoas_som)
	if busca.TemSom(termos) {
		som = busca.SomDaPessoa("p.id")
	}
	montar := func(fuzzy bool, outra busca.Outra) (string, []any) {
		w, a := append([]string(nil), c.Onde...), append([]any(nil), c.Args...)
		if cond, a2 := busca.TodasCom(colBusca, termos, fuzzy, false, outra, a); cond != "" {
			w, a = append(w, cond), a2
		}
		return q.origem(w), a
	}
	var out []PessoaResumo
	total := 0
	desempate := ""
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		from, args := montar(false, nil)
		// x:ok sql: from vem de montar (fragmentos fixos e filtros em $n)
		if err := tx.QueryRow(ctx, busca.ContaDoTexto(from, som), args...).Scan(&total); err != nil {
			return err
		}
		// Poucos achados com o texto: soma os parecidos (erro de digitação). Quem soa parecido entra sempre, abaixo na relevância.
		if fuzzy := busca.Tolera(termos) && busca.Poucos(total); fuzzy || som != nil {
			from2, args2 := montar(fuzzy, som)
			if err := tx.QueryRow(ctx, "SELECT count(*)"+from2, args2...).Scan(&total); err != nil {
				return err
			}
			from, args = from2, args2
		}
		if porRelevancia {
			d, exato := br.Digits(f.Q), "false"
			if d != "" {
				ca := db.NovasCondicoes().ComArgs(args...)
				exato = "p.codigo::text = " + ca.Param(d)
				numeros, letras := documentoDaBusca(f.Q)
				if semDoc {
					numeros, letras = "", ""
				}
				doc := db.DocumentoSQL("p.documento")
				if len(letras) >= 4 { // fim do CNPJ alfanumérico
					exato += " OR " + doc + " LIKE '%' || " + ca.Param(letras)
				}
				if len(numeros) >= 4 { // fim do CPF/CNPJ
					fim := doc + " LIKE '%' || " + ca.Param(numeros)
					if letras != "" {
						fim = "(" + doc + " !~ '[A-Z]' AND " + fim + ")"
					}
					exato += " OR " + fim
				}
				args = ca.Args
			}
			var rank string
			rank, args = busca.RankCom(colBusca, "("+exato+")", termos, som, args)
			order, dir, desempate = rank, "ASC", "p.nome, "
		}
		if f.Sort == OrdemAgenda {
			order, desempate = colunaLetra+" = '#', "+colunaLetra+", "+colunaNome, ""
			dir = "ASC"
		}
		ultima, vencido := "''::text", "''::text"
		if f.Compras && papel == Cliente {
			ultima, vencido = comprasSQL(ctx, q.corteVendas, q.corteContas)
		}
		sql := `SELECT p.id, p.codigo, p.tipo_pessoa, p.ativo, p.nome, coalesce(p.razao_social,''), coalesce(p.documento,''), ` + situacao + `,
			coalesce(p.telefone,''), coalesce(p.celular,''), coalesce(p.email,''), coalesce(e.cidade,''), coalesce(e.uf,''), p.vendedor_id, coalesce(v.nome,''), ` + CompraSituacaoSQL + `, p.created_at, p.campos_extras, ` + ultima + `, ` + vencido +
			from + fmt.Sprintf(" ORDER BY %s %s NULLS LAST, %sp.codigo", order, dir, desempate) + jan.SQL()
		// x:ok sql: sql é literal + situacao/order/dir/compras fixos do pacote (order por lista fechada ou rank de busca.Rank, que usa $n); termos em args
		rows, err := tx.Query(ctx, sql, args...)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (PessoaResumo, error) {
			var p PessoaResumo
			err := r.Scan(&p.ID, &p.Codigo, &p.TipoPessoa, &p.Ativo, &p.Nome, &p.RazaoSocial, &p.Documento, &p.Situacao, &p.Telefone, &p.Celular, &p.Email, &p.Cidade, &p.UF, &p.VendedorID, &p.VendedorNome, &p.CompraSituacao, &p.CriadoEm, &p.CamposExtras, &p.UltimaCompra, &p.Vencido)
			p.DocumentoFormatado = br.FormatDoc(p.Documento)
			return p, err
		})
		return err
	})
	if out == nil {
		out = []PessoaResumo{}
	}
	if err == nil && papel == Cliente {
		acessolog.ListaSensivel(ctx, "cadastros", "clientes", len(out), f.Q)
	}
	return out, total, err
}

func (s *Service) Resumo(ctx context.Context, papel Papel) (Resumo, error) {
	if err := perms.Require(ctx, papel.perm("ver")); err != nil {
		return Resumo{}, err
	}
	var r Resumo
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		situacao, cs := situacaoSQL, db.NovasCondicoes().ComArgs(string(papel))
		if restrito {
			situacao = situacaoRestrita(cs.Param(lojas))
		}
		escopo := ""
		if papel == Cliente { // PERM-05: os totais contam só o que a pessoa alcança
			pred, err := acesso.Escopo(ctx, tx, acesso.DomClientes, acesso.OpVer)
			if err != nil {
				return err
			}
			if sql := pred.SQL("p", cs.Param); sql != "" {
				escopo = " AND " + sql
			}
		}
		return tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE s = 'novo'), count(*) FILTER (WHERE s = 'em_dia'),
				count(*) FILTER (WHERE s = 'a_vencer'), count(*) FILTER (WHERE s = 'atrasado')
			FROM (SELECT `+situacao+` AS s FROM pessoas p WHERE p.papel = $1 AND p.deleted_at IS NULL`+escopo+`) x`, cs.Args...).Scan(&r.Total, &r.Novo, &r.EmDia, &r.AVencer, &r.Atrasado)
	})
	return r, err
}

// exigirNoEscopo aplica o escopo de registro de clientes (PERM-05): o cliente fora do escopo da pessoa não existe para ela (404). Fornecedor e
// transportadora não têm escopo por vendedor. Sem restrição configurada não consulta o banco.
func exigirNoEscopo(ctx context.Context, tx pgx.Tx, papel Papel, op acesso.Operacao, id uuid.UUID) error {
	if papel != Cliente {
		return nil
	}
	return acesso.ExigirRegistro(ctx, tx, acesso.DomClientes, op, id, papel.Nome())
}

func (s *Service) Obter(ctx context.Context, papel Papel, id uuid.UUID) (Pessoa, error) {
	if err := perms.Require(ctx, papel.perm("ver")); err != nil {
		return Pessoa{}, err
	}
	var p Pessoa
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if p, err = obter(ctx, tx, papel, id, false); err != nil {
			return err
		}
		return exigirNoEscopo(ctx, tx, papel, acesso.OpVer, id)
	})
	if err == nil && papel == Cliente {
		acessolog.Ver(ctx, "cadastros", "clientes", id)
	}
	return p, err
}

// LimiteZeroVale diz se o limite cadastrado zero vale como limite para quem consulta: a mesma política que a venda confere
// (conferirLimite). Sem ela, ou com o limite em branco, é «sem limite». Ficha do cliente e Cliente 360 perguntam aqui.
func LimiteZeroVale(ctx context.Context, tx pgx.Tx, cr Credito) (bool, error) {
	if cr.LimiteCadastrado == nil || !cr.LimiteCadastrado.IsZero() {
		return false, nil
	}
	lim, err := acesso.LimitesVenda(ctx, tx, authctx.Atual(ctx).LojaID, []string{"credito.exceder_limite_valor"})
	if err != nil {
		return false, err
	}
	_, vale := lim.Numero("credito.exceder_limite_valor")
	return vale, nil
}

// ObterSemPedido é o Obter da tela que edita um pedido: o crédito usado deixa esse pedido fora, como faz a conferência de limite
// ao salvar (CreditoDoCliente com a origem). O saldo em aberto não muda. Sem pedido, ou fora de clientes, é o Obter.
func (s *Service) ObterSemPedido(ctx context.Context, papel Papel, id uuid.UUID, pedido *uuid.UUID) (Pessoa, error) {
	p, err := s.Obter(ctx, papel, id)
	if err != nil || papel != Cliente || pedido == nil {
		return p, err
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		cr, _, err := CreditoDoLimiteVisto(ctx, tx, id, pedido, lojas, restrito)
		if err != nil {
			return err
		}
		p.LimiteEmUso = cr.EmUso.StringFixed(2)
		p.LimiteComprometido = cr.Comprometido.StringFixed(2)
		p.Rede = resumoRede(cr, id, p.Nome)
		return nil
	})
	return p, err
}

// comExcluidos faz o obter achar também o cadastro excluído.
const comExcluidos = true

func obter(ctx context.Context, tx pgx.Tx, papel Papel, id uuid.UUID, bloquear bool, excluidos ...bool) (Pessoa, error) {
	var p Pessoa
	var dn *time.Time
	var limite *string
	var extras []byte
	var foto, matriz *string
	q := `SELECT p.id, p.codigo, p.papel, p.tipo_pessoa, p.ativo, p.nome, coalesce(p.razao_social,''), coalesce(p.documento,''), coalesce(p.rg,''),
			p.data_nascimento, coalesce(p.ie,''), p.ie_isento, p.orgao_publico, p.tipo_contribuinte, coalesce(p.im,''), coalesce(p.suframa,''), coalesce(p.responsavel,''),
			coalesce(p.email,''), coalesce(p.telefone,''), coalesce(p.celular,''), coalesce(p.fax,''), coalesce(p.site,''), p.pais, p.vendedor_id, coalesce(v.nome,''),
			p.limite_credito::text, p.permite_exceder_limite, coalesce(p.observacoes,''), p.campos_extras, p.foto_key, coalesce(u.nome, ''), p.created_at, p.updated_at, p.matriz_id::text
		FROM pessoas p LEFT JOIN funcionarios v ON v.id = p.vendedor_id LEFT JOIN users u ON u.id = p.created_by
		WHERE p.id = $1 AND p.papel = $2`
	if len(excluidos) == 0 {
		q += ` AND p.deleted_at IS NULL`
	}
	if bloquear {
		q += ` FOR UPDATE OF p`
	}
	err := tx.QueryRow(ctx, q, id, string(papel)).Scan(
		&p.ID, &p.Codigo, &p.Papel, &p.TipoPessoa, &p.Ativo, &p.Nome, &p.RazaoSocial, &p.Documento, &p.RG, &dn, &p.IE, &p.IEIsento, &p.OrgaoPublico, &p.TipoContribuinte,
		&p.IM, &p.Suframa, &p.Responsavel, &p.Email, &p.Telefone, &p.Celular, &p.Fax, &p.Site, &p.Pais, &p.VendedorID, &p.VendedorNome,
		&limite, &p.PermiteExcederLimite, &p.Observacoes, &extras, &foto, &p.CriadoPor, &p.CriadoEm, &p.AtualizadoEm, &matriz)
	if err != nil {
		if err == pgx.ErrNoRows {
			return p, apperr.NotFound(papel.Nome())
		}
		return p, err
	}
	if dn != nil {
		p.DataNascimento = dn.Format("2006-01-02")
	}
	p.LimiteCredito = limite
	if papel == Cliente {
		m := ""
		if matriz != nil {
			m = *matriz
		}
		p.MatrizID = &m
	}
	if foto != nil {
		p.FotoID = *foto
	}
	db.DecodificarJSONOuVazio(ctx, extras, &p.CamposExtras, "pessoas.campos_extras")
	p.DocumentoFormatado = br.FormatDoc(p.Documento)
	var mesc MescladoEm
	switch err := tx.QueryRow(ctx, `SELECT m.destino_id, d.codigo, d.nome, m.mesclado_em, m.por_nome FROM cadastro_mesclagens m JOIN pessoas d ON d.id = m.destino_id WHERE m.origem_id = $1`, id).
		Scan(&mesc.DestinoID, &mesc.DestinoCodigo, &mesc.DestinoNome, &mesc.Em, &mesc.Por); err {
	case nil:
		p.MescladoEm = &mesc
	case pgx.ErrNoRows:
	default:
		return p, err
	}
	if err := tx.QueryRow(ctx, `SELECT anonimizado_em, anonimizacao_completa_em::text FROM pessoas WHERE id = $1`, id).Scan(&p.AnonimizadoEm, &p.AnonimizacaoCompletaEm); err != nil {
		return p, err
	}
	var aviso string
	if err := tx.QueryRow(ctx, `SELECT coalesce(aviso_venda, '') FROM pessoas WHERE id = $1`, id).Scan(&aviso); err != nil {
		return p, err
	}
	p.AvisoVenda = &aviso
	if papel == Cliente {
		_, r, err := LerRestricao(ctx, tx, id, "venda")
		if err != nil {
			return p, err
		}
		p.VendaSituacao, p.VendaMotivo, p.VendaLiberaEm = &r.Situacao, &r.Motivo, &r.LiberaEm
	}
	if papel != Transportadora {
		var cond string
		if err := tx.QueryRow(ctx, `SELECT coalesce(condicao_pagamento_id::text, '') FROM pessoas WHERE id = $1`, id).Scan(&cond); err != nil {
			return p, err
		}
		p.CondicaoPagamentoID = &cond
	}
	if papel == Fornecedor {
		c, err := SituacaoCompra(ctx, tx, id)
		if err != nil {
			return p, err
		}
		p.CompraSituacao, p.CompraMotivo, p.CompraLiberaEm = &c.Situacao, &c.Motivo, &c.LiberaEm
	}
	lojas, restrito, err := perms.Restrito(ctx, tx)
	if err != nil {
		return p, err
	}
	situacao, sit := situacaoSQL, db.NovasCondicoes().ComArgs(id)
	if restrito {
		situacao = situacaoRestrita(sit.Param(lojas))
	}
	if err := tx.QueryRow(ctx, `SELECT `+situacao+` FROM pessoas p WHERE p.id = $1`, sit.Args...).Scan(&p.Situacao); err != nil {
		return p, err
	}
	p.LimiteEmUso, p.EmAberto, p.Comprado12Meses, p.LimiteComprometido = "0.00", "0.00", "0.00", "0.00"
	if papel == Cliente {
		cr, visto, err := CreditoDoLimiteVisto(ctx, tx, id, nil, lojas, restrito)
		if err != nil {
			return p, err
		}
		p.LimiteEmUso = cr.EmUso.StringFixed(2)
		// o saldo em aberto é a soma dos títulos que a pessoa pode abrir: só os das lojas dela
		p.EmAberto = visto.EmUso.StringFixed(2)
		p.LimiteComprometido = cr.Comprometido.StringFixed(2)
		p.Rede = resumoRede(cr, id, p.Nome)
		if p.LimiteZeroVale, err = LimiteZeroVale(ctx, tx, cr); err != nil {
			return p, err
		}
		var comprado decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT coalesce(sum(pd.total), 0) FROM pedidos pd JOIN situacoes_pedido sp ON sp.id = pd.situacao_venda_id
			WHERE pd.cliente_id = $1 AND pd.etapa = 'venda' AND pd.deleted_at IS NULL AND (sp.lanca_estoque OR sp.lanca_financeiro)
				AND pd.data_venda >= ((now() AT TIME ZONE 'America/Sao_Paulo')::date - interval '12 months')
				AND ($2::uuid[] IS NULL OR pd.loja_id = ANY($2))`, id, lojas).Scan(&comprado); err != nil {
			return p, err
		}
		p.Comprado12Meses = comprado.StringFixed(2)
	}
	rows, err := tx.Query(ctx, `SELECT e.id, e.tipo_endereco_id, coalesce(t.nome,''), e.principal, coalesce(e.cep,''), coalesce(e.logradouro,''), coalesce(e.numero,''),
		coalesce(e.complemento,''), coalesce(e.bairro,''), coalesce(e.cidade,''), coalesce(e.uf,''), coalesce(e.codigo_ibge,'')
		FROM pessoa_enderecos e LEFT JOIN tipos_endereco t ON t.id = e.tipo_endereco_id WHERE e.pessoa_id = $1 ORDER BY e.ordem`, id)
	if err != nil {
		return p, err
	}
	p.Enderecos, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Endereco, error) {
		var e Endereco
		err := r.Scan(&e.ID, &e.TipoEnderecoID, &e.TipoNome, &e.Principal, &e.CEP, &e.Logradouro, &e.Numero, &e.Complemento, &e.Bairro, &e.Cidade, &e.UF, &e.CodigoIBGE)
		return e, err
	})
	if err != nil {
		return p, err
	}
	rows, err = tx.Query(ctx, `SELECT c.id, c.tipo_contato_id, coalesce(t.nome,''), coalesce(c.nome,''), c.valor, coalesce(c.observacao,'')
		FROM pessoa_contatos c LEFT JOIN tipos_contato t ON t.id = c.tipo_contato_id WHERE c.pessoa_id = $1 ORDER BY c.ordem`, id)
	if err != nil {
		return p, err
	}
	p.Contatos, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Contato, error) {
		var c Contato
		err := r.Scan(&c.ID, &c.TipoContatoID, &c.TipoNome, &c.Nome, &c.Valor, &c.Observacao)
		return c, err
	})
	return p, err
}

// ---------- Escrita ----------

func (s *Service) Criar(ctx context.Context, papel Papel, in PessoaInput) (Pessoa, error) {
	if err := perms.Require(ctx, papel.perm("criar")); err != nil {
		return Pessoa{}, err
	}
	if err := acesso.Preservar(ctx, &in, nil); err != nil { // PERM-17: máscara copiada de outra tela não se grava
		return Pessoa{}, err
	}
	pr := authctx.Atual(ctx)
	var out Pessoa
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		id, err := criarTx(ctx, tx, s, papel, in, pr)
		if err != nil {
			return err
		}
		out, err = obter(ctx, tx, papel, id, false)
		return err
	})
	return out, err
}

func criarTx(ctx context.Context, tx pgx.Tx, s *Service, papel Papel, in PessoaInput, pr authctx.Principal) (uuid.UUID, error) {
	if err := s.validar(ctx, tx, papel, &in, nil); err != nil {
		return uuid.Nil, err
	}
	if err := validarMatriz(ctx, tx, papel, uuid.Nil, &in); err != nil {
		return uuid.Nil, err
	}
	if err := checarDuplicado(ctx, tx, papel, in.Documento, uuid.Nil); err != nil {
		return uuid.Nil, err
	}
	if papel == Cliente && in.VendedorID == nil { // CRM-G02: cliente novo sem vendedor recebe o da região do endereço
		vendedor, err := vendedorDoEnderecoNovo(ctx, tx, in.Enderecos)
		if err != nil {
			return uuid.Nil, err
		}
		in.VendedorID = vendedor
	}
	cod, err := numeracao.ProximoCadastro(ctx, tx, numeracao.Tipo(papel))
	if err != nil {
		return uuid.Nil, err
	}
	id := uuid.Must(uuid.NewV7())
	ativo := in.Ativo == nil || *in.Ativo
	var criador *uuid.UUID
	if pr.UserID != uuid.Nil {
		criador = &pr.UserID
	}
	if _, err := tx.Exec(ctx, `INSERT INTO pessoas (id, tenant_id, papel, codigo, tipo_pessoa, ativo, created_by, nome) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7)`,
		id, string(papel), cod, in.TipoPessoa, ativo, criador, in.Nome); err != nil {
		return uuid.Nil, err
	}
	if err := gravar(ctx, tx, id, cod, in); err != nil {
		return uuid.Nil, err
	}
	return id, audit.Log(ctx, tx, string(papel), id, "criado", map[string]any{"nome": in.Nome, "codigo": cod})
}

func checarDuplicado(ctx context.Context, tx pgx.Tx, papel Papel, doc string, exceto uuid.UUID) error {
	if doc == "" {
		return nil
	}
	var bloquear bool
	if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT bloquear_documento_repetido FROM tenant_config),true)`).Scan(&bloquear); err != nil {
		return err
	}
	if !bloquear {
		return nil
	}
	var nome string
	var cod int64
	err := tx.QueryRow(ctx, `SELECT nome, codigo FROM pessoas WHERE papel = $1 AND documento = $2 AND id <> $3 AND deleted_at IS NULL`, string(papel), doc, exceto).Scan(&nome, &cod)
	if err == nil {
		return apperr.Invalid(map[string]string{"documento": fmt.Sprintf("Já existe %s com este documento: %s (#%d).", strings.ToLower(papel.Nome()), nome, cod)})
	}
	if err == pgx.ErrNoRows {
		return nil
	}
	return err
}

// comando é um comando SQL com os argumentos, para executar um a um (gravar) ou em lote (migração de dados).
type comando struct {
	sql  string
	args []any
}

// colunasPessoa são as colunas que gravar escreve e os valores, na mesma ordem (INSERT e UPDATE saem desta lista).
func colunasPessoa(cod int64, in PessoaInput) (cols []string, vals []any) {
	extras, _ := json.Marshal(num.MapaOuVazio(in.CamposExtras))
	var dn *string
	if in.DataNascimento != "" {
		dn = &in.DataNascimento
	}
	ativo := in.Ativo == nil || *in.Ativo
	cols = []string{"tipo_pessoa", "ativo", "nome", "razao_social", "documento", "rg", "data_nascimento", "ie", "ie_isento", "tipo_contribuinte", "im", "suframa",
		"responsavel", "email", "telefone", "celular", "fax", "site", "pais", "vendedor_id", "limite_credito", "permite_exceder_limite", "observacoes", "campos_extras", "busca"}
	vals = []any{in.TipoPessoa, ativo, in.Nome, num.Nz(in.RazaoSocial), num.Nz(in.Documento), num.Nz(in.RG), dn, num.Nz(in.IE), in.IEIsento,
		in.TipoContribuinte, num.Nz(in.IM), num.Nz(in.Suframa), num.Nz(in.Responsavel), num.Nz(in.Email), num.Nz(in.Telefone), num.Nz(in.Celular), num.Nz(in.Fax), num.Nz(in.Site), in.Pais, in.VendedorID,
		in.LimiteCredito, in.PermiteExcederLimite, num.Nz(in.Observacoes), extras, buscaTexto(in, cod)}
	if in.OrgaoPublico != nil {
		cols = append(cols, "orgao_publico")
		vals = append(vals, *in.OrgaoPublico)
	}
	return
}

// marcador é o `$n` (p, de db.Condicoes.Param) de um valor de colunasPessoa; limite_credito entra com o tipo explícito.
func marcador(col, p string) string {
	if col == "limite_credito" {
		return p + "::numeric"
	}
	return p
}

// comandosGravar monta as gravações dos dados da pessoa que já existe em pessoas: atualiza as colunas e troca endereços e contatos.
func comandosGravar(id uuid.UUID, cod int64, in PessoaInput) []comando {
	cols, vals := colunasPessoa(cod, in)
	pa := db.NovasCondicoes().ComArgs(id) // $1 é o id; cada coluna recebe o $n do valor que entrou
	sets := make([]string, len(cols))
	for i, c := range cols {
		sets[i] = c + "=" + marcador(c, pa.Param(vals[i]))
	}
	cs := []comando{{"UPDATE pessoas SET " + strings.Join(sets, ", ") + ", updated_at=now() WHERE id=$1", pa.Args}}
	cs = append(cs, comandoAviso(id, in)...)
	cs = append(cs, comandoCondicao(id, in)...)
	cs = append(cs, comandoCompraSituacao(id, in)...)
	cs = append(cs, comandoMatriz(id, in)...)
	cs = append(cs, comandoRestricaoDe(id, in)...)
	cs = append(cs, comando{`DELETE FROM pessoa_enderecos WHERE pessoa_id = $1`, []any{id}})
	cs = append(cs, comandosEnderecos(id, in)...)
	cs = append(cs, comando{`DELETE FROM pessoa_contatos WHERE pessoa_id = $1`, []any{id}})
	return append(cs, comandosContatos(id, in)...)
}

// comandosNova monta a criação da pessoa de uma vez (uma linha em pessoas, sem o INSERT mínimo e o UPDATE depois: o índice de
// busca é caro) com endereços e contatos. Na migração de dados.
func comandosNova(id uuid.UUID, papel Papel, cod int64, criador *uuid.UUID, in PessoaInput) []comando {
	cols, vals := colunasPessoa(cod, in)
	pa := db.NovasCondicoes().ComArgs(id, string(papel), cod, criador) // $1..$4 fixos; cada coluna recebe o $n do valor que entrou
	marc := make([]string, len(cols))
	for i, c := range cols {
		marc[i] = marcador(c, pa.Param(vals[i]))
	}
	args := pa.Args
	cs := []comando{{"INSERT INTO pessoas (id, tenant_id, papel, codigo, created_by, " + strings.Join(cols, ", ") + ") VALUES ($1, app_tenant(), $2, $3, $4, " + strings.Join(marc, ", ") + ")", args}}
	cs = append(cs, comandoAviso(id, in)...)
	cs = append(cs, comandoCondicao(id, in)...)
	cs = append(cs, comandoCompraSituacao(id, in)...)
	cs = append(cs, comandoMatriz(id, in)...)
	cs = append(cs, comandosEnderecos(id, in)...)
	return append(cs, comandosContatos(id, in)...)
}

// comandoAviso grava o aviso de venda só quando a entrada o traz (omitido mantém o atual).
func comandoAviso(id uuid.UUID, in PessoaInput) []comando {
	if in.AvisoVenda == nil {
		return nil
	}
	return []comando{{`UPDATE pessoas SET aviso_venda = $2 WHERE id = $1`, []any{id, num.Nz(*in.AvisoVenda)}}}
}

// comandoRestricaoDe grava a restrição de venda (CAD-04) só quando a entrada a traz (já validada; omitido mantém a atual).
func comandoRestricaoDe(id uuid.UUID, in PessoaInput) []comando {
	if in.VendaSituacao == nil {
		return nil
	}
	r := Restricao{Situacao: *in.VendaSituacao}
	if in.VendaMotivo != nil {
		r.Motivo = *in.VendaMotivo
	}
	if in.VendaLiberaEm != nil {
		r.LiberaEm = *in.VendaLiberaEm
	}
	return comandoRestricao(id, "venda", r, true)
}

// comandoCondicao grava a condição de pagamento padrão só quando a entrada a traz (omitido mantém a atual; vazio remove).
func comandoCondicao(id uuid.UUID, in PessoaInput) []comando {
	if in.CondicaoPagamentoID == nil {
		return nil
	}
	var v any
	if *in.CondicaoPagamentoID != "" {
		v = *in.CondicaoPagamentoID
	}
	return []comando{{`UPDATE pessoas SET condicao_pagamento_id = $2::uuid WHERE id = $1`, []any{id, v}}}
}

func comandosEnderecos(id uuid.UUID, in PessoaInput) []comando {
	var cs []comando
	for i, e := range in.Enderecos {
		cs = append(cs, comando{`INSERT INTO pessoa_enderecos (id, tenant_id, pessoa_id, tipo_endereco_id, principal, cep, logradouro, numero, complemento, bairro, cidade, uf, codigo_ibge, ordem)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
			[]any{uuid.Must(uuid.NewV7()), id, e.TipoEnderecoID, e.Principal, num.Nz(e.CEP), num.Nz(e.Logradouro), num.Nz(e.Numero), num.Nz(e.Complemento), num.Nz(e.Bairro), num.Nz(e.Cidade), num.Nz(e.UF), num.Nz(e.CodigoIBGE), i}})
	}
	return cs
}

func comandosContatos(id uuid.UUID, in PessoaInput) []comando {
	var cs []comando
	for i, c := range in.Contatos {
		cs = append(cs, comando{`INSERT INTO pessoa_contatos (id, tenant_id, pessoa_id, tipo_contato_id, nome, valor, observacao, ordem) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7)`,
			[]any{uuid.Must(uuid.NewV7()), id, c.TipoContatoID, num.Nz(c.Nome), strings.TrimSpace(c.Valor), num.Nz(c.Observacao), i}})
	}
	return cs
}

func gravar(ctx context.Context, tx pgx.Tx, id uuid.UUID, cod int64, in PessoaInput) error {
	for _, c := range comandosGravar(id, cod, in) {
		if _, err := tx.Exec(ctx, c.sql, c.args...); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) Atualizar(ctx context.Context, papel Papel, id uuid.UUID, campos PessoaEdicao) (Pessoa, error) {
	if err := perms.Require(ctx, papel.perm("editar")); err != nil {
		return Pessoa{}, err
	}
	in := campos.PessoaInput
	versao := campos.Versao
	var out Pessoa
	gerente := ""
	if papel == Cliente { // CAD-04: voltar a «liberado» exige o código de gerente (conferido antes da transação: o Argon2id é lento)
		var err error
		if gerente, err = s.exigirGerenteParaLiberar(ctx, id, in.VendaSituacao, in.VendaCodigoGerente, "venda_codigo_gerente"); err != nil {
			return Pessoa{}, err
		}
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		antes, err := obter(ctx, tx, papel, id, versao != nil)
		if err != nil {
			return err
		}
		if err := exigirNoEscopo(ctx, tx, papel, acesso.OpEditar, id); err != nil { // PERM-05
			return err
		}
		if err := edicao.Conferir(versao, antes.AtualizadoEm); err != nil {
			return err
		}
		if err := acesso.Preservar(ctx, &in, antes); err != nil { // PERM-17: o que a pessoa não vê não se apaga nem vira máscara
			return err
		}
		if err := s.validar(ctx, tx, papel, &in, antes.CamposExtras); err != nil {
			return err
		}
		if err := validarMatriz(ctx, tx, papel, id, &in); err != nil {
			return err
		}
		if err := checarDuplicado(ctx, tx, papel, in.Documento, id); err != nil {
			return err
		}
		if err := gravar(ctx, tx, id, antes.Codigo, in); err != nil {
			return err
		}
		out, err = obter(ctx, tx, papel, id, false)
		if err != nil {
			return err
		}
		if gerente != "" {
			if err := audit.Log(ctx, tx, string(papel), id, "venda_liberada", map[string]any{"liberado_por": gerente}); err != nil {
				return err
			}
		}
		return audit.Log(ctx, tx, string(papel), id, "atualizado", diff(antes, out))
	})
	return out, err
}

// diff resume os campos alterados para o histórico.
func diff(a, b Pessoa) map[string]any {
	ma, mb := audit.ParaMapa(a.PessoaInput), audit.ParaMapa(b.PessoaInput)
	out := map[string]any{}
	for k, v := range mb {
		if fmt.Sprint(ma[k]) != fmt.Sprint(v) && k != "enderecos" && k != "contatos" {
			out[k] = map[string]any{"de": ma[k], "para": v}
		}
	}
	for k := range ma {
		if _, ok := mb[k]; !ok && k != "enderecos" && k != "contatos" {
			out[k] = map[string]any{"de": ma[k], "para": nil}
		}
	}
	if fmt.Sprint(ma["enderecos"]) != fmt.Sprint(mb["enderecos"]) {
		out["enderecos"] = "alterados"
	}
	if fmt.Sprint(ma["contatos"]) != fmt.Sprint(mb["contatos"]) {
		out["contatos"] = "alterados"
	}
	return map[string]any{"campos": out}
}

func (s *Service) Excluir(ctx context.Context, papel Papel, id uuid.UUID) error {
	if err := perms.Require(ctx, papel.perm("excluir")); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := exigirNoEscopo(ctx, tx, papel, acesso.OpExcluir, id); err != nil { // PERM-05
			return err
		}
		if err := recusarExcluirMatriz(ctx, tx, papel, []uuid.UUID{id}); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE pessoas SET deleted_at = now(), ativo = false WHERE id = $1 AND papel = $2 AND deleted_at IS NULL`, id, string(papel))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound(papel.Nome())
		}
		return audit.Log(ctx, tx, string(papel), id, "excluido", nil)
	})
}

// AcoesEmMassa: ações aceitas pela ação em massa de cadastros (HTTP e MCP usam esta lista).
// A tag enum de AcaoEmMassa.Acao repete os mesmos valores (a tag exige literal); o teste de enum confere os dois.
var AcoesEmMassa = []string{"ativar", "inativar", "trocar_vendedor", "excluir"}

// ValidarAcaoEmMassa recusa ação fora de AcoesEmMassa e trocar_vendedor para transportadora.
func ValidarAcaoEmMassa(papel Papel, acao string) error {
	if !slices.Contains(AcoesEmMassa, acao) {
		return apperr.InvalidMsg("ação inválida: use " + texto.ListaOu(AcoesEmMassa...))
	}
	if acao == "trocar_vendedor" && papel == Transportadora {
		return apperr.InvalidMsg("Transportadoras não têm vendedor.")
	}
	return nil
}

type AcaoEmMassa struct {
	IDs        []uuid.UUID `json:"ids" minItems:"1" maxItems:"1000"`
	Acao       string      `json:"acao" enum:"ativar,inativar,excluir,trocar_vendedor"`
	VendedorID *uuid.UUID  `json:"vendedor_id,omitempty" required:"false"`
}

func (s *Service) EmMassa(ctx context.Context, papel Papel, in AcaoEmMassa) (int, error) {
	ids, err := s.EmMassaIDs(ctx, papel, in)
	return len(ids), err
}

// PermAcaoEmMassa é a permissão que a ação em massa pede. Fica num lugar só: o service confere e a ferramenta MCP usa a mesma para recusar
// o pedido de aprovação de quem não pode (SEG-54).
func PermAcaoEmMassa(papel Papel, acao string) string {
	return papel.perm(map[string]string{"ativar": "editar", "inativar": "editar", "trocar_vendedor": "editar", "excluir": "excluir"}[acao])
}

// EmMassaIDs faz o mesmo que EmMassa e devolve os ids dos cadastros afetados (a ferramenta MCP mostra o que ficou de fora).
func (s *Service) EmMassaIDs(ctx context.Context, papel Papel, in AcaoEmMassa) ([]uuid.UUID, error) {
	if err := perms.Require(ctx, PermAcaoEmMassa(papel, in.Acao)); err != nil {
		return nil, err
	}
	if err := ValidarAcaoEmMassa(papel, in.Acao); err != nil {
		return nil, err
	}
	var feitos []uuid.UUID
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if papel == Cliente { // PERM-05: a ação em massa só alcança o que a pessoa alcançaria uma a uma
			op := acesso.OpEditar
			if in.Acao == "excluir" {
				op = acesso.OpExcluir
			}
			ids, err := acesso.FiltrarRegistros(ctx, tx, acesso.DomClientes, op, in.IDs)
			if err != nil {
				return err
			}
			in.IDs = ids
		}
		if in.Acao == "excluir" {
			if err := recusarExcluirMatriz(ctx, tx, papel, in.IDs); err != nil {
				return err
			}
		}
		if in.Acao == "trocar_vendedor" {
			ids, err := trocarVendedorTx(ctx, tx, papel, in.IDs, in.VendedorID, map[string]any{"em_massa": true})
			feitos = ids
			return err
		}
		var q string
		args := []any{in.IDs, string(papel)}
		switch in.Acao {
		case "ativar":
			q = `UPDATE pessoas SET ativo = true, updated_at = now()`
		case "inativar":
			q = `UPDATE pessoas SET ativo = false, updated_at = now()`
		case "excluir":
			q = `UPDATE pessoas SET deleted_at = now(), ativo = false`
		}
		rows, err := tx.Query(ctx, q+` WHERE id = ANY($1) AND papel = $2 AND deleted_at IS NULL RETURNING id`, args...)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		feitos = ids
		for _, id := range ids {
			if err := audit.Log(ctx, tx, string(papel), id, in.Acao, map[string]any{"em_massa": true}); err != nil {
				return err
			}
		}
		return nil
	})
	return feitos, err
}

// trocarVendedorTx é o único lugar que muda o vendedor de vários cadastros: a ação em massa «trocar_vendedor» e «Transferir carteira»
// (CRM-G02) passam por aqui, com o mesmo histórico de cada cadastro. `dados` entra no registro de cada um (de onde veio a troca).
func trocarVendedorTx(ctx context.Context, tx pgx.Tx, papel Papel, ids []uuid.UUID, vendedor *uuid.UUID, dados map[string]any) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `UPDATE pessoas SET vendedor_id = $3, updated_at = now() WHERE id = ANY($1) AND papel = $2 AND deleted_at IS NULL RETURNING id`, ids, string(papel), vendedor)
	if err != nil {
		return nil, err
	}
	feitos, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, err
	}
	for _, id := range feitos {
		if err := audit.Log(ctx, tx, string(papel), id, "trocar_vendedor", dados); err != nil {
			return nil, err
		}
	}
	return feitos, nil
}

func (s *Service) Eventos(ctx context.Context, papel Papel, id uuid.UUID) ([]audit.Evento, error) {
	if err := perms.Require(ctx, papel.perm("ver")); err != nil {
		return nil, err
	}
	var out []audit.Evento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := db.ExigirExiste(ctx, tx, "pessoas", id, papel.Nome()); err != nil {
			return err
		}
		if err := exigirNoEscopo(ctx, tx, papel, acesso.OpVer, id); err != nil { // PERM-05
			return err
		}
		var err error
		out, err = audit.List(ctx, tx, string(papel), id)
		return err
	})
	if out == nil {
		out = []audit.Evento{}
	}
	out = audit.SemCampos(out, acesso.NomesProtegidos[PessoaInput](ctx)) // PERM-17: o histórico não conta o valor de um campo protegido
	return semDestinoDoExtrato(ctx, out), err
}
