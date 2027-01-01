package db

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"sync"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
)

// DUP-67: a conferência «estes ids são da empresa» (regra 2: o service confere os ids recebidos) mora aqui. Cada Entidade
// é um registro do catálogo com a consulta que conta quantos dos ids existem na empresa atual (a RLS esconde os de outra
// empresa) e não estão excluídos. A guarda TestArquiteturaConfereNumLugarSo reprova `count(DISTINCT id) FROM` fora deste arquivo.

// Entidade é o nome de um registro do catálogo de ConferirIds.
type Entidade string

// O catálogo comum: cadastros que mais de um módulo confere. O que é de um módulo só entra por RegistrarEntidade no próprio pacote.
const (
	PessoasComExcluidas  Entidade = "pessoas_historico"
	UsuariosComInativos  Entidade = "usuarios_historico"
	SituacoesPedido      Entidade = "situacoes_pedido"
	TagsItens            Entidade = "item_tags"
	ProdutosComVariacoes Entidade = "produtos_com_variacoes"
	Servicos             Entidade = "servicos"
	CanaisVenda          Entidade = "vendas.canais"
	MotivosPerda         Entidade = "vendas.motivos_perda"
	MotivosPerdaEstoque  Entidade = "estoque.motivos_perda_estoque"
	Lojas                Entidade = "lojas"
	Clientes             Entidade = "clientes"
	Fornecedores         Entidade = "fornecedores"
	Transportadoras      Entidade = "transportadoras"
	Pessoas              Entidade = "pessoas" // qualquer papel
	Funcionarios         Entidade = "funcionarios"
	Usuarios             Entidade = "usuarios" // só os ativos
	Itens                Entidade = "itens"    // sem o pai de variações
	ItensProduto         Entidade = "itens_produto"
	Unidades             Entidade = "unidades"
	GruposProdutos       Entidade = "grupos_produtos"
	TabelasPreco         Entidade = "tabelas_preco"
	CentrosCusto         Entidade = "centros_custo"
	FormasPagamento      Entidade = "formas_pagamento"
	ContasBancarias      Entidade = "contas_bancarias"
	PlanoContas          Entidade = "plano_contas" // qualquer nível
	GruposAcesso         Entidade = "grupos_acesso"
	Pedidos              Entidade = "pedidos"
)

// MsgRegistroInexistente é a mensagem de quase todos os módulos quando algum id não é da empresa.
const MsgRegistroInexistente = "Algum registro selecionado não existe ou foi excluído."

const (
	naoExcluido = "deleted_at IS NULL"
	semPai      = "deleted_at IS NULL AND NOT possui_variacoes"
)

var (
	catalogoMu sync.RWMutex
	catalogo   = map[Entidade]string{}
	// identificador é o que tabela pode ser: o nome vai no SQL, então só letras minúsculas, dígitos e «_».
	identificador = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)
)

// EhIdentificador diz se s pode entrar concatenado numa consulta como nome de tabela, coluna ou função: letra minúscula ou «_»
// no começo e depois só letras minúsculas, dígitos e «_» (sem maiúscula, ponto, espaço, hífen nem «;»). É a única definição
// dessa defesa (DUP-163): quem monta SQL com um nome vindo de fora de uma constante chama esta função, não compila outra regra.
func EhIdentificador(s string) bool { return identificador.MatchString(s) }

