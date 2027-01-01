package notas

import (
	"context"
	"crypto/sha1"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/calendario"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/ibge"
	"nitrous/api/internal/numeracao"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// ---------- Configurações fiscais da loja ----------

type FiscalConfigNFe struct {
	Ambiente              int    `json:"ambiente" enum:"1,2" doc:"1 produção (a nota tem valor fiscal), 2 homologação"`
	Serie                 int    `json:"serie" minimum:"0" maximum:"999"`
	Ultimo                int64  `json:"ultimo" minimum:"0" doc:"Última NF-e emitida: a próxima nota usa o número seguinte"`
	ICMSForaBasePISCOFINS bool   `json:"icms_fora_base_piscofins" doc:"Excluir o ICMS da base do PIS e COFINS"`
	DANFESimplificado     bool   `json:"danfe_simplificado"`
	InfoComplementar      string `json:"info_complementar" maxLength:"2000" doc:"Incluído em toda NF-e emitida"`
}

type FiscalConfigNFCe struct {
	QRVersaoHomologacao *int    `json:"qr_versao_homologacao,omitempty" enum:"2,3" doc:"Versão do QR Code em Homologação. Na gravação, omitir mantém o valor atual"`
	QRVersaoProducao    *int    `json:"qr_versao_producao,omitempty" enum:"2,3" doc:"Versão do QR Code em Produção. Na gravação, omitir mantém o valor atual"`
	Ambiente            int     `json:"ambiente" enum:"1,2"`
	Serie               int     `json:"serie" minimum:"0" maximum:"999"`
	Ultimo              int64   `json:"ultimo" minimum:"0"`
	IDToken             *string `json:"id_token,omitempty" maxLength:"6" doc:"ID do token do ambiente em uso. Na gravação, use de preferência o campo específico do ambiente"`
	IDTokenHomologacao  *string `json:"id_token_homologacao,omitempty" maxLength:"6" doc:"ID do token em Homologação. Omitir preserva o valor, exceto se enviado pelo campo id_token do ambiente em uso"`
	IDTokenProducao     *string `json:"id_token_producao,omitempty" maxLength:"6" doc:"ID do token em Produção. Omitir preserva o valor, exceto se enviado pelo campo id_token do ambiente em uso"`
	InfoComplementar    string  `json:"info_complementar" maxLength:"2000" doc:"Incluído em toda NFC-e emitida"`
}

// FiscalConfigDados é o que se grava; o CSC só entra, nunca sai.
type FiscalConfigDados struct {
	RazaoSocial        string           `json:"razao_social" maxLength:"120"`
	CNPJ               string           `json:"cnpj" doc:"Só números ou com pontuação"`
	Fantasia           string           `json:"fantasia" maxLength:"120"`
	IE                 string           `json:"ie" maxLength:"20" doc:"Inscrição estadual (só números) ou ISENTO"`
	IM                 string           `json:"im" maxLength:"20"`
	CNAE               string           `json:"cnae" maxLength:"7"`
	CRT                int              `json:"crt" enum:"1,2,3" doc:"Regime: 1 Simples Nacional, 2 Simples (excesso de sublimite), 3 regime normal"`
	RegimeLucro        *string          `json:"regime_lucro,omitempty" required:"false" enum:"presumido,real," doc:"Regime de lucro da loja de regime normal (CRT 3), só para o calendário de obrigações: presumido paga IRPJ e CSLL por trimestre (jan, abr, jul, out), real todo mês. Vazio: não informado. Na gravação, omitir mantém o atual; vazio remove o valor"`
	CEP                string           `json:"cep"`
	Logradouro         string           `json:"logradouro" maxLength:"120"`
	Numero             string           `json:"numero" maxLength:"20"`
	Complemento        string           `json:"complemento" maxLength:"60"`
	Bairro             string           `json:"bairro" maxLength:"60"`
	Cidade             string           `json:"cidade" maxLength:"60"`
	UF                 string           `json:"uf" maxLength:"2"`
	CodigoMunicipio    string           `json:"codigo_municipio" doc:"Código IBGE do município (7 dígitos)"`
	Telefone           string           `json:"telefone" maxLength:"20"`
	Email              string           `json:"email" maxLength:"120"`
	NFe                FiscalConfigNFe  `json:"nfe"`
	NFCe               FiscalConfigNFCe `json:"nfce"`
	XMLAutorizados     []string         `json:"xml_autorizados" maxItems:"10" doc:"CPF ou CNPJ de quem pode baixar o XML no portal nacional (o contador); a NF-e aceita no máximo 10"`
	ConsultaAutomatica *bool            `json:"consulta_automatica,omitempty" required:"false" doc:"Consultar automaticamente, periodicamente, as notas emitidas contra o CNPJ da loja (notas de compras). Na gravação, vazio mantém o atual; o padrão é ativado"`
	CienciaAutomatica  *bool            `json:"ciencia_automatica,omitempty" required:"false" doc:"Manifestar automaticamente a «ciência da operação» (210210) das notas de compras recebidas apenas em resumo, na consulta automática (no máximo 20 por execução; nunca confirma nem desconhece). Padrão: desativado. Atenção: a ciência é um ato fiscal enviado à SEFAZ em nome da loja e não pode ser desfeito. Na gravação, vazio mantém o atual"`
	ValorLiquido       *bool            `json:"valor_liquido,omitempty" required:"false" doc:"Informar o valor líquido no XML da NF-e e da NFC-e nas operações elegíveis do regime normal, após confirmação do contador. Padrão: desativado. Omitir mantém o valor salvo"`
	PerfilEmissor      string           `json:"perfil_emissor,omitempty" required:"false" enum:"normal,exclusivo_ibscbs" doc:"Perfil do emissor (NT 2026.007): normal (padrão, com IE e ICMS) ou exclusivo_ibscbs (contribuinte exclusivo de IBS/CBS sem IE: NF-e sem IE nem ICMS, IBS/CBS obrigatório, autorização na SVRS, só NF-e). Desativado por padrão. Na gravação, vazio mantém o atual"`
	EFDObrigatoria     *bool            `json:"efd_obrigatoria,omitempty" required:"false" doc:"Simples Nacional (CRT 1) é dispensado da EFD ICMS/IPI; ative apenas se a UF ou o fisco exigir. Regime normal e Simples com excesso de sublimite sempre escrituram. Omitir mantém o valor salvo"`
	EFDDifalST         *bool            `json:"efd_difal_st,omitempty" required:"false" doc:"Gerar na EFD ICMS/IPI a apuração da ST (E200) e do DIFAL e FCP do destino (C101 e E300). Desativado por padrão; apenas um administrador pode alterar. Omitir mantém o valor salvo"`
	EFDBlocoK          *bool            `json:"efd_bloco_k,omitempty" required:"false" doc:"Informar na EFD ICMS/IPI o estoque escriturado (bloco K, registro K200). Obrigatório para atacadistas (CNAE 462 a 469), salvo dispensa da UF. Desativado por padrão; apenas um administrador pode alterar. Omitir mantém o valor salvo"`
	VincularPagamento  *bool            `json:"vincular_pagamento,omitempty" required:"false" doc:"Informar no XML a vinculação das transações de pagamento iniciadas antes da nota (grupo YC, NT 2026.006). Padrão: desativado; o split payment só se aplica a partir de 2027. Omitir mantém o valor salvo"`
	ContribuinteIS     *bool            `json:"contribuinte_is,omitempty" required:"false" doc:"Loja contribuinte do Imposto Seletivo (LC 214, art. 424). Padrão: falso. Na gravação, omitir mantém o atual. Confirme com o contador"`
	IBSCBSModo         string           `json:"ibscbs_modo,omitempty" required:"false" enum:"nenhum,informativo,emitir" doc:"IBS/CBS (Reforma Tributária) nas notas: nenhum = não calcula; informativo = calcula e exibe, sem incluir no XML; emitir = preenche os grupos IBSCBS da NF-e/NFC-e (só regime normal, CRT 3; exige liberação do contador). Na gravação, vazio mantém o atual"`
	IBSCBSSNPIBS       string           `json:"ibscbs_sn_p_ibs,omitempty" required:"false" doc:"Simples Nacional (a partir de 2027): alíquota efetiva do IBS do PGDAS, em pontos percentuais; vazio: não calcula"`
	IBSCBSSNPCBS       string           `json:"ibscbs_sn_p_cbs,omitempty" required:"false" doc:"Simples Nacional (a partir de 2027): alíquota efetiva da CBS do PGDAS, em pontos percentuais; vazio: não calcula"`
	IBSCBSRegime       *int             `json:"ibscbs_regime,omitempty" required:"false" enum:"0,1,2,3,4" doc:"Regime de apuração do IBS/CBS informado na nota (tpRegimeIBSCBS, NT 2026.005; vai ao XML a partir de 14/12/2026 para 2 a 4 e de 01/01/2027 para 1). 0 = não informa (padrão: regime normal comum, ou Simples sem opção pelo regime regular); 1 = Simples (CRT 1 ou 2) com opção pelo regime regular do IBS/CBS; 2, 3 e 4 = regime normal (CRT 3) com opção pendente pelo Simples (2: CRT 1 sem regime regular; 3: CRT 2 sem regime regular; 4: com regime regular). Dado informado pelo contador. Na gravação, vazio mantém o atual"`
	AtividadeSN        string           `json:"atividade_sn,omitempty" required:"false" enum:"01,02,03,04,90" doc:"Atividade do Simples Nacional de todos os itens (cAtivSN, NT 2026.005; vai ao XML a partir de 14/12/2026 para CRT 1 e 2 e regime normal com opção pendente): 01 revenda de mercadorias ou venda de industrializadas (Anexo I); 02 demais bens sem incidência de ICMS (Anexo I); 03 e 04 industrialização incentivada na Zona Franca de Manaus (Anexo II); 90 operações não tributáveis. Sem padrão: vazio não informa (o cAtivSN só é incluído depois de salvo). Na gravação, vazio mantém o atual"`
}

type FiscalConfigInput struct {
	edicao.Precondicao
	FiscalConfigDados
	// Aceito e ignorado: clientes que devolvem o GET inteiro no PUT continuam funcionando (a versão vai em versao).
	AtualizadoEm         *time.Time       `json:"atualizado_em,omitempty" readOnly:"true" doc:"Ignorado na gravação. Para conferir a versão, envie versao"`
	Numeracoes           []NumeracaoSerie `json:"numeracoes,omitempty" readOnly:"true" doc:"Ignorado na gravação (vem do GET): o contador de cada série é salvo por nfe.ultimo e nfce.ultimo"`
	NFeUltimoOriginal    *int64           `json:"nfe_ultimo_original,omitempty" minimum:"0" doc:"Último número carregado para o ambiente de NF-e enviado"`
	NFCeUltimoOriginal   *int64           `json:"nfce_ultimo_original,omitempty" minimum:"0" doc:"Último número carregado para o ambiente de NFC-e enviado"`
	CSC                  string           `json:"csc,omitempty" required:"false" maxLength:"64" doc:"CSC do ambiente em uso. Só gravação: vazio mantém o atual"`
	LimparCSC            bool             `json:"limpar_csc,omitempty" required:"false"`
	CSCHomologacao       string           `json:"csc_homologacao,omitempty" maxLength:"64" doc:"CSC de Homologação. Só gravação: vazio mantém o atual"`
	CSCProducao          string           `json:"csc_producao,omitempty" maxLength:"64" doc:"CSC de Produção. Só gravação: vazio mantém o atual"`
	LimparCSCHomologacao bool             `json:"limpar_csc_homologacao,omitempty"`
	LimparCSCProducao    bool             `json:"limpar_csc_producao,omitempty"`
	LimparAtividadeSN    bool             `json:"limpar_atividade_sn,omitempty" required:"false" doc:"Exclui a atividade do Simples quando atividade_sn não é enviada. A nota é emitida sem cAtivSN"`
}

type CertificadoFiscal struct {
	AtualizadoEm   time.Time `json:"atualizado_em"`
	Tipo           string    `json:"tipo"`
	Titular        string    `json:"titular"`
	Documento      string    `json:"documento" sensivel:"pessoal"`
	ValidoDe       time.Time `json:"valido_de"`
	ValidoAte      time.Time `json:"valido_ate"`
	Impressao      string    `json:"impressao" doc:"SHA-1 do certificado, para conferir qual está instalado"`
	Situacao       string    `json:"situacao" enum:"valido,vencendo,vencido"`
	DiasParaVencer int       `json:"dias_para_vencer"`
	EnviadoPor     string    `json:"enviado_por"`
	EnviadoEm      time.Time `json:"enviado_em"`
}

type NumeracaoFiscalAmbientes struct {
	NFeProducao     int64 `json:"nfe_producao"`
	NFeHomologacao  int64 `json:"nfe_homologacao"`
	NFCeProducao    int64 `json:"nfce_producao"`
	NFCeHomologacao int64 `json:"nfce_homologacao"`
}

type FiscalConfig struct {
	QRVersaoTravada int                      `json:"qr_versao_travada" readOnly:"true" enum:"0,2,3" doc:"Versão do QR Code forçada pelo servidor (0 = sem trava)"`
	AtualizadoEm    time.Time                `json:"atualizado_em"`
	Numeracao       NumeracaoFiscalAmbientes `json:"numeracao" doc:"Últimos números da série configurada, separados por ambiente; ultimo em nfe/nfce refere-se ao ambiente selecionado"`
	Numeracoes      []NumeracaoSerie         `json:"numeracoes" doc:"Último número de cada série já usada (por modelo e ambiente). Alterar a série ou o ambiente retoma o contador próprio correspondente"`
	FiscalConfigDados
	LojaID                 uuid.UUID          `json:"loja_id"`
	LojaNome               string             `json:"loja_nome"`
	CSCDefinido            bool               `json:"csc_definido" doc:"Há um CSC armazenado no ambiente em uso (nunca é retornado)"`
	CSCDefinidoHomologacao bool               `json:"csc_definido_homologacao" readOnly:"true"`
	CSCDefinidoProducao    bool               `json:"csc_definido_producao" readOnly:"true"`
	Certificado            *CertificadoFiscal `json:"certificado" doc:"Vazio se não há certificado enviado ou se você não pode ver o certificado"`
	Pendencias             []string           `json:"pendencias" doc:"Dados pendentes para emitir notas nesta loja"`
	AvisosPerfil           []string           `json:"avisos_perfil,omitempty" readOnly:"true" doc:"Avisos do perfil de emissor que não impedem a emissão (por exemplo, a lista oficial de CFOP do contribuinte exclusivo ainda pendente)"`
	AvisosVirada           []string           `json:"avisos_virada,omitempty" readOnly:"true" doc:"O que a loja ainda precisa fazer para a virada de 2027 (IBS e CBS na nota); não bloqueia a emissão"`

	transporteRetencoes bool // chave da empresa (RecursosNFe), lida junto para a emissão conferir
}

var (
	reIE       = regexp.MustCompile(`^(\d{2,14}|ISENTO)$`)
	reCNPJNoCN = regexp.MustCompile(`\b(\d{14}|[0-9A-Z]{12}\d{2})\b`)
)

func (s *Service) lojaAlvo(ctx context.Context, id uuid.UUID) uuid.UUID {
	if id == uuid.Nil {
		return authctx.Atual(ctx).LojaID
	}
	return id
}

func garantirFiscalLoja(ctx context.Context, tx pgx.Tx, loja uuid.UUID) error {
	var ok, temFiscal bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM lojas WHERE id = $1), EXISTS(SELECT 1 FROM fiscal_lojas WHERE loja_id = $1)`, loja).Scan(&ok, &temFiscal); err != nil {
		return err
	}
	if !ok {
		return apperr.NotFound("Loja")
	}
	if temFiscal { // sem gravar à toa: a leitura da nota também passa por aqui em transação só de leitura (CD-17)
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO fiscal_lojas (tenant_id, loja_id) VALUES (app_tenant(), $1) ON CONFLICT DO NOTHING`, loja)
	return err
}

