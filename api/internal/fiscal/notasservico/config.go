package notasservico

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/nfse"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/perms"
)

// Naturezas de operação da NFS-e (as da referência) e o que cada uma vira na DPS nacional.
var naturezas = map[string]string{
	"tributacao_municipio": "Tributação no município",
	"tributacao_fora":      "Tributação fora do município",
	"trbc":                 "Tributada com redução da base de cálculo (TRBC)",
	"imune":                "Imune",
	"susp_judicial":        "Exigibilidade suspensa por decisão judicial",
	"susp_procedimento":    "Exigibilidade suspensa por procedimento administrativo",
}

var regimes = map[string]bool{"sn": true, "sn_excesso": true, "normal": true, "mei": true}

// Regime especial (regEspTrib nacional): 0 nenhum, 1 cooperativa, 2 estimativa, 3 microempresa municipal, 4 notário, 5 autônomo, 6 sociedade de profissionais.
var regimesEspeciais = map[int]bool{0: true, 1: true, 2: true, 3: true, 4: true, 5: true, 6: true, 9: true}

type ConfigNFSeDados struct {
	edicao.Precondicao
	Ambiente         int    `json:"ambiente" enum:"1,2" doc:"1 produção (a nota tem valor fiscal), 2 homologação"`
	Serie            int    `json:"serie" minimum:"1" maximum:"89999" doc:"Série da DPS (o RPS da referência)"`
	Ultimo           int64  `json:"ultimo" jsonschema:"último número de DPS usado; quando omitido, é considerado 0, mas não é aceito um número abaixo da maior nota já emitida na série" minimum:"0" doc:"Último número de DPS usado: a próxima nota usa o seguinte"`
	Regime           string `json:"regime" enum:"sn,sn_excesso,normal,mei" doc:"Simples Nacional, Simples Nacional com excesso de sublimite, regime normal ou MEI. Valores: sn, sn_excesso, normal, mei."`
	RegimeEspecial   int    `json:"regime_especial" enum:"0,1,2,3,4,5,6,9" doc:"0 sem regime, 1 cooperativa, 2 estimativa, 3 microempresa municipal, 4 notário/registrador, 5 autônomo, 6 sociedade de profissionais, 9 outros"`
	Apuracao         int    `json:"apuracao" enum:"0,1,2,3" doc:"Só ME/EPP do Simples: 1 tributos federais e ISS pelo SN, 2 federais pelo SN e ISS fora do SN, 3 todos fora do SN. Valores: 0, 1, 2, 3."`
	Natureza         string `json:"natureza" doc:"Natureza de operação padrão das notas novas"`
	InfoComplementar string `json:"info_complementar" maxLength:"2000" doc:"Incluído em toda NFS-e emitida"`
	IM               string `json:"im" jsonschema:"inscrição municipal do prestador; omitida esvazia a gravada" maxLength:"20" doc:"Inscrição municipal do prestador"`
	IBSCBSModo       string `json:"ibscbs_modo,omitempty" required:"false" enum:"nenhum,informativo,emitir" doc:"IBS/CBS na DPS: nenhum (padrão) não envia; emitir envia a classificação do serviço (em produção exige a liberação ibscbs_producao, que apenas o administrador pode ativar). Na gravação, vazio mantém o atual. Valores: nenhum, informativo, emitir."`
}

type EmpresaNFSe struct {
	RazaoSocial     string `json:"razao_social"`
	Fantasia        string `json:"fantasia"`
	CNPJ            string `json:"cnpj"`
	CNAE            string `json:"cnae"`
	Cidade          string `json:"cidade"`
	UF              string `json:"uf"`
	CodigoMunicipio string `json:"codigo_municipio"`
}

type CertificadoResumo struct {
	Titular   string    `json:"titular"`
	ValidoAte time.Time `json:"valido_ate"`
	Situacao  string    `json:"situacao" enum:"valido,vencendo,vencido"`
}