func init() {
	for _, e := range []struct {
		nome           Entidade
		tabela, filtro string
	}{
		{PessoasComExcluidas, "pessoas", ""},
		{UsuariosComInativos, "users", ""},
		{SituacoesPedido, "situacoes_pedido", ""},
		{TagsItens, "item_tags", ""},
		{ProdutosComVariacoes, "itens", "tipo='produto' AND deleted_at IS NULL"},
		{Servicos, "itens", "tipo='servico' AND deleted_at IS NULL"},
		{CanaisVenda, "canais_venda", ""},
		{MotivosPerda, "motivos_perda", ""},
		{MotivosPerdaEstoque, "motivos_perda_estoque", ""},
		{Lojas, "lojas", ""},
		{Clientes, "pessoas", "papel = 'cliente' AND " + naoExcluido},
		{Fornecedores, "pessoas", "papel = 'fornecedor' AND " + naoExcluido},
		{Transportadoras, "pessoas", "papel = 'transportadora' AND " + naoExcluido},
		{Pessoas, "pessoas", naoExcluido},
		{Funcionarios, "funcionarios", naoExcluido},
		{Usuarios, "users", "ativo"},
		{Itens, "itens", semPai},
		{ItensProduto, "itens", "deleted_at IS NULL AND tipo = 'produto' AND NOT possui_variacoes"},
		{Unidades, "unidades", ""},
		{GruposProdutos, "grupos_produtos", ""},
		{TabelasPreco, "tabelas_preco", ""},
		{CentrosCusto, "centros_custo", ""},
		{FormasPagamento, "formas_pagamento", ""},
		{ContasBancarias, "contas_bancarias", ""},
		{PlanoContas, "plano_contas", ""},
		{GruposAcesso, "grupos_acesso", ""},
		{Pedidos, "pedidos", naoExcluido},
	} {
		RegistrarEntidade(e.nome, e.tabela, e.filtro)
	}
}

// RegistrarEntidade põe no catálogo uma entidade de um módulo só (ex.: `estoque.situacoes_compra`): tabela é o nome da tabela
// e filtro, vazio ou uma condição SQL fixa (ex.: "ativo", "nivel = 3 AND ativo"), o que o registro precisa ter para valer.
// Chame numa variável do pacote (`var situacoes = db.RegistrarEntidade(...)`): nome repetido ou tabela fora do padrão derruba
// o processo na partida, não na requisição. Devolve o próprio nome.
func RegistrarEntidade(nome Entidade, tabela, filtro string) Entidade {
	if !EhIdentificador(tabela) {
		panic(fmt.Sprintf("db.RegistrarEntidade(%q): tabela %q inválida", nome, tabela))
	}
	q := "FROM " + tabela + " WHERE id = ANY($1)"
	if filtro != "" {
		q += " AND " + filtro
	}
	catalogoMu.Lock()
	defer catalogoMu.Unlock()
	if nome == "" {
		panic("db.RegistrarEntidade: nome vazio")
	}
	if _, existe := catalogo[nome]; existe {
		panic(fmt.Sprintf("db.RegistrarEntidade: %q já registrada", nome))
	}
	catalogo[nome] = q // o corpo (FROM … WHERE …): consultaDe e a conferência com trava montam a contagem em volta
	return nome
}

// consultaDe devolve a consulta da entidade (ok falso se não está no catálogo).
func consultaDe(e Entidade) (string, bool) {
	return consultaTravando(e, "")
}

// Trava é a trava de linha que a conferência toma nos registros achados (ITM-24).
type Trava string

const (
	// TravaCompartilhada (FOR SHARE): quem vai gravar uma referência aos registros impede que outra transação os exclua
	// ou altere até confirmar; quem exclui com FOR UPDATE espera, e a exclusão que chegou antes faz a conferência falhar.
	TravaCompartilhada Trava = "FOR SHARE"
)

// consultaTravando é a consulta da entidade com a trava. Sem trava, é a contagem de sempre; com trava, conta as linhas
// travadas (agregado não aceita FOR SHARE), sempre em ordem de id, para duas transações não travarem em ordem trocada.
func consultaTravando(e Entidade, t Trava) (string, bool) {
	catalogoMu.RLock()
	defer catalogoMu.RUnlock()
	corpo, ok := catalogo[e]
	if !ok {
		return "", false
	}
	if t == "" {
		return "SELECT count(DISTINCT id) " + corpo, true
	}
	return "SELECT count(*) FROM (SELECT id " + corpo + " ORDER BY id " + string(t) + ") travados", true
}

