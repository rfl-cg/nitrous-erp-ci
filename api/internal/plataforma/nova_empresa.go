package plataforma

import (
	"context"
	"log/slog"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
)

// EMP-03: o dono cria uma empresa pelo console. A criação é a mesma do cadastro público (iam.criarEmpresaTx, via
// CriarEmpresaConvidada, que também confere o CNPJ com trava no banco), sem senha: o administrador recebe o convite por e-mail. O limite do cadastro público (EMP-01) não vale aqui (fluxo autenticado).

type NovaEmpresaEntrada struct {
	RazaoSocial  string `json:"razao_social" minLength:"2" maxLength:"120"`
	NomeFantasia string `json:"nome_fantasia,omitempty" required:"false" maxLength:"120" doc:"Nome da empresa no sistema (padrão: a razão social)"`
	CNPJ         string `json:"cnpj" doc:"Com ou sem pontuação; o CNPJ não pode estar em uso em outra empresa"`
	Loja         string `json:"loja,omitempty" required:"false" maxLength:"120" doc:"Nome da primeira loja (padrão: o nome da empresa)"`
	IE           string `json:"ie,omitempty" required:"false" maxLength:"20" doc:"Inscrição estadual"`
	CRT          int    `json:"crt,omitempty" required:"false" minimum:"0" maximum:"3" doc:"Regime tributário: 1 Simples, 2 Simples com excesso, 3 Normal (vazio mantém 1)"`
	CEP          string `json:"cep,omitempty" required:"false"`
	Logradouro   string `json:"logradouro,omitempty" required:"false" maxLength:"120"`
	Numero       string `json:"numero,omitempty" required:"false" maxLength:"20"`
	Complemento  string `json:"complemento,omitempty" required:"false" maxLength:"60"`
	Bairro       string `json:"bairro,omitempty" required:"false" maxLength:"60"`
	Cidade       string `json:"cidade,omitempty" required:"false" maxLength:"60"`
	UF           string `json:"uf,omitempty" required:"false" maxLength:"2"`
	CodigoIBGE   string `json:"codigo_municipio,omitempty" required:"false" doc:"Código IBGE do município (7 dígitos)"`
	Plano        string `json:"plano" doc:"Código de um plano ativo do catálogo (GET /plataforma/planos)"`
	TesteDias    int    `json:"teste_dias,omitempty" required:"false" minimum:"0" maximum:"90" doc:"Dias de teste; vazio: o padrão da plataforma"`
	AdminNome    string `json:"admin_nome" minLength:"2" maxLength:"120"`
	AdminEmail   string `json:"admin_email" format:"email" doc:"Recebe o convite com o link para escolher a senha"`
	Motivo       string `json:"motivo" minLength:"10" maxLength:"300" doc:"Obrigatório (mínimo 10 caracteres): vai para o registro de auditoria do console"`
}

var reUF = regexp.MustCompile(`^[A-Za-z]{2}$`)

// CriarEmpresa cria a empresa, a primeira loja e o administrador (convidado por e-mail) e registra tudo na auditoria do console.
// A empresa só existe se o convite sair: o envio faz parte da transação de criação.
func (s *Service) CriarEmpresa(ctx context.Context, in NovaEmpresaEntrada) (EmpresaDetalhe, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return EmpresaDetalhe{}, err
	}
	in.RazaoSocial, in.NomeFantasia = strings.TrimSpace(in.RazaoSocial), strings.TrimSpace(in.NomeFantasia)
	in.AdminNome, in.AdminEmail = strings.TrimSpace(in.AdminNome), texto.NormalizarEmail(in.AdminEmail)
	f := apperr.Fields{}
	in.Motivo = exigirMotivo(f, in.Motivo)
	if len([]rune(in.RazaoSocial)) < 2 {
		f.Add("razao_social", "Informe a razão social.")
	}
	if len([]rune(in.AdminNome)) < 2 {
		f.Add("admin_nome", "Informe o nome do administrador.")
	}
	if !texto.EmailValido(in.AdminEmail) {
		f.Add("admin_email", "Informe o e-mail do administrador.")
	}
	cnpj := br.DocCNPJ(in.CNPJ)
	if cnpj == "" || !br.ValidCNPJ(in.CNPJ) {
		f.Add("cnpj", "CNPJ inválido.")
	}
	if in.TesteDias < 0 || in.TesteDias > 90 {
		f.Add("teste_dias", "Informe de 1 a 90 dias (ou deixe vazio para o padrão).")
	}
	cep := br.Digits(in.CEP)
	if in.CEP != "" && len(cep) != 8 {
		f.Add("cep", "CEP inválido: informe 8 números.")
	}
	uf := strings.ToUpper(strings.TrimSpace(in.UF))
	if uf != "" && !reUF.MatchString(uf) {
		f.Add("uf", "Use a sigla do estado, com 2 letras.")
	}
	if in.CodigoIBGE != "" && !br.DigitosExatos(in.CodigoIBGE, 7) {
		f.Add("codigo_municipio", "O código do município tem 7 números.")
	}
	if in.CRT < 0 || in.CRT > 3 {
		f.Add("crt", "Escolha o regime tributário.")
	}
	if err := f.Err(); err != nil {
		return EmpresaDetalhe{}, err
	}
	nome := in.NomeFantasia
	if nome == "" {
		nome = in.RazaoSocial
	}

	dias := in.TesteDias
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if ok, e := planoExiste(ctx, tx, in.Plano, true); e != nil {
			return e
		} else if !ok {
			return apperr.Invalid(map[string]string{"plano": "Escolha um plano do catálogo."})
		}
		if dias == 0 {
			var e error
			dias, e = testeDias(ctx, tx)
			return e
		}
		return nil
	})
	if err != nil {
		return EmpresaDetalhe{}, err
	}
	criada, err := s.senh.CriarEmpresaConvidada(ctx, iam.ConviteEmpresa{
		Empresa: nome, Loja: strings.TrimSpace(in.Loja), RazaoSocial: in.RazaoSocial, CNPJ: cnpj, AdminNome: in.AdminNome, AdminEmail: in.AdminEmail,
		ConvidadoPor: d.Nome, Plano: in.Plano, TesteDias: dias,
		Fiscal: &iam.DadosFiscaisLoja{Fantasia: nome, IE: strings.TrimSpace(in.IE), CRT: in.CRT, CEP: cep, Logradouro: strings.TrimSpace(in.Logradouro),
			Numero: strings.TrimSpace(in.Numero), Complemento: strings.TrimSpace(in.Complemento), Bairro: strings.TrimSpace(in.Bairro), Cidade: strings.TrimSpace(in.Cidade),
			UF: uf, CodigoMunicipio: in.CodigoIBGE},
	})
	if err != nil {
		return EmpresaDetalhe{}, err
	}
	// a empresa já existe e o convite já saiu: falha só na auditoria não pode virar erro (o dono tentaria de novo e esbarraria no CNPJ)
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return s.auditarTx(ctx, tx, d, Acao{Nome: "empresa.criar", AlvoTipo: "empresa", EmpresaID: criada.EmpresaID, AlvoNome: in.RazaoSocial, Motivo: in.Motivo,
			Dados: map[string]any{"cnpj": cnpj, "plano": in.Plano, "teste_dias": dias, "convite_para": texto.MascararEmail(in.AdminEmail)}})
	}); err != nil {
		slog.ErrorContext(ctx, "console: empresa criada sem registro de auditoria", "empresa_id", criada.EmpresaID, "err", err)
	}
	return s.Empresa(ctx, criada.EmpresaID)
}
