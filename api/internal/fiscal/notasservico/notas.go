package notasservico

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"nitrous/api/internal/cadastros"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/fiscal/cadastro"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/ibge"
	"nitrous/api/internal/numeracao"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/token"
)

const (
	Aberta    = "aberta"
	Enviando  = "enviando"
	Aprovada  = "aprovada"
	Reprovada = "reprovada"
	Cancelada = "cancelada"
	Denegada  = "denegada"
)

type TomadorServico struct {
	PessoaID        *uuid.UUID `json:"pessoa_id,omitempty" required:"false" doc:"Cliente do cadastro: preenche o que ficar em branco"`
	TipoDocumento   string     `json:"tipo_documento,omitempty" required:"false" enum:"CPF,CNPJ," doc:"Calculado a partir do documento. Valores: CPF, CNPJ"`
	Documento       string     `json:"documento,omitempty" required:"false" doc:"CPF ou CNPJ"`
	Nome            string     `json:"nome,omitempty" required:"false" maxLength:"150" doc:"Razão social ou nome"`
	IM              string     `json:"im,omitempty" required:"false" doc:"Inscrição municipal"`
	CEP             string     `json:"cep,omitempty" required:"false" jsonschema:"CEP, só números ou com hífen"`
	Logradouro      string     `json:"logradouro,omitempty" required:"false" maxLength:"120" jsonschema:"rua, avenida ou similar"`
	Numero          string     `json:"numero,omitempty" required:"false" maxLength:"20" jsonschema:"número do endereço"`
	Complemento     string     `json:"complemento,omitempty" required:"false" maxLength:"60" jsonschema:"complemento (sala, bloco, apto)"`
	Bairro          string     `json:"bairro,omitempty" required:"false" maxLength:"120" jsonschema:"bairro"`
	Cidade          string     `json:"cidade,omitempty" required:"false" maxLength:"120" jsonschema:"nome da cidade"`
	UF              string     `json:"uf,omitempty" required:"false" jsonschema:"sigla do estado (2 letras), ex.: SP"`
	CodigoMunicipio string     `json:"codigo_municipio,omitempty" required:"false" doc:"Código IBGE do município (7 dígitos)"`
	Telefone        string     `json:"telefone,omitempty" required:"false" maxLength:"30" jsonschema:"telefone com DDD"`
	Email           string     `json:"email,omitempty" required:"false" maxLength:"254" jsonschema:"e-mail para contato"`
}

type NotaServicoInput struct {
	edicao.Precondicao
	LojaID              *uuid.UUID       `json:"loja_id,omitempty" required:"false" doc:"Padrão: loja atual"`
	Numero              *int64           `json:"numero,omitempty" required:"false" doc:"Número da DPS (o RPS); vazio: próximo número da loja"`
	Natureza            string           `json:"natureza,omitempty" required:"false" doc:"tributacao_municipio, tributacao_fora, trbc, imune, susp_judicial ou susp_procedimento; vazio: a da configuração"`
	Emissao             string           `json:"emissao,omitempty" required:"false" doc:"AAAA-MM-DDTHH:MM (horário de Brasília); vazio: agora"`
	Competencia         string           `json:"competencia,omitempty" required:"false" doc:"AAAA-MM-DD, início da prestação; vazio: a data de emissão"`
	MunicipioIncidencia string           `json:"municipio_incidencia,omitempty" required:"false" doc:"Código IBGE do município da incidência do ISS; vazio: o da loja"`
	MunicipioNome       string           `json:"municipio_incidencia_nome,omitempty" required:"false" jsonschema:"nome do município da incidência (informativo)"`
	LocalPrestacao      bool             `json:"local_prestacao,omitempty" required:"false" doc:"Informar o local da prestação (quando não é o município da loja)"`
	MunicipioPrestacao  string           `json:"municipio_prestacao,omitempty" required:"false" doc:"Código IBGE do município da prestação"`
	Tomador             *TomadorServico  `json:"tomador,omitempty" required:"false" jsonschema:"tomador do serviço: pessoa_id de um cliente ou os dados do tomador"`
	AtividadeID         *uuid.UUID       `json:"atividade_id,omitempty" required:"false" doc:"Atividade de serviço: preenche o que ficar em branco"`
	Descricao           string           `json:"descricao,omitempty" required:"false" maxLength:"2000" doc:"Descrição do serviço"`
	CodigoTributacao    string           `json:"codigo_tributacao,omitempty" required:"false" doc:"Código de tributação nacional (6 números)"`
	CodigoMunicipal     string           `json:"codigo_municipal,omitempty" required:"false" doc:"Código de tributação do município (3 números)"`
	NBS                 string           `json:"nbs,omitempty" required:"false" jsonschema:"Código NBS: 9 números"`
	IBSCBSIndOp         string           `json:"ibscbs_ind_op,omitempty" required:"false" doc:"cIndOp do IBS/CBS escolhido para esta nota (com ibscbs_class_trib); vazio: o padrão da atividade ou a combinação única do NBS"`
	IBSCBSClassTrib     string           `json:"ibscbs_class_trib,omitempty" required:"false" doc:"cClassTrib do IBS/CBS escolhido; precisa ser uma combinação válida do NBS na competência"`
	CNAE                string           `json:"cnae,omitempty" required:"false" jsonschema:"CNAE: 7 números"`
	AtividadeDescricao  string           `json:"atividade_descricao,omitempty" required:"false" jsonschema:"descrição da atividade de serviço (informativo)"`
	TipoImunidade       *int             `json:"tipo_imunidade,omitempty" required:"false" minimum:"1" maximum:"5" doc:"Só natureza imune" jsonschema:"Só natureza imune. Valores: 1 a 5"`
	ProcessoSuspensao   string           `json:"processo_suspensao,omitempty" required:"false" maxLength:"60" doc:"Número do processo; só naturezas com exigibilidade suspensa"`
	ValorServicos       string           `json:"valor_servicos" jsonschema:"valor dos serviços em reais, texto decimal, ex.: 150.00 (vírgula também é aceita; no máximo 2 casas)"`
	Deducoes            string           `json:"deducoes,omitempty" required:"false" jsonschema:"deduções em reais, texto decimal, ex.: 0.00 (vírgula também é aceita; no máximo 2 casas)"`
	Descontos           string           `json:"descontos,omitempty" required:"false" doc:"Desconto incondicionado"`
	AliquotaISS         string           `json:"aliquota_iss,omitempty" required:"false" doc:"Percentual de ISS, até duas casas; vazio: o da atividade"`
	ISSRetido           bool             `json:"iss_retido,omitempty" required:"false" jsonschema:"true: o ISS é retido pelo tomador"`
	Impostos            *ImpostosServico `json:"impostos,omitempty" required:"false" jsonschema:"impostos da nota: PIS, COFINS e ISS retido, em reais (vírgula também é aceita; no máximo 2 casas)"`
	DescontarImpostos   *bool            `json:"descontar_impostos,omitempty" required:"false" doc:"PIS, COFINS e o ISS retido saem do total (padrão: sim)"`
	Informacoes         string           `json:"informacoes,omitempty" required:"false" maxLength:"2000" jsonschema:"informações complementares da nota, até 2000 caracteres"`
	Obra                *ObraServico     `json:"obra,omitempty" required:"false" jsonschema:"dados da obra, apenas em serviço de construção civil e com a opção ativada na loja: codigo_obra, cib ou o endereço"`
}