type ConfigNFSe struct {
	AtualizadoEm time.Time `json:"atualizado_em"`
	ConfigNFSeDados
	LojaID      uuid.UUID          `json:"loja_id"`
	LojaNome    string             `json:"loja_nome"`
	Layout      string             `json:"layout" enum:"nacional" doc:"Fixo: padrão nacional, sem integradora"`
	Emissor     string             `json:"emissor" enum:"nacional,simulado" doc:"Simulado: não fala com a Sefin e as notas não têm validade fiscal"`
	Empresa     EmpresaNFSe        `json:"empresa" doc:"Dados fiscais da loja (editados em Configurações fiscais)"`
	Certificado *CertificadoResumo `json:"certificado" doc:"Vazio se não há certificado ou se você não pode ver o certificado"`
	Pendencias  []string           `json:"pendencias" doc:"Pendências para emitir NFS-e nesta loja"`

	Substituicao bool `json:"substituicao" doc:"Substituição de NFS-e ativada nesta loja (apenas o administrador pode ativar; desativada por padrão)"`
	Obra         bool `json:"obra" doc:"Dados de obra (construção civil) ativados nesta loja (apenas o administrador pode ativar; desativados por padrão)"`

	IBSCBSProducao bool          `json:"ibscbs_producao" doc:"Envio do IBS/CBS em produção liberado nesta loja (apenas o administrador pode ativar; desativado por padrão; é desativado quando a loja sai de «emitir»). No Simples e no MEI a nota de produção sai sem o grupo: o leiaute em vigor não tem os campos do Simples"`
	IBSCBSPrazos   []PrazoIBSCBS `json:"ibscbs_prazos" doc:"Datas de início da obrigatoriedade do IBS/CBS para os serviços da empresa (só informação; preenchido ao ler ou salvar a configuração)"`
	IBSCBSFonte    string        `json:"ibscbs_fonte" doc:"Fonte oficial das datas e observações"`

	IBSCBSHomologacao     bool `json:"ibscbs_homologacao" doc:"IBS/CBS nas NFS-e de homologação desta loja, apenas para teste (apenas o administrador pode ativar; desativado por padrão). Não muda nota de produção"`
	Leiaute102Homologacao bool `json:"leiaute102_homologacao" doc:"Notas de homologação desta loja no leiaute 1.02 (apenas o administrador pode ativar; desativado por padrão: é usado o 1.01)"`
	Leiaute102Producao    bool `json:"leiaute102_producao" doc:"Notas de produção desta loja no leiaute 1.02 (apenas o administrador pode ativar; desativado por padrão: é usado o 1.01)"`
	// Preenchido = a chave de produção não pode ser ligada; é o mesmo texto da recusa.
	Leiaute102ProducaoIndisponivel string `json:"leiaute102_producao_indisponivel" doc:"Motivo pelo qual o leiaute 1.02 em produção não pode ser ativado; vazio: pode ser ativado"`
}

func motivoProducao102Indisponivel() string {
	if nfse.EnderecoProducao102Confirmado {
		return ""
	}
	return "O endereço de produção do leiaute 1.02 ainda não foi confirmado: as notas de produção permanecem no 1.01."
}

// comLeiaute é a configuração com o leiaute de uma nota no ambiente dela, no lugar do da loja.
func (c ConfigNFSe) comLeiaute(ambiente int, leiaute string) ConfigNFSe {
	if ambiente == int(fiscal.Producao) {
		c.Leiaute102Producao = leiaute == nfse.Versao102
	} else {
		c.Leiaute102Homologacao = leiaute == nfse.Versao102
	}
	return c
}

// enviaIBSCBS diz se a nota do ambiente leva o grupo IBSCBS: a loja em «emitir», ou a homologação com a chave própria de teste,
// que não muda nada na produção.
func (c ConfigNFSe) enviaIBSCBS(ambiente int) bool {
	return c.IBSCBSModo == "emitir" || (ambiente == int(fiscal.Homologacao) && c.IBSCBSHomologacao)
}

// leiaute é a versão do XML que a loja emite no ambiente pedido (o da nota).
func (c ConfigNFSe) leiaute(ambiente int) string {
	if (ambiente == int(fiscal.Producao) && c.Leiaute102Producao) || (ambiente == int(fiscal.Homologacao) && c.Leiaute102Homologacao) {
		return nfse.Versao102
	}
	return nfse.Versao
}

