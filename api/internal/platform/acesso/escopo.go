package acesso

import (
	"context"
	"fmt"
	"sync/atomic"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
)

// Escopo de registro (PERM-05, permissoes-v2.md §4.3, §7 e §9): de quais registros de um domínio a pessoa enxerga ou mexe. O motor devolve um
// predicado SQL, que o service acrescenta à consulta (lista, relatório, painel) ou aplica ao registro único; escopo e lojas são ortogonais e
// se intersectam (o filtro de lojas de cada tela continua valendo).
//
// Modo compatível (o de toda empresa que não mexeu): nenhuma tabela é lida e o predicado é neutro, ou seja, as telas respondem exatamente
// como antes. Em «sombra» o motor calcula o nível da configuração nova, registra a divergência quando ele seria mais estreito e aplica a
// compat. Em «ativo» aplica a configuração nova (escopos_registro).

// RegraEscopo é uma linha de escopos_registro já filtrada pelo domínio.
type RegraEscopo struct {
	Sujeito  string // «empresa», «grupo» ou «usuario» (a loja não entra no PERM-05)
	Operacao string // «*», «ver», «editar» ou «excluir»
	Nivel    Nivel
	Papel    string // «concede» ou «teto»
}

// NivelDoTexto converte o texto de escopos_registro.nivel.
func NivelDoTexto(s string) (Nivel, bool) {
	switch s {
	case "nada":
		return NivelNada, true
	case "proprio":
		return NivelProprio, true
	case "equipe":
		return NivelEquipe, true
	case "loja":
		return NivelLoja, true
	case "empresa":
		return NivelEmpresa, true
	}
	return NivelNada, false
}

// textoOperacao leva a operação do motor ao texto de escopos_registro.operacao: operar (entregas, rotas) é escrever.
func textoOperacao(op Operacao) string {
	switch op {
	case OpEditar, OpOperar:
		return "editar"
	case OpExcluir:
		return "excluir"
	}
	return "ver"
}

// ResolverNivel é a álgebra do §5.4 para o escopo de um domínio (puro, testado sem banco):
//
//	concedido = o mais amplo entre as regras «concede» do grupo e da pessoa; sem elas, a da empresa (padrão); sem nenhuma, o padrão compat
//	teto      = o mais estreito entre as regras «teto» da empresa, do grupo e da pessoa
//	nível     = min(concedido, teto)
//
// Por sujeito, a operação pedida usa a linha da própria operação, depois a «*», depois a de «ver» (editar e excluir herdam o de ver). Escrever
// nunca alcança mais do que ver.
func ResolverNivel(regras []RegraEscopo, op Operacao, padrao Nivel) Nivel {
	n := resolverOperacao(regras, textoOperacao(op), padrao)
	if t := textoOperacao(op); t != "ver" {
		if v := resolverOperacao(regras, "ver", padrao); v < n {
			n = v
		}
	}
	return n
}

func resolverOperacao(regras []RegraEscopo, op string, padrao Nivel) Nivel {
	ordem := []string{op, "*"}
	if op != "ver" {
		ordem = append(ordem, "ver")
	}
	type chave struct{ sujeito, papel string }
	type achado struct {
		pos   int
		nivel Nivel
	}
	melhor := map[chave]achado{}
	for _, r := range regras {
		pos := -1
		for i, o := range ordem {
			if o == r.Operacao {
				pos = i
				break
			}
		}
		if pos < 0 {
			continue
		}
		k := chave{r.Sujeito, r.Papel}
		if a, ok := melhor[k]; !ok || pos < a.pos {
			melhor[k] = achado{pos, r.Nivel}
		}
	}
	concedido, tem := Nivel(0), false
	for _, suj := range []string{"grupo", "usuario"} {
		if a, ok := melhor[chave{suj, "concede"}]; ok && (!tem || a.nivel > concedido) {
			concedido, tem = a.nivel, true
		}
	}
	if !tem {
		if a, ok := melhor[chave{"empresa", "concede"}]; ok {
			concedido, tem = a.nivel, true
		}
	}
	if !tem {
		concedido = padrao
	}
	for _, suj := range []string{"empresa", "grupo", "usuario"} {
		if a, ok := melhor[chave{suj, "teto"}]; ok && a.nivel < concedido {
			concedido = a.nivel
		}
	}
	return concedido
}

// ---- Equipes ----