func lerConfig(ctx context.Context, tx pgx.Tx, loja uuid.UUID, comCert bool) (FiscalConfig, error) {
	if err := garantirFiscalLoja(ctx, tx, loja); err != nil {
		return FiscalConfig{}, err
	}
	var c FiscalConfig
	c.LojaID = loja
	var consultaAuto, cienciaAuto bool
	var regime int
	var contribuinteIS, valorLiquido, vincularPagamento, efdObrigatoria, efdDifalST, efdBlocoK bool
	var regimeLucro string
	err := tx.QueryRow(ctx, `SELECT l.nome, coalesce(l.razao_social,''), coalesce(l.cnpj,''), f.fantasia, f.ie, f.im, f.cnae, f.crt::int, f.regime_lucro, f.cep, f.logradouro, f.numero, f.complemento,
			f.bairro, f.cidade, f.uf, f.codigo_municipio, f.telefone, f.email,
			f.nfe_ambiente::int, f.nfe_serie, f.nfe_icms_fora_base_piscofins, f.nfe_danfe_simplificado, f.nfe_info_complementar,
			f.nfce_ambiente::int, f.nfce_serie, f.nfce_id_token_homologacao, f.nfce_id_token_producao, f.nfce_info_complementar, f.nfce_csc_cifrado_homologacao IS NOT NULL, f.nfce_csc_cifrado_producao IS NOT NULL, f.nfce_qr_versao_homologacao, f.nfce_qr_versao_producao, f.xml_autorizados, f.consulta_automatica, f.ciencia_automatica,
			f.ibscbs_modo, coalesce(f.ibscbs_sn_p_ibs::text,''), coalesce(f.ibscbs_sn_p_cbs::text,''), f.ibscbs_regime::int, coalesce(f.cativ_sn,''), f.contribuinte_is, f.valor_liquido, f.vincular_pagamento, f.perfil_emissor, f.efd_obrigatoria, f.efd_difal_st, f.efd_bloco_k, l.updated_at,
			coalesce((SELECT t.nfe_transporte_retencoes FROM tenant_config t), false)
		FROM lojas l JOIN fiscal_lojas f ON f.loja_id = l.id WHERE l.id = $1`, loja).Scan(
		&c.LojaNome, &c.RazaoSocial, &c.CNPJ, &c.Fantasia, &c.IE, &c.IM, &c.CNAE, &c.CRT, &regimeLucro, &c.CEP, &c.Logradouro, &c.Numero, &c.Complemento,
		&c.Bairro, &c.Cidade, &c.UF, &c.CodigoMunicipio, &c.Telefone, &c.Email,
		&c.NFe.Ambiente, &c.NFe.Serie, &c.NFe.ICMSForaBasePISCOFINS, &c.NFe.DANFESimplificado, &c.NFe.InfoComplementar,
		&c.NFCe.Ambiente, &c.NFCe.Serie, &c.NFCe.IDTokenHomologacao, &c.NFCe.IDTokenProducao, &c.NFCe.InfoComplementar, &c.CSCDefinidoHomologacao, &c.CSCDefinidoProducao, &c.NFCe.QRVersaoHomologacao, &c.NFCe.QRVersaoProducao, &c.XMLAutorizados, &consultaAuto, &cienciaAuto,
		&c.IBSCBSModo, &c.IBSCBSSNPIBS, &c.IBSCBSSNPCBS, &regime, &c.AtividadeSN, &contribuinteIS, &valorLiquido, &vincularPagamento, &c.PerfilEmissor, &efdObrigatoria, &efdDifalST, &efdBlocoK, &c.AtualizadoEm, &c.transporteRetencoes)
	if err != nil {
		return c, err
	}
	if err := preencherNumeracao(ctx, tx, loja, &c); err != nil {
		return c, err
	}
	c.CodigoMunicipio = codigoMunicipioPorLocal(c.CodigoMunicipio, c.Cidade, c.UF)
	tokenAtivo := c.NFCe.tokenCSC(c.NFCe.Ambiente)
	c.NFCe.IDToken = &tokenAtivo
	c.CSCDefinido = c.temCSC(c.NFCe.Ambiente)
	c.IBSCBSRegime = &regime
	c.ContribuinteIS = &contribuinteIS
	c.RegimeLucro = &regimeLucro
	c.ValorLiquido = &valorLiquido
	c.VincularPagamento = &vincularPagamento
	c.EFDObrigatoria = &efdObrigatoria
	c.EFDDifalST = &efdDifalST
	c.EFDBlocoK = &efdBlocoK
	c.ConsultaAutomatica = &consultaAuto
	c.CienciaAutomatica = &cienciaAuto
	if c.XMLAutorizados == nil {
		c.XMLAutorizados = []string{}
	}
	if comCert {
		var ct CertificadoFiscal
		err := tx.QueryRow(ctx, `SELECT tipo, titular, documento, valido_de, valido_ate, impressao, coalesce(enviado_por,''), created_at FROM fiscal_certificados WHERE loja_id = $1`, loja).Scan(
			&ct.Tipo, &ct.Titular, &ct.Documento, &ct.ValidoDe, &ct.ValidoAte, &ct.Impressao, &ct.EnviadoPor, &ct.EnviadoEm)
		if err == nil {
			ct.AtualizadoEm = c.AtualizadoEm
			ct.Situacao, ct.DiasParaVencer = fiscal.SituacaoDoCertificado(ct.ValidoAte, time.Now())
			c.Certificado = &ct
		} else if err != pgx.ErrNoRows {
			return c, err
		}
	}
	c.Pendencias = pendenciasConfig(c)
	c.AvisosPerfil = avisosPerfil(c)
	return c, nil
}