func (s *Service) lojaAlvo(ctx context.Context, id uuid.UUID) uuid.UUID {
	if id == uuid.Nil {
		return authctx.Atual(ctx).LojaID
	}
	return id
}

// garantirLoja cria a linha da loja em nfse_lojas, com o regime que ela já tinha no Fiscal, e a de fiscal_lojas se faltar.
// Só os caminhos que gravam chamam (salvar a configuração, numerar uma nota): ler a configuração não grava nada.
func garantirLoja(ctx context.Context, tx pgx.Tx, loja uuid.UUID) error {
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM lojas WHERE id = $1)`, loja).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return apperr.NotFound("Loja")
	}
	if _, err := tx.Exec(ctx, `INSERT INTO fiscal_lojas (tenant_id, loja_id) VALUES (app_tenant(), $1) ON CONFLICT DO NOTHING`, loja); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO nfse_lojas (tenant_id, loja_id, regime)
		SELECT app_tenant(), $1, CASE f.crt WHEN 2 THEN 'sn_excesso' WHEN 3 THEN 'normal' ELSE 'sn' END FROM fiscal_lojas f WHERE f.loja_id = $1
		ON CONFLICT DO NOTHING`, loja)
	return err
}

// lerConfig lê a configuração da loja sem gravar: loja que ainda não tem linha em nfse_lojas ou fiscal_lojas aparece com o padrão
// da migration (e o regime que o CRT dela sugere), e a linha só nasce quando algo grava (garantirLoja).
func (s *Service) lerConfig(ctx context.Context, tx pgx.Tx, loja uuid.UUID, comCert bool) (ConfigNFSe, error) {
	c := ConfigNFSe{LojaID: loja, Emissor: s.Modo(), IBSCBSPrazos: []PrazoIBSCBS{}, Leiaute102ProducaoIndisponivel: motivoProducao102Indisponivel()}
	err := tx.QueryRow(ctx, `SELECT l.nome, coalesce(l.razao_social,''), coalesce(l.cnpj,''), coalesce(f.fantasia,''), coalesce(f.cnae,''), coalesce(f.cidade,''), coalesce(f.uf,''), coalesce(f.codigo_municipio,''), coalesce(f.im,''),
			coalesce(n.layout,'nacional'), coalesce(n.ambiente,2)::int, coalesce(n.serie,1), coalesce(n.ultimo,0),
			coalesce(n.regime, CASE f.crt WHEN 2 THEN 'sn_excesso' WHEN 3 THEN 'normal' ELSE 'sn' END), coalesce(n.regime_especial,0)::int, coalesce(n.apuracao,1)::int,
			coalesce(n.natureza,'tributacao_municipio'), coalesce(n.info_complementar,''), coalesce(n.ibscbs_modo,'nenhum'), l.updated_at, coalesce(n.substituicao,false), coalesce(n.obra,false), coalesce(n.ibscbs_producao,false),
			coalesce(n.leiaute102_homologacao,false), coalesce(n.leiaute102_producao,false), coalesce(n.ibscbs_homologacao,false)
		FROM lojas l LEFT JOIN fiscal_lojas f ON f.loja_id = l.id LEFT JOIN nfse_lojas n ON n.loja_id = l.id WHERE l.id = $1`, loja).Scan(
		&c.LojaNome, &c.Empresa.RazaoSocial, &c.Empresa.CNPJ, &c.Empresa.Fantasia, &c.Empresa.CNAE, &c.Empresa.Cidade, &c.Empresa.UF, &c.Empresa.CodigoMunicipio, &c.IM,
		&c.Layout, &c.Ambiente, &c.Serie, &c.Ultimo, &c.Regime, &c.RegimeEspecial, &c.Apuracao, &c.Natureza, &c.InfoComplementar, &c.IBSCBSModo, &c.AtualizadoEm, &c.Substituicao, &c.Obra, &c.IBSCBSProducao,
		&c.Leiaute102Homologacao, &c.Leiaute102Producao, &c.IBSCBSHomologacao)
	if err == pgx.ErrNoRows {
		return c, apperr.NotFound("Loja")
	}
	if err != nil {
		return c, err
	}
	var temCert bool
	var titular string
	var ate time.Time
	err = tx.QueryRow(ctx, `SELECT true, titular, valido_ate FROM fiscal_certificados WHERE loja_id = $1`, loja).Scan(&temCert, &titular, &ate)
	if err != nil && err != pgx.ErrNoRows {
		return c, err
	}
	if temCert && comCert {
		c.Certificado = &CertificadoResumo{Titular: titular, ValidoAte: ate}
		c.Certificado.Situacao, _ = fiscal.SituacaoDoCertificado(ate, time.Now())
	}
	c.Pendencias = c.pendencias(temCert, ate)
	return c, nil
}

