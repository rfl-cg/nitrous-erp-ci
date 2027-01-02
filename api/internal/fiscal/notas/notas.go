package notas

import (
	"context"
	"encoding/json"
	"fmt"
	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/idempotencia"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/cadastro"
	"nitrous/api/internal/fiscal/ibscbs"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/ibge"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/numeracao"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/endereco"
	"nitrous/api/internal/platform/linkpublico"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

const (
	NFe  = 55
	NFCe = 65
)

var brt = br.Local()

func nomeModelo(modelo int) string {
	if modelo == NFCe {
		return "NFC-e"
	}
	return "NF-e"
}

func modeloValido(modelo int) error {
	if modelo != NFe && modelo != NFCe {
		return apperr.InvalidMsg("Modelo de nota inválido: use 55 (NF-e) ou 65 (NFC-e).")
	}
	return nil
}

// ---------- Tipos ----------

type NotaDestinatario struct {
	PessoaID        *uuid.UUID `json:"pessoa_id,omitempty" required:"false" doc:"Cliente ou fornecedor do cadastro: preenche o que ficar em branco"`
	OrgaoPublico    bool       `json:"orgao_publico,omitempty" required:"false" doc:"Destinatário da administração pública"`
	TipoDocumento   string     `json:"tipo_documento,omitempty" required:"false" enum:"CPF,CNPJ,EX," doc:"Calculado a partir do documento. Valores: CPF, CNPJ, EX (estrangeiro)"`
	Documento       string     `json:"documento,omitempty" required:"false" doc:"CPF ou CNPJ"`
	Nome            string     `json:"nome,omitempty" required:"false" maxLength:"150" doc:"Razão social ou nome"`
	IndicadorIE     int        `json:"indicador_ie,omitempty" required:"false" enum:"0,1,2,9" doc:"1 contribuinte ICMS, 2 contribuinte isento, 9 não contribuinte; 0 = pelo cadastro"`
	IE              string     `json:"ie,omitempty" required:"false" jsonschema:"inscrição estadual do destinatário"`
	Suframa         string     `json:"suframa,omitempty" required:"false" jsonschema:"inscrição na Suframa, se houver"`
	IM              string     `json:"im,omitempty" required:"false" jsonschema:"inscrição municipal do destinatário"`
	CEP             string     `json:"cep,omitempty" required:"false" jsonschema:"CEP, só números ou com hífen"`
	Logradouro      string     `json:"logradouro,omitempty" required:"false" maxLength:"120" jsonschema:"rua, avenida ou similar"`
	Numero          string     `json:"numero,omitempty" required:"false" maxLength:"20" jsonschema:"número do endereço"`
	Complemento     string     `json:"complemento,omitempty" required:"false" maxLength:"60" jsonschema:"complemento (sala, bloco, apto)"`
	Bairro          string     `json:"bairro,omitempty" required:"false" maxLength:"120" jsonschema:"bairro"`
	Cidade          string     `json:"cidade,omitempty" required:"false" maxLength:"120" jsonschema:"nome da cidade"`
	CodigoMunicipio string     `json:"codigo_municipio,omitempty" required:"false" doc:"Código IBGE do município (7 dígitos)"`
	UF              string     `json:"uf,omitempty" required:"false" jsonschema:"sigla do estado (2 letras), ex.: SP"`
	Pais            string     `json:"pais,omitempty" required:"false" jsonschema:"país do destinatário (vazio: Brasil)"`
	Telefone        string     `json:"telefone,omitempty" required:"false" maxLength:"30" jsonschema:"telefone com DDD"`
	Email           string     `json:"email,omitempty" required:"false" maxLength:"254" jsonschema:"e-mail para contato"`
}

type NotaVolume struct {
	Quantidade  string `json:"quantidade,omitempty" required:"false" jsonschema:"quantidade de volumes (número inteiro)"`
	Especie     string `json:"especie,omitempty" required:"false" jsonschema:"espécie dos volumes (caixa, fardo etc.)"`
	Marca       string `json:"marca,omitempty" required:"false" maxLength:"60" jsonschema:"marca dos volumes"`
	Numeracao   string `json:"numeracao,omitempty" required:"false" jsonschema:"numeração dos volumes"`
	PesoLiquido string `json:"peso_liquido,omitempty" required:"false" jsonschema:"peso líquido em kg, texto decimal (vírgula também é aceita; até 3 casas)"`
	PesoBruto   string `json:"peso_bruto,omitempty" required:"false" jsonschema:"peso bruto em kg, texto decimal (vírgula também é aceita; até 3 casas)"`
	// O peso que o sistema somou dos itens: enquanto o campo for igual a ele, é somado de novo a cada gravação.
	PesoLiquidoItens string `json:"peso_liquido_itens,omitempty" required:"false" jsonschema:"preenchido pelo sistema quando o peso líquido veio dos itens; devolva como recebeu, ou omita o peso, para somar novamente"`
	PesoBrutoItens   string `json:"peso_bruto_itens,omitempty" required:"false" jsonschema:"preenchido pelo sistema quando o peso bruto veio dos itens; devolva como recebeu, ou omita o peso, para somar novamente"`
}

type NotaTransporte struct {
	Modalidade       int        `json:"modalidade" enum:"0,1,2,3,4,9" doc:"0 remetente (CIF), 1 destinatário (FOB), 2 terceiros, 3 próprio do remetente, 4 próprio do destinatário, 9 sem frete"`
	TransportadoraID *uuid.UUID `json:"transportadora_id,omitempty" required:"false" jsonschema:"id (uuid) da transportadora do cadastro: preenche o que ficar em branco"`
	Documento        string     `json:"documento,omitempty" required:"false" jsonschema:"CPF ou CNPJ da transportadora"`
	Nome             string     `json:"nome,omitempty" required:"false" maxLength:"150" jsonschema:"nome da transportadora"`
	IE               string     `json:"ie,omitempty" required:"false" jsonschema:"inscrição estadual da transportadora"`
	Endereco         string     `json:"endereco,omitempty" required:"false" maxLength:"120" jsonschema:"endereço da transportadora"`
	Cidade           string     `json:"cidade,omitempty" required:"false" maxLength:"120" jsonschema:"cidade da transportadora"`
	UF               string     `json:"uf,omitempty" required:"false" jsonschema:"sigla do estado da transportadora, 2 letras"`
	Volume           NotaVolume `json:"volume" jsonschema:"volumes transportados"`
	// Só NF-e e só com o recurso ligado pela empresa (ver RecursosNFe).
	Veiculo      *fiscal.VeiculoNFe             `json:"veiculo,omitempty" required:"false" jsonschema:"veículo do transporte (só NF-e; não se aplica a operação interestadual)"`
	Reboques     []fiscal.VeiculoNFe            `json:"reboques,omitempty" required:"false" maxItems:"5" jsonschema:"reboques, no máximo 5 (só NF-e; não se aplica a operação interestadual)"`
	RetencaoICMS *fiscal.RetencaoICMSTransporte `json:"retencao_icms,omitempty" required:"false" jsonschema:"retenção do ICMS do serviço de transporte (só NF-e)"`
}

type NotaPagamento struct {
	FormaID     *uuid.UUID `json:"forma_id,omitempty" required:"false" doc:"Forma de pagamento do cadastro; define o meio"`
	Meio        string     `json:"meio,omitempty" required:"false" doc:"Meio de pagamento da NF-e (tPag), ex.: 01 dinheiro, 03 cartão de crédito, 17 Pix, 90 sem pagamento, 91 pagamento posterior (valor zero). Definido pela forma de pagamento, quando informada"`
	FormaNome   string     `json:"forma_nome,omitempty" required:"false" readOnly:"true" jsonschema:"nome da forma de pagamento (só leitura; ignorado ao gravar)"`
	Valor       string     `json:"valor" jsonschema:"valor pago em reais, texto decimal, ex.: 150.00 (vírgula também é aceita; no máximo 2 casas)"`
	Troco       string     `json:"troco,omitempty" required:"false" jsonschema:"troco em reais, texto decimal (vírgula também é aceita; no máximo 2 casas)"`
	Autorizacao string     `json:"autorizacao,omitempty" required:"false" doc:"Código de autorização (cartão)"`
	Vencimento  string     `json:"vencimento,omitempty" required:"false" doc:"AAAA-MM-DD; usado apenas no financeiro (Gerar financeiro). Vazio: data de emissão"`
	TransacaoID *uuid.UUID `json:"transacao_id,omitempty" required:"false" doc:"Transação de pagamento iniciada antes da nota (Pix dinâmico, boleto...), de /fiscal/transacoes-pagamento. Com a chave «vincular_pagamento» da loja ativada, é incluída no grupo YC (gPgtoVinc) do XML"`
}

type NotaItemInput struct {
	subtotalDevolucao      *decimal.Decimal
	atualizarCFOPDevolucao bool
	impostosDevolucao      *ImpostosItem
	devolucaoST            bool

	RetencaoST *RetencaoST `json:"retencao_st,omitempty" required:"false" jsonschema:"ICMS-ST retido anteriormente, para devolução ou venda de substituído"`
	ItemID     *uuid.UUID  `json:"item_id,omitempty" required:"false" doc:"Produto do cadastro: preenche descrição, NCM, unidade e origem"`
	GrupoID    *uuid.UUID  `json:"grupo_id,omitempty" required:"false" doc:"Altera o grupo de tributação apenas deste item"`
	Codigo     string      `json:"codigo,omitempty" required:"false" jsonschema:"código do produto na nota"`
	EAN        string      `json:"ean,omitempty" required:"false" jsonschema:"código de barras (GTIN) do item"`
	Descricao  string      `json:"descricao,omitempty" required:"false" maxLength:"2000" jsonschema:"descrição do item na nota"`
	NCM        string      `json:"ncm,omitempty" required:"false" jsonschema:"código NCM do item, 8 dígitos"`
	CEST       string      `json:"cest,omitempty" required:"false" jsonschema:"código CEST do item"`
	CFOP       string      `json:"cfop,omitempty" required:"false" doc:"Vazio: o da natureza (ou da regra do produto)"`
	Unidade    string      `json:"unidade,omitempty" required:"false" jsonschema:"unidade comercial do item, ex.: UN, KG"`
	Origem     *int        `json:"origem,omitempty" required:"false" minimum:"0" maximum:"8" jsonschema:"origem da mercadoria, de 0 a 8 (0 nacional)"`
	Quantidade string      `json:"quantidade" jsonschema:"quantidade, texto decimal (vírgula também é aceita; até 4 casas)"`
	ValorUnit  string      `json:"valor_unit,omitempty" required:"false" doc:"Vazio: preço do produto na tabela padrão"`
	Desconto   string      `json:"desconto,omitempty" required:"false" doc:"Valor em reais"`
	Frete      string      `json:"frete,omitempty" required:"false" jsonschema:"frete rateado ao item em reais, texto decimal (vírgula também é aceita; no máximo 2 casas)"`
	Seguro     string      `json:"seguro,omitempty" required:"false" jsonschema:"seguro rateado ao item em reais, texto decimal (vírgula também é aceita; no máximo 2 casas)"`
	Outras     string      `json:"outras,omitempty" required:"false" jsonschema:"outras despesas do item em reais, texto decimal (vírgula também é aceita; no máximo 2 casas)"`

	DFeReferenciado *fiscal.DFeReferenciado `json:"dfe_referenciado,omitempty" required:"false" doc:"Documento e item de origem numa NF-e de devolução com referências por item"`
	AtividadeSN     string                  `json:"atividade_sn,omitempty" required:"false" enum:"01,02,03,04,90," doc:"Atividade do Simples (cAtivSN, NT 2026.005) apenas deste item. Valores: 01, 02, 03, 04, 90 (90 = outras atividades). Vazio: automática (a da loja ou, a partir de 2027, 90 em devolução, transferência, remessa e bonificação). Aplica-se apenas a loja que informa o cAtivSN (CRT 1 ou 2, ou regime normal com opção pendente)"`
}

type NotaInput struct {
	edicao.Precondicao
	devolucaoVendaID, devolucaoCompraID *uuid.UUID

	LojaID           *uuid.UUID        `json:"loja_id,omitempty" required:"false" doc:"Padrão: loja atual"`
	NaturezaID       uuid.UUID         `json:"natureza_id" doc:"A natureza de operação preenche o resto"`
	Numero           *int64            `json:"numero,omitempty" required:"false" doc:"Vazio: próximo número da loja"`
	Emissao          string            `json:"emissao,omitempty" required:"false" doc:"AAAA-MM-DDTHH:MM (horário de Brasília); vazio: agora"`
	DataSaida        string            `json:"data_saida,omitempty" required:"false" doc:"Vazio: na emissão"`
	TipoOperacao     *int              `json:"tipo_operacao,omitempty" required:"false" enum:"0,1" doc:"0 entrada, 1 saída; vazio: da natureza"`
	Finalidade       *int              `json:"finalidade,omitempty" required:"false" enum:"1,2,3,4" jsonschema:"Finalidade da NF-e. Valores: 1 normal, 2 complementar, 3 ajuste, 4 devolução"`
	ConsumidorFinal  *bool             `json:"consumidor_final,omitempty" required:"false" jsonschema:"true se o destinatário é consumidor final; vazio: pela natureza"`
	Presenca         *int              `json:"presenca,omitempty" required:"false" minimum:"0" maximum:"9" doc:"Tipo de atendimento (indicador de presença): 0 não se aplica, 1 presencial, 2 internet, 3 telemarketing, 4 entrega em domicílio, 5 presencial fora do estabelecimento, 9 outros"`
	IndIntermed      *int              `json:"ind_intermed,omitempty" required:"false" enum:"0,1" doc:"Indicador de intermediador (indIntermed, NT 2020.006): 0 operação sem intermediador (site ou plataforma própria), 1 em site ou plataforma de terceiros. Aplica-se aos atendimentos 1, 2, 3, 4 e 9 (proibido em 0 e 5). Vazio: 0 em nota de saída normal nesses atendimentos (exceto CFOP 5205-5207, 5251-5258, 5301-5307); 1 quando vier intermediador_id"`
	IntermediadorID  *uuid.UUID        `json:"intermediador_id,omitempty" required:"false" doc:"Intermediador do cadastro Fiscal, obrigatório com ind_intermed 1; gera o grupo infIntermed"`
	IDCadIntTran     string            `json:"id_cad_int_tran,omitempty" required:"false" minLength:"0" maxLength:"60" doc:"Identificador da empresa no intermediador apenas desta nota; vazio: o do cadastro"`
	Destino          *int              `json:"destino,omitempty" required:"false" enum:"1,2,3" doc:"1 interna, 2 interestadual, 3 exterior; vazio: pelo estado do destinatário"`
	Destinatario     *NotaDestinatario `json:"destinatario,omitempty" required:"false" jsonschema:"destinatário da nota; com pessoa_id, os campos em branco são preenchidos pelo cadastro"`
	Retirada         *NotaLocal        `json:"retirada,omitempty" required:"false" doc:"Local de retirada diferente do endereço do emitente, com CNPJ/CPF e IE próprios (NT 2026.007); vazio: o grupo não é gerado. Só NF-e"`
	Entrega          *NotaLocal        `json:"entrega,omitempty" required:"false" doc:"Local de entrega diferente do endereço do destinatário, com CNPJ/CPF e IE próprios (NT 2026.007); vazio: o grupo não é gerado. Só NF-e"`
	Exportacao       *NotaExportacao   `json:"exportacao,omitempty" required:"false" doc:"Local de embarque (grupo exporta). Apenas NF-e de saída com destino no exterior e com o recurso ativado pela empresa; vazio: o grupo não é gerado" jsonschema:"local de embarque da NF-e para o exterior (grupo exporta)"`
	Itens            []NotaItemInput   `json:"itens" maxItems:"990" jsonschema:"itens da nota (até 990)"`
	AjusteTotal      *NotaAjusteTotal  `json:"ajuste_total,omitempty" required:"false" doc:"«Ajustar total»: frete, seguro, desconto e outras despesas da nota inteira, rateados pelos itens na proporção do valor dos produtos; substitui o campo correspondente de cada item" jsonschema:"ajusta o total da nota: frete, seguro, desconto e outras despesas da nota inteira, rateados pelos itens (substitui o campo correspondente de cada item)"`
	Transporte       *NotaTransporte   `json:"transporte,omitempty" required:"false" jsonschema:"dados do transporte e do volume"`
	Pagamentos       []NotaPagamento   `json:"pagamentos,omitempty" maxItems:"100" required:"false" jsonschema:"formas de pagamento da nota"`
	NFeReferenciadas []string          `json:"nfe_referenciadas,omitempty" maxItems:"500" required:"false" doc:"Chaves de acesso (44 caracteres; letras só no CNPJ do emitente) das notas referenciadas"`
	InfoComplementar *string           `json:"info_complementar,omitempty" required:"false" doc:"Vazio (ausente) = texto padrão das configurações e da natureza"`
	InfoFisco        string            `json:"info_fisco,omitempty" required:"false" jsonschema:"informações de interesse do fisco, texto livre"`

	RetencoesFederais *fiscal.RetencoesFederaisNFe `json:"retencoes_federais,omitempty" required:"false" doc:"Tributos federais retidos (total/retTrib). Só NF-e e só com o recurso ativado pela empresa" jsonschema:"tributos federais retidos (só NF-e)"`
}

type NotaItem struct {
	Ordem      int          `json:"ordem"`
	ItemID     *uuid.UUID   `json:"item_id"`
	FotoID     *uuid.UUID   `json:"foto_id,omitempty" doc:"Foto principal do produto (GET /campo/foto/{id})"`
	GrupoID    *uuid.UUID   `json:"grupo_id" doc:"Grupo de tributação aplicado ao item"`
	GrupoNome  string       `json:"grupo_nome"`
	Codigo     string       `json:"codigo"`
	EAN        string       `json:"ean"`
	Descricao  string       `json:"descricao"`
	NCM        string       `json:"ncm"`
	CEST       string       `json:"cest"`
	CFOP       string       `json:"cfop"`
	Unidade    string       `json:"unidade"`
	Origem     int          `json:"origem"`
	Quantidade string       `json:"quantidade"`
	ValorUnit  string       `json:"valor_unit"`
	Desconto   string       `json:"desconto"`
	Frete      string       `json:"frete"`
	Seguro     string       `json:"seguro"`
	Outras     string       `json:"outras"`
	Subtotal   string       `json:"subtotal" doc:"Quantidade × valor unitário"`
	Impostos   ImpostosItem `json:"impostos"`

	DFeReferenciado *fiscal.DFeReferenciado `json:"dfe_referenciado,omitempty" required:"false"`

	AtividadeSN         string `json:"atividade_sn,omitempty" required:"false" doc:"Atividade do Simples escolhida apenas para este item; vazio: automática"`
	AtividadeSNNota     string `json:"atividade_sn_nota,omitempty" required:"false" readOnly:"true" doc:"cAtivSN incluído no XML conforme a data de emissão do rascunho; vazio: não informa"`
	AtividadeSNSugerida bool   `json:"atividade_sn_sugerida,omitempty" required:"false" readOnly:"true" doc:"O 90 foi sugerido automaticamente (devolução, transferência, remessa ou bonificação, a partir de 2027)"`
}

type NotaTotais struct {
	Produtos string            `json:"produtos"`
	Frete    string            `json:"frete"`
	Seguro   string            `json:"seguro"`
	Desconto string            `json:"desconto"`
	Outras   string            `json:"outras"`
	BaseICMS string            `json:"base_icms"`
	ICMS     string            `json:"icms"`
	BaseST   string            `json:"base_st"`
	ST       string            `json:"st"`
	IPI      string            `json:"ipi"`
	PIS      string            `json:"pis"`
	COFINS   string            `json:"cofins"`
	Tributos string            `json:"tributos" doc:"Tributos aproximados (Lei 12.741)"`
	Total    string            `json:"total"`
	IBSCBS   *IBSCBSTotaisNota `json:"ibscbs,omitempty" required:"false" doc:"IBSCBSTot: totais de IBS e CBS dos itens calculados (regime normal)"`
}

type NotaFiscal struct {
	DevolucaoVendaID    *uuid.UUID `json:"devolucao_venda_id,omitempty"`
	DevolucaoCompraID   *uuid.UUID `json:"devolucao_compra_id,omitempty"`
	CompraDaDevolucaoID *uuid.UUID `json:"compra_da_devolucao_id,omitempty"`

	ID                uuid.UUID         `json:"id"`
	LojaID            uuid.UUID         `json:"loja_id"`
	LojaNome          string            `json:"loja_nome"`
	Modelo            int               `json:"modelo" enum:"55,65"`
	Serie             int               `json:"serie"`
	Numero            int64             `json:"numero"`
	Origem            string            `json:"origem" enum:"manual,venda,transferencia,importada"`
	Status            string            `json:"status" enum:"rascunho,autorizada,cancelada,rejeitada,denegada,inutilizada"`
	Editavel          bool              `json:"editavel" doc:"Só rascunho e nota rejeitada (sem envio incerto à SEFAZ) podem ser editadas ou excluídas"`
	Emitivel          bool              `json:"emitivel" doc:"Rascunho ou nota rejeitada sem avisos nem bloqueios tributários; a emissão ainda confere certificado e requisitos do motor"`
	BloqueiosEmissao  []string          `json:"bloqueios_emissao" doc:"Impedimentos tributários persistidos; não basta ignorar avisos para emitir"`
	Ambiente          int               `json:"ambiente"`
	NaturezaID        *uuid.UUID        `json:"natureza_id"`
	NaturezaNome      string            `json:"natureza_nome"`
	TipoOperacao      int               `json:"tipo_operacao"`
	Finalidade        int               `json:"finalidade"`
	ConsumidorFinal   bool              `json:"consumidor_final"`
	Presenca          int               `json:"presenca"`
	IndIntermed       *int              `json:"ind_intermed" required:"false" enum:"0,1" doc:"indIntermed da nota; nulo = não informado"`
	IntermediadorID   *uuid.UUID        `json:"intermediador_id" required:"false"`
	IntermediadorNome string            `json:"intermediador_nome,omitempty" required:"false"`
	IntermediadorCNPJ string            `json:"intermediador_cnpj,omitempty" required:"false" doc:"CNPJ do intermediador copiado do cadastro ao salvar a nota"`
	IDCadIntTran      string            `json:"id_cad_int_tran,omitempty" required:"false" doc:"idCadIntTran desta nota"`
	SubstitutaID      *uuid.UUID        `json:"contingencia_substituta_id,omitempty" required:"false"`
	ServidorReserva   *NotaSVC          `json:"servidor_reserva,omitempty" required:"false" doc:"Preenchido na NF-e emitida pelo servidor de contingência (SVC)"`
	Alerta            string            `json:"alerta,omitempty" required:"false" doc:"Pendência fiscal que exige ação do usuário (ex.: duas NFC-e autorizadas para a mesma venda)"`
	FormaEmissao      int               `json:"forma_emissao"`
	Destino           int               `json:"destino"`
	Emissao           time.Time         `json:"emissao"`
	DataSaida         *time.Time        `json:"data_saida"`
	PedidoID          *uuid.UUID        `json:"pedido_id"`
	PedidoNumero      *int64            `json:"pedido_numero"`
	TransferenciaID   *uuid.UUID        `json:"transferencia_id"`
	Destinatario      *NotaDestinatario `json:"destinatario"`
	DestinatarioPapel string            `json:"destinatario_papel,omitempty" required:"false" readOnly:"true" enum:"cliente,fornecedor,transportadora" doc:"Cadastro do destinatário (destinatario.pessoa_id): em qual lista ele está; ausente sem cadastro ou com o cadastro excluído"`
	Retirada          *NotaLocal        `json:"retirada,omitempty" required:"false" doc:"Local de retirada (NT 2026.007); ausente = sem o grupo"`
	Entrega           *NotaLocal        `json:"entrega,omitempty" required:"false" doc:"Local de entrega (NT 2026.007); ausente = sem o grupo"`
	Exportacao        *NotaExportacao   `json:"exportacao,omitempty" required:"false" doc:"Local de embarque (grupo exporta); ausente = sem o grupo"`
	Transporte        NotaTransporte    `json:"transporte"`
	Pagamentos        []NotaPagamento   `json:"pagamentos"`
	NFeReferenciadas  []string          `json:"nfe_referenciadas"`
	InfoComplementar  string            `json:"info_complementar"`
	InfoFisco         string            `json:"info_fisco"`

	RetencoesFederais  *fiscal.RetencoesFederaisNFe `json:"retencoes_federais,omitempty" required:"false" doc:"Tributos federais retidos; ausente = sem o grupo"`
	Itens              []NotaItem                   `json:"itens"`
	ExigeAtividadeSN   bool                         `json:"exige_atividade_sn,omitempty" required:"false" readOnly:"true" doc:"A loja informa o cAtivSN por item nesta data de emissão (NT 2026.005): a tela mostra a atividade do Simples em cada item"`
	Totais             NotaTotais                   `json:"totais"`
	Chave              string                       `json:"chave"`
	Protocolo          string                       `json:"protocolo"`
	Motivo             string                       `json:"motivo"`
	AutorizadaEm       *time.Time                   `json:"autorizada_em"`
	Token              string                       `json:"token"`
	Link               string                       `json:"link" doc:"Endereço público do DANFE (abre sem login)"`
	Simulado           bool                         `json:"simulado" doc:"Emitida pelo emissor simulado: sem valor fiscal"`
	CStat              *int                         `json:"cstat" doc:"Último código de retorno da SEFAZ"`
	ComAlerta          bool                         `json:"com_alerta" doc:"Autorizada com alerta da SEFAZ (cStat 120, NT 2026.002): a nota vale como autorizada; os avisos estão em alertas_sefaz"`
	Rejeicao           *RejeicaoSefaz               `json:"rejeicao,omitempty" required:"false" readOnly:"true" doc:"Nota rejeitada: explicação do cStat (causa, como corrigir, se vale tentar novamente, fonte oficial), quando o código está no catálogo. A mensagem original da SEFAZ continua em motivo"`
	AlertasSefaz       []string                     `json:"alertas_sefaz" doc:"Avisos (xMsg, até 5) da autorização com alerta (cStat 120); vazio nas demais notas"`
	EmissaoIncerta     bool                         `json:"emissao_incerta" doc:"O envio não teve resposta confirmada: a próxima emissão consulta a SEFAZ antes de reenviar"`
	Divergencia        *DivergenciaChave            `json:"divergencia,omitempty" required:"false" doc:"A SEFAZ tem esta numeração com OUTRA chave: a nota espera a conciliação (ação Conciliar)"`
	Transmitindo       bool                         `json:"transmitindo" doc:"Há um envio à SEFAZ em andamento"`
	CanceladaEm        *time.Time                   `json:"cancelada_em"`
	PrazoCancelar      *time.Time                   `json:"prazo_cancelamento" doc:"Prazo do cancelamento normal da nota autorizada"`
	Cancelavel         bool                         `json:"cancelavel"`
	PrazoRegularizacao *time.Time                   `json:"prazo_regularizacao,omitempty" required:"false" doc:"Passado o prazo de cancelamento, até quando a nota de regularização do estoque pode ser emitida (Bahia: 60 dias, RICMS-BA, art. 92, § 1º)"`
	Regularizavel      bool                         `json:"regularizavel" doc:"É possível gerar a nota de regularização (cancelamento fora do prazo e prazo de regularização aberto)"`
	Corrigivel         bool                         `json:"corrigivel" doc:"Aceita carta de correção (NF-e autorizada, até 20 cartas)"`
	Avisos             []string                     `json:"avisos" doc:"O que ainda precisa de atenção antes da emissão (não impede salvar o rascunho)"`
	Informativos       []string                     `json:"informativos" doc:"Avisos que não impedem a emissão: apenas explicam o que a nota terá ou não (ex.: local de entrega igual ao destinatário)"`
	CriadoPor          string                       `json:"criado_por"`
	CriadoEm           time.Time                    `json:"criado_em"`
	AtualizadoEm       time.Time                    `json:"atualizado_em"`

	VerificacaoXML *sefaz.VerificacaoXML `json:"verificacao_xml,omitempty" doc:"Resultado da verificação da assinatura do XML recebido"`

	origensDFe map[string]fiscal.OrigemDFe
	semAjuste  *NotaTotais // totais sem o «Ajustar total» pedido, para a auditoria

	PrazoSubstituicao *time.Time `json:"prazo_cancelamento_substituicao,omitempty" required:"false" doc:"Prazo do cancelamento por substituição da NFC-e emitida em modo normal"`
}

// ---------- Montagem e cálculo ----------

// meiosValidos são os tPag aceitos (NT 2025.001 v1.03): 90 sem pagamento e 91 pagamento posterior (venda a prazo; ambos com vPag zero).
var meiosValidos = []string{"01", "02", "03", "04", "05", "10", "11", "12", "13", "14", "15", "16", "17", "18", "19", "90", "91", "99"}

func meioDaForma(tipo string) string {
	switch tipo {
	case "dinheiro":
		return "01"
	case "cheque":
		return "02"
	case "cartao_credito":
		return "03"
	case "cartao_debito":
		return "04"
	case "boleto":
		return "15"
	case "pix":
		return "17"
	case "transferencia":
		return "18"
	case "vale":
		return "12"
	}
	return "99"
}

// unitarioParaQuantidadeFiscal mantém o total do item quando a quantidade da venda tem mais de 4 casas, o limite
// de qCom: o vProd continua sendo round(quantidade × valor, 2) e o vUnCom passa a ser vProd ÷ qCom (até 10 casas),
// para que qCom × vUnCom confira com o vProd (rejeição 629) e a nota feche com a venda.
func unitarioParaQuantidadeFiscal(bruta, qtd, vu decimal.Decimal) decimal.Decimal {
	if bruta.Equal(qtd) || !qtd.IsPositive() || !vu.IsPositive() {
		return vu
	}
	return bruta.Mul(vu).Round(2).Div(qtd).Round(10)
}

func precisaoCampo(f apperr.Fields, campo string, d decimal.Decimal, escala, inteiros int32) decimal.Decimal {
	d = d.Round(escala)
	if d.Abs().GreaterThanOrEqual(decimal.New(1, inteiros)) {
		f.Add(campo, "Valor acima do limite permitido.")
	}
	return d
}

type tabelaGrupos struct {
	porID   map[uuid.UUID]GrupoTributacao
	porNome map[string]uuid.UUID
}

func carregarGrupos(ctx context.Context, tx pgx.Tx) (tabelaGrupos, error) {
	t := tabelaGrupos{porID: map[uuid.UUID]GrupoTributacao{}, porNome: map[string]uuid.UUID{}}
	rows, err := tx.Query(ctx, `SELECT g.id, g.nome, g.regras FROM fiscal_grupos g WHERE NOT g.somente_homologacao OR $1`, ctx.Value(contextoHomologacao{}) == true)
	if err != nil {
		return t, err
	}
	defer rows.Close()
	for rows.Next() {
		var g GrupoTributacao
		var raw []byte
		if err := rows.Scan(&g.ID, &g.Nome, &raw); err != nil {
			return t, err
		}
		if err := json.Unmarshal(raw, &g.Regras); err != nil {
			return t, err
		}
		t.porID[g.ID] = g
		t.porNome[strings.ToLower(g.Nome)] = g.ID
	}
	return t, rows.Err()
}

type itemCadastro struct {
	nome, codigo, ean, ncm, cest, unidade string
	origem                                *int
	tipo                                  string
	regras                                []itens.RegraFiscal
	preco                                 *decimal.Decimal
	pesoBruto, pesoLiquido                decimal.Decimal
}

func lerItemCadastro(ctx context.Context, tx pgx.Tx, id, loja uuid.UUID) (itemCadastro, error) {
	var it itemCadastro
	var raw []byte
	var origem *int16
	var pb, pl, preco *decimal.Decimal
	propria, err := itens.TabelaPropriaTx(ctx, tx, loja)
	if err != nil {
		return it, err
	}
	valor, args := itens.PrecoNaLojaSQL(propria, "i.id", `(SELECT p.valor FROM item_precos p JOIN tabelas_preco t ON t.id = p.tabela_id WHERE p.item_id = i.id AND t.ativo ORDER BY t.padrao DESC, t.nome LIMIT 1)`, []any{id})
	err = tx.QueryRow(ctx, `SELECT i.nome, i.codigo, coalesce(i.codigo_barras,''), coalesce(i.ncm,''), coalesce(i.cest,''), i.origem, coalesce(u.sigla,'UN'), i.tipo, `+itens.RegrasFiscaisEfetivasSQL("i")+`,
			i.peso_bruto, i.peso_liquido,
			`+valor+`
		FROM itens i LEFT JOIN unidades u ON u.id = i.unidade_id WHERE i.id = $1 AND i.deleted_at IS NULL`, args...).Scan(
		&it.nome, &it.codigo, &it.ean, &it.ncm, &it.cest, &origem, &it.unidade, &it.tipo, &raw, &pb, &pl, &preco)
	if err != nil {
		return it, err
	}
	if origem != nil {
		o := int(*origem)
		it.origem = &o
	}
	if err := db.DecodificarJSON(raw, &it.regras, "itens.regras_fiscais"); err != nil {
		return it, err
	}
	it.preco = preco
	if pb != nil {
		it.pesoBruto = *pb
	}
	if pl != nil {
		it.pesoLiquido = *pl
	}
	return it, nil
}

func destinoPorUF(lojaUF string, d *NotaDestinatario) int {
	if d == nil || d.UF == "" {
		return 1
	}
	if d.UF == "EX" {
		return 3
	}
	if d.UF != lojaUF && lojaUF != "" {
		return 2
	}
	return 1
}

func (s *Service) resolverDestinatario(ctx context.Context, tx pgx.Tx, d *NotaDestinatario, modelo int, f apperr.Fields) (*NotaDestinatario, error) {
	if d == nil {
		if modelo == NFe {
			f.Add("destinatario", "Informe o destinatário da nota.")
		}
		return nil, nil
	}
	out := *d
	if out.PessoaID != nil {
		if err := cadastros.RecusarMesclado(ctx, tx, "destinatario.pessoa_id", out.PessoaID); err != nil {
			return nil, err
		}
		if err := confere(ctx, tx, f, "destinatario.pessoa_id", "pessoas", *out.PessoaID); err != nil {
			return nil, err
		}
		pes, achou, err := cadastro.CompletarPelaPessoa(ctx, tx, *out.PessoaID, cadastro.Parte{
			Nome: &out.Nome, Documento: &out.Documento, IM: &out.IM, Email: &out.Email, Telefone: &out.Telefone,
			CEP: &out.CEP, Logradouro: &out.Logradouro, Numero: &out.Numero, Complemento: &out.Complemento, Bairro: &out.Bairro,
			Cidade: &out.Cidade, UF: &out.UF, CodigoMunicipio: &out.CodigoMunicipio,
		})
		if err != nil {
			return nil, err
		}
		if achou { // os campos só da NF-e ficam aqui, em cima do que o cadastro devolveu
			out.OrgaoPublico = out.OrgaoPublico || pes.OrgaoPublico
			cadastro.PreencherVazio(&out.IE, pes.IE)
			cadastro.PreencherVazio(&out.Suframa, pes.Suframa)
			cadastro.PreencherVazio(&out.Pais, pes.Pais)
			if out.IndicadorIE == 0 && pes.TipoContribuinte != nil {
				out.IndicadorIE = int(*pes.TipoContribuinte)
			}
		}
	}
	out.Documento = br.Doc(out.Documento)
	out.Nome = strings.TrimSpace(out.Nome)
	out.UF = strings.ToUpper(strings.TrimSpace(out.UF))
	out.CEP, out.CodigoMunicipio = br.Digits(out.CEP), br.Digits(out.CodigoMunicipio)
	if out.CodigoMunicipio == "" {
		// Sem código no cadastro nem na nota: acha pelo nome da cidade e pela UF (IBGE-01).
		out.CodigoMunicipio = ibge.Preencher(out.UF, out.Cidade)
	}
	out.IE = strings.ToUpper(strings.TrimSpace(out.IE))
	if out.Pais == "" {
		out.Pais = "Brasil"
	}
	switch len(out.Documento) {
	case 11:
		out.TipoDocumento = "CPF"
		if !br.ValidCPF(out.Documento) {
			f.Add("destinatario.documento", "CPF inválido.")
		}
	case 14:
		out.TipoDocumento = "CNPJ"
		if !br.ValidCNPJ(out.Documento) {
			f.Add("destinatario.documento", "CNPJ inválido.")
		}
	case 0:
		out.TipoDocumento = ""
		if modelo == NFe && out.UF != "EX" {
			f.Add("destinatario.documento", "Informe o CPF ou CNPJ do destinatário.")
		}
	default:
		out.TipoDocumento = "EX"
		if modelo == NFe && out.UF != "EX" {
			f.Add("destinatario.documento", "O documento deve ser um CPF (11 números) ou CNPJ (14 números).")
		}
	}
	if out.UF != "" && out.UF != "EX" && !br.UFValida(out.UF) {
		f.Add("destinatario.uf", "Estado inválido.")
	}
	if modelo == NFe && out.Nome == "" {
		f.Add("destinatario.nome", "Informe a razão social ou o nome do destinatário.")
	}
	if out.CodigoMunicipio != "" && len(out.CodigoMunicipio) != 7 {
		f.Add("destinatario.codigo_municipio", "O código IBGE do município tem 7 números.")
	}
	if out.IndicadorIE == 0 {
		switch {
		case out.IE != "" && out.IE != "ISENTO":
			out.IndicadorIE = 1
		case out.IE == "ISENTO":
			out.IndicadorIE = 2
		default:
			out.IndicadorIE = 9
		}
	}
	if modelo == NFCe && !out.OrgaoPublico && out.Documento == "" && out.Nome == "" && out.Logradouro == "" {
		return nil, nil // consumidor não identificado
	}
	return &out, nil
}

// montar valida a entrada, aplica a natureza e calcula os impostos. Não grava nada.
func (s *Service) montar(ctx context.Context, tx pgx.Tx, modelo int, loja uuid.UUID, in NotaInput, f apperr.Fields) (NotaFiscal, FiscalConfig, error) {
	if !texto.CabeLista(f, "pagamentos", len(in.Pagamentos), texto.MaxPagamentosNota, "A lista de pagamentos") ||
		!texto.CabeLista(f, "nfe_referenciadas", len(in.NFeReferenciadas), texto.MaxNFeReferenciadas, "A lista de notas referenciadas") {
		return NotaFiscal{}, FiscalConfig{}, f.Err()
	}
	var semAjuste *NotaTotais
	if in.AjusteTotal != nil {
		var err error
		if in, semAjuste, err = s.ratearAjusteTotal(ctx, tx, modelo, loja, in, f); err != nil {
			return NotaFiscal{}, FiscalConfig{}, err
		}
	}
	n := NotaFiscal{LojaID: loja, Modelo: modelo, Origem: "manual", Status: "rascunho", Editavel: true, FormaEmissao: 1, Itens: []NotaItem{}, Pagamentos: []NotaPagamento{}, AlertasSefaz: []string{},
		NFeReferenciadas: []string{}, Avisos: []string{}}
	n.semAjuste = semAjuste
	cfg, err := lerConfig(ctx, tx, loja, false)
	if err != nil {
		return n, cfg, err
	}
	n.LojaNome = cfg.LojaNome
	if modelo == NFCe {
		n.Serie, n.Ambiente = cfg.NFCe.Serie, cfg.NFCe.Ambiente
	} else {
		n.Serie, n.Ambiente = cfg.NFe.Serie, cfg.NFe.Ambiente
	}

	// Natureza
	if in.NaturezaID == uuid.Nil {
		f.Add("natureza_id", "Escolha a natureza da operação.")
		return n, cfg, nil
	}
	nat, err := obterNatureza(ctx, tx, in.NaturezaID)
	if err != nil {
		if e, ok := apperr.As(err); ok && e.Kind == apperr.KindNotFound {
			f.Add("natureza_id", "Natureza de operação não encontrada.")
			return n, cfg, nil
		}
		return n, cfg, err
	}
	if nat.SomenteHomologacao && (ctx.Value(contextoHomologacao{}) != true || n.Ambiente != 2) {
		f.Add("natureza_id", "Esta natureza é exclusiva do roteiro de homologação.")
	}
	if !slices.Contains(nat.Lojas, loja) {
		f.Add("natureza_id", "Esta natureza não está disponível nesta loja.")
	}
	n.NaturezaID, n.NaturezaNome = &nat.ID, nat.Nome
	n.TipoOperacao = 1
	if nat.Tipo == "entrada" {
		n.TipoOperacao = 0
	}
	n.Finalidade, n.ConsumidorFinal, n.Presenca = nat.Finalidade, nat.ConsumidorFinal, nat.Atendimento
	if in.TipoOperacao != nil {
		n.TipoOperacao = *in.TipoOperacao
	}
	if in.Finalidade != nil {
		n.Finalidade = *in.Finalidade
	}
	if in.ConsumidorFinal != nil {
		n.ConsumidorFinal = *in.ConsumidorFinal
	}
	if in.Presenca != nil {
		n.Presenca = *in.Presenca
	}
	agora := s.agoraDaEmissao().In(brt)
	n.Emissao = num.DataHora(f, "emissao", in.Emissao, agora)
	if in.DataSaida != "" {
		t := num.DataHora(f, "data_saida", in.DataSaida, agora)
		n.DataSaida = &t
	}
	if modelo == NFCe {
		n.ConsumidorFinal = true
		if n.Presenca == 0 {
			n.Presenca = 1
		}
	}

	if err := s.aplicarIntermediador(ctx, tx, f, &n, in); err != nil {
		return n, cfg, err
	}

	// Destinatário e destino
	// A NFC-e pode ter saído sem identificar o consumidor. O rascunho de devolução
	// fica pendente de destinatário até o preenchimento no formulário fiscal.
	if in.Destinatario != nil || in.devolucaoVendaID == nil {
		if n.Destinatario, err = s.resolverDestinatario(ctx, tx, in.Destinatario, modelo, f); err != nil {
			return n, cfg, err
		}
	}
	n.Retirada = normalizarLocal(f, "retirada", in.Retirada, modelo)
	n.Entrega = normalizarLocal(f, "entrega", in.Entrega, modelo)
	n.DevolucaoVendaID = in.devolucaoVendaID
	n.Destino = destinoPorUF(cfg.UF, n.Destinatario)
	if in.Destino != nil && modelo == NFe {
		n.Destino = *in.Destino
	}
	if modelo == NFCe {
		n.Destino = 1
	}
	if n.Exportacao, err = normalizarExportacao(ctx, tx, f, in.Exportacao, modelo, n.TipoOperacao, n.Destino); err != nil {
		return n, cfg, err
	}

	// Itens
	if len(in.Itens) == 0 {
		f.Add("itens", "Informe ao menos um produto.")
	}
	grupos, err := carregarGrupos(ctx, tx)
	if err != nil {
		return n, cfg, err
	}
	ufDestino := cfg.UF
	if n.Destinatario != nil && n.Destinatario.UF != "" {
		ufDestino = n.Destinatario.UF
	}
	linhas := make([]LinhaTotais, 0, len(in.Itens))
	var pesoB, pesoL decimal.Decimal
	for i, ii := range in.Itens {
		pre := fmt.Sprintf("itens[%d].", i)
		it := NotaItem{Ordem: i + 1, ItemID: ii.ItemID, Codigo: strings.TrimSpace(ii.Codigo), EAN: strings.TrimSpace(ii.EAN), Descricao: strings.TrimSpace(ii.Descricao),
			NCM: br.Digits(ii.NCM), CEST: br.Digits(ii.CEST), CFOP: br.Digits(ii.CFOP), Unidade: strings.ToUpper(strings.TrimSpace(ii.Unidade))}
		if ii.DFeReferenciado != nil {
			ref := *ii.DFeReferenciado
			ref.ChaveAcesso = br.Doc(ref.ChaveAcesso)
			if err := ref.ValidarChave(); err != nil {
				f.Add(pre+"dfe_referenciado.chave_acesso", err.Error()+".")
			}
			if ref.NItem < 0 || ref.NItem > 990 {
				f.Add(pre+"dfe_referenciado.n_item", "Informe um número de item entre 1 e 990.")
			}
			it.DFeReferenciado = &ref
		}
		var cad *itemCadastro
		if ii.ItemID != nil {
			if err := confere(ctx, tx, f, pre+"item_id", "itens", *ii.ItemID); err != nil {
				return n, cfg, err
			}
			c, err := lerItemCadastro(ctx, tx, *ii.ItemID, n.LojaID)
			if err == nil {
				cad = &c
				if c.tipo == "servico" {
					f.Add(pre+"item_id", "«"+c.nome+"» é um serviço: sai em NFS-e, não em "+nomeModelo(modelo)+".")
				}
				if it.Descricao == "" {
					it.Descricao = c.nome
				}
				if it.Codigo == "" {
					it.Codigo = c.codigo
				}
				if it.EAN == "" {
					it.EAN = c.ean
				}
				if it.NCM == "" {
					it.NCM = c.ncm
				}
				if it.CEST == "" {
					it.CEST = c.cest
				}
				if it.Unidade == "" {
					it.Unidade = strings.ToUpper(c.unidade)
				}
			} else if err != pgx.ErrNoRows {
				return n, cfg, err
			}
		}
		if it.Unidade == "" {
			it.Unidade = "UN"
		}
		if it.Descricao == "" {
			f.Add(pre+"descricao", "Informe a descrição do produto.")
		}
		if it.NCM != "" && len(it.NCM) != 8 {
			f.Add(pre+"ncm", "O NCM tem 8 números.")
		}
		if it.CEST != "" && len(it.CEST) != 7 {
			f.Add(pre+"cest", "O CEST tem 7 números.")
		}
		if it.CFOP != "" && !reCFOP.MatchString(it.CFOP) {
			f.Add(pre+"cfop", "O CFOP tem 4 números.")
		}
		qtdBruta := num.DecCampo(f, pre+"quantidade", ii.Quantidade, false)
		qtd := precisaoCampo(f, pre+"quantidade", qtdBruta, 4, 10)
		if !qtd.IsPositive() {
			f.Add(pre+"quantidade", "A quantidade deve ser maior que zero.")
		}
		var vu decimal.Decimal
		if strings.TrimSpace(ii.ValorUnit) == "" && cad != nil && cad.preco != nil {
			vu = *cad.preco
		} else {
			vu = num.DecCampo(f, pre+"valor_unit", ii.ValorUnit, false)
		}
		desc, frete, seg, outras := num.DecCampo(f, pre+"desconto", ii.Desconto, false), num.DecCampo(f, pre+"frete", ii.Frete, false), num.DecCampo(f, pre+"seguro", ii.Seguro, false), num.DecCampo(f, pre+"outras", ii.Outras, false)
		// Mesma precisão das colunas: o cálculo e os totais usam os valores que serão gravados.
		if ii.subtotalDevolucao == nil {
			vu = unitarioParaQuantidadeFiscal(qtdBruta, qtd, vu)
		}
		vu = precisaoCampo(f, pre+"valor_unit", vu, 10, 10)
		desc = precisaoCampo(f, pre+"desconto", desc, 2, 12)
		frete = precisaoCampo(f, pre+"frete", frete, 2, 12)
		seg = precisaoCampo(f, pre+"seguro", seg, 2, 12)
		outras = precisaoCampo(f, pre+"outras", outras, 2, 12)
		produtos := qtd.Mul(vu)
		if ii.subtotalDevolucao != nil {
			produtos = *ii.subtotalDevolucao
		}
		sub := precisaoCampo(f, pre+"subtotal", produtos, 2, 12)
		if desc.GreaterThan(sub.Add(frete).Add(seg).Add(outras)) {
			f.Add(pre+"desconto", "O desconto excede o valor do item.")
		}

		// Grupo: o do item (troca manual), o do cadastro do produto ou do grupo de produtos dele (por natureza) ou o da natureza.
		var grupo GrupoTributacao
		achou := false
		if ii.GrupoID != nil {
			if err := confere(ctx, tx, f, pre+"grupo_id", "grupos", *ii.GrupoID); err != nil {
				return n, cfg, err
			}
			grupo, achou = grupos.porID[*ii.GrupoID]
			if !achou {
				f.Add(pre+"grupo_id", "Grupo indisponível para emissão normal.")
			}
		}
		cfopInterno, cfopInter := nat.CFOPInterno, nat.CFOPInterestadual
		if cad != nil {
			escolhida := itens.RegraDaNatureza(cad.regras, nat.Nome)
			if escolhida != nil {
				if !achou {
					if gid, ok := grupos.porNome[strings.ToLower(strings.TrimSpace(escolhida.GrupoTributacao))]; ok {
						grupo, achou = grupos.porID[gid], true
					}
				}
				cfopInterno = itens.CFOPDaRegra(*escolhida, escolhida.CFOPInterno, cfopInterno)
				cfopInter = itens.CFOPDaRegra(*escolhida, escolhida.CFOPInterestadual, cfopInter)
			}
		}
		if !achou {
			grupo, achou = grupos.porID[nat.GrupoID]
		}
		if it.CFOP == "" {
			if n.Destino == 1 {
				it.CFOP = cfopInterno
			} else {
				it.CFOP = cfopInter
			}
		}
		it.AtividadeSN = strings.TrimSpace(ii.AtividadeSN)
		if it.AtividadeSN != "" && !fiscal.AtividadeSNValida(it.AtividadeSN) {
			f.Add(pre+"atividade_sn", "Escolha 01, 02, 03, 04 ou 90, ou deixe vazio para a atividade automática.")
			it.AtividadeSN = ""
		}
		if a := atividadeDaOrigem(ii.impostosDevolucao, cfg); a != "" {
			it.AtividadeSN = a
		}
		it.AtividadeSNNota, it.AtividadeSNSugerida = atividadeSNItem(cfg, n.Emissao, n.Finalidade, n.TipoOperacao, it.CFOP, it.AtividadeSN)
		var imp ImpostosItem
		it.Origem = 0
		var origemItem *int
		if ii.Origem != nil {
			origemItem = ii.Origem
		} else if cad != nil {
			origemItem = cad.origem
		}
		if achou {
			it.GrupoNome = grupo.Nome
			gid := grupo.ID
			it.GrupoID = &gid
			regra, ok := EscolherRegra(grupo.Regras, ufDestino, cfg.CRT)
			if !ok {
				aviso := "O grupo «" + grupo.Nome + "» não tem regras."
				if len(grupo.Regras) > 0 {
					aviso = "O grupo «" + grupo.Nome + "» não tem regra para a UF de destino no regime de ICMS da loja. Cadastre uma regra geral para esse regime."
				}
				imp = ImpostosItem{Avisos: []string{aviso}}
			} else {
				// X-57 (c): produto comprado com ICMS-ST retido sai com CST 60 (CSOSN 500 no Simples) e os valores da compra.
				retencao, avisoSTRetida := ii.RetencaoST, ""
				naoContribuinteFinal := n.Destino == 2 && n.ConsumidorFinal && n.Destinatario != nil && n.Destinatario.IndicadorIE == 9
				if ii.ItemID != nil && ii.impostosDevolucao == nil && n.TipoOperacao == 1 && n.Finalidade == 1 && cfg.CRT >= 1 && cfg.CRT <= 3 {
					novaSit, trocavel := situacaoRevendaSTRetida(cfg.CRT, regra.ICMS.Situacao)
					// A troca vale só na revenda (CFOP 5102 ou 6102): nunca em transferência, bonificação, remessa ou devolução.
					trocavel = trocavel && cfopRevendaSubstituivel(it.CFOP)
					jaRetida := regra.ICMS.Situacao == "60" || regra.ICMS.Situacao == "500"
					if consultar := trocavel || (jaRetida && retencao == nil && !naoContribuinteFinal); consultar {
						u, err := retencaoDaUltimaCompra(ctx, tx, *ii.ItemID)
						if err != nil {
							return n, cfg, err
						}
						switch {
						case u == nil:
						case trocavel && regra.ICMS.STRetidaManual:
							avisoSTRetida = avisoSTRetidaTributadaDeNovo
						case trocavel && naoContribuinteFinal:
							avisoSTRetida = avisoSTRetidaConsumidorFinal
						default:
							if retencao == nil {
								retencao = u.paraRetencao(qtd)
							}
							if trocavel {
								regra.ICMS.Situacao = novaSit
								// CFOP do substituído (Convênio s/nº, de 15/12/1970, na redação do Ajuste SINIEF 07/01): 5102 → 5405 (interna),
								// 6102 → 6404 (interestadual).
								it.CFOP = cfopSTSubstituido(it.CFOP)
								it.AtividadeSNNota, it.AtividadeSNSugerida = atividadeSNItem(cfg, n.Emissao, n.Finalidade, n.TipoOperacao, it.CFOP, it.AtividadeSN)
							}
						}
					}
				}
				if ii.RetencaoST != nil {
					for nome, valor := range map[string]string{"base": ii.RetencaoST.Base, "aliquota": ii.RetencaoST.Aliquota, "valor": ii.RetencaoST.Valor, "substituto": ii.RetencaoST.Substituto} {
						v := num.DecCampo(f, pre+"retencao_st."+nome, valor, false)
						if nome == "aliquota" && v.GreaterThan(decimal.NewFromInt(100)) {
							f.Add(pre+"retencao_st.aliquota", "Use percentual entre 0 e 100.")
						}
					}
				}
				imp = CalcularItem(EntradaCalculo{RetencaoST: retencao, Interestadual: n.Destino == 2, ConsumidorFinal: n.ConsumidorFinal, NaoContribuinte: n.Destinatario != nil && n.Destinatario.IndicadorIE == 9, UFOrigem: cfg.UF, UFDestino: ufDestino, CRT: cfg.CRT, Regra: regra, Quantidade: qtd, ValorUnit: vu, Desconto: desc, Frete: frete, Seguro: seg, Outras: outras, NCM: it.NCM, Descricao: it.Descricao,
					OrigemItem: origemItem, ICMSForaBasePISCOFINS: cfg.NFe.ICMSForaBasePISCOFINS, Emissao: n.Emissao.In(fusoUF(cfg.UF))})
				if avisoSTRetida != "" {
					imp.Avisos = append(imp.Avisos, avisoSTRetida)
				}
				it.Origem = imp.ICMS.Origem
				mun := 0
				if n.Destinatario != nil && n.Destinatario.CodigoMunicipio != "" {
					mun, _ = strconv.Atoi(n.Destinatario.CodigoMunicipio)
				} else {
					mun, _ = strconv.Atoi(cfg.CodigoMunicipio)
				}
				s.aplicarRTC(ctx, entradaRTC{Modo: cfg.IBSCBSModo, ContribuinteIS: cfg.ContribuinteIS != nil && *cfg.ContribuinteIS, UF: ufDestino, Municipio: mun, Modelo: modelo, CRT: cfg.CRT, Presenca: n.Presenca, EnderecoDest: destinatarioTemEndereco(n.Destinatario, modelo), Data: dataRTC(cfg, n.Emissao), Regra: regra, NCM: it.NCM,
					Quantidade: qtd, Produtos: sub, Frete: frete, Seguro: seg, Outras: outras, Desconto: desc, SNPIBS: cfg.IBSCBSSNPIBS, SNPCBS: cfg.IBSCBSSNPCBS, Numero: i + 1,
					EmiteSimples: emiteSimplesRTC(cfg, n.Emissao), AtividadeSN: it.AtividadeSNNota}, &imp)
			}
		} else {
			imp = ImpostosItem{Avisos: []string{"Sem grupo de tributação: impostos não calculados."}}
		}
		if ii.atualizarCFOPDevolucao {
			switch it.CFOP {
			case "1202", "2202", "1411", "2411":
				// O destinatário identificado depois pode mudar de UF: 1202↔2202 e 1411↔2411 acompanham o destino.
				prefixo := "1"
				if n.Destino == 2 {
					prefixo = "2"
				}
				it.CFOP = prefixo + it.CFOP[1:]
			}
		}
		if ii.devolucaoST {
			switch it.CFOP {
			case "1202", "2202", "5202", "6202":
				it.CFOP = it.CFOP[:1] + "411"
			}
		}
		if ii.impostosDevolucao != nil {
			proporcionais := *ii.impostosDevolucao
			if fiscal.PISCOFINSExtinto(n.Emissao.In(fusoUF(cfg.UF))) { // devolução em 2027 de venda de 2026: o crédito é de CBS (LC 214, art. 379)
				proporcionais.PIS, proporcionais.COFINS = pcVazio(""), pcVazio("")
			}
			emiteRTC := cfg.IBSCBSModo == modoEmitir && cfg.CRT == 3
			proporcionais.IBSCBS.Emite = emiteRTC && proporcionais.IBSCBS.Estado == string(ibscbs.Calculado)
			// Simples (NT 2026.005 §2.4): o IBSCBS da devolução espelha o da nota de origem; sem gTribSN na origem, a devolução sai sem o grupo.
			// Os problemas do cálculo novo do item não valem aqui (o grupo não é recalculado).
			if emiteSimplesRTC(cfg, n.Emissao) && espelharIBSCBSSimples(&proporcionais.IBSCBS, n.Emissao, cfg.CRT == 2) && !slices.Contains(proporcionais.Avisos, msgDevolucaoSemTribSN) {
				proporcionais.Avisos = append(proporcionais.Avisos, msgDevolucaoSemTribSN)
			}
			// Reavalie os bloqueios com a configuração vigente e preserve os valores da origem.
			var bloqueios []string
			for _, b := range proporcionais.BloqueiosEmissao {
				if !strings.HasPrefix(b, "IBS/CBS: ") {
					bloqueios = append(bloqueios, b)
				}
			}
			// Os valores vêm da origem: o cálculo pela regra da natureza de devolução não se aplica (X-51).
			bloqueios = append(bloqueios, s.bloqueiosRTCDevolucao(ctx, entradaRTC{Modo: cfg.IBSCBSModo, CRT: cfg.CRT, Presenca: n.Presenca,
				EnderecoDest: destinatarioTemEndereco(n.Destinatario, modelo), ContribuinteIS: cfg.ContribuinteIS != nil && *cfg.ContribuinteIS,
				NCM: it.NCM, Data: dataRTC(cfg, n.Emissao)})...)
			if emiteRTC && !proporcionais.IBSCBS.Emite {
				bloqueios = append(bloqueios, "IBS/CBS: Solicite ao contador que revise a devolução. A nota de origem não tem valores de IBS/CBS que possam ser devolvidos automaticamente.")
			}
			proporcionais.BloqueiosEmissao = bloqueios
			imp = proporcionais
		}
		if imp.Avisos == nil {
			imp.Avisos = []string{}
		}
		it.Impostos = imp
		if origemItem != nil {
			it.Origem = *origemItem
		}
		it.Quantidade, it.ValorUnit, it.Desconto, it.Frete, it.Seguro, it.Outras, it.Subtotal = qtd.String(), vu.String(), num.S2(desc), num.S2(frete), num.S2(seg), num.S2(outras), num.S2(sub)
		n.Itens = append(n.Itens, it)
		linhas = append(linhas, LinhaTotais{Produtos: sub, Frete: frete, Seguro: seg, Desconto: desc, Outras: outras, Impostos: imp})
		if cad != nil {
			pesoB, pesoL = pesoB.Add(cad.pesoBruto.Mul(qtd)), pesoL.Add(cad.pesoLiquido.Mul(qtd))
		}
	}
	if n.IndIntermed == nil {
		n.IndIntermed = indIntermedPadrao(n.Presenca, n.TipoOperacao, n.Finalidade, cfopsDosItens(n.Itens))
	}
	tot := SomarTotais(linhas)
	n.Totais = NotaTotais{Produtos: num.S2(tot.Produtos), Frete: num.S2(tot.Frete), Seguro: num.S2(tot.Seguro), Desconto: num.S2(tot.Desconto), Outras: num.S2(tot.Outras), BaseICMS: num.S2(tot.BaseICMS), ICMS: num.S2(tot.ICMS),
		BaseST: num.S2(tot.BaseST), ST: num.S2(tot.ST), IPI: num.S2(tot.IPI), PIS: num.S2(tot.PIS), COFINS: num.S2(tot.COFINS), Tributos: num.S2(tot.Tributos), Total: num.S2(tot.Total), IBSCBS: totaisIBSCBS(n.Itens)}
	n.ExigeAtividadeSN = exigeAtividadeSN(cfg, n.Emissao)
	for campo, valor := range map[string]decimal.Decimal{
		"produtos": tot.Produtos, "frete": tot.Frete, "seguro": tot.Seguro, "desconto": tot.Desconto,
		"outras": tot.Outras, "base_icms": tot.BaseICMS, "icms": tot.ICMS, "base_st": tot.BaseST,
		"st": tot.ST, "ipi": tot.IPI, "pis": tot.PIS, "cofins": tot.COFINS, "tributos": tot.Tributos, "total": tot.Total,
	} {
		precisaoCampo(f, "totais."+campo, valor, 2, 12)
	}

	// Transporte
	tr := NotaTransporte{Modalidade: 0}
	if modelo == NFCe {
		tr.Modalidade = 9
	}
	if in.Transporte != nil {
		tr = *in.Transporte
	}
	if tr.TransportadoraID != nil {
		if err := confere(ctx, tx, f, "transporte.transportadora_id", "transportadoras", *tr.TransportadoraID); err != nil {
			return n, cfg, err
		}
		var nome, doc, ie, cid, uf string
		err := tx.QueryRow(ctx, `SELECT coalesce(nullif(p.razao_social,''), p.nome), coalesce(p.documento,''), coalesce(p.ie,''),
				coalesce(e.cidade, ''), coalesce(e.uf, '')
			FROM pessoas p `+endereco.Lateral("e", "p.id", endereco.Cidade, endereco.UF)+` WHERE p.id = $1`, *tr.TransportadoraID).Scan(&nome, &doc, &ie, &cid, &uf)
		if err == nil {
			if tr.Nome == "" {
				tr.Nome = nome
			}
			if tr.Documento == "" {
				tr.Documento = doc
			}
			if tr.IE == "" {
				tr.IE = ie
			}
			if tr.Cidade == "" {
				tr.Cidade = cid
			}
			if tr.UF == "" {
				tr.UF = uf
			}
		}
	}
	tr.Documento = br.Doc(tr.Documento)
	if tr.Modalidade == 9 {
		tr.TransportadoraID, tr.Documento, tr.Nome, tr.IE, tr.Endereco, tr.Cidade, tr.UF = nil, "", "", "", "", "", ""
		tr.Veiculo, tr.Reboques, tr.RetencaoICMS = nil, nil, nil
		tr.Volume = NotaVolume{} // «sem ocorrência de transporte»: a tela esconde os volumes
	}
	tr.Volume = arrumarVolume(tr.Volume, func(campo, msg string) { f.Add("transporte.volume."+campo, msg) })
	if tr.Modalidade != 9 {
		tr.Volume.pesosDosItens(pesoL, pesoB)
	}
	ligado := false
	if temExtras(&tr, in.RetencoesFederais) {
		recursos, err := recursosNFe(ctx, tx)
		if err != nil {
			return n, cfg, err
		}
		ligado = recursos.TransporteRetencoes
	}
	n.RetencoesFederais = montarTransporteExtras(f, modelo, n.Destino, &tr, in.RetencoesFederais, ligado)
	n.Transporte = tr

	// Pagamentos
	for i, p := range in.Pagamentos {
		pre := fmt.Sprintf("pagamentos[%d].", i)
		if p.FormaID != nil {
			if err := confere(ctx, tx, f, pre+"forma_id", "formas", *p.FormaID); err != nil {
				return n, cfg, err
			}
			var nome, tipo string
			if err := tx.QueryRow(ctx, `SELECT nome, tipo FROM formas_pagamento WHERE id = $1`, *p.FormaID).Scan(&nome, &tipo); err == nil {
				p.FormaNome, p.Meio = nome, meioDaForma(tipo)
			}
		}
		if !slices.Contains(meiosValidos, p.Meio) {
			f.Add(pre+"meio", "Escolha a forma de pagamento.")
		}
		p.Valor = num.S2(num.DecCampo(f, pre+"valor", p.Valor, false))
		p.Troco = num.S2(num.DecCampo(f, pre+"troco", p.Troco, false))
		if p.Vencimento = strings.TrimSpace(p.Vencimento); p.Vencimento != "" {
			br.ParseData(f, pre+"vencimento", p.Vencimento)
		}
		n.Pagamentos = append(n.Pagamentos, p)
	}
	if err := conferirTransacoesDaNota(ctx, tx, f, loja, n.Pagamentos); err != nil {
		return n, cfg, err
	}

	// Notas referenciadas
	for i, k := range in.NFeReferenciadas {
		k = br.Doc(k)
		if len(k) != 44 {
			f.Add(fmt.Sprintf("nfe_referenciadas[%d]", i), "A chave de acesso tem 44 caracteres.")
			continue
		}
		n.NFeReferenciadas = append(n.NFeReferenciadas, k)
	}

	// Textos
	if in.InfoComplementar != nil {
		n.InfoComplementar = strings.TrimSpace(*in.InfoComplementar)
	} else {
		base := cfg.NFe.InfoComplementar
		if modelo == NFCe {
			base = cfg.NFCe.InfoComplementar
		}
		var partes []string
		for _, p := range []string{base, nat.InfoComplementar} {
			if strings.TrimSpace(p) != "" {
				partes = append(partes, strings.TrimSpace(p))
			}
		}
		n.InfoComplementar = strings.Join(partes, "\n")
	}
	n.InfoFisco = strings.TrimSpace(in.InfoFisco)
	n.Avisos = avisosNota(n, cfg)
	n.prepararEmissao()
	return n, cfg, nil
}

// informativosNota: o que a nota avisa sem impedir a emissão (diferente de avisosNota, que deixa a nota não emitível).
func informativosNota(n NotaFiscal) []string {
	info := []string{}
	// X-39b: entrega igual ao destinatário (mesmo documento e endereço) não gera o grupo; o motor o omite, e a nota avisa.
	if e, d := n.Entrega, n.Destinatario; e != nil && d != nil && n.Modelo == NFe &&
		e.paraLocalFiscal().IgualA(br.Doc(d.Documento), fiscal.Endereco{Logradouro: d.Logradouro, Numero: d.Numero, Bairro: d.Bairro, CodigoMunicipio: d.CodigoMunicipio, UF: d.UF}) {
		info = append(info, "O local de entrega é igual ao endereço do destinatário: o grupo de entrega não será gerado na NF-e.")
	}
	if complementarDe2026(n) {
		info = append(info, avisoComplementarDe2026)
	}
	for _, it := range n.Itens {
		for _, a := range it.Impostos.IBSCBS.Alertas {
			info = append(info, fmt.Sprintf("Item %d: %s", it.Ordem, a))
		}
	}
	return info
}

func (n *NotaFiscal) prepararEmissao() {
	n.BloqueiosEmissao = []string{}
	n.Informativos = []string{}
	if n.Status != "rascunho" && n.Status != "rejeitada" {
		n.Emitivel = false
		return
	}
	n.Informativos = informativosNota(*n)
	for _, it := range n.Itens {
		for _, b := range it.Impostos.BloqueiosEmissao {
			n.BloqueiosEmissao = append(n.BloqueiosEmissao, fmt.Sprintf("Item %d: %s", it.Ordem, b))
		}
		if it.Impostos.Parametros == nil {
			n.BloqueiosEmissao = append(n.BloqueiosEmissao, fmt.Sprintf("Item %d: recalcule o rascunho para registrar os parâmetros tributários antes de emitir.", it.Ordem))
		}
	}
	n.Emitivel = len(n.Avisos) == 0 && len(n.BloqueiosEmissao) == 0
}

// ValidarEmissao deve ser chamada pela X-05 antes de montar o documento do motor.
// O bloqueio é reavaliado a partir dos itens persistidos, sem confiar no bool da API.
func (n NotaFiscal) ValidarEmissao() error {
	n.prepararEmissao()
	if n.Status != "rascunho" && n.Status != "rejeitada" {
		return apperr.Conflict("Só um rascunho ou uma nota rejeitada pode ser emitido.")
	}
	if len(n.BloqueiosEmissao) > 0 {
		return apperr.InvalidMsg(strings.Join(n.BloqueiosEmissao, " "))
	}
	if !n.Emitivel {
		return apperr.InvalidMsg(strings.Join(n.Avisos, " "))
	}
	return nil
}

func avisosNota(n NotaFiscal, cfg FiscalConfig) []string {
	av := append([]string{}, avisosNFCeBA(n, cfg.UF)...)
	if n.DevolucaoVendaID != nil && n.Destinatario == nil {
		av = append(av, "Informe o CPF ou CNPJ e os dados do destinatário antes de emitir a devolução.")
	}
	if len(cfg.Pendencias) > 0 {
		av = append(av, "Dados fiscais da loja incompletos: "+strings.Join(cfg.Pendencias, ", ")+".")
	}
	if d := n.Destinatario; d != nil {
		// O município (cMun) é do grupo enderDest: só se cobra quando o XML o leva (na NFC-e só com CPF/CNPJ ele não vai).
		if destinatarioTemEndereco(d, n.Modelo) && d.UF != "EX" && len(d.CodigoMunicipio) != 7 {
			av = append(av, "Informe o código IBGE do município do destinatário (7 números): escolha a cidade na lista do cadastro do cliente ou da nota.")
		}
		if n.Modelo == NFe && (d.Logradouro == "" || d.Numero == "" || d.Bairro == "" || d.UF == "") {
			av = append(av, "Complete o endereço do destinatário (logradouro, número, bairro e estado).")
		}
	}
	// Entrega em domicílio sem enderDest: o mesmo critério que barra a emissão (fiscal.ValidarNota), avisado já no rascunho. Na Bahia o
	// aviso de avisosNFCeBA já cobre este caso.
	if n.Modelo == NFCe && n.Presenca == 4 && cfg.UF != "BA" && !destinatarioTemEndereco(n.Destinatario, n.Modelo) {
		av = append(av, "A NFC-e com entrega em domicílio exige o CPF ou CNPJ e o endereço do destinatário.")
	}
	for _, it := range n.Itens {
		if len(it.NCM) != 8 {
			av = append(av, fmt.Sprintf("Item %d: informe o NCM (8 números).", it.Ordem))
		}
		for _, a := range it.Impostos.Avisos {
			av = append(av, fmt.Sprintf("Item %d: %s", it.Ordem, a))
		}
	}
	if n.Modelo == NFCe {
		if len(n.Pagamentos) == 0 {
			av = append(av, "A NFC-e exige ao menos uma forma de pagamento.")
		} else {
			soma := decimal.Zero
			for _, p := range n.Pagamentos {
				soma = soma.Add(num.DecOuZero(p.Valor)).Sub(num.DecOuZero(p.Troco))
			}
			if !soma.Equal(num.DecOuZero(n.Totais.Total)) {
				av = append(av, msgSomaPagamentos(soma, n.Totais.Total))
			}
		}
	}
	return av
}

// ---------- Numeração ----------

// numeroConsumido diz se a numeração já foi tomada por outra chave na SEFAZ (a nota que desistiu dela, em Conciliar, ficou com outro número).
// Procura o evento conciliada_desistida pelo índice parcial audit_log_numero_consumido_idx (migration 0039) e confere que a nota
// é desta loja e modelo (a série pode ter mudado depois, por isso ela vem do evento).
// O ambiente vem do evento (X-52): um número consumido em homologação não trava a produção. Evento antigo, sem ambiente, vale
// para os dois (conservador).
func numeroConsumido(ctx context.Context, tx pgx.Tx, modelo int, loja uuid.UUID, serie, ambiente int, numero int64) (bool, error) {
	var consumido bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM notas_fiscais n JOIN audit_log a ON a.tenant_id = n.tenant_id AND a.entidade = 'nota_fiscal' AND a.entidade_id = n.id
		WHERE n.loja_id = $1 AND n.modelo = $2 AND a.acao IN ('conciliada_desistida', 'numero_em_uso_sefaz') AND a.dados->>'loja_id' = $1::text AND a.dados->>'modelo' = $2::int::text AND a.dados->>'serie' = $3::int::text AND a.dados->>'numero' = $4::bigint::text
			AND (a.dados->>'ambiente' IS NULL OR a.dados->>'ambiente' = $5::int::text))`,
		loja, modelo, serie, numero, ambiente).Scan(&consumido)
	return consumido, err
}

// numeroPara devolve o número informado (se estiver livre) ou o próximo da loja, e avança o contador.
func numeroPara(ctx context.Context, tx pgx.Tx, modelo int, loja uuid.UUID, serie, ambiente int, id uuid.UUID, informado *int64) (int64, error) {
	return numeracao.Escolher(ctx, informado, serie, numeracao.OperacoesNumero{
		Travar: func() error {
			// Serializa tanto números manuais quanto automáticos na loja.
			_, err := tx.Exec(ctx, `SELECT 1 FROM fiscal_lojas WHERE loja_id=$1 FOR UPDATE`, loja)
			return err
		},
		Livre: func(num int64) (bool, error) {
			var existe bool
			err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM notas_fiscais WHERE loja_id = $1 AND modelo = $2 AND serie = $3 AND numero = $4 AND deleted_at IS NULL AND id <> $5 AND ambiente=$6) OR EXISTS(SELECT 1 FROM fiscal_inutilizacoes WHERE loja_id=$1 AND modelo=$2 AND serie=$3 AND $4 BETWEEN numero_inicial AND numero_final AND ambiente=$6 AND status='homologada')`,
				loja, modelo, serie, num, id, ambiente).Scan(&existe)
			if err == nil && !existe {
				existe, err = numeroConsumido(ctx, tx, modelo, loja, serie, ambiente, num)
			}
			return !existe, err
		},
		Elevar:  func(num int64) error { return elevarUltimo(ctx, tx, loja, modelo, serie, ambiente, num) },
		Avancar: func() (int64, error) { return avancarUltimo(ctx, tx, loja, modelo, serie, ambiente) },
	})
}