// SubordinadosFn devolve os usuários que a pessoa alcança no escopo «equipe» (equipes.Service.SubordinadosDe, PERM-04). Quem monta a
// aplicação a registra com UsarSubordinados: o pacote acesso é da plataforma e não importa o domínio das equipes.
type SubordinadosFn func(ctx context.Context, tx pgx.Tx, usuario uuid.UUID) ([]uuid.UUID, error)

var subordinadosDe atomic.Pointer[SubordinadosFn]

// UsarSubordinados registra a consulta de subordinados; nil a remove (o nível «equipe» vale então como «proprio»: o mais estreito, nunca o mais largo).
func UsarSubordinados(f SubordinadosFn) {
	if f == nil {
		subordinadosDe.Store(nil)
		return
	}
	subordinadosDe.Store(&f)
}

// ---- Predicado ----

// Predicado é o escopo resolvido de uma pessoa num domínio: neutro (sem restrição) ou o corte pelos donos que ela alcança. É um valor
// pequeno e imutável: monte uma vez por requisição e aplique em quantas consultas precisar.
type Predicado struct {
	dom      Dominio
	nivel    Nivel
	restrito bool
	funcs    []uuid.UUID // funcionários (vendedores) cujos registros valem
	users    []uuid.UUID // usuários (e chaves) cujos lançamentos valem
}

// Neutro é o predicado sem restrição: o comportamento de hoje.
func Neutro(d Dominio) Predicado { return Predicado{dom: d, nivel: NivelEmpresa} }

// Restrito diz se há algum corte (a consulta precisa do predicado).
func (p Predicado) Restrito() bool { return p.restrito }

// Nivel é o nível resolvido (empresa quando neutro).
func (p Predicado) Nivel() Nivel { return p.nivel }

// Dominio é o domínio do predicado.
func (p Predicado) Dominio() Dominio { return p.dom }

// SQL devolve a condição para a tabela de alias a, ou vazio quando neutro. param guarda um argumento e devolve o `$n` dele (db.Condicoes.Param
// serve). Sem dono possível (nível «nada» ou pessoa sem funcionário nem usuário), devolve FALSE: nada passa.
func (p Predicado) SQL(a string, param func(any) string) string {
	if !p.restrito {
		return ""
	}
	d, ok := donos[p.dom]
	if !ok || (len(p.funcs) == 0 && len(p.users) == 0) {
		return "FALSE"
	}
	funcs, users := "", ""
	if d.usa == 0 || d.usa&usaFuncs != 0 {
		funcs = param(p.funcs)
	}
	if d.usa == 0 || d.usa&usaUsers != 0 {
		users = param(p.users)
	}
	return d.sql(a, funcs, users)
}

// Funcionarios são os funcionários (vendedores, entregadores) cujos registros o predicado deixa passar: a própria pessoa e, no nível «equipe»,
// os subordinados. Vazio quando não há corte ou a pessoa não tem funcionário. Para o código que compara o dono de uma linha já lida
// (rotas, cadência) sem montar SQL.
func (p Predicado) Funcionarios() []uuid.UUID { return p.funcs }

// Usuarios são os usuários cujos lançamentos o predicado deixa passar (a pessoa, a chave de API dela e, em «equipe», os subordinados).
func (p Predicado) Usuarios() []uuid.UUID { return p.users }

// VendedoresVisiveis cruza o vendedor que a tela pediu (nil: nenhum) com o corte: devolve os funcionários que a consulta pode usar
// (`vendedor_id = ANY($n)`), ou nil para «todos». Sem corte vale o pedido; com corte, pessoa sem funcionário ou vendedor fora do alcance
// respondem 403 com os textos da tela (comissões e fechamentos), que sempre foram 403 e não 404.
func (p Predicado) VendedoresVisiveis(pedido *uuid.UUID, semFuncionario, outroVendedor string) ([]uuid.UUID, error) {
	if !p.restrito {
		if pedido != nil {
			return []uuid.UUID{*pedido}, nil
		}
		return nil, nil
	}
	if len(p.funcs) == 0 {
		return nil, apperr.Forbidden(semFuncionario)
	}
	if pedido != nil {
		if !p.PermiteFuncionario(*pedido) {
			return nil, apperr.Forbidden(outroVendedor)
		}
		return []uuid.UUID{*pedido}, nil
	}
	return p.funcs, nil
}

// PermiteFuncionario diz se o registro de um funcionário passa pelo predicado (neutro: sempre).
func (p Predicado) PermiteFuncionario(id uuid.UUID) bool {
	if !p.restrito {
		return true
	}
	for _, f := range p.funcs {
		if f == id {
			return true
		}
	}
	return false
}