type NotaServico struct {
	ID                  uuid.UUID       `json:"id"`
	LojaID              uuid.UUID       `json:"loja_id"`
	LojaNome            string          `json:"loja_nome"`
	Serie               int             `json:"serie"`
	Numero              int64           `json:"numero" doc:"Número da DPS (o RPS)"`
	NumeroNFSe          string          `json:"numero_nfse" doc:"Número da NFS-e, devolvido pela Sefin"`
	Origem              string          `json:"origem" enum:"manual,venda,importada" doc:"importada: NFS-e emitida em outro sistema e importada pelo XML"`
	PedidoID            *uuid.UUID      `json:"pedido_id"`
	PedidoNumero        *int64          `json:"pedido_numero"`
	Status              string          `json:"status" enum:"aberta,enviando,aprovada,reprovada,cancelada,denegada"`
	Ambiente            int             `json:"ambiente" enum:"1,2"`
	Natureza            string          `json:"natureza"`
	NaturezaNome        string          `json:"natureza_nome"`
	Emissao             time.Time       `json:"emissao"`
	Competencia         string          `json:"competencia"`
	MunicipioIncidencia string          `json:"municipio_incidencia"`
	MunicipioNome       string          `json:"municipio_incidencia_nome"`
	LocalPrestacao      bool            `json:"local_prestacao"`
	MunicipioPrestacao  string          `json:"municipio_prestacao"`
	Tomador             *TomadorServico `json:"tomador"`
	AtividadeID         *uuid.UUID      `json:"atividade_id"`
	Descricao           string          `json:"descricao"`
	CodigoTributacao    string          `json:"codigo_tributacao"`
	CodigoMunicipal     string          `json:"codigo_municipal"`
	NBS                 string          `json:"nbs"`
	IBSCBSIndOp         string          `json:"ibscbs_ind_op" doc:"cIndOp do IBS/CBS (escolha da nota ou padrão da atividade); vazio: combinação única do NBS"`
	IBSCBSClassTrib     string          `json:"ibscbs_class_trib"`
	CNAE                string          `json:"cnae"`
	AtividadeDescricao  string          `json:"atividade_descricao"`
	TipoImunidade       *int            `json:"tipo_imunidade"`
	ProcessoSuspensao   string          `json:"processo_suspensao"`
	ValorServicos       string          `json:"valor_servicos"`
	Deducoes            string          `json:"deducoes"`
	Descontos           string          `json:"descontos"`
	AliquotaISS         string          `json:"aliquota_iss"`
	ISSRetido           bool            `json:"iss_retido"`
	Impostos            ImpostosServico `json:"impostos"`
	DescontarImpostos   bool            `json:"descontar_impostos"`
	Informacoes         string          `json:"informacoes"`
	Obra                *ObraServico    `json:"obra,omitempty" doc:"Dados da obra (construção civil)"`
	ObraAceita          bool            `json:"obra_aceita,omitempty" doc:"A opção de obra está ativada e o código de tributação aceita os dados da obra"`
	Totais              TotaisServico   `json:"totais"`
	IDDPS               string          `json:"id_dps"`
	Chave               string          `json:"chave"`
	CodigoVerificacao   string          `json:"codigo_verificacao"`
	AutorizadaEm        *time.Time      `json:"autorizada_em"`
	CanceladaEm         *time.Time      `json:"cancelada_em"`
	Motivo              string          `json:"motivo" doc:"Retorno da Sefin: rejeição ou aviso de resultado incerto"`
	MotivoCancelamento  string          `json:"motivo_cancelamento"`
	Simulada            bool            `json:"simulada" doc:"Emitida pelo emissor simulado: sem validade fiscal"`
	Avisos              []string        `json:"avisos" doc:"Pendências para emitir"`
	Informativos        []string        `json:"informativos,omitempty" required:"false" doc:"Avisos do cálculo que não impedem a emissão (ex.: PIS e Cofins não aplicados a partir de 2027)"`
	Editavel            bool            `json:"editavel"`
	PodeEmitir          bool            `json:"pode_emitir"`
	PodeConsultar       bool            `json:"pode_consultar"`
	PodeCancelar        bool            `json:"pode_cancelar"`
	PodeSubstituir      bool            `json:"pode_substituir,omitempty" doc:"Aprovada, com a substituição ativada na loja e sem substituta"`
	CriadoPor           string          `json:"criado_por"`
	CriadoEm            time.Time       `json:"criado_em"`
	AtualizadoEm        time.Time       `json:"atualizado_em"`

	VerificacaoXML *sefaz.VerificacaoXML `json:"verificacao_xml,omitempty" doc:"Resultado da verificação da assinatura do XML recebido"`

	Substitui                 *NotaServicoLigada `json:"substitui,omitempty" doc:"Nota que esta substitui"`
	SubstituidaPor            *NotaServicoLigada `json:"substituida_por,omitempty" doc:"Nota que substitui esta"`
	SubstituicaoMotivo        string             `json:"substituicao_motivo,omitempty" doc:"cMotivo nacional (01 a 05, 99)"`
	SubstituicaoJustificativa string             `json:"substituicao_justificativa,omitempty"`
	obraLigada                bool               // a opção de obra está ligada na loja
}

func nomeNatureza(n string) string { return naturezas[n] }

// ---------- Auxiliares de entrada ----------

var limiteValor = decimal.New(1, 12)

func dinheiro(f apperr.Fields, campo, s string) decimal.Decimal {
	d := num.DecCampo(f, campo, s, false)
	if d.Abs().GreaterThanOrEqual(limiteValor) {
		f.Add(campo, "Valor acima do limite permitido.")
		return decimal.Zero
	}
	return d.Round(2)
}

func percentual(f apperr.Fields, campo, s string) decimal.Decimal {
	d := num.DecCampo(f, campo, s, false)
	if d.GreaterThan(decimal.NewFromInt(99)) {
		f.Add(campo, "Informe um percentual entre 0 e 99.")
		return decimal.Zero
	}
	if !d.Equal(d.Round(2)) {
		f.Add(campo, "Use no máximo duas casas decimais.")
	}
	return d.Round(2)
}

func valorImpostoDe(f apperr.Fields, campo string, in ImpostoServico) valorImposto {
	v := valorImposto{aliquota: percentual(f, campo+".aliquota", in.Aliquota)}
	if strings.TrimSpace(in.Valor) != "" {
		v.valor, v.valorInformado = dinheiro(f, campo+".valor", in.Valor), true
	}
	return v
}