// ---------- Gravação e leitura ----------

func (s *Service) gravarItens(ctx context.Context, tx pgx.Tx, id uuid.UUID, itens []NotaItem) error {
	if _, err := tx.Exec(ctx, `DELETE FROM nota_itens WHERE nota_id = $1`, id); err != nil {
		return err
	}
	for _, it := range itens {
		raw, _ := json.Marshal(it.Impostos)
		if _, err := tx.Exec(ctx, `INSERT INTO nota_itens (tenant_id, nota_id, ordem, item_id, codigo, ean, descricao, ncm, cest, cfop, unidade, quantidade, valor_unit, desconto, frete, seguro, outras,
				subtotal, origem, grupo_nome, tributos, grupo_id, dfe_referenciado, atividade_sn) VALUES (app_tenant(), $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,NULLIF($23,''))`,
			id, it.Ordem, it.ItemID, it.Codigo, it.EAN, it.Descricao, it.NCM, it.CEST, it.CFOP, it.Unidade, num.DecOuZero(it.Quantidade), num.DecOuZero(it.ValorUnit), num.DecOuZero(it.Desconto), num.DecOuZero(it.Frete), num.DecOuZero(it.Seguro),
			num.DecOuZero(it.Outras), num.DecOuZero(it.Subtotal), it.Origem, it.GrupoNome, raw, it.GrupoID, it.DFeReferenciado, it.AtividadeSN); err != nil {
			return err
		}
	}
	return nil
}

