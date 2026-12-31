// Package contabilidade é o portal do contador (CT-01 a CT-07): convite e acesso, carteira, pacote de XML, exportação contábil,
// SPED EFD ICMS/IPI (CT-04) e fechamento de período.
//
// Modelo de acesso (docs/modulos/contabilidade.md §3): o contador é uma conta GLOBAL (contador_contas), separada de users, ligada a
// cada empresa por um vínculo (contab_vinculos, com RLS e escopos). A sessão de empresa é um token curto da conta do contador
// para aquela empresa, e o vínculo é conferido de novo a CADA requisição (a revogação vale na hora). O contador nunca
// escreve em nada da empresa, salvo as ações liberadas (gerar arquivo, fechar e reabrir período).
//
// O Nitrous gera os arquivos e NUNCA transmite: o contador valida o SPED no PVA e transmite com o certificado dele.
package contabilidade

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/fechamento"
	"nitrous/api/internal/fiscal/pacote"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/platform/tokens"
	"time"
)

// PermEmpresa é a permissão de quem convida e gerencia o contador na empresa.
const PermEmpresa = "config.contabilidade"

// Escopos do vínculo (o que a empresa libera). Leituras vêm ligadas por padrão; ações pedem o aval no convite.
const (
	EscNotas      = "contab.notas.ver"
	EscFinanceiro = "contab.financeiro.ver"
	EscEstoque    = "contab.estoque.ver"
	EscCadastros  = "contab.cadastros.ver"
	EscArquivos   = "contab.arquivos.gerar"
	EscPeriodo    = "contab.periodo.fechar"
	EscPendencias = "contab.pendencias"
)

// Escopo descreve um escopo para a tela.
type ContabEscopo struct {
	Chave     string `json:"chave"`
	Nome      string `json:"nome"`
	Descricao string `json:"descricao"`
	Acao      bool   `json:"acao" doc:"Ação (não é apenas leitura): exige autorização da empresa"`
	Padrao    bool   `json:"padrao" doc:"Ativado por padrão no convite"`
}

var Escopos = []ContabEscopo{
	{EscNotas, "Ver notas fiscais", "NF-e, NFC-e, NFS-e emitidas e recebidas, com os XML", false, true},
	{EscFinanceiro, "Ver o financeiro", "Contas a pagar e a receber, baixas e plano de contas", false, true},
	{EscEstoque, "Ver o estoque", "Produtos, saldos e custo (base do inventário)", false, true},
	{EscCadastros, "Ver cadastros", "Clientes e fornecedores (participantes do SPED)", false, true},
	{EscArquivos, "Gerar arquivos", "Pacote de XML, exportação contábil e SPED do mês", true, true},
	{EscPeriodo, "Fechar e reabrir o período", "Bloqueia vendas, compras, financeiro e estoque até o fim do mês", true, false},
	{EscPendencias, "Pendências com a empresa", "Pedidos do contador à empresa (fase 2)", true, false},
}

func escopoValido(e string) bool {
	return slices.ContainsFunc(Escopos, func(x ContabEscopo) bool { return x.Chave == e })
}

// permissoesDe converte os escopos do vínculo nas permissões que os services já conferem (a mesma regra do pacote do contador
// e dos relatórios). O contador só lê: todas as permissões que recebe terminam em «.ver», com uma única exceção, «fiscal.pacote_contador»
// (gerar, baixar e enviar o pacote), que só o escopo «Gerar arquivos» libera. Não há permissão de criar, editar, excluir nem emitir.
func permissoesDe(escopos []string) []string {
	var out []string
	add := func(p ...string) { out = append(out, p...) }
	for _, e := range escopos {
		out = append(out, e)
		switch e {
		case EscNotas:
			add("fiscal.notas.ver", "fiscal.compras.ver", "fiscal.nfse.ver", "relatorios.fiscal.ver", "fiscal.pacote_contador.ver")
		case EscFinanceiro:
			add("financeiro.pagar.ver", "financeiro.receber.ver", "financeiro.relatorios.ver", "relatorios.financeiro.ver")
		case EscEstoque:
			add("estoque.movimentacoes.ver", "itens.produtos.ver", "relatorios.estoque.ver")
		case EscCadastros:
			add("cadastros.clientes.ver", "cadastros.fornecedores.ver")
		case EscArquivos:
			add("fiscal.pacote_contador", "fiscal.pacote_contador.ver")
		}
	}
	return out
}

// Service reúne as duas pontas: a empresa (convite, escopos, revogação) e o contador (conta, carteira, arquivos, período).
type Service struct {
	db                                    *db.DB
	chaves                                *tokens.Chaves // JWT por finalidade (SEG-13)
	cofre                                 *segredo.Cofre
	mail                                  mail.Sender
	appURL                                string
	st                                    storage.Storage
	pacote                                *pacote.Service
	anexos                                *cadastros.Service // motor de anexos comum (CT-09), ligado por ComAnexos
	Now                                   func() time.Time
	doisFalha, conviteFalha, convitesHora *limite.Limitador
	loginFalha                            *limite.LoginPar  // e-mail + IP e o teto do e-mail inteiro, o mesmo do login da empresa (SEG-28)
	avisosPend                            *limite.Limitador // e-mails por pendência (ninguém usa o aviso para encher a caixa do outro lado)
}

func NewService(d *db.DB, secret string, cofre *segredo.Cofre, m mail.Sender, appURL string, st storage.Storage, pc *pacote.Service) *Service {
	return &Service{db: d, chaves: tokens.Novas(secret, time.Now()), cofre: cofre, mail: m, appURL: strings.TrimRight(appURL, "/"), st: st, pacote: pc, Now: time.Now,
		loginFalha:   limite.NovoLoginPar(10, 15*time.Minute, limite.LoginTetoFator),
		doisFalha:    limite.NovoLimitador(5, 5*time.Minute),
		conviteFalha: limite.NovoLimitador(10, 15*time.Minute),
		convitesHora: limite.NovoLimitador(5, time.Hour),
		avisosPend:   limite.NovoLimitador(10, time.Hour)}
}

// JanelaCompat define a janela de transição dos tokens assinados com a chave antiga (NITROUS_JWT_COMPAT_MIN): d depois de inicio.
// d <= 0 desliga.
func (s *Service) JanelaCompat(inicio time.Time, d time.Duration) {
	s.chaves.Inicio, s.chaves.Compat = inicio, max(d, 0)
}

var _ = fechamento.PermDefinir

// contador devolve o principal do contador e exige que seja um (nunca um usuário da empresa).
func contador(ctx context.Context) (authctx.Principal, error) {
	p, err := perms.Principal(ctx)
	if err != nil {
		return p, err
	}
	if p.Tipo != "contador" || p.ContadorID == uuid.Nil {
		return p, apperr.Forbidden("Esta área é do portal do contador.")
	}
	return p, nil
}

// contadorEmpresa exige a sessão de uma empresa (token da empresa) com o escopo pedido ("a|b" = qualquer um).
func contadorEmpresa(ctx context.Context, escopo string) (authctx.Principal, error) {
	p, err := contador(ctx)
	if err != nil {
		return p, err
	}
	if p.TenantID == uuid.Nil {
		return p, apperr.Forbidden("Escolha uma empresa da carteira primeiro.")
	}
	if escopo != "" {
		ok := false
		for _, e := range strings.Split(escopo, "|") {
			ok = ok || p.Can(e)
		}
		if !ok {
			return p, apperr.Forbidden("A empresa não liberou esta ação para o contador.")
		}
	}
	return p, nil
}
