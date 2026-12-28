package financeiro

import (
	"context"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/edicao"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	bancoapi "nitrous/api/internal/bancos/api"
	"nitrous/api/internal/financeiro/cnab"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/perms"
)

// ---------- Bancos compatíveis ----------

type BoletoBanco struct {
	Codigo     string   `json:"codigo"`
	Nome       string   `json:"nome"`
	Formatos   []string `json:"formatos" doc:"Layouts implementados (cnab240, cnab400). Vazio: não há layout implementado para este banco."`
	Homologado bool     `json:"homologado" doc:"Conferido com arquivo real aceito pelo banco. Nenhum banco está homologado ainda."`
	Observacao string   `json:"observacao"`
}

func (s *Service) BoletoBancos(ctx context.Context) ([]BoletoBanco, error) {
	if err := perms.Require(ctx, "financeiro.boletos.ver|financeiro.auxiliares.ver"); err != nil {
		return nil, err
	}
	out := []BoletoBanco{}
	for _, b := range cnab.Catalogo() {
		fs := cnab.Formatos(b.Codigo)
		if fs == nil {
			fs = []string{}
		}
		obs := b.Observacao
		if bancoapi.Suportado(b.Codigo) { // banco que também tem a API (Itaú): o layout «api» entra ao lado do arquivo
			fs = append(fs, formatoAPI)
			obs += " " + observacaoAPI(b.Codigo)
		}
		out = append(out, BoletoBanco{Codigo: b.Codigo, Nome: b.Nome, Formatos: fs, Homologado: b.Homologado, Observacao: obs})
	}
	// bancos só com integração por API (F-20, F-21): sem arquivo, o layout é «api»
	for _, cod := range bancoapi.Codigos() {
		if i, _ := bancoapi.InfoDe(cod); !catalogoCNAB(cod) {
			out = append(out, BoletoBanco{Codigo: cod, Nome: i.Nome, Formatos: []string{formatoAPI}, Homologado: false, Observacao: observacaoAPI(cod)})
		}
	}
	return out, nil
}

func catalogoCNAB(codigo string) bool {
	for _, b := range cnab.Catalogo() {
		if b.Codigo == codigo {
			return true
		}
	}
	return false
}

// observacaoAPI é o aviso do layout «api» de um banco (sem arquivo de remessa; a conta é conectada nas contas bancárias).
func observacaoAPI(codigo string) string {
	nome := nomeBanco(codigo)
	return "Boleto com Pix emitido e atualizado pela API do " + nome + " (sem arquivo de remessa). Conecte a conta em Financeiro › Contas, plano e categorias › Contas bancárias › Conectar pela API do banco."
}

// ---------- Configuração por forma de pagamento ----------

type BoletoConfig struct {
	FormaPagamentoID  uuid.UUID  `json:"forma_pagamento_id"`
	Configurado       bool       `json:"configurado"`
	ContaBancariaID   *uuid.UUID `json:"conta_bancaria_id"`
	ContaBancariaNome string     `json:"conta_bancaria_nome"`
	Banco             string     `json:"banco"`
	BancoNome         string     `json:"banco_nome"`
	Formato           string     `json:"formato" enum:"cnab240,cnab400,api,"`
	Carteira          string     `json:"carteira"`
	Variacao          string     `json:"variacao"`
	Convenio          string     `json:"convenio" doc:"Convênio, código do cedente ou código da empresa no banco"`
	Especie           string     `json:"especie" enum:"DM,DS,NP,RC" doc:"DM duplicata mercantil, DS duplicata de serviço, NP nota promissória, RC recibo"`
	Aceite            bool       `json:"aceite"`
	DiasProtesto      int        `json:"dias_protesto" doc:"0 = não protestar"`
	Instrucao1        string     `json:"instrucao1"`
	Instrucao2        string     `json:"instrucao2"`
	JurosMoraPct      string     `json:"juros_mora_pct" doc:"Definido pela forma de pagamento"`
	JurosMultaPct     string     `json:"juros_multa_pct" doc:"Definido pela forma de pagamento"`
	Homologado        bool       `json:"homologado"`
	Aviso             string     `json:"aviso" doc:"Situação do layout deste banco (ex.: ainda sem homologação)"`
	Pendencias        []string   `json:"pendencias" doc:"Pendências para emitir boletos com esta configuração"`
	AtualizadoEm      time.Time  `json:"atualizado_em"`
}

