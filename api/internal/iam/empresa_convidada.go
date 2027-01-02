package iam

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/planos"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/texto"
)

// EMP-03: empresa criada pelo dono pelo console. Usa a mesma criação do cadastro público (criarEmpresaTx), mas sem senha: o administrador
// recebe um convite por e-mail com o link para escolher a senha (o mesmo link do «esqueci a senha», com validade maior).

// DadosFiscaisLoja são os dados fiscais mínimos da primeira loja (a ficha completa o contador acerta depois, em Configurações).
type DadosFiscaisLoja struct {
	Fantasia        string
	IE              string
	CRT             int // 1 simples, 2 simples com excesso, 3 normal; 0 mantém o padrão
	CEP             string
	Logradouro      string
	Numero          string
	Complemento     string
	Bairro          string
	Cidade          string
	UF              string
	CodigoMunicipio string
}

// gravarFiscalLoja completa a linha de fiscal_lojas que o seed criou junto com a loja. Sem dados, não faz nada.
func gravarFiscalLoja(ctx context.Context, tx pgx.Tx, lojaID uuid.UUID, f *DadosFiscaisLoja) error {
	if f == nil {
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE fiscal_lojas SET fantasia = $2, ie = $3, crt = COALESCE(NULLIF($4::int, 0), crt)::smallint, cep = $5, logradouro = $6, numero = $7,
		complemento = $8, bairro = $9, cidade = $10, uf = $11, codigo_municipio = $12 WHERE loja_id = $1`,
		lojaID, f.Fantasia, f.IE, f.CRT, f.CEP, f.Logradouro, f.Numero, f.Complemento, f.Bairro, f.Cidade, f.UF, f.CodigoMunicipio)
	return err
}

// ConviteEmpresa é o pedido do console: a empresa, a primeira loja, o administrador que será convidado, o plano e os dias de teste.
type ConviteEmpresa struct {
	Empresa      string // nome da empresa
	Loja         string // vazio = nome da empresa
	RazaoSocial  string
	CNPJ         string
	AdminNome    string
	AdminEmail   string
	ConvidadoPor string // nome de quem convida (o dono), para o texto do e-mail
	Plano        string // código de um plano ativo do catálogo (a conferência é do chamador); vazio = padrão
	TesteDias    int    // 0 = dias configurados pelo dono
	Fiscal       *DadosFiscaisLoja
}

type EmpresaCriada struct {
	EmpresaID, LojaID, AdminID uuid.UUID
}

// CriarEmpresaConvidada cria a empresa e envia o convite ao administrador, tudo ou nada: o e-mail sai antes do commit, então se o envio
// falhar a transação desfaz a empresa inteira (nada fica pela metade). Sem envio de e-mail configurado, recusa (409).
func (s *Service) CriarEmpresaConvidada(ctx context.Context, in ConviteEmpresa) (EmpresaCriada, error) {
	f := apperr.Fields{}
	f.SemControle("empresa", in.Empresa, "loja", in.Loja, "razao_social", in.RazaoSocial, "admin_nome", in.AdminNome)
	if x := in.Fiscal; x != nil {
		f.SemControle("nome_fantasia", x.Fantasia, "ie", x.IE, "logradouro", x.Logradouro, "numero", x.Numero, "complemento", x.Complemento, "bairro", x.Bairro, "cidade", x.Cidade)
	}
	cnpj := br.DocCNPJ(in.CNPJ)
	if cnpj == "" || !br.ValidCNPJ(in.CNPJ) {
		f.Add("cnpj", "CNPJ inválido.")
	}
	if err := f.Err(); err != nil {
		return EmpresaCriada{}, err
	}
	rec := s.senhaEsqueci
	if rec == nil || rec.mail == nil || !rec.mail.Ativo() {
		return EmpresaCriada{}, apperr.Conflict("O envio de e-mails está indisponível: sem ele não é possível convidar o administrador.")
	}
	email := texto.NormalizarEmail(in.AdminEmail)
	if err := s.conferirEmailLivre(ctx, email); err != nil {
		return EmpresaCriada{}, err
	}
	if strings.TrimSpace(in.Loja) == "" {
		in.Loja = in.Empresa
	}
	// o administrador ainda não tem senha: o hash guardado é de um valor aleatório que ninguém conhece (o acesso nasce pelo convite)
	hash, err := HashSenha(ctx, randToken(32))
	if err != nil {
		return EmpresaCriada{}, err
	}
	var out EmpresaCriada
	err = s.db.AppTx(ctx, func(tx pgx.Tx) error {
		// uma criação por CNPJ de cada vez, em qualquer instância da API: a trava vale até o fim da transação
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('cnpj:' || $1, 0))`, cnpj); err != nil {
			return err
		}
		var uso bool
		if err := tx.QueryRow(ctx, `SELECT app_cnpj_em_uso($1)`, cnpj).Scan(&uso); err != nil {
			return err
		}
		if uso {
			return apperr.Conflict("Este CNPJ já está cadastrado em outra empresa.")
		}
		// o plano pode ter sido arquivado ou excluído depois da conferência do console
		if in.Plano != "" {
			if err := planos.TravarPlanoDisponivel(ctx, tx, in.Plano); err != nil {
				return err
			}
		}
		n := novaEmpresa{Empresa: in.Empresa, Loja: in.Loja, RazaoSocial: in.RazaoSocial, CNPJ: cnpj, Nome: in.AdminNome, Email: email, EmailFuncionario: email, SenhaHash: hash,
			Confirmado: false, Plano: in.Plano, TesteDias: in.TesteDias, Fiscal: in.Fiscal, PeloConsole: true}
		tid, lid, uid, err := s.criarEmpresaTx(ctx, tx, n)
		if err != nil {
			return err
		}
		token := randToken(32)
		if err := gravarLinkSenha(ctx, tx, uid, token, s.Now().Add(conviteTTL), true); err != nil {
			return err
		}
		// o envio tem prazo próprio: a transação não pode ficar presa num SMTP lento (decisão em PENDENCIAS: fila de saída depois)
		envio, cancela := context.WithTimeout(ctx, 20*time.Second)
		defer cancela()
		if err := rec.enviarConviteAgora(envio, rec.mensagemConvite(email, strings.TrimSpace(in.AdminNome), in.ConvidadoPor, strings.TrimSpace(in.Empresa), token)); err != nil {
			return err
		}
		out = EmpresaCriada{EmpresaID: tid, LojaID: lid, AdminID: uid}
		return nil
	})
	if err != nil {
		return EmpresaCriada{}, err
	}
	return out, nil
}

// enviarConviteAgora envia o e-mail do convite já, devolvendo o erro do envio (o «em segundo plano» de enviarConvite engole o erro).
func (r *recuperacao) enviarConviteAgora(ctx context.Context, msg mail.Msg) error {
	err := r.mail.Enviar(ctx, msg)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, mail.ErrEnderecoSuprimido):
		return apperr.Invalid(map[string]string{"email": "Este endereço não recebe e-mails da plataforma. Use outro e-mail para o administrador."})
	default:
		slog.ErrorContext(ctx, "convite da empresa: falha ao enviar o e-mail", "err", err)
		return apperr.Conflict("Não foi possível enviar o convite por e-mail. A empresa não foi criada; tente novamente.")
	}
}