// entidadesRegistradas devolve o catálogo em ordem de nome (os testes conferem cada uma).
func entidadesRegistradas() []Entidade {
	catalogoMu.RLock()
	defer catalogoMu.RUnlock()
	out := make([]Entidade, 0, len(catalogo))
	for e := range catalogo {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// ContarIds devolve quantos dos ids (sem contar repetidos) existem para a entidade na empresa atual (com a RLS ativa na tx).
// Entidade fora do catálogo é erro de programação (500), nunca SQL vazio.
func ContarIds(ctx context.Context, tx pgx.Tx, e Entidade, ids []uuid.UUID) (int, error) {
	return contarIds(ctx, tx, e, "", ids)
}

func contarIds(ctx context.Context, tx pgx.Tx, e Entidade, t Trava, ids []uuid.UUID) (int, error) {
	q, ok := consultaTravando(e, t)
	if !ok {
		return 0, fmt.Errorf("db.ContarIds: entidade %q não registrada", e)
	}
	var n int
	if err := tx.QueryRow(ctx, q, ids).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// ExistemTodos diz se todos os ids (repetidos contam uma vez) existem para a entidade na empresa atual. Lista vazia é verdade.
func ExistemTodos(ctx context.Context, tx pgx.Tx, e Entidade, ids []uuid.UUID) (bool, error) {
	return existemTodos(ctx, tx, e, "", ids)
}

func existemTodos(ctx context.Context, tx pgx.Tx, e Entidade, t Trava, ids []uuid.UUID) (bool, error) {
	if len(ids) == 0 {
		return true, nil
	}
	n, err := contarIds(ctx, tx, e, t, ids)
	if err != nil {
		return false, err
	}
	distintos := map[uuid.UUID]bool{}
	for _, id := range ids {
		distintos[id] = true
	}
	return n == len(distintos), nil
}

// ConferirIds acrescenta em f, no campo, a mensagem quando algum dos ids não existe para a entidade na empresa atual
// (outra empresa, excluído ou fora do filtro). É o `confere` de cada módulo: ids repetidos contam uma vez; lista vazia passa.
func ConferirIds(ctx context.Context, tx pgx.Tx, f apperr.Fields, campo string, e Entidade, mensagem string, ids ...uuid.UUID) error {
	return conferirIds(ctx, tx, f, campo, e, mensagem, "", ids)
}

// ConferirIdsTravando é ConferirIds que também trava os registros achados (ITM-24): chame logo antes de gravar a referência a
// eles. O registro que outra transação excluiu e confirmou enquanto esta esperava a trava fica de fora e dá a mesma mensagem.
func ConferirIdsTravando(ctx context.Context, tx pgx.Tx, f apperr.Fields, campo string, e Entidade, mensagem string, t Trava, ids ...uuid.UUID) error {
	return conferirIds(ctx, tx, f, campo, e, mensagem, t, ids)
}

func conferirIds(ctx context.Context, tx pgx.Tx, f apperr.Fields, campo string, e Entidade, mensagem string, t Trava, ids []uuid.UUID) error {
	ok, err := existemTodos(ctx, tx, e, t, ids)
	if err != nil {
		return err // sem embrulho: o erro do banco segue igual ao das cópias de antes (translate, timeout, cancelamento)
	}
	if !ok {
		f.Add(campo, mensagem)
	}
	return nil
}

// Tipos é o mapa de uma casca `confere` de módulo (DUP-67b): o tipo que os chamadores passam → a entidade do catálogo.
type Tipos map[string]Entidade

// Conferir é ConferirIds pela entidade do tipo. Tipo fora do mapa é erro de programação (500) que diz qual tipo, nunca
// `entidade "" não registrada`; lista vazia passa sem olhar o tipo, como nas cópias de antes do DUP-67.
func (m Tipos) Conferir(ctx context.Context, tx pgx.Tx, f apperr.Fields, campo, tipo, mensagem string, ids ...uuid.UUID) error {
	return m.ConferirTravando(ctx, tx, f, campo, tipo, mensagem, "", ids...)
}

// ConferirTravando é Conferir com a trava de ConferirIdsTravando (vazia = sem trava).
func (m Tipos) ConferirTravando(ctx context.Context, tx pgx.Tx, f apperr.Fields, campo, tipo, mensagem string, t Trava, ids ...uuid.UUID) error {
	e, ok := m[tipo]
	if !ok {
		if len(ids) == 0 {
			return nil
		}
		return fmt.Errorf("db.ConferirIds: entidade não registrada para o tipo %q", tipo)
	}
	return conferirIds(ctx, tx, f, campo, e, mensagem, t, ids)
}