// resolverTomador completa o tomador com o cadastro de clientes e normaliza os campos.
func resolverTomador(ctx context.Context, tx pgx.Tx, t *TomadorServico, f apperr.Fields) (*TomadorServico, error) {
	if t == nil {
		return nil, nil
	}
	out := *t
	if out.PessoaID != nil {
		if err := cadastros.RecusarMesclado(ctx, tx, "tomador.pessoa_id", out.PessoaID); err != nil {
			return nil, err
		}
		if err := confere(ctx, tx, f, "tomador.pessoa_id", "pessoas", *out.PessoaID); err != nil {
			return nil, err
		}
		if _, _, err := cadastro.CompletarPelaPessoa(ctx, tx, *out.PessoaID, cadastro.Parte{
			Nome: &out.Nome, Documento: &out.Documento, IM: &out.IM, Email: &out.Email, Telefone: &out.Telefone,
			CEP: &out.CEP, Logradouro: &out.Logradouro, Numero: &out.Numero, Complemento: &out.Complemento, Bairro: &out.Bairro,
			Cidade: &out.Cidade, UF: &out.UF, CodigoMunicipio: &out.CodigoMunicipio,
		}); err != nil {
			return nil, err
		}
	}
	out.Documento = br.Doc(out.Documento) // CPF ou CNPJ (também o alfanumérico)
	out.Nome, out.IM = strings.TrimSpace(out.Nome), strings.TrimSpace(out.IM)
	out.CEP, out.CodigoMunicipio = br.Digits(out.CEP), br.Digits(out.CodigoMunicipio)
	if out.CodigoMunicipio == "" {
		// Sem código no cadastro nem na nota: acha pelo nome da cidade e pela UF (IBGE-01).
		out.CodigoMunicipio = ibge.Preencher(out.UF, out.Cidade)
	}
	out.UF = strings.ToUpper(strings.TrimSpace(out.UF))
	switch len(out.Documento) {
	case 11:
		out.TipoDocumento = "CPF"
		if !br.ValidCPF(out.Documento) {
			f.Add("tomador.documento", "CPF inválido.")
		}
	case 14:
		out.TipoDocumento = "CNPJ"
		if !br.ValidCNPJ(out.Documento) {
			f.Add("tomador.documento", "CNPJ inválido.")
		}
	case 0:
		out.TipoDocumento = ""
	default:
		f.Add("tomador.documento", "O documento deve ser um CPF (11 números) ou CNPJ (14 caracteres).")
	}
	if out.CodigoMunicipio != "" && len(out.CodigoMunicipio) != 7 {
		f.Add("tomador.codigo_municipio", "O código IBGE do município tem 7 números.")
	}
	if out.Documento == "" && out.Nome == "" && out.Logradouro == "" && out.Email == "" && out.PessoaID == nil {
		return nil, nil // tomador não identificado
	}
	return &out, nil
}

// ---------- Montagem e cálculo ----------

