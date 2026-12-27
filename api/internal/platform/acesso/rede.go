package acesso

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
)

// Rede de segurança em RLS (PERM-07, permissoes-v2.md §7.3): o escopo de registro continua sendo imposto aqui, no service. Quando a empresa liga
// acesso_config.rede_rls e o módulo está em «ativo», a leitura de um domínio restrito também define, na transação, a variável que as policies
// restritivas da migration 1605 leem; assim a consulta nova que esquecer o filtro do dono não enxerga o que o service esconderia. Quem não ligou
// (a regra 11: toda empresa hoje) nunca tem a variável definida, e as policies são neutras.
//
// O dono é definido uma vez, em donos.go. A policy repete a regra em SQL (não há como compartilhar o texto com a migration): os testes de equivalência
// (TestRedeRLSCorteSQL e TestRedeRLSApiIdentica) conferem que as duas dizem o mesmo sobre os mesmos dados.

// tabelaRede é uma tabela com policy restritiva (1605) e os domínios de registro que a usam. A variável da tabela só é definida quando TODOS os
// domínios dela estão restritos (os níveis de «orcamentos» e «vendas» podem diferir, e a policy não distingue a etapa); vale então a união dos
// donos. Domínio sem dono declarado (agenda, até a PERM-06) nunca restringe e deixa a policy neutra.
type tabelaRede struct {
	Nome     string
	Dominios []Dominio
}

var tabelasRede = []tabelaRede{
	{"pedidos", []Dominio{DomOrcamentos, DomVendas}},
	{"pessoas", []Dominio{DomClientes}},
	{"lancamentos", []Dominio{DomReceber}},
	{"agenda_itens", []Dominio{DomAgenda}},
}

// TabelasRede lista as tabelas cobertas pela rede (os testes e a documentação leem).
func TabelasRede() []string {
	out := make([]string, len(tabelasRede))
	for i, t := range tabelasRede {
		out[i] = t.Nome
	}
	return out
}

// VariavelRede é o nome da variável de sessão da tabela, a mesma que `app_rede_ativa` e `app_rede_ids` leem.
func VariavelRede(tabela string) string { return "app.rede_" + tabela }

// ValorRede monta o valor da variável: `funcionarios|usuarios`, listas de uuid separadas por vírgula, sem repetidos. Nunca é vazio (há sempre o
// «|»): vazio quer dizer «sem rede». Sem donos nenhum (nível «nada»), o valor é «|» e nada passa.
func ValorRede(funcs, users []uuid.UUID) string {
	return juntarIDs(funcs) + "|" + juntarIDs(users)
}

func juntarIDs(ids []uuid.UUID) string {
	vistos := make(map[uuid.UUID]bool, len(ids))
	var b strings.Builder
	for _, id := range ids {
		if id == uuid.Nil || vistos[id] {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(id.String())
		vistos[id] = true
	}
	return b.String()
}

func tabelaDoDominio(d Dominio) (tabelaRede, bool) {
	for _, t := range tabelasRede {
		for _, x := range t.Dominios {
			if x == d {
				return t, true
			}
		}
	}
	return tabelaRede{}, false
}

// armarRede define a variável da tabela do domínio d na transação, se a empresa ligou a rede e todos os domínios da tabela estão restritos para a
// pessoa (a leitura, «ver», é o que a rede cobre; o predicado de d já vem calculado). ver é o predicado de «ver» de d. Erro só do banco.
func armarRede(ctx context.Context, tx pgx.Tx, p authctx.Principal, d Dominio, ver Predicado) error {
	if !p.AcessoRedeRLS || !ver.restrito {
		return nil
	}
	t, ok := tabelaDoDominio(d)
	if !ok {
		return nil
	}
	var funcs, users []uuid.UUID
	for _, dd := range t.Dominios {
		pr := ver
		if dd != d {
			var err error
			if pr, err = escopo(ctx, tx, dd, OpVer, false); err != nil {
				return err
			}
		}
		if !pr.restrito {
			return nil // um dos domínios da tabela enxerga mais: a rede dela não pode cortar
		}
		funcs, users = append(funcs, pr.funcs...), append(users, pr.users...)
	}
	_, err := tx.Exec(ctx, "SELECT set_config($1, $2, true)", VariavelRede(t.Nome), ValorRede(funcs, users))
	return err
}