type BoletoConfigInput struct {
	edicao.Precondicao
	ContaBancariaID uuid.UUID `json:"conta_bancaria_id" doc:"Conta que recebe os boletos (agência e conta saem dela)"`
	Banco           string    `json:"banco" pattern:"^[0-9]{3}$" doc:"Código do banco (001, 237, 341…)"`
	Formato         string    `json:"formato" enum:"cnab240,cnab400,api" doc:"api = boleto com Pix pela API do banco (sem carteira nem convênio)"`
	Carteira        string    `json:"carteira" maxLength:"10"`
	Variacao        string    `json:"variacao,omitempty" required:"false" maxLength:"10"`
	Convenio        string    `json:"convenio,omitempty" required:"false" maxLength:"20"`
	Especie         string    `json:"especie,omitempty" required:"false" enum:"DM,DS,NP,RC,"`
	Aceite          bool      `json:"aceite,omitempty" required:"false"`
	DiasProtesto    int       `json:"dias_protesto,omitempty" required:"false" minimum:"0" maximum:"99"`
	Instrucao1      string    `json:"instrucao1,omitempty" required:"false" maxLength:"40"`
	Instrucao2      string    `json:"instrucao2,omitempty" required:"false" maxLength:"40"`
}

// contaBoleto são os dados da conta bancária que o arquivo precisa.
type contaBoleto struct {
	ID                                  uuid.UUID
	Nome, Agencia, AgenciaDV, Conta, DV string
}

// partirDigito separa "12345-6" em número e dígito. Sem hífen, não há dígito.
func partirDigito(s string) (numero, dv string) {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexAny(s, "-/"); i >= 0 {
		return br.Digits(s[:i]), strings.ToUpper(strings.TrimSpace(s[i+1:]))
	}
	return br.Digits(s), ""
}

func carregarContaBoleto(ctx context.Context, tx pgx.Tx, id uuid.UUID) (contaBoleto, error) {
	var c contaBoleto
	var ag, cc string
	if err := tx.QueryRow(ctx, `SELECT id, nome, agencia, conta FROM contas_bancarias WHERE id = $1`, id).Scan(&c.ID, &c.Nome, &ag, &cc); err != nil {
		return c, err
	}
	c.Agencia, c.AgenciaDV = partirDigito(ag)
	c.Conta, c.DV = partirDigito(cc)
	return c, nil
}

// configBoleto é a linha de boleto_configuracoes.
type configBoleto struct {
	AtualizadoEm                                 time.Time
	ID                                           uuid.UUID
	FormaID, ContaID                             uuid.UUID
	Banco, Formato, Carteira, Variacao, Convenio string
	Especie                                      string
	Aceite                                       bool
	DiasProtesto                                 int
	Instrucao1, Instrucao2                       string
}

func carregarConfigBoleto(ctx context.Context, tx pgx.Tx, formaID uuid.UUID) (*configBoleto, error) {
	var c configBoleto
	err := tx.QueryRow(ctx, `SELECT id, forma_pagamento_id, conta_bancaria_id, banco, formato, carteira, variacao, convenio, especie, aceite, dias_protesto, instrucao1, instrucao2, updated_at
		FROM boleto_configuracoes WHERE forma_pagamento_id = $1`, formaID).
		Scan(&c.ID, &c.FormaID, &c.ContaID, &c.Banco, &c.Formato, &c.Carteira, &c.Variacao, &c.Convenio, &c.Especie, &c.Aceite, &c.DiasProtesto, &c.Instrucao1, &c.Instrucao2, &c.AtualizadoEm)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return &c, err
}

// cedenteBoleto monta o cedente a partir da configuração, da conta e dos dados da loja.
func cedenteBoleto(cfg configBoleto, conta contaBoleto, lojaNome, lojaCNPJ string) cnab.Cedente {
	return cnab.Cedente{Nome: lojaNome, Documento: lojaCNPJ, Agencia: conta.Agencia, AgenciaDV: conta.AgenciaDV, Conta: conta.Conta, ContaDV: conta.DV,
		Convenio: cfg.Convenio, Carteira: cfg.Carteira, Variacao: cfg.Variacao}
}

func carregarLojaBoleto(ctx context.Context, tx pgx.Tx, lojaID uuid.UUID) (nome, cnpj string, err error) {
	err = tx.QueryRow(ctx, `SELECT coalesce(nullif(razao_social,''), nome), coalesce(cnpj,'') FROM lojas WHERE id = $1`, lojaID).Scan(&nome, &cnpj)
	return
}