// montar valida a entrada, completa pela atividade e pela configuração e calcula os totais. Não grava nada.
func (s *Service) montar(ctx context.Context, tx pgx.Tx, loja uuid.UUID, in NotaServicoInput, f apperr.Fields) (NotaServico, ConfigNFSe, error) {
	cfg, err := s.lerConfig(ctx, tx, loja, false)
	if err != nil {
		return NotaServico{}, cfg, err
	}
	n := NotaServico{LojaID: loja, LojaNome: cfg.LojaNome, Serie: cfg.Serie, Ambiente: cfg.Ambiente, Origem: "manual", Status: Aberta, Simulada: s.simulado}

	n.Natureza = in.Natureza
	if n.Natureza == "" {
		n.Natureza = cfg.Natureza
	}
	if _, ok := naturezas[n.Natureza]; !ok {
		f.Add("natureza", "Escolha a natureza de operação.")
	}
	n.NaturezaNome = nomeNatureza(n.Natureza)
	n.Emissao = num.DataHora(f, "emissao", in.Emissao, time.Now().In(brt).Truncate(time.Minute))
	dia := br.Hoje()
	if strings.TrimSpace(in.Emissao) != "" {
		dia = br.DataEm(n.Emissao)
	}
	comp := br.DataISOEmOu(dia, br.Fuso, time.Time{})
	if c := strings.TrimSpace(in.Competencia); c != "" {
		t, ok := br.DataISOEm(c, brt)
		if !ok {
			f.Add("competencia", "Data inválida (use AAAA-MM-DD).")
		} else {
			comp = t
		}
	}
	n.Competencia = comp.Format("2006-01-02")
	if n.Competencia > n.Emissao.In(brt).Format("2006-01-02") {
		f.Add("competencia", "A competência não pode ser posterior à data de emissão.")
	}

	n.MunicipioIncidencia, n.MunicipioNome = br.Digits(in.MunicipioIncidencia), strings.TrimSpace(in.MunicipioNome)
	if n.MunicipioIncidencia == "" {
		n.MunicipioIncidencia, n.MunicipioNome = cfg.Empresa.CodigoMunicipio, cfg.Empresa.Cidade
	}
	if n.MunicipioIncidencia != "" && len(n.MunicipioIncidencia) != 7 {
		f.Add("municipio_incidencia", "O código IBGE do município tem 7 números.")
	}
	n.LocalPrestacao = in.LocalPrestacao
	if n.LocalPrestacao {
		n.MunicipioPrestacao = br.Digits(in.MunicipioPrestacao)
		if len(n.MunicipioPrestacao) != 7 {
			f.Add("municipio_prestacao", "Informe o código IBGE (7 números) do município onde o serviço foi prestado.")
		}
	}

	if n.Tomador, err = resolverTomador(ctx, tx, in.Tomador, f); err != nil {
		return n, cfg, err
	}
	if n.Tomador != nil {
		n.Tomador.PessoaID = in.tomadorID()
	}

	// Atividade: o que ficou em branco vem dela.
	var aliqAtividade decimal.Decimal
	n.AtividadeID = in.AtividadeID
	n.Descricao, n.CodigoTributacao, n.CodigoMunicipal = strings.TrimSpace(in.Descricao), br.Digits(in.CodigoTributacao), br.Digits(in.CodigoMunicipal)
	n.NBS, n.CNAE, n.AtividadeDescricao = br.Digits(in.NBS), br.Digits(in.CNAE), strings.TrimSpace(in.AtividadeDescricao)
	n.IBSCBSIndOp, n.IBSCBSClassTrib = br.Digits(in.IBSCBSIndOp), br.Digits(in.IBSCBSClassTrib)
	var padraoIndOp, padraoClassTrib string // escolha padrão da atividade
	if in.AtividadeID != nil {
		if err := confere(ctx, tx, f, "atividade_id", "atividades", *in.AtividadeID); err != nil {
			return n, cfg, err
		}
		a, err := lerAtividade(tx.QueryRow(ctx, `SELECT `+atividadeCols+` FROM nfse_atividades WHERE id = $1`, *in.AtividadeID))
		if err == nil {
			cadastro.PreencherVazio(&n.CodigoTributacao, a.CodigoTributacao)
			cadastro.PreencherVazio(&n.CodigoMunicipal, a.CodigoMunicipal)
			cadastro.PreencherVazio(&n.NBS, a.NBS)
			if n.NBS == a.NBS { // a escolha do padrão vale para o NBS da atividade, não para um NBS trocado na nota
				padraoIndOp, padraoClassTrib = a.IBSCBSIndOp, a.IBSCBSClassTrib
			}
			cadastro.PreencherVazio(&n.CNAE, a.CNAE)
			cadastro.PreencherVazio(&n.AtividadeDescricao, a.Descricao)
			aliqAtividade, _ = decimal.NewFromString(a.AliquotaISS)
		} else if err != pgx.ErrNoRows {
			return n, cfg, err
		}
	}
	if n.CodigoTributacao != "" && !br.DigitosExatos(n.CodigoTributacao, 6) {
		f.Add("codigo_tributacao", "O código de tributação nacional tem 6 números (ex.: 010101).")
	}
	if n.CodigoMunicipal != "" && !br.DigitosExatos(n.CodigoMunicipal, 3) {
		f.Add("codigo_municipal", "O código de tributação do município tem 3 números.")
	}
	if n.NBS != "" && !br.DigitosExatos(n.NBS, 9) {
		f.Add("nbs", "O código NBS tem 9 números.")
	}
	if n.CNAE != "" && len(n.CNAE) != 7 {
		f.Add("cnae", "O CNAE tem 7 números.")
	}
	// cIndOp e cClassTrib do IBS/CBS: a escolha da nota vale; sem ela vale o padrão da atividade (se ainda for válido na competência).
	if n.IBSCBSIndOp != "" || n.IBSCBSClassTrib != "" {
		if n.IBSCBSIndOp, n.IBSCBSClassTrib, err = s.escolhaIBSCBS(ctx, f, n.NBS, n.Competencia, n.IBSCBSIndOp, n.IBSCBSClassTrib); err != nil {
			return n, cfg, err
		}
	} else if padraoIndOp != "" && padraoClassTrib != "" {
		ignorar := apperr.Fields{}
		if i, c, err := s.escolhaIBSCBS(ctx, ignorar, n.NBS, n.Competencia, padraoIndOp, padraoClassTrib); err == nil {
			n.IBSCBSIndOp, n.IBSCBSClassTrib = i, c
		}
	}

	// Natureza: imunidade e suspensão têm dados próprios.
	if n.Natureza == "imune" {
		n.TipoImunidade = in.TipoImunidade
		if n.TipoImunidade != nil && (*n.TipoImunidade < 1 || *n.TipoImunidade > 5) {
			f.Add("tipo_imunidade", "Escolha o tipo de imunidade.")
		}
	}
	if n.Natureza == "susp_judicial" || n.Natureza == "susp_procedimento" {
		n.ProcessoSuspensao = strings.TrimSpace(in.ProcessoSuspensao)
	}

	// Valores.
	var e entradaCalculo
	e.servicos = dinheiro(f, "valor_servicos", in.ValorServicos)
	e.deducoes = dinheiro(f, "deducoes", in.Deducoes)
	e.descontos = dinheiro(f, "descontos", in.Descontos)
	if e.deducoes.Add(e.descontos).GreaterThan(e.servicos) {
		f.Add("deducoes", "As deduções e os descontos não podem exceder o valor dos serviços.")
	}
	e.aliquotaISS = aliqAtividade
	if strings.TrimSpace(in.AliquotaISS) != "" {
		e.aliquotaISS = percentual(f, "aliquota_iss", in.AliquotaISS)
	}
	e.issRetido = in.ISSRetido
	e.descontar = in.DescontarImpostos == nil || *in.DescontarImpostos
	imp := in.Impostos
	if imp == nil {
		imp = &ImpostosServico{}
	}
	e.impostos.ir = valorImpostoDe(f, "impostos.ir", imp.IR)
	e.impostos.csll = valorImpostoDe(f, "impostos.csll", imp.CSLL)
	e.impostos.cofins = valorImpostoDe(f, "impostos.cofins", imp.COFINS)
	e.impostos.pis = valorImpostoDe(f, "impostos.pis", imp.PIS)
	e.impostos.inss = valorImpostoDe(f, "impostos.inss", imp.INSS)
	if tirarPISCOFINSServico(&e, comp) {
		n.Informativos = []string{informativoPISCOFINSServico}
	}

	n.Totais, n.Impostos = calcular(e)
	n.ValorServicos, n.Deducoes, n.Descontos = num.S2(e.servicos), num.S2(e.deducoes), num.S2(e.descontos)
	n.AliquotaISS, n.ISSRetido, n.DescontarImpostos = num.S2(e.aliquotaISS), e.issRetido, e.descontar
	avisarRetencaoPagamento(&n, s.fiscal.Agora())
	n.Informacoes = strings.TrimSpace(in.Informacoes)
	if in.Obra != nil && !cfg.Obra {
		f.Add("obra", msgObraDesligada)
	} else {
		n.Obra = normalizarObra(in.Obra, n.CodigoTributacao, f)
	}
	n.ObraAceita = cfg.Obra && permiteObra(n.CodigoTributacao)
	n.Avisos = append(avisosNota(n, cfg), s.avisoEscolhaIBSCBS(ctx, n, cfg)...)
	return n, cfg, nil
}

func (in NotaServicoInput) tomadorID() *uuid.UUID {
	if in.Tomador == nil {
		return nil
	}
	return in.Tomador.PessoaID
}

