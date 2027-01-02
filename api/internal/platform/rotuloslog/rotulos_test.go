package rotuloslog

import (
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// LOGS-01: toda entidade e toda ação que o código grava no audit_log tem nome em português. O teste lê o código Go (não os testes):
// valor fixo, constante do pacote, variável atribuída na função ou parâmetro preenchido por quem chama são descobertos sozinhos; o
// que vem de dado (status, tipo, id) fica declarado abaixo. Valor novo sem rótulo: acrescente em acoes.go ou entidades.go.

// entidadesDe: expressões da entidade que não se resolvem sozinhas (`arquivo|expressão` ou só a expressão).
var entidadesDe = map[string][]string{
	"string(papel)": {"cliente", "fornecedor", "transportadora"}, "string(l.papel)": {"cliente", "fornecedor", "transportadora"},
	"string(Cliente)": {"cliente"}, "string(tipo)": {"produto", "servico"}, "a.entidade()": {"tipo_contato", "tipo_endereco"}, "string(Produto)": {"produto", "servico"},
	"e.Papel": {"cliente", "fornecedor", "transportadora"}, "in.Recurso": {"cliente", "fornecedor", "transportadora", "funcionario"},
	"entidadeGrupoAcesso": {"grupo_acesso"}, "d.Entidade": {"compra", "lancamento"}, "entidadeAlvo": {"compra", "lancamento", "pedido"}, "alvo.Entidade": {"nota_fiscal", "nota_servico"},
	"c.Entidade": {"pedido", "nota_fiscal", "cotacao", "pacote_contador", "campanha"},
	"ent":        {"usuario"}, "entidade": {"usuario", "cliente", "fornecedor", "transportadora", "funcionario", "produto", "servico"},
	"base": {"cliente", "fornecedor", "transportadora", "funcionario", "lancamento", "produto"},
}

// acoesDe: `arquivo|expressão` -> valores possíveis da ação montada a partir de dados.
var acoesDe = map[string][]string{
	"rotas/crm3_exec.go|in.Status": {"em_andamento", "concluida", "cancelada"},
	// o histórico da prospecção tem um ponto só de gravação (REG-06B)
	"prospeccao/repository.go|tipo": {"criada", "contato_repetido", "encaminhada", "cliente_existente", "visita", "sem_interesse", "reaberta", "convertida"},
	"iam/duas_etapas.go|acao": {"atendente_desligado", "atendente_ligado", "celular_cadastrado", "celular_alterado", "celular_verificado", "celular_removido",
		"duas_etapas_codigo_ligada", "duas_etapas_codigo_desligada", "duas_etapas_ligada", "duas_etapas_codigos_novos", "duas_etapas_desligada",
		"duas_etapas_redefinida", "whatsapp_plataforma_conectar", "whatsapp_plataforma_desconectar"},
	"financeiro/envios.go|\"envio_\" + status":                      {"envio_enviado", "envio_falhou"},
	"financeiro/boletos_remessa.go|\"remessa_\" + it.Movimento":     {"remessa_entrada", "remessa_baixa", "remessa_protesto"},
	"financeiro/bancoapi_boleto.go|\"api_\" + novo":                 {"api_enviado", "api_cancelado", "api_rejeitado", "api_protestado"},
	"financeiro/boletos_retorno.go|\"retorno_\" + x.tipo":           {"retorno_confirmada", "retorno_rejeitada", "retorno_liquidada", "retorno_baixada", "retorno_protestada", "retorno_outra"},
	"fiscal/notasservico/substituicao.go|evento":                    {"substituicao_ligada", "substituicao_desligada", "obra_ligada", "obra_desligada", "ibscbs_producao_ligada", "ibscbs_producao_desligada", "ibscbs_homologacao_ligada", "ibscbs_homologacao_desligada"},
	"agenda/equipe.go|\"resposta_\" + in.Resposta":                  {"resposta_aceito", "resposta_recusado"},
	"iam/primeiro_acesso_service.go|\"primeiro_acesso_\" + in.Acao": {"primeiro_acesso_concluir", "primeiro_acesso_pular", "primeiro_acesso_reabrir"},
	"fiscal/notas/emissao.go|\"falha_\" + fase":                     {"falha_consulta", "falha_envio", "falha_contingencia"},
	"fiscal/notas/mdfe_acoes.go|novo + \"_pela_consulta\"":          {"autorizado_pela_consulta", "rejeitado_pela_consulta", "encerrado_pela_consulta", "cancelado_pela_consulta"},
	"itens/lista.go|\"em_massa:\" + in.Acao":                        {"em_massa:ativar", "em_massa:inativar", "em_massa:excluir", "em_massa:trocar_grupo", "em_massa:ajustar"},
	"cadastros/pessoas.go|in.Acao":                                  {"ativar", "inativar", "excluir", "trocar_vendedor"},
	"aprovacao/fluxo.go|m.Estado":                                   {"expirada", "escalada", "cancelada", "aprovada", "rejeitada"},
	"contabilidade/gerar_sped.go|esp.auditoria":                     {"sped_gerado", "efd_contribuicoes_gerada"},
	"atendente/atendente.go|r.tipo":                                 {"recusa", "cancelamento", "erro", "consulta", "teto"},
	"platform/mensageria/service.go|situacao":                       {"concedido", "revogado"},
	"migracao/api_job.go|status":                                    {"concluida", "cancelada", "falhou"},
	"atendimentoia/estado.go|map[string]string{\"auto\": \"devolvida_a_ia\", \"humano\": \"assumida\"}[estado]": {"devolvida_a_ia", "assumida"},
}

// prefixados: ações de um conjunto fechado de nomes (aprovacao_<acao>), achadas pelas chamadas de registrar.
var prefixados = map[string][]string{
	"aprovacao/aprovacao.go|\"aprovacao_\" + acao": {"aprovacao_solicitada", "aprovacao_aprovada", "aprovacao_rejeitada", "aprovacao_cancelada", "aprovacao_nivel_aprovado", "aprovacao_voto_registrado"},
}

// Entidade e Acao repetem a consulta de «Logs do sistema» (relatorios.expressoesDoLog) sobre os mesmos mapas que ela recebe:
// `entidades->>entidade`; `acoes->>'entidade:acao'`, depois `acoes->>acao`; sem rótulo, a chave.
var mapas = sync.OnceValues(func() (map[string]string, map[string]string) {
	var e, a map[string]string
	ent, aco := JSON()
	if err := errors.Join(json.Unmarshal([]byte(ent), &e), json.Unmarshal([]byte(aco), &a)); err != nil {
		panic(err)
	}
	return e, a
})

func Entidade(e string) string {
	entidades, _ := mapas()
	if v, ok := entidades[e]; ok {
		return v
	}
	return e
}

func Acao(entidade, acao string) string {
	_, acoes := mapas()
	if v, ok := acoes[entidade+":"+acao]; ok {
		return v
	}
	if v, ok := acoes[acao]; ok {
		return v
	}
	return acao
}

type chamada struct {
	arquivo, funcao string
	entidade, acao  ast.Expr
	corpo           *ast.FuncDecl
}

type pacote struct {
	consts  map[string]string
	funcoes []*ast.FuncDecl
	chamada []chamada
}

func lerCodigo(t *testing.T) map[string]*pacote {
	t.Helper()
	raiz := filepath.Join("..", "..")
	pacotes := map[string]*pacote{}
	fset := token.NewFileSet()
	err := filepath.WalkDir(raiz, func(caminho string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(caminho, ".go") || strings.HasSuffix(caminho, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(fset, caminho, nil, 0)
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(strings.TrimPrefix(caminho, raiz+string(filepath.Separator)))
		dir := filepath.ToSlash(filepath.Dir(rel))
		p := pacotes[dir]
		if p == nil {
			p = &pacote{consts: map[string]string{}}
			pacotes[dir] = p
		}
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				for _, s := range d.Specs {
					if v, ok := s.(*ast.ValueSpec); ok {
						for i, n := range v.Names {
							if i < len(v.Values) {
								if lit, ok := texto(v.Values[i]); ok {
									p.consts[n.Name] = lit
								}
							}
						}
					}
				}
			case *ast.FuncDecl:
				p.funcoes = append(p.funcoes, d)
				ast.Inspect(d, func(n ast.Node) bool {
					c, ok := n.(*ast.CallExpr)
					if !ok {
						return true
					}
					sel, ok := c.Fun.(*ast.SelectorExpr)
					if !ok {
						return true
					}
					if x, ok := sel.X.(*ast.Ident); !ok || x.Name != "audit" {
						return true
					}
					var e, a int
					switch sel.Sel.Name {
					case "Log":
						e, a = 2, 4
					case "LogSys", "LogSysDados":
						e, a = 3, 5
					case "Comando":
						e, a = 1, 3
					default:
						return true
					}
					// o próprio pacote audit repassa o que recebeu
					if dir != "platform/audit" {
						p.chamada = append(p.chamada, chamada{arquivo: rel, funcao: d.Name.Name, entidade: c.Args[e], acao: c.Args[a], corpo: d})
					}
					return true
				})
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return pacotes
}

func texto(e ast.Expr) (string, bool) {
	l, ok := e.(*ast.BasicLit)
	if !ok || l.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(l.Value)
	return s, err == nil
}

// valores de uma expressão dentro de uma função: literal, constante do pacote, atribuições literais à variável (inclusive em mapa
// literal indexado) ou, se for parâmetro, os valores que as chamadas do pacote passam.
func valores(p *pacote, f *ast.FuncDecl, e ast.Expr, fundo int) ([]string, bool) {
	if s, ok := texto(e); ok {
		return []string{s}, true
	}
	if ix, ok := e.(*ast.IndexExpr); ok {
		if m, ok := ix.X.(*ast.CompositeLit); ok {
			var out []string
			for _, el := range m.Elts {
				kv, ok := el.(*ast.KeyValueExpr)
				if !ok {
					return nil, false
				}
				s, ok := texto(kv.Value)
				if !ok {
					return nil, false
				}
				out = append(out, s)
			}
			return out, len(out) > 0
		}
		return nil, false
	}
	id, ok := e.(*ast.Ident)
	if !ok || fundo > 3 {
		return nil, false
	}
	if c, ok := p.consts[id.Name]; ok {
		return []string{c}, true
	}
	var out []string
	completo := true
	ast.Inspect(f, func(n ast.Node) bool {
		as, ok := n.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for i, l := range as.Lhs {
			li, ok := l.(*ast.Ident)
			if !ok || li.Name != id.Name || i >= len(as.Rhs) || len(as.Rhs) != len(as.Lhs) {
				continue
			}
			v, ok := valores(p, f, as.Rhs[i], fundo+1)
			if as.Tok == token.ADD_ASSIGN {
				// acao += "_recusado": o sufixo vale sobre cada valor anterior
				if !ok {
					completo = false
					continue
				}
				for _, base := range slices.Clone(out) {
					out = append(out, base+v[0])
				}
				continue
			}
			if !ok {
				completo = false
				continue
			}
			out = append(out, v...)
		}
		return true
	})
	if len(out) > 0 {
		return out, completo
	}
	// parâmetro: olha quem chama
	pos, i := -1, 0
	for _, fl := range f.Type.Params.List {
		for _, n := range fl.Names {
			if n.Name == id.Name {
				pos = i
			}
			i++
		}
	}
	if pos < 0 {
		return nil, false
	}
	completo = true
	for _, g := range p.funcoes {
		ast.Inspect(g, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok || pos >= len(c.Args) {
				return true
			}
			nome := ""
			switch fn := c.Fun.(type) {
			case *ast.Ident:
				nome = fn.Name
			case *ast.SelectorExpr:
				nome = fn.Sel.Name
			}
			if nome != f.Name.Name {
				return true
			}
			v, ok := valores(p, g, c.Args[pos], fundo+1)
			if !ok {
				completo = false
				return true
			}
			out = append(out, v...)
			return true
		})
	}
	return out, completo && len(out) > 0
}

func uniao(a, b []string) []string {
	out := append(slices.Clone(a), b...)
	slices.Sort(out)
	return slices.Compact(out)
}

func TestTodaEntidadeEAcaoGravadaTemRotulo(t *testing.T) {
	faltaEntidade, faltaAcao, naoResolvidas := map[string]string{}, map[string]string{}, map[string]bool{}
	total := 0
	for _, p := range lerCodigo(t) {
		for _, c := range p.chamada {
			total++
			ent := types.ExprString(c.entidade)
			// o declarado soma ao que o teste descobre sozinho (nunca o substitui): assim um valor novo sem rótulo, numa
			// expressão que já tem declaração, ainda é visto
			entidadesDaChamada, ok := valores(p, c.corpo, c.entidade, 0)
			if d, tem := entidadesDe[ent]; tem {
				entidadesDaChamada, ok = uniao(entidadesDaChamada, d), true
			}
			if !ok {
				naoResolvidas[c.arquivo+" entidade "+ent] = true
				continue
			}
			chave := c.arquivo + "|" + types.ExprString(c.acao)
			acoesDaChamada, ok := valores(p, c.corpo, c.acao, 0)
			for _, declaradas := range []map[string][]string{acoesDe, prefixados} {
				if d, tem := declaradas[chave]; tem {
					acoesDaChamada, ok = uniao(acoesDaChamada, d), true
				}
			}
			if !ok {
				naoResolvidas[chave+" (valores achados: "+strings.Join(acoesDaChamada, ",")+")"] = true
			}
			for _, e := range entidadesDaChamada {
				if Entidade(e) == e {
					faltaEntidade[e] = c.arquivo
				}
				for _, a := range acoesDaChamada {
					if Acao(e, a) == a {
						faltaAcao[a] = c.arquivo + " (" + e + ")"
					}
				}
			}
		}
	}
	if total < 600 {
		t.Fatalf("o teste achou só %d gravações: o padrão do código mudou", total)
	}
	for k, v := range faltaEntidade {
		t.Errorf("entidade sem rótulo: %q (%s)", k, v)
	}
	for k, v := range faltaAcao {
		t.Errorf("ação sem rótulo: %q (%s)", k, v)
	}
	for k := range naoResolvidas {
		t.Errorf("valor montado em tempo de execução, declare em entidadesDe/acoesDe: %s", k)
	}
}

// A migration 1760 grava a troca de modo direto no banco.
func TestRotulosDoQueOBancoGrava(t *testing.T) {
	if Entidade("politica") == "politica" || Acao("politica", "modo_alterado") == "modo_alterado" {
		t.Fatal("a troca de modo do acesso precisa de rótulo")
	}
}

// A recusa de chave de API por IP e as entidades de acesso aparecem em português nos «Logs do sistema» (antes, a tela traduzia).
func TestRotulosDeAcessoNosLogs(t *testing.T) {
	if e, a := Entidade("chave"), Acao("chave", "ip_negado"); e != "Chave de API" || a != "Chave de API usada de um endereço fora da lista permitida" {
		t.Fatalf("chave: %q %q", e, a)
	}
	for _, ent := range []string{"politica", "grupo_acesso", "rede_conhecida", "sessao"} {
		if Entidade(ent) == ent {
			t.Errorf("entidade de acesso sem nome: %s", ent)
		}
	}
}
