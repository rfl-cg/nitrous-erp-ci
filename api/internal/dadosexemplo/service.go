// Package dadosexemplo é o «Dados de exemplo em um clique» (DEMO-01): carrega uma empresa de mentira (clientes, fornecedores,
// produtos, vendas e contas dos últimos 30 dias) para a pessoa conhecer o Nitrous, e remove só o que a carga criou.
//
// Tudo nasce pelos services de cada módulo (cadastros, itens, vendas, financeiro), nunca por SQL direto: assim valem a RLS, a
// numeração, o estoque (estoque/movimento.Aplicar), o fechamento de período e a auditoria, como se uma pessoa tivesse digitado.
// A tabela dados_exemplo só guarda a marca. HTTP e MCP chamam este mesmo service.
//
// Regras de segurança da remoção (a pessoa nunca perde o que é dela):
//   - só apaga registro com marca; a marca guarda uma impressão (md5 da linha) tirada ao fim da carga. Se a linha mudou depois
//     (editou, baixou, trocou o cliente…), o registro fica como está e a marca se solta: ele passa a ser da pessoa;
//   - produto ou cadastro já usado em algo que não é de exemplo (venda, conta, compra, movimento de estoque) é só inativado;
//   - nada sai para fora: a venda de exemplo não manda mensagem nem gera nota (vendas.SemEnvios), nenhum evento do sistema é publicado
//     (eventos.SemEventos: webhooks, sino e consumidores não ficam sabendo) e nenhuma integração é tocada.
package dadosexemplo

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/vendas"
)

// PermAdmin é a permissão de quem carrega e remove: a própria dos dados de exemplo ou a de administrar a empresa (a mesma do
// «Configurar o Nitrous»). PermVer só lê a contagem.
const (
	PermAdmin = "config.dados_exemplo|config.empresa"
	PermVer   = "config.dados_exemplo.ver|" + PermAdmin
)

// permsCarga são as permissões dos módulos que a carga usa. Conferidas todas antes de criar qualquer coisa, para a carga nunca
// parar no meio por falta de permissão.
var permsCarga = []string{"cadastros.clientes.criar", "cadastros.fornecedores.criar", "itens.produtos.criar", "vendas.vendas.criar", "financeiro.pagar.criar", "financeiro.receber.criar"}

// permsRemocao: a remoção apaga (excluir) e, no que já foi usado, inativa (editar).
var permsRemocao = []string{"cadastros.clientes.excluir", "cadastros.clientes.editar", "cadastros.fornecedores.excluir", "cadastros.fornecedores.editar",
	"itens.produtos.excluir", "itens.produtos.editar", "vendas.vendas.excluir", "financeiro.pagar.excluir", "financeiro.receber.excluir"}

// PermissoesCarga e PermissoesRemocao: a ferramenta MCP usa as mesmas para recusar o pedido de aprovação de quem não pode.
func PermissoesCarga() []string   { return append([]string{PermAdmin}, permsCarga...) }
func PermissoesRemocao() []string { return append([]string{PermAdmin}, permsRemocao...) }

type Service struct {
	db         *db.DB
	cadastros  *cadastros.Service
	itens      *itens.Service
	vendas     *vendas.Service
	financeiro *financeiro.Service
	ocupadas   sync.Map // tenant -> *sync.Mutex: uma carga ou remoção por empresa de cada vez
}

func NewService(d *db.DB, c *cadastros.Service, i *itens.Service, v *vendas.Service, f *financeiro.Service) *Service {
	return &Service{db: d, cadastros: c, itens: i, vendas: v, financeiro: f}
}

// StatusDadosExemplo é o que a tela e o agente leem.
type StatusDadosExemplo struct {
	Carregado   bool            `json:"carregado" doc:"Há ao menos um registro de exemplo na empresa"`
	Completo    bool            `json:"completo" doc:"Todos os registros do catálogo de exemplo estão na empresa"`
	Registros   ContagemExemplo `json:"registros" doc:"Quantos registros de exemplo existem agora, por tipo"`
	Catalogo    ContagemExemplo `json:"catalogo" doc:"O que uma carga completa cria"`
	CarregadoEm *time.Time      `json:"carregado_em,omitempty" doc:"Quando o primeiro registro de exemplo foi criado"`
	EmTeste     bool            `json:"em_teste" doc:"A empresa está no período de teste (EMP-04): é quando os dados de exemplo mais ajudam"`
}

