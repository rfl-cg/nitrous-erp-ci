package painel

import (
	"context"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/implantacao"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
)

// FormatoImplantacao é o formato do widget «Implantação» (YT-09): passos por área, marcados pelos dados que já existem.
const FormatoImplantacao = "implantacao"

// PainelPassoImplantacao é um passo do checklist de implantação.
type PainelPassoImplantacao struct {
	ID        string `json:"id" enum:"empresa,lojas,certificado,plano_contas,formas_pagamento,produtos,clientes,venda" doc:"Identificador estável do passo"`
	Area      string `json:"area" doc:"Empresa, Fiscal, Financeiro ou Cadastros e vendas"`
	Titulo    string `json:"titulo"`
	Criterio  string `json:"criterio" doc:"O que faz o passo contar como feito"`
	Feito     bool   `json:"feito"`
	Rota      string `json:"rota" doc:"Tela onde a pessoa faz o passo"`
	Revisavel bool   `json:"revisavel" doc:"O passo aceita «Marcar como revisado» (cadastros que já vêm prontos)"`
}

// PainelImplantacao são os passos que o grupo da pessoa pode fazer, na ordem da implantação.
type PainelImplantacao struct {
	Passos   []PainelPassoImplantacao `json:"passos"`
	Feitos   int                      `json:"feitos"`
	Total    int                      `json:"total"`
	Completo bool                     `json:"completo" doc:"Todos os passos visíveis estão feitos"`
}

// passoDef descreve um passo: a coluna da consulta única que diz se está feito e a permissão de quem o pode fazer.
type passoDef struct {
	id, area, titulo, criterio, rota string
	perm                             string // «a|b» = qualquer uma; vazio = todos
	revisavel                        bool
}

// passosImplantacao segue a ordem da prévia aprovada (design/ajuda-implantacao-preview.html). A ordem das colunas de
// consultaImplantacao é a mesma desta lista.
var passosImplantacao = []passoDef{
	{"empresa", "Empresa", "Dados da empresa", "Razão social, CNPJ e endereço preenchidos", "/configuracoes/empresa", "config.empresa", false},
	{"lojas", "Empresa", "Lojas", "Ao menos uma loja ativa com CNPJ", "/configuracoes/lojas", "config.lojas", false},
	{"certificado", "Fiscal", "Certificado digital", "Certificado A1 enviado e dentro da validade", "/fiscal/auxiliares", "fiscal.certificado.editar", false},
	{"plano_contas", "Financeiro", "Plano de contas", "Plano conferido: altere uma conta ou toque em «Marcar como revisado»", "/financeiro/auxiliares?aba=plano", "financeiro.auxiliares.editar|financeiro.auxiliares.criar", true},
	{"formas_pagamento", "Financeiro", "Formas de pagamento", "Formas conferidas: altere uma forma ou toque em «Marcar como revisado»", "/financeiro/auxiliares?aba=formas", "financeiro.auxiliares.editar|financeiro.auxiliares.criar", true},
	{"produtos", "Cadastros e vendas", "Primeiros produtos", "Ao menos um produto cadastrado", "/itens/produtos", "itens.produtos.criar", false},
	{"clientes", "Cadastros e vendas", "Primeiros clientes", "Ao menos um cliente cadastrado", "/cadastros/clientes/novo", "cadastros.clientes.criar", false},
	{"venda", "Cadastros e vendas", "Primeira venda", "Uma venda registrada", "/vendas/novo", "vendas.vendas.criar", false},
}

// Plano de contas e formas de pagamento nascem prontos (e migrations acrescentam linhas de fábrica depois), então não há
// dado que prove a revisão: a marca vem de tenant_config.implantacao_revisados, gravada pelo serviço quando uma pessoa
// cria, edita, inativa ou exclui uma linha, ou por «Marcar como revisado» (RevisarPasso).
// Os dados de exemplo (DEMO-01) não contam em «Primeiros produtos», «Primeiros clientes» e «Primeira venda»: o passo só fecha
// com o que a pessoa cadastrou de verdade (o registro de exemplo que ela editou só passa a contar quando a remoção solta a marca).
var consultaImplantacao = `SELECT
	EXISTS (SELECT 1 FROM lojas l JOIN fiscal_lojas f ON f.loja_id = l.id
		WHERE l.ativo AND btrim(coalesce(l.razao_social, '')) <> '' AND btrim(coalesce(l.cnpj, '')) <> ''
			AND btrim(f.cep) <> '' AND btrim(f.logradouro) <> '' AND btrim(f.cidade) <> '' AND btrim(f.uf) <> ''),
	EXISTS (SELECT 1 FROM lojas WHERE ativo AND length(` + db.DocumentoSQL("cnpj") + `) = 14),
	EXISTS (SELECT 1 FROM fiscal_certificados c JOIN lojas l ON l.id = c.loja_id WHERE l.ativo AND c.valido_ate > now()),
	EXISTS (SELECT 1 FROM tenant_config WHERE 'plano_contas' = ANY(implantacao_revisados)),
	EXISTS (SELECT 1 FROM tenant_config WHERE 'formas_pagamento' = ANY(implantacao_revisados)),
	` + implantacao.TemProduto + `,
	` + implantacao.TemCliente + `,
	EXISTS (SELECT 1 FROM pedidos p WHERE p.etapa = 'venda' AND p.deleted_at IS NULL AND NOT EXISTS (SELECT 1 FROM dados_exemplo d WHERE d.pedido_id = p.id))`