// avisarVirada preenche os avisos da configuração devolvida à pessoa, na data do relógio da emissão (o que decide as regras da nota).
func (s *Service) avisarVirada(c *FiscalConfig) {
	c.AvisosVirada = avisosVirada(*c, s.agoraDaEmissao())
}

func pendenciasConfig(c FiscalConfig) []string {
	p := []string{}
	add := func(ok bool, msg string) {
		if !ok {
			p = append(p, msg)
		}
	}
	add(br.ValidCNPJ(c.CNPJ), "CNPJ da loja")
	add(strings.TrimSpace(c.RazaoSocial) != "", "Razão social")
	add(c.IE != "" || c.PerfilEmissor == PerfilExclusivoIBSCBS, "Inscrição estadual (ou ISENTO)")
	add(c.Logradouro != "" && c.Numero != "" && c.Bairro != "" && c.Cidade != "" && len(br.Digits(c.CEP)) == 8, "Endereço completo da loja")
	add(c.UF != "", "UF da loja")
	add(len(c.CodigoMunicipio) == 7, "Código IBGE do município")
	return p
}

func (s *Service) ObterConfig(ctx context.Context, lojaID uuid.UUID) (FiscalConfig, error) {
	if err := perms.Require(ctx, "fiscal.auxiliares.ver|fiscal.notas.ver|fiscal.notas.criar"); err != nil {
		return FiscalConfig{}, err
	}
	var c FiscalConfig
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := perms.LojaAlvo(ctx, tx, lojaID)
		if err != nil {
			return err
		}
		c, err = lerConfig(ctx, tx, loja, perms.Has(ctx, "fiscal.certificado.ver"))
		return err
	})
	c.QRVersaoTravada = s.configEmissao().NFCeQRVersaoTravada
	if err == nil {
		s.avisarVirada(&c)
	}
	return c, err
}