func (c ConfigNFSe) pendencias(temCert bool, validoAte time.Time) []string {
	p := []string{}
	add := func(ok bool, msg string) {
		if !ok {
			p = append(p, msg)
		}
	}
	add(br.ValidCNPJ(br.Doc(c.Empresa.CNPJ)), "CNPJ da loja (Configurações fiscais)")
	add(strings.TrimSpace(c.Empresa.RazaoSocial) != "", "Razão social da loja (Configurações fiscais)")
	add(len(c.Empresa.CodigoMunicipio) == 7, "Código IBGE do município da loja (Configurações fiscais)")
	switch c.Regime {
	case "sn":
		add(c.Apuracao >= 1 && c.Apuracao <= 3, "Apuração dos tributos")
	case "sn_excesso":
		add(c.Apuracao == 2 || c.Apuracao == 3, "Apuração dos tributos (com excesso de sublimite, o ISS é apurado fora do Simples)")
	}
	if c.Emissor == "nacional" {
		add(temCert, "Certificado digital A1 da loja")
		situacao, _ := fiscal.SituacaoDoCertificado(validoAte, time.Now())
		add(!temCert || situacao != "vencido", "Certificado digital vencido")
	} else {
		add(c.Ambiente != 1, "O emissor simulado não emite em produção: escolha homologação")
	}
	return p
}

func (s *Service) ObterConfig(ctx context.Context, lojaID uuid.UUID) (ConfigNFSe, error) {
	if err := perms.Require(ctx, "fiscal.auxiliares.ver|fiscal.nfse.ver|fiscal.nfse.criar"); err != nil {
		return ConfigNFSe{}, err
	}
	var c ConfigNFSe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := perms.LojaAlvo(ctx, tx, lojaID)
		if err != nil {
			return err
		}
		if c, err = s.lerConfig(ctx, tx, loja, perms.Has(ctx, "fiscal.certificado.ver")); err != nil {
			return err
		}
		return preencherPrazos(ctx, tx, &c)
	})
	return c, err
}