// Implantacao calcula o checklist de implantação da empresa numa só consulta e devolve só os passos que o grupo da
// pessoa pode fazer. O mesmo método serve ao widget do Painel, ao endpoint e ao MCP (consultar_painel).
func (s *Service) Implantacao(ctx context.Context) (PainelImplantacao, error) {
	if _, err := perms.Principal(ctx); err != nil {
		return PainelImplantacao{}, err
	}
	feitos, err := s.lerPassos(ctx)
	if err != nil {
		return PainelImplantacao{}, err
	}
	out := PainelImplantacao{Passos: []PainelPassoImplantacao{}}
	for i, d := range passosImplantacao {
		if d.perm != "" && !acesso.PodeAcao(ctx, d.perm) {
			continue
		}
		out.Passos = append(out.Passos, d.passo(feitos[i]))
		if feitos[i] {
			out.Feitos++
		}
	}
	out.Total = len(out.Passos)
	out.Completo = out.Total > 0 && out.Feitos == out.Total
	return out, nil
}

// lerPassos responde, na empresa do contexto, quais passos estão feitos (na ordem de passosImplantacao).
func (s *Service) lerPassos(ctx context.Context) ([]bool, error) {
	feitos := make([]bool, len(passosImplantacao))
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		dest := make([]any, len(feitos))
		for i := range feitos {
			dest[i] = &feitos[i]
		}
		return tx.QueryRow(ctx, consultaImplantacao).Scan(dest...)
	})
	return feitos, err
}

func (d passoDef) passo(feito bool) PainelPassoImplantacao {
	return PainelPassoImplantacao{ID: d.id, Area: d.area, Titulo: d.titulo, Criterio: d.criterio, Feito: feito, Rota: d.rota, Revisavel: d.revisavel}
}

// PassosDaEmpresa (CD-39) são todos os passos de uma empresa, com as mesmas definições do checklist do ERP e sem o filtro de
// permissão: só o console do dono chama, depois de conferir quem é. Não é rota nem ferramenta.
func (s *Service) PassosDaEmpresa(ctx context.Context, empresa uuid.UUID) ([]PainelPassoImplantacao, error) {
	feitos, err := s.lerPassos(authctx.With(ctx, authctx.Principal{TenantID: empresa, Nome: "Console do Nitrous", Tipo: "sistema", Canal: "console"}))
	if err != nil {
		return nil, err
	}
	out := make([]PainelPassoImplantacao, len(passosImplantacao))
	for i, d := range passosImplantacao {
		out[i] = d.passo(feitos[i])
	}
	return out, nil
}

func runImplantacao(s *Service, c *contexto) (any, error) {
	return s.Implantacao(c.ctx)
}

// RevisarPasso marca um passo que já vem pronto («Marcar como revisado»). Só quem pode fazer o passo, e só os passos revisáveis.
func (s *Service) RevisarPasso(ctx context.Context, id string) (PainelImplantacao, error) {
	if _, err := perms.Principal(ctx); err != nil {
		return PainelImplantacao{}, err
	}
	var def *passoDef
	for i := range passosImplantacao {
		if passosImplantacao[i].id == id && passosImplantacao[i].revisavel {
			def = &passosImplantacao[i]
		}
	}
	if def == nil {
		return PainelImplantacao{}, apperr.NotFound("Passo")
	}
	if err := perms.Require(ctx, def.perm); err != nil {
		return PainelImplantacao{}, err
	}
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// só a chamada que gravou registra: duas ao mesmo tempo não deixam duas linhas
		novo, err := implantacao.Marcar(ctx, tx, id)
		if err != nil || !novo {
			return err
		}
		return audit.Log(ctx, tx, "implantacao", authctx.Atual(ctx).TenantID, "passo_conferido", map[string]any{"passo": id})
	}); err != nil {
		return PainelImplantacao{}, err
	}
	return s.Implantacao(ctx)
}