func buscaNota(n NotaFiscal) string {
	partes := []string{fmt.Sprint(n.Numero), n.NaturezaNome}
	if n.Destinatario != nil {
		partes = append(partes, n.Destinatario.Nome, n.Destinatario.Documento)
	}
	return br.Normalize(strings.Join(partes, " "))
}

func (s *Service) inserirNota(ctx context.Context, tx pgx.Tx, n NotaFiscal) error {
	dest, _ := json.Marshal(n.Destinatario)
	if n.Destinatario == nil {
		dest = nil
	}
	tr, _ := json.Marshal(n.Transporte)
	pg, _ := json.Marshal(n.Pagamentos)
	var destID *uuid.UUID
	if n.Destinatario != nil {
		destID = n.Destinatario.PessoaID
	}
	_, err := tx.Exec(ctx, `INSERT INTO notas_fiscais (id, tenant_id, loja_id, modelo, serie, numero, origem, status, ambiente, natureza_id, natureza_nome, tipo_operacao, finalidade,
			consumidor_final, presenca, forma_emissao, destino, emissao, data_saida, pedido_id, transferencia_id, destinatario_id, destinatario, nfe_referenciadas, transporte, pagamentos,
			info_complementar, info_fisco, total_produtos, total_frete, total_seguro, total_desconto, total_outras, total_bc_icms, total_icms, total_bc_st, total_st, total_ipi, total_pis,
			total_cofins, total_tributos, total, token, busca, created_by, ind_intermed, intermediador_id, intermediador_cnpj, id_cad_int_tran, retencoes_federais, exportacao)
		VALUES ($1, app_tenant(), $2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,$32,$33,$34,$35,$36,$37,$38,$39,$40,$41,$42,$43,$44,$45,$46,$47,$48,$49,$50)`,
		n.ID, n.LojaID, n.Modelo, n.Serie, n.Numero, n.Origem, n.Status, n.Ambiente, n.NaturezaID, n.NaturezaNome, n.TipoOperacao, n.Finalidade, n.ConsumidorFinal, n.Presenca, n.FormaEmissao,
		n.Destino, n.Emissao, n.DataSaida, n.PedidoID, n.TransferenciaID, destID, dest, n.NFeReferenciadas, tr, pg, n.InfoComplementar, n.InfoFisco,
		num.DecOuZero(n.Totais.Produtos), num.DecOuZero(n.Totais.Frete), num.DecOuZero(n.Totais.Seguro), num.DecOuZero(n.Totais.Desconto), num.DecOuZero(n.Totais.Outras), num.DecOuZero(n.Totais.BaseICMS), num.DecOuZero(n.Totais.ICMS), num.DecOuZero(n.Totais.BaseST),
		num.DecOuZero(n.Totais.ST), num.DecOuZero(n.Totais.IPI), num.DecOuZero(n.Totais.PIS), num.DecOuZero(n.Totais.COFINS), num.DecOuZero(n.Totais.Tributos), num.DecOuZero(n.Totais.Total), nil, buscaNota(n), authctx.Atual(ctx).AtorID(), n.IndIntermed, n.IntermediadorID, n.IntermediadorCNPJ, n.IDCadIntTran, retencoesJSON(n.RetencoesFederais), exportacaoJSON(n.Exportacao))
	if err != nil {
		return err
	}
	if _, err := s.links.Gerar(ctx, tx, linkpublico.Nota, n.ID); err != nil {
		return err
	}
	if err := gravarLocais(ctx, tx, n.ID, n.Retirada, n.Entrega); err != nil {
		return err
	}
	return s.gravarItens(ctx, tx, n.ID, n.Itens)
}