// avisosNota lista o que falta para poder emitir: aparece no formulário e trava o botão Emitir.
func avisosNota(n NotaServico, cfg ConfigNFSe) []string {
	a := []string{}
	add := func(ok bool, msg string) {
		if !ok {
			a = append(a, msg)
		}
	}
	a = append(a, cfg.Pendencias...)
	add(strings.TrimSpace(n.Descricao) != "", "Descrição do serviço")
	add(br.DigitosExatos(n.CodigoTributacao, 6), "Código de tributação nacional do serviço (6 números), na atividade ou na nota")
	add(n.Totais.Servicos != "0.00", "Valor dos serviços")
	if n.Natureza == "trbc" {
		add(n.Deducoes != "0.00", "Valor das deduções ou da redução da base (natureza TRBC)")
	}
	if n.Natureza == "imune" {
		add(n.TipoImunidade != nil, "Tipo de imunidade")
	}
	if n.Natureza == "susp_judicial" || n.Natureza == "susp_procedimento" {
		add(n.ProcessoSuspensao != "", "Número do processo da exigibilidade suspensa")
	}
	if cfg.Obra && slices.Contains(codigosComObra, n.CodigoTributacao) {
		add(n.Obra != nil, "Dados da obra (construção civil): número do CNO/CEI, CIB ou endereço da obra")
	}
	if n.ISSRetido {
		add(n.Tomador != nil && n.Tomador.Documento != "", "Tomador com CPF ou CNPJ (o ISS retido exige o tomador identificado)")
	}
	if n.Tomador != nil {
		add(n.Tomador.Documento != "" && n.Tomador.Nome != "", "Tomador: CPF/CNPJ e nome, ou deixe o tomador em branco")
	}
	add(utf8.RuneCountInString(infoComplementar(cfg.InfoComplementar, n.Informacoes)) <= 2000, "Informações complementares: as da loja e as da nota, somadas, excedem 2000 caracteres")
	if n.Ambiente == 1 {
		add(!strings.ContainsFunc(infoComplementar(cfg.InfoComplementar, n.Informacoes), func(r rune) bool { return r > 0xFF }),
			"Informações complementares: na produção a Sefin só aceita letras, números e pontuação comuns (sem travessão, aspas curvas ou emoji)")
	}
	tributavel := n.Natureza == "tributacao_municipio" || n.Natureza == "tributacao_fora" || n.Natureza == "trbc" || n.Natureza == "susp_judicial" || n.Natureza == "susp_procedimento"
	foraDoSN := cfg.Regime == "normal" || (cfg.Regime != "mei" && cfg.Apuracao >= 2)
	if tributavel && foraDoSN {
		add(n.AliquotaISS != "0.00", "Alíquota do ISS")
	}
	return a
}

// outraAtiva recusa o que faria a venda ter duas NFS-e ativas (índice notas_servico_pedido_ativa_uq): uma nota reprovada que volta a ser
// rascunho ou é enviada de novo enquanto a venda já tem outra nota ativa. A checagem vem antes do UPDATE porque, depois de violar o
// índice, a transação não aceita mais nenhuma consulta.
func outraAtiva(ctx context.Context, tx pgx.Tx, pedido *uuid.UUID, id uuid.UUID) error {
	if pedido == nil {
		return nil
	}
	var numero string
	err := tx.QueryRow(ctx, `SELECT coalesce(nullif(numero_nfse,''), numero::text) FROM notas_servico
		WHERE pedido_id = $1 AND id <> $2 AND deleted_at IS NULL AND status NOT IN ('cancelada','reprovada','denegada') LIMIT 1`, *pedido, id).Scan(&numero)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	return apperr.Conflict("Esta venda já tem a NFS-e nº " + numero + " ativa. Cancele ou exclua essa nota antes de usar esta.")
}

// ---------- Numeração ----------