// PermiteUsuario diz se o registro de um usuário passa pelo predicado (neutro: sempre).
func (p Predicado) PermiteUsuario(id uuid.UUID) bool {
	if !p.restrito {
		return true
	}
	for _, u := range p.users {
		if u == id {
			return true
		}
	}
	return false
}

// Aplicar acrescenta o predicado às condições da consulta (nada quando neutro). Devolve p, para encadear.
func (p Predicado) Aplicar(c *db.Condicoes, alias string) Predicado {
	if s := p.SQL(alias, c.Param); s != "" {
		c.Raw(s)
	}
	return p
}

// AnexarA devolve o trecho SQL do predicado («» se neutro) já numerado depois dos argumentos de args, e a lista de argumentos com os do
// predicado no fim: para a consulta que monta o próprio `$n` à mão (painel, resumos) sem calcular a posição com len(args).
func (p Predicado) AnexarA(args []any, alias string) (string, []any) {
	c := db.Condicoes{Args: args}
	return p.SQL(alias, c.Param), c.Args
}

// Existe diz se o registro de id passa pelo predicado (a consulta única do registro). Neutro: sempre.
func (p Predicado) Existe(ctx context.Context, tx pgx.Tx, id uuid.UUID) (bool, error) {
	if !p.restrito {
		return true, nil
	}
	d, ok := donos[p.dom]
	if !ok {
		return true, nil
	}
	c := db.NovasCondicoes("a.id = " + "$1").ComArgs(id)
	cond := p.SQL("a", c.Param)
	var existe bool
	// x:ok sql: a tabela vem da tabela de donos (literal do código); o predicado só tem marcadores `$n`.
	err := tx.QueryRow(ctx, fmt.Sprintf("SELECT EXISTS (SELECT 1 FROM %s a WHERE a.id = $1 AND %s)", d.Tabela, cond), c.Args...).Scan(&existe)
	return existe, err
}

// Escopo resolve o escopo do principal do contexto no domínio e na operação. Sem principal (rotina do sistema) ou domínio sem dono
// declarado, devolve o predicado neutro.
//
// Fora do modo «ativo» (compatível, sombra, contador, chave geral de forçar compat) vale o que a tela decidia sozinha: o padrão do catálogo
// de domínios (dominios.go). Nos domínios que nunca restringiram por dono (clientes, vendas...) é o neutro, sem consultar o banco; nos que já
// tinham «só os meus» (comissões, metas, agenda, entregas ao operar, rotas e CRM) é o corte da própria pessoa, exatamente o que o `SoProprio`
// espalhado fazia (PERM-06). Em «ativo» vale o nível da configuração nova (escopos_registro).
func Escopo(ctx context.Context, tx pgx.Tx, d Dominio, op Operacao) (Predicado, error) {
	return escopo(ctx, tx, d, op, op == OpVer)
}

// escopo é o Escopo; rede diz se a leitura restrita arma a rede de segurança em RLS (rede.go, PERM-07): só a leitura («ver») arma, para não
// cortar o que a escrita lê na mesma transação, e armarRede o chama sem armar para resolver os outros domínios da mesma tabela. A rede só
// arma com o módulo em «ativo»: o corte legado dos domínios que já tinham «só os meus» (PERM-06) continua só no código, como era.
func escopo(ctx context.Context, tx pgx.Tx, d Dominio, op Operacao, rede bool) (Predicado, error) {
	nivel, ok, err := NivelEfetivo(ctx, tx, d, op)
	if err != nil || !ok {
		return Neutro(d), err
	}
	pred, err := construir(ctx, tx, d, nivel)
	if err == nil {
		pred, err = comDelegados(ctx, tx, d, op, pred) // PERM-25: a ação delegada vale com o escopo do delegante
	}
	if err != nil || !rede || !pred.restrito || !ativoNaConfiguracao(ctx, d) {
		return pred, err
	}
	return pred, armarRede(ctx, tx, authctx.Atual(ctx), d, pred)
}

// ativoNaConfiguracao diz se o domínio está no modo «ativo» da configuração nova para o principal do contexto (fora dele vale o padrão
// compatível ou a sombra).
func ativoNaConfiguracao(ctx context.Context, d Dominio) bool {
	dono, ok := donos[d]
	p, tem := authctx.From(ctx)
	return ok && tem && p.Tipo != "contador" && p.Beneficiado() != uuid.Nil && p.AcessoModos != nil && !forcarCompat.Load() && !legado.Load() &&
		compiladaDe(p).modoDe(dono.Modulo) == ModoAtivo
}