func (s *Service) SalvarConfig(ctx context.Context, lojaID uuid.UUID, in ConfigNFSeDados) (ConfigNFSe, error) {
	if err := perms.Require(ctx, "fiscal.auxiliares.editar"); err != nil {
		return ConfigNFSe{}, err
	}
	f := apperr.Fields{}
	if !regimes[in.Regime] {
		f.Add("regime", "Escolha o regime tributário.")
	}
	if !regimesEspeciais[in.RegimeEspecial] {
		f.Add("regime_especial", "Regime especial inválido.")
	}
	if _, ok := naturezas[in.Natureza]; !ok {
		f.Add("natureza", "Escolha a natureza de operação.")
	}
	switch in.Regime {
	case "sn":
		if in.Apuracao < 1 || in.Apuracao > 3 {
			f.Add("apuracao", "Escolha a apuração dos tributos.")
		}
	case "sn_excesso":
		if in.Apuracao != 2 && in.Apuracao != 3 {
			f.Add("apuracao", "Com excesso de sublimite, o ISS é apurado fora do Simples: escolha a segunda ou a terceira opção.")
		}
	default:
		in.Apuracao = 0 // só ME/EPP do Simples tem apuração
	}
	if in.Ambiente != 1 && in.Ambiente != 2 {
		f.Add("ambiente", "Escolha produção ou homologação.")
	}
	if m := in.IBSCBSModo; m != "" && m != "nenhum" && m != "informativo" && m != "emitir" {
		f.Add("ibscbs_modo", "Escolha nenhum, informativo ou emitir.")
	}
	in.IM = strings.TrimSpace(in.IM)
	in.InfoComplementar = strings.TrimSpace(in.InfoComplementar)
	if err := f.Err(); err != nil {
		return ConfigNFSe{}, err
	}
	loja := s.lojaAlvo(ctx, lojaID)
	var out ConfigNFSe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		if err := edicao.ConferirLoja(ctx, tx, loja, in.Versao); err != nil {
			return err
		}
		if err := garantirLoja(ctx, tx, loja); err != nil {
			return err
		}
		antes, err := s.lerConfig(ctx, tx, loja, false)
		if err != nil {
			return err
		}
		// O número da DPS nunca volta: a Sefin guarda o IdDPS de tudo o que já recebeu.
		var maior int64
		if err := tx.QueryRow(ctx, `SELECT coalesce(max(numero),0) FROM notas_servico WHERE loja_id = $1 AND serie = $2`, loja, in.Serie).Scan(&maior); err != nil {
			return err
		}
		if in.Ultimo < maior && in.Serie == antes.Serie {
			return apperr.Invalid(map[string]string{"ultimo": "Já existe a nota nº " + strconv.FormatInt(maior, 10) + " nesta série. O último número não pode ser menor."})
		}
		if _, err := tx.Exec(ctx, `UPDATE nfse_lojas SET ambiente=$2, serie=$3, ultimo=$4, regime=$5, regime_especial=$6, apuracao=$7, natureza=$8, info_complementar=$9, ibscbs_modo=coalesce(nullif($10,''), ibscbs_modo), updated_at=now() WHERE loja_id = $1`,
			loja, in.Ambiente, in.Serie, in.Ultimo, in.Regime, in.RegimeEspecial, in.Apuracao, in.Natureza, in.InfoComplementar, in.IBSCBSModo); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE fiscal_lojas SET im = $2, updated_at = now() WHERE loja_id = $1`, loja, in.IM); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE lojas SET updated_at=updated_at WHERE id=$1`, loja); err != nil {
			return err
		}
		dados := map[string]any{"loja": loja}
		if antes.Ambiente != in.Ambiente {
			dados["ambiente"] = in.Ambiente
		}
		if antes.Regime != in.Regime {
			dados["regime"] = in.Regime
		}
		if err := audit.Log(ctx, tx, "nfse_loja", loja, "configuracao_salva", dados); err != nil {
			return err
		}
		// Mudar o regime ou tirar a loja de «emitir» desfaz a liberação de produção (rtc-55).
		if antes.Regime != in.Regime || (in.IBSCBSModo != "" && in.IBSCBSModo != "emitir") {
			if err := notas.DesfazerIBSCBSProducao(ctx, tx, loja); err != nil {
				return err
			}
		}
		if out, err = s.lerConfig(ctx, tx, loja, perms.Has(ctx, "fiscal.certificado.ver")); err != nil {
			return err
		}
		return preencherPrazos(ctx, tx, &out)
	})
	return out, err
}

// regimeNFSe converte o regime do formulário no regTrib nacional (opSimpNac, regApTribSN, regEspTrib).
func regimeNFSe(c ConfigNFSe) fiscal.RegimeNFSe {
	r := fiscal.RegimeNFSe{Especial: c.RegimeEspecial}
	switch c.Regime {
	case "normal":
		r.SimplesNacional = 1
	case "mei":
		r.SimplesNacional = 2
	default: // sn e sn_excesso continuam sendo ME/EPP optante: o excesso muda a apuração, não o regime
		r.SimplesNacional, r.Apuracao = 3, c.Apuracao
	}
	return r
}