// numeroPara devolve o número informado (se estiver livre) ou o próximo da loja, e avança o contador.
func numeroPara(ctx context.Context, tx pgx.Tx, loja uuid.UUID, serie, ambiente int, id uuid.UUID, informado *int64) (int64, error) {
	return numeracao.Escolher(ctx, informado, serie, numeracao.OperacoesNumero{
		Travar: func() error {
			if err := garantirLoja(ctx, tx, loja); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `SELECT 1 FROM nfse_lojas WHERE loja_id = $1 FOR UPDATE`, loja)
			return err
		},
		Livre: func(num int64) (bool, error) {
			var existe bool
			err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM notas_servico WHERE loja_id = $1 AND ambiente = $2 AND serie = $3 AND numero = $4 AND id <> $5)`, loja, ambiente, serie, num, id).Scan(&existe)
			return !existe, err
		},
		Elevar: func(num int64) error {
			_, err := tx.Exec(ctx, `UPDATE nfse_lojas SET ultimo = greatest(ultimo, $2) WHERE loja_id = $1`, loja, num)
			return err
		},
		Avancar: func() (int64, error) {
			var num int64
			err := tx.QueryRow(ctx, `UPDATE nfse_lojas SET ultimo = ultimo + 1 WHERE loja_id = $1 RETURNING ultimo`, loja).Scan(&num)
			return num, err
		},
	})
}

// ---------- Gravação e leitura ----------

func buscaNota(n NotaServico) string {
	partes := []string{fmt.Sprint(n.Numero), n.NumeroNFSe, n.NaturezaNome, n.Descricao}
	if n.Tomador != nil {
		partes = append(partes, n.Tomador.Nome, n.Tomador.Documento)
	}
	return br.Normalize(strings.Join(partes, " "))
}

func (s *Service) inserir(ctx context.Context, tx pgx.Tx, n NotaServico, origem string, pedido, lancamento *uuid.UUID) error {
	tom, _ := json.Marshal(n.Tomador)
	if n.Tomador == nil {
		tom = nil
	}
	imp, _ := json.Marshal(n.Impostos)
	var tomadorID *uuid.UUID
	if n.Tomador != nil {
		tomadorID = n.Tomador.PessoaID
	}
	_, err := tx.Exec(ctx, `INSERT INTO notas_servico (id, tenant_id, loja_id, serie, numero, origem, pedido_id, status, ambiente, natureza, emissao, competencia, municipio_incidencia, municipio_incidencia_nome,
			local_prestacao, municipio_prestacao, tomador_id, tomador, atividade_id, descricao, codigo_tributacao, codigo_municipal, nbs, cnae, atividade_descricao, tipo_imunidade, processo_suspensao,
			valor_servicos, deducoes, descontos, base_calculo, aliquota_iss, valor_iss, iss_retido, impostos, descontar_impostos, total_retido, total_liquido, informacoes, simulada, token, busca, created_by, ibscbs_ind_op, ibscbs_class_trib, lancamento_id, obra)
		VALUES ($1, app_tenant(), $2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,$32,$33,$34,$35,$36,$37,$38,$39,$40,$41,$42,$43,$44,$45,$46)`,
		n.ID, n.LojaID, n.Serie, n.Numero, origem, pedido, n.Status, n.Ambiente, n.Natureza, n.Emissao, n.Competencia, n.MunicipioIncidencia, n.MunicipioNome,
		n.LocalPrestacao, n.MunicipioPrestacao, tomadorID, tom, n.AtividadeID, n.Descricao, n.CodigoTributacao, n.CodigoMunicipal, n.NBS, n.CNAE, n.AtividadeDescricao, n.TipoImunidade, n.ProcessoSuspensao,
		num.DecOuZero(n.ValorServicos), num.DecOuZero(n.Deducoes), num.DecOuZero(n.Descontos), num.DecOuZero(n.Totais.Base), num.DecOuZero(n.AliquotaISS), num.DecOuZero(n.Totais.ISS), n.ISSRetido, imp, n.DescontarImpostos, num.DecOuZero(n.Totais.Retido), num.DecOuZero(n.Totais.Liquido),
		n.Informacoes, n.Simulada, token.Novo(), buscaNota(n), authctx.Atual(ctx).AtorID(), n.IBSCBSIndOp, n.IBSCBSClassTrib, lancamento, obraJSON(n.Obra))
	return err
}

const notaCols = `n.id, n.loja_id, l.nome, n.serie, n.numero, coalesce(n.numero_nfse,''), n.origem, n.pedido_id, p.numero_venda, n.status, n.ambiente::int, n.natureza, n.emissao, to_char(n.competencia,'YYYY-MM-DD'),
	n.municipio_incidencia, n.municipio_incidencia_nome, n.local_prestacao, n.municipio_prestacao, n.tomador, n.atividade_id, n.descricao, n.codigo_tributacao, n.codigo_municipal, n.nbs, n.ibscbs_ind_op, n.ibscbs_class_trib, n.cnae,
	n.atividade_descricao, n.tipo_imunidade::int, n.processo_suspensao, n.valor_servicos, n.deducoes, n.descontos, n.base_calculo, n.aliquota_iss, n.valor_iss, n.iss_retido, n.impostos, n.descontar_impostos,
	n.total_retido, n.total_liquido, n.informacoes, coalesce(n.id_dps,''), coalesce(n.chave,''), coalesce(n.codigo_verificacao,''), n.autorizada_em, n.cancelada_em, coalesce(n.motivo,''),
	coalesce(n.motivo_cancelamento,''), n.simulada, coalesce((SELECT u.nome FROM users u WHERE u.id = n.created_by),''), n.created_at, n.updated_at, n.verificacao_xml,
	n.substitui_id, n.substituicao_motivo, n.substituicao_justificativa, coalesce((SELECT x.substituicao FROM nfse_lojas x WHERE x.loja_id = n.loja_id), false),
	n.obra, coalesce((SELECT x.obra FROM nfse_lojas x WHERE x.loja_id = n.loja_id), false)`

const notaFrom = ` FROM notas_servico n JOIN lojas l ON l.id = n.loja_id LEFT JOIN pedidos p ON p.id = n.pedido_id`

func (s *Service) lerNota(ctx context.Context, tx pgx.Tx, id uuid.UUID, lock bool) (NotaServico, error) {
	sufixo := ""
	if lock {
		sufixo = " FOR UPDATE OF n"
	}
	var n NotaServico
	var tom, imp, obra []byte
	var servicos, deducoes, descontos, base, aliq, iss, retido, liquido decimal.Decimal
	var substituiID *uuid.UUID
	var lojaSubstitui bool
	err := tx.QueryRow(ctx, `SELECT `+notaCols+notaFrom+` WHERE n.id = $1 AND n.deleted_at IS NULL`+sufixo, id).Scan(
		&n.ID, &n.LojaID, &n.LojaNome, &n.Serie, &n.Numero, &n.NumeroNFSe, &n.Origem, &n.PedidoID, &n.PedidoNumero, &n.Status, &n.Ambiente, &n.Natureza, &n.Emissao, &n.Competencia,
		&n.MunicipioIncidencia, &n.MunicipioNome, &n.LocalPrestacao, &n.MunicipioPrestacao, &tom, &n.AtividadeID, &n.Descricao, &n.CodigoTributacao, &n.CodigoMunicipal, &n.NBS, &n.IBSCBSIndOp, &n.IBSCBSClassTrib, &n.CNAE,
		&n.AtividadeDescricao, &n.TipoImunidade, &n.ProcessoSuspensao, &servicos, &deducoes, &descontos, &base, &aliq, &iss, &n.ISSRetido, &imp, &n.DescontarImpostos,
		&retido, &liquido, &n.Informacoes, &n.IDDPS, &n.Chave, &n.CodigoVerificacao, &n.AutorizadaEm, &n.CanceladaEm, &n.Motivo,
		&n.MotivoCancelamento, &n.Simulada, &n.CriadoPor, &n.CriadoEm, &n.AtualizadoEm, &n.VerificacaoXML,
		&substituiID, &n.SubstituicaoMotivo, &n.SubstituicaoJustificativa, &lojaSubstitui,
		&obra, &n.obraLigada)
	if err == pgx.ErrNoRows {
		return n, apperr.NotFound("Nota de serviço")
	}
	if err != nil {
		return n, err
	}
	if err := perms.RequireLoja(ctx, tx, n.LojaID); err != nil {
		return n, err
	}
	if len(tom) > 0 && string(tom) != "null" {
		var t TomadorServico
		if json.Unmarshal(tom, &t) == nil {
			n.Tomador = &t
		}
	}
	if err := db.DecodificarJSON(imp, &n.Impostos, "notas_servico.impostos"); err != nil {
		return n, err
	}
	if len(obra) > 0 {
		if err := db.DecodificarJSON(obra, &n.Obra, "notas_servico.obra"); err != nil {
			return n, err
		}
	}
	n.ValorServicos, n.Deducoes, n.Descontos, n.AliquotaISS = num.S2(servicos), num.S2(deducoes), num.S2(descontos), num.S2(aliq)
	n.NaturezaNome = nomeNatureza(n.Natureza)
	// Os totais ficam como foram calculados na gravação; os cinco impostos vêm do jsonb já resolvidos.
	n.Totais = TotaisServico{Servicos: n.ValorServicos, Deducoes: n.Deducoes, Descontos: n.Descontos, Base: num.S2(base), ISS: num.S2(iss), Retido: num.S2(retido), Liquido: num.S2(liquido),
		IR: valorOuZero(n.Impostos.IR), CSLL: valorOuZero(n.Impostos.CSLL), COFINS: valorOuZero(n.Impostos.COFINS), PIS: valorOuZero(n.Impostos.PIS), INSS: valorOuZero(n.Impostos.INSS)}
	n.Editavel = n.Status == Aberta || n.Status == Reprovada
	n.PodeEmitir = n.Editavel
	// Reprovada com IdDPS também consulta: a Sefin pode ter autorizado uma DPS que o ERP deu como rejeitada (resposta perdida, DPS duplicada).
	n.PodeConsultar = n.Status == Enviando || n.Status == Aprovada || n.Status == Cancelada || (n.Status == Reprovada && n.IDDPS != "")
	n.PodeCancelar = n.Status == Aprovada
	if n.Origem == "importada" {
		// Veio do XML de outro sistema: o cancelamento e a consulta ficam lá (o ERP não tem a DPS nem o histórico da nota).
		n.PodeConsultar, n.PodeCancelar = false, false
	}
	n.ObraAceita = n.obraLigada && permiteObra(n.CodigoTributacao)
	avisarRetencaoPagamento(&n, s.fiscal.Agora())
	if err := ligacoes(ctx, tx, &n, substituiID, lojaSubstitui); err != nil {
		return n, err
	}
	if err := avisarVendaAntesDaVirada(ctx, tx, &n); err != nil {
		return n, err
	}
	n.Avisos = []string{}
	if n.Editavel {
		cfg, err := s.configDaNota(ctx, tx, n)
		if err != nil {
			return n, err
		}
		n.Avisos = append(avisosNota(n, cfg), s.avisoEscolhaIBSCBS(ctx, n, cfg)...)
	}
	return n, nil
}

// obraJSON grava NULL quando a nota não tem obra.
func obraJSON(o *ObraServico) []byte {
	if o == nil {
		return nil
	}
	b, _ := json.Marshal(o)
	return b
}

func valorOuZero(i ImpostoServico) string {
	if i.Valor == "" {
		return "0.00"
	}
	return i.Valor
}

func (s *Service) gravarAtualizacao(ctx context.Context, tx pgx.Tx, n NotaServico) error {
	tom, _ := json.Marshal(n.Tomador)
	if n.Tomador == nil {
		tom = nil
	}
	imp, _ := json.Marshal(n.Impostos)
	var tomadorID *uuid.UUID
	if n.Tomador != nil {
		tomadorID = n.Tomador.PessoaID
	}
	_, err := tx.Exec(ctx, `UPDATE notas_servico SET serie=$2, numero=$3, natureza=$4, emissao=$5, competencia=$6, municipio_incidencia=$7, municipio_incidencia_nome=$8, local_prestacao=$9, municipio_prestacao=$10,
			tomador_id=$11, tomador=$12, atividade_id=$13, descricao=$14, codigo_tributacao=$15, codigo_municipal=$16, nbs=$17, cnae=$18, atividade_descricao=$19, tipo_imunidade=$20, processo_suspensao=$21,
			valor_servicos=$22, deducoes=$23, descontos=$24, base_calculo=$25, aliquota_iss=$26, valor_iss=$27, iss_retido=$28, impostos=$29, descontar_impostos=$30, total_retido=$31, total_liquido=$32,
			informacoes=$33, busca=$34, ibscbs_ind_op=$35, ibscbs_class_trib=$36, obra=$37, status = 'aberta', motivo = NULL, updated_at = now() WHERE id = $1`,
		n.ID, n.Serie, n.Numero, n.Natureza, n.Emissao, n.Competencia, n.MunicipioIncidencia, n.MunicipioNome, n.LocalPrestacao, n.MunicipioPrestacao,
		tomadorID, tom, n.AtividadeID, n.Descricao, n.CodigoTributacao, n.CodigoMunicipal, n.NBS, n.CNAE, n.AtividadeDescricao, n.TipoImunidade, n.ProcessoSuspensao,
		num.DecOuZero(n.ValorServicos), num.DecOuZero(n.Deducoes), num.DecOuZero(n.Descontos), num.DecOuZero(n.Totais.Base), num.DecOuZero(n.AliquotaISS), num.DecOuZero(n.Totais.ISS), n.ISSRetido, imp, n.DescontarImpostos, num.DecOuZero(n.Totais.Retido), num.DecOuZero(n.Totais.Liquido),
		n.Informacoes, buscaNota(n), n.IBSCBSIndOp, n.IBSCBSClassTrib, obraJSON(n.Obra))
	return err
}

func (s *Service) lojaDaNota(ctx context.Context, in NotaServicoInput) uuid.UUID {
	if in.LojaID != nil {
		return *in.LojaID
	}
	return authctx.Atual(ctx).LojaID
}

// ---------- API do service ----------

// Calcular valida, completa e calcula os totais sem gravar nada (o formulário chama a cada alteração).
func (s *Service) Calcular(ctx context.Context, in NotaServicoInput) (NotaServico, error) {
	if err := perms.Require(ctx, "fiscal.nfse.ver|fiscal.nfse.criar|fiscal.nfse.editar"); err != nil {
		return NotaServico{}, err
	}
	var out NotaServico
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		f := apperr.Fields{}
		validarEntrada(in, f)
		if in.LojaID != nil {
			if err := perms.RequireLoja(ctx, tx, *in.LojaID); err != nil {
				return err
			}
			if err := confere(ctx, tx, f, "loja_id", "lojas", *in.LojaID); err != nil {
				return err
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		n, _, err := s.montar(ctx, tx, s.lojaDaNota(ctx, in), in, f)
		if err != nil {
			return err
		}
		out = n
		// A obra pela metade não derruba a prévia (o formulário calcula enquanto se digita): os campos são cobrados ao salvar.
		for campo := range f {
			if strings.HasPrefix(campo, "obra") {
				delete(f, campo)
			}
		}
		return f.Err()
	})
	return out, err
}

func (s *Service) Criar(ctx context.Context, in NotaServicoInput) (NotaServico, error) {
	if err := perms.Require(ctx, "fiscal.nfse.criar"); err != nil {
		return NotaServico{}, err
	}
	f := apperr.Fields{}
	validarEntrada(in, f)
	if err := f.Err(); err != nil {
		return NotaServico{}, err
	}
	// GRAVA-77: com Idempotency-Key, a resposta perdida devolve o mesmo rascunho e não reserva outro número
	out, repetida, err := idempotencia.Criar(ctx, s.db, func(tx pgx.Tx) (NotaServico, error) {
		return s.criarTx(ctx, tx, in, "manual", nil, nil)
	})
	if err == nil && repetida { // a repetição não passa por criarTx: o acesso à loja da nota é conferido de novo
		err = s.db.Tx(ctx, func(tx pgx.Tx) error { return perms.RequireLoja(ctx, tx, out.LojaID) })
	}
	if err != nil {
		return NotaServico{}, err
	}
	return out, nil
}

// erroInserirNota traduz a falha do INSERT da nota. Só o índice do número vira erro de campo; os índices de nota ativa
// (por venda e por conta a receber) voltam crus para quem chama reconhecer o 23505 e achar a nota que ganhou a corrida.
func erroInserirNota(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && db.ViolouUnica(err) && strings.HasSuffix(pg.ConstraintName, "_ativa_uq") {
		return err
	}
	return db.ConflitoEmCampo(err, "numero", "Já existe uma nota com este número.")
}

func (s *Service) criarTx(ctx context.Context, tx pgx.Tx, in NotaServicoInput, origem string, pedido, lancamento *uuid.UUID) (NotaServico, error) {
	f := apperr.Fields{}
	loja := s.lojaDaNota(ctx, in)
	if err := perms.RequireLoja(ctx, tx, loja); err != nil {
		return NotaServico{}, err
	}
	if in.LojaID != nil {
		if err := confere(ctx, tx, f, "loja_id", "lojas", loja); err != nil {
			return NotaServico{}, err
		}
		if err := f.Err(); err != nil {
			return NotaServico{}, err
		}
	}
	if pedido != nil {
		if err := confere(ctx, tx, f, "pedido_id", "pedidos", *pedido); err != nil {
			return NotaServico{}, err
		}
	}
	n, _, err := s.montar(ctx, tx, loja, in, f)
	if err != nil {
		return NotaServico{}, err
	}
	if err := f.Err(); err != nil {
		return NotaServico{}, err
	}
	n.ID = uuid.Must(uuid.NewV7())
	if n.Numero, err = numeroPara(ctx, tx, loja, n.Serie, n.Ambiente, n.ID, in.Numero); err != nil {
		return NotaServico{}, err
	}
	if err := s.inserir(ctx, tx, n, origem, pedido, lancamento); err != nil {
		return NotaServico{}, erroInserirNota(err)
	}
	if err := audit.Log(ctx, tx, "nota_servico", n.ID, "criada", map[string]any{"numero": n.Numero, "origem": origem}); err != nil {
		return NotaServico{}, err
	}
	out, err := s.lerNota(ctx, tx, n.ID, false)
	out.Informativos = juntarInformativos(out.Informativos, n.Informativos)
	return out, err
}

func (s *Service) Obter(ctx context.Context, id uuid.UUID) (NotaServico, error) {
	if err := perms.Require(ctx, "fiscal.nfse.ver"); err != nil {
		return NotaServico{}, err
	}
	var n NotaServico
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		n, err = s.lerNota(ctx, tx, id, false)
		return err
	})
	return n, err
}

func (s *Service) Atualizar(ctx context.Context, id uuid.UUID, in NotaServicoInput) (NotaServico, error) {
	if err := perms.Require(ctx, "fiscal.nfse.editar"); err != nil {
		return NotaServico{}, err
	}
	var out NotaServico
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		atual, err := s.lerNota(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if err := edicao.Conferir(in.Versao, atual.AtualizadoEm); err != nil {
			return err
		}
		if !atual.Editavel {
			return apperr.Conflict("Esta nota já foi enviada e não pode ser editada.")
		}
		if atual.Status == Reprovada { // voltar a rascunho a torna ativa de novo
			if err := outraAtiva(ctx, tx, atual.PedidoID, atual.ID); err != nil {
				return err
			}
		}
		f := apperr.Fields{}
		validarEntrada(in, f)
		if err := f.Err(); err != nil {
			return err
		}
		in.LojaID = &atual.LojaID // a loja da nota não muda
		n, _, err := s.montar(ctx, tx, atual.LojaID, in, f)
		if err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		n.ID, n.Serie, n.Ambiente = atual.ID, atual.Serie, atual.Ambiente
		n.Numero = atual.Numero
		if in.Numero != nil && *in.Numero > 0 && *in.Numero != atual.Numero {
			if atual.IDDPS != "" {
				return apperr.Invalid(map[string]string{"numero": "Esta nota já foi enviada à Sefin: o número da DPS não é alterado."})
			}
			if n.Numero, err = numeroPara(ctx, tx, atual.LojaID, atual.Serie, atual.Ambiente, atual.ID, in.Numero); err != nil {
				return err
			}
		}
		if err := s.gravarAtualizacao(ctx, tx, n); err != nil {
			return db.ConflitoEmCampo(err, "numero", "Já existe uma nota com este número.")
		}
		if err := audit.Log(ctx, tx, "nota_servico", id, "editada", nil); err != nil {
			return err
		}
		out, err = s.lerNota(ctx, tx, id, false)
		out.Informativos = juntarInformativos(out.Informativos, n.Informativos)
		return err
	})
	return out, err
}

// paraEntrada devolve a nota como entrada de formulário (duplicar).
func (n NotaServico) paraEntrada() NotaServicoInput {
	imp := n.Impostos
	desc := n.DescontarImpostos
	loja := n.LojaID
	obra := n.Obra
	if !n.obraLigada { // desligada depois: a cópia sai sem a obra
		obra = nil
	}
	return NotaServicoInput{Obra: obra,
		LojaID: &loja, Natureza: n.Natureza, MunicipioIncidencia: n.MunicipioIncidencia, MunicipioNome: n.MunicipioNome, LocalPrestacao: n.LocalPrestacao, MunicipioPrestacao: n.MunicipioPrestacao,
		Tomador: n.Tomador, AtividadeID: n.AtividadeID, Descricao: n.Descricao, CodigoTributacao: n.CodigoTributacao, CodigoMunicipal: n.CodigoMunicipal, NBS: n.NBS, IBSCBSIndOp: n.IBSCBSIndOp, IBSCBSClassTrib: n.IBSCBSClassTrib, CNAE: n.CNAE,
		AtividadeDescricao: n.AtividadeDescricao, TipoImunidade: n.TipoImunidade, ProcessoSuspensao: n.ProcessoSuspensao, ValorServicos: n.ValorServicos, Deducoes: n.Deducoes, Descontos: n.Descontos,
		AliquotaISS: n.AliquotaISS, ISSRetido: n.ISSRetido, Impostos: &imp, DescontarImpostos: &desc, Informacoes: n.Informacoes,
	}
}

func (s *Service) Duplicar(ctx context.Context, id uuid.UUID) (NotaServico, error) {
	if err := perms.Require(ctx, "fiscal.nfse.criar"); err != nil {
		return NotaServico{}, err
	}
	var out NotaServico
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		n, err := s.lerNota(ctx, tx, id, false)
		if err != nil {
			return err
		}
		out, err = s.criarTx(ctx, tx, n.paraEntrada(), "manual", nil, nil)
		return err
	})
	return out, err
}

// Excluir apaga rascunhos e notas reprovadas que nunca foram aprovadas. O número da DPS continua reservado.
func (s *Service) Excluir(ctx context.Context, ids []uuid.UUID) (int, error) {
	if err := perms.Require(ctx, "fiscal.nfse.excluir"); err != nil {
		return 0, err
	}
	var total int
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		for _, id := range ids {
			n, err := s.lerNota(ctx, tx, id, true)
			if err != nil {
				return err
			}
			if !n.Editavel {
				return apperr.Conflict(fmt.Sprintf("A nota nº %d já foi enviada e não pode ser excluída. Cancele-a, se for o caso.", n.Numero))
			}
			if _, err := tx.Exec(ctx, `UPDATE notas_servico SET deleted_at = now() WHERE id = $1`, id); err != nil {
				return err
			}
			if err := audit.Log(ctx, tx, "nota_servico", id, "excluida", map[string]any{"numero": n.Numero}); err != nil {
				return err
			}
			total++
		}
		return nil
	})
	return total, err
}

func (s *Service) Eventos(ctx context.Context, id uuid.UUID) ([]audit.Evento, error) {
	if err := perms.Require(ctx, "fiscal.nfse.ver"); err != nil {
		return nil, err
	}
	var ev []audit.Evento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := s.lerNota(ctx, tx, id, false); err != nil {
			return err
		}
		var err error
		ev, err = audit.List(ctx, tx, "nota_servico", id)
		return err
	})
	if ev == nil {
		ev = []audit.Evento{}
	}
	return ev, err
}