// EscopoDaConfiguracao é o Escopo só da configuração nova: fora do modo «ativo» devolve o neutro, sem aplicar o corte legado do domínio.
// Para a tela de gestão cujo gate de hoje não é o do catálogo (as rotas de visita pedem rotas.ver OU rotas.editar, e o catálogo só vê
// rotas.ver como ampla): em compatível ela continua exatamente como era; com o módulo ativo, o nível da empresa vale.
func EscopoDaConfiguracao(ctx context.Context, tx pgx.Tx, d Dominio, op Operacao) (Predicado, error) {
	if !ativoNaConfiguracao(ctx, d) {
		return Neutro(d), nil
	}
	return Escopo(ctx, tx, d, op)
}

// NivelEfetivo é o nível de escopo que vale para o principal do contexto no domínio e na operação, e se o domínio tem dono declarado e há
// principal (sem isso o nível não se aplica e vale «sem restrição»). A regra de Escopo, sem montar o predicado: o código que só precisa
// saber «vê tudo ou só o que é dele» (o `gestorCRM`) consulta aqui.
func NivelEfetivo(ctx context.Context, tx pgx.Tx, d Dominio, op Operacao) (Nivel, bool, error) {
	dono, ok := donos[d]
	if !ok {
		return NivelEmpresa, false, nil
	}
	p, ok := authctx.From(ctx)
	if !ok {
		return NivelEmpresa, false, nil
	}
	padrao := padraoCompat(ctx, d, op)
	if p.Tipo == "contador" || p.Beneficiado() == uuid.Nil || p.AcessoModos == nil || forcarCompat.Load() || legado.Load() {
		return padrao, true, nil
	}
	c := compiladaDe(p)
	modo := c.modoDe(dono.Modulo)
	if modo == ModoCompat {
		return padrao, true, nil
	}
	regras, err := lerRegras(ctx, tx, d, p.Beneficiado())
	if err != nil {
		return NivelEmpresa, false, err
	}
	nivel := ResolverNivel(regras, op, padrao)
	if modo == ModoSombra {
		if nivel < padrao {
			registrarDivergencia(p, dono.Modulo, Acao(fmt.Sprintf("escopo.%s.%s", d, textoOperacao(op))), true, false, MotivoSombraMaisRestrita)
		}
		return padrao, true, nil
	}
	return nivel, true, nil
}

// padraoCompat é o escopo que a tela decidia sozinha: a regra do domínio para a operação; operação sem regra própria herda a de ver (§5.4).
func padraoCompat(ctx context.Context, d Dominio, op Operacao) Nivel {
	if _, tem := regraLegada(d, op); !tem {
		op = OpVer
	}
	return NivelDe(ctx, d, op)
}

// construir monta o predicado do nível para o principal do contexto: nível «loja» ou acima não restringe por dono; «nada» corta tudo;
// «proprio» vale o funcionário e o usuário da pessoa; «equipe» soma os subordinados.
func construir(ctx context.Context, tx pgx.Tx, d Dominio, nivel Nivel) (Predicado, error) {
	return construirPara(ctx, tx, d, nivel, authctx.Atual(ctx).Beneficiado()) // PERM-30: o beneficiário da re-execução, ou o DonoID
}

// construirPara é o construir para o dono dado (o principal, ou o delegante numa delegação): o mesmo «o que é meu» do domínio.
func construirPara(ctx context.Context, tx pgx.Tx, d Dominio, nivel Nivel, dono uuid.UUID) (Predicado, error) {
	if nivel >= NivelLoja {
		return Predicado{dom: d, nivel: nivel}, nil
	}
	pr := Predicado{dom: d, nivel: nivel, restrito: true, funcs: []uuid.UUID{}, users: []uuid.UUID{}}
	if nivel == NivelNada {
		return pr, nil
	}
	p := authctx.Atual(ctx)
	pr.users = append(pr.users, dono)
	if a := p.AtorID(); a != uuid.Nil && a != dono && dono == p.Beneficiado() { // só o próprio beneficiado leva o id da chave; o delegante não
		pr.users = append(pr.users, a) // o created_by de uma chave de API é o id da chave
	}
	func_, tem, err := db.FuncionarioDoUsuario(ctx, tx, dono)
	if err != nil {
		return pr, err
	}
	if tem {
		pr.funcs = append(pr.funcs, func_)
	}
	if nivel == NivelEquipe {
		if f := subordinadosDe.Load(); f != nil {
			subs, err := (*f)(ctx, tx, dono)
			if err != nil {
				return pr, err
			}
			if len(subs) > 0 {
				pr.users = append(pr.users, subs...)
				fs, err := db.FuncionariosDosUsuarios(ctx, tx, subs)
				if err != nil {
					return pr, err
				}
				pr.funcs = append(pr.funcs, fs...)
			}
		}
	}
	return pr, nil
}