const notaCols = `n.id, n.loja_id, l.nome, n.modelo::int, n.serie, n.numero, n.origem, n.status, n.ambiente::int, n.natureza_id, n.natureza_nome, n.tipo_operacao::int, n.finalidade::int,
	n.consumidor_final, n.presenca::int, n.forma_emissao::int, n.destino::int, n.emissao, n.data_saida, n.pedido_id, p.numero_venda, n.transferencia_id, n.destinatario, n.transporte, n.pagamentos,
	n.nfe_referenciadas, n.info_complementar, n.info_fisco, n.total_produtos, n.total_frete, n.total_seguro, n.total_desconto, n.total_outras, n.total_bc_icms, n.total_icms, n.total_bc_st,
	n.total_st, n.total_ipi, n.total_pis, n.total_cofins, n.total_tributos, n.total, coalesce(n.chave,''), coalesce(n.protocolo,''), ` + motivoNotaSQL + `, n.autorizada_em, app_token_claro(n.token), n.cstat, n.simulado, n.emissao_incerta, n.transmitindo_desde, n.cancelada_em,
	coalesce((SELECT u.nome FROM users u WHERE u.id = n.created_by),''), n.created_at, n.updated_at, n.contingencia_substituta_id, n.verificacao_xml, n.devolucao_venda_id, n.devolucao_compra_id,
 (SELECT d.compra_id FROM devolucoes_compra d WHERE d.id=n.devolucao_compra_id), n.ind_intermed::int, n.intermediador_id, coalesce((SELECT x.nome FROM fiscal_intermediadores x WHERE x.id = n.intermediador_id),''), n.intermediador_cnpj, n.id_cad_int_tran, n.retencoes_federais, n.exportacao`