// codigoMunicipioPorLocal completa o código IBGE da loja pela cidade e UF quando ele ficou vazio (IBGE-01).
func codigoMunicipioPorLocal(codigo, cidade, uf string) string {
	if codigo != "" {
		return codigo
	}
	return ibge.Preencher(uf, cidade)
}

// normalizarLocalFiscal aplica a normalização e as conferências de IM, CNAE, CEP, UF e código IBGE que a
// configuração fiscal e os dados da empresa compartilham (CNAE e CEP só com números; UF em maiúsculas).
// Texto sem nenhum número é erro do campo, para não apagar em silêncio o que estava gravado; em branco continua valendo.
func normalizarLocalFiscal(f apperr.Fields, im, cnae, cep, uf, ibge string) (string, string, string, string, string) {
	numeros := func(campo, v string, tamanho int, msg string) string {
		d := br.Digits(v)
		if strings.TrimSpace(v) != "" && len(d) != tamanho {
			f.Add(campo, msg)
		}
		return d
	}
	im = strings.TrimSpace(im)
	cnae = numeros("cnae", cnae, 7, "O CNAE tem 7 números.")
	cep = numeros("cep", cep, 8, "O CEP tem 8 números.")
	uf = strings.ToUpper(strings.TrimSpace(uf))
	if uf != "" && !br.UFValida(uf) {
		f.Add("uf", "Estado inválido.")
	}
	ibge = numeros("codigo_municipio", ibge, 7, "O código IBGE do município tem 7 números.")
	return im, cnae, cep, uf, ibge
}