// pendenciasConfig lista o que falta para emitir boletos com a configuração (layout, campos do banco, conta e loja).
func pendenciasConfig(ctx context.Context, tx pgx.Tx, cfg configBoleto, lojaID uuid.UUID) ([]string, error) {
	if cfg.Formato == formatoAPI {
		c, err := conexaoDaConta(ctx, tx, cfg.ContaID, false)
		if err != nil {
			return nil, err
		}
		switch {
		case c == nil:
			return []string{"Conecte a conta bancária à API do banco (Contas bancárias › Conectar pela API)."}, nil
		case !c.Ativo || !c.UsaCobranca:
			return []string{"A conexão da conta com o banco está desativada ou sem a cobrança."}, nil
		case c.Banco != cfg.Banco:
			return []string{"A conta está conectada à API de outro banco (" + nomeBanco(c.Banco) + "). Escolha o mesmo banco aqui ou refaça a conexão."}, nil
		}
		return []string{}, nil
	}
	lay, err := cnab.Obter(cfg.Banco, cfg.Formato)
	if err != nil {
		return []string{err.Error() + "."}, nil
	}
	conta, err := carregarContaBoleto(ctx, tx, cfg.ContaID)
	if err != nil {
		return nil, err
	}
	nome, cnpj, err := carregarLojaBoleto(ctx, tx, lojaID)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for campo, msg := range lay.ValidarCedente(cedenteBoleto(cfg, conta, nome, cnpj)) {
		_ = campo
		out = append(out, msg)
	}
	return out, nil
}

func (c configBoleto) paraAPI(formaID uuid.UUID, contaNome string, mora, multa string) BoletoConfig {
	out := BoletoConfig{FormaPagamentoID: formaID, Configurado: true, ContaBancariaID: &c.ContaID, ContaBancariaNome: contaNome, Banco: c.Banco, Formato: c.Formato,
		Carteira: c.Carteira, Variacao: c.Variacao, Convenio: c.Convenio, Especie: c.Especie, Aceite: c.Aceite, DiasProtesto: c.DiasProtesto,
		Instrucao1: c.Instrucao1, Instrucao2: c.Instrucao2, JurosMoraPct: mora, JurosMultaPct: multa, Pendencias: []string{}}
	for _, b := range cnab.Catalogo() {
		if b.Codigo == c.Banco {
			out.BancoNome, out.Homologado, out.Aviso = b.Nome, b.Homologado, b.Observacao
		}
	}
	return out
}

// permVerConfigBoleto é o «ver» da configuração do boleto: a leitura exige, e o salvar também (ele devolve a configuração relida).
const permVerConfigBoleto = "financeiro.boletos.ver|financeiro.auxiliares.ver"

func (s *Service) ObterBoletoConfig(ctx context.Context, formaID uuid.UUID) (BoletoConfig, error) {
	if err := perms.Require(ctx, permVerConfigBoleto); err != nil {
		return BoletoConfig{}, err
	}
	var out BoletoConfig
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		fm, err := obterForma(ctx, tx, formaID)
		if err != nil {
			return err
		}
		cfg, err := carregarConfigBoleto(ctx, tx, formaID)
		if err != nil {
			return err
		}
		if cfg == nil {
			out = BoletoConfig{FormaPagamentoID: formaID, Especie: "DM", ContaBancariaID: fm.ContaBancariaID, ContaBancariaNome: fm.ContaBancariaNome,
				JurosMoraPct: fm.JurosMoraPct, JurosMultaPct: fm.JurosMultaPct, Pendencias: []string{"Escolha o banco e o layout do arquivo."}, AtualizadoEm: time.Unix(0, 0).UTC()}
			return nil
		}
		var contaNome string
		if err := tx.QueryRow(ctx, `SELECT nome FROM contas_bancarias WHERE id = $1`, cfg.ContaID).Scan(&contaNome); err != nil {
			return err
		}
		out = cfg.paraAPI(formaID, contaNome, fm.JurosMoraPct, fm.JurosMultaPct)
		out.AtualizadoEm = cfg.AtualizadoEm
		out.Pendencias, err = pendenciasConfig(ctx, tx, *cfg, authctx.Atual(ctx).LojaID)
		return err
	})
	return out, err
}