const notaFrom = ` FROM notas_fiscais n JOIN lojas l ON l.id = n.loja_id LEFT JOIN pedidos p ON p.id = n.pedido_id`

func (s *Service) lerNota(ctx context.Context, tx pgx.Tx, id uuid.UUID, modelo int) (NotaFiscal, error) {
	var n NotaFiscal
	var dest, tr, pg, retencoes, exportacao []byte
	var transmitindo *time.Time
	var tp, tf, ts, td, to, tbc, ti, tbs, tst, tipi, tpis, tcof, ttr, tt decimal.Decimal
	err := tx.QueryRow(ctx, `SELECT `+notaCols+notaFrom+` WHERE n.id = $1 AND n.deleted_at IS NULL AND ($2 = 0 OR n.modelo = $2)`, id, modelo).Scan(
		&n.ID, &n.LojaID, &n.LojaNome, &n.Modelo, &n.Serie, &n.Numero, &n.Origem, &n.Status, &n.Ambiente, &n.NaturezaID, &n.NaturezaNome, &n.TipoOperacao, &n.Finalidade,
		&n.ConsumidorFinal, &n.Presenca, &n.FormaEmissao, &n.Destino, &n.Emissao, &n.DataSaida, &n.PedidoID, &n.PedidoNumero, &n.TransferenciaID, &dest, &tr, &pg,
		&n.NFeReferenciadas, &n.InfoComplementar, &n.InfoFisco, &tp, &tf, &ts, &td, &to, &tbc, &ti, &tbs, &tst, &tipi, &tpis, &tcof, &ttr, &tt,
		&n.Chave, &n.Protocolo, &n.Motivo, &n.AutorizadaEm, &n.Token, &n.CStat, &n.Simulado, &n.EmissaoIncerta, &transmitindo, &n.CanceladaEm, &n.CriadoPor, &n.CriadoEm, &n.AtualizadoEm, &n.SubstitutaID, &n.VerificacaoXML, &n.DevolucaoVendaID, &n.DevolucaoCompraID, &n.CompraDaDevolucaoID, &n.IndIntermed, &n.IntermediadorID, &n.IntermediadorNome, &n.IntermediadorCNPJ, &n.IDCadIntTran, &retencoes, &exportacao)
	if err == pgx.ErrNoRows {
		return n, apperr.NotFound("Nota fiscal")
	}
	if err != nil {
		return n, err
	}
	if err := perms.RequireLoja(ctx, tx, n.LojaID); err != nil {
		return n, err
	}
	if len(dest) > 0 && string(dest) != "null" {
		var d NotaDestinatario
		if err := json.Unmarshal(dest, &d); err == nil {
			n.Destinatario = &d
		}
	}
	if d := n.Destinatario; d != nil && d.PessoaID != nil {
		if _, err := db.Opcional(tx.QueryRow(ctx, `SELECT papel FROM pessoas WHERE id = $1 AND deleted_at IS NULL`, *d.PessoaID), &n.DestinatarioPapel); err != nil {
			return n, err
		}
	}
	if err := lerLocais(ctx, tx, &n); err != nil {
		return n, err
	}
	if len(retencoes) > 0 {
		if err := db.DecodificarJSON(retencoes, &n.RetencoesFederais, "notas_fiscais.retencoes_federais"); err != nil {
			return n, err
		}
	}
	if len(exportacao) > 0 {
		if err := db.DecodificarJSON(exportacao, &n.Exportacao, "notas_fiscais.exportacao"); err != nil {
			return n, err
		}
	}
	if err := db.DecodificarJSON(tr, &n.Transporte, "notas_fiscais.transporte"); err != nil {
		return n, err
	}
	if err := db.DecodificarJSON(pg, &n.Pagamentos, "notas_fiscais.pagamentos"); err != nil {
		return n, err
	}
	if n.Pagamentos == nil {
		n.Pagamentos = []NotaPagamento{}
	}
	if n.NFeReferenciadas == nil {
		n.NFeReferenciadas = []string{}
	}
	n.Totais = NotaTotais{Produtos: num.S2(tp), Frete: num.S2(tf), Seguro: num.S2(ts), Desconto: num.S2(td), Outras: num.S2(to), BaseICMS: num.S2(tbc), ICMS: num.S2(ti), BaseST: num.S2(tbs), ST: num.S2(tst), IPI: num.S2(tipi),
		PIS: num.S2(tpis), COFINS: num.S2(tcof), Tributos: num.S2(ttr), Total: num.S2(tt)}
	n.Editavel = (n.Status == "rascunho" || n.Status == "rejeitada") && !n.EmissaoIncerta && (n.FormaEmissao != 9 || n.Status == "rejeitada") && n.SubstitutaID == nil // nota que pode estar autorizada na SEFAZ não se edita
	if ehSVC(n.FormaEmissao) {
		if err := lerNotaSVC(ctx, tx, &n); err != nil {
			return n, err
		}
	}
	n.Transmitindo = transmitindo != nil && time.Since(*transmitindo) < tempoEnvio
	if n.SubstitutaID != nil && n.Status == "autorizada" {
		// Sem outra NFC-e vigente (substituta cancelada, por exemplo) a original é a nota válida e não há duplicidade.
		var outra, pendente int
		vale := outraNotaVigenteSQL
		if n.Modelo == NFe {
			vale = outraNotaAutorizadaNFeSQL
		}
		outraDaOperacao := func(filtro string, numero *int) error {
			return tx.QueryRow(ctx, `SELECT s.numero FROM notas_fiscais n JOIN notas_fiscais s ON `+filtro+` WHERE n.id=$1 ORDER BY (s.id=n.contingencia_substituta_id) DESC, s.numero LIMIT 1`, id).Scan(numero)
		}
		err := outraDaOperacao(vale, &outra)
		if err == pgx.ErrNoRows && n.Modelo == NFe {
			if e := outraDaOperacao(outraNotaSemRespostaNFeSQL, &pendente); e != nil && e != pgx.ErrNoRows {
				return n, e
			}
		}
		switch {
		case err == nil && n.Modelo == NFe:
			n.Alerta = fmt.Sprintf("Esta NF-e (tentativa normal) foi autorizada depois de substituída pelo servidor reserva, e a nota nº %d também é válida: são duas NF-e para a mesma operação. Cancele a que não acompanhou a mercadoria.", outra)
		case err == nil:
			n.Alerta = fmt.Sprintf("Esta NFC-e (tentativa normal) foi autorizada depois de substituída, e a venda tem outra NFC-e vigente (nº %d): são duas NFC-e. Cancele ESTA nota por substituição (evento 110112); não cancele a nº %d.", outra, outra)
		case pendente != 0:
			n.Alerta = fmt.Sprintf("A NF-e nº %d desta mesma operação está sem resposta: confira (consulte a nº %d). Enquanto isso, esta nota não pode ser cancelada.", pendente, pendente)
			if n.Motivo == motivoNFeAutorizadaAposSubstituicao {
				n.Motivo = fmt.Sprintf("Autorizada depois da substituição; a nº %d está sem resposta: confira.", pendente)
			}
		case n.Motivo == motivoNFeAutorizadaAposSubstituicao:
			n.Motivo = "Autorizada depois da substituição; não há outra nota vigente para a operação: esta é a nota válida."
		case n.Motivo == motivoAutorizadaAposSubstituicao:
			n.Motivo = "Autorizada depois da substituição; não há outra NFC-e vigente (a substituta foi cancelada, denegada ou inutilizada): esta é a nota válida."
		}
	}
	if n.EmissaoIncerta && (n.Status == "rascunho" || n.Status == "rejeitada") && n.FormaEmissao != 9 && n.SubstitutaID == nil {
		if n.Divergencia, err = divergenciaDe(ctx, tx, id); err != nil {
			return n, err
		}
	}
	if err := preencherAlertasSefaz(ctx, tx, id, &n); err != nil {
		return n, err
	}
	if n.Status == "rejeitada" && n.CStat != nil {
		n.Rejeicao = explicacaoRejeicao(*n.CStat)
	}
	// LINK-01: só o link ativo aparece (o cancelado e o vencido ficam vazios)
	tokens, err := s.links.Tokens(ctx, tx, linkpublico.Nota, []uuid.UUID{n.ID})
	if err != nil {
		return n, err
	}
	n.Token = tokens[n.ID]
	n.Link = s.linkDanfe(n.Token)
	if n.Status == "autorizada" && n.AutorizadaEm != nil {
		limite := n.AutorizadaEm.Add(s.prazoCancelamento(n.Modelo, n.Chave))
		n.PrazoCancelar = &limite
		n.PrazoSubstituicao = s.prazoSubstituicao(n)
		n.Cancelavel = time.Now().Before(limite)
		if dias := regularizacaoDiasDaChave(n.Chave); dias > 0 {
			fim := n.AutorizadaEm.AddDate(0, 0, dias)
			n.PrazoRegularizacao = &fim
			n.Regularizavel = !n.Cancelavel && time.Now().Before(fim)
		}
		n.Corrigivel = n.Modelo == NFe
	}
	rows, err := tx.Query(ctx, `SELECT i.ordem, i.item_id, i.codigo, i.ean, i.descricao, i.ncm, i.cest, i.cfop, i.unidade, i.origem::int, i.quantidade, i.valor_unit, i.desconto, i.frete, i.seguro, i.outras,
			i.subtotal, i.grupo_nome, i.tributos, i.grupo_id, i.dfe_referenciado, COALESCE(i.atividade_sn, ''), `+anexo.FotoItem("i.item_id", "(SELECT p.pai_id FROM itens p WHERE p.id = i.item_id)")+`
		FROM nota_itens i WHERE i.nota_id = $1 ORDER BY i.ordem`, id)
	if err != nil {
		return n, err
	}
	defer rows.Close()
	n.Itens = []NotaItem{}
	for rows.Next() {
		var it NotaItem
		var q, vu, d, fr, sg, o, sub decimal.Decimal
		var raw []byte
		if err := rows.Scan(&it.Ordem, &it.ItemID, &it.Codigo, &it.EAN, &it.Descricao, &it.NCM, &it.CEST, &it.CFOP, &it.Unidade, &it.Origem, &q, &vu, &d, &fr, &sg, &o, &sub, &it.GrupoNome, &raw, &it.GrupoID, &it.DFeReferenciado, &it.AtividadeSN, &it.FotoID); err != nil {
			return n, err
		}
		it.Quantidade, it.ValorUnit, it.Desconto, it.Frete, it.Seguro, it.Outras, it.Subtotal = q.String(), vu.String(), num.S2(d), num.S2(fr), num.S2(sg), num.S2(o), num.S2(sub)
		if err := db.DecodificarJSON(raw, &it.Impostos, "nota_itens.impostos"); err != nil {
			return n, err
		}
		if it.Impostos.Avisos == nil {
			it.Impostos.Avisos = []string{}
		}
		if it.Impostos.BloqueiosEmissao == nil {
			it.Impostos.BloqueiosEmissao = []string{}
		}
		n.Itens = append(n.Itens, it)
	}
	if err := rows.Err(); err != nil {
		return n, err
	}
	rows.Close()
	if n.Modelo == NFe && (n.Finalidade == 4 || len(n.NFeReferenciadas) > 0) && (n.Status == "rascunho" || n.Status == "rejeitada") {
		if err := lerOrigensDFe(ctx, tx, &n); err != nil {
			return n, err
		}
	}
	n.Totais.IBSCBS = totaisIBSCBS(n.Itens) // os itens só chegam aqui; o IBSCBSTot é a soma deles
	n.Avisos = []string{}
	if n.Status == "rascunho" || n.Status == "rejeitada" {
		cfg, err := lerConfig(ctx, tx, n.LojaID, false)
		if err != nil {
			return n, err
		}
		n.Avisos = avisosNota(n, cfg)
	}
	n.prepararEmissao()
	return n, nil
}