// lerRegras lê as regras do domínio que valem para a pessoa: as da empresa, as do grupo dela e as dela. Uma consulta, sobre a tabela pequena
// da empresa (RLS), só para quem não está em modo compatível.
func lerRegras(ctx context.Context, tx pgx.Tx, d Dominio, usuario uuid.UUID) ([]RegraEscopo, error) {
	rows, err := tx.Query(ctx, `SELECT sujeito_tipo, operacao, nivel, papel_regra FROM escopos_registro
		WHERE dominio = $1 AND (sujeito_tipo = 'empresa'
			OR (sujeito_tipo = 'usuario' AND sujeito_id = $2)
			OR (sujeito_tipo = 'grupo' AND sujeito_id = (SELECT grupo_id FROM users WHERE id = $2)))`, string(d), usuario)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RegraEscopo
	for rows.Next() {
		var r RegraEscopo
		var nivel string
		if err := rows.Scan(&r.Sujeito, &r.Operacao, &nivel, &r.Papel); err != nil {
			return nil, err
		}
		n, ok := NivelDoTexto(nivel)
		if !ok {
			continue
		}
		r.Nivel = n
		out = append(out, r)
	}
	return out, rows.Err()
}

// ExigirRegistro garante que o registro de id está no escopo da pessoa na operação; senão responde 404 «<rotulo> não encontrado.» (o escopo
// esconde a existência, como o de lojas). rotulo vazio usa o do domínio. Sem restrição não consulta nada.
func ExigirRegistro(ctx context.Context, tx pgx.Tx, d Dominio, op Operacao, id uuid.UUID, rotulo string) error {
	pred, err := Escopo(ctx, tx, d, op)
	if err != nil || !pred.restrito {
		return err
	}
	ok, err := pred.Existe(ctx, tx, id)
	if err != nil {
		return err
	}
	if !ok {
		if rotulo == "" {
			rotulo = donos[d].Rotulo
		}
		return apperr.NotFound(rotulo)
	}
	return nil
}

// ExigirCliente responde 404 quando o id não é um cliente vivo da empresa ou está fora do escopo da pessoa na operação (PERM-05).
func ExigirCliente(ctx context.Context, tx pgx.Tx, op Operacao, id uuid.UUID) error {
	ok, err := db.ExistemTodos(ctx, tx, db.Clientes, []uuid.UUID{id})
	if err != nil {
		return err
	}
	if !ok {
		return apperr.NotFound("Cliente")
	}
	return ExigirRegistro(ctx, tx, DomClientes, op, id, "Cliente")
}

// FiltrarRegistros devolve, dos ids pedidos, os que estão no escopo da pessoa na operação (as ações em massa só alcançam o que a pessoa
// alcançaria uma a uma). Sem restrição devolve os ids como vieram, sem consultar o banco; a ordem de entrada é mantida.
func FiltrarRegistros(ctx context.Context, tx pgx.Tx, d Dominio, op Operacao, ids []uuid.UUID) ([]uuid.UUID, error) {
	pred, err := Escopo(ctx, tx, d, op)
	if err != nil || !pred.restrito || len(ids) == 0 {
		return ids, err
	}
	dono := donos[d]
	c := db.NovasCondicoes().ComArgs(ids)
	// x:ok sql: a tabela vem da tabela de donos (literal do código); o predicado só tem marcadores `$n`.
	rows, err := tx.Query(ctx, fmt.Sprintf("SELECT a.id FROM %s a WHERE a.id = ANY($1) AND %s", dono.Tabela, pred.SQL("a", c.Param)), c.Args...)
	if err != nil {
		return nil, err
	}
	dentro, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, err
	}
	ok := make(map[uuid.UUID]bool, len(dentro))
	for _, id := range dentro {
		ok[id] = true
	}
	out := make([]uuid.UUID, 0, len(dentro))
	for _, id := range ids {
		if ok[id] {
			out = append(out, id)
		}
	}
	return out, nil
}