// ResultadoCargaExemplo diz o que a carga fez.
type ResultadoCargaExemplo struct {
	Criados ContagemExemplo    `json:"criados" doc:"Registros criados agora (o que já existia com a marca é ignorado; assim, carregar novamente não duplica)"`
	Ja      int                `json:"ja_existiam" doc:"Registros do catálogo que já estavam na empresa"`
	Status  StatusDadosExemplo `json:"status"`
}

// ResultadoRemocaoExemplo diz o que a remoção fez com cada tipo de registro.
type ResultadoRemocaoExemplo struct {
	Removidos  ContagemExemplo    `json:"removidos" doc:"Excluídos"`
	Inativados ContagemExemplo    `json:"inativados" doc:"Já usados em algo que não é de exemplo: são mantidos, apenas inativos"`
	Mantidos   ContagemExemplo    `json:"mantidos" doc:"Alterados depois da carga: são mantidos e passam a pertencer à empresa"`
	Impedidos  []string           `json:"impedidos" doc:"O que não foi possível excluir nem inativar (período fechado, situação bloqueada…), com o motivo; a marca fica e é possível tentar novamente"`
	Status     StatusDadosExemplo `json:"status"`
}

func (s *Service) tenantDo(ctx context.Context) (uuid.UUID, error) {
	p, err := perms.Principal(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if p.TenantID == uuid.Nil {
		return uuid.Nil, apperr.Forbidden("Entre em uma empresa para usar os dados de exemplo.")
	}
	return p.TenantID, nil
}

// travar impede duas cargas ou remoções ao mesmo tempo na mesma empresa (cada serviço de módulo tem a própria transação, então o
// banco não faria esse papel).
func (s *Service) travar(t uuid.UUID) (func(), error) {
	m, _ := s.ocupadas.LoadOrStore(t, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	if !mu.TryLock() {
		return nil, apperr.Conflict("Já há uma carga ou remoção de dados de exemplo em andamento. Espere terminar.")
	}
	return mu.Unlock, nil
}

func exigirTodas(ctx context.Context, lista []string) error {
	for _, p := range lista {
		if err := perms.Require(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

// Status conta o que há de exemplo. Pede a mesma permissão de carregar e remover.
func (s *Service) Status(ctx context.Context) (StatusDadosExemplo, error) {
	if _, err := s.tenantDo(ctx); err != nil {
		return StatusDadosExemplo{}, err
	}
	if err := perms.Require(ctx, PermVer); err != nil {
		return StatusDadosExemplo{}, err
	}
	var out StatusDadosExemplo
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = lerStatus(ctx, tx)
		return err
	})
	return out, err
}

func lerStatus(ctx context.Context, tx pgx.Tx) (StatusDadosExemplo, error) {
	out := StatusDadosExemplo{Catalogo: CatalogoTotal()}
	rows, err := tx.Query(ctx, `SELECT entidade, count(*), min(criado_em) FROM dados_exemplo GROUP BY entidade`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var ent string
		var n int
		var q time.Time
		if err := rows.Scan(&ent, &n, &q); err != nil {
			rows.Close()
			return out, err
		}
		for range n {
			out.Registros.soma(ent)
		}
		if out.CarregadoEm == nil || q.Before(*out.CarregadoEm) {
			q := q
			out.CarregadoEm = &q
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	out.Carregado = out.Registros.Total() > 0
	out.Completo = out.Registros == out.Catalogo
	if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT situacao = 'teste' FROM app_plano_empresa()), false)`).Scan(&out.EmTeste); err != nil {
		return out, err
	}
	return out, nil
}

// marcar grava a marca de um registro que acabou de nascer pelo service do módulo.
func (s *Service) marcar(ctx context.Context, chave, entidade string, id uuid.UUID) error {
	coluna := map[string]string{EntCliente: "pessoa_id", EntFornecedor: "pessoa_id", EntProduto: "item_id", EntVenda: "pedido_id", EntLancamento: "lancamento_id"}[entidade]
	if coluna == "" {
		return fmt.Errorf("entidade de exemplo desconhecida: %s", entidade)
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		// coluna vem do mapa fechado acima
		_, err := tx.Exec(ctx, `INSERT INTO dados_exemplo (tenant_id, chave, entidade, `+coluna+`) VALUES (app_tenant(), $1, $2, $3) ON CONFLICT (tenant_id, chave) DO NOTHING`, chave, entidade, id)
		return err
	})
}

// Impressão de cada tipo de registro: um md5 da linha (sobre a linha «x»), tirado ao fim da carga e comparado na remoção. Pessoa,
// venda e conta entram inteiras (a venda, sem o que o sistema grava sozinho): qualquer UPDATE depois da carga (editar, inativar,
// baixar, gerar nota) muda a impressão. O produto tira duas colunas que o banco mexe sozinho quando o saldo anda (a trigger do
// catálogo marca o item a cada venda) e, em troca, soma o que o cadastro do produto guarda em outras tabelas (preço por tabela e
// mínimo e máximo por loja), para a edição de preço não passar.
// A localização (migration 1920) entra só quando preenchida: vazia, a impressão é a mesma de antes da coluna existir.
const (
	impressaoPessoa = `md5(to_jsonb(x)::text)`
	// campo-54: ficam de fora as colunas do envio do app (1910), mais novas que exemplos já carregados, e o token do link público, que o
	// sistema cifra sozinho no primeiro uso (LINK-01): abrir ou imprimir a venda de exemplo não é editar. `confirmado_em` (2260)
	// também é mais nova que eles.
	impressaoPedido     = `md5((to_jsonb(x) - 'offline_id' - 'offline_conteudo' - 'token' - 'confirmado_em')::text)`
	impressaoLancamento = `md5(to_jsonb(x)::text)`
	impressaoItem       = `md5((to_jsonb(x) - 'updated_at' - 'catalogo_atualizado_em' - 'localizacao')::text || x.localizacao || coalesce((SELECT jsonb_agg(jsonb_build_array(p.tabela_id, p.valor, p.lucro_pct) ORDER BY p.tabela_id)::text FROM item_precos p WHERE p.item_id = x.id), '') || coalesce((SELECT jsonb_agg(jsonb_build_array(l.loja_id, l.minimo, l.maximo) ORDER BY l.loja_id)::text FROM item_lojas l WHERE l.item_id = x.id), ''))`
)

// Impressoes devolve a expressão de cada tabela, para o teste de guarda conferir quais colunas ficam de fora.
func Impressoes() map[string]string {
	return map[string]string{"pessoas": impressaoPessoa, "itens": impressaoItem, "pedidos": impressaoPedido, "lancamentos": impressaoLancamento}
}

// fixarImpressoes tira a impressão dos registros marcados que ainda não a têm: é o retrato do registro como a carga o deixou. Roda ao
// fim da carga, mesmo quando ela falha no meio, para o que já nasceu ficar protegido contra edição.
func (s *Service) fixarImpressoes(ctx context.Context) error {
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		// x:ok sql: as expressões são as constantes acima, sem dado de fora
		for _, q := range [][2]string{
			{"pessoas", impressaoPessoa}, {"itens", impressaoItem}, {"pedidos", impressaoPedido}, {"lancamentos", impressaoLancamento},
		} {
			coluna := map[string]string{"pessoas": "pessoa_id", "itens": "item_id", "pedidos": "pedido_id", "lancamentos": "lancamento_id"}[q[0]]
			if _, err := tx.Exec(ctx, `UPDATE dados_exemplo d SET impressao = `+q[1]+` FROM `+q[0]+` x WHERE d.`+coluna+` = x.id AND d.impressao = ''`); err != nil {
				return err
			}
		}
		return nil
	})
}

// base são os ids que a empresa já tem e a carga usa (todos lidos, nada criado).
type base struct {
	loja, tabela, unidade, situacaoVenda, formaPagamento, conta uuid.UUID
	planoPagar, planoReceber                                    uuid.UUID
}

func (s *Service) lerBase(ctx context.Context, loja uuid.UUID) (base, error) {
	b := base{loja: loja}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		busca := []struct {
			dest *uuid.UUID
			q    string
			msg  string
			args []any
		}{
			{&b.tabela, `SELECT id FROM tabelas_preco WHERE ativo ORDER BY padrao DESC, created_at LIMIT 1`, "a tabela de preço", nil},
			{&b.unidade, `SELECT id FROM unidades ORDER BY padrao DESC, (sigla = 'UN') DESC, created_at LIMIT 1`, "a unidade de medida", nil},
			{&b.situacaoVenda, `SELECT id FROM situacoes_pedido WHERE etapa = 'venda' AND lanca_estoque AND lanca_financeiro AND permite_edicao AND NOT cancela
				ORDER BY padrao DESC, ordem LIMIT 1`, "uma situação de venda que lance estoque e financeiro (e permita edição)", nil},
			{&b.formaPagamento, `SELECT id FROM formas_pagamento WHERE ativo ORDER BY (tipo = 'dinheiro') DESC, ordem LIMIT 1`, "a forma de pagamento", nil},
			{&b.conta, `SELECT c.id FROM contas_bancarias c JOIN conta_bancaria_lojas l ON l.conta_id = c.id AND l.loja_id = $1 WHERE c.ativo ORDER BY c.created_at LIMIT 1`, "uma conta bancária da loja", []any{loja}},
			{&b.planoPagar, `SELECT id FROM plano_contas WHERE nivel = 3 AND movimentacao = 'pagamento' AND ativo ORDER BY codigo LIMIT 1`, "uma conta do plano de contas para pagamentos", nil},
			{&b.planoReceber, `SELECT id FROM plano_contas WHERE nivel = 3 AND movimentacao = 'recebimento' AND ativo ORDER BY codigo LIMIT 1`, "uma conta do plano de contas para recebimentos", nil},
		}
		for _, x := range busca {
			if err := tx.QueryRow(ctx, x.q, x.args...).Scan(x.dest); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return apperr.Conflict("Os dados de exemplo precisam de " + x.msg + ", e a empresa não tem. Cadastre uma e tente novamente.")
				}
				return err
			}
		}
		return nil
	})
	return b, err
}

// marcasDaCarga devolve as chaves que já têm marca (o que a nova carga pula).
func (s *Service) marcasDaCarga(ctx context.Context) (map[string]bool, error) {
	out := map[string]bool{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT chave FROM dados_exemplo`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c string
			if err := rows.Scan(&c); err != nil {
				return err
			}
			out[c] = true
		}
		return rows.Err()
	})
	return out, err
}