func lojaDaNota(ctx context.Context, in NotaInput) uuid.UUID {
	if in.LojaID != nil {
		return *in.LojaID
	}
	return authctx.Atual(ctx).LojaID
}

// Calcular monta a nota e calcula os impostos sem gravar (pré-visualização do formulário).
func (s *Service) Calcular(ctx context.Context, modelo int, in NotaInput) (NotaFiscal, error) {
	if err := modeloValido(modelo); err != nil {
		return NotaFiscal{}, err
	}
	if err := perms.Require(ctx, "fiscal.notas.ver|fiscal.notas.criar|fiscal.notas.editar"); err != nil {
		return NotaFiscal{}, err
	}
	var n NotaFiscal
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		f := apperr.Fields{}
		loja := lojaDaNota(ctx, in)
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		if err := confere(ctx, tx, f, "loja_id", "lojas", loja); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		validarEntrada(in, f)
		var err error
		n, _, err = s.montar(ctx, tx, modelo, loja, in, f)
		if err != nil {
			return err
		}
		// A pré-visualização tolera o que falta; só erros que impedem o cálculo voltam.
		if e := f.Err(); e != nil {
			delete(f, "itens")
			delete(f, "destinatario")
			delete(f, "destinatario.documento")
			delete(f, "destinatario.nome")
			for k := range f {
				if strings.HasSuffix(k, ".descricao") || strings.HasPrefix(k, "transporte.volume.") {
					delete(f, k)
				}
			}
			return f.Err()
		}
		return nil
	})
	return n, err
}