func (s *Service) SalvarConfig(ctx context.Context, lojaID uuid.UUID, in FiscalConfigInput) (FiscalConfig, error) {
	if err := perms.Require(ctx, "fiscal.auxiliares.editar"); err != nil {
		return FiscalConfig{}, err
	}
	f := apperr.Fields{}
	in.CNPJ = br.DocCNPJ(in.CNPJ)
	if in.CNPJ != "" && !br.ValidCNPJ(in.CNPJ) {
		f.Add("cnpj", "CNPJ inválido.")
	}
	in.IE = strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(in.IE), ".", ""), "-", ""))
	if in.IE != "" && !reIE.MatchString(in.IE) {
		f.Add("ie", "Informe só números ou ISENTO.")
	}
	in.IM, in.CNAE, in.CEP, in.UF, in.CodigoMunicipio = normalizarLocalFiscal(f, in.IM, in.CNAE, in.CEP, in.UF, in.CodigoMunicipio)
	in.CodigoMunicipio = codigoMunicipioPorLocal(in.CodigoMunicipio, in.Cidade, in.UF)
	for campo, versao := range map[string]*int{"nfce.qr_versao_homologacao": in.NFCe.QRVersaoHomologacao, "nfce.qr_versao_producao": in.NFCe.QRVersaoProducao} {
		if versao != nil && *versao != 2 && *versao != 3 {
			f.Add(campo, "Escolha a versão 2 ou 3.")
		}
	}
	if in.PerfilEmissor != "" && !PerfilEmissorValido(in.PerfilEmissor) {
		f.Add("perfil_emissor", "Escolha normal ou exclusivo_ibscbs.")
	}
	switch in.IBSCBSModo {
	case "", "nenhum", "informativo":
	case "emitir":
		if in.CRT < 1 || in.CRT > 3 {
			f.Add("ibscbs_modo", msgEmitirRegimes)
		}
	default:
		f.Add("ibscbs_modo", "Escolha nenhum, informativo ou emitir.")
	}
	for campo, v := range map[string]*string{"ibscbs_sn_p_ibs": &in.IBSCBSSNPIBS, "ibscbs_sn_p_cbs": &in.IBSCBSSNPCBS} {
		validarAliquotaSN(f, campo, v)
	}
	validarSimplesRTC(f, in.IBSCBSRegime, in.AtividadeSN)
	validarRegimeLucro(f, in.CRT, in.RegimeLucro)
	docs := []string{}
	for i, d := range in.XMLAutorizados {
		d = br.Doc(d)
		if d == "" {
			continue
		}
		if !br.ValidDoc(d) {
			f.Add(fmt.Sprintf("xml_autorizados[%d]", i), "CPF ou CNPJ inválido.")
		}
		docs = append(docs, d)
	}
	if err := f.Err(); err != nil {
		return FiscalConfig{}, err
	}
	loja := s.lojaAlvo(ctx, lojaID)
	var out FiscalConfig
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		if err := edicao.ConferirLoja(ctx, tx, loja, in.Versao); err != nil {
			return err
		}
		antes, err := configParaAtualizar(ctx, tx, loja)
		if err != nil {
			return err
		}
		credenciais := in.credenciaisCSC(antes.NFCe, f)
		if err := f.Err(); err != nil {
			return err
		}
		trava := s.configEmissao().NFCeQRVersaoTravada
		if in.NFCe.QRVersaoHomologacao == nil {
			in.NFCe.QRVersaoHomologacao = antes.NFCe.QRVersaoHomologacao
		}
		if in.NFCe.QRVersaoProducao == nil {
			in.NFCe.QRVersaoProducao = antes.NFCe.QRVersaoProducao
		}
		if err := validarCSCAoSalvar(antes, in.NFCe, trava, credenciais); err != nil {
			return err
		}
		// X-53: o contador é da série e do ambiente escolhidos; trocar um deles não mexe nos outros contadores.
		for _, numero := range []struct {
			modelo, serie, ambiente int
			enviado                 int64
			original                *int64
		}{
			{NFe, in.NFe.Serie, in.NFe.Ambiente, in.NFe.Ultimo, in.NFeUltimoOriginal},
			{NFCe, in.NFCe.Serie, in.NFCe.Ambiente, in.NFCe.Ultimo, in.NFCeUltimoOriginal},
		} {
			erros, err := aplicarUltimoConfig(ctx, tx, loja, numero.modelo, numero.serie, numero.ambiente, numero.enviado, numero.original)
			if err != nil {
				return err
			}
			for campo, msg := range erros {
				f.Add(campo, msg)
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		if err := numeracao.ValidarCNPJLoja(ctx, tx, loja, in.CNPJ); err != nil {
			return err
		}
		// SPED-55: a apuração do DIFAL e da ST muda o arquivo fiscal entregue; só um administrador liga ou desliga.
		if in.EFDDifalST != nil && (antes.EFDDifalST == nil || *in.EFDDifalST != *antes.EFDDifalST) && !perms.Has(ctx, "*") {
			return apperr.Forbidden("Somente um administrador pode ativar ou desativar a apuração do DIFAL e da ST na EFD.")
		}
		if in.EFDBlocoK != nil && (antes.EFDBlocoK == nil || *in.EFDBlocoK != *antes.EFDBlocoK) && !perms.Has(ctx, "*") {
			return apperr.Forbidden("Somente um administrador pode ativar ou desativar o estoque (bloco K) na EFD.")
		}
		// Regime do IBS/CBS (NT 2026.005): vazio mantém o atual; o valor efetivo tem de combinar com o CRT novo.
		modo := antes.IBSCBSModo
		if in.IBSCBSModo != "" {
			modo = in.IBSCBSModo
		}
		perfil := antes.PerfilEmissor
		if in.PerfilEmissor != "" {
			perfil = in.PerfilEmissor
		}
		if perfil == PerfilExclusivoIBSCBS {
			crtEfetivo := in.CRT
			if crtEfetivo == 0 {
				crtEfetivo = antes.CRT
			}
			if crtEfetivo != 3 {
				return apperr.Invalid(map[string]string{"perfil_emissor": "O contribuinte exclusivo de IBS/CBS só existe no regime normal (CRT 3). Altere o perfil para «normal» antes de alterar o regime."})
			}
			if modo != modoEmitir {
				return apperr.Invalid(map[string]string{"perfil_emissor": "O contribuinte exclusivo de IBS/CBS precisa do IBS/CBS em «emitir»: o grupo IBSCBS é obrigatório na NF-e (rejeição 162)."})
			}
			cnpjEfetivo := in.CNPJ // a gravação usa o CNPJ enviado; vazio apagaria o da loja
			if cnpjEfetivo == "" || !br.ValidCNPJ(cnpjEfetivo) {
				return apperr.Invalid(map[string]string{"cnpj": "O contribuinte exclusivo de IBS/CBS sem IE precisa de CNPJ (rejeições 157 e 158)."})
			}
		}
		regime, atividade, err := resolverSimplesRTC(antes, in.CRT, modo, in.IBSCBSRegime, in.AtividadeSN, in.LimparAtividadeSN)
		if err != nil {
			return err
		}
		if erros := conferirEmitirSimples(in.CRT, modo, in.IBSCBSSNPIBS, in.IBSCBSSNPCBS, atividade); len(erros) > 0 {
			return apperr.Invalid(erros)
		}
		if _, err := tx.Exec(ctx, `UPDATE lojas SET razao_social = NULLIF($2,''), cnpj = NULLIF($3,'') WHERE id = $1`, loja, strings.TrimSpace(in.RazaoSocial), in.CNPJ); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE fiscal_lojas SET fantasia=$2, ie=$3, im=$4, cnae=$5, crt=$6, cep=$7, logradouro=$8, numero=$9, complemento=$10, bairro=$11, cidade=$12, uf=$13,
				codigo_municipio=$14, telefone=$15, email=$16, nfe_ambiente=$17::smallint, nfe_serie=$18, nfe_icms_fora_base_piscofins=$19, nfe_danfe_simplificado=$20,
				nfe_info_complementar=$21, nfce_ambiente=$22::smallint, nfce_serie=$23, nfce_id_token_homologacao=coalesce($24, nfce_id_token_homologacao), nfce_id_token_producao=coalesce($36, nfce_id_token_producao), nfce_info_complementar=$25, xml_autorizados=$26, consulta_automatica=coalesce($27, consulta_automatica), ibscbs_modo=coalesce(nullif($28,''), ibscbs_modo), ibscbs_sn_p_ibs=nullif($29,'')::numeric, ibscbs_sn_p_cbs=nullif($30,'')::numeric, ibscbs_regime=$31::smallint, cativ_sn=nullif($32,''), contribuinte_is=coalesce($33, contribuinte_is), nfce_qr_versao_homologacao=$34, nfce_qr_versao_producao=$35, valor_liquido=coalesce($37, valor_liquido), vincular_pagamento=coalesce($38, vincular_pagamento), perfil_emissor=coalesce(nullif($39,''), perfil_emissor), regime_lucro=coalesce($40, regime_lucro), ciencia_automatica=coalesce($41, ciencia_automatica), efd_obrigatoria=coalesce($42, efd_obrigatoria), efd_difal_st=coalesce($43, efd_difal_st), efd_bloco_k=coalesce($44, efd_bloco_k), updated_at=now()
			WHERE loja_id = $1`,
			loja, strings.TrimSpace(in.Fantasia), in.IE, in.IM, in.CNAE, in.CRT, in.CEP, strings.TrimSpace(in.Logradouro), strings.TrimSpace(in.Numero), strings.TrimSpace(in.Complemento),
			strings.TrimSpace(in.Bairro), strings.TrimSpace(in.Cidade), in.UF, in.CodigoMunicipio, strings.TrimSpace(in.Telefone), strings.TrimSpace(in.Email),
			in.NFe.Ambiente, in.NFe.Serie, in.NFe.ICMSForaBasePISCOFINS, in.NFe.DANFESimplificado, strings.TrimSpace(in.NFe.InfoComplementar),
			in.NFCe.Ambiente, in.NFCe.Serie, credenciais[2].token, strings.TrimSpace(in.NFCe.InfoComplementar), docs, in.ConsultaAutomatica, in.IBSCBSModo, in.IBSCBSSNPIBS, in.IBSCBSSNPCBS, regime, atividade, in.ContribuinteIS, in.NFCe.QRVersaoHomologacao, in.NFCe.QRVersaoProducao, credenciais[1].token, in.ValorLiquido, in.VincularPagamento, in.PerfilEmissor, in.RegimeLucro, in.CienciaAutomatica, in.EFDObrigatoria, in.EFDDifalST, in.EFDBlocoK); err != nil {
			return err
		}
		if in.CRT != antes.CRT {
			if err := DesfazerIBSCBSProducao(ctx, tx, loja); err != nil {
				return err
			}
		}
		for ambiente, credencial := range credenciais {
			if err := s.salvarCSC(ctx, tx, loja, ambiente, credencial); err != nil {
				return err
			}
		}
		// Nunca vai CSC, senha nem arquivo para o histórico: só o que mudou de forma não sensível.
		dados := map[string]any{"loja": loja}
		if antes.NFe.Ambiente != in.NFe.Ambiente {
			dados["nfe_ambiente"] = in.NFe.Ambiente
		}
		if antes.NFCe.Ambiente != in.NFCe.Ambiente {
			dados["nfce_ambiente"] = in.NFCe.Ambiente
		}
		for ambiente, credencial := range credenciais {
			if credencial.csc != "" || credencial.limpar {
				dados[credencial.campoCSC] = "alterado"
			}
			if credencial.token != nil && *credencial.token != antes.NFCe.tokenCSC(ambiente) {
				dados["id_token_"+sufixoAmbienteCSC(ambiente)] = "alterado"
			}
		}
		if *antes.NFCe.QRVersaoHomologacao != *in.NFCe.QRVersaoHomologacao {
			dados["qr_versao_homologacao"] = *in.NFCe.QRVersaoHomologacao
		}
		if *antes.NFCe.QRVersaoProducao != *in.NFCe.QRVersaoProducao {
			dados["qr_versao_producao"] = *in.NFCe.QRVersaoProducao
		}
		if in.IBSCBSModo != "" && antes.IBSCBSModo != in.IBSCBSModo {
			dados["ibscbs_modo"] = in.IBSCBSModo
		}
		auditarSimplesRTC(dados, antes, regime, atividade)
		if in.ValorLiquido != nil && *in.ValorLiquido != *antes.ValorLiquido {
			dados["valor_liquido"] = *in.ValorLiquido
		}
		if in.EFDObrigatoria != nil && antes.EFDObrigatoria != nil && *in.EFDObrigatoria != *antes.EFDObrigatoria {
			dados["efd_obrigatoria"] = *in.EFDObrigatoria
		}
		if in.EFDDifalST != nil && antes.EFDDifalST != nil && *in.EFDDifalST != *antes.EFDDifalST {
			dados["efd_difal_st"] = *in.EFDDifalST
		}
		if in.EFDBlocoK != nil && antes.EFDBlocoK != nil && *in.EFDBlocoK != *antes.EFDBlocoK {
			dados["efd_bloco_k"] = *in.EFDBlocoK
		}
		if in.VincularPagamento != nil && *in.VincularPagamento != *antes.VincularPagamento {
			dados["vincular_pagamento"] = *in.VincularPagamento
		}
		if in.PerfilEmissor != "" && in.PerfilEmissor != antes.PerfilEmissor {
			dados["perfil_emissor"] = in.PerfilEmissor
		}
		if in.RegimeLucro != nil && *in.RegimeLucro != *antes.RegimeLucro {
			dados["regime_lucro"] = *in.RegimeLucro
		}
		if in.ContribuinteIS != nil && *in.ContribuinteIS != *antes.ContribuinteIS {
			dados["contribuinte_is"] = *in.ContribuinteIS
		}
		if in.ConsultaAutomatica != nil && antes.ConsultaAutomatica != nil && *in.ConsultaAutomatica != *antes.ConsultaAutomatica {
			dados["consulta_automatica"] = *in.ConsultaAutomatica
		}
		if in.CienciaAutomatica != nil && antes.CienciaAutomatica != nil && *in.CienciaAutomatica != *antes.CienciaAutomatica {
			dados["ciencia_automatica"] = *in.CienciaAutomatica
		}
		if err := audit.Log(ctx, tx, "fiscal_loja", loja, "configuracao_salva", dados); err != nil {
			return err
		}
		out, err = lerConfig(ctx, tx, loja, perms.Has(ctx, "fiscal.certificado.ver"))
		out.QRVersaoTravada = trava
		s.avisarVirada(&out)
		return err
	})
	return out, err
}

// SimplesRTCInput atualiza só os campos compartilhados pela NF-e e pela NFC-e.
type SimplesRTCInput struct {
	Regime          *int    `json:"ibscbs_regime,omitempty" jsonschema:"0 não informa, 1 Simples com regime regular, 2/3/4 Simples pendente (CRT 3); omita para preservar"`
	Atividade       string  `json:"atividade_sn,omitempty" jsonschema:"Código 01, 02, 03, 04 ou 90; omita para preservar"`
	LimparAtividade bool    `json:"limpar_atividade_sn,omitempty" jsonschema:"Exclui a atividade quando atividade_sn não é enviada"`
	RegimeLucro     *string `json:"regime_lucro,omitempty" jsonschema:"presumido ou real (loja de regime normal, para o calendário de obrigações); string vazia remove; omita para preservar"`
}

// validarRegimeLucro confere o regime de lucro enviado (HTTP e MCP usam o mesmo service): só presumido, real ou vazio, e só para o
// regime normal (CRT 3); em outro CRT só o vazio (limpar) é aceito, para o calendário não esconder obrigação do Simples.
func validarRegimeLucro(f apperr.Fields, crt int, v *string) {
	switch {
	case v == nil:
	case !calendario.LucroValido(*v):
		f.Add("regime_lucro", "Escolha presumido, real ou deixe vazio (não informado).")
	case *v != "" && crt != 3:
		f.Add("regime_lucro", "O regime de lucro só vale para o regime normal (CRT 3).")
	}
}

func (s *Service) SalvarSimplesRTC(ctx context.Context, lojaID uuid.UUID, in SimplesRTCInput) (FiscalConfig, error) {
	if err := perms.Require(ctx, "fiscal.auxiliares.editar"); err != nil {
		return FiscalConfig{}, err
	}
	f := apperr.Fields{}
	validarSimplesRTC(f, in.Regime, in.Atividade)
	if err := f.Err(); err != nil {
		return FiscalConfig{}, err
	}
	loja := s.lojaAlvo(ctx, lojaID)
	var out FiscalConfig
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		if err := edicao.ConferirLoja(ctx, tx, loja, nil); err != nil {
			return err
		}
		antes, err := configParaAtualizar(ctx, tx, loja)
		if err != nil {
			return err
		}
		f := apperr.Fields{}
		validarRegimeLucro(f, antes.CRT, in.RegimeLucro)
		if err := f.Err(); err != nil {
			return err
		}
		regime, atividade, err := resolverSimplesRTC(antes, antes.CRT, antes.IBSCBSModo, in.Regime, in.Atividade, in.LimparAtividade)
		if err != nil {
			return err
		}
		if erros := conferirEmitirSimples(antes.CRT, antes.IBSCBSModo, antes.IBSCBSSNPIBS, antes.IBSCBSSNPCBS, atividade); len(erros) > 0 {
			return apperr.Invalid(erros)
		}
		if _, err := tx.Exec(ctx, `UPDATE fiscal_lojas SET ibscbs_regime=$2, cativ_sn=nullif($3,''), regime_lucro=coalesce($4, regime_lucro), updated_at=now() WHERE loja_id=$1`, loja, regime, atividade, in.RegimeLucro); err != nil {
			return err
		}
		dados := map[string]any{"loja": loja}
		auditarSimplesRTC(dados, antes, regime, atividade)
		if in.RegimeLucro != nil && *in.RegimeLucro != *antes.RegimeLucro {
			dados["regime_lucro"] = *in.RegimeLucro
		}
		if err := audit.Log(ctx, tx, "fiscal_loja", loja, "configuracao_salva", dados); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE lojas SET updated_at=updated_at WHERE id=$1`, loja); err != nil {
			return err
		}
		out, err = lerConfig(ctx, tx, loja, false)
		out.QRVersaoTravada = s.configEmissao().NFCeQRVersaoTravada
		s.avisarVirada(&out)
		return err
	})
	return out, err
}