func dataEm(hoje time.Time, dias int) string { return hoje.AddDate(0, 0, dias).Format("2006-01-02") }

// Carregar cria o que ainda não existe do catálogo de exemplo. Idempotente: o que já tem marca é pulado. Não emite nota fiscal,
// não manda mensagem nem e-mail e não toca em integração.
func (s *Service) Carregar(ctx context.Context) (ResultadoCargaExemplo, error) {
	tenant, err := s.tenantDo(ctx)
	if err != nil {
		return ResultadoCargaExemplo{}, err
	}
	if err := exigirTodas(ctx, PermissoesCarga()); err != nil { // permissão antes de qualquer outra conferência
		return ResultadoCargaExemplo{}, err
	}
	liberar, err := s.travar(tenant)
	if err != nil {
		return ResultadoCargaExemplo{}, err
	}
	defer liberar()
	ctx = eventos.SemEventos(ctx) // nada avisa webhook, sino nem consumidor da empresa: a carga é só para a pessoa conhecer o sistema

	loja := authctx.Atual(ctx).LojaID
	if loja == uuid.Nil {
		return ResultadoCargaExemplo{}, apperr.InvalidMsg("Escolha a loja antes de carregar os dados de exemplo.")
	}
	b, err := s.lerBase(ctx, loja)
	if err != nil {
		return ResultadoCargaExemplo{}, err
	}
	feitas, err := s.marcasDaCarga(ctx)
	if err != nil {
		return ResultadoCargaExemplo{}, err
	}
	var out ResultadoCargaExemplo
	err = s.criarTudo(ctx, b, feitas, &out)
	// o que já nasceu fica protegido contra edição mesmo se a carga parou no meio
	if ferr := s.fixarImpressoes(context.WithoutCancel(ctx)); ferr != nil && err == nil {
		err = ferr
	}
	if err != nil {
		return out, err
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out.Status, err = lerStatus(ctx, tx)
		return err
	})
	return out, err
}