func (s *Service) Criar(ctx context.Context, modelo int, in NotaInput) (NotaFiscal, error) {
	if err := modeloValido(modelo); err != nil {
		return NotaFiscal{}, err
	}
	if err := perms.Require(ctx, "fiscal.notas.criar"); err != nil {
		return NotaFiscal{}, err
	}
	f := apperr.Fields{}
	validarEntrada(in, f)
	if err := f.Err(); err != nil {
		return NotaFiscal{}, err
	}
	// GRAVA-77: com Idempotency-Key, a resposta perdida devolve o mesmo rascunho e não reserva outro número
	out, repetida, err := idempotencia.Criar(ctx, s.db, func(tx pgx.Tx) (NotaFiscal, error) {
		var n NotaFiscal
		err := s.criarTx(ctx, tx, modelo, in, "manual", nil, nil, &n)
		return n, err
	})
	if err == nil && repetida { // a repetição não passa por criarTx: o acesso à loja da nota é conferido de novo
		err = s.db.Tx(ctx, func(tx pgx.Tx) error { return perms.RequireLoja(ctx, tx, out.LojaID) })
	}
	if err != nil {
		return NotaFiscal{}, err
	}
	return out, nil
}

func (s *Service) criar(ctx context.Context, modelo int, in NotaInput, origem string, pedidoID, transfID *uuid.UUID) (NotaFiscal, error) {
	var out NotaFiscal
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return s.criarTx(ctx, tx, modelo, in, origem, pedidoID, transfID, &out)
	})
	return out, err
}

// criarTx permite verificar a origem bloqueada e inserir a nota na mesma transação.
func (s *Service) criarTx(ctx context.Context, tx pgx.Tx, modelo int, in NotaInput, origem string, pedidoID, transfID *uuid.UUID, out *NotaFiscal) error {
	f := apperr.Fields{}
	cortadas := cortarDescricoes(&in) // devolução, nota de pedido e de transferência: dado gravado nunca vira 422 (SEG-36)
	loja := lojaDaNota(ctx, in)
	if err := perms.RequireLoja(ctx, tx, loja); err != nil {
		return err
	}
	if err := confere(ctx, tx, f, "loja_id", "lojas", loja); err != nil {
		return err
	}
	if err := f.Err(); err != nil {
		return err
	}
	n, _, err := s.montar(ctx, tx, modelo, loja, in, f)
	if err != nil {
		return err
	}
	if err := f.Err(); err != nil {
		return err
	}
	n.ID = uuid.Must(uuid.NewV7())
	n.Origem, n.PedidoID, n.TransferenciaID = origem, pedidoID, transfID
	if n.Numero, err = numeroPara(ctx, tx, modelo, loja, n.Serie, n.Ambiente, n.ID, in.Numero); err != nil {
		return err
	}
	if err := s.inserirNota(ctx, tx, n); err != nil {
		return db.ConflitoEmCampo(err, "numero", "Já existe uma nota com este número.")
	}
	if in.devolucaoVendaID != nil || in.devolucaoCompraID != nil {
		if _, err := tx.Exec(ctx, `UPDATE notas_fiscais SET devolucao_venda_id=$2, devolucao_compra_id=$3 WHERE id=$1`, n.ID, in.devolucaoVendaID, in.devolucaoCompraID); err != nil {
			return err
		}
	}
	var antes *totaisDoAjuste
	if n.semAjuste != nil {
		a := doAjuste(*n.semAjuste)
		antes = &a
	}
	if err := audit.Log(ctx, tx, "nota_fiscal", n.ID, "criada", auditarAjuste(dadosAuditoriaCorte(map[string]any{"modelo": modelo, "numero": n.Numero, "origem": origem}, cortadas), in.AjusteTotal, antes, n.Totais)); err != nil {
		return err
	}
	*out, err = s.lerNota(ctx, tx, n.ID, modelo)
	return err
}

func (s *Service) Obter(ctx context.Context, modelo int, id uuid.UUID) (NotaFiscal, error) {
	if err := modeloValido(modelo); err != nil {
		return NotaFiscal{}, err
	}
	if err := perms.Require(ctx, "fiscal.notas.ver"); err != nil {
		return NotaFiscal{}, err
	}
	var n NotaFiscal
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		n, err = s.lerNota(ctx, tx, id, modelo)
		return err
	})
	return n, err
}

func (s *Service) Atualizar(ctx context.Context, modelo int, id uuid.UUID, in NotaInput) (NotaFiscal, error) {
	if err := modeloValido(modelo); err != nil {
		return NotaFiscal{}, err
	}
	if err := perms.Require(ctx, "fiscal.notas.editar"); err != nil {
		return NotaFiscal{}, err
	}
	var out NotaFiscal
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var status, origem string
		var loja uuid.UUID
		var numero int64
		var incerta bool
		var forma, ambiente, serie int
		var substituta *uuid.UUID
		var devolucao bool
		var desde *time.Time
		var versao time.Time
		if err := tx.QueryRow(ctx, `SELECT status, origem, loja_id, numero, emissao_incerta, forma_emissao::int, contingencia_substituta_id, transmitindo_desde, ambiente::int, serie, num_nonnulls(devolucao_venda_id,devolucao_compra_id)>0, updated_at FROM notas_fiscais WHERE id = $1 AND modelo = $2 AND deleted_at IS NULL FOR UPDATE`, id, modelo).Scan(&status, &origem, &loja, &numero, &incerta, &forma, &substituta, &desde, &ambiente, &serie, &devolucao, &versao); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Nota fiscal")
			}
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		if err := edicao.Conferir(in.Versao, versao); err != nil {
			return err
		}
		if status != "rascunho" && status != "rejeitada" {
			return apperr.Conflict("Esta nota já foi emitida e não pode ser editada.")
		}
		if substituta != nil {
			return apperr.Conflict("Tentativa normal substituída: consulte e concilie, sem editar.")
		}
		if incerta || desde != nil {
			return apperr.Conflict("O último envio desta nota à SEFAZ não teve resposta confirmada. Consulte a nota (ou emita novamente) antes de editar.")
		}
		if forma == 9 {
			if status != "rejeitada" {
				return apperr.Conflict("Somente uma rejeição definitiva de conteúdo permite corrigir o documento offline.")
			}
			anterior, err := s.lerNota(ctx, tx, id, modelo)
			if err != nil {
				return err
			}
			return s.corrigirContingencia(ctx, tx, anterior, in, &out)
		}
		in.LojaID = &loja
		var gravada time.Time
		var tf, ts, td, to, tt decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT emissao, total_frete, total_seguro, total_desconto, total_outras, total FROM notas_fiscais WHERE id = $1`, id).Scan(&gravada, &tf, &ts, &td, &to, &tt); err != nil {
			return err
		}
		cfg, err := lerConfig(ctx, tx, loja, false)
		if err != nil {
			return err
		}
		if dataDeAnoPassado(gravada, in.Emissao, s.agoraDaEmissao(), fusoUF(cfg.UF)) {
			in.Emissao = "" // vazia: montar usa a de agora
		}
		campos := apperr.Fields{}
		if devolucao {
			validarTextosEntrada(in, campos) // os itens são os da devolução registrada: a descrição guardada não é conferida, é cortada
		} else {
			validarEntrada(in, campos)
		}
		if err := campos.Err(); err != nil {
			return err
		}
		var cortadas []int
		var ufAnterior string
		if devolucao {
			anterior, err := s.lerNota(ctx, tx, id, modelo)
			if err != nil {
				return err
			}
			anonimo, err := consumidorAnonimo(ctx, tx, anterior)
			if err != nil {
				return err
			}
			if anterior.Destinatario != nil && !anonimo {
				ufAnterior = anterior.Destinatario.UF
			}
			if err := preservarDevolucao(&in, anterior, anonimo); err != nil {
				return err
			}
			cortadas = cortarDescricoes(&in)
		}
		f := apperr.Fields{}
		n, cfg, err := s.montar(ctx, tx, modelo, loja, in, f)
		if err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		if ufAnterior != "" && (n.Destinatario == nil || n.Destinatario.UF != ufAnterior) {
			return apperr.InvalidMsg("Mantenha a UF do destinatário da devolução registrada.")
		}
		if devolucao && (n.Destino == 3 || n.Destino != destinoPorUF(cfg.UF, n.Destinatario)) {
			return apperr.InvalidMsg("A UF do destinatário precisa ser compatível com o CFOP da devolução.")
		}
		n.ID, n.Origem = id, origem
		n.Ambiente, n.Serie = ambiente, serie // a reserva pertence ao ambiente original
		n.Numero = numero
		if in.Numero != nil && *in.Numero != numero {
			if n.Numero, err = numeroPara(ctx, tx, modelo, loja, n.Serie, n.Ambiente, id, in.Numero); err != nil {
				return err
			}
		}
		var pedido, transf *uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT pedido_id, transferencia_id FROM notas_fiscais WHERE id = $1`, id).Scan(&pedido, &transf); err != nil {
			return err
		}
		n.PedidoID, n.TransferenciaID = pedido, transf
		dest, _ := json.Marshal(n.Destinatario)
		if n.Destinatario == nil {
			dest = nil
		}
		tr, _ := json.Marshal(n.Transporte)
		pg, _ := json.Marshal(n.Pagamentos)
		var destID *uuid.UUID
		if n.Destinatario != nil {
			destID = n.Destinatario.PessoaID
		}
		if _, err := tx.Exec(ctx, `UPDATE notas_fiscais SET numero=$2, natureza_id=$3, natureza_nome=$4, tipo_operacao=$5, finalidade=$6, consumidor_final=$7, presenca=$8, destino=$9, emissao=$10,
				data_saida=$11, destinatario_id=$12, destinatario=$13, nfe_referenciadas=$14, transporte=$15, pagamentos=$16, info_complementar=$17, info_fisco=$18, total_produtos=$19, total_frete=$20,
				total_seguro=$21, total_desconto=$22, total_outras=$23, total_bc_icms=$24, total_icms=$25, total_bc_st=$26, total_st=$27, total_ipi=$28, total_pis=$29, total_cofins=$30,
				total_tributos=$31, total=$32, busca=$33, ambiente=$34, serie=$35, ind_intermed=$36, intermediador_id=$37, intermediador_cnpj=$38, id_cad_int_tran=$39, retencoes_federais=$40, exportacao=$41, updated_at=now() WHERE id=$1`,
			id, n.Numero, n.NaturezaID, n.NaturezaNome, n.TipoOperacao, n.Finalidade, n.ConsumidorFinal, n.Presenca, n.Destino, n.Emissao, n.DataSaida, destID, dest, n.NFeReferenciadas, tr, pg,
			n.InfoComplementar, n.InfoFisco, num.DecOuZero(n.Totais.Produtos), num.DecOuZero(n.Totais.Frete), num.DecOuZero(n.Totais.Seguro), num.DecOuZero(n.Totais.Desconto), num.DecOuZero(n.Totais.Outras), num.DecOuZero(n.Totais.BaseICMS),
			num.DecOuZero(n.Totais.ICMS), num.DecOuZero(n.Totais.BaseST), num.DecOuZero(n.Totais.ST), num.DecOuZero(n.Totais.IPI), num.DecOuZero(n.Totais.PIS), num.DecOuZero(n.Totais.COFINS), num.DecOuZero(n.Totais.Tributos), num.DecOuZero(n.Totais.Total), buscaNota(n),
			n.Ambiente, n.Serie, n.IndIntermed, n.IntermediadorID, n.IntermediadorCNPJ, n.IDCadIntTran, retencoesJSON(n.RetencoesFederais), exportacaoJSON(n.Exportacao)); err != nil {
			return db.ConflitoEmCampo(err, "numero", "Já existe uma nota com este número.")
		}
		if err := s.gravarItens(ctx, tx, id, n.Itens); err != nil {
			return err
		}
		if err := gravarLocais(ctx, tx, id, n.Retirada, n.Entrega); err != nil {
			return err
		}
		antes := totaisDoAjuste{Frete: num.S2(tf), Seguro: num.S2(ts), Desconto: num.S2(td), Outras: num.S2(to), Total: num.S2(tt)}
		if err := audit.Log(ctx, tx, "nota_fiscal", id, "atualizada", auditarAjuste(dadosAuditoriaCorte(map[string]any{"numero": n.Numero}, cortadas), in.AjusteTotal, &antes, n.Totais)); err != nil {
			return err
		}
		out, err = s.lerNota(ctx, tx, id, modelo)
		if err != nil {
			return err
		}
		return ressincronizarSeGerado(ctx, tx, out)
	})
	return out, err
}