func configParaAtualizar(ctx context.Context, tx pgx.Tx, loja uuid.UUID) (FiscalConfig, error) {
	if err := perms.RequireLoja(ctx, tx, loja); err != nil {
		return FiscalConfig{}, err
	}
	if err := garantirFiscalLoja(ctx, tx, loja); err != nil {
		return FiscalConfig{}, err
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM fiscal_lojas WHERE loja_id=$1 FOR UPDATE`, loja); err != nil {
		return FiscalConfig{}, err
	}
	return lerConfig(ctx, tx, loja, false)
}

func validarSimplesRTC(f apperr.Fields, regime *int, atividade string) {
	if regime != nil && (*regime < 0 || *regime > 4) {
		f.Add("ibscbs_regime", "Escolha 0, 1, 2, 3 ou 4.")
	}
	if atividade != "" && !fiscal.AtividadeSNValida(atividade) {
		f.Add("atividade_sn", "Escolha 01, 02, 03, 04 ou 90.")
	}
}

func resolverSimplesRTC(antes FiscalConfig, crt int, modo string, regimeNovo *int, atividadeNova string, limpar bool) (int, string, error) {
	regime := *antes.IBSCBSRegime
	if regimeNovo != nil {
		regime = *regimeNovo
	}
	if erros := conferirRegimeIBSCBS(crt, regime, modo); len(erros) > 0 {
		return 0, "", apperr.Invalid(erros)
	}
	atividade := antes.AtividadeSN
	if atividadeNova != "" {
		atividade = atividadeNova
	} else if limpar {
		atividade = ""
	}
	return regime, atividade, nil
}

func auditarSimplesRTC(dados map[string]any, antes FiscalConfig, regime int, atividade string) {
	if regime != *antes.IBSCBSRegime {
		dados["ibscbs_regime"] = regime
	}
	if atividade != antes.AtividadeSN {
		dados["atividade_sn"] = atividade
	}
}

// ---------- Certificado A1 ----------

type CertificadoInput struct {
	edicao.Precondicao
	Arquivo []byte `json:"arquivo" doc:"Arquivo .pfx ou .p12 do certificado A1, em base64"`
	Senha   string `json:"senha" maxLength:"200" doc:"Senha do certificado. Não é devolvida nem registrada"`
}

// contextoSegredo amarra o texto cifrado ao tenant e à loja (um texto copiado para outra linha não abre).
func contextoSegredo(ctx context.Context, loja uuid.UUID, campo string) string {
	return authctx.Atual(ctx).TenantID.String() + "/" + loja.String() + "/" + campo
}

func (s *Service) EnviarCertificado(ctx context.Context, lojaID uuid.UUID, in CertificadoInput) (CertificadoFiscal, error) {
	if err := perms.Require(ctx, "fiscal.certificado.editar"); err != nil {
		return CertificadoFiscal{}, err
	}
	if espera, ok := s.certificadoLimite.Permitir(authctx.Atual(ctx).TenantID.String() + "/" + authctx.Atual(ctx).UserID.String()); !ok {
		return CertificadoFiscal{}, apperr.TooManyRequests("Muitos envios de certificado. Aguarde um minuto e tente novamente.", espera)
	}
	if s.cofre == nil {
		return CertificadoFiscal{}, apperr.InvalidMsg("O servidor não possui a chave de criptografia dos certificados (NITROUS_FISCAL_KEY). Avise o administrador.")
	}
	if len(in.Arquivo) == 0 {
		return CertificadoFiscal{}, apperr.Invalid(map[string]string{"arquivo": "Envie o arquivo do certificado (.pfx ou .p12)."})
	}
	if len(in.Arquivo) > 512<<10 {
		return CertificadoFiscal{}, apperr.Invalid(map[string]string{"arquivo": "O arquivo é grande demais para um certificado A1."})
	}
	//bytes:ok a senha do certificado é um segredo: vale o tamanho em bytes que o leitor do PFX recebe
	if len(in.Senha) > 200 {
		return CertificadoFiscal{}, apperr.Invalid(map[string]string{"senha": "A senha deve ter até 200 caracteres."})
	}
	a1, err := leitorCertificado.carregar(ctx, in.Arquivo, in.Senha)
	if err != nil {
		return CertificadoFiscal{}, erroCertificado(ctx, err)
	}
	folha := a1.Folha()
	soma := sha1.Sum(folha.Raw)
	titular := strings.TrimSpace(folha.Subject.CommonName)
	if titular == "" {
		titular = folha.Subject.String()
	}
	doc := documentoCertificado(folha)
	if doc == "" {
		return CertificadoFiscal{}, apperr.Invalid(map[string]string{"arquivo": "Este certificado não contém o CNPJ nem o CPF do titular. Use o e-CNPJ ou e-CPF (A1) da empresa."})
	}
	loja := s.lojaAlvo(ctx, lojaID)
	var out CertificadoFiscal
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		if err := edicao.ConferirLoja(ctx, tx, loja, in.Versao); err != nil {
			return err
		}
		if err := garantirFiscalLoja(ctx, tx, loja); err != nil {
			return err
		}
		var cnpjLoja string
		if err := tx.QueryRow(ctx, `SELECT coalesce(cnpj,'') FROM lojas WHERE id = $1`, loja).Scan(&cnpjLoja); err != nil {
			return err
		}
		// Um A1 da matriz também pode assinar pela filial da mesma raiz de CNPJ.
		if doc != "" && cnpjLoja != "" && (len(doc) != 14 || len(cnpjLoja) != 14 || doc[:8] != cnpjLoja[:8]) {
			return apperr.Invalid(map[string]string{"arquivo": "Este certificado é de outro CNPJ. Use o certificado da empresa desta loja."})
		}
		pfx, err := s.cofre.Cifrar(in.Arquivo, contextoSegredo(ctx, loja, "pfx"))
		if err != nil {
			return err
		}
		senha, err := s.cofre.Cifrar([]byte(in.Senha), contextoSegredo(ctx, loja, "senha"))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO fiscal_certificados (tenant_id, loja_id, titular, documento, valido_de, valido_ate, impressao, pfx_cifrado, senha_cifrada, enviado_por)
			VALUES (app_tenant(), $1, $2, $3, $4, $5, $6, $7, $8, $9)
			ON CONFLICT (loja_id) DO UPDATE SET titular = EXCLUDED.titular, documento = EXCLUDED.documento, valido_de = EXCLUDED.valido_de, valido_ate = EXCLUDED.valido_ate,
				impressao = EXCLUDED.impressao, pfx_cifrado = EXCLUDED.pfx_cifrado, senha_cifrada = EXCLUDED.senha_cifrada, enviado_por = EXCLUDED.enviado_por, created_at = now()`,
			loja, titular, doc, folha.NotBefore, folha.NotAfter, strings.ToUpper(hex.EncodeToString(soma[:])), pfx, senha, authctx.Atual(ctx).Nome); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE lojas SET updated_at=updated_at WHERE id=$1`, loja); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "fiscal_loja", loja, "certificado_enviado", map[string]any{"impressao": strings.ToUpper(hex.EncodeToString(soma[:])), "valido_ate": folha.NotAfter}); err != nil {
			return err
		}
		c, err := lerConfig(ctx, tx, loja, true)
		if err != nil {
			return err
		}
		out = *c.Certificado
		return nil
	})
	return out, err
}

func (s *Service) RemoverCertificado(ctx context.Context, lojaID uuid.UUID, versao *time.Time) (time.Time, error) {
	if err := perms.Require(perms.SemPlano(ctx), "fiscal.certificado.editar"); err != nil {
		return time.Time{}, err
	}
	loja := s.lojaAlvo(ctx, lojaID)
	var atual time.Time
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		if err := edicao.ConferirLoja(ctx, tx, loja, versao); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM fiscal_certificados WHERE loja_id = $1`, loja)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound("Certificado")
		}
		if err := tx.QueryRow(ctx, `UPDATE lojas SET updated_at=updated_at WHERE id=$1 RETURNING updated_at`, loja).Scan(&atual); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "fiscal_loja", loja, "certificado_removido", nil)
	})
	return atual, err
}