func (s *Service) criarTudo(ctx context.Context, b base, feitas map[string]bool, out *ResultadoCargaExemplo) error {
	hoje := br.HojeData()
	pular := func(chave string) bool {
		if feitas[chave] {
			out.Ja++
			return true
		}
		return false
	}
	ids := map[string]uuid.UUID{}
	// ids do que já existe (carga anterior, interrompida ou completa), para as vendas e contas apontarem para eles
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT chave, coalesce(pessoa_id, item_id) FROM dados_exemplo WHERE pessoa_id IS NOT NULL OR item_id IS NOT NULL`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c string
			var id uuid.UUID
			if err := rows.Scan(&c, &id); err != nil {
				return err
			}
			ids[c] = id
		}
		return rows.Err()
	})
	if err != nil {
		return err
	}

	pessoas := func(lista []pessoaExemplo, papel cadastros.Papel, ent string, n *int) error {
		for _, p := range lista {
			if pular(p.Chave) {
				continue
			}
			in := cadastros.PessoaInput{TipoPessoa: p.Tipo, Nome: p.Nome, RazaoSocial: p.Razao, Email: p.Email}
			if p.Tipo == "PF" {
				in.Celular = p.Telefone
			} else {
				in.Telefone = p.Telefone
			}
			novo, err := s.cadastros.Criar(ctx, papel, in)
			if err != nil {
				return fmt.Errorf("%s: %w", p.Nome, err)
			}
			if err := s.marcar(ctx, p.Chave, ent, novo.ID); err != nil {
				return err
			}
			ids[p.Chave] = novo.ID
			*n++
		}
		return nil
	}
	if err := pessoas(fornecedores, cadastros.Fornecedor, EntFornecedor, &out.Criados.Fornecedores); err != nil {
		return err
	}
	if err := pessoas(clientes, cadastros.Cliente, EntCliente, &out.Criados.Clientes); err != nil {
		return err
	}

	for _, p := range produtos {
		if pular(p.Chave) {
			continue
		}
		preco := p.Preco
		novo, err := s.itens.Criar(ctx, itens.Produto, itens.ItemInput{
			Nome: p.Nome, UnidadeID: &b.unidade, Custo: p.Custo,
			Precos: []itens.PrecoInput{{TabelaID: b.tabela, Valor: &preco}},
			Lojas:  []itens.EstoqueLoja{{LojaID: b.loja, Minimo: "10", Maximo: "300", Atual: estoqueInicial}},
		})
		if err != nil {
			return fmt.Errorf("%s: %w", p.Nome, err)
		}
		if err := s.marcar(ctx, p.Chave, EntProduto, novo.ID); err != nil {
			return err
		}
		ids[p.Chave] = novo.ID
		out.Criados.Produtos++
	}

	// vendas: sem mensagem, sem nota e sem a alçada de venda (a empresa de exemplo não tem regra de aprovação a cumprir)
	vctx := vendas.SemAlcada(vendas.SemEnvios(ctx))
	for _, v := range vendasCatalogo() {
		if pular(v.Chave) {
			continue
		}
		cliente, ok := ids[clientes[v.Cliente].Chave]
		if !ok {
			return fmt.Errorf("o cliente de exemplo da %s não existe; remova os dados de exemplo e carregue novamente", v.Chave)
		}
		in := vendas.PedidoInput{ClienteID: &cliente, Data: dataEm(hoje, -v.HaDias), SituacaoID: &b.situacaoVenda, Condicao: "avista",
			ObservacoesInternas: "Venda de exemplo (pode ser removida em Configurações)"}
		for _, l := range v.Linhas {
			item, ok := ids[produtos[l.Produto].Chave]
			if !ok {
				return fmt.Errorf("o produto de exemplo da %s não existe; remova os dados de exemplo e carregue novamente", v.Chave)
			}
			in.Itens = append(in.Itens, vendas.PedidoItemInput{ItemID: item, Quantidade: l.Qtd})
		}
		novo, err := s.vendas.Criar(vctx, vendas.Venda, in)
		if err != nil {
			return fmt.Errorf("%s: %w", v.Chave, err)
		}
		if err := s.marcar(ctx, v.Chave, EntVenda, novo.ID); err != nil {
			return err
		}
		out.Criados.Vendas++
	}

	aberto := false
	for _, l := range lancamentosCatalogo() {
		if pular(l.Chave) {
			continue
		}
		in := financeiro.LancamentoInput{Descricao: l.Descricao, Competencia: dataEm(hoje, l.Dias), Vencimento: dataEm(hoje, l.Dias), Valor: l.Valor,
			FormaPagamentoID: b.formaPagamento, ContaBancariaID: b.conta, Pago: &aberto, PlanoContaID: &b.planoPagar}
		if l.Tipo == financeiro.Receber {
			in.PlanoContaID = &b.planoReceber
		}
		if l.Pessoa >= 0 {
			lista := fornecedores
			if l.Tipo == financeiro.Receber {
				lista = clientes
			}
			if id, ok := ids[lista[l.Pessoa].Chave]; ok {
				in.PessoaID = &id
			}
		}
		novo, err := s.financeiro.Criar(ctx, l.Tipo, in)
		if err != nil {
			return fmt.Errorf("%s: %w", l.Chave, err)
		}
		if err := s.marcar(ctx, l.Chave, EntLancamento, novo.ID); err != nil {
			return err
		}
		out.Criados.Lancamentos++
	}
	return nil
}