// paraEntrada converte uma nota gravada em entrada, para duplicar ou editar a partir dela.
func (n NotaFiscal) paraEntrada() NotaInput {
	loja := n.LojaID
	in := NotaInput{LojaID: &loja, Emissao: "", TipoOperacao: &n.TipoOperacao, Finalidade: &n.Finalidade, ConsumidorFinal: &n.ConsumidorFinal, Presenca: &n.Presenca, IndIntermed: n.IndIntermed, IntermediadorID: n.IntermediadorID, IDCadIntTran: n.IDCadIntTran,
		Destino: &n.Destino, Destinatario: n.Destinatario, Retirada: n.Retirada, Entrega: n.Entrega, Pagamentos: n.Pagamentos, NFeReferenciadas: n.NFeReferenciadas, InfoFisco: n.InfoFisco, RetencoesFederais: n.RetencoesFederais, Exportacao: n.Exportacao}
	if n.NaturezaID != nil {
		in.NaturezaID = *n.NaturezaID
	}
	info := n.InfoComplementar
	in.InfoComplementar = &info
	tr := n.Transporte
	tr.Volume = volumeAproveitavel(tr.Volume)
	in.Transporte = &tr
	for _, it := range n.Itens {
		in.Itens = append(in.Itens, NotaItemInput{DFeReferenciado: it.DFeReferenciado, RetencaoST: retencaoDaNota(it), ItemID: it.ItemID, GrupoID: it.GrupoID, Codigo: it.Codigo, EAN: it.EAN, Descricao: it.Descricao, NCM: it.NCM, CEST: it.CEST, CFOP: it.CFOP,
			Unidade: it.Unidade, Origem: &it.Origem, Quantidade: it.Quantidade, ValorUnit: it.ValorUnit, Desconto: it.Desconto, Frete: it.Frete, Seguro: it.Seguro, Outras: it.Outras, AtividadeSN: it.AtividadeSN})
	}
	return in
}

// Duplicar cria um rascunho novo (número novo, sem chave nem protocolo) a partir de qualquer nota.
func (s *Service) Duplicar(ctx context.Context, modelo int, id uuid.UUID) (NotaFiscal, error) {
	if err := modeloValido(modelo); err != nil {
		return NotaFiscal{}, err
	}
	if err := perms.Require(ctx, "fiscal.notas.criar"); err != nil {
		return NotaFiscal{}, err
	}
	orig, err := s.Obter(ctx, modelo, id)
	if err != nil {
		return NotaFiscal{}, err
	}
	if orig.Finalidade == 4 && (orig.DevolucaoVendaID != nil || orig.DevolucaoCompraID != nil) {
		return NotaFiscal{}, apperr.InvalidMsg("Use a devolução registrada para gerar ou consultar a NF-e vinculada.")
	}
	in := orig.paraEntrada()
	if temExtras(in.Transporte, in.RetencoesFederais) {
		// Recurso desligado depois da nota de origem: a cópia sai sem os grupos, em vez de ser recusada.
		recursos, err := s.RecursosNFe(ctx)
		if err != nil {
			return NotaFiscal{}, err
		}
		if !recursos.TransporteRetencoes {
			semExtras(&in)
		}
	}
	if in.Exportacao != nil {
		recursos, err := s.RecursosNFe(ctx)
		if err != nil {
			return NotaFiscal{}, err
		}
		if !recursos.LocalEmbarque {
			in.Exportacao = nil
		}
	}
	nova, err := s.criar(ctx, modelo, in, "manual", nil, nil)
	if err != nil {
		return nova, err
	}
	_ = s.db.TxRegistrando(ctx, "fiscal.nota.audita_duplicada", func(tx pgx.Tx) error {
		return audit.Log(ctx, tx, "nota_fiscal", nova.ID, "duplicada", map[string]any{"de": orig.Numero})
	})
	return nova, nil
}

// Excluir apaga rascunhos e notas rejeitadas. Notas emitidas não saem: use cancelar ou inutilizar.
func (s *Service) Excluir(ctx context.Context, modelo int, ids []uuid.UUID) (int, error) {
	if err := modeloValido(modelo); err != nil {
		return 0, err
	}
	if err := perms.Require(ctx, "fiscal.notas.excluir"); err != nil {
		return 0, err
	}
	n := 0
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		for _, id := range ids {
			var status string
			var numero int64
			var ambiente, serie int
			var loja uuid.UUID
			var incerta bool
			var cstat *int
			err := tx.QueryRow(ctx, `SELECT status, numero, loja_id, serie, (emissao_incerta OR forma_emissao=9 OR contingencia_substituta_id IS NOT NULL), cstat, ambiente::int FROM notas_fiscais WHERE id = $1 AND modelo = $2 AND deleted_at IS NULL FOR UPDATE`, id, modelo).Scan(&status, &numero, &loja, &serie, &incerta, &cstat, &ambiente)
			if err == pgx.ErrNoRows {
				continue
			}
			if err != nil {
				return err
			}
			if err := perms.RequireLoja(ctx, tx, loja); err != nil {
				return err
			}
			if status != "rascunho" && status != "rejeitada" {
				return apperr.Conflict(fmt.Sprintf("A nota nº %d já foi emitida e não pode ser excluída. Use cancelar ou inutilizar.", numero))
			}
			// A nota que substituiu uma tentativa sem resposta é o que impede uma terceira nota para a mesma operação.
			var original *int64
			if err := tx.QueryRow(ctx, `SELECT max(numero) FROM notas_fiscais WHERE contingencia_substituta_id = $1 AND emissao_incerta AND deleted_at IS NULL`, id).Scan(&original); err != nil {
				return err
			}
			if original != nil {
				return apperr.Conflict(fmt.Sprintf("A nota nº %d substituiu a nº %d, que ainda não tem resposta da SEFAZ. Consulte a nº %d antes de excluir esta.", numero, *original, *original))
			}
			if incerta {
				return apperr.Conflict(fmt.Sprintf("O último envio da nota nº %d à SEFAZ não teve resposta confirmada. Consulte a nota antes de excluir.", numero))
			}
			if err := liberarFinanceiro(ctx, tx, modelo, numero, id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE notas_fiscais SET deleted_at = now() WHERE id = $1`, id); err != nil {
				return err
			}
			// Devolve o número se era o último da loja, para não deixar buraco na numeração. Só vale para nota que nunca foi enviada:
			// uma nota que a SEFAZ já recebeu (cstat gravado, mesmo rejeitada) tem numeração conhecida por ela e não pode ser reutilizada.
			if cstat == nil {
				if err := devolverUltimo(ctx, tx, loja, modelo, serie, ambiente, numero); err != nil {
					return err
				}
			}
			if err := audit.Log(ctx, tx, "nota_fiscal", id, "excluida", map[string]any{"numero": numero}); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}

func (s *Service) Eventos(ctx context.Context, modelo int, id uuid.UUID) ([]audit.Evento, error) {
	if err := perms.Require(ctx, "fiscal.notas.ver"); err != nil {
		return nil, err
	}
	var out []audit.Evento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := s.lerNota(ctx, tx, id, modelo); err != nil {
			return err
		}
		var err error
		out, err = audit.List(ctx, tx, "nota_fiscal", id)
		return err
	})
	if out == nil {
		out = []audit.Evento{}
	}
	return out, err
}

// XML devolve o XML autorizado (ou o importado) da nota.
func (s *Service) XML(ctx context.Context, modelo int, id uuid.UUID) ([]byte, string, error) {
	if err := perms.Require(ctx, "fiscal.notas.ver"); err != nil {
		return nil, "", err
	}
	var xml *string
	var chave string
	var numero int64
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var loja uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT xml, coalesce(chave,''), numero, loja_id FROM notas_fiscais WHERE id = $1 AND modelo = $2 AND deleted_at IS NULL`, id, modelo).Scan(&xml, &chave, &numero, &loja); err != nil {
			return err
		}
		return perms.RequireLoja(ctx, tx, loja)
	})
	if err != nil {
		return nil, "", err
	}
	if xml == nil || *xml == "" {
		return nil, "", apperr.Conflict("Esta nota ainda não foi emitida: não há XML para baixar.")
	}
	nome := chave
	if nome == "" {
		nome = fmt.Sprint(numero)
	}
	return []byte(*xml), nome + "-nfe.xml", nil
}

// ObterPorID devolve a nota (NF-e ou NFC-e) só pelo id; usado por quem não sabe o modelo (MCP).
func (s *Service) ObterPorID(ctx context.Context, id uuid.UUID) (NotaFiscal, error) {
	if err := perms.Require(ctx, "fiscal.notas.ver"); err != nil {
		return NotaFiscal{}, err
	}
	var n NotaFiscal
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		n, err = s.lerNota(ctx, tx, id, 0)
		return err
	})
	return n, err
}

func retencaoDaNota(it NotaItem) *RetencaoST {
	ic := it.Impostos.ICMS
	if (ic.Situacao != "60" && ic.Situacao != "500") || len(it.Impostos.BloqueiosEmissao) > 0 {
		return nil
	}
	if ic.BaseSTRetida == "" && ic.ValorSTRetido == "" && ic.ValorSubstituto == "" {
		return nil // ST retida não informada: continua omitida ao recalcular
	}
	return &RetencaoST{Base: ic.BaseSTRetida, Aliquota: ic.AliquotaST, Valor: ic.ValorSTRetido, Substituto: ic.ValorSubstituto}
}

// Regularizar gera o rascunho da nota de entrada ou saída que regulariza o estoque de uma nota autorizada que já não pode ser
// cancelada e cuja mercadoria não circulou. RICMS-BA, art. 92, §§ 1º e 2º (e art. 107-H, parágrafo único, para a NFC-e): em até
// 60 dias, uma NF-e de sentido contrário, com os mesmos itens, a chave da nota original no campo «NF-e referenciada» e o motivo nas
// informações complementares. Reaproveita o fluxo de Duplicar: o rascunho nasce em NF-e, com o sentido invertido e o CFOP genérico 1949/2949/3949
// (ou 5949/6949/7949); natureza, destinatário e tributação ficam para conferência do usuário antes de emitir.
func (s *Service) Regularizar(ctx context.Context, modelo int, id uuid.UUID, motivo string) (NotaFiscal, error) {
	if err := modeloValido(modelo); err != nil {
		return NotaFiscal{}, err
	}
	if err := perms.Require(ctx, "fiscal.notas.criar"); err != nil {
		return NotaFiscal{}, err
	}
	motivo = strings.TrimSpace(motivo)
	if n := len([]rune(motivo)); n < 15 || n > 255 {
		return NotaFiscal{}, apperr.InvalidMsg("Informe o motivo da regularização, de 15 a 255 caracteres.")
	}
	orig, err := s.Obter(ctx, modelo, id)
	if err != nil {
		return NotaFiscal{}, err
	}
	switch {
	case orig.Status != "autorizada":
		return NotaFiscal{}, apperr.Conflict("Só uma nota autorizada precisa de regularização: a nota está " + nomeStatus(orig.Status) + ".")
	case orig.PrazoRegularizacao == nil:
		return NotaFiscal{}, apperr.InvalidMsg("A UF desta nota não prevê a nota de regularização. Cancele a nota dentro do prazo.")
	case orig.Cancelavel:
		return NotaFiscal{}, apperr.Conflict("A nota ainda pode ser cancelada até " + br.DataHoraBREm(*orig.PrazoCancelar) + ": cancele em vez de regularizar.")
	case !orig.Regularizavel:
		return NotaFiscal{}, apperr.InvalidMsg("O prazo para regularizar terminou em " + br.DataBREm(*orig.PrazoRegularizacao) + ".")
	case orig.Finalidade == 4 && (orig.DevolucaoVendaID != nil || orig.DevolucaoCompraID != nil):
		return NotaFiscal{}, apperr.InvalidMsg("Use a devolução registrada para gerar ou consultar a NF-e vinculada.")
	}
	in := orig.paraEntrada()
	semExtras(&in) // a regularização é o caminho inverso: veículo e retenções da original não valem para ela
	in.Exportacao = nil
	sentido := 1 - orig.TipoOperacao
	fin := 1
	in.TipoOperacao, in.Finalidade = &sentido, &fin
	in.NFeReferenciadas = append(append([]string{}, in.NFeReferenciadas...), orig.Chave)
	info := fmt.Sprintf("Regularização do estoque da %s nº %d série %d, chave %s, autorizada em %s e não cancelada no prazo (RICMS-BA, art. 92, § 1º). Motivo: %s.",
		map[int]string{NFe: "NF-e", NFCe: "NFC-e"}[orig.Modelo], orig.Numero, orig.Serie, orig.Chave, br.DataBREm(*orig.AutorizadaEm), strings.TrimRight(motivo, ". "))
	in.InfoComplementar = &info
	for i := range in.Itens {
		in.Itens[i].CFOP = cfopRegularizacao(in.Itens[i].CFOP)
	}
	nova, err := s.criar(ctx, NFe, in, "manual", nil, nil)
	if err != nil {
		return nova, err
	}
	_ = s.db.TxRegistrando(ctx, "fiscal.nota.audita_regularizacao", func(tx pgx.Tx) error {
		return audit.Log(ctx, tx, "nota_fiscal", nova.ID, "regularizacao", map[string]any{"de": orig.Numero, "chave": orig.Chave, "motivo": motivo})
	})
	return nova, nil
}

// cfopRegularizacao devolve o CFOP padrão da nota de regularização: «outra entrada/saída de mercadoria ou prestação de serviço não
// especificada» (1949, 2949, 3949 para entrada; 5949, 6949, 7949 para saída), no sentido contrário ao da nota original e na mesma
// abrangência (interna, interestadual, exterior). É o CFOP genérico: o usuário ainda pode trocá-lo no rascunho. A nota original não é
// cancelada: a regularização a referencia pela chave, no espírito do art. 92, § 2º, do RICMS-BA.
func cfopRegularizacao(cfop string) string {
	if len(cfop) != 4 {
		return cfop
	}
	m := map[byte]string{'5': "1949", '6': "2949", '7': "3949", '1': "5949", '2': "6949", '3': "7949"}
	if novo, ok := m[cfop[0]]; ok {
		return novo
	}
	return cfop
}