// CertificadoDaLoja abre o A1 guardado, só em memória, para o motor de emissão (X-05). Nunca devolve o arquivo nem a senha.
func (s *Service) CertificadoDaLoja(ctx context.Context, tx pgx.Tx, loja uuid.UUID) (*sefaz.Certificado, error) {
	var pfxC, senhaC []byte
	if err := tx.QueryRow(ctx, `SELECT pfx_cifrado, senha_cifrada FROM fiscal_certificados WHERE loja_id = $1`, loja).Scan(&pfxC, &senhaC); err != nil {
		if err == pgx.ErrNoRows {
			return nil, apperr.InvalidMsg("Esta loja não tem certificado digital. Envie o certificado A1 em Fiscal › Certificado digital.")
		}
		return nil, err
	}
	pfx, err := s.cofre.Decifrar(pfxC, contextoSegredo(ctx, loja, "pfx"))
	if err != nil {
		return nil, apperr.InvalidMsg("Não foi possível abrir o certificado armazenado. Envie-o novamente.")
	}
	senha, err := s.cofre.Decifrar(senhaC, contextoSegredo(ctx, loja, "senha"))
	if err != nil {
		return nil, apperr.InvalidMsg("Não foi possível abrir o certificado armazenado. Envie-o novamente.")
	}
	return leitorCertificado.carregar(ctx, pfx, string(senha))
}