func (s *Service) SalvarBoletoConfig(ctx context.Context, formaID uuid.UUID, in BoletoConfigInput) (BoletoConfig, error) {
	if err := perms.Require(ctx, "financeiro.auxiliares.editar"); err != nil {
		return BoletoConfig{}, err
	}
	// SEG-51: conferido antes de gravar; só na releitura do fim, quem não vê gravava e recebia 403.
	if err := perms.Require(ctx, permVerConfigBoleto); err != nil {
		return BoletoConfig{}, err
	}
	f := apperr.Fields{}
	in.Carteira, in.Variacao, in.Convenio = strings.TrimSpace(in.Carteira), strings.TrimSpace(in.Variacao), strings.TrimSpace(in.Convenio)
	in.Instrucao1, in.Instrucao2 = strings.TrimSpace(in.Instrucao1), strings.TrimSpace(in.Instrucao2)
	if in.Especie == "" {
		in.Especie = "DM"
	}
	api := in.Formato == formatoAPI
	var lay cnab.Layout
	if api {
		if !bancoapi.Suportado(in.Banco) {
			f.Add("banco", "Este banco não tem integração por API.")
		}
	} else {
		var err error
		if lay, err = cnab.Obter(in.Banco, in.Formato); err != nil {
			f.Add("banco", err.Error()+".")
		}
		if in.Carteira == "" {
			f.Add("carteira", "Informe a carteira.")
		}
	}
	if err := f.Err(); err != nil {
		return BoletoConfig{}, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var bloqueada uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM formas_pagamento WHERE id = $1 FOR NO KEY UPDATE`, formaID).Scan(&bloqueada); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Forma de pagamento")
			}
			return err
		}
		fm, err := obterForma(ctx, tx, formaID)
		if err != nil {
			return err
		}
		if fm.Tipo != "boleto" {
			return apperr.Invalid(map[string]string{"forma_pagamento_id": "Só formas com a modalidade Boleto emitem boletos."})
		}
		if err := confere(ctx, tx, f, "conta_bancaria_id", "contas", in.ContaBancariaID); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		conta, err := carregarContaBoleto(ctx, tx, in.ContaBancariaID)
		if err != nil {
			return err
		}
		cfg := configBoleto{FormaID: formaID, ContaID: in.ContaBancariaID, Banco: in.Banco, Formato: in.Formato, Carteira: in.Carteira, Variacao: in.Variacao,
			Convenio: in.Convenio, Especie: in.Especie, Aceite: in.Aceite, DiasProtesto: in.DiasProtesto, Instrucao1: in.Instrucao1, Instrucao2: in.Instrucao2}
		// só os campos do banco bloqueiam o cadastro; agência, conta e dados da loja aparecem como pendência
		if !api {
			for campo, msg := range lay.ValidarCedente(cedenteBoleto(cfg, conta, "Loja", "00000000000000")) {
				if campo == "carteira" || campo == "convenio" || campo == "variacao" {
					f.Add(campo, msg)
				}
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		var emUso bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM boletos WHERE forma_pagamento_id = $1 AND situacao IN ('nao_enviado','enviado','protestado','pendente_confirmacao'))`, formaID).Scan(&emUso); err != nil {
			return err
		}
		antes, err := carregarConfigBoleto(ctx, tx, formaID)
		if err != nil {
			return err
		}
		atual := time.Unix(0, 0).UTC()
		if antes != nil {
			atual = antes.AtualizadoEm
		}
		if err := edicao.Conferir(in.Versao, atual); err != nil {
			return err
		}
		if emUso && antes != nil && (antes.Banco != in.Banco || antes.Formato != in.Formato || antes.Carteira != in.Carteira || antes.Convenio != in.Convenio || antes.ContaID != in.ContaBancariaID) {
			return apperr.Conflict("Esta forma tem boletos em aberto. Cancele-os ou aguarde o retorno antes de alterar banco, layout, carteira, convênio ou conta.")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO boleto_configuracoes (id, tenant_id, forma_pagamento_id, conta_bancaria_id, banco, formato, carteira, variacao, convenio, especie, aceite, dias_protesto, instrucao1, instrucao2)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
			ON CONFLICT (forma_pagamento_id) DO UPDATE SET conta_bancaria_id = $3, banco = $4, formato = $5, carteira = $6, variacao = $7, convenio = $8, especie = $9, aceite = $10,
				dias_protesto = $11, instrucao1 = $12, instrucao2 = $13, updated_at = greatest(clock_timestamp(), boleto_configuracoes.updated_at + interval '1 microsecond')`,
			uuid.Must(uuid.NewV7()), formaID, in.ContaBancariaID, in.Banco, in.Formato, in.Carteira, in.Variacao, in.Convenio, in.Especie, in.Aceite, in.DiasProtesto, in.Instrucao1, in.Instrucao2); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "forma_pagamento", formaID, "boleto_configurado", map[string]any{"banco": in.Banco, "formato": in.Formato, "carteira": in.Carteira})
	})
	if err != nil {
		return BoletoConfig{}, err
	}
	return s.ObterBoletoConfig(ctx, formaID)
}