// erroCertificado traduz o motivo da recusa do A1 numa mensagem que diz o que fazer. O detalhe do
// decodificador vai só para o log (não tem a senha nem o conteúdo do arquivo).
func erroCertificado(ctx context.Context, err error) error {
	var ec *sefaz.ErroCertificado
	if !errors.As(err, &ec) {
		return apperr.Invalid(map[string]string{"arquivo": "Não foi possível abrir o certificado A1. Confira o arquivo e a senha."})
	}
	switch {
	case errors.Is(ec, sefaz.ErrCertSenha):
		return apperr.Invalid(map[string]string{"senha": "A senha não confere com este certificado. Confira maiúsculas, minúsculas e espaços."})
	case errors.Is(ec, sefaz.ErrCertFormato):
		slog.WarnContext(ctx, "certificado A1 recusado pelo leitor", "detalhe", ec.Detalhe)
		return apperr.Invalid(map[string]string{"arquivo": "Não foi possível ler este arquivo como certificado A1. Envie o arquivo .pfx ou .p12 (com a chave privada) que a autoridade certificadora entregou, ou exporte-o novamente com a chave privada."})
	case errors.Is(ec, sefaz.ErrCertValidade):
		return apperr.Invalid(map[string]string{"arquivo": "Este certificado está fora da validade (válido até " + br.DataBREm(ec.Validade) + ")."})
	case errors.Is(ec, sefaz.ErrCertChave):
		return apperr.Invalid(map[string]string{"arquivo": "O certificado precisa usar chave RSA de pelo menos 2048 bits."})
	default:
		return apperr.Invalid(map[string]string{"arquivo": "A chave privada não corresponde ao certificado. Exporte o .pfx novamente, com a chave privada."})
	}
}

// documentoCertificado prioriza o documento validado do SAN sobre o nome do titular.
func documentoCertificado(folha *x509.Certificate) string {
	doc := sefaz.DocumentoICP(folha)
	titular := strings.TrimSpace(folha.Subject.CommonName)
	if titular == "" {
		titular = folha.Subject.String()
	}
	if m := reCNPJNoCN.FindString(strings.ToUpper(titular)); doc == "" && m != "" && br.ValidCNPJ(m) {
		doc = m
	}
	return doc
}

// conferirRegimeIBSCBS confere o tpRegimeIBSCBS da loja (NT 2026.005 §2.1) contra o CRT e o modo do IBS/CBS; devolve os erros por campo.
// Com «emitir», os regimes 2 e 3 (opção pendente sem regime regular) exigem o grupo gTribSN em cada item e no total (UB115a, W59h), que o motor ainda não gera.
func conferirRegimeIBSCBS(crt, regime int, modo string) map[string]string {
	erros := map[string]string{}
	if !fiscal.RegimeIBSCBSValido(crt, regime) {
		switch regime {
		case fiscal.RegimeIBSCBSSimplesRegular:
			erros["ibscbs_regime"] = "O regime 1 (Simples com opção pelo regime regular do IBS/CBS) só vale para o CRT 1 ou 2."
		default:
			erros["ibscbs_regime"] = "Os regimes 2, 3 e 4 (regime normal com opção pendente pelo Simples) só valem para o CRT 3; para este CRT use 0 (ou 1 no Simples com regime regular)."
		}
	} else if modo == modoEmitir && (regime == fiscal.RegimeIBSCBSPendenteCRT1 || regime == fiscal.RegimeIBSCBSPendenteCRT2) {
		erros["ibscbs_regime"] = "Com opção pendente pelo Simples e sem regime regular (2 e 3) a nota deve incluir o grupo gTribSN com o gIBSCBS, o que o Nitrous ainda não gera: mantenha o IBS/CBS em informativo."
	} else if modo == modoEmitir && regime == fiscal.RegimeIBSCBSSimplesRegular {
		erros["ibscbs_regime"] = "Com a opção pelo regime regular (1) a loja do Simples inclui o gIBSCBS como no regime normal, o que o Nitrous ainda não gera: mantenha o IBS/CBS em informativo."
	}
	return erros
}

// validarAliquotaSN confere a alíquota efetiva do Simples digitada («5,5», «1.234,56») e a deixa com ponto decimal.
func validarAliquotaSN(f apperr.Fields, campo string, v *string) {
	*v = num.Normalizar(*v)
	if *v == "" {
		return
	}
	if d, ok := num.Texto(*v); !ok || d.IsNegative() || d.GreaterThan(decimal.NewFromInt(100)) {
		f.Add(campo, "Informe a alíquota em pontos percentuais, de 0 a 100.")
	} else if !d.Equal(d.Round(casasAliquotaPGDAS)) {
		f.Add(campo, msgCasasAliquotaPGDAS)
	}
}

// casasAliquotaPGDAS é a precisão das alíquotas efetivas do PGDAS: o pIBSSN e o pCBSSN do gTribSN são TDec_0302_04RTC (até 4 casas).
const casasAliquotaPGDAS = 4

const msgCasasAliquotaPGDAS = "Use no máximo 4 casas decimais: é a precisão da alíquota do PGDAS no grupo gTribSN da NF-e."

const msgEmitirRegimes = "Emitir IBS/CBS na nota está disponível no regime normal (CRT 3) e no Simples Nacional (CRT 1 e 2, grupo gTribSN a partir de 01/01/2027); o MEI não informa o IBS/CBS."

// conferirEmitirSimples confere a chave «emitir» da loja do Simples (X-30b): CRT 1 ou 2, com as alíquotas efetivas do PGDAS (até 4 casas),
// que vão no gTribSN de cada item a partir de 01/01/2027, e com a atividade do Simples gravada: o cAtivSN decide o que compõe a receita
// bruta no cálculo do gTribSN. No excesso de sublimite (CRT 2) só a CBS é do PGDAS: o IBS é o do regime regular (gIBSCBS).
func conferirEmitirSimples(crt int, modo, pIBS, pCBS, atividade string) map[string]string {
	erros := map[string]string{}
	if modo != modoEmitir {
		return erros
	}
	switch {
	case crt < 1 || crt > 3:
		erros["ibscbs_modo"] = msgEmitirRegimes
	case crt == 1 && (strings.TrimSpace(pIBS) == "" || strings.TrimSpace(pCBS) == ""):
		erros["ibscbs_modo"] = "Para emitir o IBS/CBS do Simples (grupo gTribSN, a partir de 01/01/2027), informe as alíquotas efetivas do IBS e da CBS do PGDAS."
	case crt == 2 && strings.TrimSpace(pCBS) == "":
		erros["ibscbs_modo"] = "Para emitir no excesso de sublimite (CRT 2), informe a alíquota efetiva da CBS do PGDAS: ela é informada no grupo gTribSN a partir de 01/01/2027."
	}
	if crt != 1 && crt != 2 {
		return erros
	}
	for campo, v := range map[string]string{"ibscbs_sn_p_ibs": pIBS, "ibscbs_sn_p_cbs": pCBS} {
		if d, err := decimal.NewFromString(strings.TrimSpace(v)); err == nil && !d.Equal(d.Round(casasAliquotaPGDAS)) {
			erros[campo] = msgCasasAliquotaPGDAS
		}
	}
	if strings.TrimSpace(atividade) == "" {
		erros["atividade_sn"] = "Para emitir o IBS/CBS do Simples, registre a atividade do Simples confirmada pelo contador: ela define o cAtivSN e o cálculo do gTribSN de cada item."
	}
	return erros
}
